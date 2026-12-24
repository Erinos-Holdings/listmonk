package main

// Fork -- integrations listmonk/LANGUAGE-CLONE-CLEANUP-SPEC I5-I10 and I12 against a real database,
// through the real router (bpFixture: the session middleware, pm) and both delete routes. The media
// store is the dark-mode tests' fake store; the review door is a signed stub that records each
// clone-clear's ids and signals a channel per request (the background send is awaited on that
// channel with a timeout, never a sleep). LISTMONK_TEST_PG opt-in -- a plain `go test` skips every
// case here. Fixture names are acme.test only.
//
//   I5  images go only when the deleted campaign had started_at NULL and sent 0.
//   I6  a filename in another campaign's body, body_source or frozen_template_body, a template's
//       body, or an id on a campaign_media row keeps the image; the rest of the list goes; `_` in
//       a name is literal.
//   I7  single delete, bulk by ids and bulk by query all run D1 and D3; 51 English campaigns go to
//       the door as two requests (50, then 1).
//   I8  a malformed media list deletes nothing and the delete succeeds; an id with no media row is
//       skipped and the rest deleted.
//   I9  a failing media cleanup, a failing door or no door never fails the delete (200, campaign
//       gone, action row written); no door configured -> no request.
//   I10 a language version is never sent to clone-clear; an English campaign is.
//   I12 the store removal receives the object, its thumbnail and its retained original.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/review"
)

// ccBuf is a goroutine-safe log sink (the background task logs too).
type ccBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *ccBuf) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *ccBuf) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// ccDoor is the stub review door: it checks the signature, records each clone-clear's ids and
// signals reqs once per request.
type ccDoor struct {
	srv  *httptest.Server
	reqs chan []int
	mu   sync.Mutex
	code int // the HTTP status it answers (200 = ok with objects 0 for every id)
}

type ccFixture struct {
	*bpFixture
	t     *testing.T
	list  int
	store *fakeStore
	logs  *ccBuf
	door  *ccDoor
	n     int
}

const ccSecret = "cleanup-test-secret"

func newCleanupFixture(t *testing.T) *ccFixture {
	t.Helper()
	f := newBPFixture(t)
	cc := &ccFixture{bpFixture: f, t: t, store: newFakeStore(), logs: &ccBuf{}}
	cc.list = f.sqlList("Cleanup list", "seed")
	f.h.app.media = cc.store
	f.h.app.log = log.New(io.MultiWriter(cc.logs), "", 0)

	d := &ccDoor{reqs: make(chan []int, 64), code: http.StatusOK}
	d.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		ts, _ := strconv.ParseInt(r.Header.Get("X-Review-Timestamp"), 10, 64)
		if r.Header.Get("X-Review-Signature") != review.Sign(ccSecret, ts, raw) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Mode        string `json:"mode"`
			CampaignIDs []int  `json:"campaignIds"`
		}
		_ = json.Unmarshal(raw, &body)
		d.mu.Lock()
		code := d.code
		d.mu.Unlock()
		if body.Mode != "clone-clear" {
			w.WriteHeader(http.StatusBadRequest)
		} else if code != http.StatusOK {
			w.WriteHeader(code)
		} else {
			cleared := make([]map[string]any, 0, len(body.CampaignIDs))
			for _, id := range body.CampaignIDs {
				cleared = append(cleared, map[string]any{"campaignId": id, "objects": 0})
			}
			b, _ := json.Marshal(map[string]any{"ok": true, "cleared": cleared})
			_, _ = w.Write(b)
		}
		d.reqs <- body.CampaignIDs
	}))
	cc.door = d
	t.Cleanup(func() {
		d.srv.Close()
		ko.Set("app.review_url", "")
		ko.Set("app.review_hmac_secret", "")
	})
	cc.doorOn(true)
	return cc
}

func (cc *ccFixture) doorOn(on bool) {
	if on {
		ko.Set("app.review_url", cc.door.srv.URL)
		ko.Set("app.review_hmac_secret", ccSecret)
		return
	}
	ko.Set("app.review_url", "")
	ko.Set("app.review_hmac_secret", "")
}

