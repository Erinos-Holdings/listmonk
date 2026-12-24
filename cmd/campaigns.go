package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/internal/linkresolve"
	"github.com/knadh/listmonk/internal/manager"
	"github.com/knadh/listmonk/internal/notifs"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
	"gopkg.in/volatiletech/null.v6"
)

// campReq is a wrapper over the Campaign model for receiving
// campaign creation and update data from APIs.
type campReq struct {
	models.Campaign

	// This overrides Campaign.Lists to receive and
	// write a list of int IDs during creation and updation.
	// Campaign.Lists is JSONText for sending lists children
	// to the outside world.
	ListIDs []int `json:"lists"`

	MediaIDs []int `json:"media"`

	// This is only relevant to campaign test requests.
	SubscriberEmails pq.StringArray `json:"subscribers"`
}

// campContentReq wraps params coming from API requests for converting
// campaign content formats.
type campContentReq struct {
	models.Campaign
	From string `json:"from"`
	To   string `json:"to"`
}

var (
	// Fork -- owned by models (shared with the list-tag validator); same pattern as upstream.
	reFromAddress = models.ReFromAddress
	reSlug        = regexp.MustCompile(`[^\p{L}\p{M}\p{N}]`)
)

// campaignListFilters (fork, integrations CAMPAIGN-STATUS-FILTER-SPEC D5) is the permission scope
// and the filter params of GET /api/campaigns, parsed once by parseCampaignListFilters for both
// that handler and GET /api/campaigns/statuses -- a 400 on one is a 400 on the other, and the two
// can never scope a user differently.
type campaignListFilters struct {
	hasAllPerm     bool
	permittedLists []int

	tags      []string
	query     string
	evergreen *bool
	listIDs   []int
	ids       []int
	lang      string
}

// campaignListScope is the permission scope of GET /api/campaigns: campaigns:get_all reads every
// campaign, else those on the lists the user has get|manage access to. GET /api/campaigns/tags
// (integrations CAMPAIGN-TAG-FILTER-SPEC D3) reads it too -- one rule.
func campaignListScope(user auth.User) (all bool, permitted []int) {
	if user.HasPerm(auth.PermCampaignsGetAll) {
		return true, nil
	}
	return user.GetPermittedLists(auth.PermTypeGet | auth.PermTypeManage)
}

// parseCampaignListFilters reads the user's scope and the list endpoint's filter params
// (query, tag, evergreen, list_id, id, lang). status, paging and ordering are not filters here.
func (a *App) parseCampaignListFilters(c echo.Context) (campaignListFilters, error) {
	// Get the authenticated user.
	user := auth.GetUser(c)

	var f campaignListFilters
	f.hasAllPerm, f.permittedLists = campaignListScope(user)

	f.tags = c.QueryParams()["tag"]
	f.query = strings.TrimSpace(c.FormValue("query"))

	// Fork (evergreen) -- optional scope on the campaign kind (absent = no filter).
	evergreen, err := a.parseEvergreenParam(c)
	if err != nil {
		return f, err
	}
	f.evergreen = evergreen

	// Fork (list filter) -- optional, repeatable list_id (absent = no filter). Intersects
	// with the permitted-list scoping above; it never widens what a user may see.
	if f.listIDs, err = parseStringIDs(c.QueryParams()["list_id"]); err != nil {
		return f, echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
	}

	// Fork (matrix polish, integrations MATRIX-POLISH-SPEC D10.2) -- optional, repeatable id (absent =
	// no filter): only those campaigns, ANDed with every filter and the permission scope above.
	if f.ids, err = parseStringIDs(c.QueryParams()["id"]); err != nil {
		return f, echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
	}

	// Fork (naming standard, NAMING-STANDARD-SPEC D2) -- optional lang (absent = no filter): that
	// language plus every campaign with no language. A presentation filter only (the toggle); it
	// intersects with the permission scope and never widens it.
	f.lang = strings.ToLower(strings.TrimSpace(c.QueryParam("lang")))
	if f.lang != "" && !models.IsCampaignLang(f.lang) {
		return f, echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "lang"))
	}

	return f, nil
}

