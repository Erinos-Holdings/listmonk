package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_55 is a FORK migration (utm_campaign frozen at first send, integrations
// listmonk/CAMPAIGN-GROUP-RENAME-SPEC D8), not an upstream release. Additive. In one transaction
// (SET LOCAL lock_timeout = '5s') it creates the table campaign_utm -- one row per campaign holding
// the utm_campaign value its clicks carry once it has been sent: source 'send' (frozen by the server
// at the campaign's first claim, cmd/manager_store.go::NextCampaigns, or by the admin endpoint's
// null form) or 'set' (written by the admin endpoint PUT /api/campaigns/:id/utm-campaign). Written
// only by the server; a campaign with no row computes the standard value live, as before.
//
// A table and not a campaigns column so an older image ignores it: ROLLBACK is pin the previous
// image and re-apply the host. No DDL reversal is needed.
//
// The version key sits after the fork's v6.2.54; re-key in the same rebase if upstream ships a
// v6.2.55. Idempotent by construction.
func V6_2_55(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(campaignUTMDDL); err != nil {
		return err
	}
	return tx.Commit()
}

// campaignUTMDDL is mirrored in schema.sql (the last block, comments aside). Keep the two identical
// (v6_2_55_db_test.go asserts it verbatim, and that it follows the v6.2.53 block).
const campaignUTMDDL = `
CREATE TABLE IF NOT EXISTS campaign_utm (
    campaign_id  INTEGER PRIMARY KEY REFERENCES campaigns(id) ON DELETE CASCADE,
    utm_campaign TEXT NOT NULL,
    source       TEXT NOT NULL CHECK (source IN ('send', 'set')),
    frozen_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
`
