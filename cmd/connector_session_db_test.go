package main

// Fork (Claude connector session class) -- integrations
// lambda/claude-connector/CONNECTOR-SESSION-LENGTH-SPEC I2 to I8, I11 and I12 (the fork's half). The
// login, touch, cap, read-only and switch-off rows run against a real database through the real
// router (twofaHarness), LISTMONK_TEST_PG opt-in as the other two-factor tests (a plain go test
// skips them). The fixed proof vector (I11) and the single-call-site source scan (I4) need no
// database and always run. Fixture names are example.test.

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/labstack/echo/v4"
	"github.com/pquerna/otp/totp"
)

// I11 -- the fixed vector. The same three literals are in the integrations repo's
// tests/lambda/claude-connector/listmonk-login.test.ts ("the proof matches the fork's fixed
// vector"); change both together.
const (
	connVecSecret = "Vx7Qm2Kp9Lr4Tz8Wn3Bc6Hd1Fj5Gs0Ya7Ue2Io9Pk4Ql8Rm3Sn6Tb1Vc5Wd0XeZf"
	connVecToken  = "k3J9xQ2mZ7pL4vN8rT1wY6cB5hF0dG3sA8eR2tU6iO4pM1nB7vC9xZ3lK5jH0gQw"
	connVecProof  = "e43b4875c1de32b927c7b0581baabcd1e6b048c18963653e0e2502eca0391afb"
)

// connOffsetSecs is connSessTTL - sessTTL (90 - 3 days), the connector class's anchor offset
// (internal/auth idleOffset; the lengths themselves are pinned by auth's TestSessionLengths).
const connOffsetSecs = 87 * 24 * 3600

// sessionRow reads a session row's class and its anchor's distance from now, in seconds.
func (h *twofaHarness) sessionRow(id string) (kind string, aheadSecs float64, ok bool) {
	h.t.Helper()
	var r struct {
		Kind  string  `db:"kind"`
		Ahead float64 `db:"ahead"`
	}
	if err := h.db.Get(&r, `SELECT COALESCE(data->>'kind', '') AS kind,
		EXTRACT(EPOCH FROM (created_at - LOCALTIMESTAMP))::FLOAT8 AS ahead FROM sessions WHERE id = $1`, id); err != nil {
		return "", 0, false
	}
	return r.Kind, r.Ahead, true
}

func (h *twofaHarness) setConnectorAccess(id int, on bool) {
	h.db.MustExec(`UPDATE users SET connector_access = $2 WHERE id = $1`, id, on)
}

func (h *twofaHarness) connectorSessionsOf(id int) (connector, browser int) {
	h.db.Get(&connector, `SELECT COUNT(*) FROM sessions WHERE data->>'user_id' = $1 AND data->>'kind' = 'connector'`, strconv.Itoa(id))
	h.db.Get(&browser, `SELECT COUNT(*) FROM sessions WHERE data->>'user_id' = $1 AND data->>'kind' IS NULL`, strconv.Itoa(id))
	return connector, browser
}

