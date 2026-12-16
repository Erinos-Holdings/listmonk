package main

// Fork (documentation call-outs) -- integrations listmonk/DOC-CALLOUTS-SPEC I5, I6 (and I11 via
// AdminDoc): both page readers apply published call-outs and serve the embedded bytes when the event
// read fails; every POST refusal writes nothing; the GET's can_decide and every POST go through
// decideGate; the GET's entries / published split, counts, section, history order and the
// missing-element 500; the queries files hold no mutation of doc_callout_events. Store faked (no
// database); the publish transaction is docs_callouts_db_test.go (LISTMONK_TEST_PG).

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/callouts"
	"github.com/knadh/stuffbin"
	"github.com/labstack/echo/v4"
)

type fakeCalloutStore struct {
	mu      sync.Mutex
	events  []callouts.Event
	writes  int
	readErr error
}

func (f *fakeCalloutStore) CalloutEvents() ([]callouts.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readErr != nil {
		return nil, f.readErr
	}
	return append([]callouts.Event(nil), f.events...), nil
}

func (f *fakeCalloutStore) add(e callouts.Event) {
	e.ID = int64(len(f.events) + 1)
	if e.CreatedAt.IsZero() {
		// After the newest registry history line of the fixture key (sms-naming-convention,
		// 2026-12-16), so events sort newer than every registry line.
		e.CreatedAt = time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC).Add(time.Duration(e.ID) * time.Minute)
	}
	f.events = append(f.events, e)
}

func (f *fakeCalloutStore) InsertCalloutEvent(e callouts.Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes++
	f.add(e)
	return nil
}

func (f *fakeCalloutStore) PublishCallouts(es []callouts.Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes++
	for _, e := range es {
		f.add(e)
	}
	return nil
}

