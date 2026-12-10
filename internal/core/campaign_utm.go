package core

// Fork (utm_campaign frozen at first send, integrations listmonk/CAMPAIGN-GROUP-RENAME-SPEC D8-D12):
// the campaign_utm reads and writes. The decisions (when to freeze, what value) are cmd's
// (linkFallbacks.freezeUTM, the claim hook, the admin endpoint); these are the statements only, and
// they return the database error as is -- the claim hook logs it, the endpoint answers 500.

import (
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

// GetCampaignUTM returns a campaign's frozen utm_campaign and whether it has a row.
func (c *Core) GetCampaignUTM(id int) (string, bool, error) {
	var v string
	if err := c.q.GetCampaignUTM.Get(&v, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	return v, true, nil
}

// FreezeCampaignUTM inserts the value with source 'send' unless the campaign already has a row (the
// first freeze wins), then reads the row back in a separate statement, so concurrent callers return
// the same stored value.
func (c *Core) FreezeCampaignUTM(id int, value string) (string, error) {
	if _, err := c.q.FreezeCampaignUTM.Exec(id, value); err != nil {
		return "", err
	}
	v, ok, err := c.GetCampaignUTM(id)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", sql.ErrNoRows
	}
	return v, nil
}

// SetCampaignUTM upserts the value with source 'set', overwriting any existing row.
func (c *Core) SetCampaignUTM(id int, value string) error {
	_, err := c.q.SetCampaignUTM.Exec(id, value)
	return err
}

// UnfrozenCampaignIDs returns, of ids, those with no campaign_utm row.
func (c *Core) UnfrozenCampaignIDs(ids []int) ([]int, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var out []int
	if err := c.q.GetUnfrozenCampaignIDs.Select(&out, pq.Array(ids)); err != nil {
		return nil, err
	}
	return out, nil
}
