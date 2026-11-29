package main

// Fork (global campaign Tags filter) -- integrations listmonk/CAMPAIGN-TAG-FILTER-SPEC I1-I6
// against a real database (LISTMONK_TEST_PG opt-in; plain go test skips). The write and its refusals
// go through the real router (newRBFixture: cookie sessions, the routes' own permission chain); the
// reads through the handlers, over newLangFixture's campaigns with some of them tagged, as
// dashboard_lang_db_test.go does. Fixture names are acme.test / example.test only.
//
// I1: PUT /api/campaigns/:id/tags writes tags and nothing else, in every status; add / remove /
// order / normalize / 400 / NULL rules. I2: refused without campaign manage on that campaign.
// I3: GET /api/campaigns/tags returns no tag from outside the caller's scope. I4: each tagged read
// returns only tagged campaigns' figures, composed with list scope and language. I5: as a scoped
// user, a tagged campaign outside the scope never shows. I6: tagged sends are campaign_send_hours
// over the whole window, sends_source "listmonk".

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/knadh/listmonk/internal/auth"
)

const testTag = "BFCM-2026"

func (h *linkHarness) setTags(id int, tags ...string) {
	h.db.MustExec(`UPDATE campaigns SET tags = $2::VARCHAR(100)[] WHERE id = $1`, id, "{"+strings.Join(tags, ",")+"}")
}

func TestCampaignTagsWrite(t *testing.T) {
	r := newRBFixture(t)
	h := r.h

	row := func(id int) (string, string) {
		var rest, tags string
		if err := h.db.QueryRow(`SELECT (TO_JSONB(c) - 'tags')::TEXT, COALESCE(tags::TEXT, 'NULL') FROM campaigns c WHERE id = $1`, id).Scan(&rest, &tags); err != nil {
			t.Fatal(err)
		}
		return rest, tags
	}
	put := func(id int, body any) (int, string) {
		rec := r.admin.json(http.MethodPut, fmt.Sprintf("/api/campaigns/%d/tags", id), body)
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}
	long := strings.Repeat("é", 100)

	finished, scheduled := r.shalaCamp, r.shalaDraft
	h.db.MustExec(`UPDATE campaigns SET status = 'scheduled', send_at = NOW() + INTERVAL '1 day' WHERE id = $1`, scheduled)
	h.db.MustExec(`UPDATE campaigns SET updated_at = NOW() - INTERVAL '3 days' WHERE id IN ($1, $2)`, finished, scheduled)

	for _, id := range []int{finished, scheduled} {
		before, tags := row(id)
		if tags != "NULL" {
			t.Fatalf("fixture %d: tags %s, want NULL", id, tags)
		}
		for _, step := range []struct {
			body   map[string]any
			stored string
			resp   string
		}{
			// Removing from NULL tags stores an empty array, never NULL.
			{map[string]any{"remove": []string{"nope"}}, "{}", `{"data":[]}`},
			// Normalised (spaces to dashes), duplicates inside add collapse, add order kept.
			{map[string]any{"add": []string{" BFCM 2026 ", "x", "x", "BFCM-2026", " "}}, "{BFCM-2026,x}", `{"data":["BFCM-2026","x"]}`},
			// Existing order kept; a tag already present is not added again.
			{map[string]any{"add": []string{"y", "BFCM-2026", "a"}, "remove": []string{"x", "absent"}}, "{BFCM-2026,y,a}", `{"data":["BFCM-2026","y","a"]}`},
			// remove is normalised too; exactly 100 characters is allowed.
			{map[string]any{"add": []string{long}, "remove": []string{"BFCM 2026", "y", "a"}}, "{" + long + "}", `{"data":["` + long + `"]}`},
			{map[string]any{"remove": []string{long}}, "{}", `{"data":[]}`},
		} {
			code, body := put(id, step.body)
			after, stored := row(id)
			if code != http.StatusOK || stored != step.stored || body != step.resp {
				t.Fatalf("campaign %d %v: %d %s, stored %s; want %s %s", id, step.body, code, body, stored, step.resp, step.stored)
			}
			if after != before {
				t.Fatalf("campaign %d %v: the row changed beyond tags:\n before %s\n after  %s", id, step.body, before, after)
			}
		}

		put(id, map[string]any{"add": []string{"keep"}})
		for _, bad := range []any{
			nil,
			map[string]any{"add": []string{}, "remove": []string{}},
			map[string]any{"add": []string{"  "}},
			map[string]any{"add": []string{long + "e"}},
			map[string]any{"remove": []string{long + "e"}},
			map[string]any{"add": []string{"a b"}, "remove": []string{"a-b"}},
		} {
			if code, body := put(id, bad); code != http.StatusBadRequest {
				t.Fatalf("campaign %d %v: %d %s, want 400", id, bad, code, body)
			}
			if _, stored := row(id); stored != "{keep}" {
				t.Fatalf("campaign %d %v: a refused write stored %s", id, bad, stored)
			}
		}
		put(id, map[string]any{"remove": []string{"keep"}})
	}

	// Every status.
	for _, status := range []string{"draft", "running", "paused", "cancelled", "finished"} {
		h.db.MustExec(`UPDATE campaigns SET status = $2::campaign_status WHERE id = $1`, finished, status)
		before, _ := row(finished)
		if code, body := put(finished, map[string]any{"add": []string{status}}); code != http.StatusOK {
			t.Fatalf("%s: %d %s", status, code, body)
		}
		after, stored := row(finished)
		if after != before || !strings.Contains(stored, status) {
			t.Fatalf("%s: stored %s, row changed %v", status, stored, after != before)
		}
	}

	if code, body := put(999999, map[string]any{"add": []string{"x"}}); code != http.StatusBadRequest {
		t.Fatalf("unknown campaign: %d %s, want 400", code, body)
	}
}

