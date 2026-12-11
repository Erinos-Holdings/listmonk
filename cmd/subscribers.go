package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/textproto"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/internal/i18n"
	"github.com/knadh/listmonk/internal/notifs"
	"github.com/knadh/listmonk/internal/subimporter"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
)

const (
	dummyUUID = "00000000-0000-0000-0000-000000000000"
)

// subQueryReq is a "catch all" struct for reading various
// subscriber related requests.
type subQueryReq struct {
	Search             string `json:"search"`
	Query              string `json:"query"`
	ListIDs            []int  `json:"list_ids"`
	TargetListIDs      []int  `json:"target_list_ids"`
	SubscriberIDs      []int  `json:"ids"`
	Action             string `json:"action"`
	Status             string `json:"status"`
	SubscriptionStatus string `json:"subscription_status"`
	All                bool   `json:"all"`
	// Fork (evergreen) -- see subimporter.SessionOpt.Backfill.
	Backfill bool `json:"backfill"`
	// Fork (sunset v2, SUNSET-V2-SPEC D6) -- action "add" on ManageSubscriberLists only: the
	// write may release a FINAL hold (core.SessionFlags.ReleaseFinal). Sent only by the person's
	// own authenticated actions; ignored by every other action and endpoint.
	ReleaseFinal bool `json:"release_final"`
	// Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D5) -- action "add" on
	// ManageSubscriberLists only: the write is the person's own re-subscribe, so it passes the brand
	// opt-out guard and clears their record (core.SessionFlags.OwnAct). Honored only from an API user
	// (a session user's request carrying it is 403; the admin UI never sends it) and only with an
	// explicit non-unsubscribed status (else 400). Independent of release_final.
	OwnAct bool `json:"own_act"`

	// Fork (holds) -- action "hold" on ManageSubscriberLists only. See holdSubscriberLists.
	// Fork (list grid, LIST-GRID-SPEC D6) -- the server-authored segment/lang filter. Own
	// fields on purpose: they survive the all=true reset of Search/Query below, and they are
	// composed into SQL in core (core.subscriberFilterExp), never into Query here.
	Segment string `json:"segment"`
	Lang    string `json:"lang"`

	Hold            map[string]any `json:"hold"`
	IfUpdatedBefore string         `json:"if_updated_before"`
	Relabel         bool           `json:"relabel"`
}

// addListsResp (fork, brand opt-out guard -- integrations BRAND-OPTOUT-GUARD-SPEC D6) is the data of
// a bulk "add" (by ids and by query): skipped_optout is the number of people the guard refused at
// least one NEW row for because they unsubscribed from the list's brand.
type addListsResp struct {
	SkippedOptout int `json:"skipped_optout"`
}

// subscriberResp (fork, brand opt-out guard, D6) is a subscriber update's data: the subscriber plus
// skipped_optout_lists, the list ids the guard refused as new rows.
type subscriberResp struct {
	models.Subscriber
	SkippedOptoutLists []int `json:"skipped_optout_lists"`
}

func (r subQueryReq) filter() models.SubscriberFilter {
	return models.SubscriberFilter{Segment: r.Segment, Lang: r.Lang}
}

// subOptin contains the data that's passed to the double opt-in e-mail template.
type subOptin struct {
	models.Subscriber

	OptinURL string
	UnsubURL string
	Lists    []models.List
}

var (
	dummySubscriber = models.Subscriber{
		Email:   "demo@listmonk.app",
		Name:    "Demo Subscriber",
		UUID:    dummyUUID,
		Attribs: models.JSON{"city": "Bengaluru"},
	}
)

// GetSubscriber handles the retrieval of a single subscriber by ID.
func (a *App) GetSubscriber(c echo.Context) error {
	user := auth.GetUser(c)

	// Check if the user has access to at least one of the lists on the subscriber.
	id := getID(c)
	if err := a.hasSubPerm(user, []int{id}); err != nil {
		return err
	}

	// Fetch the subscriber from the DB.
	out, err := a.core.GetSubscriber(id, "", "")
	if err != nil {
		return err
	}

	maskRestrictedSubLists(user, &out)

	return c.JSON(http.StatusOK, okResp{out})
}

