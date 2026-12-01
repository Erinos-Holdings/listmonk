package migrations

// Fork (audience performance) -- integrations listmonk/AUDIENCE-PERF-SPEC §3: v6.2.50 re-creates
// promo_purchasers and charity_audience with ` OFFSET 0` on the purchaser hash lookup (a planner
// fence). I1/I2: both return exactly the pre-v6.2.50 sets (the old bodies are derived from the new by
// removing the fence and asserted equal to the v6.2.41 / v6.2.48 statements); I3: the fence is in the
// hash lookup and nowhere else; I4: a v6.2.49 database migrated by v6.2.50 has exactly a fresh
// database's shape, and a second run changes nothing. schema.sql declares the DDL verbatim, after the
// v6.2.49 block. Same opt-in harness as evergreen_db_test.go (LISTMONK_TEST_PG). The readers are
// cmd/charity_db_test.go, cmd/promo_db_test.go and cmd/audience_db_test.go (unedited).

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lib/pq"
)

const audiencePerfFence = " OFFSET 0"

var audiencePerfFunctions = []string{"charity_audience", "promo_purchasers"}

// fnStatement is ddl's CREATE OR REPLACE FUNCTION statement for name, through its `$$ LANGUAGE sql
// STABLE;` line.
func fnStatement(t *testing.T, ddl, name string) string {
	t.Helper()
	start := strings.Index(ddl, "CREATE OR REPLACE FUNCTION "+name+"(")
	if start < 0 {
		t.Fatalf("no %s statement", name)
	}
	const tail = "$$ LANGUAGE sql STABLE;"
	end := strings.Index(ddl[start:], tail)
	if end < 0 {
		t.Fatalf("%s statement has no %q", name, tail)
	}
	return ddl[start : start+end+len(tail)]
}

// preFenceStatement is the new statement for name with the fence removed, asserted byte-identical
// to the older migration's statement; renamed to name_pre when installed by the equivalence test.
func preFenceStatement(t *testing.T, name, olderDDL string) string {
	t.Helper()
	cur := fnStatement(t, audiencePerfDDL, name)
	if n := strings.Count(cur, audiencePerfFence); n != 1 {
		t.Fatalf("%s: the fence appears %d times in audiencePerfDDL, want 1", name, n)
	}
	old := strings.Replace(cur, audiencePerfFence, "", 1)
	if want := fnStatement(t, olderDDL, name); old != want {
		t.Fatalf("%s without the fence is not the older statement\n got  %s\n want %s", name, old, want)
	}
	return old
}

func (h *evergreenHarness) audiencePerfShape() string {
	var fn []string
	if err := h.db.Select(&fn, `SELECT pg_get_functiondef(p.oid) FROM pg_proc p
		WHERE p.proname = ANY($1) ORDER BY p.proname`, pq.StringArray(audiencePerfFunctions)); err != nil {
		h.t.Fatal(err)
	}
	return strings.Join(fn, "; ")
}

func (h *evergreenHarness) ids(q string, args ...interface{}) []int64 {
	var out []int64
	if err := h.db.Select(&out, q, args...); err != nil {
		h.t.Fatalf("%s: %v", q, err)
	}
	return out
}