// I2, I3, I4 (the password-only row), I11 (the fixed-vector row), I12 (the fork's half).
func TestConnectorSessionClass(t *testing.T) {
	// I11 -- the fixed vector, before the harness (which skips without a database).
	if got := connectorProof(connVecSecret, connVecToken); got != connVecProof {
		t.Fatalf("fixed vector: connectorProof = %s, want %s", got, connVecProof)
	}

	h := newTwofaHarness(t)
	const secret = "test-class-secret-0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJ"

	type row struct {
		name      string
		secret    string
		setup     func(id int)
		proof     func(tk string) string // nil: no connector_proof field
		connector bool
		reason    string // the refused-proof log line's reason; "" for no line
	}
	other := strings.Repeat("Z", tmpAuthTokenLen)
	rows := []row{
		{name: "valid proof", secret: secret, proof: func(tk string) string { return connectorProof(secret, tk) }, connector: true},
		{name: "no proof", secret: secret},
		{name: "wrong proof", secret: secret, proof: func(string) string { return strings.Repeat("0", 64) }, reason: "bad proof"},
		{name: "valid proof for a different token", secret: secret, proof: func(string) string { return connectorProof(secret, other) }, reason: "bad proof"},
		{name: "secret unset", secret: "", proof: func(tk string) string { return connectorProof(secret, tk) }, reason: "no secret"},
		{name: "switch off", secret: secret, setup: func(id int) { h.setConnectorAccess(id, false) }, proof: func(tk string) string { return connectorProof(secret, tk) }, reason: "switch off"},
		{name: "type not user", secret: secret, setup: func(id int) { h.db.MustExec(`UPDATE users SET type = 'api' WHERE id = $1`, id) }, proof: func(tk string) string { return connectorProof(secret, tk) }, reason: "switch off"},
	}

	for i, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			username := fmt.Sprintf("conn%d", i)
			id := h.user(username, h.writerRole)
			h.setTOTP(id)
			h.setConnectorAccess(id, true)
			if r.setup != nil {
				r.setup(id)
			}
			h.app.connectorSessionSecret = r.secret
			var logs bytes.Buffer
			saved := h.app.log
			h.app.log = log.New(&logs, "", 0)
			defer func() { h.app.log = saved }()

			cl := h.client()
			tk := cl.mint(id, twofaPurposeChallenge, twofaTokenTTL)
			code, _ := totp.GenerateCode(twofaSecret, time.Now())
			form := url.Values{"token": {tk}, "next": {twofaNextURI}, "totp_code": {code}}
			proof := ""
			if r.proof != nil {
				proof = r.proof(tk)
				form.Set(connectorProofField, proof)
			}
			rec := cl.form(http.MethodPost, "/admin/login/twofa", form)
			if rec.Code != http.StatusFound || location(rec) != twofaNextURI || cl.jar["session"] == "" {
				t.Fatalf("login: want 302 to %s with a session, got %d %q (cookie %q) %s", twofaNextURI, rec.Code, location(rec), cl.jar["session"], rec.Body.String())
			}

			kind, ahead, ok := h.sessionRow(cl.jar["session"])
			if !ok {
				t.Fatal("no session row")
			}
			if r.connector {
				if kind != string(auth.SessionConnector) || ahead < connOffsetSecs-120 || ahead > connOffsetSecs+120 {
					t.Fatalf("want a connector-class row anchored %ds ahead, got kind %q, %0.fs ahead", connOffsetSecs, kind, ahead)
				}
			} else if kind != "" || ahead < -120 || ahead > 120 {
				t.Fatalf("want a browser-class row (no kind, created_at about now), got kind %q, %0.fs ahead", kind, ahead)
			}

			// I12 -- one line with the reason and the username for a refused proof, none of the
			// proof, the token or the secret; no line for an absent or accepted proof.
			var lines []string
			for _, l := range strings.Split(logs.String(), "\n") {
				if strings.Contains(l, "connector") {
					lines = append(lines, l)
				}
			}
			for _, l := range strings.Split(logs.String(), "\n") {
				for _, v := range []string{tk, secret, proof} {
					if v != "" && strings.Contains(l, v) {
						t.Fatalf("a log line carries a secret value: %q", l)
					}
				}
			}
			if r.reason == "" {
				if len(lines) != 0 {
					t.Fatalf("want no connector log line, got %q", lines)
				}
				return
			}
			if len(lines) != 1 || !strings.Contains(lines[0], "("+r.reason+")") || !strings.Contains(lines[0], username) {
				t.Fatalf("want one line naming %q and %s, got %q", r.reason, username, lines)
			}
		})
	}

	// I4 -- a password-only login (no factor, switch off) that posts a connector_proof gets a
	// browser-class session.
	t.Run("password-only login with a proof", func(t *testing.T) {
		id := h.user("connpw", h.writerRole)
		h.setConnectorAccess(id, true)
		h.app.connectorSessionSecret = secret
		cl := h.client()
		rec := cl.form(http.MethodPost, uriLogin, url.Values{"username": {"connpw"}, "password": {twofaPw}, "next": {twofaNextURI},
			connectorProofField: {connectorProof(secret, "")}})
		if rec.Code != http.StatusFound || cl.jar["session"] == "" {
			t.Fatalf("password login: %d %q", rec.Code, location(rec))
		}
		if kind, ahead, ok := h.sessionRow(cl.jar["session"]); !ok || kind != "" || ahead < -120 || ahead > 120 {
			t.Fatalf("password-only login: want a browser-class row, got kind %q, %0.fs ahead (row %v)", kind, ahead, ok)
		}
	})
}

