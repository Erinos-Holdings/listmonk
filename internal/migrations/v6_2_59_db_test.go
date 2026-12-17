package migrations

// Fork (first sign-in password) -- integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC I9: v6.2.59
// brings a v6.2.58 database to schema.sql's shape (users.password_change_required BOOLEAN NOT NULL
// DEFAULT FALSE), schema.sql declares the DDL verbatim, exactly the D7 predicate is flagged (type
// user, password login, a password, never signed in), the rows are otherwise intact, and a re-run
// flags nobody. Same opt-in harness as evergreen_db_test.go (LISTMONK_TEST_PG); fixture emails are
// example.test only.

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (h *evergreenHarness) passwordChangeRequiredColumn() string {
	var cols []string
	h.db.Select(&cols, `SELECT column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(column_default, '-')
		FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'users'
		AND column_name = 'password_change_required'`)
	return strings.Join(cols, ", ")
}

func (h *evergreenHarness) passwordChangeRequiredOn() string {
	var names []string
	h.db.Select(&names, `SELECT username FROM users WHERE password_change_required ORDER BY username`)
	return strings.Join(names, ",")
}

func TestMigrationV6_2_59(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(schema), strings.TrimSpace(passwordChangeRequiredColumnDDL)) {
		t.Fatal("passwordChangeRequiredColumnDDL is not in schema.sql verbatim")
	}
	const wantCol = "password_change_required boolean NO false"
	if fresh := h.passwordChangeRequiredColumn(); fresh != wantCol {
		t.Fatalf("fresh schema column %q, want %q", fresh, wantCol)
	}

	// A v6.2.58 database: no column. One row matches the D7 predicate (waiting); every other row
	// misses it by exactly one term.
	h.db.MustExec(`ALTER TABLE users DROP COLUMN password_change_required`)
	var role int
	if err := h.db.Get(&role, `INSERT INTO roles (type, name, permissions) VALUES ('user', 'Role', '{campaigns:get}') RETURNING id`); err != nil {
		t.Fatal(err)
	}
	h.db.MustExec(`INSERT INTO users (username, password_login, password, email, name, type, user_role_id, status, loggedin_at) VALUES
		('waiting', true, 'hash', 'waiting@example.test', 'W', 'user', $1, 'enabled', NULL),
		('signedin', true, 'hash', 'signedin@example.test', 'S', 'user', $1, 'enabled', NOW()),
		('nologin', false, 'hash', 'nologin@example.test', 'N', 'user', $1, 'enabled', NULL),
		('nopass', true, NULL, 'nopass@example.test', 'P', 'user', $1, 'enabled', NULL),
		('bot', true, 'tokenhash', 'bot@api', 'bot', 'api', $1, 'enabled', NULL)`, role)
	snapshot := func() string {
		var r []string
		h.db.Select(&r, `SELECT username || '=' || email || '=' || type::TEXT || '=' || status::TEXT || '=' ||
			password_login::TEXT || '=' || COALESCE(password, '-') || '=' || COALESCE(loggedin_at::TEXT, '-') || '=' ||
			connector_access::TEXT || '=' || updated_at::TEXT FROM users ORDER BY username`)
		return strings.Join(r, "|")
	}
	before := snapshot()

	if err := V6_2_59(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_59 run 1: %v", err)
	}
	if got := h.passwordChangeRequiredColumn(); got != wantCol {
		t.Fatalf("migration column %q, want %q (schema.sql's)", got, wantCol)
	}
	if got := h.passwordChangeRequiredOn(); got != "waiting" {
		t.Fatalf("flagged after the migration: %q, want waiting", got)
	}
	if got := snapshot(); got != before {
		t.Fatalf("existing rows changed:\n before %s\n after  %s", before, got)
	}

	// A re-run flags nobody: neither a new never-signed-in account nor one cleared since.
	h.db.MustExec(`UPDATE users SET password_change_required = FALSE WHERE username = 'waiting'`)
	h.db.MustExec(`INSERT INTO users (username, password_login, password, email, name, type, user_role_id, status)
		VALUES ('later', true, 'hash', 'later@example.test', 'L', 'user', $1, 'enabled')`, role)
	if err := V6_2_59(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_59 run 2: %v", err)
	}
	if got := h.passwordChangeRequiredOn(); got != "" {
		t.Fatalf("a re-run flagged %q, want nobody", got)
	}
	if got := h.passwordChangeRequiredColumn(); got != wantCol {
		t.Fatalf("re-run column %q", got)
	}
}