// GetSubscriberActivity handles the retrieval of a subscriber's campaign views and link clicks.
func (a *App) GetSubscriberActivity(c echo.Context) error {
	user := auth.GetUser(c)

	// Check if the user has access to at least one of the lists on the subscriber.
	id := getID(c)
	if err := a.hasSubPerm(user, []int{id}); err != nil {
		return err
	}

	// Fetch the subscriber activity from the DB.
	out, err := a.core.GetSubscriberActivity(id)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// QuerySubscribers handles querying subscribers based on an arbitrary SQL expression.
func (a *App) QuerySubscribers(c echo.Context) error {
	// Get the authenticated user.
	user := auth.GetUser(c)

	// Filter list IDs by permission.
	listIDs, err := a.filterListQueryByPerm("list_id", c.QueryParams(), user)
	if err != nil {
		return err
	}

	// Does the user have the subscribers:sql_query permission?
	query := formatSQLExp(c.FormValue("query"))
	if query != "" {
		if !user.HasPerm(auth.PermSubscribersSqlQuery) {
			return echo.NewHTTPError(http.StatusForbidden,
				a.i18n.Ts("globals.messages.permissionDenied", "name", auth.PermSubscribersSqlQuery))
		}
	}

	var (
		searchStr = strings.TrimSpace(c.FormValue("search"))
		subStatus = c.FormValue("subscription_status")
		order     = c.FormValue("order")
		orderBy   = c.FormValue("order_by")
		pg        = a.pg.NewFromURL(c.Request().URL.Query())
	)

	// Query subscribers from the DB.
	// Fork (list grid) -- segment=/lang= need no subscribers:sql_query. The server writes the SQL.
	filter := models.SubscriberFilter{Segment: c.FormValue("segment"), Lang: c.FormValue("lang")}
	res, total, err := a.core.QuerySubscribers(searchStr, query, listIDs, subStatus, filter, order, orderBy, pg.Offset, pg.Limit)
	if err != nil {
		return err
	}

	for i := range res {
		maskRestrictedSubLists(user, &res[i])
	}

	out := subscriberPageResults{PageResults: models.PageResults{
		Query:   query,
		Search:  searchStr,
		Results: res,
		Total:   total,
		Page:    pg.Page,
		PerPage: pg.PerPage,
	}}

	// Fork (integrations SUBSCRIBERS-FILTERS-2-SPEC D4/I7) -- under lang=en (the send language:
	// stored en + no language) the count of the same query narrowed to no language, so the page's
	// caption can split EN+ into English n + No language m. Present iff the lang is en, 0 included
	// (a zero total needs no second count: no language is a subset of en).
	if filter.Lang == models.SubscriberLangEn {
		n := 0
		if total > 0 {
			if n, err = a.core.CountSubscribersLangNone(searchStr, query, listIDs, subStatus, filter); err != nil {
				return err
			}
		}
		out.LangNoneTotal = &n
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// subscriberPageResults is GET /api/subscribers' page (fork, SUBSCRIBERS-FILTERS-2-SPEC D4):
// models.PageResults plus lang_none_total, a pointer so 0 is on the wire as 0 and the key is
// absent on every request whose lang is not en.
type subscriberPageResults struct {
	models.PageResults
	LangNoneTotal *int `json:"lang_none_total,omitempty"`
}

// ExportSubscribers handles querying subscribers based on an arbitrary SQL expression.
func (a *App) ExportSubscribers(c echo.Context) error {
	// Get the authenticated user.
	user := auth.GetUser(c)

	// Filter list IDs by permission.
	listIDs, err := a.filterListQueryByPerm("list_id", c.QueryParams(), user)
	if err != nil {
		return err
	}

	// Export only specific subscriber IDs?
	subIDs, err := getQueryInts("id", c.QueryParams())
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("globals.messages.invalidID"))
	}

	// Filter by subscription status
	subStatus := c.QueryParam("subscription_status")

	// Does the user have the subscribers:sql_query permission?
	var (
		searchStr = strings.TrimSpace(c.FormValue("search"))
		query     = formatSQLExp(c.FormValue("query"))
	)
	if query != "" {
		if !user.HasPerm(auth.PermSubscribersSqlQuery) {
			return echo.NewHTTPError(http.StatusForbidden,
				a.i18n.Ts("globals.messages.permissionDenied", "name", auth.PermSubscribersSqlQuery))
		}
	}

	// Get the batched export iterator.
	filter := models.SubscriberFilter{Segment: c.FormValue("segment"), Lang: c.FormValue("lang")}
	exp, err := a.core.ExportSubscribers(searchStr, query, subIDs, listIDs, subStatus, filter, a.cfg.DBBatchSize)
	if err != nil {
		return err
	}

	var (
		hdr = c.Response().Header()
		wr  = csv.NewWriter(c.Response())
	)

	hdr.Set(echo.HeaderContentType, echo.MIMEOctetStream)
	hdr.Set("Content-type", "text/csv")
	hdr.Set(echo.HeaderContentDisposition, "attachment; filename="+"subscribers.csv")
	hdr.Set("Content-Transfer-Encoding", "binary")
	hdr.Set("Cache-Control", "no-cache")
	wr.Write([]string{"uuid", "email", "name", "attributes", "status", "created_at", "updated_at"})

loop:
	// Iterate in batches until there are no more subscribers to export.
	for {
		out, err := exp()
		if err != nil {
			return err
		}
		if len(out) == 0 {
			break
		}

		for _, r := range out {
			if err = wr.Write([]string{r.UUID, r.Email, r.Name, r.Attribs, r.Status,
				r.CreatedAt.Time.String(), r.UpdatedAt.Time.String()}); err != nil {
				a.log.Printf("error streaming CSV export: %v", err)
				break loop
			}
		}

		// Flush CSV to stream after each batch.
		wr.Flush()
	}

	return nil
}

// CreateSubscriber handles the creation of a new subscriber.
func (a *App) CreateSubscriber(c echo.Context) error {
	// Get the authenticated user.
	user := auth.GetUser(c)

	// Get and validate fields.
	var req subimporter.SubReq
	if err := c.Bind(&req); err != nil {
		return err
	}

	// Validate fields.
	req, err := a.importer.ValidateFields(req)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}

	// Filter lists against the current user's permitted lists.
	listIDs := user.FilterListsByPerm(auth.PermTypeManage, req.Lists)

	// Not a single permitted list?
	if len(req.Lists) > 0 && len(listIDs) == 0 {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.Ts("globals.messages.permissionDenied", "name", "lists"))
	}

	// Fork (LIST-GRID-SPEC D13) -- a new subscriber has no stored language to compare with.
	if err := a.validateIncomingSubLang(nil, req.Attribs); err != nil {
		return err
	}

	// Fork (JOURNEY-UX-SPEC A1.1) -- a new subscriber's every list is an add.
	if err := a.refuseStepListAdd(user, nil, listIDs); err != nil {
		return err
	}
	// Fork (journey lists, JOURNEY-LISTS-SPEC D7 M1) -- a standard journey list needs lists:journeys.
	if err := a.refuseJourneyLocked(user, listIDs...); err != nil {
		return err
	}

	// Insert the subscriber into the DB.
	sub, _, err := a.core.InsertSubscriber(req.Subscriber, listIDs, nil, req.PreconfirmSubs, false, req.Backfill)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{sub})
}

