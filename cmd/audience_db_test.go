package main

// Fork (audience select) -- integrations listmonk/AUDIENCE-SELECT-SPEC A1, A6, A7, A15, A16 against a
// real database, through the REAL statements and functions: the registry's agreement with the SQL
// dispatch (audience_members), the three count queries' overrides (get-campaign-lang-audience,
// get-campaign-silent-audience, get-campaign-promo-audience) against the same values saved, the
// audience-preview route, the curated-creator exclusion (applied once in audience_members, a stub second
// audience included) and the curated_creators feed with the keyset paging of both feeds. Shares
// newLinkHarness / ssFixture / charityWorld / silentWorld (LISTMONK_TEST_PG opt-in). The gate (A3), the
// claim (A4) and the classed readers (A5) are charity_db_test.go. Fixture names are acme.test /
// beta.test / gmail.com only.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

// members is audience_members(camp, key) as sorted ids.
func audienceMembersOf(t *testing.T, h *linkHarness, camp int, key string) []int {
	t.Helper()
	ids := []int{}
	if err := h.db.Select(&ids, `SELECT subscriber_id FROM audience_members($1, $2) ORDER BY subscriber_id`, camp, key); err != nil {
		t.Fatalf("audience_members(%d, %q): %v", camp, key, err)
	}
	return ids
}

// --- A1 -- the registry's keys agree with the SQL dispatch ---

func TestAudienceRegistryAgreement(t *testing.T) {
	w := newCharityWorld(t)
	f, h := w.f, w.h

	// One seeder per registry key: it makes exactly one member of that audience on the target list.
	// A registry row added without a seeder here fails this test (and so without a dispatch branch).
	seeders := map[string]func() int{
		"charity": func() int {
			w.creator("SeedCr", "seedslug", "auto")
			return w.member("seed@acme.test", `{"shop_links": {"acme": `+link("creator", "seedslug")+`}}`)
		},
	}
	camp := f.camp("Registry", false, "regular", "draft", `{}`, w.target)
	for _, a := range models.Audiences {
		seed, ok := seeders[a.Key]
		if !ok {
			t.Fatalf("registry key %q has no seeder in this test -- add one (and its audience_members branch)", a.Key)
		}
		id := seed()
		if got := audienceMembersOf(t, h, camp, a.Key); !has(got, id) {
			t.Fatalf("registry key %q: audience_members %v lacks the seeded member %d (no dispatch branch?)", a.Key, got, id)
		}
	}
	// An unregistered key returns nobody (the dispatch's fail-closed default).
	for _, k := range []string{"nope", "", "Charity", "charity "} {
		if got := audienceMembersOf(t, h, camp, k); len(got) != 0 {
			t.Fatalf("unregistered key %q: audience_members %v, want nobody", k, got)
		}
	}
	// And the other direction: every key the deployed dispatch names is a registry key.
	var def string
	if err := h.db.Get(&def, `SELECT pg_get_functiondef('audience_members(int, text)'::regprocedure)`); err != nil {
		t.Fatal(err)
	}
	sqlKeys := []string{}
	for _, m := range regexp.MustCompile(`p_key = '([^']+)'`).FindAllStringSubmatch(def, -1) {
		sqlKeys = append(sqlKeys, m[1])
	}
	goKeys := []string{}
	for _, a := range models.Audiences {
		goKeys = append(goKeys, a.Key)
	}
	sort.Strings(sqlKeys)
	sort.Strings(goKeys)
	if fmt.Sprint(sqlKeys) != fmt.Sprint(goKeys) {
		t.Fatalf("dispatch keys %v, registry keys %v -- they must agree", sqlKeys, goKeys)
	}
}

// --- A6 -- the three count queries: overrides equal the same values saved, and every skip count is
// intersected with the overridden audience ---

