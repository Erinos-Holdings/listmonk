package migrations

// Regression test for the 2026-08-20 outage: goyesql treats ANY "-- text: value"
// comment line in queries/*.sql as a tag, and a duplicate tag inside one named
// query aborts listmonk at boot ("error parsing SQL queries") — a crash-loop no
// psql-based harness or `go build` can catch, because only the app runs this
// parser. This test runs the real parser over every shipped query file so a
// colon-bearing comment fails CI instead of production. Lives in this package
// only because it is fork-owned and already exists; the test has no migration
// coupling.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/knadh/goyesql/v2"
	"github.com/knadh/listmonk/internal/core"
)

func TestShippedQueryFilesParse(t *testing.T) {
	// Walk up from the package dir to the repo root (go test runs in the package dir).
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, "queries", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no query files found under %s: %v", root, err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: goyesql parse panicked: %v", filepath.Base(f), r)
				}
			}()
			q := goyesql.MustParseBytes(b)
			if len(q) == 0 {
				t.Errorf("%s: parsed zero queries", filepath.Base(f))
			}
		}()
	}
}

// Fork (brand analytics, integrations BRAND-ANALYTICS-SPEC I9) -- the picker and scoped-Dashboard
// queries are present under their names after the real parse (a stray "-- key: value" comment
// would either abort the parse above or split the query here).
func TestBrandAnalyticsQueriesParse(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for file, names := range map[string][]string{
		"campaigns.sql": {"query-analytics-campaigns"},
		// Fork (dashboard counts, integrations DASHBOARD-COUNTS-SPEC R4) -- the Location panel's two.
		"misc.sql": {"get-dashboard-counts-scoped", "get-dashboard-charts-scoped",
			"get-dashboard-countries", "get-dashboard-countries-scoped",
			// Fork (brand matrix, integrations BRAND-MATRIX-SPEC D3).
			"get-dashboard-brand-matrix",
			// Fork (integrations DASHBOARDS-POLISH3-SPEC D5).
			"get-dashboard-skipped-langs"},
	} {
		b, err := os.ReadFile(filepath.Join(root, "queries", file))
		if err != nil {
			t.Fatal(err)
		}
		q, err := goyesql.ParseBytes(b)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		for _, n := range names {
			got, ok := q[n]
			if !ok || !strings.Contains(got.Query, "SELECT") {
				t.Errorf("%s: query %q missing or empty after parse", file, n)
				continue
			}
			// Fork (dashboard counts, integrations DASHBOARD-COUNTS-SPEC D4) -- the counts query is
			// interpolated at boot and marked "-- raw: true" like get-campaign-stats; that one tag
			// is expected, any other is a colon-bearing comment line.
			tags := map[string]string{}
			for k, v := range got.Tags {
				tags[k] = v
			}
			// Fork (dashboard sends, integrations DASHBOARD-SENDS-SPEC I6) -- the charts query is
			// interpolated at boot the same way (the clicks mode).
			if (n == "get-dashboard-counts-scoped" || n == "get-dashboard-charts-scoped" ||
				n == "get-dashboard-brand-matrix" || n == "get-dashboard-skipped-langs") && tags["raw"] == "true" {
				delete(tags, "raw")
			}
			if len(tags) != 0 {
				t.Errorf("%s: query %q carries extra tags %v (a colon-bearing comment line?)", file, n, got.Tags)
			}
		}
	}
}

// Fork (shop-link attribution, integrations SHOP-LINK-ATTRIBUTION-SPEC I6) -- the shop-link counts
// query is interpolated on boot through fmt.Sprintf (cmd/init.go), so a bare % anywhere in its text
// (a LIKE pattern) would corrupt the prepared SQL. Parse it as the app does, interpolate it with both
// counted expressions, and assert no %! verb error and no leftover placeholder; its only tag is raw.
func TestShopLinkCountsQueryInterpolates(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "queries", "campaigns.sql"))
	if err != nil {
		t.Fatal(err)
	}
	q, err := goyesql.ParseBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := q["get-campaign-shop-link-counts"]
	if !ok || !strings.Contains(got.Query, "SELECT") {
		t.Fatal("get-campaign-shop-link-counts missing or empty after parse")
	}
	if len(got.Tags) != 1 || got.Tags["raw"] != "true" {
		t.Errorf("get-campaign-shop-link-counts tags %v, want only raw=true (a colon-bearing comment line?)", got.Tags)
	}
	if n := strings.Count(got.Query, "%"); n != 1 {
		t.Errorf("query text carries %d percent signs, want exactly the one placeholder", n)
	}
	for _, sel := range []string{"*", "DISTINCT subscriber_id"} {
		s := fmt.Sprintf(got.Query, sel)
		if strings.Contains(s, "%!") || strings.Contains(s, "%s") {
			t.Errorf("interpolated with %q: verb error or leftover placeholder\n%s", sel, s)
		}
		if !strings.Contains(s, "COUNT("+sel+")") {
			t.Errorf("interpolated with %q: counted expression not in place\n%s", sel, s)
		}
	}
}

