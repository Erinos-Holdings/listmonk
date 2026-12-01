package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_51 is a FORK migration (campaign unsubscribes, integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC
// D1), not an upstream release. Additive. In one transaction (SET LOCAL lock_timeout = '5s') it creates
// the table campaign_unsubscribes -- which campaign a person's own unsubscribe came from, and by which
// route (footer: the footer page's form; one_click: the RFC 8058 List-Unsubscribe POST; preferences:
// our Manage Preferences page, reached from the campaign's footer link carrying c=<campaign uuid>) --
// and its (campaign_id, created_at) index, read by get-campaign-matrix's UNSUBSCRIBED group.
//
// One row per person per campaign; the first route wins (the writers insert ON CONFLICT DO NOTHING).
// Append-only: nothing updates or deletes a row except the campaign-delete cascade. No FK on
// subscriber_id (a wiped subscriber's row stays as a count, the campaign_smart_skips precedent). A row
// is written only when the unsubscribe changed a subscriber_lists row, and the write is a separate,
// best-effort insert after the unsubscribe -- recording never fails an unsubscribe (D2/D3).
//
// ROLLBACK: pin the previous image and re-apply the host. The older binary never writes or reads the
// table; no DDL reversal is needed.
//
// The version key sits after the fork's v6.2.50; re-key in the same rebase if upstream ships a v6.2.51.
// Idempotent by construction.
func V6_2_51(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(campaignUnsubscribesDDL); err != nil {
		return err
	}
	return tx.Commit()
}

// campaignUnsubscribesDDL is mirrored in schema.sql (the last block, comments aside). Keep the two
// identical (v6_2_51_db_test.go asserts it verbatim, and that it follows the v6.2.50 block).
const campaignUnsubscribesDDL = `
CREATE TABLE IF NOT EXISTS campaign_unsubscribes (
    campaign_id   INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    subscriber_id INTEGER NOT NULL,
    route         TEXT NOT NULL CHECK (route IN ('footer', 'one_click', 'preferences')),
    created_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (campaign_id, subscriber_id)
);
CREATE INDEX IF NOT EXISTS idx_campaign_unsubscribes_created ON campaign_unsubscribes (campaign_id, created_at);
`
