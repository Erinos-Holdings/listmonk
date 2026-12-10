package main

// Fork (utm_campaign frozen at first send) -- integrations listmonk/CAMPAIGN-GROUP-RENAME-SPEC F1-F3,
// F5 and F7 against a real database (newLinkHarness, LISTMONK_TEST_PG opt-in; a plain `go test`
// skips them):
//
//	F1 the first claim (store.NextCampaigns) freezes a started campaign's standard value (source
//	   send); a later claim after a rename keeps it; an automation and a scheduled campaign are
//	   frozen at their claim (a rename while scheduled is followed); all with app.utm_enable false;
//	F2 an unresolved brand writes no row, and while the cached mapping entry is fresh and unmapped
//	   the hook does not resolve again; once the entry expires and the brand resolves, the next
//	   claim freezes;
//	F3 the hook is inert to the send -- with campaign_utm renamed away, NextCampaigns returns the
//	   same campaigns and no error, and the failure is logged;
//	F5 PUT /api/campaigns/:id/utm-campaign (route, permissions, both forms, every refusal);
//	F7 utm_campaign rides on the campaign row of the single get, the list and the grouped list.
//
// Fixture names are acme.test / example.test only.

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/linkresolve"
	"github.com/knadh/paginator"
)

const acmeTags = `{brand:acme,"from:Acme <hello@acme.test>"}`

type utmRow struct {
	Value  string `db:"utm_campaign"`
	Source string `db:"source"`
}

// utmRowOf reads a campaign's campaign_utm row, ok false when none.
func utmRowOf(t *testing.T, h *linkHarness, id int) (utmRow, bool) {
	t.Helper()
	var rows []utmRow
	if err := h.db.Select(&rows, `SELECT utm_campaign, source FROM campaign_utm WHERE campaign_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		return utmRow{}, false
	}
	return rows[0], true
}

// utmFixture is a list (tagged as given), one confirmed subscriber on it, and a helper for campaigns.
type utmFixture struct {
	h    *linkHarness
	list int
}

func newUTMFixture(t *testing.T, h *linkHarness, tags string) utmFixture {
	t.Helper()
	var list, sub int
	if err := h.db.Get(&list, `INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), 'L', 'public', 'single', $1) RETURNING id`, tags); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Get(&sub, `INSERT INTO subscribers (uuid, email, name) VALUES (gen_random_uuid(), 's'||$1::TEXT||'@example.test', 'S') RETURNING id`, list); err != nil {
		t.Fatal(err)
	}
	h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status) VALUES ($1, $2, 'confirmed')`, sub, list)
	return utmFixture{h: h, list: list}
}

// campaign inserts a campaign on the fixture's list with the given status, evergreen flag and lang.
func (f utmFixture) campaign(t *testing.T, name, status string, evergreen bool) int {
	t.Helper()
	var id int
	if err := f.h.db.Get(&id, `INSERT INTO campaigns (uuid, name, subject, from_email, body, messenger, template_id, status, evergreen, attribs)
		VALUES (gen_random_uuid(), $1, 's', 'Acme <hello@acme.test>', 'b', 'email', (SELECT id FROM templates WHERE type = 'campaign' LIMIT 1), $2, $3, '{"lang": "en"}')
		RETURNING id`, name, status, evergreen); err != nil {
		t.Fatal(err)
	}
	f.h.db.MustExec(`INSERT INTO campaign_lists (campaign_id, list_id, list_name) VALUES ($1, $2, 'L')`, id, f.list)
	return id
}

func claimedIDs(t *testing.T, st *store) []int {
	t.Helper()
	out, err := st.NextCampaigns([]int64{}, []int64{})
	if err != nil {
		t.Fatalf("NextCampaigns: %v", err)
	}
	st.snapshots.Wait()
	ids := make([]int, 0, len(out))
	for _, c := range out {
		ids = append(ids, c.ID)
	}
	return ids
}

// utmEnableOff sets app.utm_enable false for the test (F1: the freeze ignores the setting).
func utmEnableOff(t *testing.T) {
	ko.Set("app.utm_enable", false)
	t.Cleanup(func() { ko.Set("app.utm_enable", true) })
}

