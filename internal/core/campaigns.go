package core

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jmoiron/sqlx"
	"github.com/jmoiron/sqlx/types"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
	null "gopkg.in/volatiletech/null.v6"
)

const (
	CampaignAnalyticsViews   = "views"
	CampaignAnalyticsClicks  = "clicks"
	CampaignAnalyticsBounces = "bounces"

	campaignTplDefault = "default"
	campaignTplArchive = "archive"
)

// QueryCampaigns retrieves paginated campaigns optionally filtering them by the given arbitrary
// query expression. It also returns the total number of records in the DB.
// evergreen (fork) scopes the result to automations (true) or broadcasts (false); nil applies no filter.
// listIDs (fork) scopes the result to campaigns targeting any of the given lists; empty applies no filter.
// ids (fork, matrix polish, integrations MATRIX-POLISH-SPEC D10.2) scopes the result to those campaign
// ids, ANDed with every other filter and the permission scope; empty applies no filter.
//
// Fork (naming standard, NAMING-STANDARD-SPEC D2) -- lang "" applies no filter; else that language
// plus every campaign with no language (the language toggle).
//
// Fork (integrations LIST-AUDIENCE-SPEED-SPEC D1/D2) -- the per-row audience fill runs
// audienceFillConcurrency rows at a time; noAudience skips only the audience count and marks each
// row that would have carried one audience_pending.
func (c *Core) QueryCampaigns(searchStr string, statuses, tags []string, orderBy, order string, getAll bool, permittedLists []int, evergreen *bool, listIDs, ids []int, lang string, offset, limit int, noAudience bool) (models.Campaigns, int, error) {
	queryStr, stmt := makeSearchQuery(searchStr, orderBy, order, c.q.QueryCampaigns, campQuerySortFields)

	// Unsafe to ignore scanning fields not present in models.Campaigns.
	var out models.Campaigns
	if err := c.db.Select(&out, stmt, queryCampaignsArgs(statuses, tags, queryStr, getAll, permittedLists, evergreen, listIDs, ids, lang, offset, limit)...); err != nil {
		c.log.Printf("error fetching campaigns: %v", err)
		return nil, 0, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}

	for i := range out {
		// Replace null tags.
		if out[i].Tags == nil {
			out[i].Tags = []string{}
		}
	}

	// Lazy load stats.
	if err := out.LoadStats(c.q.GetCampaignStats); err != nil {
		c.log.Printf("error fetching campaign stats: %v", err)
		return nil, 0, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaigns}", "error", pqErrMsg(err)))
	}

	// Fork (list-page audience) -- the expected send of every not-yet-started broadcast on
	// the page and the sent split of every English evergreen (FillAudience decides which
	// rows carry what; no pre-filter here, or the evergreen split never reaches the list).
	// LIST-AUDIENCE-SPEED D1 -- bounded parallel; each call writes only its own element.
	runBounded(len(out), audienceFillConcurrency, func(i int) {
		c.fillAudience(&out[i], noAudience)
	})

	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}

	return out, total, nil
}

// queryCampaignsArgs binds query-campaigns' twelve parameters, in order. The ONE binding of that
// statement: QueryCampaigns and CountCampaignStatuses both call it, so the counts can never bind a
// filter differently from the list.
func queryCampaignsArgs(statuses, tags []string, queryStr string, getAll bool, permittedLists []int, evergreen *bool, listIDs, ids []int, lang string, offset, limit int) []any {
	if statuses == nil {
		statuses = []string{}
	}

	if tags == nil {
		tags = []string{}
	}

	// Fork (list filter) -- must bind '{}' and never NULL. CARDINALITY(NULL) is NULL, which
	// would make the whole predicate NULL for every campaign not on the (absent) list.
	if listIDs == nil {
		listIDs = []int{}
	}
	if ids == nil {
		ids = []int{}
	}

	return []any{0, pq.StringArray(statuses), pq.StringArray(tags), queryStr, getAll, pq.Array(permittedLists), offset, limit, evergreen, pq.Array(listIDs), pq.Array(ids), lang}
}

// CountCampaignStatuses (fork, integrations CAMPAIGN-STATUS-FILTER-SPEC D5) returns, per campaign
// status, how many campaigns the list (QueryCampaigns) would return under the same filters and
// permission scope with no status filter -- only statuses with a count above zero, in the enum's
// declaration order.
//
// One predicate home (D5/I6): the statement is the loaded query-campaigns text itself, put through
// the SAME makeSearchQuery call as the list (a fixed sort, so the search string is cleaned
// identically and %order% is replaced), its trailing ';' trimmed and wrapped in a GROUP BY. The
// binding is queryCampaignsArgs with no status ('{}'), offset 0 and limit 0 (no LIMIT). A filter
// added to query-campaigns reaches the counts with no second edit. No statement for the counts
// exists in queries/campaigns.sql.
func (c *Core) CountCampaignStatuses(searchStr string, tags []string, getAll bool, permittedLists []int, evergreen *bool, listIDs, ids []int, lang string) ([]models.CampaignStatusCount, error) {
	queryStr, stmt := makeSearchQuery(searchStr, "created_at", SortDesc, c.q.QueryCampaigns, campQuerySortFields)
	stmt = statusCountsStmt(stmt)

	out := []models.CampaignStatusCount{}
	if err := c.db.Select(&out, stmt, queryCampaignsArgs(nil, tags, queryStr, getAll, permittedLists, evergreen, listIDs, ids, lang, 0, 0)...); err != nil {
		c.log.Printf("error counting campaign statuses: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaigns}", "error", pqErrMsg(err)))
	}

	return out, nil
}

// statusCountsStmt wraps the (sort-substituted) query-campaigns text as a per-status count.
// ORDER BY status sorts by the campaign_status enum's declaration order.
func statusCountsStmt(listStmt string) string {
	inner := strings.TrimRight(strings.TrimSpace(listStmt), "; \n\t")
	return "SELECT status, COUNT(*) AS count FROM (" + inner + ") q GROUP BY status ORDER BY status"
}

