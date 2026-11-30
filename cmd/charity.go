package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/labstack/echo/v4"
)

// Fork (charity audience, integrations listmonk/CHARITY-AUDIENCE-SPEC D2/D5). The charity feed and the
// campaign page's "Charity customers only" preview. The fork stores and counts; who is in the audience
// is the SQL function charity_audience and whether it applies is charity_applies (schema.sql) --
// nothing here re-implements either.
//
//   PUT /api/charity/creators  subscribers:manage (the listmonk_sync user the Site-Config leg writes
//       with). Body {"creators": [{"creator_id", "slug", "charity_id", "donation_type",
//       "branding_name", "tier", "as_of"}]}, at most 1,000. Any refusal is a 400 and nothing is
//       written. Two rows for one creator_id keep the newest as_of. Newer wins against the stored row.
//       {written, kept: [{creator_id, as_of, charity_id}]} (kept = not written, stored as_of newer).
//   GET /api/charity/creators  subscribers:get_all -- {rows, on, last_received_at}; ?creator_id=<id>
//       that creator's row (null when none).
//   GET /api/campaigns/:id/charity-audience  campaigns:get_all / campaigns:get plus the campaign's list
//       permission -- {members, total}: the audience and its charity members with the toggle treated
//       as on (the editor's "N of M" before a save).

const (
	charityMaxRows        = 1000
	charityMaxIDLen       = 128
	charityMaxStringLen   = 256
	charityMaxFutureAhead = 24 * time.Hour
)

type charityCreatorReq struct {
	CreatorID    string  `json:"creator_id"`
	Slug         *string `json:"slug"`
	CharityID    *string `json:"charity_id"`
	DonationType *string `json:"donation_type"`
	BrandingName *string `json:"branding_name"`
	Tier         *string `json:"tier"`
	AsOf         string  `json:"as_of"`
}

type charityCreatorsReq struct {
	Creators *[]charityCreatorReq `json:"creators"`
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// charityOptional validates one optional string field: nil or empty (after trimming) is NULL; else
// at most 256 characters with no control character.
func charityOptional(v *string) (*string, bool) {
	if v == nil {
		return nil, true
	}
	s := strings.TrimSpace(*v)
	if s == "" {
		return nil, true
	}
	if utf8.RuneCountInString(s) > charityMaxStringLen || hasControl(s) {
		return nil, false
	}
	return &s, true
}

// validateCharityCreators checks a PUT body against now (D5) and returns the rows to upsert,
// de-duplicated by creator_id keeping the newest as_of (the later row on a tie). Any refusal returns
// an error and no rows.
func validateCharityCreators(req charityCreatorsReq, now time.Time) ([]core.CharityCreatorRow, error) {
	if req.Creators == nil {
		return nil, fmt.Errorf("creators is required")
	}
	in := *req.Creators
	if len(in) > charityMaxRows {
		return nil, fmt.Errorf("too many creators (%d > %d)", len(in), charityMaxRows)
	}
	byID := map[string]core.CharityCreatorRow{}
	order := []string{}
	for i, r := range in {
		if n := utf8.RuneCountInString(r.CreatorID); n < 1 || n > charityMaxIDLen || hasControl(r.CreatorID) {
			return nil, fmt.Errorf("creator %d: creator_id must be 1-%d characters with no control character", i, charityMaxIDLen)
		}
		at, err := time.Parse(time.RFC3339Nano, r.AsOf)
		if err != nil {
			return nil, fmt.Errorf("creator %d: as_of must be an RFC 3339 timestamp", i)
		}
		if at.After(now.Add(charityMaxFutureAhead)) {
			return nil, fmt.Errorf("creator %d: as_of is more than 1 day in the future", i)
		}
		row := core.CharityCreatorRow{CreatorID: r.CreatorID, AsOf: at.UTC()}
		fields := []struct {
			name string
			in   *string
			out  **string
		}{
			{"slug", r.Slug, &row.Slug}, {"charity_id", r.CharityID, &row.CharityID},
			{"donation_type", r.DonationType, &row.DonationType}, {"branding_name", r.BrandingName, &row.BrandingName},
			{"tier", r.Tier, &row.Tier},
		}
		for _, f := range fields {
			v, ok := charityOptional(f.in)
			if !ok {
				return nil, fmt.Errorf("creator %d: %s must be at most %d characters with no control character", i, f.name, charityMaxStringLen)
			}
			*f.out = v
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
	out := make([]core.CharityCreatorRow, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out, nil
}

// PutCharityCreators upserts the charity feed (D5). Any refusal is a 400 and nothing is written.
func (a *App) PutCharityCreators(c echo.Context) error {
	var req charityCreatorsReq
	if err := json.NewDecoder(c.Request().Body).Decode(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "creators"))
	}
	rows, err := validateCharityCreators(req, time.Now())
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	written, kept, err := a.core.UpsertCharityCreators(rows)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{map[string]any{"written": written, "kept": kept}})
}

// GetCharityCreators is the summary, or with ?creator_id= one creator's row (D5).
func (a *App) GetCharityCreators(c echo.Context) error {
	if c.QueryParams().Has("creator_id") {
		out, err := a.core.GetCharityCreator(c.QueryParam("creator_id"))
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, okResp{out})
	}
	out, err := a.core.GetCharityCreatorsSummary()
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// GetCampaignCharityAudience is the toggle row's live "N of M" (D2): the same count path
// (get-campaign-lang-audience) with the gate's preview flag on. {members, total}. Read-only.
func (a *App) GetCampaignCharityAudience(c echo.Context) error {
	id := getID(c)

	if err := a.checkCampaignPerm(auth.PermTypeGet, id, c); err != nil {
		return err
	}

	aud, err := a.core.CampaignCharityPreview(id)
	if err != nil {
		return err
	}
	members := aud.Total - aud.CharitySkipped
	if members < 0 {
		members = 0
	}
	return c.JSON(http.StatusOK, okResp{map[string]int{"members": members, "total": aud.Total}})
}