// GetCampaignStatuses (fork, integrations CAMPAIGN-STATUS-FILTER-SPEC D5) handles
// GET /api/campaigns/statuses: per status, how many campaigns GET /api/campaigns would return to
// this user under the same filter params (status, paging and ordering ignored). Only statuses
// with a count above zero. Read-only; no body, template or review data.
func (a *App) GetCampaignStatuses(c echo.Context) error {
	f, err := a.parseCampaignListFilters(c)
	if err != nil {
		return err
	}

	out, err := a.core.CountCampaignStatuses(f.query, f.tags, f.hasAllPerm, f.permittedLists, f.evergreen, f.listIDs, f.ids, f.lang)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// GetCampaigns handles retrieval of campaigns.
func (a *App) GetCampaigns(c echo.Context) error {
	f, err := a.parseCampaignListFilters(c)
	if err != nil {
		return err
	}

	var (
		pg = a.pg.NewFromURL(c.Request().URL.Query())

		status    = c.QueryParams()["status"]
		query     = f.query
		orderBy   = c.FormValue("order_by")
		order     = c.FormValue("order")
		noBody, _ = strconv.ParseBool(c.QueryParam("no_body"))

		// Fork (integrations CAMPAIGN-INSPECT-ROW-SPEC D1) -- opt-in per-row review_state.
		withState, _ = strconv.ParseBool(c.QueryParam("review_state"))
	)

	// Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D5) -- grouped=true returns top-level rows
	// (series, sets, campaigns) carrying their member rows; absent, the response is unchanged (I15).
	// no_audience applies to the member rows exactly as to the ungrouped list (G5 amendment).
	if grouped, _ := strconv.ParseBool(c.QueryParam("grouped")); grouped {
		noAud, _ := strconv.ParseBool(c.QueryParam("no_audience"))
		groups, total, err := a.core.QueryCampaignGroups(query, status, f.tags, orderBy, order, f.hasAllPerm, f.permittedLists, f.evergreen, f.listIDs, f.ids, f.lang, pg.Offset, pg.Limit, noAud)
		if err != nil {
			return err
		}
		for i := range groups {
			if err := a.finishCampaignRows(groups[i].Campaigns, noBody, withState); err != nil {
				return err
			}
		}
		return c.JSON(http.StatusOK, okResp{models.PageResults{
			Query:   query,
			Results: groups,
			Total:   total,
			Page:    pg.Page,
			PerPage: pg.PerPage,
		}})
	}

	// Fork (integrations LIST-AUDIENCE-SPEED-SPEC D2) -- no_audience=true skips only the audience
	// count and marks those rows audience_pending (the Campaigns page then reads them in ONE
	// follow-up GET /api/campaigns?id=..., under this handler's own permission filter); absent or
	// false, the response is unchanged.
	noAudience, _ := strconv.ParseBool(c.QueryParam("no_audience"))

	// Query and retrieve campaigns from the DB.
	res, total, err := a.core.QueryCampaigns(query, status, f.tags, orderBy, order, f.hasAllPerm, f.permittedLists, f.evergreen, f.listIDs, f.ids, f.lang, pg.Offset, pg.Limit, noAudience)
	if err != nil {
		return err
	}

	if err := a.finishCampaignRows(res, noBody, withState); err != nil {
		return err
	}

	// Paginate the response.
	if len(res) == 0 {
		return c.JSON(http.StatusOK, okResp{models.PageResults{Results: []models.Campaign{}}})
	}

	out := models.PageResults{
		Query:   query,
		Results: res,
		Total:   total,
		Page:    pg.Page,
		PerPage: pg.PerPage,
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// finishCampaignRows is the list rows' last step, shared by the ungrouped list and the grouped
// list's member rows (CAMPAIGN-MODE-SPEC D5: a member is exactly the ungrouped list's row).
func (a *App) finishCampaignRows(res models.Campaigns, noBody, withState bool) error {
	// Fork (integrations LIST-START-GLYPH-SPEC D1/D2) -- the review gate's verdict per gated row,
	// computed by the gate's own function and BEFORE the body is stripped (the hash reads it).
	// Fork (integrations CAMPAIGN-INSPECT-ROW-SPEC D1) -- with review_state=true on the request,
	// every non-optin row of every status also carries the verdict's state code (review_state)
	// and, for blocked only, its blocker count; review_passed keeps its draft/paused-only rule.
	if reviewEnabled() {
		for i := range res {
			cm := &res[i]
			if cm.Type == models.CampaignTypeOptin {
				continue
			}
			gated := cm.Status == models.CampaignStatusDraft || cm.Status == models.CampaignStatusPaused
			if !gated && !withState {
				continue
			}
			code, _, blockers, err := a.reviewGateReason(*cm)
			if err != nil {
				return err
			}
			if gated {
				passed := code == reviewStatePassed
				cm.ReviewPassed = &passed
			}
			if withState {
				cm.ReviewState = code
				if code == reviewStateBlocked {
					cm.ReviewBlockers = blockers
				}
				// Fork (integrations INSPECT-EDITED-START-SPEC D2) -- an `edited` row also carries
				// its latest review's job id (review_job): the base of the Campaigns page's start
				// link. A second read on edited rows only; the gate's function is not touched.
				if code == reviewStateEdited {
					st, err := a.core.GetLatestReview(*cm)
					if err != nil {
						return err
					}
					if st.Review != nil {
						cm.ReviewJob = st.Review.JobID
					}
				}
			}
		}
	}

	// Remove the body from the response if requested.
	if noBody {
		for i := range res {
			res[i].Body = ""
			res[i].BodySource.Valid = false
		}
	}
	return nil
}

// GetCampaign handles retrieval of campaigns.
func (a *App) GetCampaign(c echo.Context) error {
	// Get the campaign ID.
	id := getID(c)

	// Check if the user has access to the campaign.
	if err := a.checkCampaignPerm(auth.PermTypeGet, id, c); err != nil {
		return err
	}

	// Get the campaign from the DB.
	out, err := a.core.GetCampaign(id, "", "")
	if err != nil {
		return err
	}

	// Fork (campaign-page audience) -- the same live count the list carries, so the Campaign
	// page's audience box reads one number with the list.
	a.core.FillAudience(&out)

	// Blank out the body if requested.
	noBody, _ := strconv.ParseBool(c.QueryParam("no_body"))
	if noBody {
		out.Body = ""
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// GetCampaignSilentAudience (fork, 60-day opens, integrations SIXTY-DAY-OPENS-SPEC D4) is the live
// preview behind the Campaign page's 60-day opens switch: {skipped, gmail, yahoo}, the audience
// members brand_silent_skips would skip with the toggle on (its stored value ignored) who are not
// Smart Sending skips. Read-only; the campaign GET's permission check, exactly.
func (a *App) GetCampaignSilentAudience(c echo.Context) error {
	id := getID(c)

	if err := a.checkCampaignPerm(auth.PermTypeGet, id, c); err != nil {
		return err
	}

	// Fork (audience select, AUDIENCE-SELECT-SPEC D4) -- the form's audience / language overrides.
	aud, lang, err := audiencePreviewParams(c.QueryParams())
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", err.Error()))
	}

	out, err := a.core.CampaignSilentAudience(id, aud, lang)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// PreviewCampaign renders the HTML preview of a campaign body.
func (a *App) PreviewCampaign(c echo.Context) error {
	// Get the campaign ID.
	id := getID(c)

	// Check if the user has access to the campaign.
	if err := a.checkCampaignPerm(auth.PermTypeGet, id, c); err != nil {
		return err
	}

	var (
		isPost      = c.Request().Method == http.MethodPost
		contentType = c.FormValue("content_type")
		tplID, _    = strconv.Atoi(c.FormValue("template_id"))
	)
	// For visual content, template ID for previewing is irrelevant.
	if contentType == models.CampaignContentTypeVisual || tplID < 1 {
		tplID = 0
	}

	// Get the campaign from the DB for previewing with the `template_body` field.
	camp, err := a.core.GetCampaignForPreview(id, tplID)
	if err != nil {
		return err
	}

	// There's a body in the request to preview instead of the body in the DB.
	if isPost {
		camp.ContentType = contentType
		camp.Body = c.FormValue("body")

		// Fork (multi-language campaigns) -- preview the attribs on screen (lang, preheader),
		// not the last saved ones; the footer conditional reads .Campaign.Attribs.lang.
		if raw := c.FormValue("attribs"); raw != "" {
			var attribs models.JSON
			if err := json.Unmarshal([]byte(raw), &attribs); err != nil {
				return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("subscribers.invalidJSON"))
			}
			camp.Attribs = attribs
		}

		// For visual campaigns, template body from the DB shouldn't be used.
		if contentType == models.CampaignContentTypeVisual {
			camp.TemplateBody = ""
		}
	}

	// Use a dummy campaign ID to prevent views and clicks from {{ TrackView }}
	// and {{ TrackLink }} being registered on preview.
	camp.UUID = dummySubscriber.UUID
	if err := camp.CompileTemplate(a.manager.TemplateFuncs(&camp)); err != nil {
		a.log.Printf("error compiling template: %v", err)
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("templates.errorCompiling", "error", err.Error()))
	}

	// Render the message body.
	msg, err := a.manager.NewCampaignMessage(&camp, dummySubscriber)
	if err != nil {
		a.log.Printf("error rendering message: %v", err)
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("templates.errorRendering", "error", err.Error()))
	}

	// Plaintext headers for plain body.
	if camp.ContentType == models.CampaignContentTypePlain {
		return c.String(http.StatusOK, string(msg.Body()))
	}

	return sandboxedHTML(c, previewCSP, string(msg.Body()))
}

// PreviewCampaignArchive renders the public campaign archives page.
func (a *App) PreviewCampaignArchive(c echo.Context) error {
	// Get the campaign ID.
	id := getID(c)

	// Check if the user has access to the campaign.
	if err := a.checkCampaignPerm(auth.PermTypeGet, id, c); err != nil {
		return err
	}

	// Fetch the campaign body from the DB.
	tplID, _ := strconv.Atoi(c.FormValue("template_id"))
	camp, err := a.core.GetCampaignForPreview(id, tplID)
	if err != nil {
		return err
	}

	camp.ArchiveMeta = json.RawMessage([]byte(c.FormValue("archive_meta")))

	// "Compile" the campaign template with appropriate data.
	res, err := a.compileArchiveCampaigns([]models.Campaign{camp})
	if err != nil {
		return c.Render(http.StatusInternalServerError, tplMessage,
			makeMsgTpl(a.i18n.T("public.errorTitle"), "", a.i18n.Ts("public.errorFetchingCampaign")))
	}

	// Render the campaign body.
	out := res[0].Campaign
	msg, err := a.manager.NewCampaignMessage(out, res[0].Subscriber)
	if err != nil {
		a.log.Printf("error rendering campaign: %v", err)
		return c.Render(http.StatusInternalServerError, tplMessage,
			makeMsgTpl(a.i18n.T("public.errorTitle"), "", a.i18n.Ts("public.errorFetchingCampaign")))
	}

	return sandboxedHTML(c, previewCSP, string(msg.Body()))
}

// CampaignContent handles campaign content (body) format conversions.
func (a *App) CampaignContent(c echo.Context) error {
	var camp campContentReq
	if err := c.Bind(&camp); err != nil {
		return err
	}

	// Convert formats, eg: markdown to HTML.
	out, err := camp.ConvertContent(camp.From, camp.To)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// CreateCampaign handles campaign creation.
// Newly created campaigns are always drafts.
func (a *App) CreateCampaign(c echo.Context) error {
	var o campReq
	if err := c.Bind(&o); err != nil {
		return err
	}

	// Filter lists against the current user's permitted lists.
	user := auth.GetUser(c)
	o.ListIDs = user.FilterListsByPerm(auth.PermTypeGet|auth.PermTypeManage, o.ListIDs)

	// If the campaign's 'opt-in', prepare a default message.
	switch o.Type {
	case models.CampaignTypeOptin:
		op, err := a.makeOptinCampaignMessage(o)
		if err != nil {
			return err
		}
		o = op
	case "":
		o.Type = models.CampaignTypeRegular
	}

	if o.Messenger == "" {
		o.Messenger = "email"
	}

	// Validate.
	if c, err := a.validateCampaignFields(o); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	} else {
		o = c
	}
	// Fork (FINAL-QUEUE-GUARD-SPEC D1) -- beside the field validation, not inside it: the test
	// send also runs validateCampaignFields and must stay untouched.
	if err := a.refuseFinalQueue(o.Evergreen, o.ListIDs); err != nil {
		return err
	}
	// Fork (naming standard, NAMING-STANDARD-SPEC D3 §4.3) -- the name rule on create (a clone is a
	// create), beside the field validation for the same reason; the name is stored trimmed.
	o.Name = strings.TrimSpace(o.Name)
	if err := a.nameRuleErr(models.NameKindCampaign, o.Name, "", ""); err != nil {
		return err
	}

	if o.ArchiveTemplateID.Valid && o.ArchiveTemplateID.Int != 0 {
		o.ArchiveTemplateID = o.TemplateID
	}

	out, err := a.core.CreateCampaign(o.Campaign, o.ListIDs, o.MediaIDs)
	if err != nil {
		return err
	}

	// Fork (smart sending, SMART-SENDING-SPEC §6a item 10) -- the create response carries the same
	// effective fields as every other served campaign (audience, audience_skipped, smart_sending);
	// without this the zero value read as a false "off" on that one response.
	a.core.FillAudience(&out)

	return c.JSON(http.StatusOK, okResp{out})
}

// UpdateCampaign handles campaign modification.
// Campaigns that are done cannot be modified.
func (a *App) UpdateCampaign(c echo.Context) error {
	// Get the campaign ID.
	id := getID(c)

	// Check if the user has access to the campaign.
	if err := a.checkCampaignPerm(auth.PermTypeManage, id, c); err != nil {
		return err
	}

	// Retrieve the campaign from the DB.
	cm, err := a.core.GetCampaign(id, "", "")
	if err != nil {
		return err
	}

	if !canEditCampaign(cm.Status) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.cantUpdate"))
	}

	// Fork (campaign review, CAMPAIGN-INSPECT-SPEC D6) -- the stored row and its bundle hash, taken
	// before attribs are cleared below, for the scheduled-campaign save rule (reviewGuardOnEdit).
	storedCamp := cm
	storedHash := core.CampaignBundleHash(cm)

	// Fork (multi-language campaigns) -- the stored language, read before attribs are cleared
	// below, for the started-campaign lock after binding.
	prevLang := cm.Lang()

	// Clear attribs to avoid merging old and new values as json.Unmarshal in JSON.scan() merges maps,
	// merging values already in the DB and incoming values. If this is nil, the DB value is kept
	// (fork -- update-campaign COALESCEs a NULL bind; upstream wrote JSON null and wiped it).
	cm.Attribs = nil

	// Read the incoming params into the existing campaign fields from the DB.
	// This allows updating of values that have been sent whereas fields
	// that are not in the request retain the old values.
	o := campReq{Campaign: cm}
	if err := c.Bind(&o); err != nil {
		return err
	}

	// Filter lists against the current user's permitted lists.
	user := auth.GetUser(c)
	o.ListIDs = user.FilterListsByPerm(auth.PermTypeGet|auth.PermTypeManage, o.ListIDs)

	if c, err := a.validateCampaignFields(o); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	} else {
		o = c
	}
	// Fork (FINAL-QUEUE-GUARD-SPEC D1) -- the incoming evergreen flag and lists (the bind starts
	// from the stored row, so an absent flag keeps the stored one).
	if err := a.refuseFinalQueue(o.Evergreen, o.ListIDs); err != nil {
		return err
	}
	// Fork (naming standard, NAMING-STANDARD-SPEC D3 §4.3) -- only a CHANGED name is judged (an
	// unchanged longer name stays valid until renamed); a changed one is stored trimmed. The
	// former-name rule runs in core.UpdateCampaign's transaction.
	if o.Name != cm.Name {
		o.Name = strings.TrimSpace(o.Name)
		if o.Name != cm.Name {
			if err := a.nameRuleErr(models.NameKindCampaign, o.Name, "", ""); err != nil {
				return err
			}
		}
	}

	// Fork (evergreen) -- once a campaign has started, its evergreen flag and its lists
	// are frozen (a paused evergreen flipped to regular would blast the whole list on
	// resume; a swapped list would welcome its whole post-watermark membership).
	if core.EvergreenLockedChange(cm, o.Evergreen, o.ListIDs) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.evergreenLocked"))
	}
	// Fork (LIST-GRID-SPEC D11) -- a regular campaign's language cannot be cleared: attribs that
	// arrive without one get the stored one back. BEFORE the lock check below, or a started
	// campaign's unrelated save (the form posts attribs without the key) would 400 as a
	// language change. cm.Type is the stored type -- update-campaign never writes it.
	o.Attribs = core.KeepCampaignLang(cm.Type, prevLang, o.Attribs)

	// Fork (multi-language campaigns) -- the language is frozen once started (the checkpoint
	// window was computed for the old population). Clone to change it.
	if core.LangLockedChange(cm, prevLang, o.Attribs) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.langLocked"))
	}

	// Fork (footer guard) -- a scheduled or paused campaign sends again with no further
	// guarded status transition, so the edit itself is the guarded event. Pre-persist:
	// a refusal leaves the last compliant version stored. Checked on the INCOMING body,
	// not the stored one.
	if manager.FooterGuardOnUpdate(cm.Status) {
		if err := a.footerGuardOnEdit(id, o); err != nil {
			return err
		}
	}

	// Fork (campaign review, D6 save-path rule) -- beside the footer guard: while the gate is on, a
	// scheduled campaign's save that changes its bundle hash is refused (Unschedule first).
	if err := a.reviewGuardOnEdit(storedCamp, storedHash, o); err != nil {
		return err
	}

	// Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D3 (b)/D4) -- an implicit unschedule is
	// recorded by the session's user.
	out, err := a.core.UpdateCampaign(id, o.Campaign, o.ListIDs, o.MediaIDs, campaignActor(c))
	if err != nil {
		return err
	}

	// Ephemeral send-quality warnings on the saved state (Gmail clip size, embed lint),
	// plus the zero-width-character nudge on the saved subject/preheader (I9).
	out.Warnings = append(a.campaignWarningsByID(id), a.zeroWidthWarnings(&out)...)

	// Fork (campaign-page audience) -- the page replaces its campaign with this response,
	// so it carries the live count too (recomputed: a save can change the lists).
	a.core.FillAudience(&out)

	return c.JSON(http.StatusOK, okResp{out})
}