// calloutsApp is an App with the real i18n, the real docs pages in its embedded FS, the embedded
// registry and a fake store.
func calloutsApp(t *testing.T) (*App, *fakeCalloutStore, *bytes.Buffer) {
	t.Helper()
	a := testSendApp(t)
	fs, _ := stuffbin.NewFS()
	files, err := filepath.Glob(filepath.Join("..", "frontend", "public", "docs", "*.html"))
	if err != nil || len(files) == 0 {
		t.Fatalf("docs pages: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		info, _ := os.Stat(f)
		if err := fs.Add(stuffbin.NewFile("/admin/docs/"+filepath.Base(f), info, b)); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := callouts.Load()
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeCalloutStore{}
	var buf bytes.Buffer
	a.fs = fs
	a.log = log.New(&buf, "", 0)
	a.calloutReg = reg
	a.calloutStore = store
	return a, store, &buf
}

func embeddedPage(t *testing.T, a *App, slug string) []byte {
	t.Helper()
	b, err := a.fs.Read("/admin/docs/" + slug + ".html")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func calloutHash(t *testing.T, a *App, key string) string {
	t.Helper()
	e, ok := a.calloutReg.Find(key)
	if !ok {
		t.Fatalf("no entry %s", key)
	}
	p, err := callouts.ParsePage(embeddedPage(t, a, e.Page))
	if err != nil {
		t.Fatal(err)
	}
	el, ok := p.Element(key)
	if !ok {
		t.Fatalf("no element %s", key)
	}
	return el.Hash
}

func adminDoc(t *testing.T, a *App, slug string) string {
	t.Helper()
	e := echo.New()
	rec := httptest.NewRecorder()
	c := e.NewContext(httptest.NewRequest(http.MethodGet, "/admin/docs/"+slug, nil), rec)
	c.SetParamNames("page")
	c.SetParamValues(slug)
	if err := a.AdminDoc(c); err != nil {
		t.Fatal(err)
	}
	return rec.Body.String()
}

func askPage(t *testing.T, a *App, slug string) string {
	t.Helper()
	pages, err := a.docPages()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		if p.Slug == slug {
			return p.HTML
		}
	}
	t.Fatalf("docPages has no %s", slug)
	return ""
}

// I5 (and I11): AdminDoc and docPages both serve the applied page; with nothing published, and on a
// failed event read, both serve the embedded bytes.
func TestReadersApplyPublished(t *testing.T) {
	a, store, logs := calloutsApp(t)
	const key, slug = "ajc-order-confirmation", "ai-journey-campaigns"
	orig := string(embeddedPage(t, a, slug))
	// AdminDoc adds the collapsible-sections kit to every page (docs_sections.go); docPages never.
	served := string(withDocSections([]byte(orig)))
	marker := `data-callout="` + key + `"`

	// Nothing published: every reader byte-identical (G3).
	if got := adminDoc(t, a, slug); got != served {
		t.Fatal("AdminDoc changed a page with nothing published")
	}
	if got := askPage(t, a, slug); got != orig {
		t.Fatal("docPages changed a page with nothing published")
	}

	// One published key: both readers lack the element; other pages untouched.
	store.add(callouts.Event{Key: key, TextHash: calloutHash(t, a, key), Action: callouts.ActionPublish, UserName: "Kaylinn Brophy"})
	for name, got := range map[string]string{"AdminDoc": adminDoc(t, a, slug), "docPages": askPage(t, a, slug)} {
		if strings.Contains(got, marker) || strings.Contains(got, "AfterShip handles the order confirmation") {
			t.Errorf("%s still serves the published element", name)
		}
		if !strings.Contains(got, `data-callout="ajc-standing-offer"`) {
			t.Errorf("%s dropped an unpublished element", name)
		}
	}
	if got := adminDoc(t, a, "sunset-policy"); got != string(withDocSections(embeddedPage(t, a, "sunset-policy"))) {
		t.Error("another page changed")
	}

	// A store returning an error: both readers serve the embedded bytes, and log.
	store.readErr = errors.New("db down")
	if got := adminDoc(t, a, slug); got != served {
		t.Error("AdminDoc on a failed read did not serve the embedded bytes")
	}
	if got := askPage(t, a, slug); got != orig {
		t.Error("docPages on a failed read did not serve the embedded bytes")
	}
	if !strings.Contains(logs.String(), "db down") {
		t.Errorf("the failed read was not logged: %s", logs.String())
	}
}

// A page with no call-out never reads the table.
func TestNoCalloutPageSkipsRead(t *testing.T) {
	a, store, _ := calloutsApp(t)
	store.readErr = errors.New("must not be read")
	if got := adminDoc(t, a, "audience"); got != string(withDocSections(embeddedPage(t, a, "audience"))) {
		t.Fatal("audience changed")
	}
}

func callCallouts(t *testing.T, a *App, u auth.User, method, key, body string) (int, string) {
	t.Helper()
	e := echo.New()
	target := "/api/docs/callouts"
	if key != "" {
		target += "/" + key
	}
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.Set(auth.UserHTTPCtxKey, u)
	h := a.GetDocCallouts
	switch {
	case method == http.MethodPost && key == "publish":
		h = a.PublishDocCallouts
	case method == http.MethodPost:
		c.SetParamNames("key")
		c.SetParamValues(key)
		h = a.PostDocCallout
	}
	if err := h(c); err != nil {
		var he *echo.HTTPError
		if errors.As(err, &he) {
			return he.Code, he.Message.(string)
		}
		t.Fatalf("handler error: %v", err)
	}
	return rec.Code, rec.Body.String()
}

func postBody(hash, action string, note any) string {
	m := map[string]any{"hash": hash, "action": action}
	if note != nil {
		m["note"] = note
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// I6: every POST refusal per D5 writes nothing.
func TestCalloutPostRefusals(t *testing.T) {
	a, store, _ := calloutsApp(t)
	const key = "ajc-standing-offer"
	h := calloutHash(t, a, key)
	long := strings.Repeat("é", callouts.NoteMax+1)
	stale := strings.Repeat("0", 64)
	cases := []struct {
		name string
		u    auth.User
		key  string
		body string
		code int
		msg  string
	}{
		{"API token", apiDecider, key, postBody(h, "accept", nil), 403, a.i18n.T("callouts.apiRefused")},
		{"no permission", noPerm, key, postBody(h, "accept", nil), 403, a.i18n.T("callouts.forbidden")},
		{"unknown key", approver, "nope", postBody(h, "accept", nil), 404, a.i18n.T("callouts.unknown")},
		{"malformed body", approver, key, `{`, 400, ""},
		{"unknown action", approver, key, postBody(h, "publish", nil), 400, a.i18n.T("callouts.badAction")},
		{"empty action", approver, key, postBody(h, "", nil), 400, a.i18n.T("callouts.badAction")},
		{"modify without a note", approver, key, postBody(h, "modify", nil), 400, a.i18n.T("callouts.noteRequired")},
		{"modify with a blank note", approver, key, postBody(h, "modify", "  "), 400, a.i18n.T("callouts.noteRequired")},
		{"comment without a note", approver, key, postBody(h, "comment", ""), 400, a.i18n.T("callouts.noteRequired")},
		{"note over 2,000", approver, key, postBody(h, "modify", long), 400, a.i18n.T("callouts.noteTooLong")},
		{"stale hash", approver, key, postBody(stale, "accept", nil), 409, a.i18n.T("callouts.stale")},
		{"unaccept when not accepted", approver, key, postBody(h, "unaccept", nil), 409, a.i18n.T("callouts.notAccepted")},
	}
	for _, c := range cases {
		code, msg := callCallouts(t, a, c.u, http.MethodPost, c.key, c.body)
		if code != c.code || (c.msg != "" && msg != c.msg) {
			t.Errorf("%s: %d %q, want %d %q", c.name, code, msg, c.code, c.msg)
		}
	}
	if store.writes != 0 {
		t.Fatalf("refusals wrote %d times", store.writes)
	}

	// Accept, then accept again (409), then publish it; then any action is 409 published.
	if code, body := callCallouts(t, a, approver, http.MethodPost, key, postBody(h, "accept", nil)); code != 200 || !strings.Contains(body, `"state":"accepted"`) {
		t.Fatalf("accept: %d %s", code, body)
	}
	if code, msg := callCallouts(t, a, approver, http.MethodPost, key, postBody(h, "accept", nil)); code != 409 || msg != a.i18n.T("callouts.alreadyAccepted") {
		t.Fatalf("accept twice: %d %s", code, msg)
	}
	// An accept stores no note.
	if n := store.events[0].Note; n != nil {
		t.Fatalf("accept stored a note %q", *n)
	}
	writes := store.writes
	store.add(callouts.Event{Key: key, TextHash: h, Action: callouts.ActionPublish, UserName: "K"})
	for _, act := range []string{"accept", "unaccept"} {
		if code, msg := callCallouts(t, a, approver, http.MethodPost, key, postBody(h, act, nil)); code != 409 || msg != a.i18n.T("callouts.alreadyPublished") {
			t.Errorf("%s on published: %d %s", act, code, msg)
		}
	}
	if code, _ := callCallouts(t, a, approver, http.MethodPost, key, postBody(h, "comment", "x")); code != 409 {
		t.Errorf("comment on published: %d", code)
	}
	if store.writes != writes {
		t.Fatal("a refusal on a published call-out wrote")
	}

	// Publish refusals: not a decider, an empty list, an item not accepted / stale / unknown /
	// repeated -- each writes nothing and names the first offender.
	k2 := "ajc-cta-primary"
	h2 := calloutHash(t, a, k2)
	if code, _ := callCallouts(t, a, approver, http.MethodPost, k2, postBody(h2, "accept", nil)); code != 200 {
		t.Fatal("accept k2")
	}
	writes = store.writes
	pub := func(items ...[2]string) string {
		var out []map[string]string
		for _, it := range items {
			out = append(out, map[string]string{"key": it[0], "hash": it[1]})
		}
		b, _ := json.Marshal(map[string]any{"items": out})
		return string(b)
	}
	for name, c := range map[string]struct {
		u    auth.User
		body string
		code int
		name string
	}{
		"not a decider":   {noPerm, pub([2]string{k2, h2}), 403, ""},
		"API token":       {apiDecider, pub([2]string{k2, h2}), 403, ""},
		"empty":           {approver, `{"items":[]}`, 400, ""},
		"not accepted":    {approver, pub([2]string{k2, h2}, [2]string{"sms-naming-convention", calloutHash(t, a, "sms-naming-convention")}), 409, "sms-naming-convention"},
		"stale hash":      {approver, pub([2]string{k2, stale}), 409, k2},
		"unknown key":     {approver, pub([2]string{"nope", h2}), 409, "nope"},
		"repeated":        {approver, pub([2]string{k2, h2}, [2]string{k2, h2}), 409, k2},
		"already publish": {approver, pub([2]string{key, h}), 409, key},
	} {
		code, msg := callCallouts(t, a, c.u, http.MethodPost, "publish", c.body)
		if code != c.code || (c.name != "" && !strings.Contains(msg, c.name)) {
			t.Errorf("publish %s: %d %q", name, code, msg)
		}
	}
	if store.writes != writes {
		t.Fatal("a publish refusal wrote")
	}
	if code, body := callCallouts(t, a, approver, http.MethodPost, "publish", pub([2]string{k2, h2})); code != 200 || !strings.Contains(body, `"key":"`+k2+`","hash"`) {
		t.Fatalf("publish: %d %s", code, body)
	}
}

// I6: the GET's can_decide and every POST call decideGate.
func TestCalloutsUseDecideGate(t *testing.T) {
	a, store, _ := calloutsApp(t)
	orig := decideGate
	defer func() { decideGate = orig }()
	var calls int
	decideGate = func(u auth.User) bool { calls++; return false }
	if _, body := callCallouts(t, a, approver, http.MethodGet, "", ""); !strings.Contains(body, `"can_decide":false`) {
		t.Fatalf("GET: %s", body)
	}
	h := calloutHash(t, a, "ajc-cta-primary")
	if code, _ := callCallouts(t, a, approver, http.MethodPost, "ajc-cta-primary", postBody(h, "accept", nil)); code != 403 {
		t.Fatal("POST passed a refusing gate")
	}
	if code, _ := callCallouts(t, a, approver, http.MethodPost, "publish", `{"items":[{"key":"ajc-cta-primary","hash":"`+h+`"}]}`); code != 403 {
		t.Fatal("publish passed a refusing gate")
	}
	if calls != 3 || store.writes != 0 {
		t.Fatalf("gate calls %d, writes %d", calls, store.writes)
	}
	decideGate = func(u auth.User) bool { return true }
	if _, body := callCallouts(t, a, noPerm, http.MethodGet, "", ""); !strings.Contains(body, `"can_decide":true`) {
		t.Fatalf("GET: %s", body)
	}
	if code, _ := callCallouts(t, a, noPerm, http.MethodPost, "ajc-cta-primary", postBody(h, "accept", nil)); code != 200 {
		t.Fatal("POST refused under an admitting gate")
	}
	decideGate = orig
	for _, u := range []auth.User{approver, superAdmin} {
		if _, body := callCallouts(t, a, u, http.MethodGet, "", ""); !strings.Contains(body, `"can_decide":true`) {
			t.Fatalf("decider GET: %s", body)
		}
	}
	if _, body := callCallouts(t, a, apiDecider, http.MethodGet, "", ""); !strings.Contains(body, `"can_decide":false`) {
		t.Fatalf("API token GET: %s", body)
	}
}

// I6: the GET body.
func TestCalloutsGet(t *testing.T) {
	a, store, _ := calloutsApp(t)
	type view struct {
		Data struct {
			Groups  []callouts.Group `json:"groups"`
			Entries []struct {
				Key      string `json:"key"`
				PageName string `json:"page_name"`
				Section  string `json:"section"`
				Quote    string `json:"quote"`
				Red      bool   `json:"red"`
				Hash     string `json:"hash"`
				State    string `json:"state"`
				StateBy  string `json:"state_by"`
				Gates    []string
				History  []struct {
					Kind    string `json:"kind"`
					Action  string `json:"action"`
					Line    string `json:"line"`
					Earlier bool   `json:"earlier"`
				} `json:"history"`
			} `json:"entries"`
			Published []struct {
				Key, Hash, By string
				At            time.Time
				Group         string   `json:"group"`
				Page          string   `json:"page"`
				PageName      string   `json:"page_name"`
				Section       string   `json:"section"`
				Title         string   `json:"title"`
				Context       string   `json:"context"`
				Quote         string   `json:"quote"`
				Red           *bool    `json:"red"`
				Accept        string   `json:"accept"`
				Effect        string   `json:"effect"`
				Gates         []string `json:"gates"`
				History       []struct {
					Kind    string `json:"kind"`
					Action  string `json:"action"`
					Line    string `json:"line"`
					Earlier bool   `json:"earlier"`
				} `json:"history"`
			} `json:"published"`
			Counts struct {
				Total          int `json:"total"`
				NeedsAttention int `json:"needs_attention"`
				Accepted       int `json:"accepted"`
				Modify         int `json:"modify"`
				Published      int `json:"published"`
			} `json:"counts"`
		} `json:"data"`
	}
	get := func() view {
		code, body := callCallouts(t, a, staffUser, http.MethodGet, "", "")
		if code != 200 {
			t.Fatalf("GET %d %s", code, body)
		}
		var v view
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	n := len(a.calloutReg.Entries)
	v := get()
	if len(v.Data.Entries) != n || len(v.Data.Published) != 0 || v.Data.Counts.Total != n || v.Data.Counts.NeedsAttention != n {
		t.Fatalf("fresh: %d entries, %d published, counts %+v", len(v.Data.Entries), len(v.Data.Published), v.Data.Counts)
	}
	if len(v.Data.Groups) != len(a.calloutReg.Groups) {
		t.Fatal("groups")
	}
	byKey := func(v view, k string) int {
		for i, e := range v.Data.Entries {
			if e.Key == k {
				return i
			}
		}
		return -1
	}
	e := v.Data.Entries[byKey(v, "ajc-order-confirmation")]
	if e.PageName != "AI-generated Journey Campaigns" || e.Section != "Rules for every draft" || !e.Red ||
		!strings.HasPrefix(e.Quote, "Note to Kaylinn Your brief says AfterShip") {
		t.Fatalf("entry: %+v", e)
	}
	if r := v.Data.Entries[byKey(v, "inspect-preheader-length")]; r.Red || r.Section != "Decisions for Marketing" || !strings.HasPrefix(r.Quote, "Preheader length Warns over 100 characters") {
		t.Fatalf("inspect row: %+v", r)
	}

	// States: an accept, a modify, an older-wording event, a publish.
	hA, hM, hP := calloutHash(t, a, "ajc-cta-primary"), calloutHash(t, a, "ajc-standing-offer"), calloutHash(t, a, "sms-naming-convention")
	store.add(callouts.Event{Key: "ajc-cta-primary", TextHash: hA, Action: callouts.ActionAccept, UserName: "Kaylinn Brophy"})
	note := "Please reword."
	store.add(callouts.Event{Key: "ajc-standing-offer", TextHash: strings.Repeat("e", 64), Action: callouts.ActionAccept, UserName: "Kaylinn Brophy"})
	store.add(callouts.Event{Key: "ajc-standing-offer", TextHash: hM, Action: callouts.ActionModify, Note: &note, UserName: "Kaylinn Brophy"})
	store.add(callouts.Event{Key: "sms-naming-convention", TextHash: hP, Action: callouts.ActionAccept, UserName: "Kaylinn Brophy"})
	store.add(callouts.Event{Key: "sms-naming-convention", TextHash: hP, Action: callouts.ActionPublish, UserName: "Kaylinn Brophy"})
	v = get()
	c := v.Data.Counts
	if c.Total != n || c.Published != 1 || c.Accepted != 1 || c.Modify != 1 || c.NeedsAttention != n-3 || len(v.Data.Entries) != n-1 {
		t.Fatalf("counts %+v, %d entries", c, len(v.Data.Entries))
	}
	if byKey(v, "sms-naming-convention") >= 0 || len(v.Data.Published) != 1 || v.Data.Published[0].Key != "sms-naming-convention" || v.Data.Published[0].Hash != hP || v.Data.Published[0].By != "Kaylinn Brophy" {
		t.Fatalf("published: %+v", v.Data.Published)
	}
	// D12: a published item keeps key/hash/at/by and carries the entry view fields and its history
	// (newest first: the publish, the accept, the registry addition).
	pub, reg := v.Data.Published[0], a.calloutReg.Entries[0]
	for _, re := range a.calloutReg.Entries {
		if re.Key == "sms-naming-convention" {
			reg = re
		}
	}
	if pub.At.IsZero() || pub.Group != "open-points" || pub.Page != "sms-admin" || pub.PageName == "" || pub.Section == "" ||
		pub.Title != reg.Title || pub.Context != reg.Context || pub.Accept != reg.Accept || pub.Effect != "remove" ||
		pub.Quote == "" || pub.Red == nil || !*pub.Red || strings.Join(pub.Gates, ",") != strings.Join(reg.Gates, ",") {
		t.Fatalf("published view fields: %+v", pub)
	}
	last := len(pub.History) - 1
	if len(pub.History) != 2+len(reg.History) || pub.History[0].Action != "publish" || pub.History[0].Earlier ||
		pub.History[1].Action != "accept" || pub.History[2].Kind != "registry" || pub.History[last].Line != "Added to Call-outs." {
		t.Fatalf("published history %+v", pub.History)
	}
	if e := v.Data.Entries[byKey(v, "ajc-cta-primary")]; e.State != "accepted" || e.StateBy != "Kaylinn Brophy" {
		t.Fatalf("accepted entry %+v", e)
	}
	// History newest first: the modify, the earlier-wording accept, then the registry addition.
	m := v.Data.Entries[byKey(v, "ajc-standing-offer")]
	if m.State != "modify" || len(m.History) != 3 ||
		m.History[0].Action != "modify" || m.History[0].Earlier ||
		m.History[1].Action != "accept" || !m.History[1].Earlier ||
		m.History[2].Kind != "registry" || m.History[2].Line != "Added to Call-outs." {
		t.Fatalf("history %+v", m.History)
	}

	// A registry key with no element on its page: a 500 naming the key.
	a.calloutReg.Entries = append(a.calloutReg.Entries, callouts.Entry{Key: "ghost-key", Group: "open-points", Page: "sms-admin", Effect: "remove"})
	if code, msg := callCallouts(t, a, staffUser, http.MethodGet, "", ""); code != 500 || !strings.Contains(msg, "ghost-key") {
		t.Fatalf("missing element: %d %s", code, msg)
	}
}

// The routes: the GET for any logged-in user (no pm wrapper), the writes behind brands:decide.
func TestCalloutRoutes(t *testing.T) {
	b, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, re := range []string{
		`g\.GET\("/api/docs/callouts", a\.GetDocCallouts\)`,
		`g\.POST\("/api/docs/callouts/publish", pm\(a\.PublishDocCallouts, "brands:decide"\)\)`,
		`g\.POST\("/api/docs/callouts/:key", pm\(a\.PostDocCallout, "brands:decide"\)\)`,
	} {
		if !regexp.MustCompile(re).Match(b) {
			t.Errorf("handlers.go does not register %s", re)
		}
	}
}

// I8's queries half: doc_callout_events is touched only by an INSERT and a SELECT.
func TestNoMutatingCalloutQueries(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "queries", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("queries: %v", err)
	}
	comment := regexp.MustCompile(`(?m)--.*$`)
	mutating := regexp.MustCompile(`(?i)\b(UPDATE|DELETE|TRUNCATE|MERGE|DROP|ALTER)\b`)
	seen := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range strings.Split(string(b), "-- name:") {
			sql := comment.ReplaceAllString(q, "")
			if !strings.Contains(sql, "doc_callout_events") {
				continue
			}
			seen++
			if m := mutating.FindString(sql); m != "" {
				t.Errorf("%s: a query touching doc_callout_events contains %s", filepath.Base(f), m)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("%d queries touch doc_callout_events, want 2", seen)
	}
}
