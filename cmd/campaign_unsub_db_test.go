package main

// Fork (campaign unsubscribes) -- integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC invariants I1-I5,
// I8a and I9 against a real database, through the REAL handlers and statements: the public
// unsubscribe (SubscriptionPrefs -> unsubscribe-by-campaign + record-campaign-unsubscribe), the admin
// brand route (BrandUnsubscribeSubscribers -> unsubscribe-brand + record-brand-unsubscribes), the click
// redirect (LinkRedirect -> resolveLinkDestination) and get-campaign-matrix. Shares newBrandFixture /
// newLinkHarness (LISTMONK_TEST_PG opt-in; see link_redirect_db_test.go).

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/knadh/listmonk/internal/linkresolve"
	"github.com/labstack/echo/v4"
)

// publicUnsub drives SubscriptionPrefs as the footer page's form (form == "") or the RFC 8058 one-click
// client (form == "List-Unsubscribe=One-Click") posts it, and returns the HTTP code and the rendered
// template name.
func (f *brandFixture) publicUnsub(campUUID, subUUID, form string) (int, string) {
	e := echo.New()
	rend := &capturingRenderer{}
	e.Renderer = rend
	req := httptest.NewRequest(http.MethodPost, "/subscription/"+campUUID+"/"+subUUID, strings.NewReader(form))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.SetParamNames("campUUID", "subUUID")
	c.SetParamValues(campUUID, subUUID)
	if err := f.app.SubscriptionPrefs(c); err != nil {
		f.t.Fatalf("SubscriptionPrefs: %v", err)
	}
	return rec.Code, rend.name
}

const oneClickForm = "List-Unsubscribe=One-Click"