// F1.
func TestUTMFrozenAtFirstClaim(t *testing.T) {
	h := newLinkHarness(t)
	utmEnableOff(t)
	f := newUTMFixture(t, h, acmeTags)
	var buf bytes.Buffer
	st := newManagerStore(h.q, h.app.core, nil, h.db, log.New(&buf, "", 0), h.app.linkFallbacks)

	// A broadcast started directly.
	bc := f.campaign(t, "12-24-26 Holiday Drop", "running", false)
	if _, ok := utmRowOf(t, h, bc); ok {
		t.Fatal("a row before the first claim")
	}
	if ids := claimedIDs(t, st); !has(ids, bc) {
		t.Fatalf("the broadcast was not claimed: %v", ids)
	}
	want := linkresolve.UTMCampaign("acme", "12-24-26 Holiday Drop", "en")
	if want != "acme_12-24-26-Holiday-Drop_en" {
		t.Fatalf("fixture: standard value %q", want)
	}
	if r, ok := utmRowOf(t, h, bc); !ok || r.Value != want || r.Source != "send" {
		t.Fatalf("after the first claim: %+v %v, want %q/send", r, ok, want)
	}

	// A rename, then a second claim (a resume / restart): the first value is kept.
	h.db.MustExec(`UPDATE campaigns SET name = 'Renamed later' WHERE id = $1`, bc)
	h.app.linkFallbacks.invalidate()
	if ids := claimedIDs(t, st); !has(ids, bc) {
		t.Fatalf("the broadcast was not re-claimed: %v", ids)
	}
	if r, _ := utmRowOf(t, h, bc); r.Value != want {
		t.Fatalf("a later claim changed the frozen value: %q", r.Value)
	}

	// An automation is frozen at its claim.
	auto := f.campaign(t, "Welcome D0", "running", true)
	if ids := claimedIDs(t, st); !has(ids, auto) {
		t.Fatalf("the automation was not returned: %v", ids)
	}
	if r, ok := utmRowOf(t, h, auto); !ok || r.Value != "acme_Welcome-D0_en" || r.Source != "send" {
		t.Fatalf("automation: %+v %v", r, ok)
	}

	// A scheduled campaign is not frozen when scheduled: a rename while scheduled is followed, and
	// the claim at its send time freezes the name it then carries.
	sched := f.campaign(t, "Before rename", "scheduled", false)
	h.db.MustExec(`UPDATE campaigns SET send_at = NOW() + INTERVAL '1 day' WHERE id = $1`, sched)
	if ids := claimedIDs(t, st); has(ids, sched) {
		t.Fatal("a future scheduled campaign was claimed")
	}
	if _, ok := utmRowOf(t, h, sched); ok {
		t.Fatal("a scheduled campaign was frozen before its start")
	}
	h.db.MustExec(`UPDATE campaigns SET name = 'After rename', send_at = NOW() - INTERVAL '1 minute' WHERE id = $1`, sched)
	if ids := claimedIDs(t, st); !has(ids, sched) {
		t.Fatalf("the due scheduled campaign was not claimed: %v", ids)
	}
	if r, ok := utmRowOf(t, h, sched); !ok || r.Value != "acme_After-rename_en" {
		t.Fatalf("scheduled: %+v %v, want the name at its start", r, ok)
	}
	if strings.Contains(buf.String(), "utm_campaign") {
		t.Fatalf("the hook logged an error: %s", buf.String())
	}
}

// F2.
func TestUTMFreezeUnresolvedBrand(t *testing.T) {
	h := newLinkHarness(t)
	f := newUTMFixture(t, h, `{}`)
	st := newManagerStore(h.q, h.app.core, nil, h.db, log.New(io.Discard, "", 0), h.app.linkFallbacks)

	id := f.campaign(t, "Plain Thing", "running", true)
	claimedIDs(t, st)
	if _, ok := utmRowOf(t, h, id); ok {
		t.Fatal("an unresolved brand was frozen")
	}
	if !h.app.linkFallbacks.knownUnmapped(id) {
		t.Fatal("the claim left no fresh unmapped cache entry")
	}

	// The brand now resolves, but the cached entry is fresh and unmapped: the hook does not resolve
	// again (an idle automation is returned every scan).
	h.db.MustExec(`UPDATE lists SET tags = $1 WHERE id = $2`, acmeTags, f.list)
	claimedIDs(t, st)
	if _, ok := utmRowOf(t, h, id); ok {
		t.Fatal("the hook resolved again inside the cache TTL")
	}

	// The entry expires: the next claim resolves and freezes.
	h.app.linkFallbacks.mu.Lock()
	e := h.app.linkFallbacks.byID[id]
	e.at = time.Now().Add(-linkCacheTTL - time.Second)
	h.app.linkFallbacks.byID[id] = e
	h.app.linkFallbacks.mu.Unlock()
	claimedIDs(t, st)
	if r, ok := utmRowOf(t, h, id); !ok || r.Value != "acme_Plain-Thing_en" || r.Source != "send" {
		t.Fatalf("after the entry expired: %+v %v", r, ok)
	}
}