func TestAudiencePerfEquivalence_V6_2_50(t *testing.T) {
	h := newEvergreenHarness(t)

	// The pre-v6.2.50 bodies, under test-only names.
	for _, c := range []struct{ name, older string }{
		{"charity_audience", charityAudienceDDL},
		{"promo_purchasers", promoSeriesDDL},
	} {
		old := preFenceStatement(t, c.name, c.older)
		h.db.MustExec(strings.Replace(old, "FUNCTION "+c.name+"(", "FUNCTION "+c.name+"_pre(", 1))
	}

	// §4 fixture.
	L := h.list("Acme", "private", []string{"brand:acme"}, "")
	O := h.list("Other", "private", nil, "")
	camp := h.campaign("acme", false, 0, L)

	sub := func(email, attribs string, lists ...int) int {
		var id int
		if err := h.db.Get(&id, `INSERT INTO subscribers (uuid, email, name, attribs)
			VALUES (gen_random_uuid(), $1, 'x', $2::JSONB) RETURNING id`, email, attribs); err != nil {
			t.Fatal(err)
		}
		for _, l := range lists {
			h.join(id, l, "confirmed")
		}
		return id
	}
	// One buyer under several gmail canonical variants (one hash); a leading space is accepted by the
	// table and trimmed by promo_email_hash.
	g1 := sub("a.b@gmail.com", `{}`, L)
	g2 := sub("ab@googlemail.com", `{}`, L)
	g3 := sub("AB@Gmail.com", `{}`, L)
	g4 := sub(" ab@gmail.com", `{}`, L)
	gmail := []int{g1, g2, g3, g4}
	xy := sub("x.y@example.com", `{}`, L) // non-gmail: dots kept, so the xy@example.com hash is not this one
	far := sub("far@example.com", `{}`, O) // a buyer not on the campaign's list
	creator := sub("creator@example.com", `{"creator": {"id": "c1"}}`, L)
	self := sub("self@example.com", `{"shop_links": {"acme": {"kind": "self", "slug": "me"}}}`, L)
	attr := sub("attr@example.com", `{"shop_links": {"acme": {"kind": "creator", "slug": " OnSlug "}}}`, L)
	offAttr := sub("offattr@example.com", `{"shop_links": {"acme": {"kind": "creator", "slug": "offslug"}}}`, L)
	none := sub("none@example.com", `{}`, L)

	h.db.MustExec(`INSERT INTO charity_creators (creator_id, slug, charity_id, as_of) VALUES
		('cr-on', 'onslug', 'ch1', NOW()), ('cr-off', 'offslug', NULL, NOW())`)
	h.db.MustExec(`INSERT INTO promo_purchases (order_id, kind, value, value_lc, email_hash, ordered_at)
		SELECT o, k, v, LOWER(v), promo_email_hash(e), NOW() - MAKE_INTERVAL(days => d) FROM (VALUES
			('o1', 'creator', 'cr-on', 'ab@gmail.com', 5),
			('o1', 'promotion', 'SPRING', 'ab@gmail.com', 5),
			('o2', 'creator', 'cr-off', 'x.y@example.com', 5),
			('o2', 'sku', 'YQ-123', 'x.y@example.com', 5),
			('o3', 'promotion', 'SPRING', 'x.y@example.com', 90),
			('o4', 'creator', 'cr-on', 'far@example.com', 90),
			('o4', 'promotion', 'SPRING', 'far@example.com', 5),
			('o5', 'creator', 'cr-on', 'creator@example.com', 5),
			('o6', 'creator', 'cr-on', 'self@example.com', 5),
			('o7', 'creator', 'cr-on', 'xy@example.com', 5),
			('o7', 'promotion', 'SPRING', 'xy@example.com', 5),
			('o8', 'sku', 'ZZ-1', 'none@example.com', 5)
		) AS t(o, k, v, e, d)`)

	contains := func(set []int64, id int) bool {
		for _, s := range set {
			if s == int64(id) {
				return true
			}
		}
		return false
	}
	equal := func(a, b []int64) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}

	// I1 -- charity_audience.
	newC := h.ids(`SELECT subscriber_id FROM charity_audience($1) ORDER BY 1`, camp)
	oldC := h.ids(`SELECT subscriber_id FROM charity_audience_pre($1) ORDER BY 1`, camp)
	if !equal(newC, oldC) {
		t.Fatalf("charity_audience differs from the pre-v6.2.50 body\n new %v\n old %v", newC, oldC)
	}
	for _, id := range append(append([]int{}, gmail...), attr) {
		if !contains(newC, id) {
			t.Fatalf("charity_audience lacks expected subscriber %d: %v", id, newC)
		}
	}
	for _, id := range []int{xy, far, creator, self, offAttr, none} {
		if contains(newC, id) {
			t.Fatalf("charity_audience carries excluded subscriber %d: %v", id, newC)
		}
	}

	// I2 -- promo_purchasers, over several tag sets.
	for _, c := range []struct {
		tags []string
		want []int
	}{
		{[]string{"spring"}, gmail},
		{[]string{"yq-*"}, []int{xy}},
		{[]string{"spring", "yq-*"}, append(append([]int{}, gmail...), xy)},
		{[]string{"SPRING"}, gmail},
		{[]string{"nomatch"}, nil},
		{[]string{}, nil},
	} {
		newP := h.ids(`SELECT subscriber_id FROM promo_purchasers($1, $2) ORDER BY 1`, camp, pq.StringArray(c.tags))
		oldP := h.ids(`SELECT subscriber_id FROM promo_purchasers_pre($1, $2) ORDER BY 1`, camp, pq.StringArray(c.tags))
		if !equal(newP, oldP) {
			t.Fatalf("promo_purchasers %v differs from the pre-v6.2.50 body\n new %v\n old %v", c.tags, newP, oldP)
		}
		if len(newP) != len(c.want) {
			t.Fatalf("promo_purchasers %v = %v, want %v", c.tags, newP, c.want)
		}
		for _, id := range c.want {
			if !contains(newP, id) {
				t.Fatalf("promo_purchasers %v lacks %d: %v", c.tags, id, newP)
			}
		}
	}
}

