package migrations

// Fork (full-mailbox retry) -- integrations listmonk/MAILBOX-FULL-RETRY-SPEC I8: v6.2.57 creates
// campaign_resends with its primary key exactly as schema.sql declares it (the DDL is in schema.sql
// verbatim, after the v6.2.56 block), grants campaigns:resend to role 13 only where the role exists
// and lacks it, grants no other role (Super Admin included -- D6), and a second run changes nothing.
// Same opt-in harness as evergreen_db_test.go (LISTMONK_TEST_PG).

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lib/pq"
)

func (h *evergreenHarness) campaignResendsShape() string {
	var cols []string
	h.db.Select(&cols, `SELECT column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(column_default, '-')
		FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'campaign_resends'
		ORDER BY ordinal_position`)
	var cons []string
	h.db.Select(&cons, `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'campaign_resends'::regclass ORDER BY conname`)
	return strings.Join(cols, ", ") + " | " + strings.Join(cons, "; ")
}

func TestResendMigration_V6_2_57(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schemaB, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	schema := string(schemaB)
	ddl := strings.TrimSpace(campaignResendsDDL)
	at := strings.Index(schema, ddl)
	if at < 0 {
		t.Fatal("campaignResendsDDL is not in schema.sql verbatim")
	}
	prev := strings.Index(schema, strings.TrimSpace(brandOptoutsDDL))
	if prev < 0 || at < prev+len(strings.TrimSpace(brandOptoutsDDL)) {
		t.Fatal("campaignResendsDDL does not follow the v6.2.56 block's DDL in schema.sql")
	}

	fresh := h.campaignResendsShape()
	for _, want := range []string{
		"campaign_id integer NO -", "subscriber_id integer NO -",
		"claimed_at timestamp with time zone NO now()",
		"sent_at timestamp with time zone YES -", "error text YES -", "requested_by text NO -",
		"PRIMARY KEY (campaign_id, subscriber_id)",
		"REFERENCES campaigns(id) ON UPDATE CASCADE ON DELETE CASCADE",
	} {
		if !strings.Contains(fresh, want) {
			t.Fatalf("fresh schema lacks %q: %s", want, fresh)
		}
	}
	if strings.Contains(fresh, "REFERENCES subscribers") {
		t.Fatalf("campaign_resends must carry no FK to subscribers: %s", fresh)
	}

	// A v6.2.56 database: no table; role 13 without the permission, the other system roles, a list
	// role, and role 1 (Super Admin) holding everything else.
	h.db.MustExec(`DROP TABLE campaign_resends`)
	roles := []struct {
		id    int
		typ   string
		perms []string
	}{
		{1, "user", []string{"campaigns:get_all", "campaigns:manage_all", "campaigns:send"}},
		{4, "user", []string{"subscribers:manage"}},
		{7, "user", []string{"campaigns:manage_all"}},
		{13, "user", []string{"subscribers:sql_query", "lists:get_all", "campaigns:get_all"}},
		{15, "user", []string{"campaigns:get_all"}},
		{40, "list", []string{}},
	}
	for _, r := range roles {
		h.db.MustExec(`INSERT INTO roles (id, type, name, permissions) VALUES ($1, $2, $3, $4)`, r.id, r.typ, "role "+itoaT(r.id), pq.StringArray(r.perms))
	}

	count := func(id int) int {
		var n int
		h.db.Get(&n, `SELECT COUNT(*) FROM (SELECT UNNEST(permissions) p FROM roles WHERE id = $1) x WHERE p = 'campaigns:resend'`, id)
		return n
	}
	for i := 1; i <= 2; i++ {
		if err := V6_2_57(h.db, nil, nil, lo); err != nil {
			t.Fatalf("V6_2_57 run %d: %v", i, err)
		}
		if got := h.campaignResendsShape(); got != fresh {
			t.Fatalf("run %d shape differs from schema.sql\n migration %s\n schema    %s", i, got, fresh)
		}
		for _, r := range roles {
			want := 0
			if r.id == 13 {
				want = 1
			}
			if got := count(r.id); got != want {
				t.Fatalf("run %d: role %d holds campaigns:resend %d time(s), want %d", i, r.id, got, want)
			}
		}
		// Role 13 keeps what it had.
		if p := rolePerms(t, h, 13); !has(p, "subscribers:sql_query") || !has(p, "campaigns:get_all") || len(p) != 4 {
			t.Fatalf("run %d: role 13 permissions %v", i, p)
		}
	}

	// The primary key is the never-twice rule.
	var camp int
	if err := h.db.Get(&camp, `INSERT INTO campaigns (uuid, name, subject, from_email, body, content_type, messenger, type, status)
		VALUES (gen_random_uuid(), 'c', 's', 'f@x.test', 'b', 'plain', 'email', 'regular', 'finished') RETURNING id`); err != nil {
		t.Fatal(err)
	}
	h.db.MustExec(`INSERT INTO campaign_resends (campaign_id, subscriber_id, requested_by) VALUES ($1, 7, 'x')`, camp)
	if _, err := h.db.Exec(`INSERT INTO campaign_resends (campaign_id, subscriber_id, requested_by) VALUES ($1, 7, 'y')`, camp); err == nil {
		t.Fatal("a second row for the same (campaign, subscriber) was accepted")
	}

	// No role 13 (a fresh install): a no-op.
	h.db.MustExec(`DELETE FROM roles WHERE id = 13`)
	if err := V6_2_57(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_57 without role 13: %v", err)
	}
	var holders int
	h.db.Get(&holders, `SELECT COUNT(*) FROM roles WHERE permissions @> '{campaigns:resend}'`)
	if holders != 0 {
		t.Fatalf("without role 13, %d role(s) hold campaigns:resend", holders)
	}
}
