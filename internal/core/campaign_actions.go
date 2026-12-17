package core

// Fork (campaign action log, integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC) -- the insert-only
// campaign_actions record (queries/campaign_actions.sql). User-initiated rows are written in the
// same transaction as the change (D3: UpdateCampaignStatus, UpdateCampaign's implicit unschedule,
// WriteCampaignSet's per-member unschedule, and the two delete statements); the sender's system
// rows are best-effort (D5, RecordSystemCampaignAction). One log line per recorded row, after the
// commit (D6).

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

// campaignActionState is lock-campaign-action-state's row.
type campaignActionState struct {
	Status string `db:"status"`
	Name   string `db:"name"`
}

// lockCampaignActionStateTx reads (and, the first time in tx, locks) the campaign's status and
// name. sql.ErrNoRows when the campaign does not exist.
func (c *Core) lockCampaignActionStateTx(tx *sqlx.Tx, id int) (campaignActionState, error) {
	var st campaignActionState
	err := tx.Stmtx(c.q.LockCampaignActionState).Get(&st, id)
	return st, err
}

// recordTransitionTx is D3's insert after a user write in tx: it reads the status the write stored
// (the row is already locked by tx) and, when D2's rule names an action for from -> stored, inserts
// the row. nil, nil = nothing to record (the stored status equals the locked previous one).
func (c *Core) recordTransitionTx(tx *sqlx.Tx, id int, from string, actor models.CampaignActor) (*models.CampaignAction, error) {
	st, err := c.lockCampaignActionStateTx(tx, id)
	if err != nil {
		return nil, err
	}
	action := models.CampaignActionFor(from, st.Status)
	if action == "" {
		return nil, nil
	}
	var row models.CampaignAction
	if err := tx.Stmtx(c.q.InsertCampaignAction).Get(&row, id, st.Name, action, from, st.Status,
		actor.Kind, actor.UserID, actor.UserName); err != nil {
		return nil, err
	}
	return &row, nil
}

// logCampaignActions writes D6's line for each recorded row. Call only after the commit.
func (c *Core) logCampaignActions(rows ...models.CampaignAction) {
	for _, r := range rows {
		c.log.Println(r.LogLine())
	}
}

// RecordSystemCampaignAction is D5's best-effort system row (auto_pause, auto_cancel, finish),
// called by the sender only after its own status write returned no error. The row carries the
// campaign's CURRENT name and no from_status; a campaign that is gone gets no row (and no error).
// The caller logs a returned error and carries on -- it never stops, slows or retries the sender.
func (c *Core) RecordSystemCampaignAction(id int, action, toStatus, reason string) error {
	var row models.CampaignAction
	if err := c.q.InsertSystemCampaignAction.Get(&row, id, action, toStatus, reason); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	c.logCampaignActions(row)
	return nil
}

// GetCampaignActions returns one campaign's rows, newest first (D7). The campaign need not exist.
func (c *Core) GetCampaignActions(id int) ([]models.CampaignAction, error) {
	out := []models.CampaignAction{}
	if err := c.q.GetCampaignActions.Select(&out, id); err != nil {
		c.log.Printf("error fetching campaign actions: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaign}", "error", pqErrMsg(err)))
	}
	return out, nil
}

// QueryCampaignActions returns every row (deleted campaigns' included), newest first, optionally
// for one campaign (campID > 0), paginated (limit < 1 = all), and the total (D7).
func (c *Core) QueryCampaignActions(campID, offset, limit int) ([]models.CampaignAction, int, error) {
	out := []models.CampaignAction{}
	if err := c.q.QueryCampaignActions.Select(&out, campID, offset, limit); err != nil {
		c.log.Printf("error querying campaign actions: %v", err)
		return nil, 0, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaigns}", "error", pqErrMsg(err)))
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}