func TestAudienceOverrides(t *testing.T) {
	w := newSilentWorld(t)
	f, h := w.f, w.h
	h.db.MustExec(`INSERT INTO charity_creators (creator_id, slug, charity_id, as_of) VALUES ('Cr1', 'alice', 'auto', NOW())`)
	attr := func(lang string) string {
		return `{"lang": "` + lang + `", "shop_links": {"acme": ` + link("creator", "alice") + `}}`
	}
	setAttribs := func(sub int, a string) {
		h.db.MustExec(`UPDATE subscribers SET attribs = $2::JSONB WHERE id = $1`, sub, a)
	}
	// Silent candidates (three observable broadcasts, no opens): one in the audience, one out, per language.
	silIn := w.member("in@gmail.com", w.three)
	setAttribs(silIn, attr("en"))
	silOut := w.member("out@gmail.com", w.three)
	setAttribs(silOut, `{"lang": "en"}`)
	frIn := w.member("frin@gmail.com", w.three)
	setAttribs(frIn, attr("fr"))
	frOut := w.member("frout@gmail.com", w.three)
	setAttribs(frOut, `{"lang": "fr"}`)
	// Promo purchasers: one in the audience, one out.
	buyIn := w.member("buyin@acme.test")
	setAttribs(buyIn, attr("en"))
	buyOut := w.member("buyout@acme.test")
	setAttribs(buyOut, `{"lang": "en"}`)
	w.buy("o1", "promotion", "Deal-3", "buyin@acme.test", "1 day")
	w.buy("o2", "promotion", "Deal-3", "buyout@acme.test", "1 day")
	plain := w.member("plain@acme.test")
	setAttribs(plain, `{"lang": "en"}`)
	_ = silOut
	_ = frOut
	_ = plain

	base := `"promo_code": "C", "promo_step": 2, "promo_tags": ["deal-3"], "silent_skip": true`
	camp := f.camp("Draft", false, "regular", "draft", `{"lang": "en", `+base+`}`, w.target)

	type all struct {
		lang   string
		silent string
		promo  string
	}
	read := func(aud, lang *string) all {
		t.Helper()
		la, err := h.app.core.CampaignAudiencePreview(camp, aud, lang)
		if err != nil {
			t.Fatal(err)
		}
		si, err := h.app.core.CampaignSilentAudience(camp, aud, lang)
		if err != nil {
			t.Fatal(err)
		}
		pr, err := h.app.core.CampaignPromoAudience(camp, nil, nil, nil, aud, lang)
		if err != nil {
			t.Fatal(err)
		}
		pr.LastReceivedAt.Valid = false // a timestamp, not a count
		return all{fmt.Sprintf("%+v", la), fmt.Sprintf("%+v", si), fmt.Sprintf("%+v", pr)}
	}
	save := func(aud, lang string) {
		a := `{"lang": "` + lang + `", ` + base
		if aud != "" {
			a += `, "audience": "` + aud + `"`
		}
		h.db.MustExec(`UPDATE campaigns SET attribs = $2::JSONB WHERE id = $1`, camp, a+"}")
	}
	for _, aud := range []string{"", "charity"} {
		for _, lang := range []string{"en", "fr"} {
			save("", "en") // the stored state the overrides stand in for
			a, l := aud, lang
			over := read(&a, &l)
			save(aud, lang)
			saved := read(nil, nil)
			if over != saved {
				t.Fatalf("audience %q lang %q: overrides differ from the saved values\n override %+v\n saved    %+v", aud, lang, over, saved)
			}
		}
	}

	// The intersection itself (precedence: audience first), on the override path.
	save("", "en")
	charity, en, fr := "charity", "en", "fr"
	la, _ := h.app.core.CampaignAudiencePreview(camp, &charity, &en)
	if la.Total != 5 || la.AudienceExcluded != 3 || la.PurchasedSkipped != 1 || la.SilentSkipped != 1 || la.ToSend() != 0 ||
		!la.AudienceKey.Valid || la.AudienceKey.String != "charity" {
		t.Fatalf("lang-audience charity/en %+v (to send %d), want total 5, excluded 3, purchased 1, silent 1", la, la.ToSend())
	}
	whole := ""
	lw, _ := h.app.core.CampaignAudiencePreview(camp, &whole, &en)
	if lw.AudienceExcluded != 0 || lw.AudienceKey.Valid || lw.PurchasedSkipped != 2 || lw.SilentSkipped != 2 {
		t.Fatalf("lang-audience whole/en %+v, want excluded 0, purchased 2, silent 2", lw)
	}
	if s, _ := h.app.core.CampaignSilentAudience(camp, &charity, &en); s.Skipped != 1 {
		t.Fatalf("silent preview charity/en %+v, want 1 (only the member)", s)
	}
	if s, _ := h.app.core.CampaignSilentAudience(camp, &whole, &en); s.Skipped != 2 {
		t.Fatalf("silent preview whole/en %+v, want 2", s)
	}
	if s, _ := h.app.core.CampaignSilentAudience(camp, &charity, &fr); s.Skipped != 1 {
		t.Fatalf("silent preview charity/fr %+v, want 1 (the French member)", s)
	}
	if p, _ := h.app.core.CampaignPromoAudience(camp, nil, nil, nil, &charity, &en); p.Skipped != 1 {
		t.Fatalf("promo preview charity/en %+v, want 1 (only the member buyer)", p)
	}
	if p, _ := h.app.core.CampaignPromoAudience(camp, nil, nil, nil, &whole, &en); p.Skipped != 2 {
		t.Fatalf("promo preview whole/en %+v, want 2", p)
	}
	// The served campaign path (nil, nil) is the stored state.
	served, _ := h.app.core.CampaignLangAudience(camp)
	if served != lw {
		t.Fatalf("served %+v, want the stored whole/en %+v", served, lw)
	}
}

