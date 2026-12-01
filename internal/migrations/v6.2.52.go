package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_52 is a FORK migration (campaign unsubscribes, integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC
// D18), not an upstream release. It widens campaign_unsubscribes' route CHECK to admit 'inferred' --
// the unsubscribes from before the per-campaign record (2026-11-16 through the v6.2.51 release on
// 2026-12-01) attributed after the fact by integrations scripts/backfill-inferred-unsubs.ts, shown as
// the Campaign Matrix's Inferred sub-column. In one transaction (SET LOCAL lock_timeout = '5s'): drop
// the inline CHECK (named campaign_unsubscribes_route_check by Postgres) and add it back with the
// fourth value. No row changes.
//
// ROLLBACK: pin the previous image and re-apply the host. The older binary never writes 'inferred' and
// its matrix statement counts such rows in Total only; the widened CHECK needs no reversal.
//
// Idempotent by construction (DROP CONSTRAINT IF EXISTS, then ADD).
func V6_2_52(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(campaignUnsubscribesInferredDDL); err != nil {
		return err
	}
	return tx.Commit()
}

// campaignUnsubscribesInferredDDL is mirrored in schema.sql (after the v6.2.51 block). Keep the two
// identical (v6_2_52_db_test.go asserts it verbatim).
const campaignUnsubscribesInferredDDL = `
ALTER TABLE campaign_unsubscribes DROP CONSTRAINT IF EXISTS campaign_unsubscribes_route_check;
ALTER TABLE campaign_unsubscribes ADD CONSTRAINT campaign_unsubscribes_route_check
    CHECK (route IN ('footer', 'one_click', 'preferences', 'inferred'));
`
