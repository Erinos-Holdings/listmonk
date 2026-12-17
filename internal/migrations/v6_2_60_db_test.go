package migrations

// Fork (campaign action log) -- integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC D1: v6.2.60 brings a
// v6.2.59 database to schema.sql's shape (campaign_actions, its actor_kind check and its
// (campaign_id, created_at DESC) index), schema.sql declares the DDL verbatim after the v6.2.57
// block, the table has no foreign key (rows outlive campaigns and users), and a second run changes
// nothing. Same opt-in harness as evergreen_db_test.go (LISTMONK_TEST_PG).

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (h *evergreenHarness) campaignActionsShape() string {
	var cols []string
	h.db.Select(&cols, `SELECT column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(column_default, '-')
		FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'campaign_actions'
		ORDER BY ordinal_position`)
	var cons []string
	h.db.Select(&cons, `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'campaign_actions'::regclass ORDER BY conname`)
	var idx []string
	h.db.Select(&idx, `SELECT indexdef FROM pg_indexes WHERE tablename = 'campaign_actions' ORDER BY indexname`)
	return strings.Join(cols, ", ") + " | " + strings.Join(cons, "; ") + " | " + strings.Join(idx, "; ")
}

func TestMigrationV6_2_60(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schemaB, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	schema := string(schemaB)
	ddl := strings.TrimSpace(campaignActionsDDL)
	at := strings.Index(schema, ddl)
	if at < 0 {
		t.Fatal("campaignActionsDDL is not in schema.sql verbatim")
	}
	prev := strings.Index(schema, strings.TrimSpace(campaignResendsDDL))
	if prev < 0 || at < prev+len(strings.TrimSpace(campaignResendsDDL)) {
		t.Fatal("campaignActionsDDL does not follow the v6.2.57 block's DDL in schema.sql")
	}

	fresh := h.campaignActionsShape()
	for _, want := range []string{
		"campaign_id integer NO -", "campaign_name text NO -", "action text NO -",
		"from_status text YES -", "to_status text YES -", "actor_kind text NO -",
		"user_id integer YES -", "user_name text YES -", "reason text YES -",
		"created_at timestamp with time zone NO now()",
		"PRIMARY KEY (id)",
		"CHECK ((actor_kind = ANY (ARRAY['user'::text, 'api'::text, 'system'::text])))",
		"(campaign_id, created_at DESC)",
	} {
		if !strings.Contains(fresh, want) {
			t.Fatalf("fresh schema lacks %q: %s", want, fresh)
		}
	}
	if strings.Contains(fresh, "REFERENCES") {
		t.Fatalf("campaign_actions carries a foreign key (D1: none): %s", fresh)
	}

	// A v6.2.59 database: no table.
	h.db.MustExec(`DROP TABLE campaign_actions`)
	for i := 1; i <= 2; i++ {
		if err := V6_2_60(h.db, nil, nil, lo); err != nil {
			t.Fatalf("V6_2_60 run %d: %v", i, err)
		}
		if got := h.campaignActionsShape(); got != fresh {
			t.Fatalf("run %d shape differs from schema.sql\n migration %s\n schema    %s", i, got, fresh)
		}
	}

	// The check refuses an unknown actor kind.
	if _, err := h.db.Exec(`INSERT INTO campaign_actions (campaign_id, campaign_name, action, actor_kind) VALUES (1, 'c', 'start', 'robot')`); err == nil {
		t.Fatal("an unknown actor_kind was accepted")
	}
}
