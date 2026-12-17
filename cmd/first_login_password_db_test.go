package main

// Fork (first sign-in password) -- integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC I1 to I8, I11
// and I12 against a real database. The login, password, reset, challenge and enrolment pages go
// through the real router (newTwofaHarness: initHTTPHandlers, the session middleware); the user
// writers are called as handlers or queries, and the flag is read from the column after each.
// LISTMONK_TEST_PG opt-in (see link_redirect_db_test.go); fixture emails are example.test only.

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/internal/notifs"
	"github.com/knadh/listmonk/internal/tmptokens"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	"github.com/pquerna/otp/totp"
)

const (
	// flpGiven is the password a user manager chose; flpOwn and flpOther the person's own choices.
	// All three satisfy the password rule (the policy check runs before D4's).
	flpGiven = "Given-By-Manager-2026"
	flpOwn   = "My-Own-Choice-2026!"
	flpOther = "Another-Choice-2026?"
)

// flagged inserts an enabled password user (cost-6 hash of flpGiven) whose password somebody else
// set: password_change_required TRUE.
func (h *twofaHarness) flagged(username string, roleID int) int {
	h.t.Helper()
	var id int
	if err := h.db.Get(&id, `INSERT INTO users (username, password_login, password, email, name, type, user_role_id, status, password_change_required)
		VALUES ($1, true, CRYPT($2, GEN_SALT('bf')), $1 || '@example.test', $1, 'user', $3, 'enabled', TRUE) RETURNING id`, username, flpGiven, roleID); err != nil {
		h.t.Fatalf("flagged user %s: %v", username, err)
	}
	return id
}

func (h *twofaHarness) flagOf(id int) bool {
	h.t.Helper()
	var on bool
	if err := h.db.Get(&on, `SELECT password_change_required FROM users WHERE id = $1`, id); err != nil {
		h.t.Fatalf("flag of %d: %v", id, err)
	}
	return on
}

func (h *twofaHarness) hashOf(id int) string {
	var pw string
	h.db.Get(&pw, `SELECT COALESCE(password, '') FROM users WHERE id = $1`, id)
	return pw
}

// manager inserts an enabled Super Admin (a user manager) and returns the loaded user, for the
// UpdateUser handler's session user.
func (h *twofaHarness) manager(username string) auth.User {
	h.t.Helper()
	u, err := h.app.core.GetUser(h.user(username, auth.SuperAdminRoleID), "", "")
	if err != nil {
		h.t.Fatal(err)
	}
	return u
}

// managerSets calls the UpdateUser handler as mgr to set user id's password, keeping its role.
func (h *twofaHarness) managerSets(mgr auth.User, id int, password string) {
	h.t.Helper()
	var (
		username, email string
		role            int
	)
	if err := h.db.QueryRow(`SELECT username, email, user_role_id FROM users WHERE id = $1`, id).Scan(&username, &email, &role); err != nil {
		h.t.Fatal(err)
	}
	body := fmt.Sprintf(`{"username": %q, "name": %q, "email": %q, "type": "user", "user_role_id": %d, "status": "enabled", "password_login": true, "password": %q}`,
		username, username, email, role, password)
	if code, msg := h.json(h.app.UpdateUser, http.MethodPut, body, func(c echo.Context) { c.Set("id", id); c.Set(auth.UserHTTPCtxKey, mgr) }); code != http.StatusOK {
		h.t.Fatalf("manager sets the password of %d: %d %s", id, code, msg)
	}
}

func (cl *twofaClient) loginWith(username, password string) *httptest.ResponseRecorder {
	return cl.form(http.MethodPost, uriLogin, url.Values{"username": {username}, "password": {password}, "next": {twofaNextURI}})
}

// choose posts the password page's form.
func (cl *twofaClient) choose(token, password string) *httptest.ResponseRecorder {
	return cl.form(http.MethodPost, uriLogin+"/password", url.Values{"token": {token}, "next": {twofaNextURI}, "password": {password}, "password2": {password}})
}