// UpdateSubscriber handles modification of a subscriber.
func (a *App) UpdateSubscriber(c echo.Context) error {
	// Get the authenticated user.
	user := auth.GetUser(c)

	// Get and validate fields.
	req := struct {
		models.Subscriber
		Lists          []int `json:"lists"`
		PreconfirmSubs bool  `json:"preconfirm_subscriptions"`
	}{}
	if err := c.Bind(&req); err != nil {
		return err
	}

	// Sanitize and validate the email field.
	if em, err := a.importer.SanitizeEmail(req.Email); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	} else {
		req.Email = em
	}

	if req.Name != "" && !strHasLen(req.Name, 1, stdInputMaxLen) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("subscribers.invalidName"))
	}

	// Filter lists against the current user's permitted lists.
	listIDs := user.FilterListsByPerm(auth.PermTypeManage, req.Lists)

	// Not a single permitted list?
	if len(req.Lists) > 0 && len(listIDs) == 0 {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.Ts("globals.messages.permissionDenied", "name", "lists"))
	}

	// Update the subscriber in the DB.
	id := getID(c)

	// Check if the user has access to at least one of the lists on the target subscriber.
	if err := a.hasSubPerm(user, []int{id}); err != nil {
		return err
	}

	// Fork (LIST-GRID-SPEC D13) -- the edit form PUTs the whole attribs object back, stored
	// language included, so the incoming value is judged against the stored one.
	stored, err := a.core.GetSubscriber(id, "", "")
	if err != nil {
		return err
	}
	if err := a.validateIncomingSubLang(stored.Attribs, req.Attribs); err != nil {
		return err
	}

	// Fork (JOURNEY-UX-SPEC A1.1) -- a step list the subscriber is already on round-trips; a new
	// one is refused to a session.
	if err := a.refuseStepListAdd(user, []int{id}, listIDs); err != nil {
		return err
	}

	// Get the user's permitted lists to pass to the update query so that lists on the subscribers
	// to which they don't have permissions are preserved/left as-is when deleteLists=true.
	allPerm, permittedLists := user.GetPermittedLists(auth.PermTypeManage)
	if allPerm {
		permittedLists = []int{}
	}

	// Fork (journey lists, JOURNEY-LISTS-SPEC D7 M2) -- the lists REPLACE the subscriptions: an
	// add or a drop of a standard journey list needs lists:journeys; a round-trip passes.
	if err := a.refuseJourneyMembershipChange(user, id, listIDs, permittedLists); err != nil {
		return err
	}

	out, _, skipped, err := a.core.UpdateSubscriberWithListsReport(id, req.Subscriber, listIDs, nil, req.PreconfirmSubs, true, false, permittedLists, false)
	if err != nil {
		return err
	}

	maskRestrictedSubLists(user, &out)

	// Fork (brand opt-out guard, BRAND-OPTOUT-GUARD-SPEC D6) -- the lists not added.
	return c.JSON(http.StatusOK, okResp{subscriberResp{Subscriber: out, SkippedOptoutLists: skipped}})
}

