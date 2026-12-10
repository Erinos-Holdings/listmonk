package main

// Fork (charity audience) -- integrations listmonk/CHARITY-AUDIENCE-SPEC I1-I9, I12, I13, I15-I18,
// I20, I21 against a real database, through the REAL statements: charity_audience (schema.sql), the
// claim (next-campaigns, through store.NextCampaigns / the claim path), the batches
// (next-campaign-subscribers), get-campaign-lang-audience (core.CampaignLangAudience /
// CampaignAudiencePreview), the charity feed routes and the display and delivery readers of
// campaign_smart_skips. Ported to AUDIENCE-SELECT-SPEC (A3 the gate campaign_audience_key, A4 the claim
// with attribs.audience "charity" writing reason audience, A5 the classed readers reading reason
// audience); the registry, the dispatch, the overrides and the creator registry are audience_db_test.go. Shares newLinkHarness / ssFixture / claimPath (LISTMONK_TEST_PG opt-in). The
// differential runs the claim through the statement as it was before this change
// (cmd/testdata/next-campaigns.pre-charity.sql, verbatim from the previous commit) beside the current
// one. Fixture names are acme.test / beta.test only.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/models"
	"github.com/lib/pq"
)

type charityWorld struct {
	f      ssFixture
	h      *linkHarness
	target int // brand:acme
}

func newCharityWorld(t *testing.T) *charityWorld {
	h := newLinkHarness(t)
	f := ssFixture{t: t, h: h}
	return &charityWorld{f: f, h: h, target: f.list("Acme newsletter", "brand:acme")}
}

// member creates a subscriber with the attribs (JSON text) and a confirmed row on the target list.
func (w *charityWorld) member(email, attribs string) int {
	w.f.t.Helper()
	s := w.f.sub(email, "enabled")
	w.h.db.MustExec(`UPDATE subscribers SET attribs = $2::JSONB WHERE id = $1`, s, attribs)
	w.f.join(s, w.target, "confirmed")
	return s
}

// creator stores a charity_creators row; charity nil = turned off.
func (w *charityWorld) creator(id string, slug, charity any) {
	w.f.t.Helper()
	w.h.db.MustExec(`INSERT INTO charity_creators (creator_id, slug, charity_id, as_of) VALUES ($1, $2, $3, NOW())`, id, slug, charity)
}

// bought writes a creator feed row the way the promo upsert does.
func (w *charityWorld) bought(order, creatorID, email string) {
	w.f.t.Helper()
	w.h.db.MustExec(`INSERT INTO promo_purchases (order_id, kind, value, value_lc, email_hash, ordered_at, received_at)
		VALUES ($1, 'creator', $2, LOWER($2), promo_email_hash($3), NOW() - INTERVAL '30 days', NOW())`, order, creatorID, email)
}

// audience is charity_audience(camp) as sorted ids.
func (w *charityWorld) audience(camp int) []int {
	w.f.t.Helper()
	ids := []int{}
	if err := w.h.db.Select(&ids, `SELECT subscriber_id FROM charity_audience($1) ORDER BY subscriber_id`, camp); err != nil {
		w.f.t.Fatalf("charity_audience(%d): %v", camp, err)
	}
	return ids
}

func link(kind, slug string) string {
	return fmt.Sprintf(`{"url": "https://acme.test/?ref=%s", "kind": %q, "slug": %q}`, slug, kind, slug)
}

// --- I1, I2, I3, I12, I16 -- the function ---

