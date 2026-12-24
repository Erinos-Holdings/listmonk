package models

import (
	"encoding/json"

	null "gopkg.in/volatiletech/null.v6"
)

// Fork (integrations listmonk/LANGUAGE-CLONE-CLEANUP-SPEC D1/D3) -- what a deleted campaign's own row
// said that the delete's cleanup needs, returned by the delete statements themselves (never a read
// before the delete: the by-query delete has no id list, and a pre-read could differ from the row
// actually deleted).

// LangCloneMediaMax is the most media ids a `lang_clone.media` list may hold (D3); a longer list is
// treated as absent.
const LangCloneMediaMax = 100

// CampaignCleanup is one deleted campaign's cleanup fields. The delete statements alias them
// cleanup_* so they never collide with the campaign_actions columns they are scanned beside.
type CampaignCleanup struct {
	CampaignID int `db:"-" json:"-"`
	// LangClone is true when the deleted row's attribs held a `lang_clone` key (a language version).
	LangClone bool `db:"cleanup_lang_clone" json:"-"`
	// Media is attribs.lang_clone.media as JSON text; NULL when absent.
	Media     null.String `db:"cleanup_media" json:"-"`
	StartedAt null.Time   `db:"cleanup_started_at" json:"-"`
	Sent      int         `db:"cleanup_sent" json:"-"`
}

// NeverSent is D3 condition 1: the deleted campaign's started_at was NULL and its sent was 0.
func (c CampaignCleanup) NeverSent() bool {
	return !c.StartedAt.Valid && c.Sent == 0
}

// LangCloneMediaIDs reads `lang_clone.media` defensively (D3): an array of at most
// LangCloneMediaMax positive integers, or nil for anything else (absent, not an array, a string or
// fractional or non-positive member, too long). An empty array is nil too.
func (c CampaignCleanup) LangCloneMediaIDs() []int {
	if !c.Media.Valid {
		return nil
	}
	var raw []json.RawMessage
	if err := json.Unmarshal([]byte(c.Media.String), &raw); err != nil || len(raw) == 0 || len(raw) > LangCloneMediaMax {
		return nil
	}
	out := make([]int, 0, len(raw))
	for _, r := range raw {
		var f float64
		if err := json.Unmarshal(r, &f); err != nil {
			return nil
		}
		n := int(f)
		if float64(n) != f || n <= 0 {
			return nil
		}
		out = append(out, n)
	}
	return out
}
