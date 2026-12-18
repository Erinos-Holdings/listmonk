package main

// Fork (disabled users) -- integrations DISABLED-USER-SESSIONS-SPEC I1, I3 to I6, I8, I9 against a real
// database, through the real router (twofaHarness, built by initHTTPHandlers), so the session
// middleware, the pm wrapper and the step-up gate are the production ones. LISTMONK_TEST_PG
// opt-in, as the other two-factor tests (a plain go test skips). Fixture names are example.test.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/labstack/echo/v4"
)

// putUser sends PUT /api/users/:id with a body carrying no password (so the admin-password-change
// session cleanup never runs and only the disable can delete sessions).
func putUser(cl *twofaClient, id int, username string, roleID int, status string) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"username": %q, "name": %q, "email": %q, "type": "user", "user_role_id": %d, "status": %q, "password_login": true}`,
		username, username, username+"@example.test", roleID, status)
	return cl.do(http.MethodPut, "/api/users/"+strconv.Itoa(id), echo.MIMEApplicationJSON, body)
}

// I1 + I5 -- a cookie session whose user is disabled directly in the DB (no UpdateUser, so D2 is
// not involved) is refused with the invalid-session 403 on its next /api request and its row is
// gone; an enabled user's session in the same run still succeeds and slides.
func TestMiddlewareEndsDisabledUserSession(t *testing.T) {
	h := newTwofaHarness(t)
	gone := h.user("gone", h.writerRole)
	stays := h.user("stays", h.writerRole)
	goneCl := h.sessionClient(gone)
	staysCl := h.sessionClient(stays)
	// Integrations CONNECTOR-SESSION-LENGTH-SPEC I9: a connector-class session of the disabled user
	// (switch on, so only the disable can end it) is ended at its next use as the browser one is.
	h.db.MustExec(`UPDATE users SET connector_access = TRUE WHERE id = $1`, gone)
	goneConnCl := h.classSessionClient(gone, auth.SessionConnector)

	h.db.MustExec(`UPDATE users SET status = 'disabled' WHERE id = $1`, gone)
	// Both rows were last touched two hours ago, so an accepted request slides its row.
	h.db.MustExec(`UPDATE sessions SET created_at = NOW() - INTERVAL '2 hours'`)

	rec := goneCl.do(http.MethodGet, "/api/profile", "", "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid session") {
		t.Fatalf("disabled user's session: want 403 invalid session, got %d %s", rec.Code, rec.Body.String())
	}
	rec = goneConnCl.do(http.MethodGet, "/api/profile", "", "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid session") {
		t.Fatalf("disabled user's connector-class session: want 403 invalid session, got %d %s", rec.Code, rec.Body.String())
	}
	if n := h.sessionsOf(gone); n != 0 {
		t.Fatalf("disabled user's session rows survived: %d rows", n)
	}

	// I5 -- the control: an enabled user's session is unaffected and slides.
	if rec := staysCl.do(http.MethodGet, "/api/profile", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("enabled user's session: %d %s", rec.Code, rec.Body.String())
	}
	var touched time.Time
	if err := h.db.Get(&touched, `SELECT created_at FROM sessions WHERE id = $1`, staysCl.jar["session"]); err != nil {
		t.Fatalf("enabled user's session row: %v", err)
	}
	if time.Since(touched) > time.Minute {
		t.Fatalf("enabled user's session did not slide: created_at %v", touched)
	}
}

// I3 -- PUT /api/users/:id setting status disabled, by a stamped Super Admin, deletes every
// session row of that user and none of anyone else's, the caller's included.
func TestDisableDeletesUserSessions(t *testing.T) {
	h := newTwofaHarness(t)
	boss := h.user("boss", auth.SuperAdminRoleID)
	victim := h.user("victim", h.writerRole)
	other := h.user("bystander", h.writerRole)
	h.sessionClient(victim)
	h.sessionClient(victim)
	h.sessionClient(other)

	cl := h.sessionClient(boss)
	if rec := cl.stepUpPassword(); rec.Code != http.StatusOK {
		t.Fatalf("step-up: %d %s", rec.Code, rec.Body.String())
	}
	if n := h.sessionsOf(victim); n != 2 {
		t.Fatalf("setup: victim holds %d sessions, want 2", n)
	}

	if rec := putUser(cl, victim, "victim", h.writerRole, auth.UserStatusDisabled); rec.Code != http.StatusOK {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body.String())
	}
	var status string
	h.db.Get(&status, `SELECT status FROM users WHERE id = $1`, victim)
	if status != auth.UserStatusDisabled {
		t.Fatalf("the disable did not land: status %s", status)
	}
	if n := h.sessionsOf(victim); n != 0 {
		t.Fatalf("disabled user's sessions survived the disable: %d rows", n)
	}
	if n := h.sessionsOf(other); n != 1 {
		t.Fatalf("another user's sessions changed: %d rows, want 1", n)
	}
	if n := h.sessionsOf(boss); n != 1 {
		t.Fatalf("the caller's sessions changed: %d rows, want 1", n)
	}
}

// I4 -- a misplacement guard for D2 (it passes with D2 absent): a PUT refused by the
// sole-Super-Admin guard (users.needSuper) deletes no session of its target.
func TestRefusedDisableKeepsSessions(t *testing.T) {
	h := newTwofaHarness(t)
	sole := h.user("sole", auth.SuperAdminRoleID) // the only enabled Super Admin
	h.sessionClient(sole)

	var mgrRole int
	h.db.Get(&mgrRole, `INSERT INTO roles (type, name, permissions) VALUES ('user', 'User manager', '{users:get,users:manage}') RETURNING id`)
	mgr := h.user("mgr", mgrRole)
	cl := h.sessionClient(mgr)
	if rec := cl.stepUpPassword(); rec.Code != http.StatusOK {
		t.Fatalf("step-up: %d %s", rec.Code, rec.Body.String())
	}

	rec := putUser(cl, sole, "sole", auth.SuperAdminRoleID, auth.UserStatusDisabled)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), h.app.i18n.T("users.needSuper")) {
		t.Fatalf("disabling the sole Super Admin: want 400 users.needSuper, got %d %s", rec.Code, rec.Body.String())
	}
	var status string
	h.db.Get(&status, `SELECT status FROM users WHERE id = $1`, sole)
	if status != auth.UserStatusEnabled {
		t.Fatalf("the refused disable landed: status %s", status)
	}
	if n := h.sessionsOf(sole); n != 1 {
		t.Fatalf("a refused disable deleted the target's session: %d rows, want 1", n)
	}
}

// I6 -- disabling an API user refuses its token on the next request (existing behaviour: the
// token cache is rebuilt from enabled users after every user write).
func TestDisableAPIUserRefusesToken(t *testing.T) {
	h := newTwofaHarness(t)
	boss := h.user("boss", auth.SuperAdminRoleID)
	api, err := h.app.core.CreateUser(auth.User{Type: auth.UserTypeAPI, Username: "bot", Name: "bot", UserRoleID: auth.SuperAdminRoleID, Status: auth.UserStatusEnabled})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cacheUsers(h.app.core, h.app.auth); err != nil {
		t.Fatal(err)
	}
	tok := h.client()
	tok.hdr["Authorization"] = "token bot:" + api.Password.String
	if rec := tok.do(http.MethodGet, "/api/profile", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("enabled API token: %d %s", rec.Code, rec.Body.String())
	}

	cl := h.sessionClient(boss)
	if rec := cl.stepUpPassword(); rec.Code != http.StatusOK {
		t.Fatalf("step-up: %d %s", rec.Code, rec.Body.String())
	}
	body := fmt.Sprintf(`{"username": "bot", "name": "bot", "type": "api", "user_role_id": %d, "status": "disabled"}`, auth.SuperAdminRoleID)
	if rec := cl.do(http.MethodPut, "/api/users/"+strconv.Itoa(api.ID), echo.MIMEApplicationJSON, body); rec.Code != http.StatusOK {
		t.Fatalf("disable API user: %d %s", rec.Code, rec.Body.String())
	}

	rec := tok.do(http.MethodGet, "/api/profile", "", "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid API credentials") {
		t.Fatalf("disabled API user's token: want 403 invalid API credentials, got %d %s", rec.Code, rec.Body.String())
	}
}

// I8 -- Amendment A (D4): a session whose login_at is 7 days + 1 minute old is refused and
// destroyed although it was used within the last hour; one at 6 days 23 hours passes. No earlier
// absolute-cap or idle test existed to update.
func TestAbsoluteCapSevenDays(t *testing.T) {
	h := newTwofaHarness(t)
	old := h.user("oldlogin", h.writerRole)
	recent := h.user("recentlogin", h.writerRole)
	oldCl := h.sessionClient(old)
	recentCl := h.sessionClient(recent)

	age := func(cl *twofaClient, loginAge time.Duration) {
		t.Helper()
		h.db.MustExec(`UPDATE sessions SET created_at = NOW() - INTERVAL '30 minutes',
			data = data || jsonb_build_object('login_at', EXTRACT(EPOCH FROM NOW())::BIGINT - $2::BIGINT) WHERE id = $1`,
			cl.jar["session"], int64(loginAge/time.Second))
	}
	age(oldCl, 7*24*time.Hour+time.Minute)
	age(recentCl, 6*24*time.Hour+23*time.Hour)

	rec := oldCl.do(http.MethodGet, "/api/profile", "", "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid session") {
		t.Fatalf("login 7 days + 1 minute ago: want 403 invalid session, got %d %s", rec.Code, rec.Body.String())
	}
	if n := h.sessionsOf(old); n != 0 {
		t.Fatalf("the over-cap session was not destroyed: %d rows", n)
	}
	if rec := recentCl.do(http.MethodGet, "/api/profile", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("login 6 days 23 hours ago: want 200, got %d %s", rec.Code, rec.Body.String())
	}
	if n := h.sessionsOf(recent); n != 1 {
		t.Fatalf("the in-cap session row: %d rows, want 1", n)
	}
}

// I8b -- Amendment A (D4), stage 4 review F2: a session idle for 3 days + 1 minute is refused
// (the store's TTL, postgres.Opt{TTL: sessTTL}); one idle for 2 days 23 hours passes. Both signed
// in an hour ago, so only the idle limit decides.
func TestIdleLimitThreeDays(t *testing.T) {
	h := newTwofaHarness(t)
	idle := h.user("idlesess", h.writerRole)
	active := h.user("activesess", h.writerRole)
	idleCl := h.sessionClient(idle)
	activeCl := h.sessionClient(active)

	age := func(cl *twofaClient, idleFor time.Duration) {
		t.Helper()
		h.db.MustExec(`UPDATE sessions SET created_at = NOW() - make_interval(secs => $2),
			data = data || jsonb_build_object('login_at', EXTRACT(EPOCH FROM NOW())::BIGINT - 3600) WHERE id = $1`,
			cl.jar["session"], float64(idleFor/time.Second))
	}
	age(idleCl, 3*24*time.Hour+time.Minute)
	age(activeCl, 2*24*time.Hour+23*time.Hour)

	if rec := idleCl.do(http.MethodGet, "/api/profile", "", ""); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid session") {
		t.Fatalf("idle 3 days + 1 minute: want 403 invalid session, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := activeCl.do(http.MethodGet, "/api/profile", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("idle 2 days 23 hours: want 200, got %d %s", rec.Code, rec.Body.String())
	}
}

// I9 -- Amendment A (D6): GET / answers 302 to /admin, with and without a session cookie.
func TestHomeRedirectsToAdmin(t *testing.T) {
	h := newTwofaHarness(t)
	u := h.user("homeuser", h.writerRole)
	for label, cl := range map[string]*twofaClient{"no cookie": h.client(), "session cookie": h.sessionClient(u)} {
		rec := cl.do(http.MethodGet, "/", "", "")
		if rec.Code != http.StatusFound || location(rec) != uriAdmin {
			t.Errorf("GET / with %s: want 302 %s, got %d Location %q", label, uriAdmin, rec.Code, location(rec))
		}
	}
}