// I4 -- source scan: the connector class constant appears in exactly one non-test function under
// cmd/ (doTwofaVerify); the other completeTwofaLogin callers and the direct SaveSession callers
// pass auth.SessionBrowser literally.
func TestConnectorClassSingleCallSite(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var (
		naming    []string
		twofaArgs = map[string]string{} // caller -> the class argument's source
		saveArgs  = map[string]string{}
	)
	src := func(e ast.Expr) string {
		if sel, ok := e.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok {
				return x.Name + "." + sel.Sel.Name
			}
		}
		if id, ok := e.(*ast.Ident); ok {
			return id.Name
		}
		return fmt.Sprintf("%T", e)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name := fn.Name.Name
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.SelectorExpr:
					if n.Sel.Name == "SessionConnector" {
						naming = append(naming, name)
					}
				case *ast.CallExpr:
					sel, ok := n.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					switch sel.Sel.Name {
					case "completeTwofaLogin":
						if len(n.Args) == 4 {
							twofaArgs[name] += src(n.Args[3])
						} else {
							twofaArgs[name] += "wrong arity"
						}
					case "SaveSession":
						if len(n.Args) == 4 {
							saveArgs[name] += src(n.Args[2])
						} else {
							saveArgs[name] += "wrong arity"
						}
					}
				}
				return true
			})
		}
	}

	sort.Strings(naming)
	if strings.Join(naming, ",") != "doTwofaVerify" {
		t.Fatalf("auth.SessionConnector is named in %v, want only doTwofaVerify", naming)
	}
	wantTwofa := map[string]string{
		"doTwofaVerify":       "class",
		"TwofaPasskeyFinish":  "auth.SessionBrowser",
		"EnrollPage":          "auth.SessionBrowser",
		"EnrollPasskeyFinish": "auth.SessionBrowser",
	}
	if fmt.Sprint(twofaArgs) != fmt.Sprint(wantTwofa) {
		t.Fatalf("completeTwofaLogin callers %v, want %v", twofaArgs, wantTwofa)
	}
	wantSave := map[string]string{
		"completeTwofaLogin": "class",
		"doLogin":            "auth.SessionBrowser",
		"OIDCFinish":         "auth.SessionBrowser",
		"doFirstTimeSetup":   "auth.SessionBrowser",
	}
	if fmt.Sprint(saveArgs) != fmt.Sprint(wantSave) {
		t.Fatalf("SaveSession callers %v, want %v", saveArgs, wantSave)
	}
}

