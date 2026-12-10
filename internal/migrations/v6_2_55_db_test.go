package migrations

// Fork (utm_campaign frozen at first send) -- integrations listmonk/CAMPAIGN-GROUP-RENAME-SPEC F6:
// v6.2.55 brings a v6.2.54 database to exactly schema.sql's shape (the campaign_utm table, its
// primary key, its CHECK on source and its cascading FK to campaigns); a second run changes nothing
// and keeps the rows; deleting a campaign deletes its row. schema.sql declares the DDL verbatim,
// after the v6.2.53 block. Same opt-in harness as evergreen_db_test.go (LISTMONK_TEST_PG).

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (h *evergreenHarness) campaignUTMShape() string {
	var cols []string
	h.db.Select(&cols, `SELECT column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(column_default, '-')
		FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'campaign_utm'
		ORDER BY ordinal_position`)
	var cons []string
	h.db.Select(&cons, `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'campaign_utm'::regclass ORDER BY conname`)
	return strings.Join(cols, ", ") + " | " + strings.Join(cons, "; ")
}

func TestCampaignUTMMigration_V6_2_55(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schemaB, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	schema := string(schemaB)
	ddl := strings.TrimSpace(campaignUTMDDL)
	at := strings.Index(schema, ddl)
	if at < 0 {
		t.Fatal("campaignUTMDDL is not in schema.sql verbatim")
	}
	prev := strings.Index(schema, strings.TrimSpace(docCalloutEventsDDL))
	if prev < 0 || at < prev+len(strings.TrimSpace(docCalloutEventsDDL)) {
		t.Fatal("campaignUTMDDL does not follow the v6.2.53 block's DDL in schema.sql")
	}

	fresh := h.campaignUTMShape()
	for _, want := range []string{
		"campaign_id integer NO -", "utm_campaign text NO -", "source text NO -",
		"frozen_at timestamp with time zone NO now()",
		"PRIMARY KEY (campaign_id)",
		"REFERENCES campaigns(id) ON DELETE CASCADE",
		"'send'", "'set'",
	} {
		if !strings.Contains(fresh, want) {
			t.Fatalf("fresh schema lacks %q: %s", want, fresh)
		}
	}

	// A v6.2.54 database: no table.
	h.db.MustExec(`DROP TABLE campaign_utm`)

	newCampaign := func(name string) int {
		var id int
		if err := h.db.Get(&id, `INSERT INTO campaigns (uuid, name, subject, from_email, body, messenger, template_id)
			VALUES (gen_random_uuid(), $1, 's', 'f@x', 'b', 'email', (SELECT id FROM templates LIMIT 1)) RETURNING id`, name); err != nil {
			t.Fatal(err)
		}
		return id
	}

	var kept int
	for i := 1; i <= 2; i++ {
		if err := V6_2_55(h.db, nil, nil, lo); err != nil {
			t.Fatalf("V6_2_55 run %d: %v", i, err)
		}
		if got := h.campaignUTMShape(); got != fresh {
			t.Fatalf("run %d shape differs from schema.sql\n migration %s\n schema    %s", i, got, fresh)
		}
		if i == 1 {
			// A row survives the second run.
			kept = newCampaign("kept")
			h.db.MustExec(`INSERT INTO campaign_utm (campaign_id, utm_campaign, source) VALUES ($1, 'acme_Kept_en', 'send')`, kept)
		}
	}
	var got string
	if err := h.db.Get(&got, `SELECT utm_campaign FROM campaign_utm WHERE campaign_id = $1`, kept); err != nil || got != "acme_Kept_en" {
		t.Fatalf("row after the second run: %q %v", got, err)
	}

	// The source CHECK refuses anything else.
	other := newCampaign("other")
	if _, err := h.db.Exec(`INSERT INTO campaign_utm (campaign_id, utm_campaign, source) VALUES ($1, 'x', 'manual')`, other); err == nil {
		t.Fatal("source 'manual' was accepted")
	}

	// Deleting the campaign deletes its row.
	h.db.MustExec(`DELETE FROM campaigns WHERE id = $1`, kept)
	var n int
	h.db.Get(&n, `SELECT COUNT(*) FROM campaign_utm WHERE campaign_id = $1`, kept)
	if n != 0 {
		t.Fatalf("a deleted campaign kept %d campaign_utm rows", n)
	}
}