// next waits for the door's next request (a timeout, never a sleep).
func (cc *ccFixture) next() []int {
	cc.t.Helper()
	select {
	case ids := <-cc.door.reqs:
		return ids
	case <-time.After(10 * time.Second):
		cc.t.Fatal("the review door received no clone-clear within 10s")
		return nil
	}
}

// noMore fails when the door holds a request nobody waited for.
func (cc *ccFixture) noMore() {
	cc.t.Helper()
	select {
	case ids := <-cc.door.reqs:
		cc.t.Fatalf("an unexpected clone-clear: %v", ids)
	default:
	}
}

// media inserts a media row and its three stored objects; it returns the id and filename.
func (cc *ccFixture) media(name string) (int, string) {
	cc.t.Helper()
	var id int
	if err := cc.h.db.Get(&id, `INSERT INTO media (uuid, provider, filename, content_type, thumb)
		VALUES (gen_random_uuid(), 'filesystem', $1, 'image/jpeg', $2) RETURNING id`, name, thumbPrefix+name); err != nil {
		cc.t.Fatal(err)
	}
	for _, k := range []string{name, thumbPrefix + name, origPrefix + name} {
		cc.store.objects[k] = []byte("x")
	}
	return id, name
}

type ccCamp struct {
	name, body, bodySource, frozen string
	attribs                        string // JSON; "" = {}
	started                        bool
	sent                           int
}

// camp inserts a campaign on the fixture's list directly.
func (cc *ccFixture) camp(c ccCamp) int {
	cc.t.Helper()
	cc.n++
	if c.name == "" {
		c.name = fmt.Sprintf("Cleanup %d", cc.n)
	}
	if c.body == "" {
		c.body = "hello"
	}
	if c.attribs == "" {
		c.attribs = "{}"
	}
	var started any
	if c.started {
		started = time.Now().Add(-time.Hour)
	}
	var id int
	if err := cc.h.db.Get(&id, `INSERT INTO campaigns (uuid, name, subject, from_email, body, body_source, frozen_template_body,
			messenger, template_id, attribs, started_at, sent)
		VALUES (gen_random_uuid(), $1, 's', 'Acme <hello@acme.test>', $2, NULLIF($3, ''), NULLIF($4, ''), 'email',
			(SELECT id FROM templates WHERE type = 'campaign' ORDER BY id LIMIT 1), $5::JSONB, $6, $7) RETURNING id`,
		c.name, c.body, c.bodySource, c.frozen, c.attribs, started, c.sent); err != nil {
		cc.t.Fatal(err)
	}
	cc.h.db.MustExec(`INSERT INTO campaign_lists (campaign_id, list_id, list_name) VALUES ($1, $2, 'Cleanup list')`, id, cc.list)
	return id
}

// version is the attribs of a language version listing media (raw JSON for `media`).
func version(media string) string {
	return `{"lang": "es", "lang_clone": {"source": 1, "by": "boss", "media": ` + media + `}}`
}

func idsJSON(ids ...int) string {
	b, _ := json.Marshal(ids)
	return string(b)
}

func (cc *ccFixture) mediaExists(id int) bool {
	return cc.count(`SELECT COUNT(*) FROM media WHERE id = $1`, id) == 1
}

func (cc *ccFixture) campaignExists(id int) bool {
	return cc.count(`SELECT COUNT(*) FROM campaigns WHERE id = $1`, id) == 1
}

func (cc *ccFixture) deleteRows(id int) int {
	return cc.count(`SELECT COUNT(*) FROM campaign_actions WHERE campaign_id = $1 AND action = 'delete'`, id)
}

func (cc *ccFixture) del(what string, id int) {
	cc.t.Helper()
	cc.ok(what, cc.admin.json(http.MethodDelete, "/api/campaigns/"+itoa(id), nil))
	if cc.campaignExists(id) || cc.deleteRows(id) != 1 {
		cc.t.Fatalf("%s: campaign %d not deleted with one action row", what, id)
	}
}

func (cc *ccFixture) wantMedia(what string, gone []int, kept []int) {
	cc.t.Helper()
	for _, id := range gone {
		if cc.mediaExists(id) {
			cc.t.Errorf("%s: media %d still exists", what, id)
		}
	}
	for _, id := range kept {
		if !cc.mediaExists(id) {
			cc.t.Errorf("%s: media %d was deleted", what, id)
		}
	}
}

