package main

// Fork -- integrations DOCS-ASK-SPEC I5 and I10: POST /api/docs/ask. Registered for any logged-in
// user (no permission, D2); refuses an empty or over-long (1,001-character) question and a bad lang
// (400, nothing sent); 503 while app.review_url is empty; a 200 relays the Lambda's JSON as
// {data: ...} with every documentation page (sorted by file name) signed and sent; a Lambda failure
// is a 502; the log carries the question's length and the outcome, never its text (I5). The client
// timeout (28 s) exceeds the Lambda's model budget (20 s) and is below the page's 30 s.

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/internal/i18n"
	"github.com/knadh/listmonk/internal/review"
	"github.com/knadh/stuffbin"
	"github.com/labstack/echo/v4"
)

// docsAskLambdaBudget mirrors the integrations Lambda's MODEL_BUDGET_MS (lambda/campaign-review/
// docs-ask.ts): the model call's budget from its handler entry.
const docsAskLambdaBudget = 20 * time.Second

func TestDocsAskRoute(t *testing.T) {
	b, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	// No pm(...) wrapper: the documentation pages' own audience (AdminDoc).
	re := `g\.POST\("/api/docs/ask", a\.DocsAsk\)`
	if !regexp.MustCompile(re).Match(b) {
		t.Fatalf("handlers.go does not register %s", re)
	}
}

func TestDocsAskTimeouts(t *testing.T) {
	if core.DocsAskTimeout <= docsAskLambdaBudget {
		t.Fatalf("DocsAskTimeout %v must exceed the Lambda's model budget %v", core.DocsAskTimeout, docsAskLambdaBudget)
	}
	if core.DocsAskTimeout >= 30*time.Second {
		t.Fatalf("DocsAskTimeout %v must stay under CloudFront's 30 s origin timeout and the page's 30 s", core.DocsAskTimeout)
	}
	api, err := os.ReadFile("../frontend/src/api/index.js")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`'/api/docs/ask',\s*\{ question, lang \},\s*\{[^}]*timeout: (\d+)`).FindSubmatch(api)
	if m == nil {
		t.Fatal("frontend/src/api/index.js: askDocs carries no per-call timeout")
	}
	if ms, _ := strconv.Atoi(string(m[1])); time.Duration(ms)*time.Millisecond <= core.DocsAskTimeout {
		t.Fatalf("the page's timeout %d ms must exceed the fork's client %v", ms, core.DocsAskTimeout)
	}
}

// docsAskApp is an App with an i18n, a buffered log and an embedded FS holding two documentation
// pages (written out of order) and one non-page file.
func docsAskApp(t *testing.T) (*App, *bytes.Buffer) {
	t.Helper()
	i, err := i18n.New([]byte(`{"_.code":"en","_.name":"English","docs.askNotConfigured":"off","docs.askUnavailable":"unavailable","docs.askTooLong":"too long","globals.messages.invalidData":"invalid"}`))
	if err != nil {
		t.Fatal(err)
	}
	fs, _ := stuffbin.NewFS()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"/admin/docs/sunset-policy.html": "<h1>Sunset</h1><h2 id=\"holds\">Holds</h2>",
		"/admin/docs/audience.html":      "<h1>Audience</h1>",
		"/admin/docs/notes.txt":          "not a page",
	} {
		p := filepath.Join(dir, filepath.Base(name))
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		info, _ := os.Stat(p)
		if err := fs.Add(stuffbin.NewFile(name, info, []byte(body))); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	return &App{i18n: i, log: log.New(&buf, "", 0), fs: fs}, &buf
}

// The users as setupUserFields loads them: UserRole.ID set, UserRoleID zeroed (§8 G2). staffUser holds
// lists:get_all (a staff role); brandUser is brand-scoped (list grants only); superUser is role 1 with
// an empty permission map; apiUser is an API token holding lists:get_all (the BI token's shape, G1).
func loadedUser(typ string, roleID int, perms ...string) auth.User {
	u := auth.User{Type: typ, PermissionsMap: map[string]struct{}{}}
	u.UserRole.ID = roleID
	for _, p := range perms {
		u.PermissionsMap[p] = struct{}{}
	}
	return u
}