func TestCharityAudienceFunction(t *testing.T) {
	w := newCharityWorld(t)
	f, h := w.f, w.h
	w.creator("Cr1", "Alice", "auto")
	w.creator("cr1", "carol", nil) // differs from Cr1 only in case, turned off
	w.creator("Cr2", "bob", nil)   // turned off
	w.creator("Cr3", nil, "charity-9")

	in := map[string]int{
		"attributed (slug trimmed, any case)": w.member("attr@acme.test", `{"shop_links": {"acme": {"kind": "creator", "slug": " ALICE "}}}`),
		"bought from Cr1":                     w.member("buyer@acme.test", `{}`),
		"bought from a slug-less creator":     w.member("noslug@acme.test", `{}`),
		"resigned creator, attributed":        w.member("resigned@acme.test", `{"creator": {"id": "k9", "slug": "zed", "canceledAt": "2026-10-01T00:00:00Z"}, "shop_links": {"acme": `+link("creator", "alice")+`}}`),
		"creator.id a number (not a creator)": w.member("idnum@acme.test", `{"creator": {"id": 5}, "shop_links": {"acme": `+link("creator", "alice")+`}}`),
		"unsubscribed row (any list status)":  w.member("unsub@acme.test", `{"shop_links": {"acme": `+link("creator", "alice")+`}}`),
	}
	h.db.MustExec(`UPDATE subscriber_lists SET status = 'unsubscribed' WHERE subscriber_id = $1`, in["unsubscribed row (any list status)"])
	w.bought("o1", "Cr1", "buyer@acme.test")
	w.bought("o2", "Cr3", "noslug@acme.test")

	out := map[string]int{
		"attributed to a charity-off creator (I3)":   w.member("off@acme.test", `{"shop_links": {"acme": `+link("creator", "bob")+`}}`),
		"bought from a charity-off creator (I3)":     w.member("offbuyer@acme.test", `{}`),
		"bought from cr1 -- case differs (I12)":      w.member("case@acme.test", `{}`),
		"attributed to carol, Cr1's case twin (I12)": w.member("carol@acme.test", `{"shop_links": {"acme": `+link("creator", "carol")+`}}`),
		"founder kind":                                w.member("founder@acme.test", `{"shop_links": {"acme": `+link("founder", "alice")+`}}`),
		"another brand's link":                        w.member("beta@acme.test", `{"shop_links": {"beta": `+link("creator", "alice")+`}}`),
		"active creator, attributed + bought (I2)":    w.member("creator@acme.test", `{"creator": {"id": "k1", "slug": "me"}, "shop_links": {"acme": `+link("creator", "alice")+`}}`),
		"a self link on any brand (I2)":               w.member("self@acme.test", `{"shop_links": {"beta": `+link("self", "me")+`, "acme": `+link("creator", "alice")+`}}`),
		"no link, no purchase":                        w.member("plain@acme.test", `{}`),
		"shop_links a string (I16)":                   w.member("m1@acme.test", `{"shop_links": "alice"}`),
		"shop_links an array (I16)":                   w.member("m2@acme.test", `{"shop_links": [{"kind": "creator", "slug": "alice"}]}`),
		"shop_links.acme a string (I16)":              w.member("m3@acme.test", `{"shop_links": {"acme": "alice"}}`),
		"slug a number (I16)":                         w.member("m4@acme.test", `{"shop_links": {"acme": {"kind": "creator", "slug": 7}}}`),
		"creator a string (I16)":                      w.member("m5@acme.test", `{"creator": "k1"}`),
		"creator an array (I16)":                      w.member("m6@acme.test", `{"creator": ["k1"]}`),
		"shop_links.beta a number, acme absent (I16)": w.member("m7@acme.test", `{"shop_links": {"beta": 3}}`),
	}
	w.bought("o3", "Cr2", "offbuyer@acme.test")
	w.bought("o4", "cr1", "case@acme.test")
	w.bought("o5", "Cr1", "creator@acme.test")

	camp := f.camp("Acme giving", false, "regular", "draft", `{"audience": "charity"}`, w.target)
	got := w.audience(camp)
	for name, id := range in {
		if !has(got, id) {
			t.Errorf("%s (%d): not in the charity audience %v", name, id, got)
		}
	}
	for name, id := range out {
		if has(got, id) {
			t.Errorf("%s (%d): in the charity audience %v", name, id, got)
		}
	}
	if len(got) != len(in) {
		t.Errorf("audience %v, want exactly %d members", got, len(in))
	}

	// UNGATED (D1.5): the same rows with the toggle off.
	untoggled := f.camp("Acme untoggled", false, "regular", "draft", `{}`, w.target)
	if fmt.Sprint(w.audience(untoggled)) != fmt.Sprint(got) {
		t.Errorf("an untoggled campaign's audience %v differs from %v", w.audience(untoggled), got)
	}
	// A stale purchase feed still counts (it only shrinks the audience).
	h.db.MustExec(`UPDATE promo_purchases SET received_at = NOW() - INTERVAL '30 days'`)
	if !has(w.audience(camp), in["bought from Cr1"]) {
		t.Error("a stale feed dropped the purchase half")
	}
	// No brand: no rows.
	scratch := f.list("Scratch")
	f.join(in["bought from Cr1"], scratch, "confirmed")
	if a := w.audience(f.camp("No brand", false, "regular", "draft", `{"audience": "charity"}`, scratch)); len(a) != 0 {
		t.Errorf("an unbranded campaign's audience %v", a)
	}
	// I3 -- turning Cr1 off drops both its attributed and its purchase customers.
	h.db.MustExec(`UPDATE charity_creators SET charity_id = NULL WHERE creator_id = 'Cr1'`)
	if a := w.audience(camp); has(a, in["attributed (slug trimmed, any case)"]) || has(a, in["bought from Cr1"]) {
		t.Errorf("charity off: audience %v still holds Cr1's customers", a)
	}
}

// --- AUDIENCE-SELECT A3 -- the gate (campaign_audience_key; charity_applies is no longer read) ---

func (w *charityWorld) gate(camp int, override any) *string {
	w.f.t.Helper()
	var k *string
	if err := w.h.db.Get(&k, `SELECT campaign_audience_key($1, $2::TEXT)`, camp, override); err != nil {
		w.f.t.Fatalf("campaign_audience_key(%d): %v", camp, err)
	}
	return k
}