// I5 -- the touch: a connector-class row last touched two hours ago moves to about NOW() + offset;
// one touched ten minutes ago is not rewritten; a browser-class row moves to about now (never the
// offset); a connector-class row last used 89 days ago is still accepted, and one whose anchor is
// more than sessTTL in the past (90 days + 1 minute unused) is not.
func TestSessionClassTouchAndExpiry(t *testing.T) {
	h := newTwofaHarness(t)
	mk := func(name string, class auth.SessionClass) (int, *twofaClient) {
		id := h.user(name, h.writerRole)
		h.setConnectorAccess(id, true)
		return id, h.classSessionClient(id, class)
	}
	seed := func(cl *twofaClient, aheadSecs int) {
		h.db.MustExec(`UPDATE sessions SET created_at = LOCALTIMESTAMP + make_interval(secs => $2) WHERE id = $1`, cl.jar["session"], aheadSecs)
	}
	var stale, fresh, browser, old, gone *twofaClient
	_, stale = mk("stale", auth.SessionConnector)
	_, fresh = mk("fresh", auth.SessionConnector)
	_, browser = mk("browser", auth.SessionBrowser)
	_, old = mk("old", auth.SessionConnector)
	goneID, gone := mk("gone", auth.SessionConnector)

	seed(stale, connOffsetSecs-2*3600)
	seed(fresh, connOffsetSecs-600)
	seed(browser, -2*3600)
	seed(old, connOffsetSecs-89*24*3600)
	seed(gone, -(3*24*3600 + 60))
	var freshBefore time.Time
	h.db.Get(&freshBefore, `SELECT created_at FROM sessions WHERE id = $1`, fresh.jar["session"])

	for label, cl := range map[string]*twofaClient{"stale": stale, "fresh": fresh, "browser": browser, "89 days unused": old} {
		if rec := cl.do(http.MethodGet, "/api/profile", "", ""); rec.Code != http.StatusOK {
			t.Fatalf("%s: GET /api/profile %d %s", label, rec.Code, rec.Body.String())
		}
	}
	if kind, ahead, _ := h.sessionRow(stale.jar["session"]); kind != "connector" || ahead < connOffsetSecs-120 || ahead > connOffsetSecs+120 {
		t.Fatalf("stale connector row: want moved to about NOW() + offset, got kind %q, %0.fs ahead", kind, ahead)
	}
	var freshAfter time.Time
	h.db.Get(&freshAfter, `SELECT created_at FROM sessions WHERE id = $1`, fresh.jar["session"])
	if !freshAfter.Equal(freshBefore) {
		t.Fatalf("a connector row touched ten minutes ago was rewritten: %v -> %v", freshBefore, freshAfter)
	}
	if kind, ahead, _ := h.sessionRow(browser.jar["session"]); kind != "" || ahead < -120 || ahead > 120 {
		t.Fatalf("browser row: want moved to about now, got kind %q, %0.fs ahead", kind, ahead)
	}
	if _, ahead, _ := h.sessionRow(old.jar["session"]); ahead < connOffsetSecs-120 {
		t.Fatalf("a connector row used after 89 days did not slide: %0.fs ahead", ahead)
	}

	rec := gone.do(http.MethodGet, "/api/profile", "", "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid session") {
		t.Fatalf("connector row unused 90 days + 1 minute: want 403 invalid session, got %d %s", rec.Code, rec.Body.String())
	}
	if c, _ := h.connectorSessionsOf(goneID); c != 1 {
		t.Fatalf("setup: the expired row is the store's to prune, got %d rows", c)
	}
}

// I6 -- the absolute cap by class.
func TestSessionClassAbsoluteCap(t *testing.T) {
	h := newTwofaHarness(t)
	mk := func(name string, class auth.SessionClass, loginAge time.Duration) (int, *twofaClient) {
		id := h.user(name, h.writerRole)
		h.setConnectorAccess(id, true)
		cl := h.classSessionClient(id, class)
		h.db.MustExec(`UPDATE sessions SET data = data || jsonb_build_object('login_at', EXTRACT(EPOCH FROM NOW())::BIGINT - $2::BIGINT) WHERE id = $1`,
			cl.jar["session"], int64(loginAge/time.Second))
		return id, cl
	}
	connOldID, connOld := mk("connold", auth.SessionConnector, 181*24*time.Hour)
	connMidID, connMid := mk("connmid", auth.SessionConnector, 8*24*time.Hour)
	browserOldID, browserOld := mk("browserold", auth.SessionBrowser, 8*24*time.Hour)

	for label, c := range map[string]struct {
		cl   *twofaClient
		id   int
		live bool
	}{
		"connector, signed in 181 days ago": {connOld, connOldID, false},
		"connector, signed in 8 days ago":   {connMid, connMidID, true},
		"browser, signed in 8 days ago":     {browserOld, browserOldID, false},
	} {
		rec := c.cl.do(http.MethodGet, "/api/profile", "", "")
		if c.live {
			if rec.Code != http.StatusOK || h.sessionsOf(c.id) != 1 {
				t.Fatalf("%s: want accepted, got %d %s (rows %d)", label, rec.Code, rec.Body.String(), h.sessionsOf(c.id))
			}
			continue
		}
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid session") || h.sessionsOf(c.id) != 0 {
			t.Fatalf("%s: want 403 invalid session and the row destroyed, got %d %s (rows %d)", label, rec.Code, rec.Body.String(), h.sessionsOf(c.id))
		}
	}
}