// Fork (dashboard sends, integrations DASHBOARD-SENDS-SPEC I6) -- the charts query is interpolated
// on boot with the clicks mode (TRUE/FALSE, cmd/init.go), so like the shop-link counts its text may
// carry no bare % beyond the placeholder, and its only tag is raw.
func TestDashboardChartsQueryInterpolates(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "queries", "misc.sql"))
	if err != nil {
		t.Fatal(err)
	}
	q, err := goyesql.ParseBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := q["get-dashboard-charts"]; ok {
		t.Error("get-dashboard-charts (the mat_dashboard_charts read) is retired and must not be shipped")
	}
	got, ok := q["get-dashboard-charts-scoped"]
	if !ok || !strings.Contains(got.Query, "SELECT") {
		t.Fatal("get-dashboard-charts-scoped missing or empty after parse")
	}
	if len(got.Tags) != 1 || got.Tags["raw"] != "true" {
		t.Errorf("get-dashboard-charts-scoped tags %v, want only raw=true (a colon-bearing comment line?)", got.Tags)
	}
	if n := strings.Count(got.Query, "%"); n != strings.Count(got.Query, "%[1]s") {
		t.Errorf("query text carries %d percent signs beyond the %%[1]s placeholders", n)
	}
	if strings.Contains(got.Query, "mat_dashboard_charts") {
		t.Error("the charts query reads mat_dashboard_charts")
	}
	// Revision 2 (R5) -- the business-day zone is ONE literal in the statement, and it must equal
	// the integrations repo's SES_DAILY_ZONE (lib/ses-health.ts), which buckets the Sends series.
	// No test spans the repos; each side pins its own literal.
	if n := strings.Count(got.Query, "'America/Denver'"); n != 1 {
		t.Errorf("the charts query carries the 'America/Denver' literal %d times, want exactly 1", n)
	}
	if strings.Contains(got.Query, "'UTC'") {
		t.Error("the charts query still buckets in UTC")
	}
	for _, mode := range []string{"TRUE", "FALSE"} {
		s := fmt.Sprintf(got.Query, mode)
		if strings.Contains(s, "%!") || strings.Contains(s, "%[") {
			t.Errorf("interpolated with %q: verb error or leftover placeholder\n%s", mode, s)
		}
	}
}

