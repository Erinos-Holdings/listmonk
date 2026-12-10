package main

// Fork (campaign mode Phase 5) -- integrations listmonk/CAMPAIGN-GROUP-EDIT-SPEC E1-E13 against a real
// database, through the real route permission and handler (auth.Perm + GetCampaignSet /
// UpdateCampaignSet, as rename_test.go and campaign_utm_db_test.go call them; the registration is
// pinned against handlers.go). LISTMONK_TEST_PG opt-in; a plain `go test` skips. Shares newLinkHarness
// (link_redirect_db_test.go), nameCall / sqlTemplate (rename_test.go), perms (lists_trigger_db_test.go)
// and ensureManager (campaign_lang_default_db_test.go). Fixture names are acme.test / example.test only.
//
// E9's other half -- the name endpoint's grants unchanged -- is rename_test.go R1-R3, green and unedited.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/models"
	"github.com/lib/pq"
)

const (
	setAcmeFrom  = "Acme <hello@acme.test>"
	setNatFrom   = "Nat at Acme <hello@acme.test>" // a persona on the acme brand row
	setAcmeTags  = `{brand:acme,"from:Acme <hello@acme.test>"}`
	setBravoTags = `{brand:bravo,"from:Bravo <hello@bravo.test>"}`
	setFinalTags = `{brand:acme,"from:Acme <hello@acme.test>",reengage:1:3}`
)

var (
	// An admin renamer (manage_all + review_structure).
	setAdmin = perms("setAdmin", auth.PermCampaignsManageAll, auth.PermCampaignsGetAll, auth.PermCampaignsReviewStructure,
		auth.PermListGetAll, auth.PermListManageAll)
	// An editor: manage_all without review_structure (renames only editable members).
	setEditor = perms("setEditor", auth.PermCampaignsManageAll, auth.PermCampaignsGetAll, auth.PermListGetAll, auth.PermListManageAll)
)

type setFx struct {
	h                                   *linkHarness
	acme, acme2, bravo, noBrand, finalQ int
	seq                                 int
	getRoute, putRoute                  func(*testing.T, auth.User, int, string) (int, string)
	defaultTpl                          int
}

func newSetFx(t *testing.T) *setFx {
	t.Helper()
	h := newLinkHarness(t)
	ensureManager(h)
	f := &setFx{h: h}
	list := func(name, tags string) int {
		var id int
		if err := h.db.Get(&id, `INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), $1, 'public', 'single', $2) RETURNING id`, name, tags); err != nil {
			t.Fatal(err)
		}
		return id
	}
	f.acme = list("Acme list", setAcmeTags)
	f.acme2 = list("Acme second", setAcmeTags)
	f.bravo = list("Bravo list", setBravoTags)
	f.noBrand = list("Seed list", "{seed}")
	f.finalQ = list("Acme inactive", setFinalTags)
	h.db.MustExec(`INSERT INTO brands (slug, from_email, personas) VALUES ('acme', $1, '{"Nat at Acme"}')`, setAcmeFrom)
	// The test schema seeds no template: one plain campaign template (the body carries the link).
	f.defaultTpl = sqlTemplate(t, h, "Set default")
	get := h.app.auth.Perm(h.app.GetCampaignSet, "campaigns:manage_all", "campaigns:manage")
	put := h.app.auth.Perm(h.app.UpdateCampaignSet, "campaigns:manage_all", "campaigns:manage")
	f.getRoute = func(t *testing.T, u auth.User, id int, _ string) (int, string) {
		return nameCall(t, h, get, http.MethodGet, id, "", u)
	}
	f.putRoute = func(t *testing.T, u auth.User, id int, body string) (int, string) {
		return nameCall(t, h, put, http.MethodPut, id, body, u)
	}
	return f
}

// sc is one inserted campaign. Zero values: status draft, lang en, regular, not evergreen, the Acme
// list, the brand From, no send time, no tags, the default template, a body carrying the unsubscribe
// link.
type sc struct {
	name, status, lang, from, body, sendAt string
	evergreen                              bool
	list, tpl                              int
	tags                                   []string
	attribs                                map[string]any
}

func (f *setFx) add(c sc) int {
	f.h.t.Helper()
	f.seq++
	if c.status == "" {
		c.status = models.CampaignStatusDraft
	}
	if c.lang == "" {
		c.lang = "en"
	}
	if c.from == "" {
		c.from = setAcmeFrom
	}
	if c.body == "" {
		// The harness manager has no root URL, so {{ UnsubscribeURL }} renders no "/subscription/" path:
		// a literal one passes the footer guard as a rendered unsubscribe link does.
		c.body = `<p>Hello</p><p><a href="https://acme.test/subscription/x">Unsubscribe</a></p>`
	}
	if c.list == 0 {
		c.list = f.acme
	}
	if c.tpl == 0 {
		c.tpl = f.defaultTpl
	}
	if c.tags == nil {
		c.tags = []string{}
	}
	attribs := map[string]any{"lang": c.lang, "preheader": "Pre", "unrelated_key": "keep"}
	for k, v := range c.attribs {
		attribs[k] = v
	}
	ab, _ := json.Marshal(attribs)
	var sendAt any
	if c.sendAt != "" {
		sendAt = c.sendAt
	}
	var id int
	if err := f.h.db.Get(&id, `INSERT INTO campaigns (uuid, name, subject, from_email, body, content_type, messenger, template_id,
			status, evergreen, attribs, send_at, tags, created_at, updated_at, started_at)
		VALUES (gen_random_uuid(), $1, 'Subject', $2, $3, 'richtext', 'email', $4, $5::campaign_status, $6, $7::JSONB, $8::TIMESTAMPTZ, $9,
			NOW() - INTERVAL '1 hour' + ($10 * INTERVAL '1 second'), '2026-01-01T00:00:00Z',
			CASE WHEN $5 IN ('draft', 'scheduled') THEN NULL ELSE NOW() - INTERVAL '1 day' END)
		RETURNING id`, c.name, c.from, c.body, c.tpl, c.status, c.evergreen, string(ab), sendAt, pq.StringArray(c.tags), f.seq); err != nil {
		f.h.t.Fatal(err)
	}
	f.h.db.MustExec(`INSERT INTO campaign_lists (campaign_id, list_id, list_name) VALUES ($1, $2, (SELECT name FROM lists WHERE id = $2))`, id, c.list)
	return id
}

func setBody(expect []int, preview bool, changes map[string]any) string {
	b, _ := json.Marshal(map[string]any{"expect": expect, "preview": preview, "changes": changes})
	return string(b)
}

type setOut struct {
	Members []struct {
		ID      int      `json:"id"`
		Name    string   `json:"name"`
		Lang    string   `json:"lang"`
		Status  string   `json:"status"`
		Will    []string `json:"will"`
		Skipped []struct {
			Field  string `json:"field"`
			Reason string `json:"reason"`
		} `json:"skipped"`
		Blocked []struct {
			Field   string `json:"field"`
			Reason  string `json:"reason"`
			Message string `json:"message"`
		} `json:"blocked"`
		Unschedules bool `json:"unschedules"`
	} `json:"members"`
	Collision bool `json:"collision"`
	OK        bool `json:"ok"`
}