// PatchSubscriber handles partially modifying a subscriber.
// Only fields present in the request body are updated.
func (a *App) PatchSubscriber(c echo.Context) error {
	user := auth.GetUser(c)
	id := getID(c)

	// Check if the user has access to at least one of the lists on the target subscriber
	// before fetching it. An empty PATCH body is otherwise a cross-scope PII read primitive.
	if err := a.hasSubPerm(user, []int{id}); err != nil {
		return err
	}

	// Fetch the sub subscriber from the DB.
	sub, err := a.core.GetSubscriber(id, "", "")
	if err != nil {
		return err
	}

	// Prepopulate the incoming request struct with existing values.
	// Rather than tediously and conditionally checking each incoming field, we can simply
	// overwrite everything in the DB with the incoming fields+existing fields.
	req := struct {
		models.Subscriber
		Lists          *[]int `json:"lists"`
		PreconfirmSubs bool   `json:"preconfirm_subscriptions"`
	}{
		Subscriber: sub,
	}

	// Fork (LIST-GRID-SPEC D13) -- the stored language, captured BEFORE the bind: Bind merges
	// the request INTO the stored attribs map, after which the two cannot be told apart.
	storedLang := models.JSON{}
	if v, ok := sub.Attribs["lang"]; ok {
		storedLang["lang"] = v
	}

	if err := c.Bind(&req); err != nil {
		return err
	}

	if err := a.validateIncomingSubLang(storedLang, req.Attribs); err != nil {
		return err
	}

	if em, err := a.importer.SanitizeEmail(req.Email); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	} else {
		req.Email = em
	}

	if req.Name != "" && !strHasLen(req.Name, 1, stdInputMaxLen) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("subscribers.invalidName"))
	}

	// If lists were explicitly sent, replace the existing subscriptions.
	overwriteSubs := false
	var listIDs []int
	if req.Lists != nil {
		overwriteSubs = true
		listIDs = user.FilterListsByPerm(auth.PermTypeManage, *req.Lists)
		if len(*req.Lists) > 0 && len(listIDs) == 0 {
			return echo.NewHTTPError(http.StatusForbidden, a.i18n.Ts("globals.messages.permissionDenied", "name", "lists"))
		}
		// Fork (JOURNEY-UX-SPEC A1.1) -- the lists replace the subscriptions: as UpdateSubscriber.
		if err := a.refuseStepListAdd(user, []int{id}, listIDs); err != nil {
			return err
		}
	}

	allPerm, permittedLists := user.GetPermittedLists(auth.PermTypeManage)
	if allPerm {
		permittedLists = []int{}
	}

	// Fork (journey lists, JOURNEY-LISTS-SPEC D7 M3) -- only a PATCH carrying lists replaces the
	// subscriptions (as UpdateSubscriber); an attribs/name-only PATCH touches no membership.
	if overwriteSubs {
		if err := a.refuseJourneyMembershipChange(user, id, listIDs, permittedLists); err != nil {
			return err
		}
	}

	out, _, skipped, err := a.core.UpdateSubscriberWithListsReport(id, req.Subscriber, listIDs, nil, req.PreconfirmSubs, overwriteSubs, false, permittedLists, false)
	if err != nil {
		return err
	}

	maskRestrictedSubLists(user, &out)

	// Fork (brand opt-out guard, D6).
	return c.JSON(http.StatusOK, okResp{subscriberResp{Subscriber: out, SkippedOptoutLists: skipped}})
}

// SubscriberSendOptin sends an optin confirmation e-mail to a subscriber.
func (a *App) SubscriberSendOptin(c echo.Context) error {
	user := auth.GetUser(c)

	// Fetch the subscriber.
	id := getID(c)
	if err := a.hasSubPerm(user, []int{id}); err != nil {
		return err
	}

	out, err := a.core.GetSubscriber(id, "", "")
	if err != nil {
		return err
	}

	// Trigger the opt-in confirmation e-mail hook.
	if _, err := a.fnOptinNotify(out, nil); err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("subscribers.errorSendingOptin"))
	}

	return c.JSON(http.StatusOK, okResp{true})
}

// BlocklistSubscriber handles the blocklisting of a given subscriber.
func (a *App) BlocklistSubscriber(c echo.Context) error {
	user := auth.GetUser(c)

	// Update the subscribers in the DB.
	id := getID(c)
	if err := a.hasSubPerm(user, []int{id}); err != nil {
		return err
	}

	if err := a.core.BlocklistSubscribers([]int{id}); err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{true})
}

// BlocklistSubscribers handles the blocklisting of one or more subscribers.
func (a *App) BlocklistSubscribers(c echo.Context) error {
	user := auth.GetUser(c)

	var req subQueryReq
	if err := c.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
	}
	if len(req.SubscriberIDs) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", "ids"))
	}

	if err := a.hasSubPerm(user, req.SubscriberIDs); err != nil {
		return err
	}

	// Update the subscribers in the DB.
	if err := a.core.BlocklistSubscribers(req.SubscriberIDs); err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{true})
}

// ManageSubscriberLists handles bulk addition or removal of subscribers
// from or to one or more target lists.
// It takes either an ID in the URI, or a list of IDs in the request body.
func (a *App) ManageSubscriberLists(c echo.Context) error {
	// Get the authenticated user.
	user := auth.GetUser(c)

	// Is it an /:id call?
	var (
		pID    = c.Param("id")
		subIDs []int
	)
	if pID != "" {
		id, _ := strconv.Atoi(pID)
		if id < 1 {
			return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("globals.messages.invalidID"))
		}
		subIDs = append(subIDs, id)
	}

	var req subQueryReq
	if err := c.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
	}
	if len(req.SubscriberIDs) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("subscribers.errorNoIDs"))
	}
	if len(subIDs) == 0 {
		subIDs = req.SubscriberIDs
	}
	if len(req.TargetListIDs) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("subscribers.errorNoListsGiven"))
	}

	// Fork (brand opt-out guard, BRAND-OPTOUT-GUARD-SPEC D5) -- own_act is a claim that the write is
	// the person's own act: a staff session can never make it, and a flagged add must name the
	// non-unsubscribed status it writes (a flagged add that changes nothing must not clear anything).
	if req.OwnAct {
		if user.Type != auth.UserTypeAPI {
			return echo.NewHTTPError(http.StatusForbidden, a.i18n.Ts("globals.messages.permissionDenied", "name", "own_act"))
		}
		if req.Action == "add" && (req.Status == "" || req.Status == models.SubscriptionStatusUnsubscribed) {
			return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "own_act"))
		}
	}

	if err := a.hasSubPerm(user, subIDs); err != nil {
		return err
	}

	// Filter lists against the current user's permitted lists.
	listIDs := user.FilterListsByPerm(auth.PermTypeManage, req.TargetListIDs)

	// User doesn't have the required list permissions.
	if len(listIDs) == 0 {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.Ts("globals.messages.permissionDenied", "name", "lists"))
	}

	// Fork (holds) -- a hold returns its per-id outcome, not okResp.
	if req.Action == "hold" {
		return a.holdSubscriberLists(c, subIDs, listIDs, req)
	}

	// Fork (journey lists, JOURNEY-LISTS-SPEC D7 M4) -- add and remove on a standard journey list
	// need lists:journeys; unsubscribe and hold (above) are suppressions and stay open.
	if req.Action == "add" || req.Action == "remove" {
		if err := a.refuseJourneyLocked(user, listIDs...); err != nil {
			return err
		}
	}

	// Run the action in the DB.
	var err error
	switch req.Action {
	case "add":
		// Fork (JOURNEY-UX-SPEC A1.1) -- add only; remove and unsubscribe stay open for cleanup.
		if err := a.refuseStepListAdd(user, subIDs, listIDs); err != nil {
			return err
		}
		skipped, err := a.core.AddSubscriptionsFlags(subIDs, listIDs, req.Status,
			core.SessionFlags{Backfill: req.Backfill, ReleaseFinal: req.ReleaseFinal, OwnAct: req.OwnAct})
		if err != nil {
			return err
		}
		// Fork (brand opt-out guard, BRAND-OPTOUT-GUARD-SPEC D6) -- the people not added because
		// they unsubscribed from the brand.
		return c.JSON(http.StatusOK, okResp{addListsResp{SkippedOptout: skipped}})
	case "remove":
		err = a.core.DeleteSubscriptions(subIDs, listIDs)
	case "unsubscribe":
		err = a.core.UnsubscribeLists(subIDs, listIDs, nil)
	default:
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("subscribers.invalidAction"))
	}

	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{true})
}

