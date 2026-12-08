package migrations

// Fork (Claude connector access) -- integrations listmonk/CONNECTOR-ACCESS-SPEC I1: v6.2.54 brings a
// v6.2.53 database to schema.sql's shape (users.connector_access BOOLEAN NOT NULL DEFAULT FALSE),
// schema.sql declares the DDL verbatim, exactly the user rows rjackson and kbrophy are switched on
// (API rows and every other user stay off, the rows otherwise intact), and a re-run never switches
// anyone back on (kbrophy switched off stays off). Same opt-in harness as evergreen_db_test.go
// (LISTMONK_TEST_PG); fixture emails are example.test only.

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (h *evergreenHarness) connectorAccessColumn() string {
	var cols []string
	h.db.Select(&cols, `SELECT column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(column_default, '-')
		FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'users'
		AND column_name = 'connector_access'`)
	return strings.Join(cols, ", ")
}

func (h *evergreenHarness) connectorAccessOn() string {
	var names []string
	h.db.Select(&names, `SELECT username FROM users WHERE connector_access ORDER BY username`)
	return strings.Join(names, ",")
}

func TestMigrationV6_2_54(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(schema), strings.TrimSpace(connectorAccessColumnDDL)) {
		t.Fatal("connectorAccessColumnDDL is not in schema.sql verbatim")
	}
	const wantCol = "connector_access boolean NO false"
	if fresh := h.connectorAccessColumn(); fresh != wantCol {
		t.Fatalf("fresh schema column %q, want %q", fresh, wantCol)
	}

	// A v6.2.53 database: no column; the two allowlisted users, another user, a disabled user and an
	// API row.
	h.db.MustExec(`ALTER TABLE users DROP COLUMN connector_access`)
	var role int
	if err := h.db.Get(&role, `INSERT INTO roles (type, name, permissions) VALUES ('user', 'Role', '{campaigns:get}') RETURNING id`); err != nil {
		t.Fatal(err)
	}
	h.db.MustExec(`INSERT INTO users (username, password_login, email, name, type, user_role_id, status) VALUES
		('rjackson', true, 'rjackson@example.test', 'R', 'user', $1, 'enabled'),
		('kbrophy', true, 'kbrophy@example.test', 'K', 'user', $1, 'enabled'),
		('afarias', true, 'afarias@example.test', 'A', 'user', $1, 'enabled'),
		('RJackson2', true, 'rj2@example.test', 'R2', 'user', $1, 'disabled'),
		('bot', false, 'bot@api', 'bot', 'api', $1, 'enabled')`, role)
	snapshot := func() string {
		var r []string
		h.db.Select(&r, `SELECT username || '=' || email || '=' || type::TEXT || '=' || status::TEXT || '=' || updated_at::TEXT FROM users ORDER BY username`)
		return strings.Join(r, "|")
	}
	before := snapshot()

	if err := V6_2_54(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_54 run 1: %v", err)
	}
	if got := h.connectorAccessColumn(); got != wantCol {
		t.Fatalf("migration column %q, want %q (schema.sql's)", got, wantCol)
	}
	if got := h.connectorAccessOn(); got != "kbrophy,rjackson" {
		t.Fatalf("switched on after the migration: %q, want kbrophy,rjackson", got)
	}
	if got := snapshot(); got != before {
		t.Fatalf("existing rows changed:\n before %s\n after  %s", before, got)
	}

	// Switched off by an admin, then the migration runs again: still off.
	h.db.MustExec(`UPDATE users SET connector_access = FALSE WHERE username = 'kbrophy'`)
	if err := V6_2_54(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_54 run 2: %v", err)
	}
	if got := h.connectorAccessOn(); got != "rjackson" {
		t.Fatalf("a re-run changed the switch: on = %q, want rjackson", got)
	}
	if got := h.connectorAccessColumn(); got != wantCol {
		t.Fatalf("re-run column %q", got)
	}

	// The seed matches type 'user' only: an API row carrying an allowlisted name would stay off.
	h.db.MustExec(`ALTER TABLE users DROP COLUMN connector_access`)
	h.db.MustExec(`UPDATE users SET type = 'api' WHERE username = 'kbrophy'`)
	if err := V6_2_54(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_54 run 3: %v", err)
	}
	if got := h.connectorAccessOn(); got != "rjackson" {
		t.Fatalf("an API row was switched on: on = %q, want rjackson", got)
	}
}
