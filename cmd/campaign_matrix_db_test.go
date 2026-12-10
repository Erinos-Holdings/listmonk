package main

// Fork (campaign matrix) -- integrations listmonk/CAMPAIGN-MATRIX-SPEC I1-I5 against a real
// database, through the handler wrapped in a.auth.Perm exactly as handlers.go registers it
// (LISTMONK_TEST_PG opt-in; plain go test skips, the suite's documented shape), in BOTH tracking
// modes (the statement prepared through prepareQueries as cmd/init.go does at boot).
//
// I1: the matrix never returns a campaign the caller could not open in Analytics (every id is in the
// picker's own answer for that user); list_id only narrows; analytics-only users see started
// campaigns only; GP is null for a campaigns:get_analytics-only caller and present with brands:get.
// I2: broadcasts in/out by started_at (and sent > 0), journeys by campaign_send_hours with Sent the
// window sum, the kind filter. HOURLY-HEALTH-SPEC D1/I1: the window ends TODAY (Mountain) -- a
// broadcast started today and a journey's today sends are in; tomorrow (at or after t1) is out.
// I3: Views = distinct subscribers; the journey first-view-in-window rule; Clicks likewise.
// I4: hard / soft / complaint bounces by type; conversions NULL when not covered, window-limited for
// journeys.
// I5: GP send day -- the newest brand_health row holding the day (with any Gmail rate) wins, with
// that row's thresholds; no numeric spamRate, an absent day or several brands -> null.
// MATRIX-POLISH-SPEC I7: the shop-link kinds -- the frozen send-time kind wins, the current kind is
// the fallback, the click-pair rule (a journey clicker whose first click is before t0 counts 0 in
// Clicks and in the kinds), NULL for a campaign whose body holds no shop link, 0 for an unclicked
// one; the D4 tier fields (view_clients, client_floor) are gone from the response.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"testing"
	"time"

	"github.com/knadh/goyesql/v2"
	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/paginator"
	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
)

type cmMeasure struct {
	Orders   int     `json:"orders"`
	SalesUSD float64 `json:"sales_usd"`
}

type cmRow struct {
	ID           int             `json:"id"`
	Evergreen    bool            `json:"evergreen"`
	SendDay      *string         `json:"send_day"`
	LastSent     *string         `json:"last_sent"`
	Brand        *string         `json:"brand"`
	Sent         *int            `json:"sent"`
	Views        int             `json:"views"`
	Clicks       int             `json:"clicks"`
	ShopFounder  *int            `json:"shop_founder"`
	ShopSelf     *int            `json:"shop_self"`
	ShopCreator  *int            `json:"shop_creator"`
	ShopCorp     *int            `json:"shop_corp"`
	HardBounces  int             `json:"hard_bounces"`
	SoftBounces  int             `json:"soft_bounces"`
	Complaints   int             `json:"complaints"`
	Tracked      *cmMeasure      `json:"tracked"`
	Matched      *cmMeasure      `json:"matched"`
	GPRate       *float64        `json:"gp_rate"`
	GPThresholds json.RawMessage `json:"gp_thresholds"`
}

type cmResp struct {
	GP   bool    `json:"gp"`
	Rows []cmRow `json:"rows"`
}

// TestCampaignMatrixPerm is D10's gate: the route is registered behind campaigns:get_analytics
// through the pm wrapper (the picker's permission).
func TestCampaignMatrixPerm(t *testing.T) {
	b, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`g\.GET\("/api/analytics/campaigns/matrix", pm\(a\.GetCampaignMatrix, "campaigns:get_analytics"\)\)`).Match(b) {
		t.Fatal(`cmd/handlers.go does not register /api/analytics/campaigns/matrix as pm(a.GetCampaignMatrix, "campaigns:get_analytics")`)
	}

	reached := false
	next := func(c echo.Context) error { reached = true; return nil }
	gate := (&auth.Auth{}).Perm(next, "campaigns:get_analytics")
	code, _ := baCall(t, baUser([]string{auth.PermListGetAll, "brands:get"}), "/api/analytics/campaigns/matrix", gate)
	if code != http.StatusForbidden || reached {
		t.Fatalf("without campaigns:get_analytics: %d (handler reached %v), want 403 before the handler", code, reached)
	}
}