func TestCampaignAudienceKey(t *testing.T) {
	w := newCharityWorld(t)
	f := w.f
	str := func(p *string) string {
		if p == nil {
			return "NULL"
		}
		return *p
	}
	cases := []struct {
		name         string
		evergreen    bool
		typ, attribs string
		override     any
		want         string
	}{
		{"regular, charity", false, "regular", `{"audience": "charity"}`, nil, "charity"},
		{"regular, absent", false, "regular", `{}`, nil, "NULL"},
		{"regular, empty string", false, "regular", `{"audience": ""}`, nil, "NULL"},
		{"regular, a number (non-string)", false, "regular", `{"audience": 1}`, nil, "NULL"},
		{"regular, true (non-string)", false, "regular", `{"audience": true}`, nil, "NULL"},
		{"regular, an object (non-string)", false, "regular", `{"audience": {"k": "charity"}}`, nil, "NULL"},
		{"regular, the retired boolean only", false, "regular", `{"charity_audience": true}`, nil, "NULL"},
		{"regular, an unknown key (returned: fail closed downstream)", false, "regular", `{"audience": "nope"}`, nil, "nope"},
		{"override wins over stored", false, "regular", `{}`, "charity", "charity"},
		{"override '' = whole list", false, "regular", `{"audience": "charity"}`, "", "NULL"},
		{"evergreen", true, "regular", `{"audience": "charity"}`, nil, "NULL"},
		{"evergreen, override", true, "regular", `{}`, "charity", "NULL"},
		{"opt-in", false, "optin", `{"audience": "charity"}`, nil, "NULL"},
	}
	for _, c := range cases {
		id := f.camp(c.name, c.evergreen, c.typ, "draft", c.attribs, w.target)
		if got := str(w.gate(id, c.override)); got != c.want {
			t.Errorf("%s: campaign_audience_key %s, want %s", c.name, got, c.want)
		}
	}
	// The one-argument form (the claim's call) reads the stored value.
	id := f.camp("one-arg", false, "regular", "draft", `{"audience": "charity"}`, w.target)
	var k *string
	if err := w.h.db.Get(&k, `SELECT campaign_audience_key($1)`, id); err != nil || str(k) != "charity" {
		t.Fatalf("campaign_audience_key(id) %s %v", str(k), err)
	}
	if str(w.gate(999999, nil)) != "NULL" {
		t.Error("an unknown campaign has an audience")
	}
}

// --- I4, I5, I6, I7, I18 / AUDIENCE-SELECT A4 -- the claim and the served count ---

func charityRows(t *testing.T, h *linkHarness, camp int) []int {
	t.Helper()
	ids := []int{}
	if err := h.db.Select(&ids, `SELECT subscriber_id FROM campaign_smart_skips WHERE campaign_id = $1 AND reason = 'audience' ORDER BY subscriber_id`, camp); err != nil {
		t.Fatal(err)
	}
	return ids
}