func (cc *ccFixture) deleted(name string) bool { return contains(cc.store.deletes, name) }

func sortedIDs(ids []int) []int {
	out := append([]int(nil), ids...)
	sort.Ints(out)
	return out
}

// I5 + I12: a never-sent draft's images go (row and all three stored objects); sent > 0 or
// started_at set keeps them.
func TestCampaignCleanupSentRule(t *testing.T) {
	cc := newCleanupFixture(t)
	cc.doorOn(false)

	m1, f1 := cc.media("lcc-draft.jpg")
	m2, f2 := cc.media("lcc-sent.jpg")
	m3, f3 := cc.media("lcc-started.jpg")
	draft := cc.camp(ccCamp{attribs: version(idsJSON(m1)), body: "<img src=\"/uploads/" + f1 + "\">"})
	sent := cc.camp(ccCamp{attribs: version(idsJSON(m2)), body: "<img src=\"/uploads/" + f2 + "\">", sent: 3})
	started := cc.camp(ccCamp{attribs: version(idsJSON(m3)), body: "<img src=\"/uploads/" + f3 + "\">", started: true})

	cc.del("draft", draft)
	cc.del("sent", sent)
	cc.del("started", started)

	cc.wantMedia("I5", []int{m1}, []int{m2, m3})
	// I12 -- the object, its thumbnail and its retained original.
	for _, k := range []string{f1, thumbPrefix + f1, origPrefix + f1} {
		if !cc.deleted(k) {
			t.Errorf("I12: %s was not removed from the store (deletes %v)", k, cc.store.deletes)
		}
	}
	for _, f := range []string{f2, f3} {
		if cc.deleted(f) {
			t.Errorf("I5: %s of a campaign that sent was removed from the store", f)
		}
	}
	if !strings.Contains(cc.logs.String(), fmt.Sprintf("campaign %d: media [%d] deleted, [] kept", draft, m1)) {
		t.Errorf("no removal log line for campaign %d:\n%s", draft, cc.logs.String())
	}
}

// I6: each reference place keeps its image; the unreferenced ones (including a name holding `_`
// next to a body that holds the same name with another character in its place) go.
func TestCampaignCleanupReferences(t *testing.T) {
	cc := newCleanupFixture(t)
	cc.doorOn(false)

	rBody, fBody := cc.media("lcc-ref-body.jpg")
	rSource, fSource := cc.media("lcc-ref-source.jpg")
	rFrozen, fFrozen := cc.media("lcc-ref-frozen.jpg")
	rTpl, fTpl := cc.media("lcc-ref-template.jpg")
	rAttach, fAttach := cc.media("lcc-ref-attach.jpg")
	free, _ := cc.media("lcc-free.jpg")
	under, _ := cc.media("lcc_under.jpg")

	// The remaining references.
	cc.camp(ccCamp{name: "Other body", body: "<img src=\"https://x.test/uploads/" + fBody + "\"> lccxunder.jpg"})
	cc.camp(ccCamp{name: "Other source", bodySource: `{"img":"` + fSource + `"}`})
	cc.camp(ccCamp{name: "Other frozen", frozen: "<img src=\"" + fFrozen + "\">"})
	cc.h.db.MustExec(`INSERT INTO templates (name, type, subject, body) VALUES ('Cleanup tpl', 'campaign', '', $1)`,
		`{{ template "content" . }}<img src="`+fTpl+`">`)
	att := cc.camp(ccCamp{name: "Other attachment"})
	cc.h.db.MustExec(`INSERT INTO campaign_media (campaign_id, media_id, filename) VALUES ($1, $2, $3)`, att, rAttach, fAttach)

	draft := cc.camp(ccCamp{attribs: version(idsJSON(rBody, rSource, rFrozen, rTpl, rAttach, free, under)),
		body: "<img src=\"" + fBody + "\">"})
	cc.del("draft", draft)

	cc.wantMedia("I6", []int{free, under}, []int{rBody, rSource, rFrozen, rTpl, rAttach})
	if !strings.Contains(cc.logs.String(), fmt.Sprintf("campaign %d: media [%d %d] deleted, [%d %d %d %d %d] kept",
		draft, free, under, rBody, rSource, rFrozen, rTpl, rAttach)) {
		t.Errorf("the removal log line does not name the deleted and kept ids:\n%s", cc.logs.String())
	}
}

