package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_54 is a FORK migration (Claude connector access, integrations listmonk/CONNECTOR-ACCESS-SPEC
// D1), not an upstream release. In one transaction (SET LOCAL lock_timeout = '5s') it adds
// users.connector_access (BOOLEAN NOT NULL DEFAULT FALSE: may this user sign in to the Claude
// connector) and -- only when this run added the column (read from information_schema before the
// ALTER) -- switches it on for the connector's deployed allowlist, user rows 'rjackson' and
// 'kbrophy', so the release is dark. A re-run never switches anyone back on. Its one writer is
// user administration (update-user / create-user behind users:manage + step-up); update-user-profile
// never writes it.
//
// ROLLBACK: roll the connector back first, then pin the previous image and re-apply the host. The
// older binary names its users columns and ignores this one; the column stays, unused. No DDL
// reversal is needed.
//
// The version key sits after the fork's v6.2.53 and before any future upstream v6.3.0; re-key in
// the same rebase if upstream ships a v6.2.54.
func V6_2_54(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	var had bool
	if err := tx.Get(&had, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'connector_access')`); err != nil {
		return err
	}
	if _, err := tx.Exec(connectorAccessColumnDDL); err != nil {
		return err
	}
	if !had {
		if _, err := tx.Exec(connectorAccessSeed); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// connectorAccessColumnDDL is mirrored in schema.sql (the statement after the users table; keep the
// two identical -- v6_2_54_db_test.go asserts it verbatim).
const connectorAccessColumnDDL = `
ALTER TABLE users ADD COLUMN IF NOT EXISTS connector_access BOOLEAN NOT NULL DEFAULT FALSE;
`

// connectorAccessSeed copies the connector's deployed allowlist (integrations commit 3876a912,
// ALLOWED_USERNAMES=rjackson,kbrophy). Run only by the run that added the column.
const connectorAccessSeed = `
UPDATE users SET connector_access = TRUE WHERE type = 'user' AND username IN ('rjackson', 'kbrophy');
`