var (
	staffUser = loadedUser(auth.UserTypeUser, 2, auth.PermListGetAll, auth.PermCampaignsGetAll)
	brandUser = loadedUser(auth.UserTypeUser, 11, auth.PermCampaignsGetAnalytics, "lists:get")
	superUser = loadedUser(auth.UserTypeUser, auth.SuperAdminRoleID)
	apiUser   = loadedUser(auth.UserTypeAPI, 20, auth.PermListGetAll, auth.PermCampaignsGetAnalytics)
)

func postDocsAsk(t *testing.T, a *App, body string) (*httptest.ResponseRecorder, error) {
	t.Helper()
	return postDocsAskAs(t, a, body, staffUser)
}

func postDocsAskAs(t *testing.T, a *App, body string, u auth.User) (*httptest.ResponseRecorder, error) {
	t.Helper()
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/api/docs/ask", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.Set(auth.UserHTTPCtxKey, u)
	return rec, a.DocsAsk(c)
}

// I15 (D10): the signed body's runbook flag is the session user's lists:get_all -- true for staff
// (and Super Admin), false for a brand-scoped user. The flag is inside the signed bytes.
func TestDocsAskRunbookPerUser(t *testing.T) {
	const secret = "review-test-secret"
	var gotBody []byte
	var gotTS, gotSig string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		gotTS = r.Header.Get("X-Review-Timestamp")
		gotSig = r.Header.Get("X-Review-Signature")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()
	t.Cleanup(func() {
		ko.Set("app.review_url", "")
		ko.Set("app.review_hmac_secret", "")
	})
	ko.Set("app.review_url", srv.URL)
	ko.Set("app.review_hmac_secret", secret)
	a, _ := docsAskApp(t)

	for _, tc := range []struct {
		name string
		user auth.User
		want bool
	}{{"staff", staffUser, true}, {"super admin", superUser, true}, {"brand-scoped", brandUser, false}, {"api token", apiUser, false}} {
		gotBody = nil
		if _, err := postDocsAskAs(t, a, `{"question":"how do holds work?","lang":"en"}`, tc.user); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		var sent map[string]json.RawMessage
		if err := json.Unmarshal(gotBody, &sent); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := string(sent["runbook"]); got != strconv.FormatBool(tc.want) {
			t.Fatalf("%s: runbook = %s, want %v (a JSON boolean)", tc.name, got, tc.want)
		}
		ts, _ := strconv.ParseInt(gotTS, 10, 64)
		if review.Sign(secret, ts, gotBody) != gotSig {
			t.Fatalf("%s: the runbook flag is not inside the signed body", tc.name)
		}
	}
	if docsRunbookAllowed(brandUser) || docsRunbookAllowed(apiUser) || !docsRunbookAllowed(staffUser) || !docsRunbookAllowed(superUser) {
		t.Fatal("docsRunbookAllowed must be a user-type account holding lists:get_all (or Super Admin)")
	}
}