// QueryAnalyticsCampaigns (fork, brand analytics, BRAND-ANALYTICS-SPEC D3/D4/D11) returns the
// Campaign Analytics picker rows. ids non-empty returns exactly those that pass scoping (search and
// limit ignored); otherwise searchStr uses the query-campaigns predicate, plus exact id match when
// it is numeric. allCampaigns lifts the list filter; else permittedLists is the ANY-list scope (D2).
// startedOnly hides campaigns that never started (analytics-only users). Fork (global brand,
// GLOBAL-BRAND-SPEC D9) -- scopeLists (empty = none) keeps the campaigns with ANY campaign_lists
// row on it, ANDed with the permission scoping, never in its place.
// Fork (brand roles, integrations listmonk/BRAND-ROLES-SPEC D3, S4) -- fullLists is the user's
// get|manage lists: a campaign none of whose lists is in it (reached only through analytics-level
// lists) is returned only once started. Ignored under allCampaigns.
// Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D7) -- a non-empty tag keeps the campaigns carrying
// exactly that tag; like scopeLists it only narrows.
func (c *Core) QueryAnalyticsCampaigns(ids []int, searchStr string, allCampaigns bool, permittedLists []int, startedOnly bool, fullLists []int, limit int, scopeLists []int, tag string) ([]models.AnalyticsCampaign, error) {
	if ids == nil {
		ids = []int{}
	}
	if permittedLists == nil {
		permittedLists = []int{}
	}
	if scopeLists == nil {
		scopeLists = []int{}
	}
	if fullLists == nil {
		fullLists = []int{}
	}

	out := []models.AnalyticsCampaign{}
	if err := c.q.QueryAnalyticsCampaigns.Select(&out, pq.Array(ids), makeSearchString(searchStr), analyticsIDMatch(searchStr),
		allCampaigns, pq.Array(permittedLists), startedOnly, limit, pq.Array(scopeLists), pq.Array(fullLists), tag); err != nil {
		c.log.Printf("error fetching analytics campaigns: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaigns}", "error", pqErrMsg(err)))
	}

	return out, nil
}

// analyticsIDMatch is the picker's exact-id match for a numeric search (0 = none). ParseInt at 32
// bits: the id is bound as INT, and a longer number (typed digit by digit into the picker) must
// search as text, not fail the query with an out-of-range error. Fork (campaign mode, integrations
// CAMPAIGN-MODE-SPEC D6) -- shared with the grouped picker's hit step.
func analyticsIDMatch(searchStr string) int {
	idMatch64, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(searchStr), "#"), 10, 32)
	if err != nil || idMatch64 < 0 {
		return 0
	}
	return int(idMatch64)
}

// GetCampaignMatrix (fork, campaign matrix, integrations CAMPAIGN-MATRIX-SPEC D4-D10) runs the one
// Campaign Matrix statement. allCampaigns / permittedLists / startedOnly / scopeLists are exactly
// QueryAnalyticsCampaigns' scoping arguments (the caller derives them with the picker's own helper);
// evergreen nil = every kind; gp computes the GP send-day spam rate (the caller holds brands:get).
// Fork (brand roles, BRAND-ROLES-SPEC D3, S4) -- fullLists as QueryAnalyticsCampaigns.
func (c *Core) GetCampaignMatrix(allCampaigns bool, permittedLists []int, startedOnly bool, fullLists []int, scopeLists []int,
	evergreen *bool, gp bool) (types.JSONText, error) {
	if permittedLists == nil {
		permittedLists = []int{}
	}
	if scopeLists == nil {
		scopeLists = []int{}
	}
	if fullLists == nil {
		fullLists = []int{}
	}

	var out types.JSONText
	if err := c.q.GetCampaignMatrix.Get(&out, allCampaigns, pq.Array(permittedLists), startedOnly,
		pq.Array(scopeLists), evergreen, gp, pq.Array(fullLists)); err != nil {
		c.log.Printf("error fetching campaign matrix: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "campaign matrix", "error", pqErrMsg(err)))
	}

	return out, nil
}

// GetCampaign retrieves a campaign.
func (c *Core) GetCampaign(id int, uuid, archiveSlug string) (models.Campaign, error) {
	return c.getCampaign(id, uuid, archiveSlug, campaignTplDefault)
}

// FillAudience (fork, list-page / campaign-page audience) attaches the live expected send
// to a not-yet-started broadcast through the one audience query (no further copy of the
// send predicate). A failed count leaves the fields null rather than failing the read.
// Called only where the campaign JSON is served (QueryCampaigns; the GetCampaign,
// UpdateCampaign and UpdateCampaignStatus handlers -- the page keeps each response):
// Core.GetCampaign is the internal read every save/start/public view reuses, and the count
// is a DISTINCT join over the lists' membership (implementation review M2).
func (c *Core) FillAudience(cm *models.Campaign) {
	c.fillAudience(cm, false)
}

// audienceFillConcurrency (fork, integrations LIST-AUDIENCE-SPEED-SPEC D1) is how many list rows
// QueryCampaigns fills at once -- the one bound.
const audienceFillConcurrency = 4

// runBounded (LIST-AUDIENCE-SPEED D1, I2) calls fn once for every index in [0, n), at most limit
// at a time, and returns once every call has returned.
func runBounded(n, limit int, fn func(i int)) {
	if limit < 1 {
		limit = 1
	}
	var (
		wg  sync.WaitGroup
		sem = make(chan struct{}, limit)
	)
	for i := 0; i < n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer func() {
				<-sem
				wg.Done()
			}()
			fn(i)
		}(i)
	}
	wg.Wait()
}

// fillAudience is FillAudience with the count optional (LIST-AUDIENCE-SPEED D2): noCount skips
// only CampaignLangAudience and marks the row audience_pending; every other field is filled.
func (c *Core) fillAudience(cm *models.Campaign, noCount bool) {
	if wantsSentNoLang(*cm) {
		var row struct {
			En     int `db:"en"`
			NoLang int `db:"no_lang"`
		}
		if err := c.q.GetEvergreenSentSplit.Get(&row, cm.ID); err != nil {
			c.log.Printf("error counting evergreen sends by language (%d): %v", cm.ID, err)
		} else {
			cm.SentEn = null.IntFrom(row.En)
			cm.SentNoLang = null.IntFrom(row.NoLang)
		}
	}
	if !prepareAudience(cm, noCount) {
		return
	}
	a, err := c.CampaignLangAudience(cm.ID)
	if err != nil {
		c.log.Printf("error counting campaign audience (%d): %v", cm.ID, err)
		return
	}
	cm.Audience = null.IntFrom(a.Total)
	cm.AudienceNoLang = null.IntFrom(a.NoLang)
	// D3 -- null exactly when Audience is: both come from the one row. 60-day opens (D4) --
	// audience_skipped is the TOTAL would-skip count (Smart Sending + silent), so the To send the
	// list and the box show agrees with the claim; the silent share is served beside it.
	// Promo series (PROMO-SERIES-SPEC D5) -- the purchased share joins the total the same way.
	cm.AudienceSkipped = null.IntFrom(a.Skipped + a.PurchasedSkipped + a.SilentSkipped)
	cm.AudienceSilentSkipped = null.IntFrom(a.SilentSkipped)
	cm.AudiencePurchasedSkipped = null.IntFrom(a.PurchasedSkipped)
	// Audience select (AUDIENCE-SELECT-SPEC D1/D4) -- served beside, never inside, the skip total; the
	// effective key is the gate's answer.
	cm.AudienceExcluded = null.IntFrom(a.AudienceExcluded)
	cm.AudienceKeyOut = a.AudienceKey
}

