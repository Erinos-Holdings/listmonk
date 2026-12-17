package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_60 is a FORK migration (campaign action log, integrations
// listmonk/CAMPAIGN-ACTION-LOG-SPEC D1), not an upstream release. In one transaction (SET LOCAL
// lock_timeout = '5s') it creates campaign_actions and its (campaign_id, created_at DESC) index:
// one row per start, schedule, pause, resume, cancel, unschedule or delete with the acting user
// (written atomically with the user's change), plus best-effort system rows for auto_pause,
// auto_cancel and finish. No FK to campaigns (rows outlive the campaign) or users (users can be
// deleted); campaign_name and user_name are snapshots. Insert-only: no application query updates or
// deletes a row (LISTMONK-HAZARDS), and there is no retention job. No backfill (D9).
//
// ROLLBACK: re-release the previous image. The table is inert under it (nothing older reads or
// writes it). No DDL reversal is needed.
//
// The version key sits after the fork's v6.2.59; re-key in the same rebase if upstream ships a
// v6.2.60. Idempotent by construction.
func V6_2_60(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(campaignActionsDDL); err != nil {
		return err
	}
	return tx.Commit()
}

// campaignActionsDDL is mirrored verbatim in schema.sql (at its end, after the v6.2.57 block). Keep the two
// identical (TestMigrationV6_2_60 asserts it).
const campaignActionsDDL = `
CREATE TABLE IF NOT EXISTS campaign_actions (
    id            BIGSERIAL PRIMARY KEY,
    campaign_id   INTEGER NOT NULL,
    campaign_name TEXT NOT NULL,
    action        TEXT NOT NULL,
    from_status   TEXT NULL,
    to_status     TEXT NULL,
    actor_kind    TEXT NOT NULL CHECK (actor_kind IN ('user', 'api', 'system')),
    user_id       INTEGER NULL,
    user_name     TEXT NULL,
    reason        TEXT NULL,
    created_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_campaign_actions_campaign ON campaign_actions (campaign_id, created_at DESC);
`