// I7 -- a connector-class session can only read.
func TestConnectorSessionIsReadOnly(t *testing.T) {
	h := newTwofaHarness(t)
	newCampaign := func(name string) int {
		var id int
		if err := h.db.Get(&id, `INSERT INTO campaigns (uuid, name, subject, from_email, body, messenger, template_id)
			VALUES (gen_random_uuid(), $1, 's', 'f@example.test', 'b', 'email', (SELECT id FROM templates LIMIT 1)) RETURNING id`, name); err != nil {
			t.Fatalf("campaign %s: %v", name, err)
		}
		return id
	}
	campaigns := func(name string) int {
		var n int
		h.db.Get(&n, `SELECT COUNT(*) FROM campaigns WHERE name = $1`, name)
		return n
	}
	lists := func(name string) int {
		var n int
		h.db.Get(&n, `SELECT COUNT(*) FROM lists WHERE name = $1`, name)
		return n
	}
	nameOf := func(id int) string {
		var n string
		h.db.Get(&n, `SELECT name FROM users WHERE id = $1`, id)
		return n
	}

	writes := func(cl *twofaClient, id int, tag string) [3]int {
		camp := newCampaign("camp-" + tag)
		post := cl.do(http.MethodPost, "/api/lists", echo.MIMEApplicationJSON, fmt.Sprintf(`{"name": "list-%s", "type": "private", "optin": "single"}`, tag))
		put := cl.do(http.MethodPut, "/api/profile", echo.MIMEApplicationJSON, fmt.Sprintf(`{"name": "renamed-%s", "email": "%s@example.test"}`, tag, tag))
		del := cl.do(http.MethodDelete, "/api/campaigns/"+strconv.Itoa(camp), "", "")
		for _, rec := range []struct {
			what string
			code int
			body string
		}{{"POST", post.Code, post.Body.String()}, {"PUT", put.Code, put.Body.String()}, {"DELETE", del.Code, del.Body.String()}} {
			t.Logf("%s %s: %d %s", tag, rec.what, rec.code, rec.body)
		}
		return [3]int{post.Code, put.Code, del.Code}
	}

	// One role that may do all three writes (list create, campaign delete; the profile is anyone's).
	var rw int
	h.db.Get(&rw, `INSERT INTO roles (type, name, permissions) VALUES ('user', 'RW', '{campaigns:get_all,campaigns:manage_all,lists:get_all,lists:manage_all}') RETURNING id`)

	// The connector-class session.
	conn := h.user("connro", rw)
	h.setConnectorAccess(conn, true)
	ccl := h.classSessionClient(conn, auth.SessionConnector)
	if rec := ccl.do(http.MethodGet, "/api/profile", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("connector GET: %d %s", rec.Code, rec.Body.String())
	}
	// Last touched two hours ago, so an accepted request would slide it.
	var before time.Time
	h.db.MustExec(`UPDATE sessions SET created_at = LOCALTIMESTAMP + make_interval(secs => $2) WHERE id = $1`, ccl.jar["session"], connOffsetSecs-2*3600)
	h.db.Get(&before, `SELECT created_at FROM sessions WHERE id = $1`, ccl.jar["session"])

	got := writes(ccl, conn, "connro")
	for i, code := range got {
		if code != http.StatusForbidden {
			t.Fatalf("connector write %d: want 403, got %d", i, code)
		}
	}
	if lists("list-connro") != 0 || nameOf(conn) != "connro" || campaigns("camp-connro") != 1 {
		t.Fatalf("a refused connector write changed something: lists %d, name %q, campaigns %d", lists("list-connro"), nameOf(conn), campaigns("camp-connro"))
	}
	var after time.Time
	if err := h.db.Get(&after, `SELECT created_at FROM sessions WHERE id = $1`, ccl.jar["session"]); err != nil {
		t.Fatalf("a refused write ended the connector session: %v", err)
	}
	if !after.Equal(before) {
		t.Fatalf("a refused write slid the connector session: %v -> %v", before, after)
	}

	// POST /api/logout succeeds and ends the session.
	if rec := ccl.do(http.MethodPost, "/api/logout", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("connector logout: %d %s", rec.Code, rec.Body.String())
	}
	if c, _ := h.connectorSessionsOf(conn); c != 0 {
		t.Fatalf("logout left the connector session: %d rows", c)
	}

	// Control: the same writes with a browser-class session succeed.
	br := h.user("browserrw", rw)
	bcl := h.sessionClient(br)
	for i, code := range writes(bcl, br, "browserrw") {
		if code != http.StatusOK {
			t.Fatalf("browser write %d: want 200, got %d", i, code)
		}
	}
	if lists("list-browserrw") != 1 || nameOf(br) != "renamed-browserrw" || campaigns("camp-browserrw") != 0 {
		t.Fatalf("browser writes did not land: lists %d, name %q, campaigns %d", lists("list-browserrw"), nameOf(br), campaigns("camp-browserrw"))
	}
}

