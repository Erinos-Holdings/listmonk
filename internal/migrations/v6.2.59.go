package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_59 is a FORK migration (first sign-in password, integrations
// listmonk/FIRST-LOGIN-PASSWORD-SPEC D1/D7), not an upstream release. In one transaction (SET LOCAL
// lock_timeout = '5s') it adds users.password_change_required (BOOLEAN NOT NULL DEFAULT FALSE: the
// current password was set by somebody else and must be replaced at the next sign-in) and -- only
// when this run added the column (read from information_schema before the ALTER) -- flags the
// accounts still waiting for a first sign-in: password users with password login and a password
// who have never signed in. Nobody who has signed in is touched, and a re-run flags nobody.
//
// ROLLBACK: pin the previous image (erinos.678). The older binary ignores the column; the column
// stays, unused. No DDL reversal is needed. Before a re-release, list the flagged rows and the
// accounts created meanwhile (the spec's section 7): this migration does not seed twice.
//
// The version key sits after the fork's v6.2.58; re-key in the same rebase if upstream ships a
// v6.2.59.
func V6_2_59(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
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
		WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'password_change_required')`); err != nil {
		return err
	}
	if _, err := tx.Exec(passwordChangeRequiredColumnDDL); err != nil {
		return err
	}
	if !had {
		if _, err := tx.Exec(passwordChangeRequiredSeed); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// passwordChangeRequiredColumnDDL is mirrored in schema.sql (keep the two identical --
// v6_2_59_db_test.go asserts it verbatim).
const passwordChangeRequiredColumnDDL = `
ALTER TABLE users ADD COLUMN IF NOT EXISTS password_change_required BOOLEAN NOT NULL DEFAULT FALSE;
`

// passwordChangeRequiredSeed is the D7 predicate: accounts still waiting for a first sign-in. Run
// only by the run that added the column.
const passwordChangeRequiredSeed = `
UPDATE users SET password_change_required = TRUE
    WHERE type = 'user' AND password_login AND password IS NOT NULL AND loggedin_at IS NULL;
`
