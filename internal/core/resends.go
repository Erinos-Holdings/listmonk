package core

// Fork (full-mailbox retry, integrations listmonk/MAILBOX-FULL-RETRY-SPEC D5/D6/D8/D9): the
// campaign_resends statements (queries/resends.sql). The decisions are SQL's (resend-decide) and
// the handler's (cmd/campaign_resend.go); these return the database error as is.

import (
	"database/sql"
	"errors"

	"github.com/knadh/listmonk/models"
	"github.com/lib/pq"
)

// GetResendCampaign returns a campaign's D5 campaign-level facts, and false when it does not exist.
func (c *Core) GetResendCampaign(id int) (models.ResendCampaign, bool, error) {
	var out models.ResendCampaign
	if err := c.q.GetResendCampaign.Get(&out, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, false, nil
		}
		return out, false, err
	}
	return out, true, nil
}

// ResendDecide runs D5's one statement: every distinct id decided, and (live) the accepted ones
// claimed in campaign_resends. No rows = the campaign is not eligible in the statement's snapshot.
func (c *Core) ResendDecide(campID int, subIDs []int, dryRun bool, requestedBy string) ([]models.ResendDecision, error) {
	out := []models.ResendDecision{}
	if err := c.q.ResendDecide.Select(&out, campID, pq.Array(subIDs), dryRun, requestedBy); err != nil {
		return nil, err
	}
	return out, nil
}

// GetCampaignForResend loads the campaign as the send path does (D8): the frozen template body and
// the campaign_media attachment ids.
func (c *Core) GetCampaignForResend(id int) (models.Campaign, error) {
	var out models.Campaign
	err := c.q.GetCampaignForResend.Get(&out, id)
	return out, err
}

// MarkResendError stamps error on a claimed, unstamped re-send (a failure before the queue).
func (c *Core) MarkResendError(campID, subID int, msg string) error {
	if msg == "" {
		msg = "re-send failed before the queue"
	}
	_, err := c.q.MarkResendAttempted.Exec(campID, subID, msg)
	return err
}

// GetUnsentResends returns D9.3's rows: claimed in the last 7 days, no sent_at, and errored or
// claimed over an hour ago.
func (c *Core) GetUnsentResends() ([]models.UnsentResend, error) {
	out := []models.UnsentResend{}
	if err := c.q.GetUnsentResends.Select(&out); err != nil {
		return nil, err
	}
	return out, nil
}
