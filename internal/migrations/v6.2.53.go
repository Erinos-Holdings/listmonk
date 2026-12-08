package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_53 is a FORK migration (documentation call-outs, integrations listmonk/DOC-CALLOUTS-SPEC D2),
// not an upstream release. It creates doc_callout_events -- every Accept, Undo, Modify, comment and
// Publish on the Documentation page's Call-outs tab (the call-outs themselves are
// internal/callouts/callouts.json) -- with an index on callout_key and an append-only trigger that
// refuses UPDATE, DELETE and TRUNCATE at the statement level (the usage_decisions pattern, v6.2.29),
// so an app bug cannot rewrite history (queries/misc.sql holds only an INSERT and a SELECT for it).
// No foreign key to users: user_name is a snapshot and a deleted user's history survives.
//
// ROLLBACK: pin the previous image and re-apply the host. The older binary never reads or writes the
// table (it stays, inert); no DDL reversal is needed.
//
// Idempotent by construction (IF NOT EXISTS, OR REPLACE).
func V6_2_53(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(docCalloutEventsDDL); err != nil {
		return err
	}
	return tx.Commit()
}

// docCalloutEventsDDL is mirrored in schema.sql (after the v6.2.52 block). Keep the two identical
// (v6_2_53_db_test.go asserts it verbatim). The function is CREATE OR REPLACE in both: schema.sql's
// DROP TABLE ... CASCADE drops the trigger but not the function.
const docCalloutEventsDDL = `
CREATE TABLE IF NOT EXISTS doc_callout_events (
    id               BIGSERIAL PRIMARY KEY,
    callout_key      TEXT NOT NULL,
    text_hash        CHAR(64) NOT NULL,
    action           TEXT NOT NULL CHECK (action IN ('accept', 'unaccept', 'modify', 'comment', 'publish')),
    note             TEXT NULL,
    user_id          INTEGER NOT NULL,
    user_name        TEXT NOT NULL,
    created_at       TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_doc_callout_events_key ON doc_callout_events (callout_key);
CREATE OR REPLACE FUNCTION doc_callout_events_append_only() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'doc_callout_events is append-only: % refused', TG_OP;
END;
$$ LANGUAGE plpgsql;
CREATE OR REPLACE TRIGGER doc_callout_events_append_only
    BEFORE UPDATE OR DELETE OR TRUNCATE ON doc_callout_events
    FOR EACH STATEMENT EXECUTE FUNCTION doc_callout_events_append_only();
`