// F3.
func TestUTMFreezeInertToTheSend(t *testing.T) {
	h := newLinkHarness(t)
	f := newUTMFixture(t, h, acmeTags)
	a := f.campaign(t, "First", "running", false)
	b := f.campaign(t, "Second", "running", true)

	var buf bytes.Buffer
	plain := newManagerStore(h.q, h.app.core, nil, h.db, log.New(io.Discard, "", 0), nil)
	hooked := newManagerStore(h.q, h.app.core, nil, h.db, log.New(&buf, "", 0), h.app.linkFallbacks)

	want := claimedIDs(t, plain)
	if !has(want, a) || !has(want, b) {
		t.Fatalf("fixture: claimed %v", want)
	}

	h.db.MustExec(`ALTER TABLE campaign_utm RENAME TO campaign_utm_away`)
	t.Cleanup(func() { h.db.Exec(`ALTER TABLE campaign_utm_away RENAME TO campaign_utm`) })
	out, err := hooked.NextCampaigns([]int64{}, []int64{})
	if err != nil {
		t.Fatalf("NextCampaigns with the freeze failing: %v", err)
	}
	hooked.snapshots.Wait()
	got := make([]int, 0, len(out))
	for _, c := range out {
		got = append(got, c.ID)
	}
	// The claim query sets no order; the hook never touches the slice (compare as sets).
	sort.Ints(got)
	sort.Ints(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the hook changed what NextCampaigns returns: %v, want %v", got, want)
	}
	if !strings.Contains(buf.String(), "frozen utm_campaign") {
		t.Fatalf("the freeze failure was not logged: %q", buf.String())
	}
}

// F3 (Stage 4 R1) -- a PANIC in the hook is recovered: with the hook's first statement nil (the
// shop-link snapshot test's device) NextCampaigns still returns the claimed campaigns and no error.
func TestUTMFreezePanicRecovered(t *testing.T) {
	h := newLinkHarness(t)
	f := newUTMFixture(t, h, acmeTags)
	a := f.campaign(t, "Panicky", "running", false)

	// The hook reads through core, which shares the harness's Queries; restore the statement after.
	stmt := h.q.GetUnfrozenCampaignIDs
	h.q.GetUnfrozenCampaignIDs = nil
	t.Cleanup(func() { h.q.GetUnfrozenCampaignIDs = stmt })
	var buf bytes.Buffer
	st := newManagerStore(h.q, h.app.core, nil, h.db, log.New(&buf, "", 0), h.app.linkFallbacks)

	out, err := st.NextCampaigns([]int64{}, []int64{})
	if err != nil {
		t.Fatalf("NextCampaigns with the hook panicking: %v", err)
	}
	st.snapshots.Wait()
	found := false
	for _, c := range out {
		found = found || c.ID == a
	}
	if !found {
		t.Fatalf("NextCampaigns did not return campaign %d", a)
	}
	if !strings.Contains(buf.String(), "panic freezing utm_campaign") {
		t.Fatalf("recover did not log the panic: %q", buf.String())
	}
}

