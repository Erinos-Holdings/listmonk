package migrations

// Fork (documentation call-outs) -- integrations listmonk/DOC-CALLOUTS-SPEC D2 / I8: v6.2.53 creates
// doc_callout_events exactly as schema.sql does (columns, the action CHECK, the key index, the
// append-only statement trigger); schema.sql declares the DDL verbatim after the v6.2.52 block; the
// migration is idempotent; the table refuses UPDATE, DELETE and TRUNCATE while INSERT and SELECT
// work, and refuses an unknown action. Same opt-in harness as evergreen_db_test.go
// (LISTMONK_TEST_PG). The queries half (no UPDATE/DELETE in queries/*.sql) is
// cmd/docs_callouts_test.go.

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (h *evergreenHarness) calloutEventsShape() string {
	var cols []string
	if err := h.db.Select(&cols, `SELECT column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(character_maximum_length::TEXT, '') || ' ' || COALESCE(column_default, '')
		FROM information_schema.columns WHERE table_name = 'doc_callout_events' ORDER BY ordinal_position`); err != nil {
		h.t.Fatal(err)
	}
	var checks []string
	if err := h.db.Select(&checks, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = 'doc_callout_events'::regclass ORDER BY contype, conname`); err != nil {
		h.t.Fatal(err)
	}
	var idx []string
	if err := h.db.Select(&idx, `SELECT indexdef FROM pg_indexes WHERE tablename = 'doc_callout_events' ORDER BY indexname`); err != nil {
		h.t.Fatal(err)
	}
	var trig []string
	if err := h.db.Select(&trig, `SELECT pg_get_triggerdef(oid) FROM pg_trigger WHERE tgrelid = 'doc_callout_events'::regclass AND NOT tgisinternal ORDER BY tgname`); err != nil {
		h.t.Fatal(err)
	}
	var fn []string
	if err := h.db.Select(&fn, `SELECT prosrc FROM pg_proc WHERE proname = 'doc_callout_events_append_only'`); err != nil {
		h.t.Fatal(err)
	}
	return strings.Join(cols, "; ") + " | " + strings.Join(checks, "; ") + " | " + strings.Join(idx, "; ") + " | " + strings.Join(trig, "; ") + " | " + strings.Join(fn, "; ")
}

func TestDocCalloutEventsMigration_V6_2_53(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schemaB, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	schema := string(schemaB)
	ddl := strings.TrimSpace(docCalloutEventsDDL)
	at := strings.Index(schema, ddl)
	if at < 0 {
		t.Fatal("docCalloutEventsDDL is not in schema.sql verbatim")
	}
	prev := strings.Index(schema, strings.TrimSpace(campaignUnsubscribesInferredDDL))
	if prev < 0 || at < prev+len(strings.TrimSpace(campaignUnsubscribesInferredDDL)) {
		t.Fatal("the v6.2.53 DDL does not follow the v6.2.52 block in schema.sql")
	}

	fresh := h.calloutEventsShape()
	for _, want := range []string{
		// pg_get_triggerdef renders events in Postgres's canonical order (DELETE before UPDATE).
		"BEFORE DELETE OR UPDATE OR TRUNCATE ON public.doc_callout_events FOR EACH STATEMENT",
		"CHECK ((action = ANY (ARRAY['accept'::text, 'unaccept'::text, 'modify'::text, 'comment'::text, 'publish'::text])))",
		"text_hash character NO 64",
		"note text YES",
		"idx_doc_callout_events_key ON public.doc_callout_events USING btree (callout_key)",
	} {
		if !strings.Contains(fresh, want) {
			t.Fatalf("fresh schema lacks %q: %s", want, fresh)
		}
	}
	if strings.Contains(fresh, "FOREIGN KEY") {
		t.Fatalf("doc_callout_events has a foreign key (D2: none): %s", fresh)
	}

	// A v6.2.52 database: no table, no function. The migration creates the same shape, twice.
	h.db.MustExec(`DROP TABLE doc_callout_events`)
	h.db.MustExec(`DROP FUNCTION doc_callout_events_append_only()`)
	for i := 1; i <= 2; i++ {
		if err := V6_2_53(h.db, nil, nil, lo); err != nil {
			t.Fatalf("V6_2_53 run %d: %v", i, err)
		}
		if got := h.calloutEventsShape(); got != fresh {
			t.Fatalf("run %d shape differs from schema.sql\n migration %s\n schema    %s", i, got, fresh)
		}
	}

	ins := func(action string) error {
		_, err := h.db.Exec(`INSERT INTO doc_callout_events (callout_key, text_hash, action, note, user_id, user_name)
			VALUES ('ajc-order-confirmation', $1, $2, NULL, 4, 'Kaylinn')`, strings.Repeat("a", 64), action)
		return err
	}
	for _, a := range []string{"accept", "unaccept", "modify", "comment", "publish"} {
		if err := ins(a); err != nil {
			t.Fatalf("%s: %v", a, err)
		}
	}
	if err := ins("reject"); err == nil {
		t.Fatal("an unknown action was accepted")
	}

	// I8: append-only -- every mutation is refused, the rows survive.
	for _, q := range []string{
		`UPDATE doc_callout_events SET note = 'x'`,
		`UPDATE doc_callout_events SET note = 'x' WHERE false`,
		`DELETE FROM doc_callout_events`,
		`DELETE FROM doc_callout_events WHERE false`,
		`TRUNCATE doc_callout_events`,
	} {
		_, err := h.db.Exec(q)
		if err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Fatalf("%s: err %v, want the append-only refusal", q, err)
		}
	}
	// A re-run over stored rows keeps them.
	if err := V6_2_53(h.db, nil, nil, lo); err != nil {
		t.Fatal(err)
	}
	var n int
	h.db.Get(&n, `SELECT COUNT(*) FROM doc_callout_events`)
	if n != 5 {
		t.Fatalf("rows = %d, want 5", n)
	}
}