// UpdateCampaignStatus handles campaign status modification.
func (a *App) UpdateCampaignStatus(c echo.Context) error {
	// Get the campaign ID.
	id := getID(c)

	// Check if the user has access to the campaign.
	if err := a.checkCampaignPerm(auth.PermTypeManage, id, c); err != nil {
		return err
	}

	req := struct {
		Status string `json:"status"`
	}{}
	if err := c.Bind(&req); err != nil {
		return err
	}

	// Fork (LIST-GRID-SPEC D11) -- a language-less regular campaign can enter neither running
	// nor scheduled (the scheduler starts a scheduled one with no further handler). First,
	// because it is the cheapest refusal and names the field. core enforces the same rule.
	if req.Status == models.CampaignStatusRunning || req.Status == models.CampaignStatusScheduled {
		cm, err := a.core.GetCampaign(id, "", "")
		if err != nil {
			return err
		}
		if core.LangRequiredForStatus(cm, req.Status) {
			return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.langRequired"))
		}
		// Fork (FINAL-QUEUE-GUARD-SPEC D1) -- the STORED campaign's lists, so a campaign saved
		// before the guard, or whose list was tagged later, is refused here. Before the DB write.
		if err := a.refuseFinalQueue(cm.Evergreen, core.CampaignListIDs(cm)); err != nil {
			return err
		}
	}

	// Fork (footer guard) -- refuse a start or a schedule whose rendered body carries no
	// unsubscribe link (or is missing required footer content). BEFORE the DB write: the
	// refusal must leave the campaign in its previous status, not merely report on one
	// already dispatched. Resumes and automation restarts are never guarded.
	if err := a.footerGuardOnStatus(id, req.Status); err != nil {
		return err
	}

	// Fork (campaign review, CAMPAIGN-INSPECT-SPEC D6) -- Start, Schedule and Resume need a passing
	// inspection of the CURRENT bundle hash while app.review_url is set. After the footer guard,
	// before the link checks and the DB write; the Campaigns list's glyphs hit this same handler.
	if err := a.reviewGate(id, req.Status); err != nil {
		return err
	}

	// Fork (click tracking, CLICK-TRACKING-SPEC D11) -- personalized-link expression checks,
	// BEFORE the status changes: a parse failure refuses the start (every click would fall
	// back); the rest are warnings attached below.
	var linkWarnings []string
	if req.Status == models.CampaignStatusRunning || req.Status == models.CampaignStatusScheduled {
		w, err := a.checkLinkExpressions(id)
		if err != nil {
			return err
		}
		linkWarnings = w
	}

	// Update the campaign status in the DB.
	// Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D3 (a)/D4) -- recorded by the session's
	// user (never a request field), atomically with the change. Every guard above has run first.
	out, err := a.core.UpdateCampaignStatus(id, req.Status, campaignActor(c))
	if err != nil {
		return err
	}

	// If the campaign is being stopped, send the signal to the manager to stop it in flight.
	if req.Status == models.CampaignStatusPaused || req.Status == models.CampaignStatusCancelled {
		a.manager.StopCampaign(id)
	}

	// Ephemeral send-quality warnings when the campaign is actually being dispatched
	// (started or scheduled): the render checks, plus the preheader adoption nudge —
	// empty stays allowed (transactional-style sends may not want one), it just warns.
	if req.Status == models.CampaignStatusRunning || req.Status == models.CampaignStatusScheduled {
		w := a.campaignWarningsByID(id)
		if out.Preheader() == "" {
			w = append(w, manager.WarnNoPreheader)
		}
		// Fork (CAMPAIGN-52-HARDENING I9) -- zero-width characters in the subject/preheader
		// fields (never the body). Warns; Start proceeds.
		w = append(w, a.zeroWidthWarnings(&out)...)
		// Fork (multi-language campaigns) -- a language-scoped broadcast with nobody to send
		// to would otherwise finish instantly with sent 0 and nothing saying why. Warns, never
		// blocks. Evergreens are skipped (their audience is future joiners).
		// Fork (smart sending, SMART-SENDING-SPEC D3) -- the same count's skipped share: a reminder
		// toast when Smart Sending would skip anyone if it went out now (the number is also on the
		// page). warnNoLangAudience keeps reading the raw total.
		if !out.Evergreen {
			if aud, err := a.core.CampaignLangAudience(id); err != nil {
				a.log.Printf("error counting language audience for campaign %d: %v", id, err)
			} else {
				if lang := out.Lang(); lang != "" && aud.Total == 0 {
					w = append(w, a.i18n.Ts("campaigns.warnNoLangAudience", "lang", models.SendLangCode(lang)))
				}
				// Fork (audience select, AUDIENCE-SELECT-SPEC D5; was the charity toast) -- To send is 0
				// because nobody in the list's audience is a member of the campaign's Audience (an
				// audience set, the list's audience not empty).
				if audienceEmptyWarning(aud) {
					w = append(w, a.i18n.T("campaigns.warnAudienceEmpty"))
				}
				if aud.Skipped > 0 {
					w = append(w, a.i18n.Ts("campaigns.warnSmartSkip", "n", strconv.Itoa(aud.Skipped)))
				}
				// Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- the toggle's share, its own toast, so
				// the two toasts together are the claim's total.
				// Fork (promo series, PROMO-SERIES-SPEC D5) -- the purchased share and a stale feed on an
				// applicable campaign, here so an API or scheduled start gets them too.
				if aud.PurchasedSkipped > 0 {
					w = append(w, a.i18n.Ts("campaigns.warnPurchasedSkip", "n", strconv.Itoa(aud.PurchasedSkipped)))
				}
				if aud.PromoStale {
					w = append(w, a.i18n.T("campaigns.warnPromoFeedStale"))
				}
				if aud.SilentSkipped > 0 {
					w = append(w, a.i18n.Ts("campaigns.warnSilentSkip", "n", strconv.Itoa(aud.SilentSkipped)))
				}
			}
		}
		w = append(w, linkWarnings...)
		out.Warnings = w
	}

	// Fork (campaign-page audience) -- same as UpdateCampaign: the page keeps this response
	// (an Unschedule lands back on a draft that still wants its count).
	a.core.FillAudience(&out)

	return c.JSON(http.StatusOK, okResp{out})
}

// UpdateCampaignArchive handles campaign status modification.
func (a *App) UpdateCampaignArchive(c echo.Context) error {
	id := getID(c)

	// Check if the user has access to the campaign.
	if err := a.checkCampaignPerm(auth.PermTypeManage, id, c); err != nil {
		return err
	}

	req := struct {
		Archive     bool        `json:"archive"`
		TemplateID  int         `json:"archive_template_id"`
		Meta        models.JSON `json:"archive_meta"`
		ArchiveSlug string      `json:"archive_slug"`
	}{}
	if err := c.Bind(&req); err != nil {
		return err
	}

	if req.ArchiveSlug != "" {
		// Format the slug to be alpha-numeric-dash.
		s := strings.ToLower(req.ArchiveSlug)
		s = strings.TrimSpace(reSlug.ReplaceAllString(s, " "))
		s = regexpSpaces.ReplaceAllString(s, "-")
		req.ArchiveSlug = s
	}

	if err := a.core.UpdateCampaignArchive(id, req.Archive, req.TemplateID, req.Meta, req.ArchiveSlug); err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{req})
}