// campID is a campaign's id by UUID.
func (f *brandFixture) campID(uu string) int {
	var id int
	if err := f.db.Get(&id, `SELECT id FROM campaigns WHERE uuid = $1`, uu); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// unsubRows is campaign_unsubscribes as "<campaign id>/<subscriber id>/<route>", ordered.
func (f *brandFixture) unsubRows() []string {
	var out []string
	if err := f.db.Select(&out, `SELECT campaign_id || '/' || subscriber_id || '/' || route FROM campaign_unsubscribes
		ORDER BY campaign_id, subscriber_id`); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func wantRows(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("campaign_unsubscribes = %v, want %v", got, want)
	}
}

// I1 -- a footer POST that changes rows records one footer row; a one-click POST records one_click.
func TestCampaignUnsub_FooterAndOneClick(t *testing.T) {
	f := newBrandFixture(t)
	camp := f.camp("acme broadcast", f.news)
	cid := f.campID(camp)
	a, ua := f.sub("footer@x", f.news, f.step)
	b, ub := f.sub("oneclick@x", f.news)

	if code, name := f.publicUnsub(camp, ua, ""); code != http.StatusOK || name != "unsubscribed" {
		t.Fatalf("footer: %d %q", code, name)
	}
	if code, name := f.publicUnsub(camp, ub, oneClickForm); code != http.StatusOK || name != "unsubscribed" {
		t.Fatalf("one-click: %d %q", code, name)
	}
	wantRows(t, f.unsubRows(), itoa(cid)+"/"+itoa(a)+"/footer", itoa(cid)+"/"+itoa(b)+"/one_click")
	if f.statusOf(a, f.news) != "unsubscribed" || f.statusOf(b, f.news) != "unsubscribed" {
		t.Fatal("the unsubscribes themselves did not happen")
	}
}

// I2 -- a repeat (no-op) unsubscribe records nothing; a second route on the same campaign keeps the
// first row (footer, then one-click, then preferences after a re-subscribe each time).
func TestCampaignUnsub_RepeatAndFirstRouteWins(t *testing.T) {
	f := newBrandFixture(t)
	camp := f.camp("acme broadcast", f.news)
	cid := f.campID(camp)
	a, ua := f.sub("repeat@x", f.news)

	f.publicUnsub(camp, ua, "")
	var at1 string
	f.db.Get(&at1, `SELECT created_at::TEXT FROM campaign_unsubscribes`)
	// A repeat click and a scanner re-POST: nothing changes, nothing more is recorded.
	f.publicUnsub(camp, ua, "")
	f.publicUnsub(camp, ua, oneClickForm)
	wantRows(t, f.unsubRows(), itoa(cid)+"/"+itoa(a)+"/footer")
	var at2 string
	f.db.Get(&at2, `SELECT created_at::TEXT FROM campaign_unsubscribes`)
	if at1 != at2 {
		t.Fatalf("the first row was rewritten: %s -> %s", at1, at2)
	}

	// Re-subscribed, then a one-click on the same campaign: the rows change, the first route stays.
	f.setStatus(a, f.news, "confirmed", "{}")
	f.publicUnsub(camp, ua, oneClickForm)
	if f.statusOf(a, f.news) != "unsubscribed" {
		t.Fatal("one-click did not unsubscribe")
	}
	wantRows(t, f.unsubRows(), itoa(cid)+"/"+itoa(a)+"/footer")

	// And a Preferences unsubscribe naming the same campaign.
	f.setStatus(a, f.news, "confirmed", "{}")
	if code, body := f.brandUnsub(`{"ids":[` + itoa(a) + `],"brand":"acme","campaign_uuid":"` + camp + `"}`); code != http.StatusOK {
		t.Fatalf("brand-unsubscribe: %d %s", code, body)
	}
	wantRows(t, f.unsubRows(), itoa(cid)+"/"+itoa(a)+"/footer")
}

// I3 -- a dummy or unknown campaign UUID records nothing and the unsubscribe still succeeds. The
// blocklist branch is the one that changes rows for an unknown campaign (it acts on every list).
func TestCampaignUnsub_DummyOrUnknownCampaign(t *testing.T) {
	f := newBrandFixture(t)
	f.app.cfg.Privacy.AllowBlocklist = true
	defer func() { f.app.cfg.Privacy.AllowBlocklist = false }()

	for i, camp := range []string{dummyUUID, "11111111-2222-4333-8444-555555555555"} {
		id, uu := f.sub("unknown"+itoa(i)+"@x", f.news, f.step)
		if code, name := f.publicUnsub(camp, uu, "blocklist=true"); code != http.StatusOK || name != "unsubscribed" {
			t.Fatalf("%s: %d %q", camp, code, name)
		}
		if f.statusOf(id, f.news) != "unsubscribed" {
			t.Fatalf("%s: the blocklist unsubscribe did not change the rows", camp)
		}
		// The footer form on the same unknown campaign: renders, records nothing.
		_, uu2 := f.sub("unknownb"+itoa(i)+"@x", f.news)
		if code, name := f.publicUnsub(camp, uu2, ""); code != http.StatusOK || name != "unsubscribed" {
			t.Fatalf("%s footer: %d %q", camp, code, name)
		}
	}
	wantRows(t, f.unsubRows())
}

// I4 -- a failing insert never fails the unsubscribe, on the public route and on brand-unsubscribe.
// The table is RENAMED to force the error (never a lock, which would hang the request).
func TestCampaignUnsub_FailingInsertNeverFailsTheUnsubscribe(t *testing.T) {
	f := newBrandFixture(t)
	camp := f.camp("acme broadcast", f.news)
	a, ua := f.sub("fail-public@x", f.news)
	b, _ := f.sub("fail-prefs@x", f.news)

	f.db.MustExec(`ALTER TABLE campaign_unsubscribes RENAME TO campaign_unsubscribes_off`)
	defer f.db.MustExec(`ALTER TABLE campaign_unsubscribes_off RENAME TO campaign_unsubscribes`)

	if code, name := f.publicUnsub(camp, ua, oneClickForm); code != http.StatusOK || name != "unsubscribed" {
		t.Fatalf("public route with a failing record: %d %q", code, name)
	}
	if f.statusOf(a, f.news) != "unsubscribed" {
		t.Fatal("public unsubscribe did not land")
	}
	if code, body := f.brandUnsub(`{"ids":[` + itoa(b) + `],"brand":"acme","campaign_uuid":"` + camp + `"}`); code != http.StatusOK || !strings.Contains(body, "true") {
		t.Fatalf("brand-unsubscribe with a failing record: %d %s", code, body)
	}
	if f.statusOf(b, f.news) != "unsubscribed" {
		t.Fatal("brand unsubscribe did not land")
	}
	var n int
	f.db.Get(&n, `SELECT COUNT(*) FROM campaign_unsubscribes_off`)
	if n != 0 {
		t.Fatalf("%d rows written while the insert was failing", n)
	}
}

// I5 -- brand-unsubscribe with a campaign_uuid of the same brand records preferences per changed
// subscriber (a two-id call where only one changes records one row); another brand's campaign, an
// unknown or non-UUID value and an absent field record nothing, and every call succeeds.
func TestCampaignUnsub_Preferences(t *testing.T) {
	f := newBrandFixture(t)
	acme := f.camp("acme broadcast", f.news)
	zeta := f.camp("zeta broadcast", f.zeta)
	cid := f.campID(acme)

	changes, _ := f.sub("prefs-changes@x", f.news, f.step)
	already, _ := f.sub("prefs-already@x", f.news, f.step)
	f.setStatus(already, f.news, "unsubscribed", "{}")
	f.setStatus(already, f.step, "unsubscribed", "{}")

	if code, body := f.brandUnsub(`{"ids":[` + itoa(changes) + `,` + itoa(already) + `],"brand":"acme","campaign_uuid":"` + acme + `"}`); code != http.StatusOK {
		t.Fatalf("two-id call: %d %s", code, body)
	}
	wantRows(t, f.unsubRows(), itoa(cid)+"/"+itoa(changes)+"/preferences")

	for _, tc := range []struct{ name, field string }{
		{"other brand", `,"campaign_uuid":"` + zeta + `"`},
		{"unknown", `,"campaign_uuid":"11111111-2222-4333-8444-555555555555"`},
		{"non-uuid", `,"campaign_uuid":"not-a-uuid'); DROP TABLE campaigns; --"`},
		{"absent", ``},
	} {
		id, _ := f.sub("prefs-"+strings.ReplaceAll(tc.name, " ", "-")+"@x", f.news)
		if code, body := f.brandUnsub(`{"ids":[` + itoa(id) + `],"brand":"acme"` + tc.field + `}`); code != http.StatusOK {
			t.Fatalf("%s: %d %s", tc.name, code, body)
		}
		if f.statusOf(id, f.news) != "unsubscribed" {
			t.Fatalf("%s: the unsubscribe did not land", tc.name)
		}
	}
	wantRows(t, f.unsubRows(), itoa(cid)+"/"+itoa(changes)+"/preferences")
}

// I8a -- the click redirect sets c=<campaign uuid> on a Manage Preferences destination (static and
// dynamic link; the existing query kept; an existing c overwritten) and leaves every other host --
// the brand-site fallback included -- untouched.
func TestCampaignUnsub_ClickRedirectAddsCampaign(t *testing.T) {
	h := newLinkHarness(t)
	db := h.db
	var list int
	db.Get(&list, `INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), 'Acme', 'public', 'single', '{brand:acme,"from:Acme <hello@acme.test>"}') RETURNING id`)
	mp := "https://" + linkresolve.ManagePrefsHost + "/?email=w%40x&uuid=abc"
	var withUUID, withoutUUID string
	db.Get(&withUUID, `INSERT INTO subscribers (uuid, email, name, attribs) VALUES (gen_random_uuid(), 'w@x', 'W', JSONB_BUILD_OBJECT('mp', $1::TEXT)) RETURNING uuid`, mp)
	db.Get(&withoutUUID, `INSERT INTO subscribers (uuid, email, name, attribs) VALUES (gen_random_uuid(), 'wo@x', 'W', '{}') RETURNING uuid`)
	var campUUID string
	var campID int
	db.QueryRow(`INSERT INTO campaigns (uuid, name, subject, from_email, body, messenger, template_id) VALUES (gen_random_uuid(), 'Acme', 's', 'f@x', 'b', 'email', (SELECT id FROM templates LIMIT 1)) RETURNING id, uuid`).Scan(&campID, &campUUID)
	db.MustExec(`INSERT INTO campaign_lists (campaign_id, list_id, list_name) VALUES ($1, $2, 'Acme')`, campID, list)

	link := func(u string) string {
		var uu string
		if err := db.Get(&uu, `INSERT INTO links (uuid, url) VALUES (gen_random_uuid(), $1) RETURNING uuid`, u); err != nil {
			t.Fatal(err)
		}
		return uu
	}
	static := link(mp)
	staleC := link("https://" + linkresolve.ManagePrefsHost + "/?c=stale&uuid=abc")
	dynamic := link(`{{ or .Subscriber.Attribs.mp "" }}`)
	other := link("https://instagram.com/acme?x=1")

	isMP := func(name, loc string) url.Values {
		t.Helper()
		u, err := url.Parse(loc)
		if err != nil || u.Hostname() != linkresolve.ManagePrefsHost {
			t.Fatalf("%s: not a Manage Preferences location: %q", name, loc)
		}
		q := u.Query()
		if cs := q["c"]; len(cs) != 1 || cs[0] != campUUID {
			t.Fatalf("%s: c = %v in %q, want exactly [%s]", name, cs, loc, campUUID)
		}
		return q
	}

	code, loc, _ := h.redirect(campUUID, withUUID, static)
	if code != http.StatusTemporaryRedirect {
		t.Fatalf("static: code %d", code)
	}
	if q := isMP("static", loc); q.Get("email") != "w@x" || q.Get("uuid") != "abc" {
		t.Fatalf("static: existing query lost: %q", loc)
	}
	if q := isMP("existing c", func() string { _, l, _ := h.redirect(campUUID, withUUID, staleC); return l }()); q.Get("uuid") != "abc" {
		t.Fatal("existing c: query lost")
	}
	_, loc, _ = h.redirect(campUUID, withUUID, dynamic)
	if q := isMP("dynamic", loc); q.Get("uuid") != "abc" {
		t.Fatalf("dynamic: existing query lost: %q", loc)
	}

	// The brand-site fallback (the subscriber has no mp) and another host: untouched.
	_, loc, _ = h.redirect(campUUID, withoutUUID, dynamic)
	if u, _ := url.Parse(loc); u == nil || u.Hostname() == linkresolve.ManagePrefsHost || u.Query().Has("c") {
		t.Fatalf("fallback carries c or the page host: %q", loc)
	}
	_, loc, _ = h.redirect(campUUID, withUUID, other)
	if loc != "https://instagram.com/acme?x=1" {
		t.Fatalf("other host changed: %q", loc)
	}
	// A preview / archive hit (the dummy campaign UUID) adds nothing.
	_, loc, _ = h.redirect(dummyUUID, withUUID, static)
	if strings.Contains(loc, "c=") {
		t.Fatalf("dummy campaign added c: %q", loc)
	}
}

// I9 -- the matrix unsub_* counts equal the table's rows in [lo, t1) per route: a broadcast counts
// everything recorded before t1, a journey only from the window start.
func TestCampaignUnsub_MatrixCounts(t *testing.T) {
	f := newBrandFixture(t)
	bc := f.campID(f.camp("acme broadcast", f.news))
	jr := f.campID(f.camp("acme journey", f.step))
	f.db.MustExec(`UPDATE campaigns SET started_at = NOW() - INTERVAL '1 day', sent = 10, status = 'finished' WHERE id = $1`, bc)
	f.db.MustExec(`UPDATE campaigns SET started_at = NOW() - INTERVAL '90 days', evergreen = TRUE, status = 'running' WHERE id = $1`, jr)
	f.db.MustExec(`INSERT INTO campaign_send_hours (campaign_id, hour, n) VALUES ($1, DATE_TRUNC('hour', NOW() - INTERVAL '1 day'), 5)`, jr)

	ins := func(camp, sub int, route, ago string) {
		f.db.MustExec(`INSERT INTO campaign_unsubscribes (campaign_id, subscriber_id, route, created_at) VALUES ($1, $2, $3, NOW() - $4::INTERVAL)`, camp, sub, route, ago)
	}
	ins(bc, 1, "footer", "1 hour")
	ins(bc, 2, "footer", "70 days") // a broadcast's lo is -infinity
	ins(bc, 3, "one_click", "2 hours")
	ins(bc, 4, "preferences", "3 hours")
	ins(bc, 5, "footer", "-3 days") // after t1: never counted
	ins(jr, 1, "footer", "1 hour")
	ins(jr, 2, "preferences", "70 days") // before the window start: a journey does not count it
	ins(jr, 3, "one_click", "2 days")
	// MATRIX-EXPORT-UNSUB-SPEC D18: an inferred row counts in Total and its own route, by its created_at.
	ins(bc, 6, "inferred", "5 days")
	ins(jr, 4, "inferred", "3 days")
	ins(jr, 5, "inferred", "70 days") // before the journey's window start: not counted

	raw, err := f.app.core.GetCampaignMatrix(true, nil, false, nil, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var mx struct {
		Rows []struct {
			ID       int  `json:"id"`
			Total    *int `json:"unsub_total"`
			Footer   *int `json:"unsub_footer"`
			One      *int `json:"unsub_one_click"`
			Prefs    *int `json:"unsub_preferences"`
			Inferred *int `json:"unsub_inferred"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(raw, &mx); err != nil {
		t.Fatal(err)
	}
	want := map[int][5]int{bc: {5, 2, 1, 1, 1}, jr: {3, 1, 1, 0, 1}}
	seen := 0
	for _, r := range mx.Rows {
		w, ok := want[r.ID]
		if !ok {
			continue
		}
		seen++
		if r.Total == nil || r.Footer == nil || r.One == nil || r.Prefs == nil || r.Inferred == nil {
			t.Fatalf("row %d carries a null: %+v", r.ID, r)
		}
		if got := [5]int{*r.Total, *r.Footer, *r.One, *r.Prefs, *r.Inferred}; got != w {
			t.Fatalf("row %d unsub = %v, want %v", r.ID, got, w)
		}
	}
	if seen != 2 {
		t.Fatalf("matrix rows seen %d, want 2: %s", seen, raw)
	}
}