func TestCampaignMatrixDB(t *testing.T) {
	h := newLinkHarness(t)
	t.Cleanup(func() { ko.Set("privacy.individual_tracking", true) })

	den, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	var todayS string
	if err := h.db.Get(&todayS, `SELECT TO_CHAR((NOW() AT TIME ZONE 'America/Denver')::DATE, 'YYYY-MM-DD')`); err != nil {
		t.Fatal(err)
	}
	today, err := time.ParseInLocation("2006-01-02", todayS, den)
	if err != nil {
		t.Fatal(err)
	}
	ty, tm, td := today.Date()
	start := func(n int) time.Time { return time.Date(ty, tm, td-n, 0, 0, 0, 0, den) }
	noon := 12 * time.Hour
	dayAt := func(n int) time.Time { return start(n).Add(noon) }
	day := func(n int) string { return start(n).Format("2006-01-02") }
	ts := func(t time.Time) string { return t.Format(time.RFC3339) }

	// Lists: alpha (public + a private derivative), bravo, and an untagged list.
	listA := h.baList("Alpha", "public", "single")
	listA2 := h.baList("Alpha buyers", "private", "single")
	listB := h.baList("Bravo", "public", "single")
	listN := h.baList("No brand", "public", "single")
	h.db.MustExec(`UPDATE lists SET tags = '{brand:alpha}' WHERE id IN ($1, $2)`, listA, listA2)
	h.db.MustExec(`UPDATE lists SET tags = '{brand:bravo}' WHERE id = $1`, listB)

	camp := func(name string, evergreen bool, startedAt *time.Time, sent int, lists ...int) int {
		id := h.baCamp(name, "finished", sent, lists...)
		var st any
		if startedAt != nil {
			st = ts(*startedAt)
		}
		h.db.MustExec(`UPDATE campaigns SET evergreen = $2, started_at = $3::TIMESTAMPTZ WHERE id = $1`, id, evergreen, st)
		return id
	}
	at := func(n int) *time.Time { v := dayAt(n); return &v }

	bIn := camp("Broadcast in", false, at(10), 100, listA, listN) // the untagged list forms no brand
	bOut := camp("Broadcast before", false, at(65), 50, listA)
	bToday := camp("Broadcast today", false, at(0), 50, listA)
	bZero := camp("Broadcast zero", false, at(9), 0, listA)
	bB := camp("Bravo broadcast", false, at(20), 30, listB)
	bAB := camp("Two brands", false, at(15), 40, listA, listB)
	bLow := camp("Alpha buyers", false, at(20), 20, listA2)
	draft := h.baCamp("Draft", "draft", 0, listA)
	jIn := camp("Journey", true, at(90), 0, listA)
	jOut := camp("Journey old", true, at(90), 0, listA)
	jNull := camp("Journey unstarted", true, nil, 0, listA)
	_ = draft

	hours := func(c, n int, at time.Time) {
		h.db.MustExec(`INSERT INTO campaign_send_hours (campaign_id, hour, n) VALUES ($1, DATE_TRUNC('hour', $2::TIMESTAMPTZ), $3)`, c, ts(at), n)
	}
	hours(jIn, 5, dayAt(70))  // before the window
	hours(jIn, 7, dayAt(30))  // in
	hours(jIn, 4, dayAt(3))   // in
	hours(jIn, 9, dayAt(0))   // Denver-today: in (HOURLY-HEALTH-SPEC D1), the last sent
	hours(jIn, 6, dayAt(-1))  // Denver-tomorrow (at or after t1): out
	hours(jOut, 5, dayAt(70)) // only before the window: no row
	hours(jNull, 2, dayAt(4))
	hours(bIn, 100, dayAt(10)) // a broadcast's hours never matter: its Sent is campaigns.sent

	s1 := h.baSub("s1@x", "enabled", map[int]string{listA: "confirmed"})
	s2 := h.baSub("s2@x", "enabled", map[int]string{listA: "confirmed"})
	s3 := h.baSub("s3@x", "enabled", map[int]string{listA: "confirmed"})

	view := func(c, sub int, client string, at time.Time) {
		h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id, client, created_at) VALUES ($1, NULLIF($2, 0), NULLIF($3, ''), $4::TIMESTAMPTZ)`,
			c, sub, client, ts(at))
	}
	// bIn: s1 three times from one client and once from another, s2 once, a NULL subscriber, an
	// Unknown-client view, and one Denver-tomorrow view (at or after t1: out).
	for i := 0; i < 3; i++ {
		view(bIn, s1, "outlook-windows", dayAt(9))
	}
	view(bIn, s1, "apple-mail", dayAt(8))
	view(bIn, s2, "apple-mail", dayAt(8))
	view(bIn, s2, "", dayAt(7))
	view(bIn, 0, "gmail-proxy", dayAt(8))
	view(bIn, s3, "outlook-windows", dayAt(-1))
	// jIn: s1's first view is before the window (never recounted), s2's is in it, s3's is tomorrow.
	view(jIn, s1, "automation", dayAt(70))
	view(jIn, s1, "automation", dayAt(5))
	view(jIn, s2, "yahoo", dayAt(5))
	view(jIn, s3, "yahoo", dayAt(-1))

	var link, shopLink int
	if err := h.db.Get(&link, `INSERT INTO links (uuid, url) VALUES (gen_random_uuid(), 'https://cm.test') RETURNING id`); err != nil {
		t.Fatal(err)
	}
	// MATRIX-POLISH I7 -- a shop link (the stored url holds the unexpanded expression) and the bodies
	// that carry one: bIn and jIn (clicked) and bLow (never clicked). bB's body ('b') holds none.
	if err := h.db.Get(&shopLink, `INSERT INTO links (uuid, url) VALUES (gen_random_uuid(), '{{ .Subscriber.Attribs.shop_links.alpha.url }}') RETURNING id`); err != nil {
		t.Fatal(err)
	}
	h.db.MustExec(`UPDATE campaigns SET body = '<a href="{{ TrackLink .Subscriber.Attribs.shop_links.alpha.url }}">Shop</a>' WHERE id IN ($1, $2, $3)`, bIn, jIn, bLow)
	// Kinds held now: s1 creator, s2 self, s3 corporate. s1's send-time kind on bIn was founder.
	h.db.MustExec(`UPDATE subscribers SET attribs = '{"shop_links": {"alpha": {"kind": "creator"}}}' WHERE id = $1`, s1)
	h.db.MustExec(`UPDATE subscribers SET attribs = '{"shop_links": {"alpha": {"kind": "self"}}}' WHERE id = $1`, s2)
	h.db.MustExec(`UPDATE subscribers SET attribs = '{"shop_links": {"alpha": {"kind": "corporate"}}}' WHERE id = $1`, s3)
	h.db.MustExec(`INSERT INTO campaign_shop_link_recipients (campaign_id, subscriber_id, brand, kind) VALUES ($1, $2, 'alpha', 'founder')`, bIn, s1)
	clickOn := func(l, c, sub int, at time.Time) {
		h.db.MustExec(`INSERT INTO link_clicks (campaign_id, subscriber_id, link_id, created_at) VALUES ($1, NULLIF($2, 0), $3, $4::TIMESTAMPTZ)`,
			c, sub, l, ts(at))
	}
	clickOn(shopLink, bIn, s1, dayAt(9)) // frozen founder
	clickOn(shopLink, bIn, s1, dayAt(8))
	clickOn(shopLink, bIn, s2, dayAt(8))  // no frozen row: self, held now
	clickOn(shopLink, bIn, s3, dayAt(-1)) // tomorrow: out
	clickOn(shopLink, jIn, s1, dayAt(70)) // s1's first click is before the window: never counted (TRUE)
	clickOn(shopLink, jIn, s1, dayAt(5))
	clickOn(link, jIn, s2, dayAt(5))
	clickOn(shopLink, jIn, s3, dayAt(4)) // first click in the window: corporate (s3 has no other jIn click)

	bounce := func(c int, typ string, at time.Time) {
		h.db.MustExec(`INSERT INTO bounces (campaign_id, subscriber_id, source, type, meta, created_at) VALUES ($1, $2, 'test', $3::bounce_type, '{}', $4::TIMESTAMPTZ)`,
			c, s3, typ, ts(at))
	}
	bounce(bIn, "hard", dayAt(9))
	bounce(bIn, "hard", dayAt(9))
	bounce(bIn, "soft", dayAt(9))
	bounce(bIn, "complaint", dayAt(8))
	bounce(bIn, "hard", dayAt(-1)) // tomorrow: out
	bounce(jIn, "hard", dayAt(70))
	bounce(jIn, "soft", dayAt(5))

	// Conversions: the latest doc covers bIn for both measures and jIn for Tracked only; an older doc
	// covering everything is never read.
	sysHealth := func(n int, doc any) {
		b, _ := json.Marshal(doc)
		h.db.MustExec(`INSERT INTO system_health (kind, day, status, doc) VALUES ('conversions', $1::DATE, 'ok', $2::JSONB)`, day(n), string(b))
	}
	sysHealth(3, map[string]any{"asOf": "old", "trackedCampaigns": []int{bIn, jIn, bB}, "matchedCampaigns": []int{bIn, jIn, bB}})
	sysHealth(1, map[string]any{"asOf": day(1), "trackedFloor": "2026-01-01", "matchedFloor": "2026-01-01",
		"trackedCampaigns": []int{bIn, jIn}, "matchedCampaigns": []int{bIn}})
	order := 0
	conv := func(measure string, c int, at time.Time, usd float64) {
		order++
		h.db.MustExec(`INSERT INTO campaign_conversions (measure, order_id, campaign_id, brand, purchased_at, sales_usd) VALUES ($1, $2, $3, 'alpha', $4::TIMESTAMPTZ, $5)`,
			measure, fmt.Sprintf("o%d", order), c, ts(at), usd)
	}
	conv("tracked", bIn, dayAt(9), 10)
	conv("tracked", bIn, dayAt(8), 5.5)
	conv("matched", bIn, dayAt(8), 7)
	conv("tracked", bIn, dayAt(-1), 99) // tomorrow: out
	conv("tracked", jIn, dayAt(70), 50) // before the window: a journey counts only in-window orders
	conv("tracked", jIn, dayAt(5), 20)
	conv("matched", jIn, dayAt(5), 20) // not covered by the latest doc: null, not 20
	conv("tracked", bB, dayAt(19), 3)  // not covered: null

	// GP (I5). bIn's send day is day(10), bLow's day(20).
	bh := func(n int, series []map[string]any, th map[string]any) {
		b, _ := json.Marshal(map[string]any{"inputs": map[string]any{"spamRate": map[string]any{
			"status": "ok", "detail": map[string]any{"series": series, "thresholds": th}}}})
		h.db.MustExec(`INSERT INTO brand_health (brand, day, status, doc) VALUES ('alpha', $1::DATE, 'ok', $2::JSONB)`, day(n), string(b))
	}
	thA := map[string]any{"warn": 0.001, "issues": 0.003}
	thB := map[string]any{"warn": 0.002, "issues": 0.003}
	bh(25, []map[string]any{{"day": day(10), "spamRate": 0.9}}, thA)                                     // before the send day: never read
	bh(9, []map[string]any{{"day": day(10), "spamRate": 0.001}}, thA)                                    // older holder
	bh(8, []map[string]any{{"day": day(10), "spamRate": 0.004}, {"day": day(20), "spamRate": 0.3}}, thB) // newest holder of day(10) with a rate
	bh(7, []map[string]any{{"day": day(20), "spf": 0.99}}, thA)                                          // newest holder of day(20): no spamRate
	bh(5, []map[string]any{{"day": day(20), "spamRate": 0.5}, {"day": day(10)}}, thA)                    // day(20)+15: out; a bare day(10) point holds no rate
	h.db.MustExec(`INSERT INTO brand_health (brand, day, status, doc) VALUES ('bravo', $1::DATE, 'ok', $2::JSONB)`, day(14),
		fmt.Sprintf(`{"inputs": {"spamRate": {"detail": {"series": [{"day": %q, "spamRate": 0.2}, {"day": %q, "spamRate": 0.2}]}}}}`, day(15), day(20)))

	matrix := func(u auth.User, q url.Values) (int, cmResp, string) {
		t.Helper()
		code, body := baCall(t, u, "/api/analytics/campaigns/matrix?"+q.Encode(), h.app.auth.Perm(h.app.GetCampaignMatrix, "campaigns:get_analytics"))
		var resp struct {
			Data cmResp `json:"data"`
		}
		if code == http.StatusOK {
			if err := json.Unmarshal([]byte(body), &resp); err != nil {
				t.Fatalf("matrix %v: %s: %v", q, body, err)
			}
		}
		return code, resp.Data, body
	}
	ids := func(r cmResp) []int {
		out := []int{}
		for _, x := range r.Rows {
			out = append(out, x.ID)
		}
		sort.Ints(out)
		return out
	}
	byID := func(r cmResp) map[int]cmRow {
		out := map[int]cmRow{}
		for _, x := range r.Rows {
			out[x.ID] = x
		}
		return out
	}
	sortedInts := func(v ...int) []int { sort.Ints(v); return v }

	analytics := []string{auth.PermCampaignsGetAnalytics}
	admin := baUser([]string{auth.PermCampaignsGetAll, auth.PermCampaignsGetAnalytics, auth.PermListGetAll, "brands:get"})
	adminNoGP := baUser([]string{auth.PermCampaignsGetAll, auth.PermCampaignsGetAnalytics, auth.PermListGetAll})
	alphaOnly := baUser(analytics, listA)                                                      // Brand Analytics creator
	alphaGP := baUser([]string{auth.PermCampaignsGetAnalytics, "brands:get"}, listA)           // + brands:get
	alphaGet := baUser([]string{auth.PermCampaignsGet, auth.PermCampaignsGetAnalytics}, listA) // not analytics-only

	// HOURLY-HEALTH-SPEC D1: the window ends today, so a broadcast started today is a row.
	allIn := sortedInts(bIn, bToday, bB, bAB, bLow, jIn, jNull)
	alphaIn := sortedInts(bIn, bToday, bAB, jIn) // listA's campaigns, started only
	_ = bOut
	_ = bZero

	str := func(s string) *string { return &s }
	ip := func(n int) *int { return &n }
	fp := func(f float64) *float64 { return &f }

	for _, tracking := range []bool{true, false} {
		ko.Set("privacy.individual_tracking", tracking)
		h.app.core = core.New(&core.Opt{Queries: prepareQueries(loadQueryMap(t), h.db, ko), DB: h.db, I18n: h.app.i18n, Log: h.app.log}, &core.Hooks{})
		name := func(s string) string { return fmt.Sprintf("tracking=%v %s", tracking, s) }

		// I1 / I2 -- scoping, list_id narrowing, started-only, the kind filter.
		cases := []struct {
			name string
			u    auth.User
			q    url.Values
			want []int
		}{
			{"admin, all kinds", admin, url.Values{}, allIn},
			{"admin, kind=all", admin, url.Values{"kind": {"all"}}, allIn},
			{"admin, broadcasts", admin, url.Values{"kind": {"broadcasts"}}, sortedInts(bIn, bToday, bB, bAB, bLow)},
			{"admin, automations", admin, url.Values{"kind": {"automations"}}, sortedInts(jIn, jNull)},
			{"admin, list_id = bravo", admin, url.Values{"list_id": {fmt.Sprint(listB)}}, sortedInts(bB, bAB)},
			{"alpha analytics-only", alphaOnly, url.Values{}, alphaIn},
			{"alpha analytics-only, list_id = bravo narrows, never widens", alphaOnly, url.Values{"list_id": {fmt.Sprint(listB)}}, sortedInts(bAB)},
			{"alpha campaigns:get sees the unstarted journey", alphaGet, url.Values{}, sortedInts(bIn, bToday, bAB, jIn, jNull)},
		}
		for _, tc := range cases {
			code, got, body := matrix(tc.u, tc.q)
			if code != http.StatusOK {
				t.Fatalf("%s: %d %s", name(tc.name), code, body)
			}
			if !reflect.DeepEqual(ids(got), tc.want) {
				t.Fatalf("%s: ids %v, want %v", name(tc.name), ids(got), tc.want)
			}
			// I1 -- every row is a campaign the same user's picker offers (the analytics endpoint's
			// own scoping), for the same list_id scope.
			pq := url.Values{"per_page": {"50"}}
			for _, l := range tc.q["list_id"] {
				pq.Add("list_id", l)
			}
			picker := pickerIDs(t, h, name(tc.name), tc.u, pq)
			allowed := map[int]bool{}
			for _, id := range picker {
				allowed[id] = true
			}
			for _, id := range ids(got) {
				if !allowed[id] {
					t.Fatalf("%s: campaign %d is not in the user's picker %v", name(tc.name), id, picker)
				}
			}
		}
		if code, _, _ := matrix(admin, url.Values{"kind": {"bogus"}}); code != http.StatusBadRequest {
			t.Fatalf("%s: kind=bogus: %d, want 400", name("kind"), code)
		}

		// I1 -- GP only with brands:get.
		for _, c := range []struct {
			u    auth.User
			want bool
		}{{admin, true}, {adminNoGP, false}, {alphaOnly, false}, {alphaGP, true}} {
			_, got, _ := matrix(c.u, url.Values{})
			if got.GP != c.want {
				t.Fatalf("%s: gp %v, want %v", name("gp flag"), got.GP, c.want)
			}
			r := byID(got)[bIn]
			if (r.GPRate != nil) != c.want || (len(r.GPThresholds) > 0 && string(r.GPThresholds) != "null") != c.want {
				t.Fatalf("%s: bIn gp_rate %v thresholds %s with gp=%v", name("gp fields"), r.GPRate, r.GPThresholds, c.want)
			}
		}

		_, got, _ := matrix(admin, url.Values{})
		rows := byID(got)

		// I2 / I3 / I4 / I5 -- the broadcast row.
		wantViews, wantClicks, wantFounder := 2, 2, 1
		if !tracking {
			wantViews, wantClicks, wantFounder = 7, 3, 2
		}
		wantB := cmRow{ID: bIn, SendDay: str(day(10)), Brand: str("alpha"), Sent: ip(100),
			Views: wantViews, Clicks: wantClicks, HardBounces: 2, SoftBounces: 1, Complaints: 1,
			ShopFounder: ip(wantFounder), ShopSelf: ip(1), ShopCreator: ip(0), ShopCorp: ip(0),
			Tracked: &cmMeasure{2, 15.5}, Matched: &cmMeasure{1, 7}, GPRate: fp(0.004),
			GPThresholds: json.RawMessage(`{"issues":0.003,"warn":0.002}`)} // compactJSON sorts keys
		gotB := rows[bIn]
		gotB.GPThresholds = compactJSON(t, gotB.GPThresholds)
		if !reflect.DeepEqual(gotB, wantB) {
			t.Fatalf("%s: broadcast row\n got  %s\n want %s", name("bIn"), baJSON(gotB), baJSON(wantB))
		}

		// The journey row: Sent = the window's send hours, the first-view rule, journeys carry no GP.
		// I7 -- the pair rule: s1's first jIn click is before t0, so (TRUE) s1 counts in neither
		// Clicks nor a kind; s3's in-window shop click is corporate. FALSE counts raw in-window rows.
		wantViews, wantClicks = 1, 2
		wantCreator := 0
		if !tracking {
			wantViews, wantClicks, wantCreator = 2, 3, 1
		}
		wantJ := cmRow{ID: jIn, Evergreen: true, LastSent: str(day(0)), Brand: str("alpha"), Sent: ip(20),
			Views: wantViews, Clicks: wantClicks, SoftBounces: 1,
			ShopFounder: ip(0), ShopSelf: ip(0), ShopCreator: ip(wantCreator), ShopCorp: ip(1),
			Tracked: &cmMeasure{1, 20}}
		gotJ := rows[jIn]
		gotJ.GPThresholds = compactJSON(t, gotJ.GPThresholds)
		if !reflect.DeepEqual(gotJ, wantJ) {
			t.Fatalf("%s: journey row\n got  %s\n want %s", name("jIn"), baJSON(gotJ), baJSON(wantJ))
		}

		// I5 -- no numeric spamRate on the newest holder -> null; no brand_health for bravo's day
		// -> null; two brands -> brand and GP null. I7 -- an unclicked shop link is 0, no shop link
		// in the body is null in all four.
		zero := func(r cmRow) bool {
			return r.ShopFounder != nil && *r.ShopFounder == 0 && r.ShopSelf != nil && *r.ShopSelf == 0 &&
				r.ShopCreator != nil && *r.ShopCreator == 0 && r.ShopCorp != nil && *r.ShopCorp == 0
		}
		absent := func(r cmRow) bool {
			return r.ShopFounder == nil && r.ShopSelf == nil && r.ShopCreator == nil && r.ShopCorp == nil
		}
		if r := rows[bLow]; r.GPRate != nil || r.Brand == nil || *r.Brand != "alpha" || !zero(r) {
			t.Fatalf("%s: bLow %s, want alpha, gp null, shop kinds 0", name("bLow"), baJSON(r))
		}
		if r := rows[bB]; r.GPRate == nil || *r.GPRate != 0.2 || r.Tracked != nil || r.Matched != nil || !absent(r) {
			t.Fatalf("%s: bB %s, want gp 0.2 (thresholds absent), conversions null, shop kinds null", name("bB"), baJSON(r))
		}
		if r := rows[bAB]; r.Brand != nil || r.GPRate != nil {
			t.Fatalf("%s: bAB %s, want brand and gp null (two brands)", name("bAB"), baJSON(r))
		}
		if r := rows[jNull]; r.Sent == nil || *r.Sent != 2 {
			t.Fatalf("%s: jNull %s, want sent 2", name("jNull"), baJSON(r))
		}

		// I7 -- the D4 tier fields are gone from the response.
		_, _, rawBody := matrix(admin, url.Values{})
		for _, k := range []string{`"view_clients"`, `"client_floor"`} {
			if regexp.MustCompile(regexp.QuoteMeta(k)).MatchString(rawBody) {
				t.Fatalf("%s: the response still carries %s", name("tiers gone"), k)
			}
		}
		// Integrations CAMPAIGN-MODE-SPEC I15 -- campaign mode adds exactly the two key columns to
		// every row (set_key, series_key); every other key is as before.
		var rawRows struct {
			Data struct {
				Rows []map[string]json.RawMessage `json:"rows"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(rawBody), &rawRows); err != nil {
			t.Fatal(err)
		}
		wantKeys := []string{"brand", "clicks", "complaints", "evergreen", "former_name", "gp_rate", "gp_thresholds",
			"hard_bounces", "id", "lang", "last_sent", "matched", "name", "promo_code", "promo_step", "send_day", "sent",
			"series_key", "set_key", "shop_corp", "shop_creator", "shop_founder", "shop_self", "skipped", "skipped_lookahead",
			"skipped_lookback", "skipped_purchased", "skipped_silent", "smart_off", "soft_bounces", "started_at", "status",
			// MATRIX-EXPORT-UNSUB-SPEC D6: the four unsubscribe counts.
			"tags", "tracked", "unsub_footer", "unsub_inferred", "unsub_one_click", "unsub_preferences", "unsub_total", "views"}
		for _, r := range rawRows.Data.Rows {
			keys := []string{}
			for k := range r {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			if !reflect.DeepEqual(keys, wantKeys) {
				t.Fatalf("%s: row keys %v, want %v", name("row keys"), keys, wantKeys)
			}
		}

		// GP for a brands:get creator is the same value the admin sees.
		_, gpGot, _ := matrix(alphaGP, url.Values{})
		if r := byID(gpGot)[bIn]; r.GPRate == nil || *r.GPRate != 0.004 {
			t.Fatalf("%s: alpha creator with brands:get: bIn %s", name("alphaGP"), baJSON(r))
		}
	}
}

