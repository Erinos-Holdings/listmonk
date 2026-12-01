package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

// Fork (audience select, integrations listmonk/AUDIENCE-SELECT-SPEC D1/D4/D9/D10). The campaign page's
// Audience preview and the curated-creator registry. The fork stores and counts; who is in an audience
// is the SQL dispatch audience_members and which audience applies is the gate campaign_audience_key
// (schema.sql) -- nothing here re-implements either.
//
//   GET /api/campaigns/:id/audience-preview  campaigns:get_all / campaigns:get plus the campaign's list
//       permission (checkCampaignPerm, the campaign GET's). ?audience=<key|''> ?lang=<code>, each
//       optional (absent = the stored value; audience '' = the whole list; audience a registry key; lang
//       one of models.CampaignLangs; anything else 400). The fields FillAudience serves, for those
//       overrides: total, no_lang, audience_key, audience_excluded, skipped (+ purchased/silent shares),
//       to_send. The Send display reads it whenever the form's language or audience differs from the
//       saved one; the Audience helper's "N of M" is (total - audience_excluded) of total.
//   PUT /api/curated-creators  subscribers:manage (listmonk_sync -- the integrations HandleListmonkSync
//       Creator leg and CreatorMirrorReconcile). Body {"creators": [{"creator_id", "email_hash",
//       "canceled_at", "as_of"}]}, at most 1,000. Any refusal is a 400 and nothing is written. Two rows
//       for one creator_id keep the newest as_of. Newer wins against the stored row (equal rewrites).
//       {written, kept: [{creator_id, as_of, canceled_at}]} (kept = not written, stored as_of newer).
//   GET /api/curated-creators  subscribers:get_all -- {rows, active, last_received_at};
//       ?creator_id=<id> that row (null when none); ?after=<id>&limit=<n> a keyset page of every row
//       ({results, next}; next = the last id, null on the last page).

const (
	curatedMaxRows        = 1000
	curatedMaxIDLen       = 128
	curatedMaxFutureAhead = 24 * time.Hour
	keysetMaxLimit        = 1000
)

// reEmailHash is promo_email_hash's shape: 64 lower-case hex.
var reEmailHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

// audiencePreviewParams validates the preview overrides (D4): nil = absent (the stored value).
func audiencePreviewParams(q map[string][]string) (aud, lang *string, err error) {
	if v, ok := q["audience"]; ok {
		s := ""
		if len(v) > 0 {
			s = v[0]
		}
		if s != "" && !models.KnownAudience(s) {
			return nil, nil, fmt.Errorf("audience")
		}
		aud = &s
	}
	if v, ok := q["lang"]; ok {
		s := ""
		if len(v) > 0 {
			s = v[0]
		}
		known := false
		for _, l := range models.CampaignLangs {
			if l == s {
				known = true
				break
			}
		}
		if !known {
			return nil, nil, fmt.Errorf("lang")
		}
		lang = &s
	}
	return aud, lang, nil
}

// audiencePreviewOut is the preview's response: FillAudience's served fields for the overrides.
type audiencePreviewOut struct {
	Total            int     `json:"total"`
	NoLang           int     `json:"no_lang"`
	AudienceKey      *string `json:"audience_key"`
	AudienceExcluded int     `json:"audience_excluded"`
	Skipped          int     `json:"skipped"`
	SmartSkipped     int     `json:"smart_skipped"`
	PurchasedSkipped int     `json:"purchased_skipped"`
	SilentSkipped    int     `json:"silent_skipped"`
	ToSend           int     `json:"to_send"`
}

func previewOutOf(a core.LangAudience) audiencePreviewOut {
	out := audiencePreviewOut{
		Total: a.Total, NoLang: a.NoLang, AudienceExcluded: a.AudienceExcluded,
		Skipped:      a.Skipped + a.PurchasedSkipped + a.SilentSkipped,
		SmartSkipped: a.Skipped, PurchasedSkipped: a.PurchasedSkipped, SilentSkipped: a.SilentSkipped,
		ToSend: a.ToSend(),
	}
	if a.AudienceKey.Valid {
		k := a.AudienceKey.String
		out.AudienceKey = &k
	}
	return out
}

// GetCampaignAudiencePreview is the Send display's figures for the form's audience and language (D4).
// Read-only.
func (a *App) GetCampaignAudiencePreview(c echo.Context) error {
	id := getID(c)

	if err := a.checkCampaignPerm(auth.PermTypeGet, id, c); err != nil {
		return err
	}

	aud, lang, err := audiencePreviewParams(c.QueryParams())
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", err.Error()))
	}

	row, err := a.core.CampaignAudiencePreview(id, aud, lang)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{previewOutOf(row)})
}

// audienceEmptyWarning is the Start toast's rule (D5, A13): To send is 0 BECAUSE of the audience -- some
// of the list's audience is outside it and nobody is left to send to.
func audienceEmptyWarning(a core.LangAudience) bool {
	return a.AudienceExcluded > 0 && a.ToSend() == 0
}

