package migrations

// Fork (campaign unsubscribes, inferred route) -- integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC D18:
// v6.2.52 widens a v6.2.51 database's route CHECK to exactly schema.sql's (with 'inferred'); a second
// run changes nothing and keeps the rows; schema.sql declares the DDL verbatim after the v6.2.51 block.
// Same opt-in harness as evergreen_db_test.go (LISTMONK_TEST_PG).

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCampaignUnsubscribesInferredMigration_V6_2_52(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schemaB, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	schema := string(schemaB)
	ddl := strings.TrimSpace(campaignUnsubscribesInferredDDL)
	at := strings.Index(schema, ddl)
	if at < 0 {
		t.Fatal("campaignUnsubscribesInferredDDL is not in schema.sql verbatim")
	}
	prev := strings.Index(schema, strings.TrimSpace(campaignUnsubscribesDDL))
	if prev < 0 || at < prev+len(strings.TrimSpace(campaignUnsubscribesDDL)) {
		t.Fatal("the v6.2.52 DDL does not follow the v6.2.51 block in schema.sql")
	}

	fresh := h.campaignUnsubShape()
	if !strings.Contains(fresh, "'inferred'") {
		t.Fatalf("fresh schema's route CHECK lacks 'inferred': %s", fresh)
	}

	// A v6.2.51 database: the narrow CHECK, and a row that must survive.
	h.db.MustExec(`ALTER TABLE campaign_unsubscribes DROP CONSTRAINT campaign_unsubscribes_route_check`)
	h.db.MustExec(`ALTER TABLE campaign_unsubscribes ADD CONSTRAINT campaign_unsubscribes_route_check
		CHECK (route IN ('footer', 'one_click', 'preferences'))`)
	h.db.MustExec(`INSERT INTO campaigns (uuid, name, subject, from_email, body, messenger, template_id)
		VALUES (gen_random_uuid(), 'mig52', 's', 'f@x', 'b', 'email', (SELECT id FROM templates LIMIT 1))`)
	h.db.MustExec(`INSERT INTO campaign_unsubscribes (campaign_id, subscriber_id, route)
		VALUES ((SELECT MAX(id) FROM campaigns), 7, 'footer')`)
	if _, err := h.db.Exec(`INSERT INTO campaign_unsubscribes (campaign_id, subscriber_id, route)
		VALUES ((SELECT MAX(id) FROM campaigns), 8, 'inferred')`); err == nil {
		t.Fatal("the v6.2.51 CHECK accepted 'inferred'")
	}

	for i := 1; i <= 2; i++ {
		if err := V6_2_52(h.db, nil, nil, lo); err != nil {
			t.Fatalf("V6_2_52 run %d: %v", i, err)
		}
		if got := h.campaignUnsubShape(); got != fresh {
			t.Fatalf("run %d shape differs from schema.sql\n migration %s\n schema    %s", i, got, fresh)
		}
	}

	h.db.MustExec(`INSERT INTO campaign_unsubscribes (campaign_id, subscriber_id, route)
		VALUES ((SELECT MAX(id) FROM campaigns), 8, 'inferred')`)
	var n int
	h.db.Get(&n, `SELECT COUNT(*) FROM campaign_unsubscribes WHERE campaign_id = (SELECT MAX(id) FROM campaigns)`)
	if n != 2 {
		t.Fatalf("rows: %d, want 2 (the pre-migration footer row kept, the inferred row accepted)", n)
	}
	if _, err := h.db.Exec(`INSERT INTO campaign_unsubscribes (campaign_id, subscriber_id, route)
		VALUES ((SELECT MAX(id) FROM campaigns), 9, 'complaint')`); err == nil {
		t.Fatal("route 'complaint' was accepted")
	}
}