// Fork (brand matrix, integrations BRAND-MATRIX-SPEC I2/I3) -- the matrix statement is interpolated
// on boot with the charts statement's clicks mode. I3 (fork half): its business-day zone is ONE
// literal and the SAME literal as the charts statement's (the integrations SES_DAILY_ZONE side is a
// cross-repo prose pin). I2 (fork half): after interpolation the block predicate is the verbatim
// output of the integrations lib/bounce-rules.ts classPredicate("hard","block") -- its '5.7.%'
// pattern survives fmt.Sprintf only because the file writes it '5.7.%%'.
func TestDashboardBrandMatrixQueryInterpolates(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "queries", "misc.sql"))
	if err != nil {
		t.Fatal(err)
	}
	q, err := goyesql.ParseBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := q["get-dashboard-brand-matrix"]
	if !ok || !strings.Contains(got.Query, "SELECT") {
		t.Fatal("get-dashboard-brand-matrix missing or empty after parse")
	}
	if len(got.Tags) != 1 || got.Tags["raw"] != "true" {
		t.Errorf("get-dashboard-brand-matrix tags %v, want only raw=true (a colon-bearing comment line?)", got.Tags)
	}
	// Every % is a placeholder or the escaped LIKE pattern's %%.
	if n := strings.Count(got.Query, "%"); n != strings.Count(got.Query, "%[1]s")+2*strings.Count(got.Query, "%%") {
		t.Errorf("query text carries %d percent signs beyond the %%[1]s placeholders and %%%% escapes", n)
	}

	// I3 -- the zone literal, once, and equal to the charts statement's.
	zoneRe := regexp.MustCompile(`'([A-Za-z_]+/[A-Za-z_]+)'::TEXT AS tz`)
	charts, ok := q["get-dashboard-charts-scoped"]
	if !ok {
		t.Fatal("get-dashboard-charts-scoped missing")
	}
	mz, cz := zoneRe.FindAllStringSubmatch(got.Query, -1), zoneRe.FindAllStringSubmatch(charts.Query, -1)
	if len(mz) != 1 || len(cz) != 1 || mz[0][1] != cz[0][1] {
		t.Errorf("zone literals: matrix %v, charts %v -- want exactly one each, equal", mz, cz)
	}
	// TODAY-SO-FAR-SPEC I5 -- the send-hour bucketing (the live splice) reads each statement's zone
	// CTE: the captured zone value occurs exactly once in each statement's full text, in any form
	// (a second 'America/Denver' -- cast or not -- fails).
	if len(mz) == 1 && len(cz) == 1 {
		zone := "'" + mz[0][1] + "'"
		for name, text := range map[string]string{"get-dashboard-brand-matrix": got.Query, "get-dashboard-charts-scoped": charts.Query} {
			if n := strings.Count(text, zone); n != 1 {
				t.Errorf("%s carries the zone literal %s %d times, want exactly 1 (its zone CTE)", name, zone, n)
			}
		}
		for _, frag := range []string{"campaign_send_hours", "live_from"} {
			if !strings.Contains(got.Query, frag) || !strings.Contains(charts.Query, frag) {
				t.Errorf("the splice (%s) is missing from a dashboard statement", frag)
			}
		}
	}
	if strings.Contains(got.Query, "'UTC'") {
		t.Error("the matrix query buckets in UTC")
	}

	// DASHBOARDS-POLISH3-SPEC I5 -- the skipped-language statement shares the window: its zone
	// literal is ONE and the SAME as the charts and matrix statements'. It is not interpolated, so
	// it carries no percent sign at all, and its only tag is raw.
	sk, ok := q["get-dashboard-skipped-langs"]
	if !ok || !strings.Contains(sk.Query, "SELECT") {
		t.Fatal("get-dashboard-skipped-langs missing or empty after parse")
	}
	if len(sk.Tags) != 1 || sk.Tags["raw"] != "true" {
		t.Errorf("get-dashboard-skipped-langs tags %v, want only raw=true (a colon-bearing comment line?)", sk.Tags)
	}
	sz := zoneRe.FindAllStringSubmatch(sk.Query, -1)
	if len(sz) != 1 || len(cz) != 1 || len(mz) != 1 || sz[0][1] != cz[0][1] || sz[0][1] != mz[0][1] {
		t.Errorf("zone literals: skipped %v, charts %v, matrix %v -- want exactly one each, equal", sz, cz, mz)
	}
	if strings.Contains(sk.Query, "'UTC'") {
		t.Error("the skipped-language query buckets in UTC")
	}
	if strings.Contains(sk.Query, "%") {
		t.Error("the skipped-language query carries a percent sign")
	}
	// The one segment and language definitions, never a hand-rolled status join (I5).
	for _, fn := range []string{"subscription_segment(", "subscriber_lang("} {
		if !strings.Contains(sk.Query, fn) {
			t.Errorf("the skipped-language query does not use %s", fn)
		}
	}

	// I2 -- the classPredicate("hard","block") output, verbatim, in the prepared SQL.
	const blockPred = `(COALESCE(b.meta->'bounce'->'bouncedRecipients'->0->>'status', '') LIKE '5.7.%') AND NOT (COALESCE(b.meta->'bounce'->>'bounceSubType', '') = 'Suppressed' OR COALESCE(b.meta->'bounce'->>'bounceSubType', '') = 'OnAccountSuppressionList')`
	for _, mode := range []string{"TRUE", "FALSE"} {
		s := fmt.Sprintf(got.Query, mode)
		if strings.Contains(s, "%!") || strings.Contains(s, "%[") || strings.Contains(s, "%%") {
			t.Errorf("interpolated with %q: verb error or leftover placeholder\n%s", mode, s)
		}
		if strings.Count(s, blockPred) != 1 {
			t.Errorf("interpolated with %q: the block predicate is not the classPredicate output exactly once", mode)
		}
	}
}

// Fork (campaign matrix, integrations CAMPAIGN-MATRIX-SPEC D4/D8) -- the Campaign Matrix statement
// shares the Brand Matrix's window: its zone literal is ONE and the SAME as the matrix's; its only
// tag is raw; every percent sign is a boot-time placeholder -- %[1]s the mode, and (integrations
// CAMPAIGN-MODE-SPEC D2) %[2]s..%[4]s the grouping expressions -- and both modes interpolate cleanly
// with the same arguments cmd/init.go passes.
func TestCampaignMatrixQueryInterpolates(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	qs := goyesql.Queries{}
	for _, f := range []string{"campaigns.sql", "misc.sql"} {
		b, err := os.ReadFile(filepath.Join(root, "queries", f))
		if err != nil {
			t.Fatal(err)
		}
		q, err := goyesql.ParseBytes(b)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range q {
			qs[k] = v
		}
	}
	got, ok := qs["get-campaign-matrix"]
	if !ok || !strings.Contains(got.Query, "SELECT") {
		t.Fatal("get-campaign-matrix missing or empty after parse")
	}
	if len(got.Tags) != 1 || got.Tags["raw"] != "true" {
		t.Errorf("get-campaign-matrix tags %v, want only raw=true (a colon-bearing comment line?)", got.Tags)
	}
	placeholders := 0
	for _, p := range []string{"%[1]s", "%[2]s", "%[3]s", "%[4]s"} {
		placeholders += strings.Count(got.Query, p)
	}
	if n := strings.Count(got.Query, "%"); n != placeholders {
		t.Errorf("query text carries %d percent signs, %d placeholders", n, placeholders)
	}
	for _, p := range []string{"%[2]s", "%[3]s", "%[4]s"} {
		if strings.Count(got.Query, p) != 1 {
			t.Errorf("%s appears %d times, want once", p, strings.Count(got.Query, p))
		}
	}
	zoneRe := regexp.MustCompile(`'([A-Za-z_]+/[A-Za-z_]+)'::TEXT AS tz`)
	mz, cz := zoneRe.FindAllStringSubmatch(qs["get-dashboard-brand-matrix"].Query, -1), zoneRe.FindAllStringSubmatch(got.Query, -1)
	if len(mz) != 1 || len(cz) != 1 || mz[0][1] != cz[0][1] {
		t.Errorf("zone literals: brand matrix %v, campaign matrix %v -- want exactly one each, equal", mz, cz)
	}
	for _, mode := range []string{"TRUE", "FALSE"} {
		s := fmt.Sprintf(got.Query, mode, core.GroupBrandSQL("k.id"),
			core.SetKeySQL("cb.brand", core.CodeKeySQL("cp"), core.NameKeySQL("cp.name")),
			core.SeriesKeySQL("cb.brand", core.CodeKeySQL("cp")))
		if strings.Contains(s, "%") {
			t.Errorf("interpolated with %q: verb error or leftover percent sign", mode)
		}
	}
}

// Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D5) -- the Campaign Analytics
// statements bucket in Mountain wall-clock: each carries its zone as ONE literal, the SAME literal as
// the Dashboard charts statement's (and so the integrations SES_DAILY_ZONE -- a cross-repo prose
// pin), converts with AT TIME ZONE (the naive-timestamp output contract), never buckets in UTC, and
// survives the boot-time interpolation of the %s table name where it has one.
func TestCampaignAnalyticsZoneAgreement(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	qs := goyesql.Queries{}
	for _, f := range []string{"campaigns.sql", "misc.sql"} {
		b, err := os.ReadFile(filepath.Join(root, "queries", f))
		if err != nil {
			t.Fatal(err)
		}
		q, err := goyesql.ParseBytes(b)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range q {
			qs[k] = v
		}
	}
	zoneRe := regexp.MustCompile(`'([A-Za-z_]+/[A-Za-z_]+)'::TEXT AS tz`)
	charts, ok := qs["get-dashboard-charts-scoped"]
	if !ok {
		t.Fatal("get-dashboard-charts-scoped missing")
	}
	cz := zoneRe.FindAllStringSubmatch(charts.Query, -1)
	if len(cz) != 1 {
		t.Fatalf("charts zone literals %v, want exactly one", cz)
	}
	for name, interpolated := range map[string]bool{
		"get-campaign-analytics-counts":        true,
		"get-campaign-analytics-unique-counts": true,
		"get-campaign-bounce-counts":           false,
		"get-campaign-send-counts":             false,
	} {
		q, ok := qs[name]
		if !ok || !strings.Contains(q.Query, "SELECT") {
			t.Errorf("%s missing or empty after parse", name)
			continue
		}
		// Only the raw tag (or none) -- a colon-bearing comment line would add one.
		for k := range q.Tags {
			if k != "raw" && k != "name" {
				t.Errorf("%s carries a stray tag %q (a colon-bearing comment line?)", name, k)
			}
		}
		z := zoneRe.FindAllStringSubmatch(q.Query, -1)
		if len(z) != 1 || z[0][1] != cz[0][1] {
			t.Errorf("%s zone literals %v, charts %v -- want exactly one each, equal", name, z, cz)
		}
		if strings.Count(q.Query, "'"+cz[0][1]+"'") != 1 {
			t.Errorf("%s names the zone more than once", name)
		}
		if !strings.Contains(q.Query, "AT TIME ZONE (SELECT tz FROM intval)") {
			t.Errorf("%s does not bucket through AT TIME ZONE", name)
		}
		if strings.Contains(q.Query, "'UTC'") {
			t.Errorf("%s buckets in UTC", name)
		}
		s := q.Query
		if interpolated {
			s = fmt.Sprintf(q.Query, "campaign_views")
		} else if strings.Contains(s, "%") {
			t.Errorf("%s carries a percent sign but is not interpolated", name)
		}
		if strings.Contains(s, "%!") || strings.Contains(s, "%s") {
			t.Errorf("%s: verb error or leftover placeholder after interpolation", name)
		}
	}
}