func decodeSetOut(t *testing.T, body string) setOut {
	t.Helper()
	var w struct {
		Data setOut `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &w); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return w.Data
}

// member returns the response's row for id.
func (o setOut) member(t *testing.T, id int) (will []string, skipped, blocked map[string]string, msg map[string]string, unsched bool) {
	t.Helper()
	skipped, blocked, msg = map[string]string{}, map[string]string{}, map[string]string{}
	for _, m := range o.Members {
		if m.ID != id {
			continue
		}
		for _, s := range m.Skipped {
			skipped[s.Field] = s.Reason
		}
		for _, b := range m.Blocked {
			blocked[b.Field] = b.Reason
			msg[b.Field] = b.Message
		}
		return m.Will, skipped, blocked, msg, m.Unschedules
	}
	t.Fatalf("member %d not in the response", id)
	return
}

// put runs the PUT through the route and handler.
func (f *setFx) put(t *testing.T, u auth.User, anchor int, expect []int, preview bool, changes map[string]any) (int, string) {
	t.Helper()
	return f.putRoute(t, u, anchor, setBody(expect, preview, changes))
}

// snap is every stored fact a write may touch: the campaign row, its lists and its media, and the
// former-name row -- for "nothing written" checks.
func (f *setFx) snap(t *testing.T, ids ...int) map[int]string {
	t.Helper()
	out := map[int]string{}
	for _, id := range ids {
		var s string
		if err := f.h.db.Get(&s, `SELECT (SELECT to_jsonb(c)::TEXT FROM campaigns c WHERE id = $1)
			|| (SELECT COALESCE(json_agg(to_jsonb(cl) ORDER BY list_id)::TEXT, '[]') FROM campaign_lists cl WHERE campaign_id = $1)
			|| (SELECT COALESCE(json_agg(to_jsonb(cm) ORDER BY media_id)::TEXT, '[]') FROM campaign_media cm WHERE campaign_id = $1)
			|| (SELECT COALESCE(json_agg(name)::TEXT, '[]') FROM former_names WHERE kind = 'campaign' AND id = $1)`, id); err != nil {
			t.Fatal(err)
		}
		out[id] = s
	}
	return out
}

func (f *setFx) sameSnap(t *testing.T, what string, before map[int]string) {
	t.Helper()
	ids := []int{}
	for id := range before {
		ids = append(ids, id)
	}
	after := f.snap(t, ids...)
	for id, s := range before {
		if after[id] != s {
			t.Fatalf("%s: campaign %d changed\nbefore %s\nafter  %s", what, id, s, after[id])
		}
	}
}

// row is the stored campaign row as a JSON map.
func (f *setFx) row(t *testing.T, id int) map[string]any {
	t.Helper()
	var s string
	if err := f.h.db.Get(&s, `SELECT to_jsonb(c)::TEXT FROM campaigns c WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (f *setFx) status(t *testing.T, id int) string {
	t.Helper()
	return f.row(t, id)["status"].(string)
}

func (f *setFx) attribs(t *testing.T, id int) map[string]any {
	t.Helper()
	a, _ := f.row(t, id)["attribs"].(map[string]any)
	return a
}

func (f *setFx) hash(t *testing.T, id int) string {
	t.Helper()
	cm, err := f.h.app.core.GetCampaign(id, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return core.CampaignBundleHash(cm)
}

var setSix = []string{models.SmartSendingAttrib, models.PromoCodeAttrib, models.PromoStepAttrib, models.PromoTagsAttrib,
	models.AudienceAttrib, models.SilentSkipAttrib}

// withoutKeys is m minus keys (a copy); attribs minus the six.
func withoutKeys(m map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		if !slices.Contains(keys, k) {
			out[k] = v
		}
	}
	if a, ok := out["attribs"].(map[string]any); ok {
		out["attribs"] = withoutKeys(a, setSix...)
	}
	return out
}

func futureSendAt() string {
	return time.Now().Add(72 * time.Hour).UTC().Truncate(time.Minute).Format(time.RFC3339)
}

// The routes: both registered under PUT /api/campaigns/:id's permission (handlers.go).
func TestCampaignSetRoutes(t *testing.T) {
	src, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, re := range []string{
		`g\.GET\("/api/campaigns/:id/set", pm\(hasID\(a\.GetCampaignSet\), "campaigns:manage_all", "campaigns:manage"\)\)`,
		`g\.PUT\("/api/campaigns/:id/set", pm\(hasID\(a\.UpdateCampaignSet\), "campaigns:manage_all", "campaigns:manage"\)\)`,
	} {
		if !regexp.MustCompile(re).MatchString(string(src)) {
			t.Fatalf("handlers.go does not register %s", re)
		}
	}
	// Every server message key the endpoint names exists in en.json.
	b, err := os.ReadFile("../i18n/en.json")
	if err != nil {
		t.Fatal(err)
	}
	en := map[string]string{}
	if err := json.Unmarshal(b, &en); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"campaigns.group.notASet", "campaigns.group.noPermission", "campaigns.group.changed",
		"campaigns.group.nothingToDo", "campaigns.promoNeedsCode", "campaigns.fieldInvalidSendAt", "campaigns.fieldInvalidFromEmail",
		"globals.messages.invalidFields", "globals.messages.invalidData"} {
		if en[k] == "" {
			t.Fatalf("en.json has no %s", k)
		}
	}
}

// E1 -- the resolver: exactly the campaigns sharing the anchor's set key, across statuses, kinds and
// lists; the shared fixture's name variants are one set; no brand -> 400; unknown -> 404; built from the
// campaign_groups.go constants.
func TestCampaignSetResolver(t *testing.T) {
	f := newSetFx(t)

	// The shared fixture: every name whose key is "spring sale" is one set.
	b, err := os.ReadFile("../frontend/src/testdata/campaign-groups.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Cases []struct{ Name, Key string } `json:"cases"`
	}
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	statuses := []string{"draft", "scheduled", "running", "paused", "finished", "cancelled"}
	want := []int{}
	for i, c := range fx.Cases {
		if c.Key != "spring sale" {
			continue
		}
		st := statuses[i%len(statuses)]
		s := sc{name: c.Name, status: st, list: []int{f.acme, f.acme2}[i%2], evergreen: i%3 == 0}
		if st == "scheduled" {
			s.sendAt = futureSendAt()
		}
		want = append(want, f.add(s))
	}
	if len(want) < 4 {
		t.Fatalf("the fixture names only %d spring sale variants", len(want))
	}
	// Not members: another name, another brand, another code key, no brand.
	other := f.add(sc{name: "Summer Sale"})
	bravo := f.add(sc{name: "Spring Sale", list: f.bravo, from: "Bravo <hello@bravo.test>"})
	coded := f.add(sc{name: "Spring Sale", attribs: map[string]any{"promo_code": "SS"}})
	unbranded := f.add(sc{name: "Spring Sale", list: f.noBrand})

	for _, anchor := range want {
		code, body := f.getRoute(t, setAdmin, anchor, "")
		if code != http.StatusOK {
			t.Fatalf("GET %d: %d %s", anchor, code, body)
		}
		var g struct {
			Data struct {
				Members []struct {
					ID int `json:"id"`
				} `json:"members"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &g); err != nil {
			t.Fatal(err)
		}
		got := []int{}
		for _, m := range g.Data.Members {
			got = append(got, m.ID)
		}
		if !sameIDs(got, want) {
			t.Fatalf("anchor %d resolves %v, want %v", anchor, got, want)
		}
	}
	// The other sets resolve to themselves only.
	for _, id := range []int{other, bravo, coded} {
		ids, err := f.h.app.core.ResolveCampaignSet(id)
		if err != nil || !slices.Equal(ids, []int{id}) {
			t.Fatalf("%d resolves %v (%v)", id, ids, err)
		}
	}
	// No group brand -> 400 notASet; unknown -> 404 (an admin passes the anchor check).
	if code, msg := f.getRoute(t, setAdmin, unbranded, ""); code != http.StatusBadRequest || !strings.Contains(msg, "not in a group") {
		t.Fatalf("no brand: %d %s", code, msg)
	}
	if code, _ := f.getRoute(t, setAdmin, 999999, ""); code != http.StatusNotFound {
		t.Fatalf("unknown: %d", code)
	}
	if code, _ := f.put(t, setAdmin, 999999, []int{999999}, true, map[string]any{"name": "X"}); code != http.StatusNotFound {
		t.Fatalf("unknown PUT: %d", code)
	}
	// The statement is built from the one grouping home.
	src, err := os.ReadFile("../internal/core/campaign_set.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"SetKeySQL(", "GroupBrandSQL(", "NameKeySQL(", "CodeKeySQL("} {
		if !strings.Contains(string(src), s) {
			t.Fatalf("internal/core/campaign_set.go does not use %s", s)
		}
	}
}

// E2 -- permission.
func TestCampaignSetPermission(t *testing.T) {
	f := newSetFx(t)
	a := f.add(sc{name: "Winter Sale"})
	b := f.add(sc{name: "Winter Sale", lang: "es", list: f.acme2})
	outside := f.add(sc{name: "Other", list: f.acme2})
	unbranded := f.add(sc{name: "Loose", list: f.noBrand})
	before := f.snap(t, a, b)
	changes := map[string]any{"name": "Spring Sale"}

	// Neither manage permission: refused by the route, GET and PUT.
	for _, u := range []auth.User{
		perms("getOnly", auth.PermCampaignsGet, auth.PermCampaignsGetAll, auth.PermListGetAll),
		perms("nothing"),
	} {
		if code, _ := f.getRoute(t, u, a, ""); code != http.StatusForbidden {
			t.Fatalf("%s GET: %d", u.Username, code)
		}
		if code, _ := f.put(t, u, a, []int{a, b}, false, changes); code != http.StatusForbidden {
			t.Fatalf("%s PUT: %d", u.Username, code)
		}
	}

	// A list-scoped campaigns:manage user holding only the Acme list: b is outside -> 403 on GET, preview
	// and write, naming no member.
	scoped := perms("scoped", auth.PermCampaignsManage, auth.PermCampaignsGet)
	scoped.GetListIDs = []int{f.acme}
	scoped.ManageListIDs = []int{f.acme}
	scoped.ListPermissionsMap = map[int]map[string]struct{}{f.acme: {auth.PermListGet: {}, auth.PermListManage: {}}}
	noPerm := f.h.app.i18n.T("campaigns.group.noPermission")
	for _, call := range []func() (int, string){
		func() (int, string) { return f.getRoute(t, scoped, a, "") },
		func() (int, string) { return f.put(t, scoped, a, []int{a, b}, true, changes) },
		func() (int, string) { return f.put(t, scoped, a, []int{a, b}, false, changes) },
	} {
		code, msg := call()
		if code != http.StatusForbidden || msg != noPerm {
			t.Fatalf("scoped: %d %q", code, msg)
		}
		if strings.Contains(msg, "Winter") || strings.Contains(msg, itoa(b)) {
			t.Fatalf("the refusal names a member: %q", msg)
		}
	}
	f.sameSnap(t, "scoped refusal", before)

	// The anchor check runs first: an anchor outside the user's lists answers the same 403 whether it
	// exists, has no brand, or is unknown.
	var first string
	for i, id := range []int{outside, unbranded, 999999} {
		code, msg := f.getRoute(t, scoped, id, "")
		if code != http.StatusForbidden {
			t.Fatalf("outside anchor %d: %d %s", id, code, msg)
		}
		pc, pmsg := f.put(t, scoped, id, []int{id}, true, changes)
		if pc != http.StatusForbidden || pmsg != msg {
			t.Fatalf("outside anchor %d PUT: %d %s", id, pc, pmsg)
		}
		if i == 0 {
			first = msg
		} else if msg != first {
			t.Fatalf("anchor %d answers %q, the first %q", id, msg, first)
		}
	}

	// The same user on a set wholly inside the Acme list is served.
	c1 := f.add(sc{name: "Inside Sale"})
	c2 := f.add(sc{name: "Inside Sale", lang: "es"})
	if code, body := f.getRoute(t, scoped, c1, ""); code != http.StatusOK {
		t.Fatalf("scoped inside GET: %d %s", code, body)
	}
	// E6 -- campaigns:manage without campaigns:send: a send time written, nothing scheduled or running.
	if code, body := f.put(t, scoped, c1, []int{c1, c2}, false, map[string]any{"send_at": futureSendAt()}); code != http.StatusOK {
		t.Fatalf("scoped write: %d %s", code, body)
	}
	for _, id := range []int{c1, c2} {
		if st := f.status(t, id); st != models.CampaignStatusDraft {
			t.Fatalf("%d is %s after a send-time write", id, st)
		}
	}
}

// E3 / E6 -- write scope: each field alone writes only its column(s), the stored attribs form of each
// value, never lists or media; a member already at the target is not written.
func TestCampaignSetWriteScope(t *testing.T) {
	f := newSetFx(t)
	var media int
	if err := f.h.db.Get(&media, `INSERT INTO media (uuid, provider, filename, thumb) VALUES (gen_random_uuid(), 'filesystem', 'a.png', 'a.png') RETURNING id`); err != nil {
		t.Fatal(err)
	}
	a := f.add(sc{name: "Scope Sale", tags: []string{"keep", "drop"}})
	b := f.add(sc{name: "Scope Sale", lang: "es", tags: []string{"keep", "drop"}})
	f.h.db.MustExec(`INSERT INTO campaign_media (campaign_id, media_id, filename) VALUES ($1, $3, 'a.png'), ($2, $3, 'a.png')`, a, b, media)
	ids := []int{a, b}

	steps := []struct {
		field   string
		value   any
		columns []string // the row columns that may change (besides updated_at)
		check   func(t *testing.T, id int)
	}{
		// A name-only write: the name column only, updated_at NOT bumped (checked below), the former
		// name recorded (former_names is its own table).
		{"name", "Scope Sale Two", []string{"name"}, func(t *testing.T, id int) {
			if f.row(t, id)["name"] != "Scope Sale Two" {
				t.Fatal("name not set")
			}
			if fn, ok := formerRow(t, f.h, "campaign", id); !ok || fn != "Scope Sale" {
				t.Fatalf("former name %q %v", fn, ok)
			}
		}},
		{"send_at", futureSendAt(), []string{"send_at"}, func(t *testing.T, id int) {
			if f.row(t, id)["send_at"] == nil {
				t.Fatal("send_at not set")
			}
		}},
		{"from_email", setNatFrom, []string{"from_email"}, func(t *testing.T, id int) {
			if f.row(t, id)["from_email"] != setNatFrom {
				t.Fatal("from_email not set")
			}
		}},
		{"tags", map[string]any{"add": []string{"new"}, "remove": []string{"drop"}}, []string{"tags"}, func(t *testing.T, id int) {
			got := fmt.Sprint(f.row(t, id)["tags"])
			if got != "[keep new]" {
				t.Fatalf("tags %s", got)
			}
		}},
		{"smart_sending", false, nil, func(t *testing.T, id int) {
			if v, ok := f.attribs(t, id)["smart_sending"]; !ok || v != false {
				t.Fatalf("smart_sending %v %v", v, ok)
			}
		}},
		{"smart_sending", true, nil, func(t *testing.T, id int) {
			if _, ok := f.attribs(t, id)["smart_sending"]; ok {
				t.Fatal("smart_sending true is stored, not removed")
			}
		}},
		{"silent_skip", true, nil, func(t *testing.T, id int) {
			if v := f.attribs(t, id)["silent_skip"]; v != true {
				t.Fatalf("silent_skip %v", v)
			}
		}},
		{"silent_skip", false, nil, func(t *testing.T, id int) {
			if _, ok := f.attribs(t, id)["silent_skip"]; ok {
				t.Fatal("silent_skip false is stored, not removed")
			}
		}},
		{"audience", "charity", nil, func(t *testing.T, id int) {
			if v := f.attribs(t, id)["audience"]; v != "charity" {
				t.Fatalf("audience %v", v)
			}
		}},
		{"audience", "", nil, func(t *testing.T, id int) {
			if _, ok := f.attribs(t, id)["audience"]; ok {
				t.Fatal("audience \"\" is stored, not removed")
			}
		}},
		{"promo_code", "WS", nil, func(t *testing.T, id int) {
			if v := f.attribs(t, id)["promo_code"]; v != "WS" {
				t.Fatalf("promo_code %v", v)
			}
		}},
		{"promo_step", 2, nil, func(t *testing.T, id int) {
			if v := f.attribs(t, id)["promo_step"]; v != float64(2) {
				t.Fatalf("promo_step %v", v)
			}
		}},
		{"promo_tags", []string{"winter"}, nil, func(t *testing.T, id int) {
			if v := fmt.Sprint(f.attribs(t, id)["promo_tags"]); v != "[winter]" {
				t.Fatalf("promo_tags %v", v)
			}
		}},
		{"promo_code", "", nil, func(t *testing.T, id int) {
			at := f.attribs(t, id)
			for _, k := range []string{"promo_code", "promo_step", "promo_tags"} {
				if _, ok := at[k]; ok {
					t.Fatalf("a cleared Code left %s", k)
				}
			}
		}},
		{"send_at", nil, []string{"send_at"}, func(t *testing.T, id int) {
			if f.row(t, id)["send_at"] != nil {
				t.Fatal("send_at not cleared")
			}
		}},
	}
	for _, s := range steps {
		before := map[int]map[string]any{}
		lm := f.snapListsMedia(t, ids...)
		for _, id := range ids {
			before[id] = f.row(t, id)
		}
		code, body := f.put(t, setAdmin, a, ids, false, map[string]any{s.field: s.value})
		if code != http.StatusOK {
			t.Fatalf("%s=%v: %d %s", s.field, s.value, code, body)
		}
		for _, id := range ids {
			after := f.row(t, id)
			// withoutKeys also drops the six attribs keys; every other attribs key must hold.
			skip := append([]string{"updated_at"}, s.columns...)
			if !reflect.DeepEqual(withoutKeys(before[id], skip...), withoutKeys(after, skip...)) {
				t.Fatalf("%s=%v: campaign %d changed beyond its column\nbefore %v\nafter  %v", s.field, s.value, id,
					withoutKeys(before[id], skip...), withoutKeys(after, skip...))
			}
			if after["id"] != before[id]["id"] || after["status"] != before[id]["status"] {
				t.Fatalf("%s: id or status changed", s.field)
			}
			if s.field == "name" && after["updated_at"] != before[id]["updated_at"] {
				t.Fatalf("a name-only write bumped updated_at on %d", id)
			}
			at := after["attribs"].(map[string]any)
			if at["lang"] != before[id]["attribs"].(map[string]any)["lang"] || at["preheader"] != "Pre" || at["unrelated_key"] != "keep" {
				t.Fatalf("%s: lang / preheader / unrelated key lost: %v", s.field, at)
			}
			s.check(t, id)
		}
		if got := f.snapListsMedia(t, ids...); got != lm {
			t.Fatalf("%s: lists or media changed", s.field)
		}
	}

	// A cleared send_at on a SCHEDULED member: only send_at, status (scheduled -> draft) and updated_at
	// differ; its draft twin differs only in send_at and updated_at.
	sAt := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	sc1 := f.add(sc{name: "Clear Sale", status: "scheduled", sendAt: sAt})
	sc2 := f.add(sc{name: "Clear Sale", lang: "es", sendAt: sAt})
	f.h.db.MustExec(`INSERT INTO campaign_media (campaign_id, media_id, filename) VALUES ($1, $2, 'a.png')`, sc1, media)
	clm := f.snapListsMedia(t, sc1, sc2)
	b1, b2 := f.row(t, sc1), f.row(t, sc2)
	code, body := f.put(t, setEditor, sc1, []int{sc1, sc2}, false, map[string]any{"send_at": nil})
	if code != http.StatusOK {
		t.Fatalf("clear scheduled: %d %s", code, body)
	}
	if _, _, _, _, un := decodeSetOut(t, body).member(t, sc1); !un {
		t.Fatal("the scheduled member is not flagged unschedules")
	}
	a1, a2 := f.row(t, sc1), f.row(t, sc2)
	if a1["send_at"] != nil || a1["status"] != "draft" || b1["status"] != "scheduled" || a2["send_at"] != nil || a2["status"] != "draft" {
		t.Fatalf("clear scheduled: %v %v / %v %v", a1["send_at"], a1["status"], a2["send_at"], a2["status"])
	}
	if !reflect.DeepEqual(withoutKeys(b1, "send_at", "status", "updated_at"), withoutKeys(a1, "send_at", "status", "updated_at")) {
		t.Fatalf("clear scheduled: the scheduled member changed beyond send_at / status / updated_at\nbefore %v\nafter  %v", b1, a1)
	}
	if !reflect.DeepEqual(b1["attribs"], a1["attribs"]) || !reflect.DeepEqual(b2["attribs"], a2["attribs"]) {
		t.Fatal("clear scheduled: attribs changed")
	}
	if !reflect.DeepEqual(withoutKeys(b2, "send_at", "updated_at"), withoutKeys(a2, "send_at", "updated_at")) {
		t.Fatalf("clear scheduled: the draft member changed beyond send_at / updated_at")
	}
	if a1["updated_at"] == b1["updated_at"] {
		t.Fatal("clear scheduled: updated_at not bumped")
	}
	if f.snapListsMedia(t, sc1, sc2) != clm {
		t.Fatal("clear scheduled: lists or media changed")
	}

	// A member already at the target (effective value) is not written while another changes: a stored
	// smart_sending true, a stored silent_skip false.
	x := f.add(sc{name: "Target Sale"})
	y := f.add(sc{name: "Target Sale", lang: "es", attribs: map[string]any{"smart_sending": true, "silent_skip": false}})
	f.h.db.MustExec(`UPDATE campaigns SET attribs = attribs || '{"smart_sending": false, "silent_skip": true}' WHERE id = $1`, x)
	for _, ch := range []map[string]any{{"smart_sending": true}, {"silent_skip": false}} {
		yb := f.snap(t, y)
		xb := f.row(t, x)["updated_at"]
		code, body := f.put(t, setAdmin, x, []int{x, y}, false, ch)
		if code != http.StatusOK {
			t.Fatalf("%v: %d %s", ch, code, body)
		}
		o := decodeSetOut(t, body)
		if will, _, _, _, _ := o.member(t, y); len(will) != 0 {
			t.Fatalf("%v: the member at the target will %v", ch, will)
		}
		f.sameSnap(t, fmt.Sprintf("%v on the member at the target", ch), yb)
		if f.row(t, x)["updated_at"] == xb {
			t.Fatalf("%v: the other member was not written", ch)
		}
	}
}

func (f *setFx) snapListsMedia(t *testing.T, ids ...int) string {
	t.Helper()
	var s string
	if err := f.h.db.Get(&s, `SELECT (SELECT COALESCE(json_agg(to_jsonb(cl) ORDER BY campaign_id, list_id)::TEXT, '[]') FROM campaign_lists cl WHERE campaign_id = ANY($1))
		|| (SELECT COALESCE(json_agg(to_jsonb(cm) ORDER BY campaign_id, media_id)::TEXT, '[]') FROM campaign_media cm WHERE campaign_id = ANY($1))`,
		pq.Array(ids)); err != nil {
		t.Fatal(err)
	}
	return s
}

// E4 -- all or nothing: one blocked member (each reason) refuses the whole write with 409 and the body;
// the preview is the same body with 200; nothing to change is the 400.
func TestCampaignSetAllOrNothing(t *testing.T) {
	f := newSetFx(t)
	cases := []struct {
		name    string
		user    auth.User
		blocked sc
		changes map[string]any
		reason  string
	}{
		{"started", setAdmin, sc{status: "running"}, map[string]any{"send_at": futureSendAt()}, setReasonStarted},
		{"startedAdminOnly", setEditor, sc{status: "finished"}, map[string]any{"name": "Fresh Sale"}, setReasonStartedAdminOnly},
		{"unscheduleFirst", setAdmin, sc{status: "scheduled", sendAt: futureSendAt()}, map[string]any{"promo_code": "AB"}, setReasonUnscheduleFirst},
		{"invalid", setAdmin, sc{list: f.finalQ}, map[string]any{"smart_sending": false}, setReasonInvalid},
	}
	for i, tc := range cases {
		name := fmt.Sprintf("Block Sale %d", i)
		ok := f.add(sc{name: name})
		bl := tc.blocked
		bl.name, bl.lang = name, "es"
		blocked := f.add(bl)
		ids := []int{ok, blocked}
		before := f.snap(t, ids...)

		pc, pbody := f.put(t, tc.user, ok, ids, true, tc.changes)
		if pc != http.StatusOK {
			t.Fatalf("%s preview: %d %s", tc.name, pc, pbody)
		}
		wc, wbody := f.put(t, tc.user, ok, ids, false, tc.changes)
		if wc != http.StatusConflict {
			t.Fatalf("%s write: %d %s", tc.name, wc, wbody)
		}
		f.sameSnap(t, tc.name, before)
		po, wo := decodeSetOut(t, pbody), decodeSetOut(t, wbody)
		if !reflect.DeepEqual(po, wo) {
			t.Fatalf("%s: the preview body differs from the 409's\n%+v\n%+v", tc.name, po, wo)
		}
		if wo.OK {
			t.Fatalf("%s: ok", tc.name)
		}
		_, _, bm, msg, _ := wo.member(t, blocked)
		var field string
		for k := range tc.changes {
			field = k
		}
		if bm[field] != tc.reason {
			t.Fatalf("%s: blocked %v", tc.name, bm)
		}
		if tc.reason == setReasonInvalid && msg[field] == "" {
			t.Fatalf("%s: no message", tc.name)
		}
		for _, m := range wo.Members {
			if m.Name != name || m.Status == "" || (m.ID == blocked && m.Lang != "es") || (m.ID == ok && m.Lang != "en") {
				t.Fatalf("%s: member fields %+v", tc.name, m)
			}
		}
	}

	// exempt: every member blocked -- the 409 with the body.
	c1 := f.add(sc{name: "CATALOG Spring"})
	c2 := f.add(sc{name: "CATALOG Spring", lang: "es"})
	before := f.snap(t, c1, c2)
	code, body := f.put(t, setAdmin, c1, []int{c1, c2}, false, map[string]any{"name": "Spring Again"})
	if code != http.StatusConflict {
		t.Fatalf("exempt write: %d %s", code, body)
	}
	o := decodeSetOut(t, body)
	for _, id := range []int{c1, c2} {
		if _, _, bm, _, _ := o.member(t, id); bm["name"] != setReasonExempt {
			t.Fatalf("exempt: %v", bm)
		}
	}
	f.sameSnap(t, "exempt", before)

	// Nothing blocked, nothing would change -> 400 nothingToDo; the preview is 200 with ok false.
	n1 := f.add(sc{name: "Same Sale"})
	n2 := f.add(sc{name: "Same Sale", lang: "es"})
	if code, body := f.put(t, setAdmin, n1, []int{n1, n2}, true, map[string]any{"smart_sending": true}); code != http.StatusOK || decodeSetOut(t, body).OK {
		t.Fatalf("nothing preview: %d %s", code, body)
	}
	if code, msg := f.put(t, setAdmin, n1, []int{n1, n2}, false, map[string]any{"smart_sending": true}); code != http.StatusBadRequest ||
		msg != f.h.app.i18n.T("campaigns.group.nothingToDo") {
		t.Fatalf("nothing write: %d %s", code, msg)
	}
}

// E5 / E6 -- the status table D3, per field x status x caller.
func TestCampaignSetStatusTable(t *testing.T) {
	f := newSetFx(t)
	statuses := []string{"draft", "scheduled", "paused", "running", "finished", "cancelled"}
	editable := map[string]bool{"draft": true, "scheduled": true, "paused": true}
	values := map[string]any{
		setFieldName: "Moved Sale", setFieldSendAt: futureSendAt(), setFieldTags: map[string]any{"add": []string{"t1"}},
		setFieldFromEmail: setNatFrom, setFieldSmartSending: false, setFieldPromoCode: "NEW", setFieldPromoStep: 2,
		setFieldPromoTags: []string{"winter"}, setFieldAudience: "charity", setFieldSilentSkip: true,
	}
	for _, st := range statuses {
		for _, field := range campaignSetFields {
			for _, u := range []auth.User{setAdmin, setEditor} {
				name := fmt.Sprintf("T %s %s %s", st, strings.ReplaceAll(field.ID, "_", " "), u.Username)
				s := sc{name: name, status: st, attribs: map[string]any{"promo_code": "OLD"}}
				if st == "scheduled" {
					s.sendAt = time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
				}
				id := f.add(s)
				code, body := f.put(t, u, id, []int{id}, true, map[string]any{field.ID: values[field.ID]})
				if code != http.StatusOK {
					t.Fatalf("%s: %d %s", name, code, body)
				}
				will, _, blocked, msg, _ := decodeSetOut(t, body).member(t, id)
				want := ""
				switch field.writable {
				case setWritableName:
					if u.Username == "setEditor" && !editable[st] {
						want = setReasonStartedAdminOnly
					}
				case setWritableEditable:
					if !editable[st] {
						want = setReasonStarted
					}
				case setWritableDraftPaused:
					if st == "scheduled" {
						want = setReasonUnscheduleFirst
					} else if st != "draft" && st != "paused" {
						want = setReasonStarted
					}
				}
				if want == "" && !slices.Equal(will, []string{field.ID}) {
					t.Fatalf("%s: will %v blocked %v %v", name, will, blocked, msg)
				}
				if want != "" && (blocked[field.ID] != want || len(will) != 0) {
					t.Fatalf("%s: want %s, will %v blocked %v", name, want, will, blocked)
				}
			}
		}
		// tags write in every status; E6 -- the status after is the status before.
		id := f.add(sc{name: "Tags " + st, status: st, sendAt: map[bool]string{true: futureSendAt()}[st == "scheduled"]})
		if code, body := f.put(t, setEditor, id, []int{id}, false, map[string]any{"tags": map[string]any{"add": []string{"x"}}}); code != http.StatusOK {
			t.Fatalf("tags %s: %d %s", st, code, body)
		}
		if got := fmt.Sprint(f.row(t, id)["tags"]); got != "[x]" {
			t.Fatalf("tags %s: %s", st, got)
		}
		if f.status(t, id) != st {
			t.Fatalf("tags %s: status now %s", st, f.status(t, id))
		}
	}

	// E6 -- a scheduled member: a moved send time stays scheduled; a cleared one turns draft (the one
	// status change), flagged `unschedules`.
	s := f.add(sc{name: "Sched Sale", status: "scheduled", sendAt: futureSendAt()})
	if code, body := f.put(t, setEditor, s, []int{s}, false, map[string]any{"send_at": time.Now().Add(96 * time.Hour).UTC().Format(time.RFC3339)}); code != http.StatusOK ||
		f.status(t, s) != "scheduled" {
		t.Fatalf("move: %d %s %s", code, body, f.status(t, s))
	}
	code, body := f.put(t, setEditor, s, []int{s}, false, map[string]any{"send_at": nil})
	if code != http.StatusOK || f.status(t, s) != "draft" {
		t.Fatalf("clear: %d %s %s", code, body, f.status(t, s))
	}
	if _, _, _, _, un := decodeSetOut(t, body).member(t, s); !un {
		t.Fatal("clearing a scheduled send time is not flagged unschedules")
	}
	var n int
	if err := f.h.db.Get(&n, `SELECT COUNT(*) FROM campaigns WHERE status = 'running' AND started_at > NOW() - INTERVAL '1 hour'`); err != nil || n != 0 {
		t.Fatalf("a write started %d campaigns (%v)", n, err)
	}
}

// E7 -- the hashed flags agree with the bundle hash; an accepted write to a scheduled member never
// changes its hash.
func TestCampaignSetHashedAgreesWithBundle(t *testing.T) {
	f := newSetFx(t)
	values := map[string]any{
		setFieldName: "Hash Moved", setFieldSendAt: futureSendAt(), setFieldTags: map[string]any{"add": []string{"t1"}},
		setFieldFromEmail: setNatFrom, setFieldSmartSending: false, setFieldPromoCode: "NEW", setFieldPromoStep: 2,
		setFieldPromoTags: []string{"winter"}, setFieldAudience: "charity", setFieldSilentSkip: true,
	}
	for _, field := range campaignSetFields {
		id := f.add(sc{name: "Hash " + strings.ReplaceAll(field.ID, "_", " "), attribs: map[string]any{"promo_code": "OLD"}})
		before := f.hash(t, id)
		if code, body := f.put(t, setAdmin, id, []int{id}, false, map[string]any{field.ID: values[field.ID]}); code != http.StatusOK {
			t.Fatalf("%s: %d %s", field.ID, code, body)
		}
		if changed := f.hash(t, id) != before; changed != field.Hashed {
			t.Fatalf("%s: hash changed %v, table says hashed %v", field.ID, changed, field.Hashed)
		}
	}
	// A scheduled member: every writable field, one at a time -- the hash never moves.
	s := f.add(sc{name: "Hash Sched", status: "scheduled", sendAt: time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)})
	h0 := f.hash(t, s)
	for _, field := range campaignSetFields {
		if field.writable == setWritableDraftPaused {
			continue
		}
		v := values[field.ID]
		if field.ID == setFieldName {
			v = "Hash Sched Two"
		}
		if code, body := f.put(t, setAdmin, s, []int{s}, false, map[string]any{field.ID: v}); code != http.StatusOK {
			t.Fatalf("scheduled %s: %d %s", field.ID, code, body)
		}
		if f.hash(t, s) != h0 {
			t.Fatalf("scheduled %s moved the hash", field.ID)
		}
	}
}

// E8 -- the validators are the form's, and the two guards run as UpdateCampaign runs them.
func TestCampaignSetValidators(t *testing.T) {
	f := newSetFx(t)
	invalid := func(name string, id int, ids []int, changes map[string]any, field string) string {
		t.Helper()
		before := f.snap(t, ids...)
		code, body := f.put(t, setAdmin, id, ids, false, changes)
		if code != http.StatusConflict {
			t.Fatalf("%s: %d %s", name, code, body)
		}
		_, _, bm, msg, _ := decodeSetOut(t, body).member(t, id)
		if bm[field] != setReasonInvalid || msg[field] == "" {
			t.Fatalf("%s: blocked %v %v", name, bm, msg)
		}
		f.sameSnap(t, name, before)
		return msg[field]
	}

	// A From that is neither the brand From nor a persona.
	a := f.add(sc{name: "From Sale"})
	if m := invalid("from", a, []int{a}, map[string]any{"from_email": "Someone <someone@example.test>"}, "from_email"); !strings.Contains(m, "someone@example.test") {
		t.Fatalf("from message %q", m)
	}
	// A Step or tags without a Code, a malformed tag, an unknown audience.
	b := f.add(sc{name: "Promo Sale"})
	invalid("step without code", b, []int{b}, map[string]any{"promo_step": 2}, "promo_step")
	invalid("tags without code", b, []int{b}, map[string]any{"promo_tags": []string{"winter"}}, "promo_tags")
	c := f.add(sc{name: "Tag Sale", attribs: map[string]any{"promo_code": "TS"}})
	invalid("malformed tag", c, []int{c}, map[string]any{"promo_tags": []string{"ab*"}}, "promo_tags")
	invalid("unknown audience", c, []int{c}, map[string]any{"audience": "nope"}, "audience")

	// A past send_at is a 400 for the request.
	if code, msg := f.put(t, setAdmin, a, []int{a}, true, map[string]any{"send_at": "2020-01-01T00:00:00Z"}); code != http.StatusBadRequest ||
		msg != f.h.app.i18n.T("campaigns.fieldInvalidSendAt") {
		t.Fatalf("past send_at: %d %s", code, msg)
	}

	// An evergreen member is skipped for send_at and every broadcast-only field.
	d := f.add(sc{name: "Ever Sale"})
	e := f.add(sc{name: "Ever Sale", lang: "es", evergreen: true})
	code, body := f.put(t, setAdmin, d, []int{d, e}, true, map[string]any{"send_at": futureSendAt(), "smart_sending": false,
		"promo_code": "EV", "audience": "charity", "silent_skip": true})
	if code != http.StatusOK {
		t.Fatalf("evergreen preview: %d %s", code, body)
	}
	will, skipped, _, _, _ := decodeSetOut(t, body).member(t, e)
	if len(will) != 0 || len(skipped) != 5 {
		t.Fatalf("evergreen: will %v skipped %v", will, skipped)
	}
	for _, k := range []string{"send_at", "smart_sending", "promo_code", "audience", "silent_skip"} {
		if skipped[k] != setReasonNotApplicable {
			t.Fatalf("evergreen %s: %v", k, skipped)
		}
	}

	// An unchanged past stored send_at does not block a smart_sending change.
	p := f.add(sc{name: "Past Sale", sendAt: "2020-01-01T00:00:00Z"})
	if code, body := f.put(t, setAdmin, p, []int{p}, false, map[string]any{"smart_sending": false}); code != http.StatusOK {
		t.Fatalf("past stored send_at: %d %s", code, body)
	}

	// The footer guard: a paused member whose body and template carry no unsubscribe link blocks a
	// send_at or from_email change as invalid; the draft beside it would pass.
	bare := sqlTemplate(t, f.h, "Bare")
	g1 := f.add(sc{name: "Footer Sale"})
	g2 := f.add(sc{name: "Footer Sale", lang: "es", status: "paused", body: "<p>No link</p>", tpl: bare})
	for _, ch := range []map[string]any{{"send_at": futureSendAt()}, {"from_email": setNatFrom}} {
		var field string
		for k := range ch {
			field = k
		}
		invalid("footer "+field, g2, []int{g1, g2}, ch, field)
		code, body := f.put(t, setAdmin, g1, []int{g1, g2}, true, ch)
		if w, _, bm, _, _ := decodeSetOut(t, body).member(t, g1); code != http.StatusOK || len(bm) != 0 || len(w) != 1 {
			t.Fatalf("footer draft %s: %d %v %v", field, code, w, bm)
		}
	}
	// Its scheduled twin: the same stored body, scheduled, blocks the same two changes as invalid.
	h1 := f.add(sc{name: "Footer Sched"})
	h2 := f.add(sc{name: "Footer Sched", lang: "es", status: "scheduled", sendAt: time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339),
		body: "<p>No link</p>", tpl: bare})
	for _, ch := range []map[string]any{{"send_at": futureSendAt()}, {"from_email": setNatFrom}} {
		var field string
		for k := range ch {
			field = k
		}
		invalid("scheduled footer "+field, h2, []int{h1, h2}, ch, field)
	}

	// The final-queue guard: a broadcast on a list carrying a final-queue tag blocks any field other
	// than name / tags; name and tags pass.
	q := f.add(sc{name: "Queue Sale", list: f.finalQ})
	invalid("final queue", q, []int{q}, map[string]any{"smart_sending": false}, "smart_sending")
	for _, ch := range []map[string]any{{"name": "Queue Sale Two"}, {"tags": map[string]any{"add": []string{"x"}}}} {
		if code, body := f.put(t, setAdmin, q, []int{q}, false, ch); code != http.StatusOK {
			t.Fatalf("final queue %v: %d %s", ch, code, body)
		}
	}
}

// E9 -- name: the former name, no updated_at bump, the name rule and the into-exempt refusal.
func TestCampaignSetName(t *testing.T) {
	f := newSetFx(t)
	a := f.add(sc{name: "Old Name"})
	b := f.add(sc{name: "old  name", lang: "es"})
	upd := func(id int) any { return f.row(t, id)["updated_at"] }
	ua, ub := upd(a), upd(b)
	if code, body := f.put(t, setEditor, a, []int{a, b}, false, map[string]any{"name": " New Name "}); code != http.StatusOK {
		t.Fatalf("rename: %d %s", code, body)
	}
	for id, old := range map[int]string{a: "Old Name", b: "old  name"} {
		if got := storedName(t, f.h, "campaigns", id); got != "New Name" {
			t.Fatalf("%d name %q", id, got)
		}
		if fn, ok := formerRow(t, f.h, "campaign", id); !ok || fn != old {
			t.Fatalf("%d former name %q %v", id, fn, ok)
		}
	}
	if upd(a) != ua || upd(b) != ub {
		t.Fatal("a name-only write bumped updated_at")
	}
	before := f.snap(t, a, b)
	// The server's name rule (models.NameProblem): empty, a control character, over the limit; and the
	// into-exempt refusal.
	for _, n := range []string{"Bad\u0007Name", "CATALOG New Name", "", "N" + strings.Repeat("n", 40)} {
		if code, msg := f.put(t, setAdmin, a, []int{a, b}, true, map[string]any{"name": n}); code != http.StatusBadRequest {
			t.Fatalf("name %q: %d %s", n, code, msg)
		}
	}
	f.sameSnap(t, "refused names", before)
}

// E10 -- collision.
func TestCampaignSetCollision(t *testing.T) {
	f := newSetFx(t)
	a := f.add(sc{name: "Winter Sale"})
	b := f.add(sc{name: "Winter Sale", lang: "es"})
	ids := []int{a, b}
	other := f.add(sc{name: "Spring Sale"})
	f.add(sc{name: "Bravo Sale", list: f.bravo, from: "Bravo <hello@bravo.test>"})
	f.add(sc{name: "Coded Sale", attribs: map[string]any{"promo_code": "CS"}})
	f.add(sc{name: "summer   SALE"})
	before := f.snap(t, a, b)

	try := func(name string, changes map[string]any, want bool) {
		t.Helper()
		code, body := f.put(t, setAdmin, a, ids, true, changes)
		if code != http.StatusOK || decodeSetOut(t, body).Collision != want {
			t.Fatalf("%s: %d %s", name, code, body)
		}
		if want {
			if strings.Contains(body, fmt.Sprintf(`"id":%d`, other)) || strings.Contains(body, "Spring") || strings.Contains(body, "summer") {
				t.Fatalf("%s: the body names the other campaign: %s", name, body)
			}
			wc, wbody := f.put(t, setAdmin, a, ids, false, changes)
			if wc != http.StatusConflict || !decodeSetOut(t, wbody).Collision {
				t.Fatalf("%s write: %d %s", name, wc, wbody)
			}
			f.sameSnap(t, name, before)
		}
	}
	try("same brand", map[string]any{"name": "Spring Sale"}, true)
	try("case and whitespace", map[string]any{"name": "Summer Sale"}, true)
	try("another brand", map[string]any{"name": "Bravo Sale"}, false)
	try("another code key", map[string]any{"name": "Coded Sale"}, false)
	// The code key moves with the name: Coded Sale under code CS collides.
	try("name and code", map[string]any{"name": "Coded Sale", "promo_code": "CS"}, true)

	// Clearing the Code collides with a code-less non-member of that name.
	c1 := f.add(sc{name: "Fall Sale", attribs: map[string]any{"promo_code": "FS"}})
	c2 := f.add(sc{name: "Fall Sale", lang: "es", attribs: map[string]any{"promo_code": "FS"}})
	f.add(sc{name: "Fall Sale"})
	code, body := f.put(t, setAdmin, c1, []int{c1, c2}, true, map[string]any{"promo_code": ""})
	if code != http.StatusOK || !decodeSetOut(t, body).Collision {
		t.Fatalf("cleared code: %d %s", code, body)
	}
}

// E11 -- expect mismatch, and a status moved between the evaluation and the lock.
func TestCampaignSetChanged(t *testing.T) {
	f := newSetFx(t)
	changed := f.h.app.i18n.T("campaigns.group.changed")
	a := f.add(sc{name: "Race Sale"})
	b := f.add(sc{name: "Race Sale", lang: "es"})
	before := f.snap(t, a, b)
	for _, exp := range [][]int{{a}, {a, b, 999999}, nil} {
		if code, msg := f.put(t, setAdmin, a, exp, false, map[string]any{"name": "Racing Sale"}); code != http.StatusConflict || msg != changed {
			t.Fatalf("expect %v: %d %s", exp, code, msg)
		}
	}
	f.sameSnap(t, "expect", before)

	t.Cleanup(func() { campaignSetBeforeLock = nil })
	for i, ch := range []map[string]any{
		{"name": "Racing Sale"},
		{"tags": map[string]any{"add": []string{"x"}}},
		{"smart_sending": false},
	} {
		x := f.add(sc{name: "Lock Sale " + itoa(i)})
		y := f.add(sc{name: "Lock Sale " + itoa(i), lang: "es"})
		ids := []int{x, y}
		before := f.snap(t, x, y)
		campaignSetBeforeLock = func() {
			f.h.db.MustExec(`UPDATE campaigns SET status = 'paused' WHERE id = $1`, y)
		}
		code, msg := f.put(t, setAdmin, x, ids, false, ch)
		campaignSetBeforeLock = nil
		if code != http.StatusConflict || msg != changed {
			t.Fatalf("%v: %d %s", ch, code, msg)
		}
		// Nothing written: x as before; y only its status flipped by the test.
		f.sameSnap(t, fmt.Sprintf("%v x", ch), map[int]string{x: before[x]})
		f.h.db.MustExec(`UPDATE campaigns SET status = 'draft' WHERE id = $1`, y)
		f.sameSnap(t, fmt.Sprintf("%v y", ch), map[int]string{y: before[y]})
	}
}

// E12 -- the strict body.
func TestCampaignSetStrictBody(t *testing.T) {
	f := newSetFx(t)
	a := f.add(sc{name: "Strict Sale"})
	ids := []int{a}
	before := f.snap(t, a)
	bad := []map[string]any{
		{"body": "x"}, {"lists": []int{1}}, {"status": "running"}, {"evergreen": true}, {"template_id": 1}, {"attribs": map[string]any{}},
		{"name": 5}, {"send_at": 5}, {"send_at": "tomorrow"}, {"tags": []string{"x"}}, {"tags": map[string]any{"add": "x"}},
		{"tags": map[string]any{"add": []string{"x"}, "other": 1}}, {"from_email": false}, {"from_email": " "},
		{"smart_sending": "yes"}, {"silent_skip": 1}, {"promo_code": 1}, {"promo_step": 4}, {"promo_step": "2"},
		{"promo_tags": "x"}, {"promo_tags": []any{1}}, {"audience": nil},
		{"promo_code": "", "promo_step": 2}, {"promo_code": "", "promo_tags": []string{"x"}},
		{},
	}
	for _, ch := range bad {
		for _, preview := range []bool{true, false} {
			if code, msg := f.put(t, setAdmin, a, ids, preview, ch); code != http.StatusBadRequest {
				t.Fatalf("%v: %d %s", ch, code, msg)
			}
		}
	}
	// No changes object at all, and an unknown top-level key.
	for _, body := range []string{`{"expect":[` + itoa(a) + `]}`, `{"expect":[` + itoa(a) + `],"changes":{"name":"X Sale"},"force":true}`} {
		if code, msg := f.putRoute(t, setAdmin, a, body); code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", body, code, msg)
		}
	}
	f.sameSnap(t, "strict", before)
}

// E13 -- the GET shape.
func TestCampaignSetGet(t *testing.T) {
	f := newSetFx(t)
	a := f.add(sc{name: "Shape Sale", attribs: map[string]any{"smart_sending": false, "promo_code": "SH", "promo_step": 2,
		"promo_tags": []string{"winter"}, "audience": "charity", "silent_skip": true}})
	b := f.add(sc{name: "Shape Sale", lang: "es", attribs: map[string]any{"promo_code": "SH"}})
	f.h.db.MustExec(`INSERT INTO campaign_utm (campaign_id, utm_campaign, source) VALUES ($1, 'acme_shape_es', 'set')`, b)

	read := func() map[string]any {
		t.Helper()
		code, body := f.getRoute(t, setEditor, a, "")
		if code != http.StatusOK {
			t.Fatalf("GET: %d %s", code, body)
		}
		var w struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &w); err != nil {
			t.Fatal(err)
		}
		return w.Data
	}
	d := read()
	members := d["members"].([]any)
	if len(members) != 2 {
		t.Fatalf("members %d", len(members))
	}
	// Newest first.
	if int(members[0].(map[string]any)["id"].(float64)) != b {
		t.Fatal("members are not newest first")
	}
	var ma, mb map[string]any
	for _, m := range members {
		mm := m.(map[string]any)
		if int(mm["id"].(float64)) == a {
			ma = mm
		} else {
			mb = mm
		}
	}
	if body, _ := ma["body"].(string); body != "" {
		t.Fatalf("the member carries a body: %q", body)
	}
	if ma["smart_sending"] != false || ma["promo_code"] != "SH" || ma["promo_step"] != float64(2) ||
		fmt.Sprint(ma["promo_tags"]) != "[winter]" || ma["audience_key"] != "charity" || ma["silent_skip"] != true {
		t.Fatalf("effective fields: %v", ma)
	}
	if mb["smart_sending"] != true || mb["utm_campaign"] != "acme_shape_es" {
		t.Fatalf("member b: smart_sending %v utm %v", mb["smart_sending"], mb["utm_campaign"])
	}
	if _, ok := ma["utm_campaign"]; !ok {
		t.Fatal("no utm_campaign key")
	}
	fields := d["fields"].([]any)
	if len(fields) != 10 || len(campaignSetFields) != 10 {
		t.Fatalf("fields %d", len(fields))
	}
	for i, fl := range fields {
		m := fl.(map[string]any)
		if m["id"] != campaignSetFields[i].ID || m["hashed"] != campaignSetFields[i].Hashed || len(m) != 2 {
			t.Fatalf("field %d: %v", i, m)
		}
	}
	if d["review_enabled"] != false {
		t.Fatal("review_enabled with the gate off")
	}
	ko.Set("app.review_url", "http://review.example.test")
	t.Cleanup(func() { ko.Set("app.review_url", "") })
	if read()["review_enabled"] != true {
		t.Fatal("review_enabled with the gate on")
	}
}