// I8: a malformed list deletes nothing (each list names a real media id that a lax reader would
// delete) and the delete succeeds; a well-formed list naming a missing id skips it.
func TestCampaignCleanupMalformedMedia(t *testing.T) {
	cc := newCleanupFixture(t)
	cc.doorOn(false)

	m, _ := cc.media("lcc-malformed.jpg")
	long := []string{strconv.Itoa(m)}
	for i := 0; i < 100; i++ {
		long = append(long, strconv.Itoa(2000000+i))
	}
	for name, media := range map[string]string{
		"not an array":     strconv.Itoa(m),
		"a string member":  fmt.Sprintf(`[%d, "7"]`, m),
		"101 members":      "[" + strings.Join(long, ",") + "]",
		"a negative id":    fmt.Sprintf(`[%d, -4]`, m),
		"a fractional id":  fmt.Sprintf(`[%d, 1.5]`, m),
		"an object member": fmt.Sprintf(`[%d, {"id": 1}]`, m),
	} {
		c := cc.camp(ccCamp{attribs: version(media)})
		cc.del(name, c)
		if !cc.mediaExists(m) {
			t.Fatalf("%s: media %d was deleted", name, m)
		}
	}
	if len(cc.store.deletes) != 0 {
		t.Fatalf("a malformed list removed stored files: %v", cc.store.deletes)
	}

	// Well formed, one id with no media row: skipped, the other deleted.
	c := cc.camp(ccCamp{attribs: version(idsJSON(987654, m))})
	cc.del("missing id", c)
	cc.wantMedia("I8 missing id", []int{m}, nil)
}

// I7 + I10 (+ D3 through every route): single delete, bulk by ids, bulk by query; 51 English
// campaigns go to the door as 50 then 1; a language version never goes to the door.
func TestCampaignCleanupRoutes(t *testing.T) {
	cc := newCleanupFixture(t)

	// Single delete of an English campaign.
	e1 := cc.camp(ccCamp{name: "Nimbus one"})
	cc.del("single English", e1)
	if got := cc.next(); fmt.Sprint(got) != fmt.Sprint([]int{e1}) {
		t.Fatalf("single delete sent %v, want [%d]", got, e1)
	}

	// Single delete of a language version: D3 runs, nothing goes to the door. The English
	// campaign deleted next is the only id the door receives.
	ms, _ := cc.media("lcc-route-single.jpg")
	l1 := cc.camp(ccCamp{name: "Nimbus es", attribs: version(idsJSON(ms))})
	cc.del("single version", l1)
	cc.wantMedia("single route D3", []int{ms}, nil)
	e2 := cc.camp(ccCamp{name: "Nimbus two"})
	cc.del("single English after a version", e2)
	if got := cc.next(); fmt.Sprint(got) != fmt.Sprint([]int{e2}) {
		t.Fatalf("I10: the door received %v, want only [%d]", got, e2)
	}

	// Bulk by ids: an English campaign and a language version.
	mb, _ := cc.media("lcc-route-bulk.jpg")
	e3 := cc.camp(ccCamp{name: "Nimbus three"})
	l2 := cc.camp(ccCamp{name: "Nimbus three es", attribs: version(idsJSON(mb))})
	cc.ok("bulk ids", cc.admin.json(http.MethodDelete, "/api/campaigns?id="+itoa(e3)+"&id="+itoa(l2), nil))
	if cc.campaignExists(e3) || cc.campaignExists(l2) || cc.deleteRows(e3) != 1 || cc.deleteRows(l2) != 1 {
		t.Fatal("bulk by ids: not deleted with one action row each")
	}
	cc.wantMedia("bulk ids D3", []int{mb}, nil)
	if got := cc.next(); fmt.Sprint(got) != fmt.Sprint([]int{e3}) {
		t.Fatalf("I10 bulk: the door received %v, want only [%d]", got, e3)
	}

	// Bulk by query: 51 English campaigns and one language version -> 50, then 1.
	var english []int
	for i := 0; i < 51; i++ {
		english = append(english, cc.camp(ccCamp{name: fmt.Sprintf("Quasar %d", i)}))
	}
	mq, _ := cc.media("lcc-route-query.jpg")
	lq := cc.camp(ccCamp{name: "Quasar es", attribs: version(idsJSON(mq))})
	keep := cc.camp(ccCamp{name: "Unrelated"})
	cc.ok("bulk query", cc.admin.json(http.MethodDelete, "/api/campaigns?query=Quasar&all=true", nil))
	if cc.campaignExists(lq) || !cc.campaignExists(keep) {
		t.Fatal("bulk by query deleted the wrong set")
	}
	cc.wantMedia("bulk query D3", []int{mq}, nil)
	first, second := cc.next(), cc.next()
	if len(first) != 50 || len(second) != 1 {
		t.Fatalf("51 English campaigns went as %d + %d ids, want 50 + 1", len(first), len(second))
	}
	if got := sortedIDs(append(first, second...)); fmt.Sprint(got) != fmt.Sprint(sortedIDs(english)) {
		t.Fatalf("the door received %v, want the 51 English ids %v", got, sortedIDs(english))
	}
	cc.noMore()
}