// passwordToken asserts a login that answered with the password page and returns its token: a 302
// to /admin/login/password, no session cookie or row, and a stored token of purpose password bound
// to this client's nonce.
func (cl *twofaClient) passwordToken(t *testing.T, rec *httptest.ResponseRecorder, id int, what string) string {
	t.Helper()
	loc := location(rec)
	if rec.Code != http.StatusFound || !strings.HasPrefix(loc, uriLogin+"/password?") {
		t.Fatalf("%s: want 302 to the password page, got %d %q", what, rec.Code, loc)
	}
	if cl.jar["session"] != "" || cl.h.sessionsOf(id) != 0 {
		t.Fatalf("%s: a session was created (cookie %q, rows %d)", what, cl.jar["session"], cl.h.sessionsOf(id))
	}
	tk := tokenOf(t, loc)
	data, err := tmptokens.Check(tk)
	if p, ok := data.(twofaToken); err != nil || !ok || p.Purpose != twofaPurposePassword || p.UserID != id || p.Nonce == "" || p.Nonce != cl.jar[twofaNonceCookie] {
		t.Fatalf("%s: token payload %+v ok=%v (%v)", what, data, ok, err)
	}
	return tk
}

// I1, I2, I3, I6, I8, I11, I12.
func TestFirstLoginPassword(t *testing.T) {
	h := newTwofaHarness(t)
	app := h.app
	mustDiffer := app.i18n.T("users.passwordMustDiffer")

	// I1 + I2 -- no factor (switch off): the right password gives only the password page; a
	// compliant, different password clears the flag, creates no session and kills the token; the
	// next login is an ordinary one (a session).
	plain := h.flagged("plain", h.writerRole)
	cl := h.client()
	start := time.Now()
	rec := cl.loginWith("plain", flpGiven)
	took := time.Since(start)
	tk := cl.passwordToken(t, rec, plain, "no factor")
	// I6 -- the flagged redirect takes at least loginMinDuration.
	if took < loginMinDuration {
		t.Fatalf("flagged redirect took %s, want >= %s", took, loginMinDuration)
	}

	h.render.name, h.render.data = "", nil
	if rec := cl.do(http.MethodGet, location(rec), "", ""); rec.Code != http.StatusOK || h.render.name != "admin-reset-password" {
		t.Fatalf("password page GET: %d %q", rec.Code, h.render.name)
	}
	if page, ok := h.render.data.(resetPasswordTpl); !ok || !page.ChangeRequired || page.Action != "/admin/login/password" ||
		len(page.Hidden) != 2 || page.Hidden[0] != (hiddenField{"token", tk}) || page.Hidden[1] != (hiddenField{"next", twofaNextURI}) {
		t.Fatalf("password page data %+v", h.render.data)
	}

	// I3 -- the current password is refused, the flag stays, the token still works.
	h.render.data = nil
	if rec := cl.choose(tk, flpGiven); rec.Code != http.StatusOK {
		t.Fatalf("current password on the password page: want the form again, got %d %q", rec.Code, location(rec))
	}
	if page, _ := h.render.data.(resetPasswordTpl); page.Error != mustDiffer {
		t.Fatalf("current password on the password page: error %q, want %q", page.Error, mustDiffer)
	}
	if !h.flagOf(plain) {
		t.Fatal("a refused password cleared the flag")
	}

	rec = cl.choose(tk, flpOwn)
	if want := uriLogin + "?next=" + url.QueryEscape(twofaNextURI); rec.Code != http.StatusFound || location(rec) != want {
		t.Fatalf("password page POST: want 302 to %s, got %d %q", want, rec.Code, location(rec))
	}
	if h.flagOf(plain) {
		t.Fatal("the flag survived the password page")
	}
	if cl.jar["session"] != "" || h.sessionsOf(plain) != 0 {
		t.Fatal("the password page created a session")
	}
	if cl.jar[twofaNonceCookie] != "" {
		t.Fatal("the nonce cookie survived the password page")
	}
	if _, err := tmptokens.Check(tk); err == nil {
		t.Fatal("the used token survived")
	}
	if rec := cl.choose(tk, flpOther); rec.Code != http.StatusFound || location(rec) != uriLogin {
		t.Fatalf("the used token: want 302 to %s, got %d %q", uriLogin, rec.Code, location(rec))
	}
	if ok, _ := app.core.VerifyUserPassword(plain, flpOwn); !ok {
		t.Fatal("the chosen password does not verify")
	}
	if rec := cl.loginWith("plain", flpOwn); rec.Code != http.StatusFound || location(rec) != twofaNextURI || h.sessionsOf(plain) != 1 {
		t.Fatalf("next login: want a session and 302 to %s, got %d %q, %d sessions", twofaNextURI, rec.Code, location(rec), h.sessionsOf(plain))
	}

	// I1 + I2 -- with TOTP: no challenge token before the password page; afterwards, the challenge.
	withTOTP := h.flagged("withtotp", h.writerRole)
	h.setTOTP(withTOTP)
	cl = h.client()
	tk = cl.passwordToken(t, cl.loginWith("withtotp", flpGiven), withTOTP, "TOTP")
	if rec := cl.choose(tk, flpOwn); rec.Code != http.StatusFound || h.flagOf(withTOTP) {
		t.Fatalf("TOTP user's password page: %d, flag %v", rec.Code, h.flagOf(withTOTP))
	}
	if rec := cl.loginWith("withtotp", flpOwn); rec.Code != http.StatusFound || !strings.HasPrefix(location(rec), "/admin/login/twofa?") || h.sessionsOf(withTOTP) != 0 {
		t.Fatalf("TOTP user's next login: want the challenge, got %d %q", rec.Code, location(rec))
	}

	// I1 + I2 -- enforced with RequireTwofa on: no enrolment token before the password page;
	// afterwards, enrolment.
	h.setSwitch(true)
	app = h.app
	enforced := h.flagged("enforced", h.writerRole)
	cl = h.client()
	tk = cl.passwordToken(t, cl.loginWith("enforced", flpGiven), enforced, "enforced")
	if rec := cl.choose(tk, flpOwn); rec.Code != http.StatusFound || h.flagOf(enforced) {
		t.Fatalf("enforced user's password page: %d, flag %v", rec.Code, h.flagOf(enforced))
	}
	if rec := cl.loginWith("enforced", flpOwn); rec.Code != http.StatusFound || !strings.HasPrefix(location(rec), "/admin/login/enroll?") || h.sessionsOf(enforced) != 0 {
		t.Fatalf("enforced user's next login: want enrolment, got %d %q", rec.Code, location(rec))
	}
	h.setSwitch(false)
	app = h.app

	// I6 -- a wrong password for a flagged user: the ordinary invalid-login error, no token.
	wrong := h.flagged("wrong", h.writerRole)
	cl = h.client()
	h.render.name, h.render.data = "", nil
	rec = cl.loginWith("wrong", "Wrong-Password-2026")
	if page, _ := h.render.data.(loginTpl); rec.Code != http.StatusOK || h.render.name != "admin-login" || page.Error != app.i18n.T("users.invalidLogin") || location(rec) != "" {
		t.Fatalf("wrong password: want the login page with %q, got %d %q %+v %q", app.i18n.T("users.invalidLogin"), rec.Code, h.render.name, h.render.data, location(rec))
	}
	if cl.jar[twofaNonceCookie] != "" || cl.jar["session"] != "" || h.sessionsOf(wrong) != 0 || !h.flagOf(wrong) {
		t.Fatal("wrong password: a token, a session or a cleared flag")
	}

	// I11 -- the password page refuses a token without this browser's nonce, a challenge or
	// enrolment token, a disabled user and an unflagged user; the challenge and enrolment pages
	// refuse a password token.
	refused := func(what string, cl *twofaClient, target string) {
		t.Helper()
		if rec := cl.do(http.MethodGet, target, "", ""); rec.Code != http.StatusFound || location(rec) != uriLogin {
			t.Fatalf("%s: want 302 to %s, got %d %q", what, uriLogin, rec.Code, location(rec))
		}
	}
	page := func(tok string) string { return uriLogin + "/password?token=" + tok }
	victim := h.flagged("victim", h.writerRole)
	cl = h.client()
	tk = cl.passwordToken(t, cl.loginWith("victim", flpGiven), victim, "I11 login")
	refused("another browser", h.client(), page(tk))
	refused("a challenge token", cl, page(cl.mint(victim, twofaPurposeChallenge, twofaTokenTTL)))
	refused("an enrolment token", cl, page(cl.mint(victim, twofaPurposeEnroll, enrollTokenTTL)))
	ptk := cl.mint(victim, twofaPurposePassword, passwordTokenTTL)
	refused("a password token at the enrolment page", cl, "/admin/login/enroll?token="+ptk)
	// The challenge page turns away anyone without a factor, so this user holds one.
	holder := h.flagged("holder", h.writerRole)
	h.setTOTP(holder)
	refused("a password token at the challenge page", cl, "/admin/login/twofa?token="+cl.mint(holder, twofaPurposePassword, passwordTokenTTL))
	ptk = cl.mint(victim, twofaPurposePassword, passwordTokenTTL)
	h.db.MustExec(`UPDATE users SET status = 'disabled' WHERE id = $1`, victim)
	refused("a disabled user", cl, page(ptk))
	h.db.MustExec(`UPDATE users SET status = 'enabled', password_change_required = FALSE WHERE id = $1`, victim)
	refused("an unflagged user", cl, page(ptk))
	if rec := cl.choose(ptk, flpOwn); rec.Code != http.StatusFound || location(rec) != uriLogin {
		t.Fatalf("an unflagged user's POST: %d %q", rec.Code, location(rec))
	}
	if ok, _ := app.core.VerifyUserPassword(victim, flpGiven); !ok {
		t.Fatal("an unflagged user's POST changed the password")
	}

	// I12 -- /admin/forgot and /admin/reset for the person's email leave the open password page alone.
	prevTpls := notifs.Tpls
	notifs.Tpls = template.Must(template.New(notifs.TplForgotPassword).Parse(`{{ .ResetURL }}`))
	t.Cleanup(func() { notifs.Tpls = prevTpls })
	sent := &captureMessenger{}
	app.emailMsgr = sent
	t.Cleanup(func() { app.emailMsgr = nil })

	open := h.flagged("open", h.writerRole)
	cl = h.client()
	tk = cl.passwordToken(t, cl.loginWith("open", flpGiven), open, "I12 login")
	other := h.client()
	if rec := other.form(http.MethodPost, "/admin/forgot", url.Values{"email": {"open@example.test"}}); rec.Code != http.StatusOK || len(sent.msgs) != 1 {
		t.Fatalf("forgot: %d, %d emails", rec.Code, len(sent.msgs))
	}
	if rec := other.form(http.MethodPost, "/admin/reset?token=not-the-token&email=open%40example.test", url.Values{"password": {flpOther}, "password2": {flpOther}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("reset with a wrong token: %d", rec.Code)
	}
	if ok, _ := app.core.VerifyUserPassword(open, flpGiven); !ok || !h.flagOf(open) {
		t.Fatal("forgot/reset requests changed the password or the flag")
	}
	h.render.name = ""
	if rec := cl.do(http.MethodGet, page(tk), "", ""); rec.Code != http.StatusOK || h.render.name != "admin-reset-password" {
		t.Fatalf("password page after forgot/reset: %d %q", rec.Code, h.render.name)
	}
	if rec := cl.choose(tk, flpOwn); rec.Code != http.StatusFound || h.flagOf(open) {
		t.Fatalf("password page POST after forgot/reset: %d %q, flag %v", rec.Code, location(rec), h.flagOf(open))
	}

	// I3 + I8 -- the emailed reset link: the current password is refused for a flagged user (the
	// flag and the link stay), then a different one clears the flag. Its page shows why.
	linked := h.flagged("linked", h.writerRole)
	const linkToken = "reset-token-for-the-first-login-test"
	tmptokens.Set("linked@example.test", passwordResetTTL, linkToken)
	resetURL := "/admin/reset?token=" + linkToken + "&email=linked%40example.test"
	h.render.data = nil
	if rec := other.do(http.MethodGet, resetURL, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("reset page GET: %d", rec.Code)
	}
	if p, _ := h.render.data.(resetPasswordTpl); !p.ChangeRequired {
		t.Fatalf("reset page for a flagged user: %+v", h.render.data)
	}
	h.render.data = nil
	if rec := other.form(http.MethodPost, resetURL, url.Values{"password": {flpGiven}, "password2": {flpGiven}}); rec.Code != http.StatusOK {
		t.Fatalf("current password by link: want the form again, got %d", rec.Code)
	}
	if p, _ := h.render.data.(resetPasswordTpl); p.Error != mustDiffer || !p.ChangeRequired {
		t.Fatalf("current password by link: %+v", h.render.data)
	}
	if !h.flagOf(linked) {
		t.Fatal("a refused link password cleared the flag")
	}
	if rec := other.form(http.MethodPost, resetURL, url.Values{"password": {flpOwn}, "password2": {flpOwn}}); rec.Code != http.StatusFound || location(rec) != uriLogin {
		t.Fatalf("reset by link: want 302 to %s, got %d %q", uriLogin, rec.Code, location(rec))
	}
	if h.flagOf(linked) {
		t.Fatal("I8: the emailed reset link did not clear the flag")
	}

	// I3 -- an UNFLAGGED user may re-set their current password by emailed link, as today.
	unflagged := h.flagged("unflagged", h.writerRole)
	h.db.MustExec(`UPDATE users SET password_change_required = FALSE WHERE id = $1`, unflagged)
	tmptokens.Set("unflagged@example.test", passwordResetTTL, linkToken)
	if rec := other.form(http.MethodPost, "/admin/reset?token="+linkToken+"&email=unflagged%40example.test",
		url.Values{"password": {flpGiven}, "password2": {flpGiven}}); rec.Code != http.StatusFound || location(rec) != uriLogin {
		t.Fatalf("unflagged user re-setting the current password: want 302 to %s, got %d %q", uriLogin, rec.Code, location(rec))
	}
}

// captureMessenger records pushed e-mails.
type captureMessenger struct{ msgs []models.Message }

func (m *captureMessenger) Name() string                  { return "email" }
func (m *captureMessenger) Push(msg models.Message) error { m.msgs = append(m.msgs, msg); return nil }
func (m *captureMessenger) Flush() error                  { return nil }
func (m *captureMessenger) Close() error                  { return nil }

// I7 -- after a manager sets a new password, a token issued earlier gives nothing at any finish
// step: the password page saves nothing; the TOTP challenge and the TOTP enrolment create no
// session and store no factor. (The two passkey finish steps go through the same twofaUser call.)
func TestLoginTokenDiesWithPassword(t *testing.T) {
	h := newTwofaHarness(t)
	mgr := h.manager("mgr")
	const reset = "Manager-Reset-2026"

	// The password page.
	pw := h.flagged("pwpage", h.writerRole)
	cl := h.client()
	tk := cl.passwordToken(t, cl.loginWith("pwpage", flpGiven), pw, "password page login")
	h.managerSets(mgr, pw, reset)
	after := h.hashOf(pw)
	if rec := cl.choose(tk, flpOwn); rec.Code != http.StatusFound || location(rec) != uriLogin {
		t.Fatalf("stale password token: want 302 to %s, got %d %q", uriLogin, rec.Code, location(rec))
	}
	if h.hashOf(pw) != after || !h.flagOf(pw) {
		t.Fatal("a stale password token saved a password")
	}
	if ok, _ := h.app.core.VerifyUserPassword(pw, reset); !ok {
		t.Fatal("the manager's password no longer verifies")
	}

	// The TOTP challenge.
	ch := h.user("challenged", h.writerRole)
	h.setTOTP(ch)
	cl = h.client()
	loc := location(cl.login("challenged"))
	if !strings.HasPrefix(loc, "/admin/login/twofa?") {
		t.Fatalf("challenge login: %q", loc)
	}
	tk = tokenOf(t, loc)
	h.managerSets(mgr, ch, reset)
	code, _ := totp.GenerateCode(twofaSecret, time.Now())
	rec := cl.form(http.MethodPost, "/admin/login/twofa", url.Values{"token": {tk}, "next": {twofaNextURI}, "totp_code": {code}})
	if rec.Code != http.StatusFound || location(rec) != uriLogin || cl.jar["session"] != "" || h.sessionsOf(ch) != 0 {
		t.Fatalf("stale challenge token: want 302 to %s and no session, got %d %q, %d sessions", uriLogin, rec.Code, location(rec), h.sessionsOf(ch))
	}

	// The TOTP enrolment (switch on, an enforced user with no factor).
	h.setSwitch(true)
	en := h.user("enrolling", h.writerRole)
	cl = h.client()
	loc = location(cl.login("enrolling"))
	if !strings.HasPrefix(loc, "/admin/login/enroll?") {
		t.Fatalf("enrolment login: %q", loc)
	}
	tk = tokenOf(t, loc)
	h.render.data = nil
	if rec := cl.do(http.MethodGet, loc, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("enrolment page: %d", rec.Code)
	}
	secret := h.render.data.(enrollTpl).Secret
	h.managerSets(mgr, en, reset)
	code, _ = totp.GenerateCode(secret, time.Now())
	rec = cl.form(http.MethodPost, "/admin/login/enroll", url.Values{"token": {tk}, "next": {twofaNextURI}, "secret": {secret}, "totp_code": {code}})
	if rec.Code != http.StatusFound || location(rec) != uriLogin || cl.jar["session"] != "" || h.sessionsOf(en) != 0 {
		t.Fatalf("stale enrolment token: want 302 to %s and no session, got %d %q, %d sessions", uriLogin, rec.Code, location(rec), h.sessionsOf(en))
	}
	if typ, key := h.twofaType(en); typ != "none" || key {
		t.Fatalf("stale enrolment token stored a factor: %q key %v", typ, key)
	}
}

// duringReset runs request while a password reset of user id holds the row and has not committed,
// then commits the reset and returns the request's answer. It waits until the request is blocked on
// the reset, so the overlap is certain: the request read the old password before the reset landed.
func (h *twofaHarness) duringReset(id int, password string, request func() *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	h.t.Helper()
	tx, err := h.db.Beginx()
	if err != nil {
		h.t.Fatal(err)
	}
	defer tx.Rollback()
	var pid int
	if err := tx.Get(&pid, `SELECT pg_backend_pid()`); err != nil {
		h.t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE users SET password = CRYPT($2, GEN_SALT('bf')), password_change_required = TRUE WHERE id = $1`, id, password); err != nil {
		h.t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- request() }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var blocked int
		if err := h.db.Get(&blocked, `SELECT COUNT(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))`, pid); err != nil {
			h.t.Fatal(err)
		}
		if blocked > 0 {
			break
		}
		if time.Now().After(deadline) {
			h.t.Fatal("the request never waited for the reset")
		}
	}
	if err := tx.Commit(); err != nil {
		h.t.Fatal(err)
	}
	return <-done
}

// I13 -- a manager's reset that lands while a login, a password page save, an emailed-link save or a
// two-factor enrolment is running wins: no token, no session, no factor, nothing saved.
func TestResetDuringRequest(t *testing.T) {
	h := newTwofaHarness(t)
	const reset = "Manager-Reset-2026"
	resetWon := func(what string, id int) {
		t.Helper()
		if ok, _ := h.app.core.VerifyUserPassword(id, reset); !ok || !h.flagOf(id) {
			t.Fatalf("%s: the manager's password or flag was lost (flag %v)", what, h.flagOf(id))
		}
		if n := h.sessionsOf(id); n != 0 {
			t.Fatalf("%s: %d sessions", what, n)
		}
	}

	// A login with the old password, for a user who would otherwise get a session at once.
	in := h.flagged("loggingin", h.writerRole)
	h.db.MustExec(`UPDATE users SET password_change_required = FALSE WHERE id = $1`, in)
	cl := h.client()
	rec := h.duringReset(in, reset, func() *httptest.ResponseRecorder { return cl.loginWith("loggingin", flpGiven) })
	if page, _ := h.render.data.(loginTpl); rec.Code != http.StatusOK || location(rec) != "" || page.Error != h.app.i18n.T("users.invalidLogin") {
		t.Fatalf("login during a reset: want the invalid-login page, got %d %q %+v", rec.Code, location(rec), h.render.data)
	}
	if cl.jar[twofaNonceCookie] != "" || cl.jar["session"] != "" {
		t.Fatal("login during a reset: a token or a session cookie")
	}
	resetWon("login", in)

	// The password page.
	pw := h.flagged("choosing", h.writerRole)
	cl = h.client()
	tk := cl.passwordToken(t, cl.loginWith("choosing", flpGiven), pw, "password page login")
	if rec := h.duringReset(pw, reset, func() *httptest.ResponseRecorder { return cl.choose(tk, flpOwn) }); rec.Code != http.StatusFound || location(rec) != uriLogin {
		t.Fatalf("password page during a reset: want 302 to %s, got %d %q", uriLogin, rec.Code, location(rec))
	}
	resetWon("password page", pw)

	// The emailed link: the ordinary invalid-link answer.
	ln := h.flagged("linking", h.writerRole)
	const linkToken = "reset-token-for-the-overlap-test"
	tmptokens.Set("linking@example.test", passwordResetTTL, linkToken)
	if rec := h.duringReset(ln, reset, func() *httptest.ResponseRecorder {
		return cl.form(http.MethodPost, "/admin/reset?token="+linkToken+"&email=linking%40example.test", url.Values{"password": {flpOwn}, "password2": {flpOwn}})
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("emailed link during a reset: want 400, got %d %q", rec.Code, location(rec))
	}
	resetWon("emailed link", ln)

	// The TOTP enrolment (switch on, an enforced user with no factor): no factor, no session.
	h.setSwitch(true)
	en := h.user("enrolling", h.writerRole)
	cl = h.client()
	tk = cl.mint(en, twofaPurposeEnroll, enrollTokenTTL)
	code, _ := totp.GenerateCode(twofaSecret, time.Now())
	if rec := h.duringReset(en, reset, func() *httptest.ResponseRecorder {
		return cl.form(http.MethodPost, "/admin/login/enroll", url.Values{"token": {tk}, "next": {twofaNextURI}, "secret": {twofaSecret}, "totp_code": {code}})
	}); rec.Code != http.StatusFound || location(rec) != uriLogin || cl.jar["session"] != "" {
		t.Fatalf("enrolment during a reset: want 302 to %s, got %d %q", uriLogin, rec.Code, location(rec))
	}
	if typ, key := h.twofaType(en); typ != "none" || key {
		t.Fatalf("enrolment during a reset stored a factor: %q key %v", typ, key)
	}
	resetWon("enrolment", en)

	// The passkey enrolment's write takes the same rule: refused over another hash, stored over the
	// current one.
	if _, err := h.app.core.AddPasskey(en, []byte{1}, []byte(`{}`), "x", core.FactorRule{Enrol: true, IfHash: "stale"}); err == nil {
		t.Fatal("a passkey was stored over a changed password")
	}
	if _, err := h.app.core.AddPasskey(en, []byte{1}, []byte(`{}`), "x", core.FactorRule{Enrol: true, IfHash: h.hashOf(en)}); err != nil {
		t.Fatalf("a passkey over the current password: %v", err)
	}
}

// I4 + I5 -- every row of D2's table, read from the column after the real handler or query; a
// request body's password_change_required never decides the stored value. GET /api/users returns
// the field.
func TestPasswordChangeRequiredWriters(t *testing.T) {
	h := newTwofaHarness(t)
	app := h.app
	mgr := h.manager("mgr")
	flag := func(username string) bool { return h.flagOf(h.userID(username)) }
	body := func(username, typ string, login bool, password string, flag bool) string {
		role := h.writerRole
		if username == "mgr" {
			role = auth.SuperAdminRoleID
		}
		return fmt.Sprintf(`{"username": %q, "name": %q, "email": %q, "type": %q, "user_role_id": %d, "status": "enabled", "password_login": %v, "password": %q, "password_change_required": %v}`,
			username, username, username+"@example.test", typ, role, login, password, flag)
	}
	create := func(username, typ string, login bool, flagIn bool) {
		t.Helper()
		if code, msg := h.json(app.CreateUser, http.MethodPost, body(username, typ, login, flpGiven, flagIn), nil); code != http.StatusOK {
			t.Fatalf("CreateUser %s: %d %s", username, code, msg)
		}
	}
	update := func(as auth.User, username, typ string, login bool, password string, flagIn bool) {
		t.Helper()
		id := h.userID(username)
		if code, msg := h.json(app.UpdateUser, http.MethodPut, body(username, typ, login, password, flagIn), func(c echo.Context) {
			c.Set("id", id)
			c.Set(auth.UserHTTPCtxKey, as)
		}); code != http.StatusOK {
			t.Fatalf("UpdateUser %s: %d %s", username, code, msg)
		}
	}
	set := func(username string, on bool) {
		h.db.MustExec(`UPDATE users SET password_change_required = $2 WHERE username = $1`, username, on)
	}

	// CreateUser, type user, password login on: TRUE, whatever the body says.
	create("newbie", "user", true, false)
	if !flag("newbie") {
		t.Fatal("CreateUser, password user: flag false")
	}
	// ... password login off, and an API user: FALSE, whatever the body says.
	create("nologin", "user", false, true)
	create("apibot", "api", true, true)
	if flag("nologin") || flag("apibot") {
		t.Fatalf("CreateUser: no-login %v, api %v, want false", flag("nologin"), flag("apibot"))
	}

	// UpdateUser with a password, for another user: TRUE (body false).
	set("newbie", false)
	update(mgr, "newbie", "user", true, flpOwn, false)
	if !flag("newbie") {
		t.Fatal("UpdateUser, another user's password: flag false")
	}
	// ... with no password: unchanged, both ways (body says the opposite).
	update(mgr, "newbie", "user", true, "", false)
	if !flag("newbie") {
		t.Fatal("UpdateUser, no password: TRUE was cleared")
	}
	set("newbie", false)
	update(mgr, "newbie", "user", true, "", true)
	if flag("newbie") {
		t.Fatal("UpdateUser, no password: FALSE was set")
	}
	// ... the signed-in manager's own row: FALSE (body true).
	set("mgr", true)
	mgr, _ = app.core.GetUser(mgr.ID, "", "")
	update(mgr, "mgr", "user", true, flpOther, true)
	if flag("mgr") {
		t.Fatal("UpdateUser, the manager's own password: flag true")
	}
	// ... password login off: FALSE.
	set("newbie", true)
	update(mgr, "newbie", "user", false, "", true)
	if flag("newbie") {
		t.Fatal("UpdateUser, password login off: flag true")
	}
	// ... a stored api row (resulting type api): FALSE.
	set("apibot", true)
	update(mgr, "apibot", "api", true, "x", true)
	if flag("apibot") {
		t.Fatal("UpdateUser, api row: flag true")
	}

	// update-user-profile (the Profile page) with a password: FALSE; without one: unchanged, and
	// the body's value is never read.
	h.db.MustExec(`UPDATE users SET password_login = TRUE, password = CRYPT($2, GEN_SALT('bf')), password_change_required = TRUE WHERE username = $1`, "newbie", flpGiven)
	newbie := h.userID("newbie")
	profile := func(password string, flagIn bool) {
		t.Helper()
		b := fmt.Sprintf(`{"name": "newbie", "email": "newbie@example.test", "password": %q, "password_change_required": %v}`, password, flagIn)
		if code, msg := h.json(app.UpdateUserProfile, http.MethodPut, b, h.stepUpSession(newbie)); code != http.StatusOK {
			t.Fatalf("UpdateUserProfile: %d %s", code, msg)
		}
	}
	profile("", false)
	if !flag("newbie") {
		t.Fatal("profile without a password cleared the flag")
	}
	profile(flpOwn, true)
	if flag("newbie") {
		t.Fatal("profile with a password: flag true")
	}
	profile("", true)
	if flag("newbie") {
		t.Fatal("profile body set the flag")
	}

	// doResetPassword (the emailed link): FALSE.
	set("newbie", true)
	const tok = "reset-token-for-the-writers-test"
	tmptokens.Set("newbie@example.test", passwordResetTTL, tok)
	reset := func(c echo.Context) error { return app.doResetPassword(c, tok, "newbie@example.test") }
	if code, _, _ := h.form(reset, url.Values{"password": {flpOther}, "password2": {flpOther}}, nil); code != http.StatusFound || flag("newbie") {
		t.Fatalf("doResetPassword: %d, flag %v", code, flag("newbie"))
	}

	// doFirstTimeSetup, createOIDCUser and the install-time create-user call: FALSE.
	if code, msg, _ := h.form(app.doFirstTimeSetup, url.Values{"email": {"setup@example.test"}, "username": {"setupadmin"},
		"password": {flpGiven}, "password2": {flpGiven}}, nil); code != http.StatusOK {
		t.Fatalf("doFirstTimeSetup: %d %s", code, msg)
	}
	app.cfg.Security.OIDC.DefaultUserRoleID = h.writerRole
	if _, err := app.createOIDCUser(auth.OIDCclaim{Email: "oidc@example.test", Name: "oidc"}, nil); err != nil {
		t.Fatalf("createOIDCUser: %v", err)
	}
	// cmd/install.go's installUser arguments (it reads the process config, so the query is run here).
	if _, err := h.q.CreateUser.Exec("installed", true, flpGiven, "installed@listmonk", "installed", auth.RoleTypeUser, h.writerRole, nil, auth.UserStatusEnabled, false, false); err != nil {
		t.Fatalf("install-time create-user: %v", err)
	}
	for _, u := range []string{"setupadmin", "oidc@example.test", "installed"} {
		if flag(u) {
			t.Fatalf("%s: flag true", u)
		}
	}

	// GET /api/users returns the field.
	set("newbie", true)
	code, out := h.json(app.GetUsers, http.MethodGet, "", nil)
	var resp struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &resp); code != http.StatusOK || err != nil {
		t.Fatalf("GetUsers: %d %v", code, err)
	}
	seen := 0
	for _, u := range resp.Data {
		v, ok := u["password_change_required"].(bool)
		if !ok {
			t.Fatalf("GET /api/users: no password_change_required on %v", u["username"])
		}
		if v != (u["username"] == "newbie") {
			t.Fatalf("GET /api/users: %v has password_change_required %v", u["username"], v)
		}
		seen++
	}
	if seen < 2 {
		t.Fatalf("GET /api/users: %d users", seen)
	}
}