// TestAudienceClaim is TestCharityClaim ported (A4): the claim with attribs.audience "charity" behaves
// as the released charity_audience = true claim did, writing reason audience.
func TestAudienceClaim(t *testing.T) {
	w := newCharityWorld(t)
	f, h := w.f, w.h
	old := claimPath{
		nextCampaigns:   preSilentStmt(t, h.db, "next-campaigns.pre-charity.sql", "next-campaigns"),
		nextSubscribers: h.q.NextCampaignSubscribers,
	}
	cur := claimPath{nextCampaigns: h.q.NextCampaigns, nextSubscribers: h.q.NextCampaignSubscribers}

	w.creator("Cr1", "alice", "auto")
	attr := `{"shop_links": {"acme": ` + link("creator", "alice") + `}}`
	member := w.member("member@acme.test", attr)
	memberJourney := w.member("member-journey@acme.test", attr)
	memberBuyer := w.member("member-buyer@acme.test", `{}`)
	w.bought("c1", "Cr1", "member-buyer@acme.test")
	plain := w.member("plain@acme.test", `{}`)
	journey := w.member("journey@acme.test", `{}`)     // a non-member with a journey send (I5)
	purchaser := w.member("purchaser@acme.test", `{}`) // a non-member who bought the promo (I5)
	creator := w.member("creator@acme.test", `{"creator": {"id": "k1"}, "shop_links": {"acme": `+link("self", "k1")+`}}`)
	journeyList := f.list("Acme first order", "brand:acme")
	welcome := f.camp("Acme thanks", true, "regular", "running", `{}`, journeyList)
	f.send(welcome, journey, "1 hour")
	f.send(welcome, memberJourney, "1 hour")
	h.db.MustExec(`INSERT INTO promo_purchases (order_id, kind, value, value_lc, email_hash, ordered_at, received_at)
		VALUES ('p1', 'promotion', 'Deal-3', 'deal-3', promo_email_hash('purchaser@acme.test'), NOW() - INTERVAL '1 day', NOW())`)
	promo := `"promo_code": "BFCM-D3", "promo_step": 2, "promo_tags": ["deal-3"]`

	others := func(a, b int) []int {
		var all []int
		h.db.Select(&all, `SELECT id FROM campaigns WHERE id NOT IN ($1, $2)`, a, b)
		return all
	}

	// I6 / A3 -- no audience (absent, a non-string stored value, the retired boolean -- the migration
	// removed it, an SQL write could not), and an opt-in campaign with one: the claim is byte-identical to
	// the pre-charity statement and writes no audience row.
	for _, c := range []struct{ typ, attribs string }{
		{"regular", `{}`}, {"regular", `{"audience": 1}`}, {"regular", `{` + promo + `}`},
		{"regular", `{"charity_audience": true}`}, {"regular", `{"audience": ""}`}, {"optin", `{"audience": "charity"}`},
	} {
		a := f.camp("Old "+c.attribs, false, c.typ, "running", c.attribs, w.target)
		b := f.camp("New "+c.attribs, false, c.typ, "running", c.attribs, w.target)
		gotOld := old.drain(t, h, a, append(others(a, b), b))
		gotNew := cur.drain(t, h, b, append(others(a, b), a))
		if fmt.Sprint(gotOld) != fmt.Sprint(gotNew) {
			t.Fatalf("%s %s: recipients differ\n old %v\n new %v", c.typ, c.attribs, gotOld, gotNew)
		}
		var toOld, toNew int
		h.db.Get(&toOld, `SELECT to_send FROM campaigns WHERE id = $1`, a)
		h.db.Get(&toNew, `SELECT to_send FROM campaigns WHERE id = $1`, b)
		if toOld != toNew {
			t.Fatalf("%s %s: to_send old %d new %d", c.typ, c.attribs, toOld, toNew)
		}
		if o, n := skipKeys(t, h, a), skipKeys(t, h, b); o != n {
			t.Fatalf("%s %s: skip rows differ\n old %s\n new %s", c.typ, c.attribs, o, n)
		}
		if r := charityRows(t, h, b); len(r) != 0 {
			t.Fatalf("%s %s: charity rows %v", c.typ, c.attribs, r)
		}
		h.db.MustExec(`UPDATE campaigns SET status = 'cancelled' WHERE id IN ($1, $2)`, a, b)
	}
	// An evergreen with the toggle on is never claimed: no charity row.
	ev := f.camp("Evergreen on", true, "regular", "running", `{"audience": "charity"}`, w.target)
	st := &store{queries: h.q, core: h.app.core}
	if _, err := st.NextCampaigns([]int64{}, []int64{}); err != nil {
		t.Fatal(err)
	}
	if r := charityRows(t, h, ev); len(r) != 0 {
		t.Fatalf("evergreen charity rows %v", r)
	}
	h.db.MustExec(`UPDATE campaigns SET status = 'cancelled' WHERE id = $1`, ev)

	// I18 before the claim: the served count on a draft equals the claim's to_send on the same fixture.
	on := `{"audience": "charity", ` + promo + `}`
	draft := f.camp("Draft on", false, "regular", "draft", on, w.target)
	aud, err := h.app.core.CampaignLangAudience(draft)
	if err != nil {
		t.Fatal(err)
	}
	// I4 / I5 -- toggle on.
	camp := f.camp("Giving", false, "regular", "running", on, w.target)
	got := cur.drain(t, h, camp, others(camp, draft))
	if want := []int{member, memberBuyer}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("recipients %v, want %v (members minus the member's journey skip)", got, want)
	}
	nonMembers := []int{plain, journey, purchaser, creator}
	sort.Ints(nonMembers)
	if r := charityRows(t, h, camp); fmt.Sprint(r) != fmt.Sprint(nonMembers) {
		t.Fatalf("charity rows %v, want %v", r, nonMembers)
	}
	// Exactly one row each for the non-members (I5 -- the journey and the purchaser get ONLY charity).
	keys := skipKeys(t, h, camp)
	for _, s := range nonMembers {
		if n := strings.Count(" "+keys+" ", fmt.Sprintf(" %d:", s)); n != 1 {
			t.Fatalf("subscriber %d has %d skip rows: %s", s, n, keys)
		}
		if !strings.Contains(" "+keys+" ", fmt.Sprintf(" %d:audience ", s)) {
			t.Fatalf("subscriber %d is not an audience row: %s", s, keys)
		}
	}
	if !strings.Contains(keys, fmt.Sprintf("%d:lookback", memberJourney)) {
		t.Fatalf("the member's journey skip is not recorded: %s", keys)
	}
	var toSend int
	h.db.Get(&toSend, `SELECT to_send FROM campaigns WHERE id = $1`, camp)
	if toSend != len(got) {
		t.Fatalf("to_send %d, recipients %d (sent == to_send)", toSend, len(got))
	}
	if aud.ToSend() != toSend || aud.AudienceExcluded != len(nonMembers) || aud.Total != 7 ||
		!aud.AudienceKey.Valid || aud.AudienceKey.String != "charity" {
		t.Fatalf("served count %+v (to send %d), claim to_send %d", aud, aud.ToSend(), toSend)
	}
	// The three skip counts exclude charity non-members (precedence): only the member's journey skip.
	if aud.Skipped != 1 || aud.PurchasedSkipped != 0 || aud.SilentSkipped != 0 {
		t.Fatalf("served skip shares %+v, want Smart Sending 1 only", aud)
	}

	// I18 -- no audience: audience_excluded 0; the override counts the non-members anyway.
	plainDraft := f.camp("Draft off", false, "regular", "draft", `{}`, w.target)
	if a, _ := h.app.core.CampaignLangAudience(plainDraft); a.AudienceExcluded != 0 || a.AudienceKey.Valid {
		t.Fatalf("whole-list audience_excluded %d key %v", a.AudienceExcluded, a.AudienceKey)
	}
	charity := "charity"
	if a, err := h.app.core.CampaignAudiencePreview(plainDraft, &charity, nil); err != nil || a.AudienceExcluded != len(nonMembers) {
		t.Fatalf("preview %+v %v, want audience_excluded %d", a, err, len(nonMembers))
	}
	evDraft := f.camp("Evergreen draft on", true, "regular", "draft", `{"audience": "charity"}`, w.target)
	if a, _ := h.app.core.CampaignAudiencePreview(evDraft, &charity, nil); a.AudienceExcluded != 0 {
		t.Fatalf("an evergreen's preview audience_excluded %d", a.AudienceExcluded)
	}
	h.db.MustExec(`UPDATE campaigns SET status = 'cancelled' WHERE status IN ('draft', 'running')`)

	// I4 re-claim -- a claim, one batch, a pause; a new non-member above the checkpoint and a member
	// becoming a non-member below it; resumed: the new one gets a charity row, earlier rows kept, the
	// already-sent recipient never gets a row, to_send equals the recipients.
	rc := f.camp("Giving re-claim", false, "regular", "running", `{"audience": "charity"}`, w.target)
	cur.claimOnce(t, h, rc, others(rc, rc))
	first := cur.batch(t, h, rc, 1)
	if len(first) != 1 || first[0] != member {
		t.Fatalf("first batch %v, want [%d]", first, member)
	}
	before := charityRows(t, h, rc)
	late := w.member("late@acme.test", `{}`)
	h.db.MustExec(`UPDATE charity_creators SET charity_id = NULL WHERE creator_id = 'Cr1'`)
	h.db.MustExec(`UPDATE campaigns SET status = 'paused' WHERE id = $1`, rc)
	h.db.MustExec(`UPDATE campaigns SET status = 'running' WHERE id = $1`, rc)
	rest := cur.drain(t, h, rc, others(rc, rc))
	after := charityRows(t, h, rc)
	for _, s := range before {
		if !has(after, s) {
			t.Fatalf("re-claim dropped charity row %d: %v -> %v", s, before, after)
		}
	}
	if !has(after, late) || has(after, member) {
		t.Fatalf("re-claim rows %v: want the late non-member %d, never the sent member %d", after, late, member)
	}
	h.db.Get(&toSend, `SELECT to_send FROM campaigns WHERE id = $1`, rc)
	if total := len(first) + len(rest); toSend != total {
		t.Fatalf("re-claim to_send %d, recipients %d (%v + %v)", toSend, total, first, rest)
	}
	h.db.MustExec(`UPDATE campaigns SET status = 'cancelled' WHERE id = $1`, rc)

	// I7 -- fail closed: an empty charity_creators sends to nobody.
	h.db.MustExec(`DELETE FROM charity_creators`)
	fc := f.camp("Giving empty", false, "regular", "running", `{"audience": "charity"}`, w.target)
	if got := cur.drain(t, h, fc, others(fc, fc)); len(got) != 0 {
		t.Fatalf("empty charity_creators sent to %v", got)
	}
	var auds int
	h.db.Get(&auds, `SELECT COUNT(DISTINCT subscriber_id) FROM subscriber_lists WHERE list_id = $1 AND status <> 'unsubscribed'`, w.target)
	if r := charityRows(t, h, fc); len(r) != auds {
		t.Fatalf("fail closed: %d charity rows, audience %d", len(r), auds)
	}
	h.db.Get(&toSend, `SELECT to_send FROM campaigns WHERE id = $1`, fc)
	if toSend != 0 {
		t.Fatalf("fail closed to_send %d", toSend)
	}
	h.db.MustExec(`UPDATE campaigns SET status = 'cancelled' WHERE id = $1`, fc)

	// AUDIENCE-SELECT A3 -- an unknown stored key (only possible across image versions) fails CLOSED:
	// the gate returns it, the dispatch answers nobody, everyone is an audience row, nothing is sent, and
	// the served count agrees (To send 0, the Start toast's condition).
	w.creator("Cr1b", "alice", "auto")
	uk := f.camp("Unknown key", false, "regular", "running", `{"audience": "not-a-registry-key"}`, w.target)
	ukDraft := f.camp("Unknown key draft", false, "regular", "draft", `{"audience": "not-a-registry-key"}`, w.target)
	ua, err := h.app.core.CampaignLangAudience(ukDraft)
	if err != nil || ua.ToSend() != 0 || ua.AudienceExcluded != ua.Total || ua.Total == 0 || !audienceEmptyWarning(ua) {
		t.Fatalf("unknown key served count %+v %v, want everyone excluded and the toast", ua, err)
	}
	if got := cur.drain(t, h, uk, others(uk, ukDraft)); len(got) != 0 {
		t.Fatalf("unknown key sent to %v", got)
	}
	if r := charityRows(t, h, uk); len(r) != auds {
		t.Fatalf("unknown key: %d audience rows, audience %d", len(r), auds)
	}
}