// prepareAudience (pure, LIST-AUDIENCE-SPEED I1) sets FillAudience's served values that need no
// query and reports whether the audience count should run: true exactly when the row wants an
// audience and noCount is off. With noCount on, a row that wants one is marked AudiencePending.
func prepareAudience(cm *models.Campaign, noCount bool) bool {
	// Fork (smart sending, SMART-SENDING-SPEC D5) -- the attrib's effective value, on every served
	// campaign JSON.
	cm.SmartSendingOn = cm.SmartSending()
	// Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- likewise the toggle's effective value.
	cm.SilentSkipOn = cm.SilentSkip()
	// Fork (audience select, AUDIENCE-SELECT-SPEC D1) -- the effective audience key on every served
	// campaign JSON: the stored attribs.audience on a regular non-evergreen campaign (the page's form and
	// the Campaigns list's hover read it on every status); fillAudience replaces it with the SQL gate's
	// answer (campaign_audience_key) whenever the live count runs. This line only mirrors the gate's
	// type/evergreen condition for the statuses the count does not run on; the claim reads the SQL.
	if k := cm.AudienceKey(); k != "" && cm.Type == models.CampaignTypeRegular && !cm.Evergreen {
		cm.AudienceKeyOut = null.StringFrom(k)
	} else {
		cm.AudienceKeyOut = null.String{}
	}
	// Fork (promo series, PROMO-SERIES-SPEC D1) -- the three promo fields' served values.
	cm.PromoCodeOut = cm.PromoCode()
	if s := cm.PromoStep(); s > 0 {
		cm.PromoStepOut = null.IntFrom(s)
	} else {
		cm.PromoStepOut = null.Int{}
	}
	cm.PromoTagsOut = cm.PromoTags()
	if !wantsAudience(*cm) {
		return false
	}
	if noCount {
		cm.AudiencePending = true
		return false
	}
	return true
}

// wantsSentNoLang (fork, campaign-page audience box) reports whether cm carries the
// no-language share of its sent count: a not-done English evergreen (the only campaign kind
// with a per-recipient send record, and the only send language that reaches no-language
// subscribers).
func wantsSentNoLang(cm models.Campaign) bool {
	if !cm.Evergreen || cm.Lang() != "en" {
		return false
	}
	return cm.Status != models.CampaignStatusFinished && cm.Status != models.CampaignStatusCancelled
}

// GetArchivedCampaign retrieves a campaign with the archive template body.
func (c *Core) GetArchivedCampaign(id int, uuid, archiveSlug string) (models.Campaign, error) {
	out, err := c.getCampaign(id, uuid, archiveSlug, campaignTplArchive)
	if err != nil {
		return out, err
	}

	if !out.Archive {
		return models.Campaign{}, echo.NewHTTPError(http.StatusBadRequest,
			c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.campaign}"))
	}

	return out, nil
}

// getCampaign retrieves a campaign. If typlType=default, then the campaign's
// template body is returned as "template_body". If tplType="archive",
// the archive template is returned.
func (c *Core) getCampaign(id int, uuid, archiveSlug string, tplType string) (models.Campaign, error) {
	// Unsafe to ignore scanning fields not present in models.Campaigns.
	var uu any
	if uuid != "" {
		uu = uuid
	}

	var out models.Campaigns
	if err := c.q.GetCampaign.Select(&out, id, uu, archiveSlug, tplType); err != nil {
		// if err := c.db.Select(&out, stmt, 0, pq.Array([]string{}), queryStr, 0, 1); err != nil {
		c.log.Printf("error fetching campaign: %v", err)
		return models.Campaign{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}

	if len(out) == 0 {
		return models.Campaign{}, echo.NewHTTPError(http.StatusBadRequest,
			c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.campaign}"))
	}

	for i := 0; i < len(out); i++ {
		// Replace null tags.
		if out[i].Tags == nil {
			out[i].Tags = []string{}
		}
	}

	// Lazy load stats.
	if err := out.LoadStats(c.q.GetCampaignStats); err != nil {
		c.log.Printf("error fetching campaign stats: %v", err)
		return models.Campaign{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}

	return out[0], nil
}

// GetCampaignListNames returns the names of the (non-private) lists that an
// unsubscribe-by-campaign for the given subscriber acts on, for display on the public
// unsubscribe pages. An unknown campaign UUID yields an empty slice, not an error, so old
// or synthetic links still render.
func (c *Core) GetCampaignListNames(campUUID, subUUID string) ([]string, error) {
	out := []string{}
	if err := c.q.GetCampaignListNames.Select(&out, campUUID, subUUID); err != nil {
		c.log.Printf("error fetching campaign list names: %s", pqErrMsg(err))
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.lists}", "error", pqErrMsg(err)))
	}
	return out, nil
}

// GetCampaignBrand (fork, brand unsubscribe -- integrations BRAND-UNSUBSCRIBE-SPEC D11) returns
// the campaign's brand, or "" when it has no brand-tagged list or spans more than one brand. The
// public unsubscribe page uses it to decide whether the brand expansion applied: non-empty means
// the unsubscribe reached the whole brand and the confirmation is generic, because naming one
// list of many would misdescribe what happened. Best effort, like the other lookups there -- an
// unknown UUID yields "" and no error, so old or synthetic links still render.
func (c *Core) GetCampaignBrand(campUUID string) (string, error) {
	var out string
	if err := c.q.GetCampaignBrand.Get(&out, campUUID); err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}
		c.log.Printf("error fetching campaign brand: %s", pqErrMsg(err))
		return "", echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	return out, nil
}

