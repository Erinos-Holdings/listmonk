package main

// Fork (utm_campaign frozen at first send, integrations listmonk/CAMPAIGN-GROUP-RENAME-SPEC D12): the
// admin write of a campaign's frozen utm_campaign.
//
//	PUT /api/campaigns/:id/utm-campaign   route campaigns:manage_all; the handler adds
//	                                      campaigns:review_structure (the admin rename pair)
//
//	{"utm_campaign": "<text>"}  trimmed, 1-200 characters, no control character, else 400; upserts
//	                            the row with source 'set' (overwrites). The backfill and corrections.
//	{"utm_campaign": null}      linkFallbacks.freezeUTM -- keeps an existing row, else freezes the
//	                            standard value; 409 campaigns.utmUnresolved when the brand does not
//	                            resolve.
//
// Unknown id -> 404. A body without the key -> 400 (an absent key is never read as null). A campaign
// with no started_at -> 409 campaigns.utmNotStarted for both forms (nothing is frozen before a first
// send). Returns the campaign. No delete. The click path reads the row through the campaign cache,
// so a change shows in clicks within linkCacheTTL.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
)

// utmCampaignMax is D12's length limit, in characters.
const utmCampaignMax = 200

// parseUTMCampaignBody reads D12's body: (value, isNull, ok). ok is false for a body that is not a
// JSON object, lacks the utm_campaign key, or carries a value that is neither a string nor null.
func parseUTMCampaignBody(b []byte) (string, bool, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || raw == nil {
		return "", false, false
	}
	v, has := raw["utm_campaign"]
	if !has {
		return "", false, false
	}
	if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
		return "", true, true
	}
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		return "", false, false
	}
	return s, false, true
}

// validUTMCampaign is D12's text rule over the trimmed value: 1-200 characters, no control character.
func validUTMCampaign(s string) bool {
	n := utf8.RuneCountInString(s)
	if n < 1 || n > utmCampaignMax || !utf8.ValidString(s) {
		return false
	}
	return strings.IndexFunc(s, unicode.IsControl) < 0
}

// UpdateCampaignUTM handles PUT /api/campaigns/:id/utm-campaign (D12).
func (a *App) UpdateCampaignUTM(c echo.Context) error {
	if err := a.requireRenamePerm(c); err != nil {
		return err
	}
	id := getID(c)
	cm, err := a.core.GetCampaign(id, "", "")
	if err != nil {
		return as404(err)
	}

	body, err := io.ReadAll(io.LimitReader(c.Request().Body, 64*1024))
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.utmInvalid"))
	}
	value, isNull, ok := parseUTMCampaignBody(body)
	if !ok {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.utmInvalid"))
	}
	value = strings.TrimSpace(value)
	if !isNull && !validUTMCampaign(value) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.utmInvalid"))
	}

	if !cm.StartedAt.Valid {
		return echo.NewHTTPError(http.StatusConflict, a.i18n.T("campaigns.utmNotStarted"))
	}

	if isNull {
		_, frozen, err := a.linkFallbacks.freezeUTM(cm)
		if err != nil {
			a.log.Printf("error freezing utm_campaign for campaign %d: %v", id, err)
			return echo.NewHTTPError(http.StatusInternalServerError,
				a.i18n.Ts("globals.messages.errorUpdating", "name", "utm_campaign", "error", err.Error()))
		}
		if !frozen {
			return echo.NewHTTPError(http.StatusConflict, a.i18n.T("campaigns.utmUnresolved"))
		}
	} else if err := a.core.SetCampaignUTM(id, value); err != nil {
		a.log.Printf("error setting utm_campaign for campaign %d: %v", id, err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			a.i18n.Ts("globals.messages.errorUpdating", "name", "utm_campaign", "error", err.Error()))
	}

	out, err := a.core.GetCampaign(id, "", "")
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}