// BrandUnsubscribeSubscribers (fork, brand unsubscribe -- integrations BRAND-UNSUBSCRIBE-SPEC D4)
// unsubscribes the given subscribers from every MARKETING list of one brand. Body
// {ids: []int, brand: string}; the caller never names a list, so brand_marketing_list_ids is the
// only definition of the target set (D1).
//
// An unknown brand (no brands row) is a 400 -- the slug is a typo or a stale caller. A KNOWN
// brand whose marketing-list set is empty is a no-op 200: a brand provisioned but not yet listed
// is not an error.
//
// Permission: subscribers:manage on the route, plus lists:manage_all here. The target set is
// computed in SQL, so there is no list-id set to intersect with the caller's permitted lists; a
// partially-permitted caller would silently write part of a brand, which is worse than a 403. The
// subscriber-level check (hasSubPerm) runs as it does on the list routes.
func (a *App) BrandUnsubscribeSubscribers(c echo.Context) error {
	user := auth.GetUser(c)

	var req struct {
		SubscriberIDs []int  `json:"ids"`
		Brand         string `json:"brand"`
		// Fork (campaign unsubscribes, integrations MATRIX-EXPORT-UNSUB-SPEC D5) -- optional: the
		// campaign the Manage Preferences page was reached from. Recorded best-effort, never validated
		// here (a non-UUID fails only inside the swallowed insert).
		CampaignUUID string `json:"campaign_uuid"`
	}
	if err := c.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
	}
	if len(req.SubscriberIDs) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("subscribers.errorNoIDs"))
	}

	brand := strings.TrimSpace(req.Brand)
	if brand == "" {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.missingFields", "name", "brand"))
	}

	if _, ok := user.PermissionsMap[auth.PermListManageAll]; !ok {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.Ts("globals.messages.permissionDenied", "name", "lists"))
	}
	if err := a.hasSubPerm(user, req.SubscriberIDs); err != nil {
		return err
	}

	if _, ok, err := a.core.GetBrand(brand); err != nil {
		return err
	} else if !ok {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.invalidFields", "name", "brand"))
	}

	changed, err := a.core.UnsubscribeBrand(req.SubscriberIDs, brand)
	if err != nil {
		return err
	}

	// Fork (campaign unsubscribes, MATRIX-EXPORT-UNSUB-SPEC D3/D5) -- the Preferences record, after the
	// unsubscribe and only for the subscribers whose rows it changed. Best effort: an error is logged
	// and swallowed, the response is unchanged.
	if camp := strings.TrimSpace(req.CampaignUUID); camp != "" && len(changed) > 0 {
		if err := a.core.RecordBrandUnsubscribes(camp, brand, changed); err != nil {
			a.log.Printf("campaign unsubscribe record failed (preferences, brand %s): %v", brand, err)
		}
	}

	return c.JSON(http.StatusOK, okResp{true})
}

// holdSubscriberLists (fork, holds -- integrations SUNSET-SPEC D3) puts explicit subscriber
// ids on hold on exactly one list. hold needs reason and source (at is server-stamped);
// if_updated_before is an RFC 3339 consent-time bound; relabel is the backfill mode that
// stamps plain-unsubscribed rows without touching status or updated_at.
func (a *App) holdSubscriberLists(c echo.Context, subIDs, listIDs []int, req subQueryReq) error {
	if len(listIDs) != 1 || len(req.TargetListIDs) != 1 {
		return echo.NewHTTPError(http.StatusBadRequest, "action hold takes exactly one target list")
	}

	hold, err := models.ValidateHold(req.Hold)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}

	var bound *time.Time
	if req.IfUpdatedBefore != "" {
		t, err := time.Parse(time.RFC3339, req.IfUpdatedBefore)
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "if_updated_before must be RFC 3339")
		}
		bound = &t
	}

	out, err := a.core.HoldSubscriptions(subIDs, listIDs[0], hold, bound, req.Relabel)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// DeleteSubscriber handles deletion of a single subscriber.
