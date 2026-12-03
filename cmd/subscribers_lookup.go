package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
)

// Fork (integrations lambda/clerk-sms/RECONCILE-LOOKUP-SPEC D1). The batched exact-email read.
//
//   POST /api/subscribers/lookup  subscribers:get_all ONLY (a get_all holder can already read every
//       subscriber through GET /api/subscribers -- this grants nothing new, only speed; a list-scoped
//       subscribers:get user gets 403). Body {"emails": ["…", …]}: 1-500 strings, each at most 1,000
//       characters after trimming (the fork's email ceiling, subimporter/preset.go). Each is trimmed
//       and lowercased; an empty-after-trim entry is ignored; duplicates collapse. No address-syntax
//       check -- a junk string is a key that matches nothing. Any refusal is a 400 and nothing is read.
//       {"data": {"results": [{"id", "email", "attribs"}, …]}} -- one entry per stored subscriber
//       whose LOWER(email) equals a requested address, every status; absent addresses are absent.
//
// Hazard: never widen the permission to subscribers:get, and never turn the match into a pattern
// (regex, LIKE, name) -- it is exact on LOWER(email), served by idx_subs_email.

const (
	lookupMaxEmails   = 500
	lookupMaxEmailLen = 1000
)

// validateLookupEmails parses a lookup body and returns the normalized, de-duplicated addresses (in
// first-seen order). Any refusal returns an error and no addresses.
func validateLookupEmails(body []byte) ([]string, error) {
	var req struct {
		Emails *[]json.RawMessage `json:"emails"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, fmt.Errorf("emails must be an array of strings")
	}
	if req.Emails == nil {
		return nil, fmt.Errorf("emails is required")
	}
	raw := *req.Emails
	if len(raw) < 1 || len(raw) > lookupMaxEmails {
		return nil, fmt.Errorf("emails must hold 1-%d entries", lookupMaxEmails)
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for i, r := range raw {
		// A JSON null would unmarshal into a string silently: only a string literal is a string.
		var s string
		if len(r) == 0 || r[0] != '"' || json.Unmarshal(r, &s) != nil {
			return nil, fmt.Errorf("emails[%d] must be a string", i)
		}
		s = strings.TrimSpace(s)
		if utf8.RuneCountInString(s) > lookupMaxEmailLen {
			return nil, fmt.Errorf("emails[%d] is longer than %d characters", i, lookupMaxEmailLen)
		}
		if s == "" {
			continue
		}
		s = strings.ToLower(s)
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}

// LookupSubscribers handles POST /api/subscribers/lookup (D1).
func (a *App) LookupSubscribers(c echo.Context) error {
	// 4 MiB holds 500 maximal entries even fully \u-escaped (500 x 1,000 x 6 bytes); a longer body is
	// truncated, fails to parse and is a 400.
	body, err := io.ReadAll(io.LimitReader(c.Request().Body, 4<<20))
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "could not read the request body")
	}
	emails, err := validateLookupEmails(body)
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	out, err := a.core.LookupSubscribersByEmail(emails)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{map[string]any{"results": out}})
}