// Fork (integrations GMAIL-GAP-SPEC D1/I1) -- get-campaign-gmail-gap is the ONE statement that counts
// the Gmail gap (the Campaign pane and the Campaign Matrix's second request both call it; the matrix
// statement carries no gap counts): its lmem carries the spec's provider regexes byte-for-byte, the
// send path's language expression and the blocklist rule; gaud the opt-in rule and the language
// match; gcamp the journey exclusion; gev/gwin/gviews the checkpoint bound; the thresholds come from
// the newest ses document carrying gmailGap. It is not interpolated (no percent sign, no tag).
// GMAIL-GAP-SPEED-SPEC I3 -- the one-audience-per-key shape and its shape rule (gheld read once, by
// UNION ALL; the large CTEs MATERIALIZED).
func TestGmailGapRecipientsAgree(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "queries", "campaigns.sql"))
	if err != nil {
		t.Fatal(err)
	}
	qs, err := goyesql.ParseBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	// cte is the text of a statement from its "<from> AS [MATERIALIZED] (" to its "<to> AS [MATERIALIZED] ("
	// (exclusive).
	at := func(q, name string) int {
		loc := regexp.MustCompile(`(?:WITH|,) ` + name + ` AS (?:MATERIALIZED )?\(`).FindStringIndex(q)
		if loc == nil {
			return -1
		}
		return loc[0]
	}
	cte := func(name, from, to string) string {
		q, ok := qs[name]
		if !ok {
			t.Fatalf("%s missing after parse", name)
		}
		i, j := at(q.Query, from), at(q.Query, to)
		if i < 0 || j < i {
			t.Fatalf("%s has no %s CTE before %s", name, from, to)
		}
		return q.Query[i:j]
	}
	const gap = "get-campaign-gmail-gap"
	// GMAIL-GAP-SPEED-SPEC I3 -- the statement is one audience per (lists, type, language) key; every
	// pin of the previous shape (grecip, ghrep, glists) is carried below by the CTE that now holds it.
	lmem := cte(gap, "lmem", "lmemh")
	for _, want := range []string{
		`s.email ~* '@(gmail|googlemail)\.com$'`,
		`s.email ~* '@(yahoo|aol|ymail|rocketmail)\.'`,
		`COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') AS lang2`,
		`s.status != 'blocklisted'`,
		// SPEED D1 -- unsubscribed list rows are left out (no opt-in branch accepts one).
		`sl.status != 'unsubscribed'`,
	} {
		if !strings.Contains(lmem, want) {
			t.Errorf("lmem lacks %s", want)
		}
	}
	gcamp := cte(gap, "gcamp", "gkl")
	gkl := cte(gap, "gkl", "gheld")
	gheld := cte(gap, "gheld", "lmem")
	lmemh := cte(gap, "lmemh", "gaud")
	gaud := cte(gap, "gaud", "gviews")
	gviews := cte(gap, "gviews", "gev")
	gev := cte(gap, "gev", "gwin")
	gwin := cte(gap, "gwin", "gcnt")
	gq0 := qs[gap].Query
	gcnt := ""
	if i := at(gq0, "gcnt"); i >= 0 {
		gcnt = gq0[i:]
	}
	has := func(where, text, what string) {
		t.Helper()
		if !strings.Contains(where, text) {
			t.Errorf("%s lacks %s", what, text)
		}
	}
	// The key: lowest selected id per sorted non-NULL campaign lists, type and language; journeys out.
	has(gcamp, `MIN(x.id) OVER (PARTITION BY x.lists, x.type, x.lang) AS key_id`, "gcamp")
	has(gcamp, `(SELECT ARRAY_AGG(cl.list_id ORDER BY cl.list_id) FROM campaign_lists cl WHERE cl.campaign_id = c.id AND cl.list_id IS NOT NULL) AS lists`, "gcamp")
	has(gcamp, `NOT c.evergreen`, "gcamp (the journey exclusion, formerly grecip's and glists' NOT k.evergreen)")
	has(gcamp, `c.attribs->>'lang' AS lang`, "gcamp (the campaign language, formerly grecip's c.attribs->>'lang')")
	has(gkl, `WHERE k.id = k.key_id`, "gkl")
	// The opt-in rule's three branches and the language match (formerly grecip's), per key.
	for _, want := range []string{
		`WHEN k.type = 'optin' THEN m.sl_status = 'unconfirmed' AND m.optin = 'double'`,
		`WHEN m.optin = 'double' THEN m.sl_status = 'confirmed'`,
		`ELSE m.sl_status != 'unsubscribed'`,
		`(k.lang IS NULL OR m.lang2 = k.lang)`,
	} {
		has(gaud, want, "gaud")
	}
	// The checkpoint bound (formerly grecip's m.subscriber_id <= c.last_subscriber_id): the members
	// are counted at or under each campaign's marker at last_subscriber_id (a RANGE window that
	// includes the marker's peers), and the skips and the views are bounded by it.
	has(gev, `SELECT key_id, last_subscriber_id, 1, id, FALSE, FALSE FROM gcamp`, "gev (the checkpoint marker)")
	has(gwin, `p AS (PARTITION BY e.key_id ORDER BY e.sid RANGE BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW)`, "gwin")
	has(gev, `JOIN campaign_smart_skips sk ON (sk.campaign_id = c.id AND sk.subscriber_id <= c.last_subscriber_id)`, "gev (skips at or under the checkpoint)")
	has(gviews, `cv.subscriber_id <= c.last_subscriber_id`, "gviews (the checkpoint bound)")
	// GMAIL-GAP-BASE-SPEC D1/I3 -- every skip row (no reason filter) leaves the member out of the
	// recipients (gcnt subtracts a skipped audience member) and out of the openers (gviews).
	has(gviews, "NOT EXISTS (SELECT 1 FROM campaign_smart_skips sk WHERE sk.campaign_id = cv.campaign_id AND sk.subscriber_id = cv.subscriber_id)", "gviews (every skip row of the campaign)")
	has(gcnt, "SUM(CASE WHEN w.src = 1 THEN w.pg WHEN w.src = 2 AND w.mg THEN -1 ELSE 0 END) AS gmail", "gcnt")
	has(gcnt, "SUM(CASE WHEN w.src = 1 THEN w.py WHEN w.src = 2 AND w.my THEN -1 ELSE 0 END) AS yahoo", "gcnt")
	if strings.Contains(gq0, "reason") {
		t.Error("get-campaign-gmail-gap's skip exclusion carries a reason filter")
	}
	// BASE-SPEC I8 (second attempt) / SPEED I3 -- brand_hold_rows is called for ONE representative
	// per distinct list among the regular keys (gkl holds non-evergreen keys only), keeping DISTINCT
	// (list, member) pairs; the hold applies only to a regular campaign.
	has(gheld, "SELECT DISTINCT bh.list_id, bh.subscriber_id FROM (SELECT MIN(key_id) AS campaign_id FROM gkl WHERE type = 'regular' GROUP BY list_id) r CROSS JOIN LATERAL brand_hold_rows(r.campaign_id) bh", "gheld (one regular representative per list)")
	has(gaud, `(k.type = 'regular' AND m.held) IS NOT TRUE`, "gaud (the hold drops a list row of a regular campaign only)")
	// The function is called exactly once in the statement, never on a selected campaign directly.
	if n := strings.Count(gq0, "brand_hold_rows("); n != 1 || strings.Contains(gq0, "brand_hold_rows(k.id)") || strings.Contains(gq0, "brand_hold_rows(c.id)") {
		t.Errorf("get-campaign-gmail-gap calls brand_hold_rows %d times or per selected campaign", n)
	}
	// gheld is read in exactly ONE place, the UNION ALL arm of lmemh -- never the inner side of a
	// join or an EXISTS (the shape rule).
	if n := strings.Count(gq0, "gheld"); n != 2 {
		t.Errorf("get-campaign-gmail-gap names gheld %d times, want 2 (its definition and lmemh's UNION ALL)", n)
	}
	has(lmemh, "UNION ALL SELECT list_id, subscriber_id, TRUE, NULL, NULL, NULL, NULL, NULL FROM gheld ) u GROUP BY u.list_id, u.subscriber_id", "lmemh (gheld folded in by UNION ALL + GROUP BY)")
	for _, bad := range []string{"JOIN gheld", "FROM gheld bh", "EXISTS (SELECT 1 FROM gheld"} {
		if strings.Contains(gq0, bad) {
			t.Errorf("get-campaign-gmail-gap reads gheld through %q (a join or EXISTS)", bad)
		}
	}
	// The large CTEs are MATERIALIZED (so the plan does not hang on a row estimate).
	for _, name := range []string{"lmem", "lmemh", "gheld", "gaud", "gviews", "gcnt"} {
		if !regexp.MustCompile(`(WITH|,) ` + name + ` AS MATERIALIZED \(`).MatchString(gq0) {
			t.Errorf("%s is not MATERIALIZED", name)
		}
	}
	// The send path's language expression, verbatim, is the one in next-campaign-subscribers.
	if !strings.Contains(qs["next-campaign-subscribers"].Query, `COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en')`) {
		t.Error("next-campaign-subscribers no longer carries the language expression lmem copies")
	}
	gq := qs[gap]
	if !strings.Contains(gq.Query, `kind = 'ses' AND doc->'campaignThresholds' ? 'gmailGap'`) {
		t.Error("get-campaign-gmail-gap does not read the newest ses document carrying gmailGap")
	}
	// The previous shape is gone from the live statement (it lives on only in the reference file).
	for _, gone := range []string{"grecip AS (", "ghrep AS (", "glists AS ("} {
		if strings.Contains(gq.Query, gone) {
			t.Errorf("get-campaign-gmail-gap still carries %s", gone)
		}
	}
	// The matrix statement carries no gap counts any more (the Matrix's second request does).
	for _, gone := range []string{"grecip AS (", "lmem AS (", "lmem AS MATERIALIZED (", "gaud AS MATERIALIZED (", "'gmail_proxy'", "gap_thresholds"} {
		if strings.Contains(qs["get-campaign-matrix"].Query, gone) {
			t.Errorf("get-campaign-matrix still carries %s", gone)
		}
	}
	if strings.Contains(gq.Query, "%") {
		t.Error("get-campaign-gmail-gap carries a percent sign")
	}
	for k := range gq.Tags {
		if k != "name" {
			t.Errorf("get-campaign-gmail-gap carries a stray tag %q (a colon-bearing comment line?)", k)
		}
	}
}