// F5.
func TestUTMCampaignEndpoint(t *testing.T) {
	h := newLinkHarness(t)
	f := newUTMFixture(t, h, acmeTags)

	src, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	re := `g\.PUT\("/api/campaigns/:id/utm-campaign", pm\(hasID\(a\.UpdateCampaignUTM\), "campaigns:manage_all"\)\)`
	if !regexp.MustCompile(re).MatchString(string(src)) {
		t.Fatalf("handlers.go does not register %s", re)
	}
	route := h.app.auth.Perm(h.app.UpdateCampaignUTM, "campaigns:manage_all")
	admin := perms("admin", auth.PermCampaignsManageAll, auth.PermCampaignsReviewStructure, auth.PermCampaignsGetAll, auth.PermListGetAll)

	started := func(name string) int {
		id := f.campaign(t, name, "finished", false)
		h.db.MustExec(`UPDATE campaigns SET started_at = NOW() - INTERVAL '1 day' WHERE id = $1`, id)
		return id
	}
	id := started("Sent one")
	body := func(v string) string {
		b, _ := json.Marshal(map[string]string{"utm_campaign": v})
		return string(b)
	}

	// Without review_structure: 403 at the handler. Without manage_all: refused by the route.
	noReview := perms("noReview", auth.PermCampaignsManageAll, auth.PermCampaignsGetAll)
	if code, _ := nameCall(t, h, route, http.MethodPut, id, body("x"), noReview); code != http.StatusForbidden {
		t.Fatalf("without review_structure: %d", code)
	}
	noManageAll := perms("noManageAll", auth.PermCampaignsManage, auth.PermCampaignsReviewStructure, auth.PermListGetAll)
	if code, _ := nameCall(t, h, route, http.MethodPut, id, body("x"), noManageAll); code != http.StatusForbidden {
		t.Fatalf("without manage_all: %d", code)
	}
	if _, ok := utmRowOf(t, h, id); ok {
		t.Fatal("a refused call wrote")
	}

	// Text: trimmed, upserts with source set, and overwrites.
	if code, msg := nameCall(t, h, route, http.MethodPut, id, body("  acme_Sent-one_en  "), admin); code != http.StatusOK {
		t.Fatalf("set: %d %s", code, msg)
	}
	if r, ok := utmRowOf(t, h, id); !ok || r.Value != "acme_Sent-one_en" || r.Source != "set" {
		t.Fatalf("after set: %+v %v", r, ok)
	}
	code, resp := nameCall(t, h, route, http.MethodPut, id, body("acme_Corrected_en"), admin)
	if code != http.StatusOK || !strings.Contains(resp, `"utm_campaign":"acme_Corrected_en"`) {
		t.Fatalf("overwrite: %d %s", code, resp)
	}
	if r, _ := utmRowOf(t, h, id); r.Value != "acme_Corrected_en" || r.Source != "set" {
		t.Fatalf("after overwrite: %+v", r)
	}

	// null keeps an existing row.
	if code, msg := nameCall(t, h, route, http.MethodPut, id, `{"utm_campaign": null}`, admin); code != http.StatusOK {
		t.Fatalf("null over a row: %d %s", code, msg)
	}
	if r, _ := utmRowOf(t, h, id); r.Value != "acme_Corrected_en" || r.Source != "set" {
		t.Fatalf("null changed an existing row: %+v", r)
	}
	// null with no row freezes the standard value.
	fresh := started("Fresh one")
	if code, msg := nameCall(t, h, route, http.MethodPut, fresh, `{"utm_campaign": null}`, admin); code != http.StatusOK {
		t.Fatalf("null freeze: %d %s", code, msg)
	}
	if r, ok := utmRowOf(t, h, fresh); !ok || r.Value != "acme_Fresh-one_en" || r.Source != "send" {
		t.Fatalf("null freeze: %+v %v", r, ok)
	}
	// null on an unresolved brand: 409, nothing written.
	plain := newUTMFixture(t, h, `{}`)
	unres := plain.campaign(t, "Unmapped", "finished", false)
	h.db.MustExec(`UPDATE campaigns SET started_at = NOW() WHERE id = $1`, unres)
	if code, _ := nameCall(t, h, route, http.MethodPut, unres, `{"utm_campaign": null}`, admin); code != http.StatusConflict {
		t.Fatalf("null, unresolved: %d, want 409", code)
	}
	if _, ok := utmRowOf(t, h, unres); ok {
		t.Fatal("an unresolved null wrote a row")
	}

	// 400: empty, blank, over 200, a control character, a non-string, a body without the key.
	for _, b := range []string{body(""), body("   "), body(strings.Repeat("x", 201)), body("a\tb"), body("a\x00b"),
		`{"utm_campaign": 5}`, `{}`, `{"utm": "x"}`, `[]`, `not json`} {
		if code, _ := nameCall(t, h, route, http.MethodPut, fresh, b, admin); code != http.StatusBadRequest {
			t.Fatalf("body %q: %d, want 400", b, code)
		}
	}
	if code, _ := nameCall(t, h, route, http.MethodPut, fresh, body(strings.Repeat("é", 200)), admin); code != http.StatusOK {
		t.Fatalf("200 characters: %d", code)
	}

	// Never started: 409 for both forms, nothing written.
	draft := f.campaign(t, "Not sent", "draft", false)
	for _, b := range []string{body("acme_x_en"), `{"utm_campaign": null}`} {
		if code, _ := nameCall(t, h, route, http.MethodPut, draft, b, admin); code != http.StatusConflict {
			t.Fatalf("never started, %s: %d, want 409", b, code)
		}
	}
	if _, ok := utmRowOf(t, h, draft); ok {
		t.Fatal("a never-started campaign was frozen")
	}

	// Unknown id: 404.
	if code, _ := nameCall(t, h, route, http.MethodPut, 999999, body("x"), admin); code != http.StatusNotFound {
		t.Fatalf("unknown id: %d, want 404", code)
	}
}