// I8 -- switch off: the middleware ends a connector-class session whose user is switched off and
// leaves that user's browser session; a user update that writes the switch off deletes the user's
// connector-class rows and keeps the browser rows; one that leaves it on deletes neither.
func TestConnectorSessionEndsWhenSwitchedOff(t *testing.T) {
	h := newTwofaHarness(t)

	// The middleware rows.
	u := h.user("switchoff", h.writerRole)
	h.setConnectorAccess(u, true)
	ccl := h.classSessionClient(u, auth.SessionConnector)
	bcl := h.sessionClient(u)
	if rec := ccl.do(http.MethodGet, "/api/profile", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("connector session, switch on: %d %s", rec.Code, rec.Body.String())
	}
	h.setConnectorAccess(u, false)
	rec := ccl.do(http.MethodGet, "/api/profile", "", "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid session") {
		t.Fatalf("connector session, switch off: want 403 invalid session, got %d %s", rec.Code, rec.Body.String())
	}
	if c, b := h.connectorSessionsOf(u); c != 0 || b != 1 {
		t.Fatalf("after the switched-off request: connector rows %d (want 0), browser rows %d (want 1)", c, b)
	}
	if rec := bcl.do(http.MethodGet, "/api/profile", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("the same user's browser session: %d %s", rec.Code, rec.Body.String())
	}

	// The user-update rows.
	boss := h.user("boss", auth.SuperAdminRoleID)
	cl := h.sessionClient(boss)
	if rec := cl.stepUpPassword(); rec.Code != http.StatusOK {
		t.Fatalf("step-up: %d %s", rec.Code, rec.Body.String())
	}
	put := func(id int, username, extra string) {
		t.Helper()
		body := fmt.Sprintf(`{"username": %q, "name": %q, "email": "%s@example.test", "type": "user", "user_role_id": %d, "status": "enabled", "password_login": true%s}`,
			username, username, username, h.writerRole, extra)
		if rec := cl.do(http.MethodPut, "/api/users/"+strconv.Itoa(id), echo.MIMEApplicationJSON, body); rec.Code != http.StatusOK {
			t.Fatalf("PUT %s %s: %d %s", username, extra, rec.Code, rec.Body.String())
		}
	}
	both := func(username string) int {
		id := h.user(username, h.writerRole)
		h.setConnectorAccess(id, true)
		h.classSessionClient(id, auth.SessionConnector)
		h.sessionClient(id)
		return id
	}

	off := both("turnedoff")
	put(off, "turnedoff", `, "connector_access": false`)
	if c, b := h.connectorSessionsOf(off); c != 0 || b != 1 {
		t.Fatalf("update writing the switch off: connector rows %d (want 0), browser rows %d (want 1)", c, b)
	}

	for label, extra := range map[string]string{"stays on (true)": `, "connector_access": true`, "stays on (absent)": ``} {
		name := "kept" + strconv.Itoa(len(extra))
		on := both(name)
		put(on, name, extra)
		if c, b := h.connectorSessionsOf(on); c != 1 || b != 1 {
			t.Fatalf("update that %s: connector rows %d, browser rows %d (want 1 and 1)", label, c, b)
		}
	}
}