// TestCampaignGmailGapDB is integrations GMAIL-GAP-SPEC I1 (and I4's SQL half), through the gmail_gap
// analytics type -- the one statement both the Campaign pane and the Campaign Matrix's second request
// call: gmail / gmail_proxy / yahoo / yahoo_proxy are the send predicate (single and double opt-in
// lists, not blocklisted, the campaign's language by the send expression) bounded by
// last_subscriber_id (not date-bounded), with openers the DISTINCT recipients holding a gmail-proxy
// (resp. yahoo) view in [from, to] in BOTH tracking modes; NULL on a journey; gap_thresholds the
// gmailGap of the newest ses document that carries one, verbatim (a newer document without it never
// nulls it). The threshold numbers here are fixtures, never the live values. GMAIL-GAP-BASE-SPEC
// I1/I2: a member with a skip row of any reason (lookback, NULL, audience) and, with
// app.brand_hold_scope true, a member held on a sibling list of the brand count in neither the
// recipients nor the openers; with the switch false the held member counts.
func TestCampaignGmailGapDB(t *testing.T) {
	h := newLinkHarness(t)
	t.Cleanup(func() { ko.Set("privacy.individual_tracking", true) })

	den, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	var todayS string
	if err := h.db.Get(&todayS, `SELECT TO_CHAR((NOW() AT TIME ZONE 'America/Denver')::DATE, 'YYYY-MM-DD')`); err != nil {
		t.Fatal(err)
	}
	today, err := time.ParseInLocation("2006-01-02", todayS, den)
	if err != nil {
		t.Fatal(err)
	}
	ty, tm, td := today.Date()
	start := func(n int) time.Time { return time.Date(ty, tm, td-n, 0, 0, 0, 0, den) }
	dayAt := func(n int) time.Time { return start(n).Add(12 * time.Hour) }
	ts := func(t time.Time) string { return t.Format(time.RFC3339) }

	listS := h.baList("Gap single", "public", "single")
	listD := h.baList("Gap double", "private", "double")

	sub := func(email, status, lang string, lists map[int]string) int {
		id := h.baSub(email, status, lists)
		if lang != "" {
			h.db.MustExec(`UPDATE subscribers SET attribs = JSONB_BUILD_OBJECT('lang', $2::TEXT) WHERE id = $1`, id, lang)
		}
		return id
	}
	conf := map[int]string{listS: "confirmed"}
	// Inside the checkpoint, in id order.
	g1 := sub("g1@gmail.com", "enabled", "", map[int]string{listS: "confirmed", listD: "confirmed"}) // on both lists: once
	g2 := sub("g2@googlemail.com", "enabled", "EN-us", conf)                                         // the send expression reads en
	g3 := sub("G3@GMAIL.COM", "disabled", "en", conf)                                                // case-insensitive; disabled is not blocklisted
	g4 := sub("g4@gmail.com", "enabled", "", map[int]string{listS: "unsubscribed"})                  // unsubscribed: out
	g5 := sub("g5@gmail.com", "blocklisted", "", conf)                                               // blocklisted: out
	g6 := sub("g6@gmail.com", "enabled", "fr", conf)                                                 // another language: out
	g7 := sub("g7@gmail.co.uk", "enabled", "", conf)                                                 // not @gmail.com: neither provider
	y1 := sub("y1@yahoo.com", "enabled", "", conf)
	y2 := sub("y2@aol.co.uk", "enabled", "", conf)
	y3 := sub("y3@ymail.com", "enabled", "", conf)
	// GMAIL-GAP-BASE-SPEC D1 (I1/I2) -- members the sender leaves out, each with a proxy view: a skip
	// row of a non-audience reason, one with a NULL reason, an audience skip, and a member held on a
	// sibling non-transactional list of listS's brand (listS is tagged brand:acme for it).
	h.db.MustExec(`UPDATE lists SET tags = '{brand:acme}' WHERE id = $1`, listS)
	listH := h.baList("Gap acme newsletter", "private", "single")
	h.db.MustExec(`UPDATE lists SET tags = '{brand:acme}' WHERE id = $1`, listH)
	gSkipLookback := sub("g9@gmail.com", "enabled", "", conf)
	gSkipNull := sub("g10@gmail.com", "enabled", "", conf)
	ySkipAudience := sub("y7@yahoo.com", "enabled", "", conf)
	gHeld := sub("g11@gmail.com", "enabled", "", conf)
	h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status, meta) VALUES ($1, $2, 'unsubscribed',
		'{"hold": {"reason": "never-engaged", "rule": "r1", "at": "2026-05-01T00:00:00Z"}}'::JSONB)`, gHeld, listH)
	y4 := sub("y4@rocketmail.com", "enabled", "", map[int]string{listD: "unconfirmed"}) // double opt-in, unconfirmed: out
	y5 := sub("y5@yahoo.de", "enabled", "", map[int]string{listD: "confirmed"})
	o1 := sub("o1@example.com", "enabled", "", conf)
	// Past the checkpoint: out.
	g8 := sub("g8@gmail.com", "enabled", "", conf)
	y6 := sub("y6@yahoo.com", "enabled", "", conf)

	bG := h.baCamp("Gap broadcast", "paused", 10, listS, listD)
	jG := h.baCamp("Gap journey", "running", 0, listS, listD)
	h.db.MustExec(`UPDATE campaigns SET started_at = $2::TIMESTAMPTZ, last_subscriber_id = $3, attribs = '{"lang": "en"}' WHERE id = $1`, bG, ts(dayAt(5)), y5)
	h.db.MustExec(`UPDATE campaigns SET evergreen = TRUE, started_at = $2::TIMESTAMPTZ, last_subscriber_id = $3 WHERE id = $1`, jG, ts(dayAt(30)), y6)
	h.db.MustExec(`INSERT INTO campaign_send_hours (campaign_id, hour, n) VALUES ($1, DATE_TRUNC('hour', $2::TIMESTAMPTZ), 3)`, jG, ts(dayAt(2)))
	skip := func(s int, reason *string) {
		h.db.MustExec(`INSERT INTO campaign_smart_skips (campaign_id, subscriber_id, journey_campaign_id, journey_sent_at, reason)
			VALUES ($1, $2, $3, NOW(), $4)`, bG, s, jG, reason)
	}
	sp := func(s string) *string { return &s }
	skip(gSkipLookback, sp("lookback"))
	skip(gSkipNull, nil)
	skip(ySkipAudience, sp("audience"))
	holdScope := func(v string) {
		h.db.MustExec(`INSERT INTO settings (key, value) VALUES ('app.brand_hold_scope', $1::JSONB)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, v)
	}
	holdScope("true")
	t.Cleanup(func() { holdScope("false") })

	view := func(c, s int, client string, at time.Time) {
		h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id, client, created_at) VALUES ($1, NULLIF($2, 0), $3, $4::TIMESTAMPTZ)`, c, s, client, ts(at))
	}
	for _, c := range []int{bG, jG} {
		view(c, g1, "gmail-proxy", dayAt(4)) // twice: one opener
		view(c, g1, "gmail-proxy", dayAt(2))
		view(c, g2, "browser-windows", dayAt(4)) // not the proxy: a recipient, not an opener
		view(c, g4, "gmail-proxy", dayAt(4))     // unsubscribed
		view(c, g5, "gmail-proxy", dayAt(4))     // blocklisted
		view(c, g6, "gmail-proxy", dayAt(4))     // another language
		view(c, g7, "gmail-proxy", dayAt(4))     // not a Gmail address
		view(c, y1, "yahoo", dayAt(2))
		view(c, y2, "yahoo", dayAt(-1))      // Denver-tomorrow, at or after t1: out of the matrix
		view(c, y3, "gmail-proxy", dayAt(4)) // the wrong proxy for a Yahoo recipient
		view(c, y4, "yahoo", dayAt(4))       // unconfirmed on a double opt-in list
		view(c, y5, "yahoo", dayAt(4))
		view(c, o1, "gmail-proxy", dayAt(4))
		view(c, g8, "gmail-proxy", dayAt(4)) // past the checkpoint
		view(c, y6, "yahoo", dayAt(4))
		view(c, 0, "gmail-proxy", dayAt(4)) // no subscriber
		// GMAIL-GAP-BASE-SPEC -- left out of the send: in neither the recipients nor the openers.
		view(c, gSkipLookback, "gmail-proxy", dayAt(2))
		view(c, gSkipNull, "gmail-proxy", dayAt(2))
		view(c, ySkipAudience, "yahoo", dayAt(2))
		view(c, gHeld, "gmail-proxy", dayAt(2))
	}

	ip := func(n int) *int { return &n }
	type counts struct {
		Gmail      *int `json:"gmail"`
		GmailProxy *int `json:"gmail_proxy"`
		Yahoo      *int `json:"yahoo"`
		YahooProxy *int `json:"yahoo_proxy"`
	}
	// The Campaign Matrix's second request (an open-ended from, to = now): Gmail recipients g1, g2, g3
	// (g1 opened); Yahoo recipients y1, y2, y3, y5 (y1 and y5 opened; y2's view is tomorrow).
	wantMatrix := counts{ip(3), ip(1), ip(4), ip(2)}

	admin := baUser([]string{auth.PermCampaignsGetAll, auth.PermCampaignsGetAnalytics, auth.PermListGetAll})
	type gapResp struct {
		Rows []struct {
			CampaignID int `json:"campaign_id"`
			counts
		} `json:"rows"`
		GapThresholds json.RawMessage `json:"gap_thresholds"`
	}
	gapType := func(from, to time.Time) gapResp {
		t.Helper()
		q := url.Values{"id": {fmt.Sprint(bG), fmt.Sprint(jG)}, "from": {ts(from)}, "to": {ts(to)}}
		code, body := baCall(t, admin, "/api/campaigns/analytics/gmail_gap?"+q.Encode(),
			h.app.auth.Perm(h.app.GetCampaignViewAnalytics, "campaigns:get_analytics"), "type", "gmail_gap")
		if code != http.StatusOK {
			t.Fatalf("gmail_gap: %d %s", code, body)
		}
		var resp struct {
			Data gapResp `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatalf("gmail_gap: %s: %v", body, err)
		}
		return resp.Data
	}
	for _, tracking := range []bool{true, false} {
		ko.Set("privacy.individual_tracking", tracking)
		h.app.core = core.New(&core.Opt{Queries: prepareQueries(loadQueryMap(t), h.db, ko), DB: h.db, I18n: h.app.i18n, Log: h.app.log}, &core.Hooks{})
		name := func(s string) string { return fmt.Sprintf("tracking=%v %s", tracking, s) }

		// The Matrix's request (CampaignMatrix.vue) -- from the epoch to now.
		g := gapType(time.Unix(0, 0).UTC(), time.Now())
		if len(g.Rows) != 2 || g.Rows[0].CampaignID != bG || g.Rows[1].CampaignID != jG {
			t.Fatalf("%s: gmail_gap rows %s, want [bG, jG]", name("matrix request"), baJSON(g.Rows))
		}
		if !reflect.DeepEqual(g.Rows[0].counts, wantMatrix) {
			t.Fatalf("%s: broadcast counts %s, want %s", name("matrix request"), baJSON(g.Rows[0].counts), baJSON(wantMatrix))
		}
		if g.Rows[1].counts != (counts{}) {
			t.Fatalf("%s: journey counts %s, want all null", name("matrix request"), baJSON(g.Rows[1].counts))
		}
		if compactJSON(t, g.GapThresholds) != nil {
			t.Fatalf("%s: gap_thresholds %s with no ses document, want null", name("matrix request"), g.GapThresholds)
		}

		// The analytics type over [start(3), now]: g1's day-2 view is in (one opener), y1's day-2
		// view is in, y5's day-4 view is out; recipients are not date-bounded.
		g = gapType(start(3), time.Now())
		if len(g.Rows) != 2 || g.Rows[0].CampaignID != bG || g.Rows[1].CampaignID != jG {
			t.Fatalf("%s: gmail_gap rows %s, want [bG, jG]", name("gmail_gap"), baJSON(g.Rows))
		}
		if want := (counts{ip(3), ip(1), ip(4), ip(1)}); !reflect.DeepEqual(g.Rows[0].counts, want) {
			t.Fatalf("%s: gmail_gap broadcast %s, want %s", name("gmail_gap"), baJSON(g.Rows[0].counts), baJSON(want))
		}
		if g.Rows[1].counts != (counts{}) {
			t.Fatalf("%s: gmail_gap journey %s, want all null", name("gmail_gap"), baJSON(g.Rows[1].counts))
		}
		// A range before every view: recipients unchanged, no openers.
		g = gapType(start(20), start(10))
		if want := (counts{ip(3), ip(0), ip(4), ip(0)}); !reflect.DeepEqual(g.Rows[0].counts, want) {
			t.Fatalf("%s: gmail_gap early range %s, want %s", name("gmail_gap"), baJSON(g.Rows[0].counts), baJSON(want))
		}
	}

	// GMAIL-GAP-BASE-SPEC I2 -- with app.brand_hold_scope false (the rule dark) the held member is a
	// recipient and an opener again; the three skipped members stay out whatever the switch.
	holdScope("false")
	if got, want := gapType(time.Unix(0, 0).UTC(), time.Now()).Rows[0].counts, (counts{ip(4), ip(2), ip(4), ip(2)}); !reflect.DeepEqual(got, want) {
		t.Fatalf("hold scope off: gmail_gap broadcast counts %s, want %s", baJSON(got), baJSON(want))
	}
	holdScope("true")

	// gap_thresholds = the NEWEST ses document's campaignThresholds.gmailGap, verbatim.
	ses := func(day string, doc string) {
		h.db.MustExec(`INSERT INTO system_health (kind, day, status, doc) VALUES ('ses', $1::DATE, 'ok', $2::JSONB)`, day, doc)
	}
	ses(start(3).Format("2006-01-02"), `{"campaignThresholds": {"gmailGap": {"warn": 0.7, "red": 0.3, "minControl": 50}}}`)
	ses(start(1).Format("2006-01-02"), `{"campaignThresholds": {"hardBounce": {"warn": 0.01, "red": 0.02}, "gmailGap": {"warn": 0.8, "red": 0.4, "minControl": 150}}}`)
	want := json.RawMessage(`{"minControl":150,"red":0.4,"warn":0.8}`)
	if got := compactJSON(t, gapType(start(3), time.Now()).GapThresholds); string(got) != string(want) {
		t.Fatalf("gmail_gap gap_thresholds %s, want %s", got, want)
	}
	// A newer document without gmailGap never nulls it: the newest document CARRYING the key wins.
	ses(start(0).Format("2006-01-02"), `{"campaignThresholds": {"hardBounce": {"warn": 0.01, "red": 0.02}}}`)
	if got := compactJSON(t, gapType(start(3), time.Now()).GapThresholds); string(got) != string(want) {
		t.Fatalf("gmail_gap gap_thresholds %s under a newest doc without gmailGap, want %s", got, want)
	}
	_ = g3 // a recipient with no view
}