// --- A7 / A14 -- the preview route: the campaign GET's permission, the override domain ---

func TestAudiencePreviewRoute(t *testing.T) {
	w := newCharityWorld(t)
	f, h := w.f, w.h
	w.creator("Cr1", "alice", "auto")
	w.member("in@acme.test", `{"lang": "en", "shop_links": {"acme": `+link("creator", "alice")+`}}`)
	w.member("out@acme.test", `{"lang": "en"}`)
	w.member("fr@acme.test", `{"lang": "fr"}`)
	other := f.list("Other", "brand:acme")
	camp := f.camp("Draft", false, "regular", "draft", `{"lang": "en"}`, w.target)

	call := func(u auth.User, handler echo.HandlerFunc, q url.Values) (int, string) {
		e := echo.New()
		rec := httptest.NewRecorder()
		c := e.NewContext(httptest.NewRequest(http.MethodGet, "/?"+q.Encode(), nil), rec)
		c.Set("id", camp)
		c.Set(auth.UserHTTPCtxKey, u)
		if err := handler(c); err != nil {
			if he, ok := err.(*echo.HTTPError); ok {
				return he.Code, fmt.Sprint(he.Message)
			}
			t.Fatalf("handler: %v", err)
		}
		return rec.Code, rec.Body.String()
	}
	type out struct {
		Data struct {
			Total            int     `json:"total"`
			NoLang           int     `json:"no_lang"`
			AudienceKey      *string `json:"audience_key"`
			AudienceExcluded int     `json:"audience_excluded"`
			Skipped          int     `json:"skipped"`
			ToSend           int     `json:"to_send"`
		} `json:"data"`
	}
	member := baUser([]string{auth.PermCampaignsGet}, w.target)
	get := func(q url.Values) out {
		t.Helper()
		code, body := call(member, h.app.GetCampaignAudiencePreview, q)
		var o out
		if code != http.StatusOK || json.Unmarshal([]byte(body), &o) != nil {
			t.Fatalf("preview %v: %d %s", q, code, body)
		}
		return o
	}
	if o := get(url.Values{}); o.Data.Total != 2 || o.Data.AudienceKey != nil || o.Data.AudienceExcluded != 0 || o.Data.ToSend != 2 {
		t.Fatalf("no overrides %+v", o.Data)
	}
	if o := get(url.Values{"audience": {"charity"}}); o.Data.Total != 2 || o.Data.AudienceKey == nil || *o.Data.AudienceKey != "charity" ||
		o.Data.AudienceExcluded != 1 || o.Data.ToSend != 1 {
		t.Fatalf("audience=charity %+v", o.Data)
	}
	if o := get(url.Values{"audience": {"charity"}, "lang": {"fr"}}); o.Data.Total != 1 || o.Data.AudienceExcluded != 1 || o.Data.ToSend != 0 {
		t.Fatalf("audience=charity lang=fr %+v", o.Data)
	}
	h.db.MustExec(`UPDATE campaigns SET attribs = '{"lang": "en", "audience": "charity"}' WHERE id = $1`, camp)
	if o := get(url.Values{"audience": {""}}); o.Data.AudienceKey != nil || o.Data.AudienceExcluded != 0 || o.Data.ToSend != 2 {
		t.Fatalf("audience='' over a stored charity %+v", o.Data)
	}
	for _, q := range []url.Values{{"audience": {"nope"}}, {"lang": {""}}, {"lang": {"pt"}}, {"audience": {"Charity"}}} {
		if code, _ := call(member, h.app.GetCampaignAudiencePreview, q); code != http.StatusBadRequest {
			t.Errorf("%v: %d, want 400", q, code)
		}
	}
	// The silent and promo previews take the same parameters and refuse the same values.
	h.app.auth = &auth.Auth{}
	if code, _ := call(member, h.app.GetCampaignSilentAudience, url.Values{"audience": {"nope"}}); code != http.StatusBadRequest {
		t.Errorf("silent-audience audience=nope: %d, want 400", code)
	}
	if code, _ := call(member, h.app.GetCampaignSilentAudience, url.Values{"audience": {"charity"}, "lang": {"fr"}}); code != http.StatusOK {
		t.Errorf("silent-audience with overrides: %d, want 200", code)
	}
	if code, _ := promoCall(t, h, perms("editor", auth.PermCampaignsManageAll), camp, url.Values{"lang": {"xx"}}); code != http.StatusBadRequest {
		t.Errorf("promo-audience lang=xx: %d, want 400", code)
	}
	// The campaign GET's permission: an outsider gets the same refusal from both.
	outsider := baUser([]string{auth.PermCampaignsGet}, other)
	gc, gb := call(outsider, h.app.GetCampaign, url.Values{})
	pc, pb := call(outsider, h.app.GetCampaignAudiencePreview, url.Values{})
	if gc == http.StatusOK || gc != pc || gb != pb {
		t.Fatalf("outsider: campaign GET %d %q, audience-preview %d %q -- want the same refusal", gc, gb, pc, pb)
	}
	// The served campaign JSON: audience_key and audience_excluded, never charity_audience.
	_, cb := call(member, h.app.GetCampaign, url.Values{})
	var cg struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(cb), &cg); err != nil {
		t.Fatal(err)
	}
	if cg.Data["audience_key"] != "charity" || cg.Data["audience_excluded"] != float64(1) {
		t.Fatalf("served audience_key %v audience_excluded %v", cg.Data["audience_key"], cg.Data["audience_excluded"])
	}
	for _, k := range []string{"charity_audience", "audience_charity_skipped"} {
		if _, ok := cg.Data[k]; ok {
			t.Fatalf("served campaign still carries %s", k)
		}
	}
}