// Fork (integrations GMAIL-GAP-SPEED-SPEC I4) -- dev/get-campaign-gmail-gap.reference.sql is the
// statement as released before the rewrite (the oracle of TestCampaignGmailGapMatchesReference and
// dev/gapbench): it parses under the statement's name with no stray tag and keeps the old shape
// (grecip, ghrep), so an edit that "fixes" it to the new shape fails here.
func TestGmailGapReferenceIsReleased(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "dev", "get-campaign-gmail-gap.reference.sql"))
	if err != nil {
		t.Fatal(err)
	}
	qs, err := goyesql.ParseBytes(b)
	if err != nil {
		t.Fatalf("the reference does not parse: %v", err)
	}
	q, ok := qs["get-campaign-gmail-gap"]
	if !ok || len(qs) != 1 {
		t.Fatalf("the reference holds %d statements, want get-campaign-gmail-gap alone", len(qs))
	}
	for k := range q.Tags {
		t.Errorf("the reference carries a stray tag %q", k)
	}
	for _, want := range []string{"grecip AS (", "ghrep AS ("} {
		if !strings.Contains(q.Query, want) {
			t.Errorf("the reference lacks %s (the released shape)", want)
		}
	}
}

// Fork (60-day opens, integrations SIXTY-DAY-OPENS-SPEC T7/I7) -- the open-observable providers have
// ONE definition, schema.sql's open_observable_provider, and get-campaign-gmail-gap (which keeps its
// own text for speed) carries the same two patterns verbatim.
func TestObservableProviderPatternsAgree(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile(filepath.Join(root, "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(schema)
	i := strings.Index(s, "CREATE OR REPLACE FUNCTION open_observable_provider(")
	if i < 0 {
		t.Fatal("schema.sql has no open_observable_provider")
	}
	j := strings.Index(s[i:], "$$ LANGUAGE")
	if j < 0 {
		t.Fatal("open_observable_provider has no body end")
	}
	pats := regexp.MustCompile(`~\* '([^']+)'`).FindAllStringSubmatch(s[i:i+j], -1)
	if len(pats) != 2 {
		t.Fatalf("open_observable_provider carries %d patterns, want 2: %v", len(pats), pats)
	}
	b, err := os.ReadFile(filepath.Join(root, "queries", "campaigns.sql"))
	if err != nil {
		t.Fatal(err)
	}
	qs, err := goyesql.ParseBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	gap := qs["get-campaign-gmail-gap"].Query
	for _, p := range pats {
		if !strings.Contains(gap, "s.email ~* '"+p[1]+"'") {
			t.Errorf("get-campaign-gmail-gap lacks the provider pattern %s", p[1])
		}
	}
}

// Fork (promo series, integrations PROMO-SERIES-SPEC D2/D3/D5, I17) -- the promo statements parse
// under their names with no stray tag; every reader of "who is a purchaser" goes through
// promo_purchasers over promo_campaign_tags (the stored values) or promo_applicable_tags (the
// preview), and no query re-states the matching rule or either literal (the window and the
// staleness limit live only in their schema.sql functions).
func TestPromoQueriesParse(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "queries", "campaigns.sql"))
	if err != nil {
		t.Fatal(err)
	}
	qs, err := goyesql.ParseBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"get-campaign-promo-audience", "upsert-promo-purchases", "get-promo-purchases-summary", "get-promo-purchases-order"} {
		q, ok := qs[name]
		if !ok || !strings.Contains(q.Query, "promo_purchases") && !strings.Contains(q.Query, "promo_purchasers") {
			t.Errorf("%s missing or empty after parse", name)
			continue
		}
		if len(q.Tags) != 0 {
			t.Errorf("%s carries tags %v (a colon-bearing comment line?)", name, q.Tags)
		}
	}
	for name, want := range map[string]string{
		"next-campaigns":               "promo_purchasers(camps.id, promo_campaign_tags(camps.id))",
		"get-campaign-lang-audience":   "promo_purchasers($1, promo_campaign_tags($1))",
		"get-campaign-silent-audience": "promo_purchasers($1, promo_campaign_tags($1))",
		"get-campaign-promo-audience":  "promo_purchasers($1, promo_applicable_tags(c.type, c.evergreen, c.code, c.step, c.tags))",
	} {
		if !strings.Contains(qs[name].Query, want) {
			t.Errorf("%s does not read the purchasers through %s", name, want)
		}
	}
	if !strings.Contains(qs["next-campaigns"].Query, "'purchased'") {
		t.Error("next-campaigns records no purchased reason")
	}
	for _, name := range []string{"get-campaign-promo-audience", "get-campaign-lang-audience", "get-promo-purchases-summary"} {
		if !strings.Contains(qs[name].Query, "promo_feed_stale()") {
			t.Errorf("%s does not take stale from promo_feed_stale()", name)
		}
	}
	for name, q := range qs {
		for _, banned := range []string{"p.value_lc =", "INTERVAL '60 days'", "INTERVAL '24 hours'", "LEFT(p.value_lc"} {
			if strings.Contains(q.Query, banned) && strings.Contains(q.Query, "promo") {
				t.Errorf("%s re-states the purchaser rule (%s)", name, banned)
			}
		}
	}
}