func (a *App) DeleteSubscriber(c echo.Context) error {
	user := auth.GetUser(c)

	// Delete the subscribers from the DB.
	id := getID(c)
	if err := a.hasSubPerm(user, []int{id}); err != nil {
		return err
	}

	if err := a.core.DeleteSubscribers([]int{id}, nil); err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{true})
}

// DeleteSubscribers handles bulk deletion of one or more subscribers.
func (a *App) DeleteSubscribers(c echo.Context) error {
	user := auth.GetUser(c)

	// Multiple IDs.
	ids, err := parseStringIDs(c.Request().URL.Query()["id"])
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
	}
	if len(ids) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", "ids"))
	}

	if err := a.hasSubPerm(user, ids); err != nil {
		return err
	}

	// Delete the subscribers from the DB.
	if err := a.core.DeleteSubscribers(ids, nil); err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{true})
}

// DeleteSubscribersByQuery bulk deletes based on an
// arbitrary SQL expression.
func (a *App) DeleteSubscribersByQuery(c echo.Context) error {
	// Get the authenticated user.
	user := auth.GetUser(c)

	var req subQueryReq
	if err := c.Bind(&req); err != nil {
		return err
	}

	req.Search = strings.TrimSpace(req.Search)
	req.Query = formatSQLExp(req.Query)
	if req.All {
		// If the "all" flag is set, ignore any subquery that may be present.
		req.Search = ""
		req.Query = ""
	} else if req.Search == "" && req.Query == "" && req.Segment == "" && req.Lang == "" {
		// Fork (list grid) -- a segment/lang filter is a filter. It satisfies this check.
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "query"))
	}

	// Does the user have the subscribers:sql_query permission?
	if req.Query != "" {
		if !user.HasPerm(auth.PermSubscribersSqlQuery) {
			return echo.NewHTTPError(http.StatusForbidden,
				a.i18n.Ts("globals.messages.permissionDenied", "name", auth.PermSubscribersSqlQuery))
		}
	}

	// Filter list IDs against the current user's permitted lists.
	listIDs := user.GetPermittedListIDs(req.ListIDs)

	// Delete the subscribers from the DB.
	if err := a.core.DeleteSubscribersByQuery(req.Search, req.Query, listIDs, req.SubscriptionStatus, req.filter()); err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{true})
}

// BlocklistSubscribersByQuery bulk blocklists subscribers
// based on an arbitrary SQL expression.
func (a *App) BlocklistSubscribersByQuery(c echo.Context) error {
	// Get the authenticated user.
	user := auth.GetUser(c)

	var req subQueryReq
	if err := c.Bind(&req); err != nil {
		return err
	}

	req.Search = strings.TrimSpace(req.Search)
	req.Query = formatSQLExp(req.Query)
	if req.All {
		// If the "all" flag is set, ignore any subquery that may be present.
		req.Search = ""
		req.Query = ""
	} else if req.Search == "" && req.Query == "" && req.Segment == "" && req.Lang == "" {
		// Fork (list grid) -- a segment/lang filter is a filter. It satisfies this check.
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "query"))
	}
	// Does the user have the subscribers:sql_query permission?
	if req.Query != "" {
		if !user.HasPerm(auth.PermSubscribersSqlQuery) {
			return echo.NewHTTPError(http.StatusForbidden,
				a.i18n.Ts("globals.messages.permissionDenied", "name", auth.PermSubscribersSqlQuery))
		}
	}

	// Filter list IDs against the current user's permitted lists.
	listIDs := user.GetPermittedListIDs(req.ListIDs)

	// Update the subscribers in the DB.
	if err := a.core.BlocklistSubscribersByQuery(req.Search, req.Query, listIDs, req.SubscriptionStatus, req.filter()); err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{true})
}

// ManageSubscriberListsByQuery bulk adds/removes/unsubscribes subscribers
// from one or more lists based on an arbitrary SQL expression.
func (a *App) ManageSubscriberListsByQuery(c echo.Context) error {
	// Get the authenticated user.
	user := auth.GetUser(c)

	var req subQueryReq
	if err := c.Bind(&req); err != nil {
		return err
	}
	if len(req.TargetListIDs) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.T("subscribers.errorNoListsGiven"))
	}

	req.Search = strings.TrimSpace(req.Search)
	req.Query = formatSQLExp(req.Query)

	// Does the user have the subscribers:sql_query permission?
	if req.Query != "" {
		if !user.HasPerm(auth.PermSubscribersSqlQuery) {
			return echo.NewHTTPError(http.StatusForbidden,
				a.i18n.Ts("globals.messages.permissionDenied", "name", auth.PermSubscribersSqlQuery))
		}
	}

	// Filter lists against the current user's permitted lists.
	sourceListIDs := user.GetPermittedListIDs(req.ListIDs)
	targetListIDs := user.FilterListsByPerm(auth.PermTypeManage, req.TargetListIDs)

	// Fork (holds) -- hold is ids-only (ManageSubscriberLists). An unsuspecting SQL-fragment
	// write is exactly what a hold must never be, so the by-query endpoint refuses it by name.
	if req.Action == "hold" {
		return echo.NewHTTPError(http.StatusBadRequest, "action hold takes explicit ids on PUT /api/subscribers/lists")
	}

	// Fork (journey lists, JOURNEY-LISTS-SPEC D7 M5) -- as ManageSubscriberLists: add and remove on
	// a standard journey list need lists:journeys; unsubscribe stays open.
	if req.Action == "add" || req.Action == "remove" {
		if err := a.refuseJourneyLocked(user, targetListIDs...); err != nil {
			return err
		}
	}

	// Run the action in the DB.
	var err error
	switch req.Action {
	case "add":
		// Fork (JOURNEY-UX-SPEC A1.1) -- the query's subscribers are not known up front, so any
		// step list among the targets refuses a session's add.
		if err := a.refuseStepListAdd(user, nil, targetListIDs); err != nil {
			return err
		}
		skipped, err := a.core.AddSubscriptionsByQuery(req.Search, req.Query, sourceListIDs, targetListIDs, req.Status, req.SubscriptionStatus, req.filter(), req.Backfill)
		if err != nil {
			return err
		}
		// Fork (brand opt-out guard, BRAND-OPTOUT-GUARD-SPEC D6).
		return c.JSON(http.StatusOK, okResp{addListsResp{SkippedOptout: skipped}})
	case "remove":
		err = a.core.DeleteSubscriptionsByQuery(req.Search, req.Query, sourceListIDs, targetListIDs, req.SubscriptionStatus, req.filter())
	case "unsubscribe":
		err = a.core.UnsubscribeListsByQuery(req.Search, req.Query, sourceListIDs, targetListIDs, req.SubscriptionStatus, req.filter())
	default:
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("subscribers.invalidAction"))
	}

	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{true})
}