// DeleteCampaign handles campaign deletion.
// Only scheduled campaigns that have not started yet can be deleted.
func (a *App) DeleteCampaign(c echo.Context) error {
	// Get the campaign ID.
	id := getID(c)

	// Check if the user has access to the campaign.
	if err := a.checkCampaignPerm(auth.PermTypeManage, id, c); err != nil {
		return err
	}

	// Delete the campaign from the DB.
	// Fork (campaign action log, D3 (d)) -- the delete and its row are one statement.
	gone, err := a.core.DeleteCampaign(id, campaignActor(c))
	if err != nil {
		return err
	}

	// Fork (integrations LANGUAGE-CLONE-CLEANUP-SPEC D1/D3) -- what Language clone stored for it;
	// never fails the delete.
	a.cleanupDeletedCampaigns(gone)

	return c.JSON(http.StatusOK, okResp{true})
}

// parseEvergreenParam reads the fork's optional `evergreen` query param on
// GET/DELETE /api/campaigns. "" (absent) returns nil (no filter); any other
// value must parse as a bool, otherwise a 400 is returned.
func (a *App) parseEvergreenParam(c echo.Context) (*bool, error) {
	v := c.QueryParam("evergreen")
	if v == "" {
		return nil, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return nil, echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("globals.messages.invalidData"))
	}
	return &b, nil
}

// DeleteCampaigns deletes multiple campaigns by IDs or by query.
func (a *App) DeleteCampaigns(c echo.Context) error {
	// Get the authenticated user.
	user := auth.GetUser(c)

	var (
		hasAllPerm     = user.HasPerm(auth.PermCampaignsManageAll)
		permittedLists []int
	)

	if !hasAllPerm {
		// Either the user has campaigns:manage_all permissions and can manage all campaigns,
		// or the campaigns are filtered by the lists the user has get|manage access to.
		hasAllPerm, permittedLists = user.GetPermittedLists(auth.PermTypeGet | auth.PermTypeManage)
	}

	var (
		ids   []int
		query string
		all   bool
	)

	// Check for IDs in query params.
	if len(c.Request().URL.Query()["id"]) > 0 {
		var err error
		ids, err = parseStringIDs(c.Request().URL.Query()["id"])
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest,
				a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
		}
	} else {
		// Check for query param.
		query = strings.TrimSpace(c.FormValue("query"))
		all = c.FormValue("all") == "true"
	}

	// Validate that either IDs or query is provided.
	if len(ids) == 0 && (query == "" && !all) {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", "id or query required"))
	}

	// Fork (evergreen) -- the by-query delete carries the list page's scope so a
	// "select all" on Broadcasts never deletes the automations (or vice versa).
	evergreen, err := a.parseEvergreenParam(c)
	if err != nil {
		return err
	}

	// Delete the campaigns from the DB.
	// Fork (campaign action log, D3 (d)) -- one `delete` row per deleted campaign, same statement.
	gone, err := a.core.DeleteCampaigns(ids, query, hasAllPerm, permittedLists, evergreen, campaignActor(c))
	if err != nil {
		return err
	}

	// Fork (integrations LANGUAGE-CLONE-CLEANUP-SPEC D1/D3) -- as DeleteCampaign.
	a.cleanupDeletedCampaigns(gone)

	return c.JSON(http.StatusOK, okResp{true})
}

// GetRunningCampaignStats returns stats of a given set of campaign IDs.
func (a *App) GetRunningCampaignStats(c echo.Context) error {
	// Get the running campaign stats from the DB.
	out, err := a.core.GetRunningCampaignStats()
	if err != nil {
		return err
	}

	if len(out) == 0 {
		return c.JSON(http.StatusOK, okResp{[]struct{}{}})
	}

	// Compute rate.
	for i, c := range out {
		if c.Started.Valid && c.UpdatedAt.Valid {
			diff := max(int(c.UpdatedAt.Time.Sub(c.Started.Time).Minutes()), 1)

			rate := c.Sent / diff
			if rate > c.Sent || rate > c.ToSend {
				rate = c.Sent
			}

			// Rate since the starting of the campaign.
			out[i].NetRate = rate

			// Realtime running rate over the last minute.
			out[i].Rate = a.manager.GetCampaignStats(c.ID).SendRate
		}
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// TestCampaign handles the sending of a campaign message to
// arbitrary subscribers for testing.
func (a *App) TestCampaign(c echo.Context) error {
	// Get the campaign ID.
	id := getID(c)

	// Check if the user has access to the campaign.
	if err := a.checkCampaignPerm(auth.PermTypeManage, id, c); err != nil {
		return err
	}

	// Get and validate fields.
	var req campReq
	if err := c.Bind(&req); err != nil {
		return err
	}

	// Validate.
	if c, err := a.validateCampaignFields(req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	} else {
		req = c
	}
	if len(req.SubscriberEmails) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.noSubsToTest"))
	}

	// Sanitize subscriber e-mails.
	for i := range req.SubscriberEmails {
		req.SubscriberEmails[i] = strings.ToLower(strings.TrimSpace(req.SubscriberEmails[i]))
	}

	// Get the subscribers from the DB by their e-mails.
	subs, err := a.core.GetSubscribersByEmail(req.SubscriberEmails)
	if err != nil {
		return err
	}

	// Count BEFORE the permission filter below, which reuses this slice's backing array.
	numResolved := len(subs)

	// Exclude subscribers from lists that the user doesn't have access to.
	user := auth.GetUser(c)
	validSubs := subs[:0]
	for _, s := range subs {
		if err := a.hasSubPerm(user, []int{s.ID}); err != nil {
			// A denial drops the subscriber. Anything else (a DB failure) fails the whole test
			// send before any message goes out, rather than misreporting the address as not a
			// subscriber (TEST-SEND-WARNINGS-SPEC D7).
			if isPermDenied(err) {
				continue
			}
			a.log.Printf("campaign %d test send: permission check failed for subscriber %d: %v", id, s.ID, err)
			return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("campaigns.testTempError"))
		}
		validSubs = append(validSubs, s)
	}
	subs = validSubs

	// Computed on the final subs slice, after the filter above has reused the backing array.
	skipped := skippedTestAddresses(req.SubscriberEmails, subs)

	// A test send drops recipients silently, and NOTHING server-side records it. Confirmed twice:
	// once as the total case (a UI test send produced no send at all, while the same campaign and
	// recipient driven over the API delivered normally) and once as the partial case (a UI test
	// send to TWO addresses produced exactly ONE send). The loop below is synchronous and its only
	// log statement sits in the failure branch, so a successful send is never recorded and a
	// shortened recipient list leaves no trace whatsoever.
	//
	// The DISCREPANCY BETWEEN THESE THREE COUNTS IS THE DIAGNOSIS: requested is what the browser
	// actually posted (a Buefy taginput only commits an address on Enter/comma/Tab, so "typed two,
	// sent one" shows up here), resolved is what existed in `subscribers`, and permitted is what
	// survived list permissions.
	//
	// Bounded on purpose: fine for a handful of test addresses, not a PII firehose at audience
	// scale. Test sends are the only caller.
	a.log.Printf("campaign %d test send: requested=%d resolved=%d permitted=%d addresses=%s",
		id, len(req.SubscriberEmails), numResolved, len(subs), truncateList(req.SubscriberEmails, 10))

	// No subscribers: name the skipped addresses (D3). The fallback is reached only when every
	// requested address is blank (["", "  "] passes the length guard above and sanitizes to
	// nothing; the UI never posts one) -- kept so the 400 never carries an empty message.
	if len(subs) == 0 {
		if msg := a.testSkipMessage(skipped, true); msg != "" {
			return echo.NewHTTPError(http.StatusBadRequest, msg)
		}
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.noKnownSubsToTest"))
	}

	// Get the campaign from the DB for previewing.
	tplID, _ := strconv.Atoi(c.FormValue("template_id"))
	camp, err := a.core.GetCampaignForPreview(id, tplID)
	if err != nil {
		return err
	}

	// Override certain values from the DB with incoming values.
	camp.Name = req.Name
	// Fork (TEST-SUBJECT-PREFIX-SPEC D1): the sent test message's subject carries testSubjectPrefix.
	// Applied here, once, on the local copy -- never inside sendTestMessage (every recipient shares
	// camp, so it would prefix again per recipient) and never stored (D4).
	camp.Subject = testSubject(req.Subject)
	camp.FromEmail = req.FromEmail
	camp.Body = req.Body
	camp.AltBody = req.AltBody
	camp.Messenger = req.Messenger
	camp.ContentType = req.ContentType
	camp.Headers = req.Headers
	// Attribs carry the preheader, which should test-send as edited (like the subject),
	// not as last saved. nil-guarded so API callers that omit attribs keep the DB value.
	if req.Attribs != nil {
		camp.Attribs = req.Attribs
	}
	camp.TemplateID = req.TemplateID
	for _, id := range req.MediaIDs {
		if id > 0 {
			camp.MediaIDs = append(camp.MediaIDs, int64(id))
		}
	}

	// Ephemeral send-quality warnings on the posted payload, computed BEFORE the send
	// loop — sendTestMessage's LoadInlineImages rewrites data-embed imgs to cid: in
	// place, which would hide them from the embed lint. The test send is the earliest
	// point a campaign is rendered on the real payload, so this is the earliest catch.
	warnings := a.renderWarnings(camp)

	// Skipped test addresses lead the warnings: they are about the send, not its content (D8).
	if msg := a.testSkipMessage(skipped, false); msg != "" {
		warnings = append([]string{msg}, warnings...)
	}

	// Send the test messages.
	for _, s := range subs {
		sub := s

		if err := a.sendTestMessage(sub, &camp); err != nil {
			a.log.Printf("error sending test message to %s: %v", sub.Email, err)
			return echo.NewHTTPError(http.StatusInternalServerError,
				a.i18n.Ts("campaigns.errorSendTest", "error", err.Error()))
		}

		// Per-recipient success. Without this only failures are recorded, so a send that
		// silently never happened is indistinguishable from one that worked.
		a.log.Printf("campaign %d test send: sent to %s (subscriber %d)", id, sub.Email, sub.ID)
	}

	return c.JSON(http.StatusOK, okResp{struct {
		Warnings []string `json:"warnings"`
	}{warnings}})
}

