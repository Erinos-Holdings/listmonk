package core

// Fork (integrations listmonk/CAMPAIGN-TAG-FILTER-SPEC D2/D3) -- the tags-only campaign write and
// the tag options of the navbar Tag selector.

import (
	"database/sql"
	"net/http"
	"slices"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
)

// MaxTagLen is the campaigns.tags column's width (VARCHAR(100)), in characters.
const MaxTagLen = 100

// UpdateCampaignTags (D2) adds and removes tags on a campaign of any status in one atomic UPDATE and
// returns its new tags. Both arrays go through normalizeTags; nothing left in either, a tag over
// MaxTagLen and a tag in both are 400s; duplicates inside add collapse. It writes tags alone.
func (c *Core) UpdateCampaignTags(id int, add, remove []string) ([]string, error) {
	invalid := echo.NewHTTPError(http.StatusBadRequest, c.i18n.Ts("globals.messages.invalidFields", "name", "tags"))

	add, remove = normalizeTags(add), normalizeTags(remove)
	if len(add)+len(remove) == 0 {
		return nil, invalid
	}
	uniq := []string{}
	for _, t := range add {
		if utf8.RuneCountInString(t) > MaxTagLen || slices.Contains(remove, t) {
			return nil, invalid
		}
		if !slices.Contains(uniq, t) {
			uniq = append(uniq, t)
		}
	}
	for _, t := range remove {
		if utf8.RuneCountInString(t) > MaxTagLen {
			return nil, invalid
		}
	}
	if remove == nil {
		remove = []string{}
	}

	var out pq.StringArray
	if err := c.q.UpdateCampaignTags.Get(&out, id, pq.StringArray(uniq), pq.StringArray(remove)); err != nil {
		if err == sql.ErrNoRows {
			return nil, echo.NewHTTPError(http.StatusBadRequest,
				c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.campaign}"))
		}
		c.log.Printf("error updating campaign tags: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}

	return []string(out), nil
}

// GetCampaignTags (D3) returns the distinct tags, sorted, of the campaigns the caller can read: the
// union of the campaign list's set (list: the GET /api/campaigns scope) and the analytics picker's
// set (analytics), each nil when the caller does not hold that route's permission. Each set comes
// from its own route's statement -- query-campaigns and query-analytics-campaigns -- so no scoping
// predicate has a second copy.
func (c *Core) GetCampaignTags(list *CampaignListScope, analytics *AnalyticsCampaignScope) ([]string, error) {
	fail := func(err error) ([]string, error) {
		c.log.Printf("error fetching campaign tags: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaigns}", "error", pqErrMsg(err)))
	}

	ids := []int{}
	if list != nil {
		_, stmt := makeSearchQuery("", "created_at", SortDesc, c.q.QueryCampaigns, campQuerySortFields)
		var got []int
		if err := c.db.Select(&got, IDsStmt(stmt), queryCampaignsArgs(nil, nil, "", list.All, list.Lists, nil, nil, nil, "", 0, 0)...); err != nil {
			return fail(err)
		}
		ids = append(ids, got...)
	}
	if analytics != nil {
		var got []int
		if err := c.q.QueryAnalyticsCampaignIDs.Select(&got, pq.Array([]int{}), "", 0,
			analytics.All, pq.Array(analytics.Lists), analytics.StartedOnly, nil, pq.Array([]int{}), pq.Array(analytics.Full), ""); err != nil {
			return fail(err)
		}
		ids = append(ids, got...)
	}

	out := []string{}
	if err := c.q.GetCampaignTags.Select(&out, pq.Array(ids)); err != nil {
		return fail(err)
	}
	return out, nil
}

// CampaignListScope is the permission scope of GET /api/campaigns: every campaign, else those on
// Lists.
type CampaignListScope struct {
	All   bool
	Lists []int
}

// AnalyticsCampaignScope is the permission scope of the Campaign Analytics picker
// (QueryAnalyticsCampaigns' allCampaigns, permittedLists, startedOnly and fullLists).
type AnalyticsCampaignScope struct {
	All         bool
	Lists       []int
	StartedOnly bool
	Full        []int
}