// DeleteSubscriberBounces deletes all the bounces on a subscriber.
func (a *App) DeleteSubscriberBounces(c echo.Context) error {
	id := getID(c)

	// Check if the user has access to at least one of the lists on the subscriber.
	if err := a.hasSubPerm(auth.GetUser(c), []int{id}); err != nil {
		return err
	}

	// Delete the bounces from the DB.
	if err := a.core.DeleteSubscriberBounces(id, ""); err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{true})
}

// ExportSubscriberData pulls the subscriber's profile,
// list subscriptions, campaign views and clicks and produces
// a JSON report. This is a privacy feature and depends on the
// configuration in a.Constants.Privacy.
func (a *App) ExportSubscriberData(c echo.Context) error {
	// Get the subscriber's data. A single query that gets the profile,
	// list subscriptions, campaign views, and link clicks. Names of
	// private lists are replaced with "Private list".
	id := getID(c)

	// Check if the user has access to at least one of the lists on the subscriber.
	if err := a.hasSubPerm(auth.GetUser(c), []int{id}); err != nil {
		return err
	}

	_, b, err := a.exportSubscriberData(id, "", a.cfg.Privacy.Exportable)
	if err != nil {
		a.log.Printf("error exporting subscriber data: %s", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			a.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.subscribers}", "error", err.Error()))
	}

	// Set headers to force the browser to prompt for download.
	c.Response().Header().Set("Cache-Control", "no-cache")
	c.Response().Header().Set("Content-Disposition", `attachment; filename="data.json"`)
	return c.Blob(http.StatusOK, "application/json", b)
}

// exportSubscriberData collates the data of a subscriber including profile,
// subscriptions, campaign_views, link_clicks (if they're enabled in the config)
// and returns a formatted, indented JSON payload. Either takes a numeric id
// and an empty subUUID or takes 0 and a string subUUID.
func (a *App) exportSubscriberData(id int, subUUID string, exportables map[string]bool) (models.SubscriberExportProfile, []byte, error) {
	data, err := a.core.GetSubscriberProfileForExport(id, subUUID)
	if err != nil {
		return data, nil, err
	}

	// Filter out the non-exportable items.
	if _, ok := exportables["profile"]; !ok {
		data.Profile = nil
	}
	if _, ok := exportables["subscriptions"]; !ok {
		data.Subscriptions = nil
	}
	if _, ok := exportables["campaign_views"]; !ok {
		data.CampaignViews = nil
	}
	if _, ok := exportables["link_clicks"]; !ok {
		data.LinkClicks = nil
	}

	// Marshal the data into an indented payload.
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		a.log.Printf("error marshalling subscriber export data: %v", err)
		return data, nil, err
	}

	return data, b, nil
}

// maskRestrictedSubLists replaces list names with "*Unknown" for lists
// the user doesn't have read access to. This appears on the subscriber
// details UI and prevents users without access to certain lists from seeing their names.
func maskRestrictedSubLists(user auth.User, sub *models.Subscriber) {
	if user.HasPerm(auth.PermListManageAll) || user.HasPerm(auth.PermListGetAll) {
		return
	}

	// Hacky JSON manipulation (for now).
	var lists []map[string]interface{}
	if err := json.Unmarshal(sub.Lists, &lists); err != nil || len(lists) == 0 {
		return
	}

	for i, l := range lists {
		id, _ := l["id"].(float64)
		if user.HasListPerm(auth.PermTypeGet, int(id)) != nil &&
			user.HasListPerm(auth.PermTypeManage, int(id)) != nil {
			lists[i]["name"] = "*Unknown"
			lists[i]["restricted"] = true
			delete(lists[i], "description")
		}
	}

	if b, err := json.Marshal(lists); err == nil {
		sub.Lists = b
	}
}