// truncateList renders at most n items of a string slice for logging, reporting how many were
// elided. Keeps the test-send diagnostics above bounded.
func truncateList(items []string, n int) string {
	if len(items) <= n {
		return strings.Join(items, ", ")
	}

	return fmt.Sprintf("%s (+%d more)", strings.Join(items[:n], ", "), len(items)-n)
}

// testSubjectPrefix marks a test send's subject line. A constant, not an i18n string: the marker
// reads the same in every locale and every log. ASCII only, and NOT square-bracketed: Gmail hides
// a leading [tag] in its conversation list on any message carrying List-Unsubscribe (every
// listmonk send), so "[TEST] " was invisible where it mattered most. (Fork, TEST-SUBJECT-PREFIX-SPEC D2.)
const testSubjectPrefix = "TEST: "

// testSubject returns s with testSubjectPrefix prepended, or s unchanged when it already begins
// with the prefix (exact, case-sensitive, no trimming). A plain literal ahead of the subject
// template, so templated subjects compile as before. (Fork, TEST-SUBJECT-PREFIX-SPEC D1/D3.)
func testSubject(s string) string {
	if strings.HasPrefix(s, testSubjectPrefix) {
		return s
	}

	return testSubjectPrefix + s
}

// skippedTestAddresses returns the requested addresses no permitted subscriber matched: each
// once, in request order, blanks ignored. requested is already lowercased and trimmed.
// (Fork, TEST-SEND-WARNINGS-SPEC D6.)
func skippedTestAddresses(requested []string, sent models.Subscribers) []string {
	matched := make(map[string]bool, len(sent))
	for _, s := range sent {
		matched[strings.ToLower(s.Email)] = true
	}

	var out []string
	seen := make(map[string]bool, len(requested))
	for _, e := range requested {
		if e == "" || matched[e] || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}

	return out
}

// testSkipMessage renders the D2 sentence for skipped addresses, or "" when there are none.
// allSkipped selects the nothing-sent wording. Plain text (D4); at most 10 names (D5).
// T + ReplaceAll, never Ts: Ts would translate a {key} expression inside an address.
func (a *App) testSkipMessage(skipped []string, allSkipped bool) string {
	if len(skipped) == 0 {
		return ""
	}

	key := "campaigns.testSkipped"
	if allSkipped {
		key = "campaigns.testNoneSent"
	}

	return strings.ReplaceAll(a.i18n.T(key), "{emails}", truncateList(skipped, 10))
}

// isPermDenied reports whether a hasSubPerm error is a permission denial (HTTP 403) rather
// than a failure to check (D7).
func isPermDenied(err error) bool {
	var he *echo.HTTPError
	return errors.As(err, &he) && he != nil && he.Code == http.StatusForbidden
}

// GetCampaignViewAnalytics retrieves view counts for a campaign.
func (a *App) GetCampaignViewAnalytics(c echo.Context) error {
	ids, err := parseStringIDs(c.Request().URL.Query()["id"])
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
	}

	if len(ids) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.missingFields", "name", "`id`"))
	}

	// Ensure the user has access to campaigns via lists. Fork (brand roles, integrations
	// listmonk/BRAND-ROLES-SPEC D3) -- the analytics check (AnalyticsScope), never
	// checkCampaignPerm, which also gates campaign content and writes.
	for _, id := range ids {
		if err := a.checkCampaignAnalyticsPerm(id, c); err != nil {
			return err
		}
	}

	var (
		typ  = c.Param("type")
		from = c.QueryParams().Get("from")
		to   = c.QueryParams().Get("to")
	)
	if !strHasLen(from, 10, 30) || !strHasLen(to, 10, 30) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("analytics.invalidDates"))
	}

	// Fork (location stats, LOCATION-STATS-SPEC D7) -- views and clicks per country. After the
	// permission loop and date validation above, so it inherits both unchanged.
	if typ == "countries" {
		out, err := a.core.GetCampaignAnalyticsCountries(ids, from, to)
		if err != nil {
			return err
		}

		return c.JSON(http.StatusOK, okResp{out})
	}

	// Fork (client stats, integrations CLIENT-STATS-SPEC D5) -- views and clicks per email-client
	// token, the countries pattern: after the permission loop and date validation, inheriting both.
	if typ == "clients" {
		out, err := a.core.GetCampaignAnalyticsClients(ids, from, to)
		if err != nil {
			return err
		}

		return c.JSON(http.StatusOK, okResp{out})
	}

	// Campaign link stats.
	if typ == "links" {
		out, err := a.core.GetCampaignAnalyticsLinks(ids, typ, from, to)
		if err != nil {
			return err
		}

		return c.JSON(http.StatusOK, okResp{out})
	}

	// Fork (shop-link attribution, integrations SHOP-LINK-ATTRIBUTION-SPEC D4) -- shop-link clicks
	// per stored kind, beside links: after the permission loop and date validation, inheriting both.
	if typ == "shop_links" {
		out, err := a.core.GetCampaignAnalyticsShopLinks(ids, from, to)
		if err != nil {
			return err
		}

		return c.JSON(http.StatusOK, okResp{out})
	}

	// Fork (integrations GMAIL-GAP-SPEC D5) -- per campaign, the Gmail and Yahoo/AOL recipients and
	// proxy openers (views in [from, to]) with the stored gap thresholds, the shop_links pattern:
	// after the permission loop and date validation, inheriting both. Counts only, no subscriber data.
	if typ == "gmail_gap" {
		out, err := a.core.GetCampaignAnalyticsGmailGap(ids, from, to)
		if err != nil {
			return err
		}

		return c.JSON(http.StatusOK, okResp{out})
	}

	// Fork (campaign conversions, integrations CAMPAIGN-CONVERSIONS-SPEC D7) -- per campaign, the
	// stored Tracked and Matched orders and sales in [from, to] (NULL = not covered), the countries
	// pattern: after the permission loop and date validation, inheriting both. Aggregates only, no
	// subscriber data.
	if typ == "conversions" {
		out, err := a.core.GetCampaignAnalyticsConversions(ids, from, to)
		if err != nil {
			return err
		}

		return c.JSON(http.StatusOK, okResp{out})
	}

	// Fork (campaign conversions, 2026-10-29) -- the orders behind those totals, the Conversions
	// card's drill-down and CSV. Same place, so the same permission loop and date check.
	if typ == "conversion_orders" {
		out, err := a.core.GetCampaignConversionOrders(ids, from, to)
		if err != nil {
			return err
		}

		return c.JSON(http.StatusOK, okResp{out})
	}

	// Get the analytics numbers from the DB for the campaigns.
	out, err := a.core.GetCampaignAnalyticsCounts(ids, typ, from, to)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// Fork (brand analytics, BRAND-ANALYTICS-SPEC D3) -- the Campaign Analytics picker's page cap.
const (
	analyticsPickerPerPage    = 20
	analyticsPickerMaxPerPage = 50
)

// checkCampaignAnalyticsPerm (fork, brand roles, integrations listmonk/BRAND-ROLES-SPEC D3) is the
// per-campaign ANALYTICS read check: campaigns:get_all, else blanket list access, else the campaign
// must have a list in the user's AnalyticsScope (get|manage lists plus the analytics-level ones);
// otherwise the 403 checkCampaignPerm's get branch returns. checkCampaignPerm itself is NOT an
// analytics site and stays get|manage-only: it gates campaign content and every campaign write.
func (a *App) checkCampaignAnalyticsPerm(id int, c echo.Context) error {
	user := auth.GetUser(c)
	if user.HasPerm(auth.PermCampaignsGetAll) {
		return nil
	}

	hasAll, ids := user.AnalyticsScope()
	if hasAll {
		return nil
	}
	ok, err := a.core.CampaignHasLists(id, ids)
	if err != nil {
		return err
	}
	if !ok {
		return echo.NewHTTPError(http.StatusForbidden,
			a.i18n.Ts("globals.messages.permissionDenied", "name", auth.PermCampaignsGet))
	}
	return nil
}

// GetAnalyticsCampaigns (fork, brand analytics, BRAND-ANALYTICS-SPEC D3/D4/D11) is the Campaign
// Analytics picker: GET /api/analytics/campaigns behind campaigns:get_analytics, for every user
// (search and the ?id= prefill). Scoped by the rule GetCampaigns and checkCampaignPerm use (D2),
// so it never offers a campaign the analytics endpoint would refuse. Repeatable id returns the
// permitted subset of those ids (unpermitted/unknown silently absent; query and per_page ignored);
// otherwise query + per_page (default 20, max 50). Analytics-only users see started campaigns only.
func (a *App) GetAnalyticsCampaigns(c echo.Context) error {
	user := auth.GetUser(c)

	ids, err := parseStringIDs(c.QueryParams()["id"])
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
	}

	allCampaigns, permittedLists, fullLists := analyticsCampaignScope(user)

	// Fork (global brand, integrations GLOBAL-BRAND-SPEC D9) -- optional, repeatable list_id: the
	// global brand's effective list set, a separate scope ANDed with the permission scoping above
	// (a get_all user still reads every campaign, but sees only the scope's). The ?id= prefill is
	// never filtered by it (S4: a record outside the brand opens with a notice), so it is ignored
	// with ids, as query and per_page are.
	scopeLists, err := parseStringIDs(c.QueryParams()["list_id"])
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
	}

	// Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D5/D7) -- optional tag, ignored with ids exactly as
	// list_id is: the ?id= prefill is never filtered.
	tag, err := a.tagFor(c.QueryParams())
	if err != nil {
		return err
	}

	query := ""
	perPage := analyticsPickerPerPage
	if len(ids) == 0 {
		query = strings.TrimSpace(c.QueryParam("query"))
		if n, err := strconv.Atoi(c.QueryParam("per_page")); err == nil && n > 0 {
			perPage = min(n, analyticsPickerMaxPerPage)
		}
	} else {
		scopeLists, tag = nil, ""
	}

	// Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D6) -- grouped=true in search mode returns
	// top-level rows (series, sets, campaigns) with their members' picker rows, per_page limiting
	// top-level rows; the ?id= prefill ignores it and returns campaigns as before.
	if grouped, _ := strconv.ParseBool(c.QueryParam("grouped")); grouped && len(ids) == 0 {
		groups, err := a.core.QueryAnalyticsCampaignGroups(query, allCampaigns, permittedLists, isAnalyticsOnly(user), fullLists, perPage, scopeLists, tag)
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, okResp{groups})
	}

	out, err := a.core.QueryAnalyticsCampaigns(ids, query, allCampaigns, permittedLists, isAnalyticsOnly(user), fullLists, perPage, scopeLists, tag)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// analyticsCampaignScope (fork, brand analytics, BRAND-ANALYTICS-SPEC D2/D3) is the permission half