// Fork (audience select, integrations AUDIENCE-SELECT-SPEC A2/A5; was TestCharityQueriesParse,
// CHARITY-AUDIENCE-SPEC I1/I17) -- the feed statements parse under their names with no stray tag; the
// claim and the three count queries call the ONE gate (campaign_audience_key) and the ONE dispatch
// (audience_members), none restates either (no query reads attribs.audience, calls charity_audience
// or charity_applies, or re-states the charity rule); every classed reader reads reason audience.
func TestAudienceQueriesParse(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "queries", "campaigns.sql"))
	if err != nil {
		t.Fatal(err)
	}
	qs, err := goyesql.ParseBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	newStmts := []string{"upsert-charity-creators", "get-charity-creators-summary", "get-charity-creator",
		"get-charity-creators-page", "upsert-curated-creators", "get-curated-creators-summary", "get-curated-creator",
		"get-curated-creators-page"}
	for _, name := range append(newStmts, "next-campaigns", "get-campaign-lang-audience", "get-campaign-silent-audience",
		"get-campaign-promo-audience", "snapshot-campaign-shop-link-audience", "get-campaign-stats",
		"query-analytics-campaigns", "get-campaign-matrix", "get-campaign-gmail-gap") {
		q, ok := qs[name]
		if !ok || strings.TrimSpace(q.Query) == "" {
			t.Errorf("%s missing or empty after parse", name)
			continue
		}
	}
	// The feed statements carry no tag (a colon-bearing comment line would make one).
	for _, name := range newStmts {
		if len(qs[name].Tags) != 0 {
			t.Errorf("%s carries tags %v (a colon-bearing comment line?)", name, qs[name].Tags)
		}
	}
	// A2 -- the claim and the three count queries call the gate and the dispatch.
	for name, want := range map[string][]string{
		"next-campaigns":               {"campaign_audience_key(camps.id)", "audience_members(ao.campaign_id, ao.audience_key)", "'audience'::TEXT AS reason"},
		"get-campaign-lang-audience":   {"campaign_audience_key($1, $2::TEXT)", "audience_members($1,", "AS audience_excluded", "AS audience_key", "COALESCE($3::TEXT, attribs->>'lang')"},
		"get-campaign-silent-audience": {"campaign_audience_key($1, $2::TEXT)", "audience_members($1,", "COALESCE($3::TEXT, attribs->>'lang')"},
		"get-campaign-promo-audience":  {"campaign_audience_key($1, $5::TEXT)", "audience_members($1,", "COALESCE($6::TEXT, attribs->>'lang')"},
	} {
		for _, w := range want {
			if !strings.Contains(qs[name].Query, w) {
				t.Errorf("%s lacks %q", name, w)
			}
		}
	}
	// None restates the gate or the dispatch: exactly those four call each; no query reads
	// attribs.audience or calls charity_audience / charity_applies; the charity rule's kinds appear nowhere.
	gateCallers, dispatchCallers := []string{}, []string{}
	for name, q := range qs {
		if strings.Contains(q.Query, "campaign_audience_key(") {
			gateCallers = append(gateCallers, name)
		}
		if strings.Contains(q.Query, "audience_members(") {
			dispatchCallers = append(dispatchCallers, name)
		}
		for _, banned := range []string{"charity_audience(", "charity_applies(", "'charity_audience'", "->'audience'", "->>'audience'",
			`'"creator"'::JSONB`, `'"self"'::JSONB`, "p.kind = 'creator'", "curated_creators cc WHERE cc.canceled_at"} {
			if strings.Contains(q.Query, banned) {
				t.Errorf("%s re-states the audience gate, dispatch or rule (%s)", name, banned)
			}
		}
	}
	sort.Strings(gateCallers)
	sort.Strings(dispatchCallers)
	want := "[get-campaign-lang-audience get-campaign-promo-audience get-campaign-silent-audience next-campaigns]"
	if fmt.Sprint(gateCallers) != want || fmt.Sprint(dispatchCallers) != want {
		t.Errorf("gate callers %v, dispatch callers %v, want exactly %s", gateCallers, dispatchCallers, want)
	}
	// A5 -- every display reader of campaign_smart_skips excludes reason audience.
	for _, name := range []string{"get-campaign-stats", "query-analytics-campaigns", "get-campaign-matrix"} {
		if !strings.Contains(qs[name].Query, "reason IS DISTINCT FROM 'audience'") {
			t.Errorf("%s (a display reader) does not exclude reason audience", name)
		}
	}
	if !strings.Contains(qs["snapshot-campaign-shop-link-audience"].Query, "k.reason = 'audience'") {
		t.Error("snapshot-campaign-shop-link-audience (a delivery reader) does not exclude audience-skipped members")
	}
	// Stage 4 R1 -- the Gmail gap's recipients are a delivery reader too; since GMAIL-GAP-BASE-SPEC D1
	// they leave out every skip row, audience included, with no reason filter. Since
	// GMAIL-GAP-SPEED-SPEC D1 the skip rows are read twice -- out of the openers (gviews) and as the
	// stream's skip rows that gcnt subtracts from the recipients.
	if gq := qs["get-campaign-gmail-gap"].Query; !strings.Contains(gq, "FROM campaign_smart_skips sk WHERE sk.campaign_id = cv.campaign_id AND sk.subscriber_id = cv.subscriber_id)") ||
		!strings.Contains(gq, "JOIN campaign_smart_skips sk ON (sk.campaign_id = c.id AND sk.subscriber_id <= c.last_subscriber_id)") ||
		strings.Contains(gq, "sk.reason") {
		t.Error("get-campaign-gmail-gap (a delivery reader) does not exclude every skipped member, audience included, without a reason filter")
	}
	// The old reason name is read nowhere.
	for name, q := range qs {
		if strings.Contains(q.Query, "'charity'") {
			t.Errorf("%s still reads reason 'charity'", name)
		}
	}
}
