package migrations

// Fork (audience select) -- integrations listmonk/AUDIENCE-SELECT-SPEC A8: v6.2.49 brings a v6.2.48
// database to exactly schema.sql's shape (the curated_creators table and its email_hash index, the gate
// campaign_audience_key and the dispatch audience_members); its data statements convert every
// attribs.charity_audience true to attribs.audience "charity", remove the charity_audience key from
// every campaign and rename every stored campaign_smart_skips reason charity to audience; a second run
// changes nothing. schema.sql declares the DDL verbatim. charity_applies stays defined (the .549
// rollback binary prepares it), so v6.2.48's shape is unaffected. Same opt-in harness as
// evergreen_db_test.go (LISTMONK_TEST_PG). The readers are cmd/charity_db_test.go and
// cmd/audience_db_test.go.

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lib/pq"
)

var audienceSelectFunctions = []string{"audience_members", "campaign_audience_key"}

func (h *evergreenHarness) audienceSelectShape() string {
	var fn []string
	if err := h.db.Select(&fn, `SELECT pg_get_functiondef(p.oid) FROM pg_proc p
		WHERE p.proname = ANY($1) ORDER BY p.proname`, pq.StringArray(audienceSelectFunctions)); err != nil {
		h.t.Fatal(err)
	}
	var cols []string
	h.db.Select(&cols, `SELECT column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(column_default, '-')
		FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'curated_creators'
		ORDER BY ordinal_position`)
	var idx []string
	h.db.Select(&idx, `SELECT indexdef FROM pg_indexes WHERE tablename = 'curated_creators' ORDER BY indexname`)
	return strings.Join(cols, ", ") + " | " + strings.Join(idx, "; ") + " | " + strings.Join(fn, "; ")
}

func TestAudienceSelectMigration_V6_2_49(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	schema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(schema), strings.TrimSpace(audienceSelectDDL)) {
		t.Fatal("audienceSelectDDL is not in schema.sql verbatim")
	}
	// The data statements are the migration's only (the fork's convention).
	if strings.Contains(string(schema), "reason = 'audience' WHERE reason = 'charity'") {
		t.Fatal("schema.sql carries the migration's data statement")
	}

	fresh := h.audienceSelectShape()
	for _, want := range []string{
		"creator_id text NO -", "email_hash text NO -", "canceled_at timestamp with time zone YES -",
		"as_of timestamp with time zone NO -", "received_at timestamp with time zone NO now()",
		"curated_creators_pkey", "idx_curated_creators_email_hash", "(email_hash)",
		"campaign_audience_key(camp_id integer, p_override text DEFAULT NULL::text)",
		"audience_members(camp_id integer, p_key text)",
	} {
		if !strings.Contains(fresh, want) {
			t.Fatalf("fresh schema lacks %q: %s", want, fresh)
		}
	}
	var checks int
	h.db.Get(&checks, `SELECT COUNT(*) FROM pg_constraint WHERE conrelid = 'curated_creators'::regclass AND contype = 'c'`)
	if checks != 0 {
		t.Fatalf("curated_creators carries %d CHECK constraint(s)", checks)
	}
	// charity_applies stays defined (the one-step rollback to .549).
	var applies int
	h.db.Get(&applies, `SELECT COUNT(*) FROM pg_proc WHERE proname = 'charity_applies'`)
	if applies != 1 {
		t.Fatalf("charity_applies defined %d times, want 1", applies)
	}

	// A v6.2.48 database: no table, no functions; campaigns carrying the retired toggle; a charity row.
	h.db.MustExec(`DROP FUNCTION audience_members(INT, TEXT)`)
	h.db.MustExec(`DROP FUNCTION campaign_audience_key(INT, TEXT)`)
	h.db.MustExec(`DROP TABLE curated_creators`)
	L := h.list("acme", "private", []string{"brand:acme"}, "")
	on := h.campaign("on", false, 0, L)
	off := h.campaign("off", false, 0, L)
	str := h.campaign("string true", false, 0, L)
	plain := h.campaign("plain", false, 0, L)
	h.db.MustExec(`UPDATE campaigns SET attribs = '{"charity_audience": true, "lang": "fr"}' WHERE id = $1`, on)
	h.db.MustExec(`UPDATE campaigns SET attribs = '{"charity_audience": false, "lang": "en"}' WHERE id = $1`, off)
	h.db.MustExec(`UPDATE campaigns SET attribs = '{"charity_audience": "true"}' WHERE id = $1`, str)
	h.db.MustExec(`UPDATE campaigns SET attribs = '{"lang": "de"}' WHERE id = $1`, plain)
	s1, s2 := h.subscriber("a@acme.test"), h.subscriber("b@acme.test")
	h.db.MustExec(`INSERT INTO campaign_smart_skips (campaign_id, subscriber_id, reason) VALUES ($1, $2, 'charity'), ($1, $3, 'lookback')`, on, s1, s2)

	if err := V6_2_49(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_49 run 1: %v", err)
	}
	if got := h.audienceSelectShape(); got != fresh {
		t.Fatalf("migration shape differs from schema.sql\n migration %s\n schema    %s", got, fresh)
	}
	attribs := func() string {
		var rows []string
		h.db.Select(&rows, `SELECT id || '=' || attribs::TEXT FROM campaigns WHERE id = ANY($1) ORDER BY id`,
			pq.Array([]int{on, off, str, plain}))
		return strings.Join(rows, " ")
	}
	want := fmt.Sprintf(`%d={"lang": "fr", "audience": "charity"} %d={"lang": "en"} %d={} %d={"lang": "de"}`, on, off, str, plain)
	if got := attribs(); got != want {
		t.Fatalf("converted attribs\n got  %s\n want %s", got, want)
	}
	var left int
	h.db.Get(&left, `SELECT COUNT(*) FROM campaigns WHERE attribs ? 'charity_audience'`)
	if left != 0 {
		t.Fatalf("%d campaigns still carry charity_audience", left)
	}
	reasons := func() string {
		var rows []string
		h.db.Select(&rows, `SELECT subscriber_id || ':' || reason FROM campaign_smart_skips ORDER BY subscriber_id`)
		return strings.Join(rows, " ")
	}
	if got := reasons(); got != fmt.Sprintf("%d:audience %d:lookback", s1, s2) {
		t.Fatalf("reasons after the migration %s", got)
	}

	// Run 2: nothing changes; stored rows kept.
	h.db.MustExec(`INSERT INTO curated_creators (creator_id, email_hash, as_of) VALUES ('c1', $1, NOW())`, strings.Repeat("a", 64))
	if err := V6_2_49(h.db, nil, nil, lo); err != nil {
		t.Fatalf("V6_2_49 run 2: %v", err)
	}
	if got := attribs(); got != want {
		t.Fatalf("second run changed attribs: %s", got)
	}
	if got := reasons(); got != fmt.Sprintf("%d:audience %d:lookback", s1, s2) {
		t.Fatalf("second run reasons %s", got)
	}
	var n int
	h.db.Get(&n, `SELECT COUNT(*) FROM curated_creators`)
	if n != 1 {
		t.Fatalf("second run left %d rows, want 1", n)
	}
	if got := h.audienceSelectShape(); got != fresh {
		t.Fatal("second run shape differs")
	}
}