// of the Campaign Analytics scoping: campaigns:get_all (or blanket list access) reads every
// campaign, otherwise the campaigns on the permitted (get or manage) lists. The picker and the
// Campaign Matrix (integrations CAMPAIGN-MATRIX-SPEC D10) both derive their scope here -- one rule.
//
// Fork (brand roles, integrations listmonk/BRAND-ROLES-SPEC D3) -- the permitted lists are the
// AnalyticsScope (get|manage lists plus the analytics-level ones), and full is the get|manage half
// alone: a campaign none of whose lists is in full (reached only through analytics-level lists) is
// offered only once started (S4), whatever the user's role.
func analyticsCampaignScope(user auth.User) (all bool, permitted []int, full []int) {
	if user.HasPerm(auth.PermCampaignsGetAll) {
		return true, nil, nil
	}
	hasAll, ids := user.AnalyticsScope()
	if hasAll {
		return true, nil, nil
	}
	_, full = user.GetPermittedLists(auth.PermTypeGet | auth.PermTypeManage)
	return false, ids, full
}

// GetCampaignMatrix (fork, campaign matrix, integrations CAMPAIGN-MATRIX-SPEC D4-D10) is the Campaign
// Matrix pane: GET /api/analytics/campaigns/matrix behind campaigns:get_analytics. Scoped exactly as
// GetAnalyticsCampaigns (analyticsCampaignScope, isAnalyticsOnly, list_id ANDed -- it only narrows);
// kind is the Campaigns page's pill (broadcasts | automations | all, empty = all). The GP send-day
// spam rate is computed only for a brands:get holder (every brand_health read is gated on it, D7).
func (a *App) GetCampaignMatrix(c echo.Context) error {
	user := auth.GetUser(c)

	scopeLists, err := parseStringIDs(c.QueryParams()["list_id"])
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
	}

	var evergreen *bool
	switch c.QueryParam("kind") {
	case "", "all":
	case "broadcasts":
		v := false
		evergreen = &v
	case "automations":
		v := true
		evergreen = &v
	default:
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "kind"))
	}

	allCampaigns, permittedLists, fullLists := analyticsCampaignScope(user)
	gp := user.HasPerm(auth.PermBrandsGet)

	out, err := a.core.GetCampaignMatrix(allCampaigns, permittedLists, isAnalyticsOnly(user), fullLists, scopeLists, evergreen, gp)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// isAnalyticsOnly (fork, brand analytics, BRAND-ANALYTICS-SPEC D1) -- not Super Admin, holds
// campaigns:get_analytics and neither campaigns:get nor campaigns:get_all. Derived from grants,
// never a role id. Mirrors frontend/src/accessPolicy.mjs isAnalyticsOnly.
func isAnalyticsOnly(u auth.User) bool {
	if u.UserRoleID == auth.SuperAdminRoleID || u.UserRole.ID == auth.SuperAdminRoleID {
		return false
	}
	_, analytics := u.PermissionsMap[auth.PermCampaignsGetAnalytics]
	_, get := u.PermissionsMap[auth.PermCampaignsGet]
	_, getAll := u.PermissionsMap[auth.PermCampaignsGetAll]
	return analytics && !get && !getAll
}

// renderWarnings renders the campaign the way preview does — dummy subscriber, and
// the campaign UUID swapped for a dummy so {{ TrackView }}/{{ TrackLink }} register
// nothing — and returns non-blocking send-quality warnings (Gmail clip size measured
// on the QP-encoded output, embedded-image lint) for embedding in API responses.
// camp is taken by value so the caller's copy keeps its real UUID and compiled state.
// Never fails the calling request: render errors just skip the warnings.
func (a *App) renderWarnings(camp models.Campaign) []string {
	if camp.Messenger != "email" || camp.ContentType == models.CampaignContentTypePlain {
		return nil
	}

	camp.UUID = dummySubscriber.UUID
	if err := camp.CompileTemplate(a.manager.TemplateFuncs(&camp)); err != nil {
		a.log.Printf("error compiling campaign %d for warnings: %v", camp.ID, err)
		return nil
	}

	msg, err := a.manager.NewCampaignMessage(&camp, dummySubscriber)
	if err != nil {
		a.log.Printf("error rendering campaign %d for warnings: %v", camp.ID, err)
		return nil
	}

	return manager.RenderWarnings(msg.Body())
}

// footerGuardOnStatus applies the blocking footer guard to a campaign status change.
// It is a no-op for every transition but those INTO running|scheduled, which are all
// guarded regardless of the stored status (resume included). Internal automation
// restarts are unaffected: they are pure SQL in the manager and never reach this handler.
func (a *App) footerGuardOnStatus(id int, next string) error {
	// Cheap bail before any fetch or render -- pause, cancel and save-as-draft pay nothing.
	if next != models.CampaignStatusRunning && next != models.CampaignStatusScheduled {
		return nil
	}

	camp, err := a.core.GetCampaignForPreview(id, 0)
	if err != nil {
		return err
	}

	if !manager.FooterGuardOnStatus(camp.Status, next) {
		return nil
	}

	return a.footerGuard(camp)
}

// reFinalQueueTag is a final re-engagement queue's tag (integrations FINAL-QUEUE-GUARD-SPEC D1):
// reengage:<brand list id>:3 (last chance) or :4 (inactivity-suppression confirmation). Queues 1 and 2 never
// match.
var reFinalQueueTag = regexp.MustCompile(`^reengage:\d+:[34]$`)

// isFinalQueueTag reports whether a stored list tag marks a final re-engagement queue.
func isFinalQueueTag(tag string) bool {
	return reFinalQueueTag.MatchString(tag)
}

// refuseFinalQueue returns the 400 campaigns.finalQueueNoBroadcast when a non-evergreen campaign
// targets a list carrying a final-queue tag (FINAL-QUEUE-GUARD-SPEC D1). Evergreens are never
// refused and read nothing. A list read failure is returned as is (never a misleading 400).
func (a *App) refuseFinalQueue(evergreen bool, listIDs []int) error {
	if evergreen || len(listIDs) == 0 {
		return nil
	}
	// An empty optin type matches every list: "these lists by id", tags included (as
	// resolveBrandMappingWith reads them).
	lists, err := a.core.GetListsByOptin(listIDs, "")
	if err != nil {
		return err
	}
	for _, l := range lists {
		for _, t := range l.Tags {
			if isFinalQueueTag(t) {
				return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("campaigns.finalQueueNoBroadcast", "list", l.Name))
			}
		}
	}
	return nil
}

// footerGuardOnEdit applies the blocking footer guard to the INCOMING campaign of an
// update, rendered against the template it is being saved with.
func (a *App) footerGuardOnEdit(id int, o campReq) error {
	// The template the campaign is being saved with, not the stored one. For visual
	// campaigns the template body is irrelevant (CompileTemplate ignores it), same as
	// in preview.
	tplID := 0
	if o.ContentType != models.CampaignContentTypeVisual && o.TemplateID.Int > 0 {
		tplID = o.TemplateID.Int
	}

	camp, err := a.core.GetCampaignForPreview(id, tplID)
	if err != nil {
		return err
	}

	// Overlay the incoming payload the way the test send does -- the guard must judge
	// what is about to be stored, not what is stored.
	camp.Subject = o.Subject
	camp.Body = o.Body
	camp.AltBody = o.AltBody
	camp.ContentType = o.ContentType
	camp.Messenger = o.Messenger
	if o.Attribs != nil {
		camp.Attribs = o.Attribs
	}

	return a.footerGuard(camp)
}

// footerGuard renders camp and turns any footer problem -- including a body that fails
// to compile or render, which is a refusal and never a pass -- into a 400.
func (a *App) footerGuard(camp models.Campaign) error {
	problems, err := a.manager.CheckFooter(camp, dummySubscriber, a.cfg.RequiredFooterMarkers)
	if err != nil {
		a.log.Printf("footer guard could not render campaign %d: %v", camp.ID, err)
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("campaigns.footerMissing", "error", err.Error()))
	}

	if len(problems) > 0 {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("campaigns.footerMissing", "error", strings.Join(problems, "; ")))
	}

	return nil
}