// F7.
func TestUTMCampaignOnTheRow(t *testing.T) {
	h := newLinkHarness(t)
	h.app.pg = paginator.New(paginator.Opt{DefaultPerPage: 20, MaxPerPage: 50, NumPageNums: 10,
		PageParam: "page", PerPageParam: "per_page", AllowAll: true})
	f := newUTMFixture(t, h, acmeTags)
	frozen := f.campaign(t, "Frozen one", "finished", false)
	h.db.MustExec(`INSERT INTO campaign_utm (campaign_id, utm_campaign, source) VALUES ($1, 'acme_Frozen_en', 'send')`, frozen)
	open := f.campaign(t, "Open one", "draft", false)
	u := perms("reader", auth.PermCampaignsGetAll, auth.PermListGetAll)

	// The single get.
	for id, want := range map[int]string{frozen: `"utm_campaign":"acme_Frozen_en"`, open: `"utm_campaign":null`} {
		code, b := nameCall(t, h, h.app.GetCampaign, http.MethodGet, id, "", u)
		if code != http.StatusOK || !strings.Contains(b, want) {
			t.Fatalf("GET campaign %d: %d, want %s in %s", id, code, want, b)
		}
	}

	// The list.
	code, b := baCall(t, u, "/api/campaigns?no_body=true&per_page=all", h.app.GetCampaigns)
	if code != http.StatusOK {
		t.Fatalf("list: %d %s", code, b)
	}
	var list struct {
		Data struct {
			Results []map[string]any `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(b), &list); err != nil {
		t.Fatal(err)
	}
	checkRows := func(where string, rows []map[string]any) {
		seen := 0
		for _, r := range rows {
			v, ok := r["utm_campaign"]
			if !ok {
				t.Fatalf("%s: a row without the utm_campaign key: %v", where, r)
			}
			switch int(r["id"].(float64)) {
			case frozen:
				seen++
				if v != "acme_Frozen_en" {
					t.Fatalf("%s: frozen row carries %v", where, v)
				}
			case open:
				seen++
				if v != nil {
					t.Fatalf("%s: unfrozen row carries %v", where, v)
				}
			}
		}
		if seen != 2 {
			t.Fatalf("%s: saw %d of the two campaigns", where, seen)
		}
	}
	checkRows("list", list.Data.Results)

	// The grouped list's member rows.
	code, b = baCall(t, u, "/api/campaigns?grouped=true&no_body=true&evergreen=false", h.app.GetCampaigns)
	if code != http.StatusOK {
		t.Fatalf("grouped: %d %s", code, b)
	}
	var grouped struct {
		Data struct {
			Results []struct {
				Campaigns []map[string]any `json:"campaigns"`
			} `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(b), &grouped); err != nil {
		t.Fatal(err)
	}
	var members []map[string]any
	for _, g := range grouped.Data.Results {
		members = append(members, g.Campaigns...)
	}
	checkRows("grouped", members)
}
