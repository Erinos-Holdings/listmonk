package main

// Fork (integrations listmonk/LANGUAGE-CLONE-CLEANUP-SPEC) -- deleting a campaign clears what Language
// clone stored for it. Both delete routes call cleanupDeletedCampaigns with the deleted rows' own
// values (returned by the delete statements). The cleanup is the server's own: it needs no
// permission beyond the delete, and nothing here ever fails or delays the delete's answer.
//
//   D3  a deleted language version that never sent (started_at NULL, sent 0) loses the translated
//       images listed in its attribs.lang_clone.media that nothing left points at -- the rows (one
//       statement, core.DeleteUnreferencedMedia) and their stored files (deleteMediaObjects, the
//       Media page's own removal). Synchronous, before the answer; an error is one log line.
//   D1  every deleted campaign that is not a language version gets a signed `clone-clear` for its
//       text-free images in the clone bucket: at most 50 ids a request, in one background task,
//       after the answer. No review service configured -> nothing. Nothing retries.

import (
	"encoding/json"

	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/models"
)

// langCloneClearMax is the most campaign ids one `clone-clear` request names (the Lambda's
// MAX_CLEAR_IDS); more are sent as consecutive requests.
const langCloneClearMax = 50

// cleanupDeletedCampaigns runs D3 for each deleted campaign, then starts D1's background task.
func (a *App) cleanupDeletedCampaigns(gone []models.CampaignCleanup) {
	var english []int
	for _, g := range gone {
		a.deleteLangCloneMedia(g)
		if !g.LangClone {
			english = append(english, g.CampaignID)
		}
	}
	if len(english) == 0 {
		return
	}
	cfg := reviewConfig()
	if cfg.URL == "" {
		return
	}
	go a.clearLangCloneBlanks(cfg, english)
}

// deleteLangCloneMedia is D3 for one deleted campaign.
func (a *App) deleteLangCloneMedia(g models.CampaignCleanup) {
	ids := g.LangCloneMediaIDs()
	if len(ids) == 0 || !g.NeverSent() {
		return
	}
	deleted, err := a.core.DeleteUnreferencedMedia(ids)
	if err != nil {
		a.log.Printf("campaign delete: removing the language clone images of campaign %d (media %v) failed: %v", g.CampaignID, ids, err)
		return
	}
	if len(deleted) == 0 {
		return
	}
	gone := map[int]bool{}
	var deletedIDs []int
	for _, m := range deleted {
		if a.media != nil {
			deleteMediaObjects(a.media, m.Filename)
		}
		gone[m.ID] = true
		deletedIDs = append(deletedIDs, m.ID)
	}
	kept := []int{}
	for _, id := range ids {
		if !gone[id] {
			kept = append(kept, id)
		}
	}
	a.log.Printf("campaign delete: removed the language clone images of campaign %d: media %v deleted, %v kept", g.CampaignID, deletedIDs, kept)
}

// langCloneClearAnswer is the part of a `clone-clear` answer the fork reads.
type langCloneClearAnswer struct {
	OK      bool `json:"ok"`
	Cleared []struct {
		CampaignID int    `json:"campaignId"`
		Error      string `json:"error"`
	} `json:"cleared"`
}

// clearLangCloneBlanks is D1's background task: consecutive requests of at most 50 ids; a failed
// request is one log line naming its ids, and every id that answered an error is logged.
func (a *App) clearLangCloneBlanks(cfg core.ReviewConfig, ids []int) {
	for start := 0; start < len(ids); start += langCloneClearMax {
		chunk := ids[start:min(start+langCloneClearMax, len(ids))]
		raw, err := core.RequestLangClone(cfg, map[string]any{"mode": "clone-clear", "campaignIds": chunk}, core.MaxLangCloneResponseBytes)
		if err != nil {
			a.log.Printf("campaign delete: clearing the text-free images of campaigns %v failed: %v", chunk, err)
			continue
		}
		var ans langCloneClearAnswer
		if err := json.Unmarshal(raw, &ans); err != nil || !ans.OK {
			a.log.Printf("campaign delete: clearing the text-free images of campaigns %v was refused: %.300s", chunk, raw)
			continue
		}
		for _, c := range ans.Cleared {
			if c.Error != "" {
				a.log.Printf("campaign delete: clearing the text-free images of campaign %d failed: %.300s", c.CampaignID, c.Error)
			}
		}
	}
}