// checkLinkExpressions (fork, CLICK-TRACKING-SPEC §3.5) runs the Start-time checks on every
// dynamic tracked-link expression in a campaign's SOURCE body: the §3.1 transform is applied
// to the stored body (the rendered body is useless here -- every TrackLink is already a /link/
// URL), the TrackLink arguments carrying `{{` are extracted, and each is parsed with the D4
// resolver. A parse failure returns a 400 naming the expression (the campaign is certainly
// broken: 100% fallback). A field reference outside .Subscriber, and every referenced
// .Subscriber.Attribs key that some targeted subscribers lack, produce warnings.
func (a *App) checkLinkExpressions(id int) ([]string, error) {
	camp, err := a.core.GetCampaignForPreview(id, 0)
	if err != nil {
		return nil, err
	}
	if camp.Messenger != "email" || camp.ContentType == models.CampaignContentTypePlain {
		return nil, nil
	}

	exprs := linkresolve.Expressions(models.TransformTrackLinks(camp.Body, camp.ContentType))
	if len(exprs) == 0 {
		return nil, nil
	}

	var (
		warnings []string
		fallback string
		seenKey  = map[string]struct{}{}
	)
	for _, expr := range exprs {
		others, keys, err := linkresolve.Check(expr)
		if err != nil {
			return nil, echo.NewHTTPError(http.StatusBadRequest,
				a.i18n.Ts("campaigns.linkExprInvalid", "expr", expr, "error", err.Error()))
		}

		for _, ref := range others {
			warnings = append(warnings, a.i18n.Ts("campaigns.warnLinkExprNonSubscriber", "expr", expr, "ref", ref))
		}

		// Coverage is meaningless for an evergreen (its audience is future joiners).
		if camp.Evergreen {
			continue
		}
		for _, key := range keys {
			if _, ok := seenKey[key]; ok {
				continue
			}
			seenKey[key] = struct{}{}

			missing, total, err := a.core.CampaignAttribCoverage(id, key)
			if err != nil {
				a.log.Printf("error counting attribute coverage for campaign %d key %q: %v", id, key, err)
				continue
			}
			if missing == 0 {
				continue
			}
			if fallback == "" {
				if fallback = a.linkFallbacks.forCampaign(&camp); fallback == "" {
					fallback = a.i18n.T("campaigns.linkFallbackErrorPage")
				}
			}
			warnings = append(warnings, a.i18n.Ts("campaigns.warnLinkExprCoverage",
				"missing", strconv.Itoa(missing), "total", strconv.Itoa(total), "key", key, "fallback", fallback))
		}
	}

	return warnings, nil
}

// campaignWarningsByID fetches a stored campaign with its template body (the same
// query preview uses) and computes renderWarnings for it.
func (a *App) campaignWarningsByID(id int) []string {
	camp, err := a.core.GetCampaignForPreview(id, 0)
	if err != nil {
		a.log.Printf("error fetching campaign %d for warnings: %v", id, err)
		return nil
	}
	w := a.renderWarnings(camp)

	// Fork (LIST-GRID-SPEC D13) -- subscribers whose stored language is outside
	// models.CampaignLangs match NO language-scoped broadcast, so they silently receive nothing.
	// Only a regular campaign WITH a language excludes them: an opt-in campaign and a legacy
	// language-less one reach every language. This replaces the Shala-I8 language-less warning,
	// which nothing can trigger now that a regular campaign always has a language (D11).
	// THIS is the DB-aware point: manager.RenderWarnings sees rendered bytes only. Warns, never
	// blocks. After D13 such rows come only from direct SQL or from before the rule.
	if camp.Lang() != "" && camp.Type != models.CampaignTypeOptin {
		if n, err := a.core.CampaignUnreachableLang(id); err != nil {
			a.log.Printf("error counting unrecognised-language subscribers for campaign %d: %v", id, err)
		} else if n > 0 {
			w = append(w, a.i18n.Ts("campaigns.warnUnreachableLang", "count", strconv.Itoa(n)))
		}
	}

	return w
}

