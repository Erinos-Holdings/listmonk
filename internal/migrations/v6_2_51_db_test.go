package migrations

// Fork (campaign unsubscribes) -- integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC D1: v6.2.51 brings a
// v6.2.50 database to exactly schema.sql's shape (the campaign_unsubscribes table, its CHECK on route,
// its primary key and its (campaign_id, created_at) index); a second run changes nothing and keeps the
// rows. schema.sql declares the DDL verbatim, after the v6.2.50 block. Same opt-in harness as
// evergreen_db_test.go (LISTMONK_TEST_PG). The writers and the reader are tested in
// cmd/campaign_unsub_db_test.go.

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (h *evergreenHarness) campaignUnsubShape() string {
	var cols []string
	h.db.Select(&cols, `SELECT column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(column_default, '-')
		FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'campaign_unsubscribes'
		ORDER BY ordinal_position`)
	var idx []string
	h.db.Select(&idx, `SELECT indexdef FROM pg_indexes WHERE tablename = 'campaign_unsubscribes' ORDER BY indexname`)
	var cons []string
	h.db.Select(&cons, `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'campaign_unsubscribes'::regclass ORDER BY conname`)
	return strings.Join(cols, ", ") + " | " + strings.Join(idx, "; ") + " | " + strings.Join(cons, "; ")
}

func TestCampaignUnsubscribesMigration_V6_2_51(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schemaB, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	schema := string(schemaB)
	ddl := strings.TrimSpace(campaignUnsubscribesDDL)
	at := strings.Index(schema, ddl)
	if at < 0 {
		t.Fatal("campaignUnsubscribesDDL is not in schema.sql verbatim")
	}
	prev := strings.Index(schema, strings.TrimSpace(audiencePerfDDL))
	if prev < 0 || at < prev+len(strings.TrimSpace(audiencePerfDDL)) {
		t.Fatal("campaignUnsubscribesDDL does not follow the v6.2.50 block's DDL in schema.sql")
	}

	fresh := h.campaignUnsubShape()
	for _, want := range []string{
		"campaign_id integer NO -", "subscriber_id integer NO -", "route text NO -",
		"created_at timestamp with time zone NO now()",
		"campaign_unsubscribes_pkey", "(campaign_id, subscriber_id)",
		"idx_campaign_unsubscribes_created", "(campaign_id, created_at)",
		"REFERENCES campaigns(id) ON DELETE CASCADE",
		"'footer'", "'one_click'", "'preferences'",
	} {
		if !strings.Contains(fresh, want) {
			t.Fatalf("fresh schema lacks %q: %s", want, fresh)
		}
	}

	// A v6.2.50 database: no table.
	h.db.MustExec(`DROP TABLE campaign_unsubscribes`)

	for i := 1; i <= 2; i++ {
		if err := V6_2_51(h.db, nil, nil, lo); err != nil {
			t.Fatalf("V6_2_51 run %d: %v", i, err)
		}
		// schema.sql now also carries v6.2.52's widened route CHECK; apply it so the shapes compare.
		if err := V6_2_52(h.db, nil, nil, lo); err != nil {
			t.Fatalf("V6_2_52 run %d: %v", i, err)
		}
		if got := h.campaignUnsubShape(); got != fresh {
			t.Fatalf("run %d shape differs from schema.sql\n migration %s\n schema    %s", i, got, fresh)
		}
		if i == 1 {
			// A row survives the second run.
			h.db.MustExec(`INSERT INTO campaigns (uuid, name, subject, from_email, body, messenger, template_id)
				VALUES (gen_random_uuid(), 'mig', 's', 'f@x', 'b', 'email', (SELECT id FROM templates LIMIT 1))`)
			h.db.MustExec(`INSERT INTO campaign_unsubscribes (campaign_id, subscriber_id, route)
				VALUES ((SELECT MAX(id) FROM campaigns), 7, 'footer')`)
		}
	}
	var n int
	h.db.Get(&n, `SELECT COUNT(*) FROM campaign_unsubscribes`)
	if n != 1 {
		t.Fatalf("rows after the second run: %d, want 1", n)
	}
	// The route CHECK refuses anything else.
	if _, err := h.db.Exec(`INSERT INTO campaign_unsubscribes (campaign_id, subscriber_id, route)
		VALUES ((SELECT MAX(id) FROM campaigns), 8, 'complaint')`); err == nil {
		t.Fatal("route 'complaint' was accepted")
	}
}