func TestCampaignTagsWritePermission(t *testing.T) {
	r := newRBFixture(t)

	// Shala at manage, Ruze reached only at the analytics level.
	megan, _ := r.brandRoleUser("megan", managerPerms, grant("shala", auth.BrandLevelManage), grant("", auth.BrandLevelAnalytics))
	// campaigns:manage, but every grant is analytics-level.
	analyticsManage, _ := r.brandRoleUser("am", []string{auth.PermCampaignsManage, auth.PermCampaignsGetAnalytics}, grant("ruze", auth.BrandLevelAnalytics))
	// An analytics-only user (no campaign manage permission at all).
	eliz, _ := r.brandRoleUser("eliz", []string{auth.PermCampaignsGetAnalytics}, grant("ruze", auth.BrandLevelAnalytics))
	// Ruze at manage, without campaigns:manage.
	reader, _ := r.brandRoleUser("reader", []string{auth.PermCampaignsGet, auth.PermCampaignsGetAll}, grant("ruze", auth.BrandLevelManage))

	put := func(cl *twofaClient, id int) int {
		return cl.json(http.MethodPut, fmt.Sprintf("/api/campaigns/%d/tags", id), map[string]any{"add": []string{"x"}}).Code
	}
	for _, tc := range []struct {
		name string
		cl   *twofaClient
		id   int
		want int
	}{
		{"manage on own brand", megan, r.shalaCamp, http.StatusOK},
		{"list-scoped on another brand's campaign", megan, r.ruzeSent, http.StatusForbidden},
		{"campaigns:manage with analytics-level lists only", analyticsManage, r.ruzeSent, http.StatusForbidden},
		{"analytics-only", eliz, r.ruzeSent, http.StatusForbidden},
		{"no manage permission", reader, r.ruzeSent, http.StatusForbidden},
	} {
		if got := put(tc.cl, tc.id); got != tc.want {
			t.Fatalf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
	var n int
	if err := r.h.db.Get(&n, `SELECT COUNT(*) FROM campaigns WHERE tags IS NOT NULL AND id <> $1`, r.shalaCamp); err != nil || n != 0 {
		t.Fatalf("a refused write stored tags on %d campaigns (%v)", n, err)
	}
}

func tagsBody(t *testing.T, name string, code int, body string) []string {
	t.Helper()
	if code != http.StatusOK {
		t.Fatalf("%s: %d %s", name, code, body)
	}
	var resp struct {
		Data []string `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil || resp.Data == nil {
		t.Fatalf("%s: %s: %v", name, body, err)
	}
	return resp.Data
}

func TestCampaignTagOptions(t *testing.T) {
	h := newLinkHarness(t)
	h.app.auth = &auth.Auth{}
	listA := h.baList("A", "public", "single")
	listB := h.baList("B", "private", "single")
	h.setTags(h.baCamp("A sent", "finished", 1, listA), "a-sent", "shared")
	h.setTags(h.baCamp("A draft", "draft", 0, listA), "a-draft", "shared")
	h.setTags(h.baCamp("B sent", "finished", 1, listB), "b-sent", "shared")
	h.setTags(h.baCamp("B draft", "draft", 0, listB), "b-draft")
	h.setTags(h.baCamp("A empty", "finished", 1, listA))
	h.baCamp("A null", "finished", 1, listA)

	perm := h.app.auth.Perm(h.app.GetCampaignTags, "campaigns:get_all", "campaigns:get", "campaigns:get_analytics")
	for _, tc := range []struct {
		name string
		u    auth.User
		want []string
	}{
		{"list-scoped", baUser([]string{auth.PermCampaignsGet}, listA), []string{"a-draft", "a-sent", "shared"}},
		// An analytics-only user holding a get-level list: no tag of an unstarted campaign.
		{"analytics-only", baUser([]string{auth.PermCampaignsGetAnalytics}, listA), []string{"a-sent", "shared"}},
		{"both halves", baUser([]string{auth.PermCampaignsGet, auth.PermCampaignsGetAnalytics}, listA), []string{"a-draft", "a-sent", "shared"}},
		{"get_all", baUser([]string{auth.PermCampaignsGetAll}), []string{"a-draft", "a-sent", "b-draft", "b-sent", "shared"}},
		{"list-scoped, no lists", baUser([]string{auth.PermCampaignsGet}), []string{}},
		{"analytics, no lists", baUser([]string{auth.PermCampaignsGetAnalytics}), []string{}},
	} {
		code, body := baCall(t, tc.u, "/api/campaigns/tags", perm)
		if got := tagsBody(t, tc.name, code, body); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	if code, _ := baCall(t, baUser([]string{auth.PermCampaignsManage}, listA), "/api/campaigns/tags", perm); code != http.StatusForbidden {
		t.Fatalf("no read permission: %d, want 403", code)
	}
}

func TestCampaignTagOptionsBrandRoles(t *testing.T) {
	r := newRBFixture(t)
	h := r.h
	h.setTags(r.shalaCamp, "shala-sent")
	h.setTags(r.ruzeSent, "ruze-sent")
	h.setTags(r.ruzeDraft, "ruze-draft")

	// Analytics-level lists reach the picker's half only (started campaigns), never the list's half.
	eliz, _ := r.brandRoleUser("eliz", []string{auth.PermCampaignsGetAnalytics}, grant("ruze", auth.BrandLevelAnalytics))
	getOnly, _ := r.brandRoleUser("getonly", []string{auth.PermCampaignsGet}, grant("ruze", auth.BrandLevelAnalytics))

	for _, tc := range []struct {
		name string
		cl   *twofaClient
		want []string
	}{
		{"analytics level", eliz, []string{"ruze-sent"}},
		{"campaigns:get over analytics-level lists", getOnly, []string{}},
	} {
		rec := tc.cl.json(http.MethodGet, "/api/campaigns/tags", nil)
		if got := tagsBody(t, tc.name, rec.Code, rec.Body.String()); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// newTagFixture is newLangFixture with testTag on a set of campaigns inside and outside list A, and
// another tag on one more; the rest keep NULL tags.
func newTagFixture(t *testing.T) *langFixture {
	f := newLangFixture(t)
	f.h.app.auth = &auth.Auth{}
	for name := range taggedCamps {
		f.h.setTags(f.campIDs[name], "x", testTag)
	}
	f.h.setTags(f.campIDs["None on A"], testTag+"-other")
	return f
}

var taggedCamps = map[string]bool{"EN on A": true, "FR on A": true, "ES on B": true, "FR on no list": true}

var (
	tagAdmin = baUser([]string{auth.PermListGetAll, auth.PermCampaignsGetAll, auth.PermCampaignsGet, auth.PermCampaignsGetAnalytics, "brands:get"})
	tagQ     = "?tag=" + testTag
)

// pickTagged picks the tagged campaigns, of list A only when scoped, of one language unless "".
func pickTagged(scopedA bool, lang string) func(langCamp) bool {
	return func(c langCamp) bool {
		return taggedCamps[c.name] && (!scopedA || c.list == "A") && (lang == "" || c.lang == lang)
	}
}

func (f *langFixture) tagUsers() []struct {
	name   string
	u      auth.User
	scoped bool
} {
	return []struct {
		name   string
		u      auth.User
		scoped bool
	}{
		{"unscoped", tagAdmin, false},
		{"scoped A", baUser([]string{auth.PermCampaignsGetAnalytics}, f.listA), true},
	}
}

func TestCampaignTagDashboardCounts(t *testing.T) {
	f := newTagFixture(t)
	for _, u := range f.tagUsers() {
		for _, l := range []string{"", "fr"} {
			got := countsFrom(f.langData(t, u.u, "counts", tagQ+"&lang="+l))
			if want := f.expect(pickTagged(u.scoped, l)); got != want || want.views == 0 {
				t.Fatalf("%s lang=%q: got %+v, want %+v", u.name, l, got, want)
			}
		}
		all := f.langData(t, u.u, "counts", "")
		empty := f.langData(t, u.u, "counts", "?tag=")
		if !reflect.DeepEqual(all, empty) {
			t.Fatalf("%s: tag= differs from no tag", u.name)
		}
		// Subscribers and lists are not filtered by tag.
		tagged := f.langData(t, u.u, "counts", tagQ)
		for _, k := range []string{"subscribers", "lists"} {
			if !reflect.DeepEqual(all[k], tagged[k]) {
				t.Fatalf("%s: %s changed under tag", u.name, k)
			}
		}
		if got := countsFrom(f.langData(t, u.u, "counts", "?tag=nope")); got != (langCounts{}) {
			t.Fatalf("%s unknown tag: %+v", u.name, got)
		}
	}

	// Over 100 characters is a 400 on every tagged read; never interpolated into the SQL.
	long := "?tag=" + strings.Repeat("x", 101)
	for name, h := range map[string]func(auth.User, string) (int, string){
		"counts": func(u auth.User, p string) (int, string) { return baCall(t, u, p, f.h.app.GetDashboardCounts) },
		"charts": func(u auth.User, p string) (int, string) { return baCall(t, u, p, f.h.app.GetDashboardCharts) },
		"matrix": func(u auth.User, p string) (int, string) { return baCall(t, u, p, f.h.app.GetDashboardBrandMatrix) },
		"clients": func(u auth.User, p string) (int, string) {
			return baCall(t, u, p, f.h.app.GetDashboardClients)
		},
		"countries": func(u auth.User, p string) (int, string) {
			return baCall(t, u, p, f.h.app.GetDashboardCountries)
		},
		"picker": func(u auth.User, p string) (int, string) { return baCall(t, u, p, f.h.app.GetAnalyticsCampaigns) },
	} {
		if code, body := h(tagAdmin, "/x"+long); code != http.StatusBadRequest {
			t.Fatalf("%s over-long tag: %d %s", name, code, body)
		}
		if code, body := h(tagAdmin, "/x?tag="+url.QueryEscape("' OR 1=1 --")); code != http.StatusOK {
			t.Fatalf("%s quoted tag: %d %s", name, code, body)
		}
	}
}

// taggedHours is the send hours of the picked campaigns per day offset, and their total.
func (f *langFixture) taggedHours(pick func(langCamp) bool) (map[int]int, int) {
	per, total := map[int]int{}, 0
	for _, c := range f.camps {
		if pick(c) {
			for n, v := range c.sendHours {
				per[n] += v
				total += v
			}
		}
	}
	return per, total
}

func TestCampaignTagDashboardCharts(t *testing.T) {
	f := newTagFixture(t)
	// The conversions series is drawn only while a conversions doc exists.
	f.h.db.MustExec(`INSERT INTO system_health (kind, day, status, doc) VALUES ('conversions', NOW()::DATE, 'ok', '{}'::JSONB)`)
	type point struct {
		Date  string `json:"date"`
		Count int    `json:"count"`
		Live  bool   `json:"live"`
	}
	points := func(v any) []point {
		var out []point
		b, _ := json.Marshal(v)
		_ = json.Unmarshal(b, &out)
		return out
	}
	// A list-scoped user holding campaigns:get_all: C widens to every campaign, the sends must not.
	users := f.tagUsers()
	getAll := baUser([]string{auth.PermCampaignsGetAnalytics, auth.PermCampaignsGetAll}, f.listA)

	for _, u := range users {
		for _, l := range []string{"", "fr"} {
			d := f.langData(t, u.u, "charts", tagQ+"&lang="+l)
			if d["sends_source"] != "listmonk" {
				t.Fatalf("%s lang=%q: sends_source %v", u.name, l, d["sends_source"])
			}
			per, _ := f.taggedHours(pickTagged(u.scoped, l))
			want := []point{}
			for n := 60; n >= 0; n-- {
				want = append(want, point{f.day(n), per[n], true})
			}
			if got := points(d["sends"]); !reflect.DeepEqual(got, want) {
				t.Fatalf("%s lang=%q sends\n got  %v\n want %v", u.name, l, got, want)
			}
			w := f.expect(pickTagged(u.scoped, l))
			clicks := 0
			for _, p := range points(d["clicks"]) {
				clicks += p.Count
			}
			if float64(clicks) != w.clicks {
				t.Fatalf("%s lang=%q clicks %d, want %v", u.name, l, clicks, w.clicks)
			}
			var orders float64
			for _, r := range d["conversions"].([]any) {
				orders += langNum(r.(map[string]any), "tracked", "orders")
			}
			if orders != w.tracked {
				t.Fatalf("%s lang=%q tracked %v, want %v", u.name, l, orders, w.tracked)
			}
		}
	}

	_, want := f.taggedHours(pickTagged(true, ""))
	got := 0
	for _, p := range points(f.langData(t, getAll, "charts", tagQ)["sends"]) {
		got += p.Count
	}
	if got != want {
		t.Fatalf("scoped get_all sends %d, want %d (never outside the scope)", got, want)
	}
	if s := f.langData(t, tagAdmin, "charts", "?tag=")["sends_source"]; s != "ses" {
		t.Fatalf("tag= sends_source %v, want ses", s)
	}
}

func TestCampaignTagDashboardClientsCountries(t *testing.T) {
	f := newTagFixture(t)
	for _, path := range []string{"clients", "countries"} {
		// "unscoped" runs the unscoped statement, "scoped A" the scoped one.
		for _, u := range f.tagUsers() {
			for _, l := range []string{"", "fr"} {
				d := f.langData(t, u.u, path, tagQ+"&lang="+l)
				if d["scoped"] != u.scoped {
					t.Fatalf("%s %s: scoped %v", path, u.name, d["scoped"])
				}
				var views, clicks float64
				for _, r := range d[path].([]any) {
					views += langNum(r.(map[string]any), "views")
					clicks += langNum(r.(map[string]any), "clicks")
				}
				if w := f.expect(pickTagged(u.scoped, l)); views != w.views || clicks != w.clicks {
					t.Fatalf("%s %s lang=%q: views %v clicks %v, want %v %v", path, u.name, l, views, clicks, w.views, w.clicks)
				}
			}
			if rows := f.langData(t, u.u, path, "?tag=nope")[path].([]any); len(rows) != 0 {
				t.Fatalf("%s %s unknown tag: %v", path, u.name, rows)
			}
		}
	}
}

func TestCampaignTagBrandMatrix(t *testing.T) {
	f := newTagFixture(t)
	rows := func(u auth.User, q string) (map[string]map[string]any, any) {
		d := f.langData(t, u, "brand-matrix", q)
		out := map[string]map[string]any{}
		for _, r := range d["rows"].([]any) {
			row := r.(map[string]any)
			out[row["brand"].(string)] = row
		}
		return out, d["sends_source"]
	}
	all, _ := rows(tagAdmin, "")
	scopedA := baUser([]string{auth.PermCampaignsGetAnalytics, "brands:get"}, f.listA)

	for _, u := range []struct {
		name   string
		u      auth.User
		brands map[string]string // brand -> fixture list
	}{
		{"unscoped", tagAdmin, map[string]string{"alpha": "A", "bravo": "B"}},
		{"scoped A", scopedA, map[string]string{"alpha": "A"}},
	} {
		for _, l := range []string{"", "fr"} {
			r, source := rows(u.u, tagQ+"&lang="+l)
			if source != "listmonk" || len(r) != len(u.brands) {
				t.Fatalf("%s lang=%q: sends_source %v, %d rows", u.name, l, source, len(r))
			}
			for b, list := range u.brands {
				pick := func(c langCamp) bool { return c.list == list && pickTagged(false, l)(c) }
				w := f.expect(pick)
				for k, want := range map[string]float64{"views": w.views, "clicks": w.clicks, "hard_bounces": w.hard, "complaints": w.complaints} {
					if got := langNum(r[b], k); got != want {
						t.Fatalf("%s lang=%q %s %s %v, want %v", u.name, l, b, k, got, want)
					}
				}
				if got := langNum(r[b], "tracked", "orders"); got != w.tracked {
					t.Fatalf("%s lang=%q %s tracked %v, want %v", u.name, l, b, got, w.tracked)
				}
				// Sent is the tagged campaigns' send hours over the whole window, never SES.
				_, hours := f.taggedHours(pick)
				var sent any
				if hours > 0 {
					sent = float64(hours)
				}
				if r[b]["sent"] != sent {
					t.Fatalf("%s lang=%q %s sent %v, want %v", u.name, l, b, r[b]["sent"], sent)
				}
				// Brand-level figures are unchanged.
				if l == "" {
					for _, k := range []string{"subscribers", "health", "usage"} {
						if !reflect.DeepEqual(r[b][k], all[b][k]) {
							t.Fatalf("%s %s %s changed under tag", u.name, b, k)
						}
					}
				}
			}
		}
	}
	if _, source := rows(tagAdmin, "?tag="); source != "ses" {
		t.Fatalf("tag= sends_source %v", source)
	}
}

func TestCampaignTagPickerAndMatrix(t *testing.T) {
	f := newTagFixture(t)
	h := f.h
	// A Campaign-mode set on A with one member tagged: the group holds the tagged member alone.
	twin := h.baCamp("Twin", "finished", 5, f.listA)
	h.baCamp("Twin", "finished", 5, f.listA)
	h.setTags(twin, testTag)

	ids := func(names ...string) []int {
		out := []int{}
		for _, n := range names {
			out = append(out, f.campIDs[n])
		}
		return out
	}
	adminWant := sortedInts(append(ids("EN on A", "FR on A", "ES on B", "FR on no list"), twin)...)
	scopedWant := sortedInts(append(ids("EN on A", "FR on A"), twin)...)
	grouped := func(u auth.User, q url.Values) []int {
		q.Set("grouped", "true")
		code, body := pickerReq(t, h, u, q)
		var resp struct {
			Data []cgRow `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &resp); code != http.StatusOK || err != nil {
			t.Fatalf("grouped %v: %d %s %v", q, code, body, err)
		}
		out := []int{}
		for _, row := range resp.Data {
			out = append(out, row.memberIDs(t)...)
		}
		sort.Ints(out)
		return out
	}
	q := func(kv ...string) url.Values {
		v := url.Values{"tag": {testTag}, "per_page": {"50"}}
		for i := 0; i < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}

	for _, u := range f.tagUsers() {
		want := adminWant
		if u.scoped {
			want = scopedWant
		}
		if got := pickerIDs(t, h, u.name, u.u, q()); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s picker flat: %v, want %v", u.name, got, want)
		}
		if got := grouped(u.u, q()); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s picker grouped: %v, want %v", u.name, got, want)
		}
		// The tag ANDs with the search (the grouped hit step included).
		if got := grouped(u.u, q("query", "Twin")); !reflect.DeepEqual(got, []int{twin}) {
			t.Fatalf("%s picker grouped search: %v, want [%d]", u.name, got, twin)
		}
		if got := pickerIDs(t, h, u.name, u.u, q("query", "None on A")); len(got) != 0 {
			t.Fatalf("%s picker search of an untagged campaign: %v", u.name, got)
		}
	}
	// With list_id, ANDed.
	if got := pickerIDs(t, h, "list_id=B", tagAdmin, q("list_id", fmt.Sprint(f.listB))); !reflect.DeepEqual(got, ids("ES on B")) {
		t.Fatalf("picker list_id=B: %v", got)
	}
	// The ?id= prefill is never filtered by the tag.
	if got := pickerIDs(t, h, "prefill", tagAdmin, q("id", fmt.Sprint(f.campIDs["None on A"]))); !reflect.DeepEqual(got, ids("None on A")) {
		t.Fatalf("prefill under a tag: %v", got)
	}

	// The Campaign Matrix rows carry their tags ([] for none); the pane filters on them.
	code, body := baCall(t, tagAdmin, "/api/analytics/campaigns/matrix", h.app.GetCampaignMatrix)
	if code != http.StatusOK {
		t.Fatalf("matrix: %d %s", code, body)
	}
	var resp struct {
		Data struct {
			Rows []struct {
				ID   int      `json:"id"`
				Tags []string `json:"tags"`
			} `json:"rows"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	got := map[int][]string{}
	for _, r := range resp.Data.Rows {
		got[r.ID] = r.Tags
	}
	for name, want := range map[string][]string{"EN on A": {"x", testTag}, "None on A": {testTag + "-other"}, "ES on B": {"x", testTag}} {
		if !reflect.DeepEqual(got[f.campIDs[name]], want) {
			t.Fatalf("matrix %s tags %#v, want %v", name, got[f.campIDs[name]], want)
		}
	}
	var untagged int
	if err := h.db.Get(&untagged, `SELECT id FROM campaigns WHERE name = 'Twin' AND tags IS NULL`); err != nil {
		t.Fatal(err)
	}
	if tags, ok := got[untagged]; !ok || tags == nil || len(tags) != 0 {
		t.Fatalf("matrix untagged row tags %#v (present %v), want []", tags, ok)
	}
}