// keysetParams reads ?after=&limit= (D10): paged reports whether either was given.
func keysetParams(q map[string][]string) (after string, limit int, paged bool, err error) {
	_, hasAfter := q["after"]
	_, hasLimit := q["limit"]
	if !hasAfter && !hasLimit {
		return "", 0, false, nil
	}
	if v := q["after"]; len(v) > 0 {
		after = v[0]
	}
	limit = keysetMaxLimit
	if v := q["limit"]; len(v) > 0 && v[0] != "" {
		n, e := strconv.Atoi(v[0])
		if e != nil || n < 1 || n > keysetMaxLimit {
			return "", 0, true, fmt.Errorf("limit must be 1-%d", keysetMaxLimit)
		}
		limit = n
	}
	return after, limit, true, nil
}

type curatedCreatorReq struct {
	CreatorID  string  `json:"creator_id"`
	EmailHash  string  `json:"email_hash"`
	CanceledAt *string `json:"canceled_at"`
	AsOf       string  `json:"as_of"`
}

type curatedCreatorsReq struct {
	Creators *[]curatedCreatorReq `json:"creators"`
}

// validateCuratedCreators checks a PUT body against now (D9) and returns the rows to upsert,
// de-duplicated by creator_id keeping the newest as_of (the later row on a tie). Any refusal returns an
// error and no rows.
func validateCuratedCreators(req curatedCreatorsReq, now time.Time) ([]core.CuratedCreatorRow, error) {
	if req.Creators == nil {
		return nil, fmt.Errorf("creators is required")
	}
	in := *req.Creators
	if len(in) > curatedMaxRows {
		return nil, fmt.Errorf("too many creators (%d > %d)", len(in), curatedMaxRows)
	}
	byID := map[string]core.CuratedCreatorRow{}
	order := []string{}
	for i, r := range in {
		if n := utf8.RuneCountInString(r.CreatorID); n < 1 || n > curatedMaxIDLen || hasControl(r.CreatorID) {
			return nil, fmt.Errorf("creator %d: creator_id must be 1-%d characters with no control character", i, curatedMaxIDLen)
		}
		if !reEmailHash.MatchString(r.EmailHash) {
			return nil, fmt.Errorf("creator %d: email_hash must be 64 lower-case hex characters", i)
		}
		at, err := time.Parse(time.RFC3339Nano, r.AsOf)
		if err != nil {
			return nil, fmt.Errorf("creator %d: as_of must be an RFC 3339 timestamp", i)
		}
		if at.After(now.Add(curatedMaxFutureAhead)) {
			return nil, fmt.Errorf("creator %d: as_of is more than 1 day in the future", i)
		}
		row := core.CuratedCreatorRow{CreatorID: r.CreatorID, EmailHash: r.EmailHash, AsOf: at.UTC()}
		if r.CanceledAt != nil {
			ct, err := time.Parse(time.RFC3339Nano, *r.CanceledAt)
			if err != nil {
				return nil, fmt.Errorf("creator %d: canceled_at must be null or an RFC 3339 timestamp", i)
			}
			ct = ct.UTC()
			row.CanceledAt = &ct
		}
		prev, seen := byID[r.CreatorID]
		if !seen {
			order = append(order, r.CreatorID)
		}
		if !seen || !row.AsOf.Before(prev.AsOf) {
			byID[r.CreatorID] = row
		}
	}
	sort.Strings(order)
	out := make([]core.CuratedCreatorRow, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out, nil
}

// PutCuratedCreators upserts the curated-creator registry (D9). Any refusal is a 400 and nothing is
// written.
func (a *App) PutCuratedCreators(c echo.Context) error {
	var req curatedCreatorsReq
	if err := json.NewDecoder(c.Request().Body).Decode(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "creators"))
	}
	rows, err := validateCuratedCreators(req, time.Now())
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	written, kept, err := a.core.UpsertCuratedCreators(rows)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{map[string]any{"written": written, "kept": kept}})
}

// GetCuratedCreators is the summary, one row (?creator_id=) or a keyset page (?after=&limit=) (D9/D10).
func (a *App) GetCuratedCreators(c echo.Context) error {
	q := c.QueryParams()
	if q.Has("creator_id") {
		out, err := a.core.GetCuratedCreator(q.Get("creator_id"))
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, okResp{out})
	}
	after, limit, paged, err := keysetParams(q)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	if paged {
		rows, err := a.core.GetCuratedCreatorsPage(after, limit)
		if err != nil {
			return err
		}
		var next *string
		if len(rows) == limit {
			n := rows[len(rows)-1].CreatorID
			next = &n
		}
		return c.JSON(http.StatusOK, okResp{map[string]any{"results": rows, "next": next}})
	}
	out, err := a.core.GetCuratedCreatorsSummary()
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}