// --- I8, I20 / AUDIENCE-SELECT A5 -- display readers exclude reason audience; delivery readers count it ---

func TestAudienceReaders(t *testing.T) {
	w := newCharityWorld(t)
	f, h := w.f, w.h
	w.creator("Cr1", "alice", "auto")
	member := w.member("member@acme.test", `{"shop_links": {"acme": `+link("creator", "alice")+`}}`)
	other := w.member("other@acme.test", `{"shop_links": {"acme": `+link("creator", "bob")+`}}`)
	journey := w.member("journey@acme.test", `{"shop_links": {"acme": `+link("creator", "alice")+`}}`)
	journeyList := f.list("Acme first order", "brand:acme")
	f.send(f.camp("Acme thanks", true, "regular", "running", `{}`, journeyList), journey, "1 hour")

	camp := f.camp("Giving", false, "regular", "running", `{"audience": "charity", "lang": "en"}`, w.target)
	// The body names the shop link, so the claim path would snapshot it; run the snapshot directly.
	st := &store{queries: h.q, core: h.app.core}
	if _, err := st.NextCampaigns([]int64{}, []int64{}); err != nil {
		t.Fatal(err)
	}
	if r := charityRows(t, h, camp); len(r) != 1 || r[0] != other {
		t.Fatalf("charity rows %v, want [%d]", r, other)
	}
	// I20 -- the snapshot writes no recipient for the charity-skipped member (only charity: the
	// Smart Sending skip keeps today's behaviour and is snapshotted).
	if _, err := h.q.SnapshotCampaignShopLinkAudience.Exec(camp, pq.StringArray{"acme"}); err != nil {
		t.Fatal(err)
	}
	var recips []int
	h.db.Select(&recips, `SELECT subscriber_id FROM campaign_shop_link_recipients WHERE campaign_id = $1 ORDER BY subscriber_id`, camp)
	if has(recips, other) || !has(recips, member) || !has(recips, journey) {
		t.Fatalf("snapshot recipients %v: want %d and %d, never %d", recips, member, journey, other)
	}

	// Finish it (the manager's counters).
	h.db.MustExec(`UPDATE campaigns SET status = 'finished', started_at = NOW() - INTERVAL '1 hour', sent = 1 WHERE id = $1`, camp)
	h.db.MustExec(`INSERT INTO campaign_send_hours (campaign_id, hour, n) VALUES ($1, DATE_TRUNC('hour', NOW(), 'UTC'), 1)`, camp)

	// I8 display -- get-campaign-stats (the Campaigns list).
	camps := models.Campaigns{{Base: models.Base{ID: camp}}}
	if err := camps.LoadStats(h.q.GetCampaignStats); err != nil {
		t.Fatal(err)
	}
	if camps[0].Skipped != 1 {
		t.Fatalf("stats skipped %d, want 1 (the journey skip; the charity row is not a skip)", camps[0].Skipped)
	}
	// query-analytics-campaigns.
	ac, err := h.app.core.QueryAnalyticsCampaigns([]int{camp}, "", true, nil, false, nil, 10, nil, "")
	if err != nil || len(ac) != 1 {
		t.Fatalf("analytics campaigns %v %v", ac, err)
	}
	a := ac[0]
	if a.Skipped.Int != 1 || a.SkippedLookback.Int+a.SkippedLookahead.Int+a.SkippedSilent.Int+a.SkippedPurchased.Int != a.Skipped.Int {
		t.Fatalf("analytics skipped %+v, want 1 summing", a)
	}
	// get-campaign-matrix.
	raw, err := h.app.core.GetCampaignMatrix(true, nil, false, nil, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var mx struct {
		Rows []struct {
			ID       int  `json:"id"`
			Skipped  *int `json:"skipped"`
			Lookback *int `json:"skipped_lookback"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(raw, &mx); err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, r := range mx.Rows {
		if r.ID == camp {
			seen = true
			if r.Skipped == nil || *r.Skipped != 1 || r.Lookback == nil || *r.Lookback != 1 {
				t.Fatalf("matrix skipped %v lookback %v, want 1 / 1", r.Skipped, r.Lookback)
			}
		}
	}
	if !seen {
		t.Fatalf("matrix rows %s", raw)
	}

	// I8 delivery -- brand_eligible_sends does not count the charity-skipped member as sent.
	// A member counts only from a row created before the campaign's start; the rows were created now,
	// after the backdated start, so move them back first.
	h.db.MustExec(`UPDATE subscriber_lists SET created_at = NOW() - INTERVAL '2 hours', confirmed_at = NOW() - INTERVAL '2 hours' WHERE list_id = $1`, w.target)
	el := map[int]int{}
	var rows []eligRow
	if err := h.db.Select(&rows, `SELECT * FROM brand_eligible_sends($1)`, w.target); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		el[r.SubscriberID] = r.Sends
	}
	if el[member] != 1 || el[other] != 0 {
		t.Fatalf("brand_eligible_sends member %d other %d, want 1 / 0", el[member], el[other])
	}
}

// --- Stage 4 R1 / AUDIENCE-SELECT A5 -- get-campaign-gmail-gap is a delivery reader: an audience row is
// no recipient ---

func TestAudienceGmailGap(t *testing.T) {
	w := newCharityWorld(t)
	f, h := w.f, w.h
	w.creator("Cr1", "alice", "auto")
	attr := `{"shop_links": {"acme": ` + link("creator", "alice") + `}}`
	gIn := w.member("in@gmail.com", attr)
	w.member("out@gmail.com", `{}`)
	w.member("in@yahoo.com", attr)
	w.member("out@yahoo.com", `{}`)
	w.member("out2@yahoo.com", `{}`)
	journeyList := f.list("Acme first order", "brand:acme")
	gSmart := w.member("smart@gmail.com", `{}`) // a non-member AND a journey send: only a charity row
	f.send(f.camp("Acme thanks", true, "regular", "running", `{}`, journeyList), gSmart, "1 hour")

	on := f.camp("Giving", false, "regular", "running", `{"audience": "charity"}`, w.target)
	off := f.camp("Plain", false, "regular", "running", `{}`, w.target)
	st := &store{queries: h.q, core: h.app.core}
	if _, err := st.NextCampaigns([]int64{}, []int64{}); err != nil {
		t.Fatal(err)
	}
	// Both sent to the end (the checkpoint past every member).
	h.db.MustExec(`UPDATE campaigns SET status = 'finished', last_subscriber_id = max_subscriber_id, sent = 1 WHERE id IN ($1, $2)`, on, off)
	h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id, client) VALUES ($1, $2, 'gmail-proxy')`, on, gIn)

	raw, err := h.app.core.GetCampaignAnalyticsGmailGap([]int{on, off}, "2000-01-01", "2100-01-01")
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Rows []struct {
			ID         int `json:"campaign_id"`
			Gmail      int `json:"gmail"`
			GmailProxy int `json:"gmail_proxy"`
			Yahoo      int `json:"yahoo"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	got := map[int][3]int{}
	for _, r := range out.Rows {
		got[r.ID] = [3]int{r.Gmail, r.GmailProxy, r.Yahoo}
	}
	// The charity campaign: only its charity members are recipients (1 Gmail, 1 Yahoo).
	if got[on] != [3]int{1, 1, 1} {
		t.Fatalf("charity campaign gmail/proxy/yahoo %v, want [1 1 1]", got[on])
	}
	// GMAIL-GAP-BASE-SPEC D1 -- every skip row is out of the base: the plain campaign's journey skip
	// (smart@gmail.com) is no recipient either.
	if got[off] != [3]int{2, 0, 3} {
		t.Fatalf("plain campaign gmail/proxy/yahoo %v, want [2 0 3]", got[off])
	}
}

// --- I9, I21 -- the feed routes ---

func TestCharityFeedRoutes(t *testing.T) {
	h := newLinkHarness(t)
	h.app.auth = &auth.Auth{}
	writer := perms("listmonk_sync", auth.PermSubscribersManage)
	reader := perms("listmonk_agent", auth.PermSubscribersGetAll)
	put := func(body string) (int, string) {
		return convCall(t, writer, http.MethodPut, "/api/charity/creators", body, h.app.auth.Perm(h.app.PutCharityCreators, "subscribers:manage"))
	}
	row := func(id string) string {
		t.Helper()
		var out []string
		h.db.Select(&out, `SELECT creator_id || '/' || COALESCE(slug, '-') || '/' || COALESCE(charity_id, '-') || '/' || COALESCE(donation_type, '-') || '/' || TO_CHAR(as_of AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS')
			FROM charity_creators WHERE creator_id = $1`, id)
		return strings.Join(out, " ")
	}
	t0 := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	ts := func(d time.Duration) string { return t0.Add(d).Format(time.RFC3339) }
	body := func(rows ...string) string { return `{"creators": [` + strings.Join(rows, ",") + `]}` }
	cr := func(id, slug, charity, at string) string {
		s := fmt.Sprintf(`{"creator_id": %q, "as_of": %q`, id, at)
		if slug != "" {
			s += fmt.Sprintf(`, "slug": %q`, slug)
		}
		if charity != "" {
			s += fmt.Sprintf(`, "charity_id": %q, "donation_type": "roundUp"`, charity)
		}
		return s + "}"
	}
	type resp struct {
		Data struct {
			Written int `json:"written"`
			Kept    []struct {
				CreatorID string  `json:"creator_id"`
				CharityID *string `json:"charity_id"`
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

	// A first write; a duplicate creator_id in one body keeps the newest as_of (I21).
	r := parse(put(body(cr("Cr1", "alice", "auto", ts(0)), cr("Cr1", "", "", ts(time.Minute)), cr("Cr2", "bob", "x", ts(0)))))
	if r.Data.Written != 2 || len(r.Data.Kept) != 0 {
		t.Fatalf("first write %+v", r.Data)
	}
	if got := row("Cr1"); got != "Cr1/-/-/-/"+t0.Add(time.Minute).Format("2006-01-02T15:04:05") {
		t.Fatalf("Cr1 %q, want the newest (slug NULL on a fresh insert)", got)
	}
	// Newer wins: an OLDER as_of never replaces (I9), and is listed as kept with the stored values.
	parse(put(body(cr("Cr2", "bob", "x", ts(time.Hour)))))
	r = parse(put(body(cr("Cr2", "robert", "", ts(30*time.Minute)))))
	if r.Data.Written != 0 || len(r.Data.Kept) != 1 || r.Data.Kept[0].CreatorID != "Cr2" || r.Data.Kept[0].CharityID == nil || *r.Data.Kept[0].CharityID != "x" {
		t.Fatalf("older write %+v, want kept Cr2 with the stored charity x", r.Data)
	}
	if got := row("Cr2"); !strings.HasPrefix(got, "Cr2/bob/x/") {
		t.Fatalf("Cr2 after an older write %q", got)
	}
	// Equal rewrites (a re-delivery), and a NULL incoming slug keeps the stored one (I21).
	r = parse(put(body(cr("Cr2", "", "", ts(time.Hour)))))
	if r.Data.Written != 1 || len(r.Data.Kept) != 0 {
		t.Fatalf("equal write %+v", r.Data)
	}
	if got := row("Cr2"); got != "Cr2/bob/-/-/"+t0.Add(time.Hour).Format("2006-01-02T15:04:05") {
		t.Fatalf("Cr2 after an equal write turning it off %q (slug kept, charity off)", got)
	}

	// Refusals write nothing.
	for name, b := range map[string]string{
		"no creators":       `{}`,
		"empty id":          body(cr("", "a", "", ts(0))),
		"control in id":     body(cr("a\u0001b", "a", "", ts(0))),
		"bad as_of":         body(cr("Cr9", "a", "", "yesterday")),
		"as_of 2 days on":   body(cr("Cr9", "a", "", time.Now().Add(48*time.Hour).UTC().Format(time.RFC3339))),
		"slug over 256":     body(cr("Cr9", strings.Repeat("s", 257), "", ts(0))),
		"charity a control": body(cr("Cr9", "a", "x\ty", ts(0))),
	} {
		if code, _ := put(b); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if row("Cr9") != "" {
		t.Fatal("a refused body wrote a row")
	}

	// GET: the summary and one row.
	get := func(path string) string {
		code, b := convCall(t, reader, http.MethodGet, path, "", h.app.auth.Perm(h.app.GetCharityCreators, "subscribers:get_all"))
		if code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, code, b)
		}
		return b
	}
	if b := get("/api/charity/creators"); !strings.Contains(b, `"rows":2`) || !strings.Contains(b, `"on":0`) {
		t.Fatalf("summary %s", b)
	}
	if b := get("/api/charity/creators?creator_id=Cr2"); !strings.Contains(b, `"slug":"bob"`) {
		t.Fatalf("row %s", b)
	}
	if b := get("/api/charity/creators?creator_id=none"); !strings.Contains(b, `"data":null`) {
		t.Fatalf("absent row %s", b)
	}
	// The writer route needs subscribers:manage.
	if code, _ := convCall(t, reader, http.MethodPut, "/api/charity/creators", body(cr("Cr5", "e", "", ts(0))),
		h.app.auth.Perm(h.app.PutCharityCreators, "subscribers:manage")); code != http.StatusForbidden {
		t.Fatalf("PUT as a reader: %d", code)
	}
}

// --- I13, I15 -- creator feed rows change no promo / SMS reader ---

func TestCharityCreatorFeedRows(t *testing.T) {
	w := newSilentWorld(t)
	f, h := w.f, w.h
	buyer := w.member("buyer@acme.test")
	w.member("creator-buyer@acme.test")
	w.buy("o1", "promotion", "Deal-3", "buyer@acme.test", "1 day")
	// I15 -- a promo PUT without creators (an older writer) still validates and writes.
	writer := perms("listmonk_sync", auth.PermSubscribersManage)
	h.app.auth = &auth.Auth{}
	at := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	hash := strings.Repeat("cd", 32)
	code, b := convCall(t, writer, http.MethodPut, "/api/promo/purchases",
		`{"orders": [{"order_id": "o9", "email_hash": "`+hash+`", "ordered_at": "`+at+`", "promotions": ["X"], "skus": []}]}`,
		h.app.auth.Perm(h.app.PutPromoPurchases, "subscribers:manage"))
	if code != http.StatusOK {
		t.Fatalf("PUT without creators: %d %s", code, b)
	}
	// ... and with creators, each stored as kind creator, value as sent (case kept).
	code, b = convCall(t, writer, http.MethodPut, "/api/promo/purchases",
		`{"orders": [{"order_id": "o8", "email_hash": "`+hash+`", "ordered_at": "`+at+`", "promotions": [], "skus": [], "creators": [" Deal-3 "]}]}`,
		h.app.auth.Perm(h.app.PutPromoPurchases, "subscribers:manage"))
	if code != http.StatusOK {
		t.Fatalf("PUT with creators: %d %s", code, b)
	}
	var kinds []string
	h.db.Select(&kinds, `SELECT kind || '/' || value FROM promo_purchases WHERE order_id = 'o8'`)
	if fmt.Sprint(kinds) != "[creator/Deal-3]" {
		t.Fatalf("o8 rows %v", kinds)
	}

	// I13 -- a creator row whose value equals a promo tag and an SMS code: the readers are unchanged.
	w.buy("o2", "creator", "deal-3", "creator-buyer@acme.test", "1 day")
	w.buy("o3", "creator", "bfcm-box", "creator-buyer@acme.test", "1 day")
	step2 := f.camp("S2", false, "regular", "draft", promoAttribs(`"C"`, "2", promoTags, false), w.target)
	if p := w.purchasers(step2); fmt.Sprint(p) != fmt.Sprint([]int{buyer}) {
		t.Fatalf("promo_purchasers %v, want only the promotion buyer %d", p, buyer)
	}
	var orders int
	h.db.Get(&orders, `SELECT COUNT(DISTINCT order_id) FROM promo_matching_orders(ARRAY['deal-3', 'bfcm*'])`)
	if orders != 1 {
		t.Fatalf("promo_matching_orders %d, want 1 (o1)", orders)
	}
	pv := promoPreviewOf(t, h, step2, nil)
	if pv.Orders != 1 || pv.Skipped != 1 {
		t.Fatalf("promo preview %+v", pv)
	}
	if _, err := h.app.core.InsertSMSPromoCode("DEAL-3", "", "test"); err != nil {
		t.Fatal(err)
	}
	rep, err := h.app.core.GetSMSPromoReport()
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Rows) != 1 || rep.Rows[0].Orders != 1 || rep.Rows[0].Buyers != 1 {
		t.Fatalf("SMS rows %+v, want the code's one promotion order", rep.Rows)
	}
	for _, k := range rep.Known {
		if strings.EqualFold(k.Value, "bfcm-box") || strings.EqualFold(k.Value, "Deal-3") {
			t.Fatalf("SMS known lists a creator value %+v", k)
		}
	}
}
