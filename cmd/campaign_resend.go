package main

// Fork (full-mailbox retry, integrations listmonk/MAILBOX-FULL-RETRY-SPEC D5/D6/D8/D9.3).
//
//	POST /api/campaigns/:id/resend         campaigns:resend (only) + the status PUT's campaign check
//	GET  /api/campaigns/resends/unsent     campaigns:resend (only)
//
// A finished transactional campaign re-sends itself ONCE to a named recipient whose bounce the
// ListmonkBounce Lambda classed as a full mailbox. The Lambda proposes; this endpoint decides --
// every "never" of the spec is applied by queries/resends.sql resend-decide in one statement that
// also claims the accepted ids (the campaign_resends primary key is "never twice"). Each claimed id
// is then rendered and queued like a test send (no pipe: sent / to_send / campaign_send_failures and
// the error threshold are untouched, D7). A failure between the claim and the queue stamps the row's
// error at once; a row is never retried and never deleted by code.

import (
	"net/http"
	"strings"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

type resendReq struct {
	SubscriberIDs []int `json:"subscriber_ids"`
	// DryRun defaults to TRUE when absent (D5): only an explicit false sends.
	DryRun *bool `json:"dry_run"`
}

type resendRefused struct {
	ID     int    `json:"id"`
	Reason string `json:"reason"`
}

type resendResp struct {
	DryRun   bool            `json:"dry_run"`
	Accepted []int           `json:"accepted"`
	Refused  []resendRefused `json:"refused"`
}

// resendRefuse is a campaign-level refusal: HTTP 400, nothing written, the body carries the reason
// code the Lambda branches on (D9.1).
func resendRefuse(c echo.Context, reason, msg string) error {
	return c.JSON(http.StatusBadRequest, struct {
		Message string `json:"message"`
		Reason  string `json:"reason"`
	}{msg, reason})
}

// ResendCampaign is POST /api/campaigns/:id/resend.
func (a *App) ResendCampaign(c echo.Context) error {
	id := getID(c)

	// The per-campaign access check PUT /api/campaigns/:id/status applies.
	if err := a.checkCampaignPerm(auth.PermTypeManage, id, c); err != nil {
		return err
	}

	var req resendReq
	if err := c.Bind(&req); err != nil {
		return resendRefuse(c, models.ResendBadRequest, "invalid request body")
	}
	if n := len(req.SubscriberIDs); n < 1 || n > models.ResendMaxSubscribersPerCall {
		return resendRefuse(c, models.ResendBadRequest, "subscriber_ids must hold 1 to 100 ids")
	}
	// A repeated id is one id.
	seen := make(map[int]bool, len(req.SubscriberIDs))
	ids := make([]int, 0, len(req.SubscriberIDs))
	for _, s := range req.SubscriberIDs {
		if !seen[s] {
			seen[s] = true
			ids = append(ids, s)
		}
	}

	camp, ok, err := a.core.GetResendCampaign(id)
	if err != nil {
		a.log.Printf("campaign %d resend: reading the campaign: %v", id, err)
		return echo.NewHTTPError(http.StatusInternalServerError, "error reading the campaign")
	}
	if !ok {
		return resendRefuse(c, models.ResendCampaignNotFound, "campaign not found")
	}
	if camp.Type != models.CampaignTypeRegular || camp.Evergreen || camp.Status != models.CampaignStatusFinished ||
		camp.Messenger != "email" || camp.Lists != 1 || camp.LiveLists != 1 {
		return resendRefuse(c, models.ResendNotEligible, "only a finished regular email campaign with exactly one list can re-send")
	}
	if !camp.Transactional.Valid || !camp.Transactional.Bool {
		return resendRefuse(c, models.ResendNotTransactional, "the campaign's list is not transactional")
	}

	dryRun := req.DryRun == nil || *req.DryRun
	user := auth.GetUser(c)
	by := strings.TrimSpace(user.Username)
	if by == "" {
		by = "unknown"
	}

	rows, err := a.core.ResendDecide(id, ids, dryRun, by)
	if err != nil {
		a.log.Printf("campaign %d resend: decide: %v", id, err)
		return echo.NewHTTPError(http.StatusInternalServerError, "error deciding the re-send")
	}
	// The statement re-checks the campaign in its own snapshot; no rows = it changed since the read.
	if len(rows) != len(ids) {
		return resendRefuse(c, models.ResendNotEligible, "the campaign is no longer eligible")
	}

	out := resendResp{DryRun: dryRun, Accepted: []int{}, Refused: []resendRefused{}}
	for _, r := range rows {
		if r.Reason == "" {
			out.Accepted = append(out.Accepted, r.ID)
		} else {
			out.Refused = append(out.Refused, resendRefused{ID: r.ID, Reason: r.Reason})
		}
	}
	a.log.Printf("campaign %d resend by %s: dry_run=%v accepted=%v refused=%d", id, by, dryRun, out.Accepted, len(out.Refused))

	if !dryRun && len(out.Accepted) > 0 {
		a.queueResends(id, out.Accepted)
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// queueResends renders and queues one message per CLAIMED id. Any failure before the queue accepts
// a message stamps that row's error at once (D6); a campaign-level failure (load, inline images,
// template compile, attachments) stamps every claimed row. Nothing is retried.
func (a *App) queueResends(campID int, ids []int) {
	stamp := func(subID int, err error) {
		msg := "re-send failed before the queue"
		if err != nil {
			msg = err.Error()
		}
		a.log.Printf("campaign %d resend: subscriber %d not queued: %s", campID, subID, msg)
		if serr := a.core.MarkResendError(campID, subID, msg); serr != nil {
			a.log.Printf("campaign %d resend: stamping subscriber %d: %v", campID, subID, serr)
		}
	}
	stampAll := func(err error) {
		for _, s := range ids {
			stamp(s, err)
		}
	}

	camp, err := a.core.GetCampaignForResend(campID)
	if err != nil {
		stampAll(err)
		return
	}
	if err := a.manager.PrepareResendCampaign(&camp); err != nil {
		stampAll(err)
		return
	}

	for _, subID := range ids {
		sub, err := a.core.GetSubscriber(subID, "", "")
		if err != nil {
			stamp(subID, err)
			continue
		}
		msg, err := a.manager.NewCampaignResendMessage(&camp, sub)
		if err != nil {
			stamp(subID, err)
			continue
		}
		if err := a.manager.PushCampaignMessage(msg); err != nil {
			stamp(subID, err)
			continue
		}
		a.log.Printf("campaign %d resend: queued subscriber %d", campID, subID)
	}
}

// GetUnsentResends is GET /api/campaigns/resends/unsent (D9.3).
func (a *App) GetUnsentResends(c echo.Context) error {
	out, err := a.core.GetUnsentResends()
	if err != nil {
		a.log.Printf("unsent resends: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "error reading re-sends")
	}
	return c.JSON(http.StatusOK, okResp{out})
}