// TestCampaignGmailGapHoldPerList is integrations GMAIL-GAP-BASE-SPEC I8 (second attempt): the hold
// rule is read once per LIST (a representative campaign per list), yet with the rule on, two regular
// broadcasts on the same list BOTH drop the sibling-held member, a third broadcast on a second list
// drops its own, and an opt-in campaign on the first list (selected first, so the lowest id) keeps
// exactly the members it has with the rule off -- brand_hold_rows returns nothing for an opt-in
// campaign, and grecip's hold match applies to regular campaigns only.
func TestCampaignGmailGapHoldPerList(t *testing.T) {
	h := newLinkHarness(t)

	listL := h.baList("Hold acme segment", "private", "double")
	listL2 := h.baList("Hold acme second", "private", "single")
	listN := h.baList("Hold acme newsletter", "private", "single")
	h.db.MustExec(`UPDATE lists SET tags = '{brand:acme}' WHERE id = ANY($1)`, pq.Array([]int{listL, listL2, listN}))
	held := func(s int) {
		h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status, meta) VALUES ($1, $2, 'unsubscribed',
			'{"hold": {"reason": "never-engaged", "rule": "r1", "at": "2026-05-01T00:00:00Z"}}'::JSONB)`, s, listN)
	}
	h.baSub("p1@gmail.com", "enabled", map[int]string{listL: "confirmed"})
	hC := h.baSub("hc@gmail.com", "enabled", map[int]string{listL: "confirmed"})
	h.baSub("u1@gmail.com", "enabled", map[int]string{listL: "unconfirmed"})
	hU := h.baSub("hu@gmail.com", "enabled", map[int]string{listL: "unconfirmed"})
	h.baSub("p2@gmail.com", "enabled", map[int]string{listL2: "confirmed"})
	h2 := h.baSub("h2@gmail.com", "enabled", map[int]string{listL2: "confirmed"})
	for _, s := range []int{hC, hU, h2} {
		held(s)
	}

	// The opt-in campaign first (lowest id), then two broadcasts on listL and one on listL2.
	cO := h.baCamp("Hold optin", "finished", 1, listL)
	cB1 := h.baCamp("Hold broadcast 1", "finished", 1, listL)
	cB2 := h.baCamp("Hold broadcast 2", "finished", 1, listL)
	cB3 := h.baCamp("Hold broadcast 3", "finished", 1, listL2)
	h.db.MustExec(`UPDATE campaigns SET type = 'optin' WHERE id = $1`, cO)
	h.db.MustExec(`UPDATE campaigns SET last_subscriber_id = (SELECT MAX(id) FROM subscribers) WHERE id = ANY($1)`, pq.Array([]int{cO, cB1, cB2, cB3}))

	holdScope := func(v string) {
		h.db.MustExec(`INSERT INTO settings (key, value) VALUES ('app.brand_hold_scope', $1::JSONB)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, v)
	}
	t.Cleanup(func() { holdScope("false") })
	read := func() map[int]int {
		t.Helper()
		raw, err := h.app.core.GetCampaignAnalyticsGmailGap([]int{cO, cB1, cB2, cB3}, "2000-01-01", "2100-01-01")
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Rows []struct {
				ID    int `json:"campaign_id"`
				Gmail int `json:"gmail"`
			} `json:"rows"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		got := map[int]int{}
		for _, r := range out.Rows {
			got[r.ID] = r.Gmail
		}
		return got
	}

	holdScope("false")
	off := read()
	if want := map[int]int{cO: 2, cB1: 2, cB2: 2, cB3: 2}; !reflect.DeepEqual(off, want) {
		t.Fatalf("rule off: gmail per campaign %v, want %v (optin %d, broadcasts %d %d %d)", off, want, cO, cB1, cB2, cB3)
	}
	holdScope("true")
	on := read()
	if on[cB1] != 1 || on[cB2] != 1 {
		t.Errorf("rule on: broadcasts on the same list gmail %d / %d, want 1 / 1 (each drops the held member)", on[cB1], on[cB2])
	}
	if on[cB3] != 1 {
		t.Errorf("rule on: broadcast on the second list gmail %d, want 1", on[cB3])
	}
	if on[cO] != off[cO] {
		t.Errorf("rule on: opt-in campaign gmail %d, want %d (its count with the rule off)", on[cO], off[cO])
	}
}

// TestCampaignGmailGapMatchesReference is integrations GMAIL-GAP-SPEED-SPEC I1: for the same selection
// and date range, the live get-campaign-gmail-gap (through the core call both HTTP callers use)
// returns the same JSON, byte for byte, as the released statement kept in
// dev/get-campaign-gmail-gap.reference.sql, over a fixture holding every case the spec lists -- two
// regular broadcasts on one list in different languages and checkpoints (and two sharing one
// audience key at different checkpoints), no language, an opt-in campaign on a double opt-in list,
// two-list campaigns with members on both lists (one list untagged, so a member held on the other
// still qualifies through it), a NULL type, no lists, a deleted list, checkpoint 0, a journey, an id
// that is no campaign; skip rows (NULL and named reasons, a non-member, a member above the checkpoint,
// a skipped member with a proxy view); a member held on a sibling list of the brand with the hold
// rule on and off; blocklisted, disabled and unsubscribed members; views with no subscriber, by a
// non-member, above the checkpoint, outside the date range, of other clients and repeated -- over
// every selection of all ids, each list's ids and each single id, in two date ranges.
func TestCampaignGmailGapMatchesReference(t *testing.T) {
	h := newLinkHarness(t)

	b, err := os.ReadFile(filepath.Join("..", "dev", "get-campaign-gmail-gap.reference.sql"))
	if err != nil {
		t.Fatal(err)
	}
	rq, err := goyesql.ParseBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	ref, ok := rq["get-campaign-gmail-gap"]
	if !ok {
		t.Fatal("the reference file holds no get-campaign-gmail-gap")
	}

	listS := h.baList("Ref acme single", "public", "single")
	listD := h.baList("Ref acme double", "private", "double")
	listN := h.baList("Ref acme newsletter", "private", "single") // the sibling the holds live on
	listX := h.baList("Ref acme doomed", "private", "single")     // deleted after its campaign is made
	listO := h.baList("Ref untagged", "private", "single")        // no brand: brand_hold_rows returns nothing for it
	h.db.MustExec(`UPDATE lists SET tags = '{brand:acme}' WHERE id = ANY($1)`, pq.Array([]int{listS, listD, listN, listX}))

	sub := func(email, status, lang string, lists map[int]string) int {
		id := h.baSub(email, status, lists)
		if lang != "" {
			h.db.MustExec(`UPDATE subscribers SET attribs = JSONB_BUILD_OBJECT('lang', $2::TEXT) WHERE id = $1`, id, lang)
		}
		return id
	}
	hold := func(s int) {
		h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status, meta) VALUES ($1, $2, 'unsubscribed',
			'{"hold": {"reason": "never-engaged", "rule": "r1", "at": "2026-05-01T00:00:00Z"}}'::JSONB)`, s, listN)
	}
	c, u := "confirmed", "unconfirmed"
	gA := sub("a@gmail.com", "enabled", "", map[int]string{listS: c, listD: c}) // on both lists
	sub("b@googlemail.com", "enabled", "fr", map[int]string{listS: c})
	gC := sub("C@GMAIL.COM", "disabled", "EN-us", map[int]string{listS: c}) // disabled is not blocklisted
	gUnsub := sub("unsub@gmail.com", "enabled", "", map[int]string{listS: "unsubscribed", listD: "unsubscribed"})
	sub("block@gmail.com", "blocklisted", "", map[int]string{listS: c, listD: c})
	gUnconfD := sub("unconf@gmail.com", "enabled", "", map[int]string{listD: u})
	gHeld := sub("held@gmail.com", "enabled", "", map[int]string{listS: c, listD: c})
	gHeldO := sub("heldo@gmail.com", "enabled", "", map[int]string{listS: c, listO: c}) // held on S, qualifies through O
	hold(gHeld)
	hold(gHeldO)
	yA := sub("y@yahoo.com", "enabled", "", map[int]string{listS: c})
	sub("y@aol.co.uk", "enabled", "es", map[int]string{listS: c, listD: u})
	sub("y@ymail.com", "enabled", "en", map[int]string{listD: c, listO: c})
	yHeldU := sub("y@rocketmail.com", "enabled", "", map[int]string{listD: u}) // held, on an opt-in campaign's list
	hold(yHeldU)
	sub("o@example.com", "enabled", "", map[int]string{listS: c})
	nonMember := sub("nm@gmail.com", "enabled", "", nil)
	gSkipNull := sub("skipnull@gmail.com", "enabled", "", map[int]string{listS: c})
	ySkipLook := sub("skiplook@yahoo.com", "enabled", "", map[int]string{listS: c})
	gSkipView := sub("skipview@gmail.com", "enabled", "", map[int]string{listS: c, listD: c})
	// A spread of members across providers, languages, statuses and lists, so the keys interact.
	provs := []string{"gmail.com", "googlemail.com", "yahoo.com", "aol.com", "ymail.com", "rocketmail.com", "outlook.com", "gmail.co.uk"}
	langs := []string{"", "en", "fr", "EN-us", "es", "de"}
	stats := []string{c, c, u, "unsubscribed"}
	for i := 0; i < 48; i++ {
		lists := map[int]string{}
		if i%2 == 0 {
			lists[listS] = stats[(i/2)%4]
		}
		if i%3 == 0 {
			lists[listD] = stats[(i/3)%4]
		}
		if i%5 == 1 {
			lists[listO] = stats[(i/5)%4]
		}
		st := "enabled"
		if i%11 == 7 {
			st = "blocklisted"
		} else if i%13 == 4 {
			st = "disabled"
		}
		s := sub(fmt.Sprintf("m%d@%s", i, provs[i%len(provs)]), st, langs[(i/2)%len(langs)], lists)
		if i%7 == 3 {
			hold(s)
		}
	}
	mid := gSkipView + 48 // the last of the spread (ids are sequential)
	gLate := sub("late@gmail.com", "enabled", "", map[int]string{listS: c})
	yLate := sub("late@yahoo.com", "enabled", "", map[int]string{listS: c})
	top := yLate
	if gLate != mid+1 {
		t.Fatalf("subscriber ids not sequential (late %d, spread ends %d)", gLate, mid)
	}

	camp := func(name string, lang string, checkpoint int, lists ...int) int {
		id := h.baCamp(name, "finished", 1, lists...)
		h.db.MustExec(`UPDATE campaigns SET last_subscriber_id = $2,
			attribs = CASE WHEN $3 = '' THEN '{}'::JSONB ELSE JSONB_BUILD_OBJECT('lang', $3::TEXT) END WHERE id = $1`, id, checkpoint, lang)
		return id
	}
	cA1 := camp("S en early", "en", mid, listS) // same key as cA3, lower checkpoint
	cA2 := camp("S fr", "fr", top-1, listS)
	cA3 := camp("S en", "en", top, listS)
	cES := camp("S es", "es", top, listS)
	cNoLang := camp("S no lang", "", top, listS)
	cOpt := camp("D optin", "", top, listD)
	h.db.MustExec(`UPDATE campaigns SET type = 'optin' WHERE id = $1`, cOpt)
	cDreg := camp("D en", "en", top, listD)
	cSD := camp("S+D en", "en", top, listS, listD)
	cSO := camp("S+O", "", top, listS, listO)
	cO := camp("O only", "", top, listO)
	cNull := camp("S en NULL type", "en", top, listS)
	h.db.MustExec(`UPDATE campaigns SET type = NULL WHERE id = $1`, cNull)
	cNoLists := camp("No lists", "en", top)
	cZero := camp("Checkpoint 0", "en", 0, listS)
	cDel := camp("S + deleted", "en", top, listS, listX)
	h.db.MustExec(`DELETE FROM lists WHERE id = $1`, listX) // campaign_lists.list_id -> NULL
	cJ := camp("Journey", "en", top, listS)
	h.db.MustExec(`UPDATE campaigns SET evergreen = TRUE, status = 'running' WHERE id = $1`, cJ)
	unknown := top + 100000
	camps := []int{cA1, cA2, cA3, cES, cNoLang, cOpt, cDreg, cSD, cSO, cO, cNull, cNoLists, cZero, cDel, cJ}

	skip := func(cid, s int, reason any) {
		h.db.MustExec(`INSERT INTO campaign_smart_skips (campaign_id, subscriber_id, journey_campaign_id, journey_sent_at, reason)
			VALUES ($1, $2, $3, NOW(), $4)`, cid, s, cJ, reason)
	}
	skip(cA1, gSkipNull, nil)
	skip(cA1, ySkipLook, "lookback")
	skip(cA1, gSkipView, "audience")
	skip(cA1, gLate, nil)           // a member above the checkpoint
	skip(cA1, nonMember, nil)       // not a member
	skip(cA1, top+5000, "lookback") // no such subscriber
	skip(cA3, gSkipView, nil)
	skip(cA3, gA, "lookback")
	skip(cSD, gA, nil) // a member on both lists
	skip(cSO, gHeldO, nil)
	skip(cNoLang, yA, nil)
	skip(cNull, gC, nil)
	skip(cZero, gA, nil)
	skip(cOpt, gUnconfD, nil)
	skip(cDel, gSkipNull, "audience")

	// Views: most (campaign, subscriber) pairs, a mix of clients and days, some repeated; views with
	// no subscriber; explicit ones by a skipped member, an unsubscribed member, a non-member and
	// members above a checkpoint.
	h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id, client, created_at)
		SELECT c.id, s.id, (ARRAY['gmail-proxy', 'yahoo', 'gmail-proxy', 'apple-proxy', NULL, 'yahoo', 'outlook'])[1 + (s.id * 7 + c.id) % 7],
			NOW() - (((s.id + c.id) % 10) || ' days')::INTERVAL
		FROM campaigns c, subscribers s WHERE (s.id + c.id) % 4 != 0`)
	h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id, client, created_at)
		SELECT c.id, s.id, (ARRAY['gmail-proxy', 'yahoo', 'browser-windows'])[1 + (s.id + c.id) % 3],
			NOW() - (((s.id * 3 + c.id) % 9) || ' days')::INTERVAL
		FROM campaigns c, subscribers s WHERE (s.id * 5 + c.id) % 3 = 0`)
	h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id, client, created_at)
		SELECT c.id, NULL, cl, NOW() - INTERVAL '3 days' FROM campaigns c, UNNEST(ARRAY['gmail-proxy', 'yahoo']) cl`)
	for _, cid := range camps {
		for _, s := range []int{gSkipView, gSkipNull, gUnsub, nonMember, gLate, yLate, gHeld, gHeldO, yHeldU} {
			h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id, client, created_at) VALUES ($1, $2, 'gmail-proxy', NOW() - INTERVAL '3 days'),
				($1, $2, 'yahoo', NOW() - INTERVAL '3 days')`, cid, s)
		}
	}

	holdScope := func(v string) {
		h.db.MustExec(`INSERT INTO settings (key, value) VALUES ('app.brand_hold_scope', $1::JSONB)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, v)
	}
	t.Cleanup(func() { holdScope("false") })
	h.db.MustExec(`INSERT INTO system_health (kind, day, status, doc) VALUES ('ses', CURRENT_DATE, 'ok',
		'{"campaignThresholds": {"gmailGap": {"warn": 0.8, "red": 0.4, "minControl": 150}}}'::JSONB)`)

	var nowS string
	if err := h.db.Get(&nowS, `SELECT TO_CHAR(NOW() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')`); err != nil {
		t.Fatal(err)
	}
	now, err := time.Parse(time.RFC3339, nowS)
	if err != nil {
		t.Fatal(err)
	}
	ranges := [][2]string{
		{"1970-01-01T00:00:00Z", "2100-01-01T00:00:00Z"},
		{now.Add(-5 * 24 * time.Hour).Format(time.RFC3339), now.Add(-2 * 24 * time.Hour).Format(time.RFC3339)},
	}
	sels := map[string][]int{
		"all":                         append(append([]int{}, camps...), unknown),
		"list S":                      {cA1, cA2, cA3, cES, cNoLang, cSD, cSO, cNull, cZero, cDel, cJ},
		"list D":                      {cOpt, cDreg, cSD},
		"list O":                      {cSO, cO},
		"regular keys of S, reversed": {cDel, cA3, cNoLang, cA2, cA1},
	}
	for _, id := range append(append([]int{}, camps...), unknown) {
		sels[fmt.Sprintf("campaign %d", id)] = []int{id}
	}

	compare := func(scope string) map[string]string {
		t.Helper()
		got := map[string]string{}
		for name, ids := range sels {
			for ri, r := range ranges {
				live, err := h.app.core.GetCampaignAnalyticsGmailGap(ids, r[0], r[1])
				if err != nil {
					t.Fatalf("hold %s, %s, range %d: live: %v", scope, name, ri, err)
				}
				var want string
				if err := h.db.Get(&want, ref.Query, pq.Array(ids), r[0], r[1]); err != nil {
					t.Fatalf("hold %s, %s, range %d: reference: %v", scope, name, ri, err)
				}
				if string(live) != want {
					t.Errorf("hold %s, %s, range %d:\n live      %s\n reference %s", scope, name, ri, live, want)
				}
				got[fmt.Sprintf("%s/%d", name, ri)] = string(live)
			}
		}
		return got
	}
	holdScope("true")
	on := compare("on")
	holdScope("false")
	off := compare("off")

	// The fixture is not vacuous: every count is non-zero somewhere, the hold rule moves a count,
	// and the narrow range moves an opener count.
	type row struct {
		Gmail      *int `json:"gmail"`
		GmailProxy *int `json:"gmail_proxy"`
		Yahoo      *int `json:"yahoo"`
		YahooProxy *int `json:"yahoo_proxy"`
	}
	var parsed struct {
		Rows []row `json:"rows"`
	}
	if err := json.Unmarshal([]byte(on["all/0"]), &parsed); err != nil {
		t.Fatal(err)
	}
	var sum [4]int
	for _, r := range parsed.Rows {
		for i, p := range []*int{r.Gmail, r.GmailProxy, r.Yahoo, r.YahooProxy} {
			if p != nil {
				sum[i] += *p
			}
		}
	}
	if len(parsed.Rows) != len(camps) || sum[0] == 0 || sum[1] == 0 || sum[2] == 0 || sum[3] == 0 {
		t.Errorf("vacuous fixture: %d rows, sums %v (want %d rows, every sum > 0)", len(parsed.Rows), sum, len(camps))
	}
	if on["all/0"] == off["all/0"] {
		t.Error("vacuous fixture: the hold rule moves no count")
	}
	if on["all/0"] == on["all/1"] {
		t.Error("vacuous fixture: the narrow range moves no opener count")
	}
}

// TestCampaignsIDFilterDB is integrations MATRIX-POLISH-SPEC I4: GET /api/campaigns?id=... lists only
// those ids, ANDed with the permission scope and every other filter -- a list-scoped user cannot
// reach a foreign id through it, and no id is today's result.
func TestCampaignsIDFilterDB(t *testing.T) {
	h := newLinkHarness(t)
	h.app.pg = paginator.New(paginator.Opt{DefaultPerPage: 20, MaxPerPage: 50, NumPageNums: 10,
		PageParam: "page", PerPageParam: "per_page", AllowAll: true})

	listA := h.baList("Alpha", "public", "single")
	listB := h.baList("Bravo", "public", "single")
	campA := h.baCamp("On A", "finished", 1, listA)
	campA2 := h.baCamp("Also on A", "draft", 0, listA)
	campB := h.baCamp("On B", "finished", 1, listB)

	list := func(u auth.User, q url.Values) []int {
		t.Helper()
		code, body := baCall(t, u, "/api/campaigns?"+q.Encode(), h.app.GetCampaigns)
		if code != http.StatusOK {
			t.Fatalf("campaigns %v: %d %s", q, code, body)
		}
		var resp struct {
			Data struct {
				Results []struct {
					ID int `json:"id"`
				} `json:"results"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatalf("campaigns %v: %s: %v", q, body, err)
		}
		out := []int{}
		for _, r := range resp.Data.Results {
			out = append(out, r.ID)
		}
		sort.Ints(out)
		return out
	}
	ints := func(v ...int) []int { sort.Ints(v); return v }
	idq := func(ids ...int) url.Values {
		q := url.Values{"no_body": {"true"}}
		for _, id := range ids {
			q.Add("id", fmt.Sprint(id))
		}
		return q
	}

	admin := baUser([]string{auth.PermCampaignsGetAll, auth.PermListGetAll})
	alpha := baUser([]string{auth.PermCampaignsGet}, listA) // permittedLists = [A]

	cases := []struct {
		name string
		u    auth.User
		q    url.Values
		want []int
	}{
		{"list-scoped user, foreign id -> empty", alpha, idq(campB), []int{}},
		{"list-scoped user, own id -> it", alpha, idq(campA), ints(campA)},
		{"list-scoped user, both -> only the permitted one", alpha, idq(campA, campB), ints(campA)},
		{"list-scoped user, no id -> today's result", alpha, idq(), ints(campA, campA2)},
		{"admin, two ids -> exactly those", admin, idq(campA, campB), ints(campA, campB)},
		{"admin, no id -> today's result", admin, idq(), ints(campA, campA2, campB)},
		{"admin, id ANDed with status", admin, func() url.Values { q := idq(campA, campA2); q.Add("status", "draft"); return q }(), ints(campA2)},
		{"admin, id ANDed with list_id", admin, func() url.Values { q := idq(campA, campB); q.Add("list_id", fmt.Sprint(listB)); return q }(), ints(campB)},
	}
	for _, tc := range cases {
		if got := list(tc.u, tc.q); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: ids %v, want %v", tc.name, got, tc.want)
		}
	}

	if code, _ := baCall(t, admin, "/api/campaigns?id=x", h.app.GetCampaigns); code != http.StatusBadRequest {
		t.Fatalf("id=x: %d, want 400", code)
	}
}

// compactJSON is the raw JSON compacted (nil for a JSON null), so stored objects compare byte-wise.
func compactJSON(t *testing.T, b json.RawMessage) json.RawMessage {
	t.Helper()
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