// --- A7 -- the API: attribs.audience absent or a known string accepted, anything else refused; the
// retired charity_audience refused with the message naming audience (through validateCampaignFields,
// the create / update / test-send path) ---

func TestCampaignAudienceValidation(t *testing.T) {
	f, tagged, _ := newPersonaFixture(t)
	req := func(attribs models.JSON) campReq {
		return campReq{
			Campaign: models.Campaign{
				Name: "C", Subject: "s", FromEmail: pfBrandFrom, Body: "hello", Messenger: "email",
				ContentType: models.CampaignContentTypePlain, Type: models.CampaignTypeRegular, Attribs: attribs,
			},
			ListIDs: []int{tagged},
		}
	}
	invalid := f.h.app.i18n.T("campaigns.invalidAudience")
	legacy := f.h.app.i18n.T("campaigns.legacyCharityAudience")
	if !strings.Contains(legacy, "audience") || strings.HasPrefix(legacy, "campaigns.") {
		t.Fatalf("the legacy message %q does not name audience (or the i18n key is missing)", legacy)
	}
	for _, c := range []struct {
		attribs models.JSON
		want    string
	}{
		{models.JSON{"lang": "en"}, ""},
		{models.JSON{"lang": "en", "audience": "charity"}, ""},
		{models.JSON{"lang": "en", "audience": ""}, invalid},
		{models.JSON{"lang": "en", "audience": "nope"}, invalid},
		{models.JSON{"lang": "en", "audience": true}, invalid},
		{models.JSON{"lang": "en", "charity_audience": true}, legacy},
		{models.JSON{"lang": "en", "charity_audience": false, "audience": "charity"}, legacy},
	} {
		_, err := f.h.app.validateCampaignFields(req(c.attribs))
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%v: %q, want %q", c.attribs, got, c.want)
		}
	}
}

// --- A15 -- an active curated creator is never an audience member ---

