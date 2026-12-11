package migrations

// Fork (brand opt-out guard) -- integrations listmonk/BRAND-OPTOUT-GUARD-SPEC I8: v6.2.56 brings a
// v6.2.55 database to exactly schema.sql's shape (brand_optouts, the two functions, both triggers,
// join_refusal reading the record), and seeds exactly D3's population -- a non-blocklisted person
// whose every row on a brand's marketing lists is unsubscribed and unheld -- and nobody else (held,
// blocklisted, partly confirmed, re-subscribed, transactional-only). A second run changes nothing.
// schema.sql declares the DDL verbatim, after the v6.2.55 block. Same opt-in harness as
// evergreen_db_test.go (LISTMONK_TEST_PG).

import (
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lib/pq"
)

func (h *evergreenHarness) brandOptoutShape() string {
	var cols []string
	h.db.Select(&cols, `SELECT column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(column_default, '-')
		FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'brand_optouts'
		ORDER BY ordinal_position`)
	var cons []string
	h.db.Select(&cons, `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'brand_optouts'::regclass ORDER BY conname`)
	var trg []string
	h.db.Select(&trg, `SELECT tgname || ' ' || pg_get_triggerdef(oid) FROM pg_trigger
		WHERE tgrelid = 'subscriber_lists'::regclass AND NOT tgisinternal ORDER BY tgname`)
	var fns []string
	h.db.Select(&fns, `SELECT pg_get_functiondef(p.oid) FROM pg_proc p
		WHERE p.proname IN ('brand_optout_refuses', 'brand_optout_skips', 'subscriber_lists_brand_optout_guard',
			'subscriber_lists_brand_optout_clear', 'join_refusal') ORDER BY p.proname`)
	return strings.Join(cols, ", ") + " | " + strings.Join(cons, "; ") + " | " + strings.Join(trg, "; ") + " | " + strings.Join(fns, " ;; ")
}