// sendTestMessage takes a campaign and a subscriber and sends out a sample campaign message.
func (a *App) sendTestMessage(sub models.Subscriber, camp *models.Campaign) error {
	if err := a.manager.LoadInlineImages(camp); err != nil {
		a.log.Printf("error loading inline images: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, err.Error())
	}

	if err := camp.CompileTemplate(a.manager.TemplateFuncs(camp)); err != nil {
		a.log.Printf("error compiling template: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			a.i18n.Ts("templates.errorCompiling", "error", err.Error()))
	}

	// Create a sample campaign message.
	msg, err := a.manager.NewCampaignMessage(camp, sub)
	if err != nil {
		a.log.Printf("error rendering message: %v", err)
		return echo.NewHTTPError(http.StatusNotFound, a.i18n.Ts("templates.errorRendering", "error", err.Error()))
	}

	return a.manager.PushCampaignMessage(msg)
}

// validateCampaignFields validates incoming campaign field values.
func (a *App) validateCampaignFields(c campReq) (campReq, error) {
	// Normalise ONCE, so what is compared below is what actually gets stored. Trimming only at
	// comparison time would let " hello@liyorahair.com" pass a check asserting it equals the
	// list's `from:` tag and then be stored with the space -- snapshotted for the life of the
	// campaign (from_email is never re-read), emitted in the SMTP From header, and no longer
	// matching the from_addresses routing key, which normalises with TrimSpace+ToLower.
	// It also stops " " counting as a non-empty From and skipping the derivation below.
	c.FromEmail = strings.TrimSpace(c.FromEmail)

	// Resolve the brand mapping the campaign's target lists describe, BEFORE the From address is
	// defaulted below. See cmd/campaigns_brand.go for what this enforces and why.
	brand, err := a.resolveBrandMapping(c.ListIDs)
	if err != nil {
		return c, err
	}

	if c.FromEmail == "" {
		// DERIVE BEFORE DEFAULTING. Left as a plain fallback to a.cfg.FromEmail, an API client
		// that omits the From on a tagged-list campaign would get app.from_email filled in here
		// and then be rejected below by an error naming an address it never sent. Deriving first
		// makes omitting the From the CORRECT way to call the API: name the lists, and the brand
		// follows.
		//
		// This also covers listmonk's own generated opt-in campaigns, which never set a From
		// (makeOptinCampaignMessage sets only the body) and would otherwise inherit the default
		// and then be refused by validation listmonk itself had just triggered.
		if brand.mapped {
			c.FromEmail = brand.fromEmail
		} else {
			c.FromEmail = a.cfg.FromEmail
		}
	} else if !reFromAddress.Match([]byte(c.FromEmail)) {
		if _, err := a.importer.SanitizeEmail(c.FromEmail); err != nil {
			return c, errors.New(a.i18n.T("campaigns.fieldInvalidFromEmail"))
		}
	}

	// A tagged list constrains the From address to exactly its `from:` value.
	//
	// The tag carries the FULL From header -- `Curated <hello@curatedfor.you>`, not a bare address
	// -- because that is what the recipient's inbox actually shows. A bare address made every
	// brand appear as "hello" in Gmail, which falls back to the local part when no display name
	// is present.
	//
	// An exact comparison is still correct: the tag is the single source of truth, and anything
	// that differs from it was hand-typed, which is the thing this removes. So a client passing a
	// bare address on a tagged list is rejected ON PURPOSE, and so is one passing a different
	// display name. That 400 is this rule working.
	//
	// Fork (persona From, integrations PERSONA-FROM-SPEC D3) -- ONE more accepted shape: a persona
	// From, `<persona> <bare address>` for a persona on the brand's row, byte-equal to the
	// canonical composition (models.PersonaFrom). The accepted set stays enumerable -- the brand
	// From plus the row's approved personas -- so "anything else was hand-typed" still holds. The
	// row is read lazily: only a From that differs from the brand From costs the one indexed read.
	// A brand resolved from SQL-written tags with no row has no personas, which is the exact match.
	if brand.mapped && c.FromEmail != brand.fromEmail {
		row, found, err := a.core.GetBrand(brand.brand)
		if err != nil {
			return c, err // a DB failure is a 500, never a misleading 400
		}
		var personas []string
		if found {
			personas = row.Personas
		}
		if !models.IsPersonaFrom(c.FromEmail, brand.fromEmail, personas) {
			if len(personas) == 0 {
				return c, errors.New(a.i18n.Ts("campaigns.brandFromMismatch",
					"from", c.FromEmail, "expected", brand.fromEmail, "list", brand.listName))
			}
			accepted := append([]string{brand.fromEmail}, models.PersonaFroms(personas, brand.fromEmail)...)
			return c, errors.New(a.i18n.Ts("campaigns.brandFromNotPersona",
				"from", c.FromEmail, "list", brand.listName, "accepted", strings.Join(accepted, ", ")))
		}
	}

	// Fork (PERSONA-FROM-SPEC D3, Stage 2 F1) -- a campaign header keyed `From` (any case) is
	// refused on every campaign, mapped or not. The SMTP layer lets a `From` entry in the
	// campaign's headers win over from_email (smtppool msgHeaders), so without this refusal the
	// From rule above is not a rule: a hand-typed name or another brand's address would ship.
	// Only `From`: Sender, Return-Path and Reply-To are envelope or reply concerns.
	for _, h := range c.Headers {
		for k := range h {
			if strings.EqualFold(strings.TrimSpace(k), "From") {
				return c, errors.New(a.i18n.Ts("campaigns.headerReserved", "header", k))
			}
		}
	}

	// Derive the `brand` SES message tag from the same mapping, so ONE mapping populates both
	// halves of what used to be hand-typed. Enforced here rather than only in the editor because
	// this is the only path an API or scripted send goes through -- and because the editor is
	// deleted at listmonk v7. An unmapped campaign gets the DEFAULT slug, never no tag.
	brandSlug := defaultBrandSlug
	if brand.mapped {
		brandSlug = brand.brand
	}
	c.Headers = setBrandTagHeader(c.Headers, brandSlug)

	if !strHasLen(c.Name, 1, stdInputMaxLen) {
		return c, errors.New(a.i18n.T("campaigns.fieldInvalidName"))
	}

	// Larger char limit for subject as it can contain {{ go templating }} logic.
	if !strHasLen(c.Subject, 1, 5000) {
		return c, errors.New(a.i18n.T("campaigns.fieldInvalidSubject"))
	}

	// If no content-type is specified, default to richtext.
	if c.ContentType != models.CampaignContentTypeRichtext &&
		c.ContentType != models.CampaignContentTypeHTML &&
		c.ContentType != models.CampaignContentTypePlain &&
		c.ContentType != models.CampaignContentTypeVisual &&
		c.ContentType != models.CampaignContentTypeMarkdown {
		c.ContentType = models.CampaignContentTypeRichtext
	}

	if c.ContentType != models.CampaignContentTypeVisual {
		c.BodySource.Valid = false
	}

	// If there's a "send_at" date, it should be in the future.
	if c.SendAt.Valid {
		// Fork -- a scheduled send fires on the minute, whoever wrote it (editor, API, clone).
		c.SendAt.Time = truncateSendAt(c.SendAt.Time)
		if c.SendAt.Time.Before(time.Now()) {
			return c, errors.New(a.i18n.T("campaigns.fieldInvalidSendAt"))
		}
	}

	if len(c.ListIDs) == 0 {
		return c, errors.New(a.i18n.T("campaigns.fieldInvalidListIDs"))
	}
	// Fork (campaign lists, integrations CAMPAIGN-LISTS-SPEC D4) -- a campaign targets exactly one
	// list, every type (create, update, the opt-in path and the test send all run this). It sits
	// after the brand mapping, From, name and subject rules, so a two-brand pair keeps its
	// brandFromConflict error and only an otherwise-valid multi-list request answers oneList. It
	// supersedes the evergreen-only evergreenOneList branch (that key stays as the form's
	// rendering of a stored multi-list campaign).
	if len(c.ListIDs) > 1 {
		return c, errors.New(a.i18n.T("campaigns.oneList"))
	}

	// Fork (evergreen) -- one list (join-time semantics are per list; the rule above), never
	// scheduled (an evergreen is not claimed by next-campaigns, so a scheduled one would never
	// start), never opt-in, non-negative delay.
	if c.Evergreen {
		if c.Type == models.CampaignTypeOptin {
			return c, errors.New(a.i18n.T("campaigns.evergreenNotOptin"))
		}
		if c.SendAt.Valid {
			return c, errors.New(a.i18n.T("campaigns.evergreenNoSchedule"))
		}
	}
	if c.SendDelaySecs < 0 {
		return c, errors.New(a.i18n.T("campaigns.evergreenInvalidDelay"))
	}
	// Fork (journey form UX, integrations JOURNEY-UX-SPEC D5) -- an evergreen on a step list
	// (no_purchase or post_purchase, LIFECYCLE-SERIES-SPEC S2, or a SKU journey -- replenish or
	// first_sku, integrations SKU-JOURNEYS-SPEC D3 -- isSweepFilledKind)
	// sends on join: the sweep joins each member on the day they come due, so a delay would stack on
	// the list's own days. Create and update only (the start path runs no field validation; D5.1
	// in lists_trigger.go closes the list side). The one list is read only when a delay is set, and
	// a failed read fails the save.
	if c.Evergreen && c.SendDelaySecs > 0 && len(c.ListIDs) == 1 {
		l, err := a.core.GetList(c.ListIDs[0], "")
		if err != nil {
			return c, err
		}
		if isSweepFilledKind(joinTriggerKind(l.JoinTrigger)) {
			return c, errors.New(a.i18n.T("campaigns.evergreenNoPurchaseDelay"))
		}
	}

	if !a.manager.HasMessenger(c.Messenger) {
		// If it's a specific SMTP, but it's no longer available (removed/disabled), fall back to general email messenger.
		if strings.HasPrefix(c.Messenger, "email-") {
			c.Messenger = "email"
		} else {
			return c, errors.New(a.i18n.Ts("campaigns.fieldInvalidMessenger", "name", c.Messenger))
		}
	}

	camp := models.Campaign{Body: c.Body, TemplateBody: tplTag}
	if err := c.CompileTemplate(a.manager.TemplateFuncs(&camp)); err != nil {
		return c, errors.New(a.i18n.Ts("campaigns.fieldInvalidBody", "error", err.Error()))
	}

	if len(c.Headers) == 0 {
		c.Headers = make([]map[string]string, 0)
	}

	// Validate and initialize attribs.
	if c.Attribs != nil {
		if _, err := json.Marshal(c.Attribs); err != nil {
			return c, errors.New(a.i18n.T("subscribers.invalidJSON"))
		}
	}
	// Fork (multi-language campaigns) -- attribs.lang is absent or one of models.CampaignLangs.
	if !models.NormalizeLang(c.Attribs) {
		return c, errors.New(a.i18n.Ts("campaigns.fieldInvalidLang", "langs", strings.Join(models.CampaignLangs, ", ")))
	}
	// Fork (smart sending, SMART-SENDING-SPEC D4) -- attribs.smart_sending is absent or a boolean. The
	// only refusal of another value: the SQL rule reads any non-false value as on and never raises.
	if !models.ValidSmartSending(c.Attribs) {
		return c, errors.New(a.i18n.T("campaigns.invalidSmartSending"))
	}
	// Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- attribs.silent_skip is absent or a boolean. The
	// only refusal of another value: the SQL rule reads anything but the JSONB true as off.
	if !models.ValidSilentSkip(c.Attribs) {
		return c, errors.New(a.i18n.T("campaigns.invalidSilentSkip"))
	}
	// Fork (audience select, integrations AUDIENCE-SELECT-SPEC D1) -- attribs.audience is absent or a
	// registry key (models.Audiences); the retired attribs.charity_audience is refused with a message
	// naming `audience` (migration v6.2.49 converted every stored one).
	if models.HasLegacyCharityAudience(c.Attribs) {
		return c, errors.New(a.i18n.T("campaigns.legacyCharityAudience"))
	}
	if !models.ValidAudience(c.Attribs) {
		return c, errors.New(a.i18n.T("campaigns.invalidAudience"))
	}
	// Fork (promo series, PROMO-SERIES-SPEC D1) -- attribs.promo_code / promo_step / promo_tags are
	// validated only (models.ValidatePromo, the one rule): any other shape, a Step or tags without a
	// Code, and every non-normal form are refused. Never rewritten; no silent_skip default from Step.
	if key := models.ValidatePromo(c.Attribs); key != "" {
		return c, errors.New(a.i18n.T(key))
	}

	if len(c.ArchiveMeta) == 0 {
		c.ArchiveMeta = json.RawMessage("{}")
	}

	if c.ArchiveSlug.String != "" {
		// Format the slug to be alpha-numeric-dash.
		s := strings.ToLower(c.ArchiveSlug.String)
		s = strings.TrimSpace(reSlug.ReplaceAllString(s, " "))
		s = regexpSpaces.ReplaceAllString(s, "-")

		c.ArchiveSlug = null.NewString(s, true)
	} else {
		// If there's no slug set, set it to NULL in the DB.
		c.ArchiveSlug.Valid = false
	}

	return c, nil
}

// makeOptinCampaignMessage makes a default opt-in campaign message body.
func (a *App) makeOptinCampaignMessage(o campReq) (campReq, error) {
	if len(o.ListIDs) == 0 {
		return o, echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.fieldInvalidListIDs"))
	}

	// Fetch double opt-in lists from the given list IDs from the DB.
	lists, err := a.core.GetListsByOptin(o.ListIDs, models.ListOptinDouble)
	if err != nil {
		return o, err
	}

	// There are no double opt-in lists.
	if len(lists) == 0 {
		return o, echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.noOptinLists"))
	}

	// Construct the opt-in URL with list IDs.
	listIDs := url.Values{}
	for _, l := range lists {
		listIDs.Add("l", l.UUID)
	}
	// optinURLFunc := template.URL("{{ OptinURL }}?" + listIDs.Encode())
	optinURLAttr := template.HTMLAttr(fmt.Sprintf(`href="{{ OptinURL }}%s"`, listIDs.Encode()))

	// Prepare sample opt-in message for the campaign.
	var b bytes.Buffer

	if err := notifs.Tpls.ExecuteTemplate(&b, "optin-campaign", struct {
		Lists        []models.List
		OptinURLAttr template.HTMLAttr
	}{lists, optinURLAttr}); err != nil {
		a.log.Printf("error compiling 'optin-campaign' template: %v", err)
		return o, echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("templates.errorCompiling", "error", err.Error()))
	}

	o.Body = b.String()

	// Opt-in campaigns are generated by listmonk itself and this function sets only the body --
	// it never sets a From address. Derive one from the lists' `from:` tag so the confirmation
	// mail, which is the FIRST message a subscriber ever receives, comes from the right brand
	// rather than the global default.
	//
	// validateCampaignFields derives an empty From the same way, so this is belt-and-braces; it is
	// explicit here so the behaviour survives a reordering of the two. Any resolution error is
	// deliberately swallowed: validation re-resolves moments later and reports it properly.
	if o.FromEmail == "" {
		if brand, err := a.resolveBrandMapping(o.ListIDs); err == nil && brand.mapped {
			o.FromEmail = brand.fromEmail
		}
	}

	return o, nil
}

// checkCampaignPerm checks if the user has get or manage access to the given campaign.
// Either the user has blanket get_all/manage_all permissions, or the campaign
// belongs to lists that the user has access to.
func (a *App) checkCampaignPerm(types auth.PermType, id int, c echo.Context) error {
	// Get the authenticated user.
	user := auth.GetUser(c)

	perm := auth.PermCampaignsGet
	if types&auth.PermTypeGet != 0 {
		// It's a get request and there's a blanket get all permission.
		if user.HasPerm(auth.PermCampaignsGetAll) {
			return nil
		}
	} else {
		// It's a manage request and there's a blanket manage_all permission.
		if user.HasPerm(auth.PermCampaignsManageAll) {
			return nil
		}

		perm = auth.PermCampaignsManage
	}

	// There are no *_all campaign permissions. Instead, check if the user access
	// blanket get_all/manage_all list permissions. If yes, then the user can access
	// all campaigns. If there are no *_all permissions, then ensure that the
	// campaign belongs to the lists that the user has access to.
	if hasAllPerm, permittedListIDs := user.GetPermittedLists(auth.PermTypeGet | auth.PermTypeManage); !hasAllPerm {
		if ok, err := a.core.CampaignHasLists(id, permittedListIDs); err != nil {
			return err
		} else if !ok {
			return echo.NewHTTPError(http.StatusForbidden,
				a.i18n.Ts("globals.messages.permissionDenied", "name", perm))
		}
	}

	return nil
}

// canEditCampaign returns true if a campaign is in a status where updating
// its properties is allowed.
func canEditCampaign(status string) bool {
	return status == models.CampaignStatusDraft ||
		status == models.CampaignStatusPaused ||
		status == models.CampaignStatusScheduled
}

// truncateSendAt drops the seconds (and sub-seconds) of a scheduled send instant. The
// editor's Send-later picker already stores the minute; this is the same rule for every
// other writer of send_at, so the invariant does not depend on which client scheduled it.
func truncateSendAt(t time.Time) time.Time {
	return t.Truncate(time.Minute)
}
