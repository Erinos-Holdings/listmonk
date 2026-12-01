package migrations

// Fork (charity audience) -- integrations listmonk/CHARITY-AUDIENCE-SPEC D5: v6.2.48 brings a v6.2.47
// database to exactly schema.sql's shape (the charity_creators table, its partial slug index, the
// promo_purchases creator index and the two functions charity_applies and charity_audience); a second
// run changes nothing and keeps the rows. schema.sql declares the DDL verbatim. Same opt-in harness as
// evergreen_db_test.go (LISTMONK_TEST_PG). The readers are cmd/charity_db_test.go.

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lib/pq"
)

var charityFunctions = []string{"charity_applies", "charity_audience"}

func (h *evergreenHarness) charityShape() string {
	var fn []string
	if err := h.db.Select(&fn, `SELECT pg_get_functiondef(p.oid) FROM pg_proc p
		WHERE p.proname = ANY($1) ORDER BY p.proname`, pq.StringArray(charityFunctions)); err != nil {
		h.t.Fatal(err)
	}
	var cols []string
	h.db.Select(&cols, `SELECT column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(column_default, '-')
		FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'charity_creators'
		ORDER BY ordinal_position`)
	var idx []string
	h.db.Select(&idx, `SELECT indexdef FROM pg_indexes WHERE tablename = 'charity_creators'
		OR indexname = 'idx_promo_purchases_creator' ORDER BY indexname`)
	return strings.Join(cols, ", ") + " | " + strings.Join(idx, "; ") + " | " + strings.Join(fn, "; ")
}

func TestCharityAudienceMigration_V6_2_48(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(schema), strings.TrimSpace(charityAudienceDDL)) {
		t.Fatal("charityAudienceDDL is not in schema.sql verbatim")
	}

	fresh := h.charityShape()
	for _, want := range []string{
		"creator_id text NO -", "slug text YES -", "charity_id text YES -", "as_of timestamp with time zone NO -",
		"received_at timestamp with time zone NO now()", "charity_creators_pkey", "(creator_id)",
		"idx_charity_creators_slug_on", "lower(slug)", "WHERE (charity_id IS NOT NULL)",
		"idx_promo_purchases_creator", "WHERE (kind = 'creator'::text)",
		"charity_applies(camp_id integer, p_preview boolean)", "charity_audience(camp_id integer)",
	} {
		if !strings.Contains(fresh, want) {
			t.Fatalf("fresh schema lacks %q: %s", want, fresh)
		}
	}
	// No CHECK constraint on the feed (validated by the API -- a raise must never reach the claim).
	var checks int
	h.db.Get(&checks, `SELECT COUNT(*) FROM pg_constraint WHERE conrelid = 'charity_creators'::regclass AND contype = 'c'`)
	if checks != 0 {
		t.Fatalf("charity_creators carries %d CHECK constraint(s)", checks)
	}

	// A v6.2.47 database: no table, no functions, no creator index.
	h.db.MustExec(`DROP FUNCTION charity_audience(INT)`)
	h.db.MustExec(`DROP FUNCTION charity_applies(INT, BOOLEAN)`)
	h.db.MustExec(`DROP INDEX idx_promo_purchases_creator`)
	h.db.MustExec(`DROP TABLE charity_creators`)

	if err := V6_2_48(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_48 run 1: %v", err)
	}
	// AUDIENCE-PERF-SPEC D4: a fresh schema.sql ends at v6.2.50's charity_audience (the hash-lookup
	// fence), so compare a v6.2.47 database brought to the CURRENT shape.
	if err := V6_2_50(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_50 after run 1: %v", err)
	}
	if got := h.charityShape(); got != fresh {
		t.Fatalf("migration shape differs from schema.sql\n migration %s\n schema    %s", got, fresh)
	}
	h.db.MustExec(`INSERT INTO charity_creators (creator_id, charity_id, as_of) VALUES ('c1', 'auto', NOW())`)
	if err := V6_2_48(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_48 run 2: %v", err)
	}
	if err := V6_2_50(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_50 after run 2: %v", err)
	}
	var n int
	h.db.Get(&n, `SELECT COUNT(*) FROM charity_creators`)
	if n != 1 {
		t.Fatalf("second run left %d rows, want 1", n)
	}
	if got := h.charityShape(); got != fresh {
		t.Fatalf("second run shape differs")
	}
}