// I3 -- a TEXT pin, deliberately: whether the planner probes idx_subs_promo_email_hash depends on
// production statistics (row counts, the expression index's statistics), so a unit test on a small
// database cannot assert the plan; the plan is release gate G2. What a test can pin is that the fence
// is present, in the hash lookup and nowhere else.
func TestAudiencePerfFence_V6_2_50(t *testing.T) {
	h := newEvergreenHarness(t)
	for _, c := range []struct{ fn, alias string }{
		{"charity_audience", "h"},
		{"promo_purchasers", "m"},
	} {
		var def string
		if err := h.db.Get(&def, `SELECT pg_get_functiondef(p.oid) FROM pg_proc p WHERE p.proname = $1`, c.fn); err != nil {
			t.Fatal(err)
		}
		lookup := "promo_email_hash(sb.email) = " + c.alias + ".email_hash OFFSET 0"
		if n := strings.Count(def, lookup); n != 1 {
			t.Fatalf("%s: %q appears %d times, want 1\n%s", c.fn, lookup, n, def)
		}
		if n := strings.Count(def, "OFFSET"); n != 1 {
			t.Fatalf("%s: OFFSET appears %d times, want 1", c.fn, n)
		}
	}
}

// commentParagraph returns the lines of src from the one starting with prefix+first through the one
// ending with last, each with prefix removed.
func commentParagraph(t *testing.T, src, prefix, first, last string) string {
	t.Helper()
	var out []string
	in := false
	for _, ln := range strings.Split(src, "\n") {
		if !in && strings.HasPrefix(ln, prefix+first) {
			in = true
		}
		if in {
			out = append(out, strings.TrimPrefix(ln, prefix))
			if strings.HasSuffix(ln, last) {
				return strings.Join(out, "\n")
			}
		}
	}
	t.Fatalf("paragraph %q not found under %q", first, prefix)
	return ""
}

// I4.
func TestAudiencePerfMigration_V6_2_50(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schemaB, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	schema := string(schemaB)
	ddl := strings.TrimSpace(audiencePerfDDL)
	at := strings.Index(schema, ddl)
	if at < 0 {
		t.Fatal("audiencePerfDDL is not in schema.sql verbatim")
	}
	prev := strings.Index(schema, strings.TrimSpace(audienceSelectDDL))
	if prev < 0 || at < prev+len(strings.TrimSpace(audienceSelectDDL)) {
		t.Fatal("audiencePerfDDL does not follow the v6.2.49 block's DDL in schema.sql")
	}
	// The block's comment header and the migration's doc comment carry the same fence paragraph.
	goSrc, err := os.ReadFile("v6.2.50.go")
	if err != nil {
		t.Fatal(err)
	}
	const first, last = "The purchaser hash lookups carry a planner fence.", "(integrations runbook hazard 126)."
	if a, b := commentParagraph(t, schema, "-- ", first, last), commentParagraph(t, string(goSrc), "// ", first, last); a != b {
		t.Fatalf("the fence paragraph differs\n schema.sql %s\n v6.2.50.go %s", a, b)
	}

	fresh := h.audiencePerfShape()
	for _, want := range []string{
		"promo_purchasers(p_camp_id integer, p_tags text[])", "charity_audience(camp_id integer)",
		"m.email_hash OFFSET 0", "h.email_hash OFFSET 0",
	} {
		if !strings.Contains(fresh, want) {
			t.Fatalf("fresh schema lacks %q: %s", want, fresh)
		}
	}
	var stable int
	h.db.Get(&stable, `SELECT COUNT(*) FROM pg_proc WHERE proname = ANY($1) AND provolatile = 's'`, pq.StringArray(audiencePerfFunctions))
	if stable != 2 {
		t.Fatalf("%d of the two functions are STABLE", stable)
	}

	// A v6.2.49 database: the older migrations restore the pre-fence bodies (idempotent).
	if err := V6_2_41(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_41: %v", err)
	}
	if err := V6_2_48(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_48: %v", err)
	}
	if got := h.audiencePerfShape(); strings.Contains(got, "OFFSET 0") {
		t.Fatalf("the v6.2.49 shape still carries the fence: %s", got)
	}

	for i := 1; i <= 2; i++ {
		if err := V6_2_50(h.db, nil, nil, lo); err != nil {
			t.Fatalf("V6_2_50 run %d: %v", i, err)
		}
		if got := h.audiencePerfShape(); got != fresh {
			t.Fatalf("run %d shape differs from schema.sql\n migration %s\n schema    %s", i, got, fresh)
		}
	}
}