// hasSubPerm checks whether the current user has permission to access the given list
// of subscriber IDs.
func (a *App) hasSubPerm(u auth.User, subIDs []int) error {
	allPerm, listIDs := u.GetPermittedLists(auth.PermTypeGet | auth.PermTypeManage)

	// User has blanket get_all|manage_all permission.
	if allPerm {
		return nil
	}

	// Check whether the subscribers have the list IDs permitted to the user.
	res, err := a.core.HasSubscriberLists(subIDs, listIDs)
	if err != nil {
		return err
	}

	for id, has := range res {
		if !has {
			return echo.NewHTTPError(http.StatusForbidden, a.i18n.Ts("globals.messages.permissionDenied", "name", fmt.Sprintf("subscriber: %d", id)))
		}
	}

	return nil
}

// filterListQueryByPerm filters the list IDs in the query params and returns the list IDs to which the user has access.
func (a *App) filterListQueryByPerm(param string, qp url.Values, user auth.User) ([]int, error) {
	var listIDs []int

	// If there are incoming list query params, filter them by permission.
	if qp.Has(param) {
		ids, err := getQueryInts(param, qp)
		if err != nil {
			return nil, echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("globals.messages.invalidID"))
		}

		listIDs = ids
	}

	return user.GetPermittedListIDs(listIDs), nil
}

// validateIncomingSubLang (fork, integrations LIST-GRID-SPEC D13) is the admin/API edge of the
// no-garbage-in rule for subscriber attribs.lang. It judges the INCOMING value only, and only
// when it differs from the stored one:
//
//   - PATCH binds the request over the stored subscriber and the edit form PUTs the whole attribs
//     object back, so by the time a handler sees attribs they hold the STORED language too.
//     Validating that merged map would 400 every unrelated write to a row holding a legacy value
//     (a "pt" imported before this rule) -- including each HandleListmonkSync merge, which would
//     land in its DLQ (spec review H3). An unchanged value, valid or not, passes untouched.
//   - A changed or new value is normalized in place by models.NormalizeSubscriberLang (FR, fr-CA
//     -> fr. "" or null -> key removed) or refused with a 400 naming it.
//
// Deliberately NOT in core and NOT on the public subscription/preference paths (cmd/public.go):
// those resend stored attribs and the public form carries none, so a check there could only
// punish a member of the public for an admin's data defect. Bulk imports never reject either --
// subimporter.Session.dropInvalidLang drops the key and counts the row.
func (a *App) validateIncomingSubLang(stored, incoming models.JSON) error {
	in, present := incoming["lang"]
	if !present {
		return nil
	}
	if was, ok := stored["lang"]; ok && reflect.DeepEqual(was, in) {
		return nil
	}
	if !models.NormalizeSubscriberLang(incoming) {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("subscribers.invalidLang", "lang", fmt.Sprint(in), "langs", strings.Join(models.CampaignLangs, ", ")))
	}
	return nil
}

// formatSQLExp does basic sanitisation on arbitrary
// SQL query expressions coming from the frontend.
func formatSQLExp(q string) string {
	q = strings.TrimSpace(q)
	if len(q) == 0 {
		return ""
	}

	// Remove semicolon suffix.
	if q[len(q)-1] == ';' {
		q = q[:len(q)-1]
	}
	return q
}

// makeOptinNotifyHook returns an enclosed callback that sends optin confirmation e-mails.
// This is plugged into the 'core' package to send optin confirmations when a new subscriber is
// created via `core.CreateSubscriber()`.
func makeOptinNotifyHook(unsubHeader bool, u *UrlConfig, q *models.Queries, i *i18n.I18n) func(sub models.Subscriber, listIDs []int) (int, error) {
	return func(sub models.Subscriber, listIDs []int) (int, error) {
		// Fetch double opt-in lists from the given list IDs.
		// Get the list of subscription lists where the subscriber hasn't confirmed.
		var lists = []models.List{}
		if err := q.GetSubscriberLists.Select(&lists, sub.ID, nil, pq.Array(listIDs), nil, models.SubscriptionStatusUnconfirmed, models.ListOptinDouble); err != nil {
			lo.Printf("error fetching lists for opt-in: %s", err)
			return 0, err
		}

		// None.
		if len(lists) == 0 {
			return 0, nil
		}

		var (
			out      = subOptin{Subscriber: sub, Lists: lists}
			qListIDs = url.Values{}
		)

		// Construct the opt-in URL with list IDs.
		for _, l := range out.Lists {
			qListIDs.Add("l", l.UUID)
		}
		out.OptinURL = fmt.Sprintf(u.OptinURL, sub.UUID, qListIDs.Encode())
		out.UnsubURL = fmt.Sprintf(u.UnsubURL, dummyUUID, sub.UUID)

		// Unsub headers.
		hdr := textproto.MIMEHeader{}
		hdr.Set(models.EmailHeaderSubscriberUUID, sub.UUID)

		// Attach List-Unsubscribe headers?
		if unsubHeader {
			unsubURL := fmt.Sprintf(u.UnsubURL, dummyUUID, sub.UUID)
			hdr.Set("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
			hdr.Set("List-Unsubscribe", `<`+unsubURL+`>`)
		}

		// Send the e-mail.
		if err := notifs.Notify([]string{sub.Email}, i.T("subscribers.optinSubject"), notifs.TplSubscriberOptin, out, hdr); err != nil {
			lo.Printf("error sending opt-in e-mail for subscriber %d (%s): %s", sub.ID, sub.UUID, err)
			return 0, err
		}

		return len(lists), nil
	}
}