func TestAudienceCreatorExclusion(t *testing.T) {
	w := newCharityWorld(t)
	f, h := w.f, w.h
	w.creator("Cr1", "alice", "auto")
	attr := `{"shop_links": {"acme": ` + link("creator", "alice") + `}}`
	cur := func(id, email string, canceled bool) {
		t.Helper()
		var c any
		if canceled {
			c = time.Now().Add(-time.Hour)
		}
		h.db.MustExec(`INSERT INTO curated_creators (creator_id, email_hash, canceled_at, as_of) VALUES ($1, promo_email_hash($2), $3, NOW())`, id, email, c)
	}
	customer := w.member("customer@acme.test", attr)
	activeAttr := w.member("active@acme.test", attr)                // no attribs.creator, no self link
	activeBuyer := w.member("buyer@acme.test", `{}`)                // the purchase half
	dotted := w.member("j.o.e@gmail.com", attr)                     // the registry holds joe@gmail.com
	resigned := w.member("resigned@acme.test", attr)                // every identity canceled
	mixed := w.member("mixed@acme.test", attr)                      // one active + one canceled identity
	withMarker := w.member("marker@acme.test", `{"creator": {"id": "k1"}, "shop_links": {"acme": `+link("creator", "alice")+`}}`)
	w.bought("o1", "Cr1", "buyer@acme.test")
	cur("K-active", "active@acme.test", false)
	cur("K-buyer", "BUYER@acme.test ", false)
	cur("K-joe", "joe@googlemail.com", false)
	cur("K-res1", "resigned@acme.test", true)
	cur("K-res2", "resigned@acme.test", true)
	cur("K-mix1", "mixed@acme.test", false)
	cur("K-mix2", "mixed@acme.test", true)
	cur("K-marker", "marker@acme.test", false)

	camp := f.camp("Giving", false, "regular", "draft", `{"audience": "charity"}`, w.target)
	got := audienceMembersOf(t, h, camp, "charity")
	if !has(got, customer) || !has(got, resigned) {
		t.Fatalf("audience %v lacks the customer %d or the resigned creator %d", got, customer, resigned)
	}
	for name, id := range map[string]int{"active (attribution)": activeAttr, "active (purchase)": activeBuyer,
		"gmail dot variant": dotted, "one active + one canceled": mixed, "active with attribs.creator": withMarker} {
		if has(got, id) {
			t.Errorf("%s (%d) is an audience member: %v", name, id, got)
		}
	}
	// charity_audience itself is unchanged: it still returns the creator customers (the exclusion lives
	// only in audience_members).
	var raw []int
	h.db.Select(&raw, `SELECT subscriber_id FROM charity_audience($1) ORDER BY subscriber_id`, camp)
	for _, id := range []int{activeAttr, activeBuyer, dotted, mixed} {
		if !has(raw, id) {
			t.Errorf("charity_audience lost %d (it must stay byte-identical) %v", id, raw)
		}
	}
	// The served count agrees (the exclusion reaches To send).
	a, err := h.app.core.CampaignLangAudience(camp)
	if err != nil || a.AudienceExcluded != a.Total-len(got) {
		t.Fatalf("served %+v %v, members %v", a, err, got)
	}

	// A second audience is excluded too: a stub key added to the dispatch the way the runbook says (one
	// membership function, one branch), with every list member as its rows.
	h.db.MustExec(`CREATE OR REPLACE FUNCTION stub_audience(camp_id INT) RETURNS TABLE (subscriber_id INT) AS $$
		SELECT DISTINCT sl.subscriber_id FROM campaign_lists cl JOIN subscriber_lists sl ON (sl.list_id = cl.list_id)
		WHERE cl.campaign_id = camp_id; $$ LANGUAGE sql STABLE`)
	ddl := migrationDispatchDDL(t)
	stubbed := strings.Replace(ddl, "WHERE p_key = 'charity'\n",
		"WHERE p_key = 'charity'\n        UNION ALL SELECT y.subscriber_id FROM stub_audience(camp_id) y WHERE p_key = 'stub'\n", 1)
	if stubbed == ddl {
		t.Fatal("could not add the stub branch to audience_members")
	}
	h.db.MustExec(stubbed)
	stub := audienceMembersOf(t, h, camp, "stub")
	if !has(stub, customer) || !has(stub, resigned) {
		t.Fatalf("stub audience %v lacks the plain members", stub)
	}
	for _, id := range []int{activeAttr, activeBuyer, dotted, mixed, withMarker} {
		if has(stub, id) {
			t.Errorf("stub audience holds active creator %d: %v", id, stub)
		}
	}
	h.db.MustExec(ddl) // restore the real dispatch
}