// GetCampaignForPreview retrieves a campaign with a template body. If the optional tplID is > 0
// that particular template is used, otherwise, the template saved on the campaign is.
func (c *Core) GetCampaignForPreview(id, tplID int) (models.Campaign, error) {
	var out models.Campaign
	if err := c.q.GetCampaignForPreview.Get(&out, id, tplID); err != nil {
		if err == sql.ErrNoRows {
			return models.Campaign{}, echo.NewHTTPError(http.StatusBadRequest,
				c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.campaign}"))
		}

		c.log.Printf("error fetching campaign: %v", err)
		return models.Campaign{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}

	return out, nil
}

// GetArchivedCampaigns retrieves campaigns with a template body.
func (c *Core) GetArchivedCampaigns(offset, limit int) (models.Campaigns, int, error) {
	var out models.Campaigns
	if err := c.q.GetArchivedCampaigns.Select(&out, offset, limit, campaignTplArchive); err != nil {
		c.log.Printf("error fetching public campaigns: %v", err)
		return models.Campaigns{}, 0, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}

	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}

	return out, total, nil
}

// CreateCampaign creates a new campaign.
func (c *Core) CreateCampaign(o models.Campaign, listIDs []int, mediaIDs []int) (models.Campaign, error) {
	// Fork (SHALA-CUTOVER-SPEC D9) -- attribs.lang defaults to "en" on create when absent.
	// HERE rather than in the handler's validateCampaignFields, so EVERY create path gets it:
	// the editor, the API, and a clone (which the frontend performs as a plain create from the
	// source campaign's fields). Update paths deliberately do not call this -- see
	// models.DefaultCampaignLang.
	o.Attribs = models.DefaultCampaignLang(o.Attribs, o.Type)

	uu, err := uuid.NewV4()
	if err != nil {
		c.log.Printf("error generating UUID: %v", err)
		return models.Campaign{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUUID", "error", err.Error()))
	}

	// Insert and read ID.
	var newID int
	if err := c.q.CreateCampaign.Get(&newID,
		uu,
		o.Type,
		o.Name,
		o.Subject,
		o.FromEmail,
		o.Body,
		o.AltBody,
		o.ContentType,
		o.SendAt,
		o.Headers,
		o.Attribs,
		pq.StringArray(normalizeTags(o.Tags)),
		o.Messenger,
		o.TemplateID,
		pq.Array(listIDs),
		o.Archive,
		o.ArchiveSlug,
		o.ArchiveTemplateID,
		o.ArchiveMeta,
		pq.Array(mediaIDs),
		o.BodySource,
		o.Evergreen,
		o.SendDelaySecs,
	); err != nil {
		if err == sql.ErrNoRows {
			return models.Campaign{}, echo.NewHTTPError(http.StatusBadRequest, c.i18n.T("campaigns.noSubs"))
		}

		c.log.Printf("error creating campaign: %v", err)
		return models.Campaign{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorCreating", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}

	out, err := c.GetCampaign(newID, "", "")
	if err != nil {
		return models.Campaign{}, err
	}

	return out, nil
}

// UpdateCampaign updates a campaign. Fork (campaign action log) -- actor is recorded when the save
// unschedules the campaign or moves a scheduled campaign's send time (a reschedule)
// (CAMPAIGN-ACTION-LOG-SPEC D3 (b), stage-4 S1).
func (c *Core) UpdateCampaign(id int, o models.Campaign, listIDs []int, mediaIDs []int, actor models.CampaignActor) (models.Campaign, error) {
	// Fork -- a nil Attribs means "not sent"; bind a driver NULL so update-campaign's
	// COALESCE keeps the stored value. models.JSON(nil).Value() marshals to the BYTES
	// `null`, a valid JSONB value that COALESCE would happily store (wiping preheader/lang).
	var attribs any
	if o.Attribs != nil {
		// Fork (LIST-GRID-SPEC D11) -- a regular campaign's language cannot be cleared. The
		// handler has already done this before its lang-lock check; this is the same rule for
		// every other caller, read from the STORED row (o is the incoming state).
		if s, _ := o.Attribs["lang"].(string); s == "" {
			stored, err := c.GetCampaign(id, "", "")
			if err != nil {
				return models.Campaign{}, err
			}
			o.Attribs = KeepCampaignLang(stored.Type, stored.Lang(), o.Attribs)
		}
		attribs = o.Attribs
	}
	// Fork (naming standard, NAMING-STANDARD-SPEC §4.2) -- the former-name rule runs in the same
	// transaction, before the write (it reads the stored name); a no-op for an unchanged name.
	tx, err := c.db.Beginx()
	if err != nil {
		return models.Campaign{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	defer tx.Rollback()
	// Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D3 (b)) -- the row lock first: the status
	// update-campaign may replace (a scheduled campaign saved with no send_at stores draft -- an
	// implicit unschedule, recorded below in this transaction).
	prev, err := c.lockCampaignActionStateTx(tx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.Campaign{}, echo.NewHTTPError(http.StatusBadRequest,
				c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.campaign}"))
		}
		return models.Campaign{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	if err := c.recordFormerNameTx(tx, models.NameKindCampaign, id, o.Name); err != nil {
		c.log.Printf("error recording a campaign's former name: %v", err)
		return models.Campaign{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	_, err = tx.Stmtx(c.q.UpdateCampaign).Exec(id,
		o.Name,
		o.Subject,
		o.FromEmail,
		o.Body,
		o.AltBody,
		o.ContentType,
		o.SendAt,
		o.Headers,
		attribs,
		pq.StringArray(normalizeTags(o.Tags)),
		o.Messenger,
		o.TemplateID,
		pq.Array(listIDs),
		o.Archive,
		o.ArchiveSlug,
		o.ArchiveTemplateID,
		o.ArchiveMeta,
		pq.Array(mediaIDs),
		o.BodySource,
		o.Evergreen,
		o.SendDelaySecs)
	if err != nil {
		c.log.Printf("error updating campaign: %v", err)
		return models.Campaign{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	// scheduled -> draft (a cleared send time) is an unschedule; scheduled -> scheduled with a moved
	// send time is a reschedule (stage-4 S1); any other save records nothing.
	row, err := c.recordTransitionTx(tx, id, prev, actor)
	if err != nil {
		c.log.Printf("error recording campaign action: %v", err)
		return models.Campaign{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	if err := tx.Commit(); err != nil {
		return models.Campaign{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	if row != nil {
		c.logCampaignActions(*row)
	}

	out, err := c.GetCampaign(id, "", "")
	if err != nil {
		return models.Campaign{}, err
	}

	return out, nil
}

// UpdateCampaignStatus updates a campaign's status, eg: draft to running. Fork (campaign action
// log, CAMPAIGN-ACTION-LOG-SPEC D3/D4) -- actor (from the authenticated request only) is recorded
// in campaign_actions atomically with the change.
func (c *Core) UpdateCampaignStatus(id int, status string, actor models.CampaignActor) (models.Campaign, error) {
	cm, err := c.GetCampaign(id, "", "")
	if err != nil {
		return models.Campaign{}, err
	}

	errMsg := ""
	switch status {
	case models.CampaignStatusDraft:
		if cm.Status != models.CampaignStatusScheduled {
			errMsg = c.i18n.T("campaigns.onlyScheduledAsDraft")
		}
	case models.CampaignStatusScheduled:
		if cm.Status != models.CampaignStatusDraft && cm.Status != models.CampaignStatusPaused {
			errMsg = c.i18n.T("campaigns.onlyDraftAsScheduled")
		}
		if !cm.SendAt.Valid {
			errMsg = c.i18n.T("campaigns.needsSendAt")
		}

	case models.CampaignStatusRunning:
		if cm.Status != models.CampaignStatusPaused && cm.Status != models.CampaignStatusDraft {
			errMsg = c.i18n.T("campaigns.onlyPausedDraft")
		}
	case models.CampaignStatusPaused:
		if cm.Status != models.CampaignStatusRunning {
			errMsg = c.i18n.T("campaigns.onlyActivePause")
		}
	case models.CampaignStatusCancelled:
		if cm.Status != models.CampaignStatusRunning && cm.Status != models.CampaignStatusPaused {
			errMsg = c.i18n.T("campaigns.onlyActiveCancel")
		}
	}

	if len(errMsg) > 0 {
		return models.Campaign{}, echo.NewHTTPError(http.StatusBadRequest, errMsg)
	}

	// Fork (LIST-GRID-SPEC D11) -- a language-less regular campaign can neither start nor be
	// scheduled. Here as well as in the handler so every caller is covered.
	if LangRequiredForStatus(cm, status) {
		return models.Campaign{}, echo.NewHTTPError(http.StatusBadRequest, c.i18n.T("campaigns.langRequired"))
	}

	// Fork (evergreen) -- starting (or resuming) an evergreen is gated on the feature
	// flag and refused when another running evergreen on the same list and delay would
	// send a second welcome per signup (unless both are in one variant group).
	if status == models.CampaignStatusRunning && cm.Evergreen {
		if !c.consts.EvergreenEnabled {
			return models.Campaign{}, echo.NewHTTPError(http.StatusBadRequest, c.i18n.T("campaigns.evergreenDisabled"))
		}
		if name, ok, err := c.evergreenCollision(cm); err != nil {
			return models.Campaign{}, err
		} else if ok {
			return models.Campaign{}, echo.NewHTTPError(http.StatusBadRequest,
				c.i18n.Ts("campaigns.evergreenCollision", "name", name))
		}
	}

	// Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D3 (a)) -- one transaction: the row lock
	// (the status this write replaces), the existing statement (unchanged -- the sender shares it,
	// hazard 1), then the action row. An insert failure rolls the status change back and errors.
	errUpdating := func(err error) error {
		c.log.Printf("error updating campaign status: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	notFound := echo.NewHTTPError(http.StatusBadRequest,
		c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.campaign}", "error", ""))

	tx, err := c.db.Beginx()
	if err != nil {
		return models.Campaign{}, errUpdating(err)
	}
	defer tx.Rollback()

	prev, err := c.lockCampaignActionStateTx(tx, cm.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.Campaign{}, notFound
		}
		return models.Campaign{}, errUpdating(err)
	}

	res, err := tx.Stmtx(c.q.UpdateCampaignStatus).Exec(cm.ID, status)
	if err != nil {
		return models.Campaign{}, errUpdating(err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return models.Campaign{}, notFound
	}

	row, err := c.recordTransitionTx(tx, cm.ID, prev, actor)
	if err != nil {
		return models.Campaign{}, errUpdating(err)
	}
	if err := tx.Commit(); err != nil {
		return models.Campaign{}, errUpdating(err)
	}
	if row != nil {
		c.logCampaignActions(*row)
	}

	cm.Status = status
	return cm, nil
}

// wantsAudience (fork, list-page audience) reports whether the campaign list shows a live
// expected-send count for cm: a broadcast that has not started. Once a campaign is claimed
// its stored to_send is the denominator, and an evergreen has none.
func wantsAudience(cm models.Campaign) bool {
	return !cm.Evergreen && (cm.Status == models.CampaignStatusDraft || cm.Status == models.CampaignStatusScheduled)
}

// CampaignLangAudience (fork, multi-language campaigns) counts the subscribers a campaign
// would send to under its lists' opt-in rules AND its attribs.lang -- the same predicate
// next-campaigns uses for to_send -- and how many of them carry no language (the rows an
// English send reaches by COALESCE-EN; zero for any other language). Used for the
// zero-audience warning at start and the To send count in the UI.
// Fork (smart sending, SMART-SENDING-SPEC D3) -- and Skipped: how many of Total Smart Sending would
// skip if the campaign went out now (brand_journey_skips over the same join, one scan -- both
// halves, integrations SMART-SENDING-LOOKAHEAD-SPEC D4).
func (c *Core) CampaignLangAudience(id int) (LangAudience, error) {
	var row LangAudience
	if err := c.q.GetCampaignLangAudience.Get(&row, id, nil, nil); err != nil {
		return LangAudience{}, err
	}
	return row, nil
}

// CampaignAudiencePreview (fork, audience select, integrations AUDIENCE-SELECT-SPEC D4) runs the same
// count with the form's overrides: aud the audience key (nil = the stored one, "" = the whole list) and
// lang the language (nil = the stored one). Read-only.
func (c *Core) CampaignAudiencePreview(id int, aud, lang *string) (LangAudience, error) {
	var row LangAudience
	if err := c.q.GetCampaignLangAudience.Get(&row, id, aud, lang); err != nil {
		c.log.Printf("error counting audience preview (%d): %v", id, err)
		return LangAudience{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	return row, nil
}

// LangAudience is one get-campaign-lang-audience row.
type LangAudience struct {
	Total   int `db:"total"`
	NoLang  int `db:"no_lang"`
	Skipped int `db:"skipped"`
	// SilentSkipped (fork, 60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- the audience members the STORED
	// toggle would skip who are not Smart Sending skips (0 while it is off). Skipped stays Smart
	// Sending's alone.
	SilentSkipped int `db:"silent_skipped"`
	// PurchasedSkipped (fork, promo series, PROMO-SERIES-SPEC D5) -- the audience members
	// promo_purchasers returns under the STORED promo fields who are not Smart Sending skips (0 unless
	// the campaign is applicable and the feed is current). SilentSkipped excludes them (precedence).
	PurchasedSkipped int `db:"purchased_skipped"`
	// PromoStale -- the campaign is applicable (D2) and promo_feed_stale() (the start warning).
	PromoStale bool `db:"promo_stale"`
	// AudienceExcluded (fork, audience select, AUDIENCE-SELECT-SPEC D1/D4; was CharitySkipped) -- the
	// audience members not in audience_members for the gate's key (0 for the whole list). FIRST in
	// precedence: Skipped, PurchasedSkipped and SilentSkipped count members only. Not a skip.
	AudienceExcluded int `db:"audience_excluded"`
	// AudienceKey -- campaign_audience_key's answer (null = the whole list).
	AudienceKey null.String `db:"audience_key"`
}

// ToSend is the served To send: the audience minus the non-members and every would-be skip.
func (a LangAudience) ToSend() int {
	n := a.Total - a.AudienceExcluded - a.Skipped - a.PurchasedSkipped - a.SilentSkipped
	if n < 0 {
		return 0
	}
	return n
}

// PromoAudience (fork, promo series, PROMO-SERIES-SPEC D5) is one get-campaign-promo-audience row:
// the live preview of the Promo series group. Counts only, never an identity.
type PromoAudience struct {
	Orders         int       `db:"orders" json:"orders"`
	Skipped        int       `db:"skipped" json:"skipped"`
	Stale          bool      `db:"stale" json:"stale"`
	LastReceivedAt null.Time `db:"last_received_at" json:"last_received_at"`
}

// CampaignPromoAudience runs the live preview for campaign id with the stand-in values (each a
// JSONB text, or nil to use the stored value) and the audience select overrides (AUDIENCE-SELECT-SPEC
// D4: aud nil = stored, "" = the whole list; lang nil = stored). Read-only.
func (c *Core) CampaignPromoAudience(id int, code, step, tags, aud, lang *string) (PromoAudience, error) {
	var row PromoAudience
	if err := c.q.GetCampaignPromoAudience.Get(&row, id, code, step, tags, aud, lang); err != nil {
		c.log.Printf("error counting promo audience (%d): %v", id, err)
		return PromoAudience{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	return row, nil
}

// SilentAudience (fork, 60-day opens, SIXTY-DAY-OPENS-SPEC D4) is one get-campaign-silent-audience
// row: the live preview's would-be silent skips, the stored toggle ignored, in all and by provider.
type SilentAudience struct {
	Skipped int `db:"skipped" json:"skipped"`
	Gmail   int `db:"gmail" json:"gmail"`
	Yahoo   int `db:"yahoo" json:"yahoo"`
}

// CampaignSilentAudience runs the live preview for campaign id (read-only), with the audience select
// overrides (AUDIENCE-SELECT-SPEC D4: aud nil = stored, "" = the whole list; lang nil = stored).
func (c *Core) CampaignSilentAudience(id int, aud, lang *string) (SilentAudience, error) {
	var row SilentAudience
	if err := c.q.GetCampaignSilentAudience.Get(&row, id, aud, lang); err != nil {
		c.log.Printf("error counting silent audience (%d): %v", id, err)
		return SilentAudience{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	return row, nil
}

// CampaignUnreachableLang (fork, LIST-GRID-SPEC D13) counts the ACTIVE subscribers on a
// campaign's lists whose language is unrecognised -- the grid's "other" bucket, counted live through
// the same SQL functions the stats view groups by (no view refresh on a campaign save). No
// language-scoped broadcast reaches them.
func (c *Core) CampaignUnreachableLang(id int) (int, error) {
	var n int
	if err := c.q.GetCampaignUnreachableLang.Get(&n, id); err != nil {
		return 0, err
	}
	return n, nil
}

// CampaignAttribCoverage (fork, click tracking, CLICK-TRACKING-SPEC D11) counts, among the
// subscribers a campaign would send to, how many lack attribs[key] (absent or empty) and the
// total — the numbers behind the Start-time "n of total recipients have no 'key'" warning.
func (c *Core) CampaignAttribCoverage(id int, key string) (missing int, total int, err error) {
	var row struct {
		Missing int `db:"missing"`
		Total   int `db:"total"`
	}
	if err := c.q.GetCampaignAttribCoverage.Get(&row, id, key); err != nil {
		return 0, 0, err
	}
	return row.Missing, row.Total, nil
}

// UpdateCampaignArchive updates a campaign's archive properties.
func (c *Core) UpdateCampaignArchive(id int, enabled bool, tplID int, meta models.JSON, archiveSlug string) error {
	if _, err := c.q.UpdateCampaignArchive.Exec(id, enabled, archiveSlug, tplID, meta); err != nil {
		c.log.Printf("error updating campaign: %v", err)

		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}

	return nil
}

// deletedCampaignRow is one row of the delete statements: the action row and, beside it, the deleted
// campaign's cleanup fields (integrations LANGUAGE-CLONE-CLEANUP-SPEC D3).
type deletedCampaignRow struct {
	models.CampaignAction
	models.CampaignCleanup
}

// splitDeleted hands the action part to logCampaignActions as before and returns the cleanup part.
func (c *Core) splitDeleted(rows []deletedCampaignRow) []models.CampaignCleanup {
	out := make([]models.CampaignCleanup, 0, len(rows))
	for _, r := range rows {
		c.logCampaignActions(r.CampaignAction)
		cl := r.CampaignCleanup
		cl.CampaignID = r.CampaignAction.CampaignID
		out = append(out, cl)
	}
	return out
}

// DeleteCampaign deletes a campaign. Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D3 (d)) --
// delete-campaign records the `delete` row by actor in the same statement. Fork (LANGUAGE-CLONE-
// CLEANUP-SPEC D3) -- it returns the deleted row's cleanup fields for the handler.
func (c *Core) DeleteCampaign(id int, actor models.CampaignActor) ([]models.CampaignCleanup, error) {
	var rows []deletedCampaignRow
	if err := c.q.DeleteCampaign.Select(&rows, id, actor.Kind, actor.UserID, actor.UserName); err != nil {
		c.log.Printf("error deleting campaign: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorDeleting", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))

	}

	if len(rows) == 0 {
		return nil, echo.NewHTTPError(http.StatusBadRequest,
			c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.campaign}"))
	}

	return c.splitDeleted(rows), nil
}

// DeleteCampaigns deletes multiple campaigns by IDs or by query.
// evergreen (fork) scopes a by-query delete to automations (true) or broadcasts (false); nil applies no filter.
// Fork (campaign action log, D3 (d)) -- one `delete` row per deleted campaign by actor, same statement.
// Fork (LANGUAGE-CLONE-CLEANUP-SPEC D3) -- the deleted rows' cleanup fields are returned.
func (c *Core) DeleteCampaigns(ids []int, query string, hasAllPerm bool, permittedLists []int, evergreen *bool, actor models.CampaignActor) ([]models.CampaignCleanup, error) {
	var queryStr string

	if len(ids) > 0 {
		queryStr = ""
	} else {
		queryStr = makeSearchString(query)
	}

	var rows []deletedCampaignRow
	if err := c.q.DeleteCampaigns.Select(&rows, pq.Array(ids), queryStr, hasAllPerm, pq.Array(permittedLists), evergreen,
		actor.Kind, actor.UserID, actor.UserName); err != nil {
		c.log.Printf("error deleting campaigns: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorDeleting", "name", "{globals.terms.campaigns}", "error", pqErrMsg(err)))
	}

	return c.splitDeleted(rows), nil
}

// CampaignHasLists checks if a campaign has any of the given list IDs.
func (c *Core) CampaignHasLists(id int, listIDs []int) (bool, error) {
	has := false
	if err := c.q.CampaignHasLists.Get(&has, id, pq.Array(listIDs)); err != nil {
		c.log.Printf("error checking campaign lists: %v", err)
		return false, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}

	return has, nil
}

// GetRunningCampaignStats returns the progress stats of running campaigns.
func (c *Core) GetRunningCampaignStats() ([]models.CampaignStats, error) {
	out := []models.CampaignStats{}
	if err := c.q.GetCampaignStatus.Select(&out, models.CampaignStatusRunning); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}

		c.log.Printf("error fetching campaign stats: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	} else if len(out) == 0 {
		return nil, nil
	}

	return out, nil
}

// analyticsBounceTypes (fork, CAMPAIGN-SEND-SERIES-SPEC D6) maps an analytics type to the
// get-campaign-bounce-counts type filter ($4); "" counts every type.
var analyticsBounceTypes = map[string]string{
	"bounces":      "",
	"hard_bounces": "hard",
	"soft_bounces": "soft",
	"complaints":   "complaint",
}

func (c *Core) GetCampaignAnalyticsCounts(campIDs []int, typ, fromDate, toDate string) ([]models.CampaignAnalyticsCount, error) {
	// Pick campaign view counts or click counts.
	// Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D5/D6) -- sends per bucket,
	// and the bounce series per type (the analytics page's three type charts); "bounces" stays the
	// combined series.
	var (
		stmt       *sqlx.Stmt
		bounceType *string
	)
	switch typ {
	case "views":
		stmt = c.q.GetCampaignViewCounts
	case "clicks":
		stmt = c.q.GetCampaignClickCounts
	case "sends":
		stmt = c.q.GetCampaignSendCounts
	case "bounces", "hard_bounces", "soft_bounces", "complaints":
		stmt = c.q.GetCampaignBounceCounts
		t := analyticsBounceTypes[typ]
		bounceType = &t
	default:
		return nil, echo.NewHTTPError(http.StatusBadRequest, c.i18n.T("globals.messages.invalidData"))
	}

	if !strHasLen(fromDate, 10, 30) || !strHasLen(toDate, 10, 30) {
		return nil, echo.NewHTTPError(http.StatusBadRequest, c.i18n.T("analytics.invalidDates"))
	}

	args := []any{pq.Array(campIDs), fromDate, toDate}
	if bounceType != nil {
		args = append(args, *bounceType)
	}

	out := []models.CampaignAnalyticsCount{}
	if err := stmt.Select(&out, args...); err != nil {
		c.log.Printf("error fetching campaign %s: %v", typ, err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.analytics}", "error", pqErrMsg(err)))
	}

	return out, nil
}

// GetCampaignAnalyticsLinks returns link click analytics for the given campaign IDs.
func (c *Core) GetCampaignAnalyticsLinks(campIDs []int, typ, fromDate, toDate string) ([]models.CampaignAnalyticsLink, error) {
	out := []models.CampaignAnalyticsLink{}
	if err := c.q.GetCampaignLinkCounts.Select(&out, pq.Array(campIDs), fromDate, toDate); err != nil {
		c.log.Printf("error fetching campaign %s: %v", typ, err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.analytics}", "error", pqErrMsg(err)))
	}

	return out, nil
}

// GetCampaignAnalyticsShopLinks returns the shop-link clicks per stored kind for the given
// campaign IDs (fork, shop-link attribution, integrations SHOP-LINK-ATTRIBUTION-SPEC D4), in the
// GetCampaignAnalyticsLinks shape. The dates are validated by the caller.
func (c *Core) GetCampaignAnalyticsShopLinks(campIDs []int, fromDate, toDate string) ([]models.CampaignAnalyticsShopLink, error) {
	out := []models.CampaignAnalyticsShopLink{}
	if err := c.q.GetCampaignShopLinkCounts.Select(&out, pq.Array(campIDs), fromDate, toDate); err != nil {
		c.log.Printf("error fetching campaign shop links: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.analytics}", "error", pqErrMsg(err)))
	}

	return out, nil
}

// GetCampaignAnalyticsGmailGap returns, per given campaign, its Gmail and Yahoo/AOL recipients and
// proxy openers in the date range, plus the stored gap thresholds, as one JSON object (fork,
// integrations GMAIL-GAP-SPEC D5). The dates are validated by the caller.
func (c *Core) GetCampaignAnalyticsGmailGap(campIDs []int, fromDate, toDate string) (types.JSONText, error) {
	var out types.JSONText
	if err := c.q.GetCampaignGmailGap.Get(&out, pq.Array(campIDs), fromDate, toDate); err != nil {
		c.log.Printf("error fetching campaign gmail gap: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.analytics}", "error", pqErrMsg(err)))
	}

	return out, nil
}

// GetCampaignAnalyticsCountries returns views and clicks per country for the given campaign IDs
// (fork, location stats). The dates are validated by the caller.
func (c *Core) GetCampaignAnalyticsCountries(campIDs []int, fromDate, toDate string) ([]models.CampaignAnalyticsCountry, error) {
	out := []models.CampaignAnalyticsCountry{}
	if err := c.q.GetCampaignCountryCounts.Select(&out, pq.Array(campIDs), fromDate, toDate); err != nil {
		c.log.Printf("error fetching campaign countries: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.analytics}", "error", pqErrMsg(err)))
	}

	return out, nil
}

// GetCampaignAnalyticsClients returns views and clicks per email-client token for the given
// campaign IDs (fork, client stats, integrations CLIENT-STATS-SPEC D5). The dates are validated by
// the caller.
func (c *Core) GetCampaignAnalyticsClients(campIDs []int, fromDate, toDate string) ([]models.CampaignAnalyticsClient, error) {
	out := []models.CampaignAnalyticsClient{}
	if err := c.q.GetCampaignClientCounts.Select(&out, pq.Array(campIDs), fromDate, toDate); err != nil {
		c.log.Printf("error fetching campaign clients: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.analytics}", "error", pqErrMsg(err)))
	}

	return out, nil
}

// RegisterCampaignView registers a subscriber's view on a campaign.
// Fork (location stats) -- country is the normalized CloudFront-Viewer-Country code, "" for unknown.
// Fork (client stats) -- client is the classified User-Agent token, "" for unknown; never the raw UA.
func (c *Core) RegisterCampaignView(campUUID, subUUID, country, client string) error {
	if _, err := c.q.RegisterCampaignView.Exec(campUUID, subUUID, country, client); err != nil {
		if pqErr, ok := err.(*pq.Error); ok && pqErr.Column == "campaign_id" {
			return nil
		}

		c.log.Printf("error registering campaign view: %s", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	return nil
}

// GetLinkURL returns the original URL for a link UUID without recording a click.
func (c *Core) GetLinkURL(linkUUID string) (string, error) {
	var url string
	if err := c.q.GetLinkURL.Get(&url, linkUUID); err != nil {
		c.log.Printf("error getting link URL: %s", err)
		return "", echo.NewHTTPError(http.StatusInternalServerError, c.i18n.Ts("public.errorProcessingRequest"))
	}
	return url, nil
}

// RegisterCampaignLinkClick registers a subscriber's link click on a campaign.
// Fork (location stats) -- country is the normalized CloudFront-Viewer-Country code, "" for unknown.
// Fork (client stats) -- client is the classified User-Agent token, "" for unknown; never the raw UA.
func (c *Core) RegisterCampaignLinkClick(linkUUID, campUUID, subUUID, country, client string) (string, error) {
	var url string
	if err := c.q.RegisterLinkClick.Get(&url, linkUUID, campUUID, subUUID, country, client); err != nil {
		if pqErr, ok := err.(*pq.Error); ok && pqErr.Column == "link_id" {
			return "", echo.NewHTTPError(http.StatusBadRequest, c.i18n.Ts("public.invalidLink"))
		}

		c.log.Printf("error registering link click: %s", err)
		return "", echo.NewHTTPError(http.StatusInternalServerError, c.i18n.Ts("public.errorProcessingRequest"))
	}

	return url, nil
}

// ExportCampaignViews returns an iterator with campaign views for streaming/exporting.
func (c *Core) ExportCampaignViews(since time.Time, batchSize int) func() ([]models.CampaignViewExport, error) {
	offset := 0
	return func() ([]models.CampaignViewExport, error) {
		var out []models.CampaignViewExport
		if err := c.q.ExportCampaignViews.Select(&out, since, batchSize, offset); err != nil {
			c.log.Printf("error exporting campaign views: %v", err)
			return nil, echo.NewHTTPError(http.StatusInternalServerError,
				c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.analytics}", "error", pqErrMsg(err)))
		}
		offset += len(out)
		return out, nil
	}
}

// ExportCampaignLinkClicks returns an iterator with campaign link click for streaming/exporting.
func (c *Core) ExportCampaignLinkClicks(since time.Time, batchSize int) func() ([]models.CampaignClickExport, error) {
	offset := 0
	return func() ([]models.CampaignClickExport, error) {
		var out []models.CampaignClickExport
		if err := c.q.ExportCampaignLinkClicks.Select(&out, since, batchSize, offset); err != nil {
			c.log.Printf("error exporting campaign link clicks: %v", err)
			return nil, echo.NewHTTPError(http.StatusInternalServerError,
				c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.analytics}", "error", pqErrMsg(err)))
		}
		offset += len(out)
		return out, nil
	}
}

// DeleteCampaignViews deletes campaign views older than a given date.
func (c *Core) DeleteCampaignViews(before time.Time) error {
	if _, err := c.q.DeleteCampaignViews.Exec(before); err != nil {
		c.log.Printf("error deleting campaign views: %s", err)
		return echo.NewHTTPError(http.StatusInternalServerError, c.i18n.Ts("public.errorProcessingRequest"))
	}

	return nil
}

// DeleteCampaignLinkClicks deletes campaign views older than a given date.
func (c *Core) DeleteCampaignLinkClicks(before time.Time) error {
	if _, err := c.q.DeleteCampaignLinkClicks.Exec(before); err != nil {
		c.log.Printf("error deleting campaign link clicks: %s", err)
		return echo.NewHTTPError(http.StatusInternalServerError, c.i18n.Ts("public.errorProcessingRequest"))
	}

	return nil
}

// DeleteCampaignShopLinkSnapshots deletes both shop-link snapshot tables' rows for campaigns whose
// snapshot was taken before a given date, in one statement.
// Fork (shop-link frozen, integrations SHOP-LINK-FROZEN-SPEC D6) -- run with the click GC.
func (c *Core) DeleteCampaignShopLinkSnapshots(before time.Time) error {
	if _, err := c.q.DeleteCampaignShopLinkSnapshots.Exec(before); err != nil {
		c.log.Printf("error deleting campaign shop-link snapshots: %s", err)
		return echo.NewHTTPError(http.StatusInternalServerError, c.i18n.Ts("public.errorProcessingRequest"))
	}

	return nil
}