func TestDocsAsk(t *testing.T) {
	const secret = "review-test-secret"
	const question = "SECRET-QUESTION-TEXT how do holds work?"
	const answer = `{"status":"ok","answer":"A hold...","sources":[],"discrepancies":[],"corpus":{"runbookAsOf":"2026-12-04T17:00:00Z"}}`

	var status int
	var gotBody []byte
	var gotTS, gotSig string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		gotTS = r.Header.Get("X-Review-Timestamp")
		gotSig = r.Header.Get("X-Review-Signature")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	t.Cleanup(func() {
		ko.Set("app.review_url", "")
		ko.Set("app.review_hmac_secret", "")
	})

	a, logs := docsAskApp(t)
	ask := func(q, lang string) string {
		b, _ := json.Marshal(map[string]string{"question": q, "lang": lang})
		return string(b)
	}

	// I10: refused before anything else -- even with the gate on, nothing is sent.
	ko.Set("app.review_url", srv.URL)
	ko.Set("app.review_hmac_secret", secret)
	for _, bad := range []string{
		ask(strings.Repeat("a", 1001), "en"),
		ask(strings.Repeat("é", 1001), "en"),
		ask("   ", "en"),
		ask("q", "EN"),
		ask("q", "english"),
		ask("q", ""),
		`not json`,
	} {
		if _, err := postDocsAsk(t, a, bad); httpCode(err) != http.StatusBadRequest {
			t.Fatalf("%.40s: %v, want 400", bad, err)
		}
	}
	if gotBody != nil {
		t.Fatal("a bad request: the Lambda was called")
	}

	// I10: the gate off -- 503, nothing sent.
	ko.Set("app.review_url", "")
	if _, err := postDocsAsk(t, a, ask(question, "en")); httpCode(err) != http.StatusServiceUnavailable {
		t.Fatalf("gate off: %v, want 503", err)
	}
	if gotBody != nil {
		t.Fatal("gate off: the Lambda was called")
	}

	// A 200: relayed as {data: ...}; the question, lang and every page (sorted, slug = file name) signed and sent.
	ko.Set("app.review_url", srv.URL)
	status = http.StatusOK
	rec, err := postDocsAsk(t, a, ask(strings.Repeat("a", 999)+"?", "en-US"))
	if err != nil || rec.Code != http.StatusOK {
		t.Fatalf("1,000 characters: %v %d", err, rec.Code)
	}
	rec, err = postDocsAsk(t, a, ask(question, "es"))
	if err != nil || rec.Code != http.StatusOK {
		t.Fatalf("200: %v %d", err, rec.Code)
	}
	var out struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || string(out.Data) != answer {
		t.Fatalf("relayed %s (%v), want {data: the Lambda's JSON}", rec.Body.String(), err)
	}
	var sent struct {
		Mode     string         `json:"mode"`
		Question string         `json:"question"`
		Lang     string         `json:"lang"`
		Docs     []core.DocPage `json:"docs"`
	}
	if err := json.Unmarshal(gotBody, &sent); err != nil || sent.Mode != "docs" || sent.Question != question || sent.Lang != "es" {
		t.Fatalf("sent %s (%v)", gotBody, err)
	}
	if len(sent.Docs) != 2 || sent.Docs[0].Slug != "audience" || sent.Docs[1].Slug != "sunset-policy" || sent.Docs[1].HTML != `<h1>Sunset</h1><h2 id="holds">Holds</h2>` {
		t.Fatalf("docs sent: %+v", sent.Docs)
	}
	if !bytes.Contains(gotBody, []byte(`<h2 id=\"holds\">`)) {
		t.Fatal("the pages are sent without HTML escaping")
	}
	ts, _ := strconv.ParseInt(gotTS, 10, 64)
	if want := review.Sign(secret, ts, gotBody); gotSig != want {
		t.Fatalf("X-Review-Signature = %q, want review.Sign = %q", gotSig, want)
	}

	// A Lambda failure: 502.
	for _, s := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusInternalServerError} {
		status = s
		if _, err := postDocsAsk(t, a, ask(question, "en")); httpCode(err) != http.StatusBadGateway {
			t.Fatalf("Lambda %d: %v, want 502", s, err)
		}
	}

	// I5: the log carries the length and the outcome, never the question.
	if strings.Contains(logs.String(), "SECRET-QUESTION-TEXT") {
		t.Fatalf("the log carries the question: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "docs ask: question length "+strconv.Itoa(len(question))+": ok") ||
		!strings.Contains(logs.String(), "docs ask: question length "+strconv.Itoa(len(question))+": failed") {
		t.Fatalf("the outcomes were not logged: %q", logs.String())
	}
}