// I9: a failing media cleanup, a failing door and no door never fail the delete.
func TestCampaignCleanupNeverFailsTheDelete(t *testing.T) {
	cc := newCleanupFixture(t)
	db := cc.h.db

	// A failing media cleanup (a test-only trigger refusing media deletes): 200, the campaign gone,
	// its action row written, the media row kept, one log line naming the campaign and media ids.
	db.MustExec(`CREATE OR REPLACE FUNCTION media_test_refuse() RETURNS TRIGGER AS $$
		BEGIN RAISE EXCEPTION 'media delete refused (test)'; END; $$ LANGUAGE plpgsql`)
	db.MustExec(`CREATE TRIGGER media_test_refuse BEFORE DELETE ON media FOR EACH ROW EXECUTE FUNCTION media_test_refuse()`)
	m, _ := cc.media("lcc-refused.jpg")
	l := cc.camp(ccCamp{attribs: version(idsJSON(m))})
	cc.del("media cleanup failing", l)
	db.MustExec(`DROP TRIGGER media_test_refuse ON media`)
	db.MustExec(`DROP FUNCTION media_test_refuse()`)
	if !cc.mediaExists(m) {
		t.Fatal("the refused media row is gone")
	}
	if want := fmt.Sprintf("removing the language clone images of campaign %d (media [%d]) failed", l, m); !strings.Contains(cc.logs.String(), want) {
		t.Fatalf("no failure log line %q:\n%s", want, cc.logs.String())
	}

	// A failing door (HTTP 500): the delete still answers 200 with the campaign gone.
	cc.door.mu.Lock()
	cc.door.code = http.StatusInternalServerError
	cc.door.mu.Unlock()
	e := cc.camp(ccCamp{name: "Door down"})
	cc.del("door failing", e)
	if got := cc.next(); fmt.Sprint(got) != fmt.Sprint([]int{e}) {
		t.Fatalf("the failing door received %v, want [%d]", got, e)
	}
	cc.door.mu.Lock()
	cc.door.code = http.StatusOK
	cc.door.mu.Unlock()

	// No door configured: 200, campaign gone, no request. The English campaign deleted after the
	// door is back is the only id the door receives.
	cc.doorOn(false)
	nd := cc.camp(ccCamp{name: "No door"})
	cc.del("no door", nd)
	cc.doorOn(true)
	after := cc.camp(ccCamp{name: "Door back"})
	cc.del("door back", after)
	if got := cc.next(); fmt.Sprint(got) != fmt.Sprint([]int{after}) {
		t.Fatalf("the door received %v, want only [%d]", got, after)
	}
	cc.noMore()
	if strings.Contains(cc.logs.String(), fmt.Sprintf("campaigns [%d]", nd)) {
		t.Fatalf("a clone-clear was attempted with no door configured:\n%s", cc.logs.String())
	}
}