// migrationDispatchDDL is the audience_members statement as schema.sql declares it (the migration's DDL
// verbatim -- v6_2_49_db_test.go asserts that), through the end of its $$ body.
func migrationDispatchDDL(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, "CREATE OR REPLACE FUNCTION audience_members")
	if i < 0 {
		t.Fatal("no audience_members in schema.sql")
	}
	end := "$$ LANGUAGE sql STABLE;"
	j := strings.Index(s[i:], end)
	if j < 0 {
		t.Fatal("audience_members has no end in schema.sql")
	}
	return s[i : i+j+len(end)]
}

// --- A16 -- the curated_creators feed and the keyset paging of both feeds ---

func TestCuratedCreatorsFeed(t *testing.T) {
	h := newLinkHarness(t)
	h.app.auth = &auth.Auth{}
	writer := perms("listmonk_sync", auth.PermSubscribersManage)
	reader := perms("listmonk_agent", auth.PermSubscribersGetAll)
	put := func(body string) (int, string) {
		return convCall(t, writer, http.MethodPut, "/api/curated-creators", body, h.app.auth.Perm(h.app.PutCuratedCreators, "subscribers:manage"))
	}
	hash := func(c string) string { return strings.Repeat(c, 64) }
	t0 := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	ts := func(d time.Duration) string { return t0.Add(d).Format(time.RFC3339) }
	cr := func(id, h, canceled, at string) string {
		s := fmt.Sprintf(`{"creator_id": %q, "email_hash": %q, "as_of": %q`, id, h, at)
		if canceled != "" {
			s += fmt.Sprintf(`, "canceled_at": %q`, canceled)
		}
		return s + "}"
	}
	body := func(rows ...string) string { return `{"creators": [` + strings.Join(rows, ",") + `]}` }
	row := func(id string) string {
		var out []string
		h.db.Select(&out, `SELECT email_hash || '/' || (canceled_at IS NULL)::TEXT || '/' || TO_CHAR(as_of AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS')
			FROM curated_creators WHERE creator_id = $1`, id)
		return strings.Join(out, " ")
	}
	type resp struct {
		Data struct {
			Written int `json:"written"`
			Kept    []struct {
				CreatorID  string  `json:"creator_id"`
				CanceledAt *string `json:"canceled_at"`
			} `json:"kept"`
		} `json:"data"`
	}
	parse := func(code int, b string) resp {
		t.Helper()
		if code != http.StatusOK {
			t.Fatalf("PUT %d %s", code, b)
		}
		var r resp
		if err := json.Unmarshal([]byte(b), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	at := func(d time.Duration) string { return t0.Add(d).Format("2006-01-02T15:04:05") }

	// Duplicate ids in one body keep the newest.
	r := parse(put(body(cr("K1", hash("a"), "", ts(0)), cr("K1", hash("b"), ts(0), ts(time.Minute)), cr("K2", hash("c"), "", ts(0)))))
	if r.Data.Written != 2 || len(r.Data.Kept) != 0 || row("K1") != hash("b")+"/false/"+at(time.Minute) {
		t.Fatalf("first write %+v, K1 %q", r.Data, row("K1"))
	}
	// Newer wins; an older as_of is kept and listed with the stored canceled_at.
	r = parse(put(body(cr("K1", hash("d"), "", ts(-time.Hour)))))
	if r.Data.Written != 0 || len(r.Data.Kept) != 1 || r.Data.Kept[0].CreatorID != "K1" || r.Data.Kept[0].CanceledAt == nil {
		t.Fatalf("older write %+v", r.Data)
	}
	if row("K1") != hash("b")+"/false/"+at(time.Minute) {
		t.Fatalf("K1 after an older write %q", row("K1"))
	}
	// Equal rewrites (a reactivation at the same instant -- a re-delivery is idempotent).
	r = parse(put(body(cr("K1", hash("e"), "", ts(time.Minute)))))
	if r.Data.Written != 1 || row("K1") != hash("e")+"/true/"+at(time.Minute) {
		t.Fatalf("equal write %+v, K1 %q", r.Data, row("K1"))
	}
	// Refusals write nothing.
	for name, b := range map[string]string{
		"no creators":        `{}`,
		"upper-case hash":    body(cr("K9", strings.Repeat("A", 64), "", ts(0))),
		"short hash":         body(cr("K9", strings.Repeat("a", 63), "", ts(0))),
		"non-hex hash":       body(cr("K9", strings.Repeat("g", 64), "", ts(0))),
		"empty id":           body(cr("", hash("a"), "", ts(0))),
		"bad as_of":          body(cr("K9", hash("a"), "", "yesterday")),
		"as_of 2 days ahead": body(cr("K9", hash("a"), "", time.Now().Add(48*time.Hour).UTC().Format(time.RFC3339))),
		"bad canceled_at":    body(cr("K9", hash("a"), "soon", ts(0))),
	} {
		if code, _ := put(b); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if row("K9") != "" {
		t.Fatal("a refused body wrote a row")
	}
	// The writer route needs subscribers:manage.
	if code, _ := convCall(t, reader, http.MethodPut, "/api/curated-creators", body(cr("K5", hash("a"), "", ts(0))),
		h.app.auth.Perm(h.app.PutCuratedCreators, "subscribers:manage")); code != http.StatusForbidden {
		t.Fatalf("PUT as a reader: %d", code)
	}

	get := func(path string, handler echo.HandlerFunc) string {
		t.Helper()
		code, b := convCall(t, reader, http.MethodGet, path, "", h.app.auth.Perm(handler, "subscribers:get_all"))
		if code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, code, b)
		}
		return b
	}
	if b := get("/api/curated-creators", h.app.GetCuratedCreators); !strings.Contains(b, `"rows":2`) || !strings.Contains(b, `"active":2`) {
		t.Fatalf("summary %s", b)
	}
	if b := get("/api/curated-creators?creator_id=K2", h.app.GetCuratedCreators); !strings.Contains(b, `"email_hash":"`+hash("c")+`"`) {
		t.Fatalf("row %s", b)
	}
	if b := get("/api/curated-creators?creator_id=none", h.app.GetCuratedCreators); !strings.Contains(b, `"data":null`) {
		t.Fatalf("absent row %s", b)
	}

	// Keyset paging of both feeds returns every row once.
	for i := 0; i < 5; i++ {
		h.db.MustExec(`INSERT INTO curated_creators (creator_id, email_hash, as_of) VALUES ($1, $2, NOW())`, fmt.Sprintf("P%d", i), hash("f"))
		h.db.MustExec(`INSERT INTO charity_creators (creator_id, charity_id, as_of) VALUES ($1, 'auto', NOW())`, fmt.Sprintf("Q%d", i))
	}
	page := func(base string, handler echo.HandlerFunc) []string {
		t.Helper()
		ids, after := []string{}, ""
		for n := 0; n < 20; n++ {
			b := get(base+"?limit=2&after="+url.QueryEscape(after), handler)
			var p struct {
				Data struct {
					Results []struct {
						CreatorID string `json:"creator_id"`
					} `json:"results"`
					Next *string `json:"next"`
				} `json:"data"`
			}
			if err := json.Unmarshal([]byte(b), &p); err != nil {
				t.Fatal(err)
			}
			for _, r := range p.Data.Results {
				ids = append(ids, r.CreatorID)
			}
			if p.Data.Next == nil {
				return ids
			}
			after = *p.Data.Next
		}
		t.Fatal("paging never ended")
		return nil
	}
	if got := page("/api/curated-creators", h.app.GetCuratedCreators); fmt.Sprint(got) != "[K1 K2 P0 P1 P2 P3 P4]" {
		t.Fatalf("curated pages %v", got)
	}
	if got := page("/api/charity/creators", h.app.GetCharityCreators); fmt.Sprint(got) != "[Q0 Q1 Q2 Q3 Q4]" {
		t.Fatalf("charity pages %v", got)
	}
	if code, _ := convCall(t, reader, http.MethodGet, "/api/curated-creators?limit=5000", "",
		h.app.auth.Perm(h.app.GetCuratedCreators, "subscribers:get_all")); code != http.StatusBadRequest {
		t.Fatalf("limit 5000: %d, want 400", code)
	}
}