func TestBrandOptoutMigration_V6_2_56(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schemaB, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	schema := string(schemaB)
	ddl := strings.TrimSpace(brandOptoutsDDL)
	at := strings.Index(schema, ddl)
	if at < 0 {
		t.Fatal("brandOptoutsDDL is not in schema.sql verbatim")
	}
	prev := strings.Index(schema, strings.TrimSpace(campaignUTMDDL))
	if prev < 0 || at < prev+len(strings.TrimSpace(campaignUTMDDL)) {
		t.Fatal("brandOptoutsDDL does not follow the v6.2.55 block's DDL in schema.sql")
	}

	fresh := h.brandOptoutShape()
	for _, want := range []string{
		"subscriber_id integer NO -", "brand text NO -", "source text NO -",
		"created_at timestamp with time zone NO now()",
		"PRIMARY KEY (subscriber_id, brand)",
		"REFERENCES subscribers(id) ON UPDATE CASCADE ON DELETE CASCADE",
		"'campaign'", "'preferences'", "'seed'",
		"subscriber_lists_brand_optout CREATE TRIGGER subscriber_lists_brand_optout BEFORE INSERT OR UPDATE OF status",
		"subscriber_lists_brand_optout_clear CREATE TRIGGER subscriber_lists_brand_optout_clear AFTER INSERT OR UPDATE OF status",
		"FROM brand_optouts o WHERE o.subscriber_id = s.id AND o.brand = p_brand",
	} {
		if !strings.Contains(fresh, want) {
			t.Fatalf("fresh schema lacks %q: %s", want, fresh)
		}
	}
	// D4: the guard fires before the confirmed_at stamp and the hold release (Postgres orders
	// same-timing row triggers by name).
	if !("subscriber_lists_brand_optout" < "subscriber_lists_confirmed_at" && "subscriber_lists_brand_optout" < "subscriber_lists_hold_release") {
		t.Fatal("the guard trigger's name does not sort before the other BEFORE triggers")
	}

	// A v6.2.55 database: no table, functions or triggers; the v6.2.37 join_refusal.
	h.db.MustExec(`DROP TRIGGER subscriber_lists_brand_optout ON subscriber_lists`)
	h.db.MustExec(`DROP TRIGGER subscriber_lists_brand_optout_clear ON subscriber_lists`)
	h.db.MustExec(`DROP FUNCTION subscriber_lists_brand_optout_guard(), subscriber_lists_brand_optout_clear(),
		brand_optout_skips(INT[], INT[]), brand_optout_refuses(INT, INT)`)
	h.db.MustExec(joinLinkDDL)
	h.db.MustExec(`DROP TABLE brand_optouts`)

	list := func(name, typ, tag string, txn bool) int {
		var id int
		if err := h.db.Get(&id, `INSERT INTO lists (uuid, name, type, optin, tags, transactional)
			VALUES (gen_random_uuid(), $1, $2::list_type, 'single', $3, $4) RETURNING id`, name, typ, pq.StringArray{"brand:" + tag}, txn); err != nil {
			t.Fatal(err)
		}
		return id
	}
	news := list("acme news", "public", "acme", false)
	step := list("acme step", "private", "acme", false)
	txn := list("acme receipts", "private", "acme", true)
	zeta := list("zeta news", "public", "zeta", false)

	sub := func(email, status string) int {
		var id int
		if err := h.db.Get(&id, `INSERT INTO subscribers (uuid, email, name, status) VALUES (gen_random_uuid(), $1, $1, $2) RETURNING id`, email, status); err != nil {
			t.Fatal(err)
		}
		return id
	}
	row := func(s, l int, status, meta string) {
		h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status, meta) VALUES ($1, $2, $3, $4::JSONB)`, s, l, status, meta)
	}
	const hold = `{"hold":{"reason":"never-engaged","source":"sunset"}}`

	optedOut := sub("out@acme.test", "enabled") // every acme marketing row unsubscribed, unheld
	row(optedOut, news, "unsubscribed", `{}`)
	row(optedOut, step, "unsubscribed", `{"hold_released":{"to":"unsubscribed"}}`)
	row(optedOut, txn, "confirmed", `{}`) // a transactional row is outside the set
	held := sub("held@acme.test", "enabled")
	row(held, news, "unsubscribed", hold)
	mixedHold := sub("mixed@acme.test", "enabled")
	row(mixedHold, news, "unsubscribed", hold)
	row(mixedHold, step, "unsubscribed", `{}`)
	blocked := sub("bl@acme.test", "blocklisted")
	row(blocked, news, "unsubscribed", `{}`)
	partly := sub("partly@acme.test", "enabled")
	row(partly, news, "confirmed", `{}`)
	row(partly, step, "unsubscribed", `{}`)
	resub := sub("resub@acme.test", "enabled") // re-subscribed: newsletter confirmed, step processed
	row(resub, news, "confirmed", `{}`)
	row(resub, step, "unsubscribed", `{}`)
	txnOnly := sub("txn@acme.test", "enabled")
	row(txnOnly, txn, "unsubscribed", `{}`)
	zetaOut := sub("z@acme.test", "enabled") // opted out of zeta, still on acme
	row(zetaOut, zeta, "unsubscribed", `{}`)
	row(zetaOut, news, "confirmed", `{}`)

	want := []string{
		"acme " + itoaT(optedOut) + " seed",
		"zeta " + itoaT(zetaOut) + " seed",
	}
	for i := 1; i <= 2; i++ {
		if err := V6_2_56(h.db, nil, nil, lo); err != nil {
			t.Fatalf("V6_2_56 run %d: %v", i, err)
		}
		if got := h.brandOptoutShape(); got != fresh {
			t.Fatalf("run %d shape differs from schema.sql\n migration %s\n schema    %s", i, got, fresh)
		}
		var got []string
		h.db.Select(&got, `SELECT brand || ' ' || subscriber_id || ' ' || source FROM brand_optouts ORDER BY brand, subscriber_id`)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("run %d seeded %v, want %v", i, got, want)
		}
	}

	// The seeded record is live: the guard now refuses a staff re-add of the opted-out person.
	h.db.MustExec(`UPDATE subscriber_lists SET status = 'confirmed' WHERE subscriber_id = $1 AND list_id = $2`, optedOut, news)
	var st string
	h.db.Get(&st, `SELECT status FROM subscriber_lists WHERE subscriber_id = $1 AND list_id = $2`, optedOut, news)
	if st != "unsubscribed" {
		t.Fatalf("after the migration a staff flip wrote %q", st)
	}
}

func itoaT(i int) string { return strconv.Itoa(i) }
