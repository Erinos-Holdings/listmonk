package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/i18n"
	"github.com/knadh/listmonk/internal/notifs"
	"github.com/knadh/listmonk/internal/tmptokens"
	"github.com/knadh/listmonk/internal/utils"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	"github.com/pquerna/otp/totp"
	"github.com/zerodha/simplesessions/v3"
	"gopkg.in/volatiletech/null.v6"
)

const (
	passwordResetTTL = 30 * time.Minute
	twofaTokenTTL    = 5 * time.Minute

	// Fork (password policy, PASSWORD-POLICY-SPEC D8). doLogin's minimum response time; it
	// must stay above the cost-12 bcrypt time (gate G1 measures it under 500 ms).
	loginMinDuration = 1 * time.Second

	// Length of reset and 2FA auth tokens.
	tmpAuthTokenLen = 64
)

type loginTpl struct {
	Title       string
	Description string

	NextURI          string
	Nonce            string
	PasswordEnabled  bool
	OIDCProvider     string
	OIDCProviderLogo string
	Error            string
}

type oidcState struct {
	Nonce string `json:"nonce"`
	Next  string `json:"next"`
}

type forgotPasswordTpl struct {
	Title       string
	Description string
	Error       string
}

type resetPasswordTpl struct {
	Title       string
	Description string
	Token       string
	Email       string
	Error       string

	// Fork (first sign-in password, integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D3/D5) -- the one
	// template renders the reset page and the password page: where the form posts, its hidden
	// fields, and whether the user must replace a password somebody else set.
	Action         string
	Hidden         []hiddenField
	ChangeRequired bool
}

type hiddenField struct {
	Name  string
	Value string
}

// errTokenRefused is setOwnPassword's answer when the caller's token is refused at the save.
var errTokenRefused = errors.New("password token refused")

type twofaTpl struct {
	Title       string
	Description string
	Token       string
	NextURI     string
	Error       string

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC D5) -- which factors the page offers.
	TOTP    bool
	Passkey bool
}

var (
	oidcProviders = map[string]struct{}{
		"google.com":          {},
		"microsoftonline.com": {},
		"auth0.com":           {},
		"github.com":          {},
	}
)

// LoginPage renders the login page and handles the login form.
func (a *App) LoginPage(c echo.Context) error {
	// Has the user been setup?
	a.Lock()
	needsUserSetup := a.needsUserSetup
	a.Unlock()

	if needsUserSetup {
		return a.LoginSetupPage(c)
	}

	// Process POST login request.
	var loginErr error
	if c.Request().Method == http.MethodPost {
		loginErr = a.doLogin(c)
		if loginErr == nil {
			// Fork (two-factor, integrations PASSKEY-2FA-SPEC I33) -- twofaNext, not SanitizeURI
			// alone, which lets a backslash path through (browsers read "/\host" as "//host").
			return c.Redirect(http.StatusFound, twofaNext(c.FormValue("next")))
		}
	}

	// Render the page, with or without POST.
	return a.renderLoginPage(c, loginErr)
}

// LoginSetupPage renders the first time user login page and handles the login form.
func (a *App) LoginSetupPage(c echo.Context) error {
	// Process POST login request.
	var loginErr error
	if c.Request().Method == http.MethodPost {
		loginErr = a.doFirstTimeSetup(c)
		if loginErr == nil {
			a.Lock()
			a.needsUserSetup = false
			a.Unlock()
			return c.Redirect(http.StatusFound, twofaNext(c.FormValue("next")))
		}
	}

	// Render the page, with or without POST.
	return a.renderLoginSetupPage(c, loginErr)
}

// TwofaPage renders the 2FA verification page and handles the 2FA form submission.
func (a *App) TwofaPage(c echo.Context) error {
	var token, next string

	if c.Request().Method == http.MethodPost {
		token = strings.TrimSpace(c.FormValue("token"))
		next = c.FormValue("next")
	} else {
		token = strings.TrimSpace(c.QueryParam("token"))
		next = c.QueryParam("next")
	}

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC D5) -- a plain local path or the admin home.
	next = twofaNext(next)

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC D5) -- the token must be a challenge token
	// bound to this browser's nonce cookie; anything else (missing, expired, used up, an enrol
	// token, a reset entry) goes back to the login page.
	tk, ok := a.checkTwofaToken(c, token, twofaPurposeChallenge)
	if !ok {
		return c.Redirect(http.StatusFound, uriLogin)
	}
	user, err := a.twofaUser(tk)
	if err != nil || !user.HasTwofaFactor() {
		// No factor left to challenge (an admin reset it meanwhile): start over at login.
		return c.Redirect(http.StatusFound, uriLogin)
	}

	// Process the 2FA verification POST request.
	if c.Request().Method == http.MethodPost {
		return a.doTwofaVerify(c, token, user, next)
	}

	// Render the 2FA verification page.
	return a.renderTwofaPage(c, token, next, user, "")
}

// Logout logs a user out.
func (a *App) Logout(c echo.Context) error {
	// Delete the session from the DB and cookie.
	sess := c.Get(auth.SessionKey).(*simplesessions.Session)
	_ = sess.Destroy()

	return c.JSON(http.StatusOK, okResp{true})
}

// OIDCLogin initializes an OIDC request and redirects to the OIDC provider for login.
func (a *App) OIDCLogin(c echo.Context) error {
	// Verify that the request came from the login page (CSRF).
	nonce, err := c.Cookie("nonce")
	if err != nil || nonce.Value == "" || nonce.Value != c.FormValue("nonce") {
		return echo.NewHTTPError(http.StatusUnauthorized, a.i18n.T("users.invalidRequest"))
	}

	// Sanitize the URL and make it relative.
	next := utils.SanitizeURI(c.FormValue("next"))
	if next == "/" {
		next = uriAdmin
	}

	// Preparethe OIDC payload to send to the provider.
	state := oidcState{Nonce: nonce.Value, Next: next}

	b, err := json.Marshal(state)
	if err != nil {
		a.log.Printf("error marshalling OIDC state: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("globals.messages.internalError"))
	}

	// Redirect to the external OIDC provider.
	return c.Redirect(http.StatusFound, a.auth.GetOIDCAuthURL(base64.URLEncoding.EncodeToString(b), nonce.Value))
}

// OIDCFinish receives the redirect callback from the OIDC provider and completes the handshake.
func (a *App) OIDCFinish(c echo.Context) error {
	// Verify that the request actually originated from the login request (which sets the nonce value).
	nonce, err := c.Cookie("nonce")
	if err != nil || nonce.Value == "" {
		return a.renderLoginPage(c, echo.NewHTTPError(http.StatusUnauthorized, a.i18n.T("users.invalidRequest")))
	}

	// Validate the OIDC token.
	oidcToken, claims, err := a.auth.ExchangeOIDCToken(c.Request().URL.Query().Get("code"), nonce.Value)
	if err != nil {
		return a.renderLoginPage(c, err)
	}

	// Validate the state.
	var state oidcState
	stateB, err := base64.URLEncoding.DecodeString(c.QueryParam("state"))
	if err != nil {
		a.log.Printf("error decoding OIDC state: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("globals.messages.internalError"))
	}
	if err := json.Unmarshal(stateB, &state); err != nil {
		a.log.Printf("error unmarshalling OIDC state: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("globals.messages.internalError"))
	}
	if state.Nonce != nonce.Value {
		return a.renderLoginPage(c, echo.NewHTTPError(http.StatusUnauthorized, a.i18n.T("users.invalidRequest")))
	}

	// Validate e-mail from the claim.
	email := strings.TrimSpace(claims.Email)
	if email == "" {
		return a.renderLoginPage(c, errors.New(a.i18n.Ts("globals.messages.invalidFields", "name", "email")))
	}
	em, err := mail.ParseAddress(email)
	if err != nil {
		return a.renderLoginPage(c, err)
	}
	email = strings.ToLower(em.Address)
	claims.Email = email

	// Get the user by e-mail received from OIDC.
	user, userErr := a.core.GetUser(0, "", email)
	if userErr != nil {
		// If the user doesn't exist, and auto-creation is enabled, create a new user.
		if httpErr, ok := userErr.(*echo.HTTPError); ok && httpErr.Code == http.StatusNotFound && a.cfg.Security.OIDC.AutoCreateUsers {
			u, err := a.createOIDCUser(claims, c)
			if err != nil {
				return a.renderLoginPage(c, err)
			}
			user = u
			userErr = nil
		} else {
			return a.renderLoginPage(c, userErr)
		}
	}

	// Update the user login state (avatar, logged in date) in the DB.
	if err := a.core.UpdateUserLogin(user.ID, claims.Picture); err != nil {
		return a.renderLoginPage(c, err)
	}

	// Set the session in the DB and cookie.
	if err := a.auth.SaveSession(user, oidcToken, auth.SessionBrowser, c); err != nil {
		return a.renderLoginPage(c, err)
	}

	// Redirect to the next page.
	return c.Redirect(http.StatusFound, utils.SanitizeURI(state.Next))
}

// ForgotPage renders the forgot password page and handles the forgot password form.
func (a *App) ForgotPage(c echo.Context) error {
	// Process the forgot password request.
	if c.Request().Method == http.MethodPost {
		return a.doForgotPassword(c)
	}

	// Render the forgot page.
	out := forgotPasswordTpl{Title: a.i18n.T("users.forgotPasswordNewUser")}
	return c.Render(http.StatusOK, "admin-forgot-password", out)
}

// ResetPage renders the reset password page and handles the reset password form.
func (a *App) ResetPage(c echo.Context) error {
	var (
		token = strings.TrimSpace(c.QueryParam("token"))
		email = strings.ToLower(strings.TrimSpace(c.QueryParam("email")))
	)

	// Validate token and email (don't delete it yet, as we may need it for POST).
	data, err := tmptokens.Check(email)
	if err != nil {
		return c.Render(http.StatusBadRequest, tplMessage, makeMsgTpl(a.i18n.T("users.resetPassword"), "", a.i18n.T("users.invalidResetLink")))
	}

	tk, ok := data.(string)
	if !ok || tk != token {
		return c.Render(http.StatusBadRequest, tplMessage, makeMsgTpl(a.i18n.T("users.resetPassword"), "", a.i18n.T("users.invalidResetLink")))
	}

	// Validate that the user exists.
	user, err := a.core.GetUser(0, "", email)
	if err != nil {
		return c.Render(http.StatusBadRequest, tplMessage, makeMsgTpl(a.i18n.T("users.resetPassword"), "", a.i18n.T("users.invalidResetLink")))
	}

	// Process the reset password request form with the new passwords.
	if c.Request().Method == http.MethodPost {
		return a.doResetPassword(c, token, email)
	}

	// Render the reset password form for GET request.
	return a.renderResetPasswordPage(c, token, email, user.PasswordChangeRequired, "")
}

// PasswordPage renders the first sign-in password page and handles its form. Fork (first sign-in
// password, integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D3) -- reached only from doLogin with
// a password token bound to this browser's nonce cookie and to the password that earned it. A
// valid POST saves the new password, ends every session of the user and goes back to the login
// page; it never creates a session.
func (a *App) PasswordPage(c echo.Context) error {
	var token, next string
	if c.Request().Method == http.MethodPost {
		token = strings.TrimSpace(c.FormValue("token"))
		next = c.FormValue("next")
	} else {
		token = strings.TrimSpace(c.QueryParam("token"))
		next = c.QueryParam("next")
	}
	next = twofaNext(next)

	// A missing, expired, used, wrong-purpose or foreign token, a stale one (D6), a disabled user
	// or one no longer flagged: back to the login page.
	tk, ok := a.checkTwofaToken(c, token, twofaPurposePassword)
	if !ok {
		return c.Redirect(http.StatusFound, uriLogin)
	}
	u, err := a.twofaUser(tk)
	if err != nil || !u.PasswordChangeRequired {
		return c.Redirect(http.StatusFound, uriLogin)
	}

	if c.Request().Method != http.MethodPost {
		return a.renderPasswordPage(c, token, next, "")
	}

	errMsg, err := a.setOwnPassword(c, u, func() bool {
		// Use the token up (Get deletes it).
		_, err := tmptokens.Get(token)
		return err == nil
	})
	if errMsg != "" {
		return a.renderPasswordPage(c, token, next, errMsg)
	}
	if err == errTokenRefused {
		return c.Redirect(http.StatusFound, uriLogin)
	}
	if err != nil {
		return err
	}

	a.setTwofaNonce(c, "", -1)
	return c.Redirect(http.StatusFound, uriLogin+"?next="+url.QueryEscape(next))
}

// renderLoginPage renders the login page and handles the login form.
func (a *App) renderLoginPage(c echo.Context, loginErr error) error {
	next := utils.SanitizeURI(c.FormValue("next"))
	if next == "/" {
		next = uriAdmin
	}

	var (
		oidcProviderName = ""
		oidcLogo         = ""
	)
	if a.cfg.Security.OIDC.Enabled {
		// Defaults.
		oidcProviderName = a.cfg.Security.OIDC.ProviderName
		oidcLogo = "oidc.png"

		u, err := url.Parse(a.cfg.Security.OIDC.ProviderURL)
		if err == nil {
			h := strings.Split(u.Hostname(), ".")

			// Get the last two h for the root domain
			prov := ""
			if len(h) >= 2 {
				prov = h[len(h)-2] + "." + h[len(h)-1]
			} else {
				prov = u.Hostname()
			}

			if oidcProviderName == "" {
				oidcProviderName = prov
			}

			// Lookup the logo in the known providers map.
			if _, ok := oidcProviders[prov]; ok {
				oidcLogo = prov + ".png"
			}
		}
	}

	out := loginTpl{
		Title:            a.i18n.T("users.login"),
		PasswordEnabled:  true,
		OIDCProvider:     oidcProviderName,
		OIDCProviderLogo: oidcLogo,
		NextURI:          next,
	}

	// If there was an error in the previous state (POST reqest), set it to render in the template.
	if loginErr != nil {
		if e, ok := loginErr.(*echo.HTTPError); ok {
			out.Error = e.Message.(string)
		} else {
			out.Error = loginErr.Error()
		}
	}

	// Generate and set a nonce for preventing CSRF requests that will be valided in the subsequent requests.
	nonce, err := utils.GenerateRandomString(16)
	if err != nil {
		a.log.Printf("error generating OIDC nonce: %v", err)
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("globals.messages.internalError"))
	}
	c.SetCookie(&http.Cookie{
		Name:     "nonce",
		Value:    nonce,
		HttpOnly: true,
		Path:     "/",
		SameSite: http.SameSiteLaxMode,
	})
	out.Nonce = nonce

	// Render the login page.
	return c.Render(http.StatusOK, "admin-login", out)
}

// renderLoginSetupPage renders the first time user setup page.
func (a *App) renderLoginSetupPage(c echo.Context, loginErr error) error {
	next := utils.SanitizeURI(c.FormValue("next"))
	if next == "/" {
		next = uriAdmin
	}

	out := loginTpl{
		Title:           a.i18n.T("users.login"),
		PasswordEnabled: true,
		NextURI:         next,
	}

	// If there was an error in the previous state (POST reqest), set it to render in the template.
	if loginErr != nil {
		if e, ok := loginErr.(*echo.HTTPError); ok {
			out.Error = e.Message.(string)
		} else {
			out.Error = loginErr.Error()
		}
	}

	return c.Render(http.StatusOK, "admin-login-setup", out)
}

// createOIDCUser creates a new user in the DB with the OIDC claims.
func (a *App) createOIDCUser(claims auth.OIDCclaim, c echo.Context) (auth.User, error) {
	name := claims.Name
	if name == "" {
		name = strings.TrimSpace(claims.PreferredUsername)
	}
	if name == "" {
		name = strings.Split(claims.Email, "@")[0]
	}

	var listRoleID *int
	if a.cfg.Security.OIDC.DefaultListRoleID > 0 {
		listRoleID = &a.cfg.Security.OIDC.DefaultListRoleID
	}

	user, err := a.core.CreateUser(auth.User{
		Type:          auth.UserTypeUser,
		HasPassword:   false,
		PasswordLogin: false,
		Username:      claims.Email,
		Name:          name,
		Email:         null.NewString(claims.Email, true),
		UserRoleID:    a.cfg.Security.OIDC.DefaultUserRoleID,
		ListRoleID:    listRoleID,
		Status:        auth.UserStatusEnabled,
	})

	return user, err
}

// doLogin logs a user in with a username and password.
func (a *App) doLogin(c echo.Context) error {
	var (
		startTime = time.Now()
		username  = strings.TrimSpace(c.FormValue("username"))
		password  = strings.TrimSpace(c.FormValue("password"))
	)

	// Ensure timing mitigation is applied regardless of early returns
	// Fork (password policy, PASSWORD-POLICY-SPEC D8) -- the floor is loginMinDuration (1 s, was
	// 100 ms) so a cost-12 crypt() on a real username is not distinguishable from an unknown one.
	defer func() {
		if elapsed := time.Since(startTime); elapsed < loginMinDuration {
			time.Sleep(loginMinDuration - elapsed)
		}
	}()

	if !strHasLen(username, 3, stdInputMaxLen) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "username"))
	}
	if !strHasLen(password, 8, stdInputMaxLen) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "password"))
	}

	// Log the user in by fetching and verifying credentials from the DB.
	login, err := a.core.LoginUser(username, password)
	if err != nil {
		return err
	}

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC D3/D5) -- login-user returns only the users
	// columns (no role, no permissions, no passkey count), so the full user is loaded before any
	// factor or enforcement question; on the login-user row every Super Admin reads as read-only.
	user, err := a.core.GetUser(login.ID, "", "")
	if err != nil {
		return err
	}

	// Fork (integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D6) -- a password set between the two
	// reads above: the one that was verified is no longer the user's, so this login is refused.
	if user.Password != login.Password {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("users.invalidLogin"))
	}

	// Fork (first sign-in password, integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D3) -- a password
	// somebody else set gets no session, challenge or enrolment token, only the password page.
	// This stays BEFORE every factor question (runbook upgrade-table row 13).
	if user.PasswordChangeRequired {
		return a.issueTwofaToken(c, user, twofaPurposePassword)
	}

	// A user who holds a factor (TOTP or a passkey) is always challenged.
	if user.HasTwofaFactor() {
		return a.issueTwofaToken(c, user, twofaPurposeChallenge)
	}

	// Switch ON: an enforced user with no factor enrols one before getting a session.
	if a.auth.RequireTwofa() && user.IsTwofaEnforced() {
		return a.issueTwofaToken(c, user, twofaPurposeEnroll)
	}

	// Set the session in the DB and cookie.
	if err := a.auth.SaveSession(user, "", auth.SessionBrowser, c); err != nil {
		return err
	}

	return nil
}

// doFirstTimeSetup sets a user up for the first time.
func (a *App) doFirstTimeSetup(c echo.Context) error {
	var (
		email     = strings.TrimSpace(c.FormValue("email"))
		username  = strings.TrimSpace(c.FormValue("username"))
		password  = strings.TrimSpace(c.FormValue("password"))
		password2 = strings.TrimSpace(c.FormValue("password2"))
	)
	if !utils.ValidateEmail(email) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "email"))
	}
	if !strHasLen(username, 3, stdInputMaxLen) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "username"))
	}
	// Fork (password policy, PASSWORD-POLICY-SPEC D3) -- the rule, not strHasLen(…, 8, …).
	if !validatePassword(password) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("users.passwordPolicy"))
	}
	if password != password2 {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("users.passwordMismatch"))
	}

	// Create the default "Super Admin" with all permissions if it doesn't exist.
	if _, err := a.core.GetRole(auth.SuperAdminRoleID); err != nil {
		r := auth.Role{
			Type: auth.RoleTypeUser,
			Name: null.NewString("Super Admin", true),
		}
		for p := range a.cfg.Permissions {
			r.Permissions = append(r.Permissions, p)
		}

		// Create the role in the DB.
		if _, err := a.core.CreateRole(r); err != nil {
			return err
		}
	}

	// Create the super admin user in the DB.
	u := auth.User{
		Type:          auth.UserTypeUser,
		HasPassword:   true,
		PasswordLogin: true,
		Username:      username,
		Name:          username,
		Password:      null.NewString(password, true),
		Email:         null.NewString(email, true),
		UserRoleID:    auth.SuperAdminRoleID,
		Status:        auth.UserStatusEnabled,
	}
	if _, err := a.core.CreateUser(u); err != nil {
		return err
	}

	// Log the user in directly.
	user, err := a.core.LoginUser(username, password)
	if err != nil {
		return err
	}

	// Set the session in the DB and cookie.
	if err := a.auth.SaveSession(user, "", auth.SessionBrowser, c); err != nil {
		return err
	}

	return nil
}

// renderResetPasswordPage renders the reset password page. Fork (integrations
// listmonk/FIRST-LOGIN-PASSWORD-SPEC D5) -- changeRequired (the user is flagged) shows why.
func (a *App) renderResetPasswordPage(c echo.Context, token, email string, changeRequired bool, errMsg string) error {
	out := resetPasswordTpl{
		Title:          a.i18n.T("users.resetPassword"),
		Token:          token,
		Email:          email,
		Error:          errMsg,
		Action:         "/admin/reset?token=" + url.QueryEscape(token) + "&email=" + url.QueryEscape(email),
		ChangeRequired: changeRequired,
	}
	return c.Render(http.StatusOK, "admin-reset-password", out)
}

// renderPasswordPage renders the first sign-in password page (FIRST-LOGIN-PASSWORD-SPEC D3/D5):
// reset-password.html posting to /admin/login/password with the token and next as hidden fields.
func (a *App) renderPasswordPage(c echo.Context, token, next, errMsg string) error {
	out := resetPasswordTpl{
		Title:          a.i18n.T("users.resetPassword"),
		Error:          errMsg,
		Action:         uriLogin + "/password",
		Hidden:         []hiddenField{{"token", token}, {"next", next}},
		ChangeRequired: true,
	}
	return c.Render(http.StatusOK, "admin-reset-password", out)
}

// setOwnPassword is the one validate-and-save step of the reset page and the password page (Fork,
// integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D3/D4); they differ only in their token. It
// checks the password rule, the repeat and, for a flagged user, that the password is not the
// current one; only then does consume check and use up the caller's token. It saves through
// update-user-profile (which clears the flag) and ends all of the user's sessions. A non-empty
// formErr means re-render the form: nothing was used up or saved. errTokenRefused means consume
// refused, or the password changed since u was loaded (D6); nothing was saved.
func (a *App) setOwnPassword(c echo.Context, u auth.User, consume func() bool) (string, error) {
	var (
		password  = c.FormValue("password")
		password2 = c.FormValue("password2")
	)

	// Fork (password policy, PASSWORD-POLICY-SPEC D3) -- the rule, not strHasLen(…, 8, …).
	if !validatePassword(password) {
		return a.i18n.T("users.passwordPolicy"), nil
	}
	if password != password2 {
		return a.i18n.T("users.passwordMismatch"), nil
	}

	// D4 -- a flagged user must not keep the password somebody else chose.
	if u.PasswordChangeRequired {
		same, err := a.core.VerifyUserPassword(u.ID, password)
		if err != nil {
			return "", err
		}
		if same {
			return a.i18n.T("users.passwordMustDiffer"), nil
		}
	}

	if !consume() {
		return "", errTokenRefused
	}

	hash := u.Password.String
	u.Password = null.NewString(password, true)
	if _, err := a.core.UpdateUserProfile(u.ID, u, hash); err != nil {
		if he, ok := err.(*echo.HTTPError); ok && he.Code == http.StatusBadRequest {
			return "", errTokenRefused
		}
		a.log.Printf("error updating user password: %v", err)
		return "", echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("globals.messages.internalError"))
	}

	// Invalidate all existing sessions for the user after the password change.
	if err := a.core.DeleteUserSessions(u.ID, ""); err != nil {
		a.log.Printf("error destroying sessions after password reset for user_id=%d: %v", u.ID, err)
	}
	return "", nil
}

// doForgotPassword handles the forgot password form submission.
func (a *App) doForgotPassword(c echo.Context) error {
	var (
		email = strings.ToLower(strings.TrimSpace(c.FormValue("email")))
	)

	// Validate email format.
	if !utils.ValidateEmail(email) {
		return c.Render(http.StatusOK, tplMessage, makeMsgTpl(a.i18n.T("users.resetPassword"), "", a.i18n.T("users.resetLinkSent")))
	}

	// Get the user by email.
	user, err := a.core.GetUser(0, "", email)
	if err != nil {
		return c.Render(http.StatusOK, tplMessage, makeMsgTpl(a.i18n.T("users.resetPassword"), "", a.i18n.T("users.resetLinkSent")))
	}

	// If the password login is disabled, do not proceed, but show success message to prevent email enumeration.
	if !user.PasswordLogin {
		return c.Render(http.StatusOK, tplMessage, makeMsgTpl(a.i18n.T("users.resetPassword"), "", a.i18n.T("users.resetLinkSent")))
	}

	// Generate a random token.
	token, err := generateRandomString(tmpAuthTokenLen)
	if err != nil {
		a.log.Printf("error generating reset token: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("globals.messages.internalError"))
	}

	// Store the reset token in tmptokens.
	tmptokens.Set(email, passwordResetTTL, token)

	// Prepare the reset URL.
	resetURL := fmt.Sprintf("%s/admin/reset?token=%s&email=%s", a.urlCfg.RootURL, token, url.QueryEscape(email))

	// Prepare the email.
	var msg bytes.Buffer
	data := struct {
		ResetURL string
		L        *i18n.I18n
	}{
		ResetURL: resetURL,
		L:        a.i18n,
	}

	// Render the email template.
	if err := notifs.Tpls.ExecuteTemplate(&msg, notifs.TplForgotPassword, data); err != nil {
		a.log.Printf("error compiling notification template '%s': %v", notifs.TplForgotPassword, err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("globals.messages.internalError"))
	}

	subject, body := notifs.GetTplSubject(a.i18n.T("email.forgotPassword.subject"), msg.Bytes())

	// Send the email.
	if err := a.emailMsgr.Push(models.Message{
		From:    a.cfg.FromEmail,
		To:      []string{email},
		Subject: subject,
		Body:    body,
	}); err != nil {
		a.log.Printf("error sending reset email: %s", err)
	}

	// Show the success e-mail nonetheless to prevent e-mail enumeration.
	return c.Render(http.StatusOK, tplMessage, makeMsgTpl(a.i18n.T("users.resetPassword"), "", a.i18n.T("users.resetLinkSent")))
}

// doResetPassword handles the reset password form submission.
func (a *App) doResetPassword(c echo.Context, token, email string) error {
	refuse := func(key string) error {
		return c.Render(http.StatusBadRequest, tplMessage, makeMsgTpl(a.i18n.T("users.resetPassword"), "", a.i18n.T(key)))
	}

	// Get the user. Fork (integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D3/D4) -- loaded before
	// the token is used up: setOwnPassword's check for a flagged user needs them.
	user, err := a.core.GetUser(0, "", email)
	if err != nil {
		return refuse("users.invalidResetLink")
	}

	refused := "users.invalidResetLink"
	errMsg, err := a.setOwnPassword(c, user, func() bool {
		// Validate and consume the token (this deletes it).
		data, err := tmptokens.Get(email)
		if err != nil {
			return false
		}
		if tk, ok := data.(string); !ok || tk != token {
			return false
		}

		// Password login is disabled for the user.
		if !user.PasswordLogin {
			refused = "public.invalidFeature"
			return false
		}
		return true
	})
	if errMsg != "" {
		return a.renderResetPasswordPage(c, token, email, user.PasswordChangeRequired, errMsg)
	}
	if err == errTokenRefused {
		return refuse(refused)
	}
	if err != nil {
		return err
	}

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC D9) -- the reset link only resets the
	// password. It never creates a session (upstream logged the user in here, so the mailbox alone
	// was a full login past any second factor); the user signs in, and is challenged, as usual.
	return c.Redirect(http.StatusFound, uriLogin)
}

// renderTwofaPage renders the 2FA verification page.
func (a *App) renderTwofaPage(c echo.Context, token, next string, user auth.User, errMsg string) error {
	out := twofaTpl{
		Title:       a.i18n.T("users.twoFA"),
		Description: "",
		Token:       token,
		NextURI:     next,
		Error:       errMsg,
		TOTP:        user.TwofaType == models.TwofaTypeTOTP,
		Passkey:     user.PasskeyCount > 0,
	}
	return c.Render(http.StatusOK, "admin-twofa", out)
}

// doTwofaVerify handles the 2FA verification form submission. The caller reloaded the user and
// refused a disabled one (twofaUser).
func (a *App) doTwofaVerify(c echo.Context, token string, user auth.User, next string) error {
	totpCode := strings.TrimSpace(c.FormValue("totp_code"))

	// Validate.
	if !strHasLen(totpCode, 6, 6) {
		return a.renderTwofaPage(c, token, next, user, a.i18n.T("globals.messages.invalidValue"))
	}

	// Verify that TOTP is actually enabled for the user.
	if user.TwofaType != models.TwofaTypeTOTP {
		return a.renderTwofaPage(c, token, next, user, a.i18n.T("users.twoFANotEnabled"))
	}

	// Verify the TOTP code. Fork (two-factor, integrations PASSKEY-2FA-SPEC D5) -- under the
	// per-user TOTP guess limit.
	valid, limited := a.checkTOTPGuess(user, totpCode, "the login challenge")
	if limited {
		return a.renderTwofaPage(c, token, next, user, a.i18n.T("users.totpLimited"))
	}
	if !valid {
		return a.renderTwofaPage(c, token, next, user, a.i18n.T("globals.messages.invalidValue"))
	}

	// Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D2) -- the only function that names the
	// connector class: a valid connector proof from a switched-on user opens a connector-class
	// session; anything else signs in exactly as before, with a browser-class one.
	class := auth.SessionBrowser
	if a.connectorProofOK(c, token, user) {
		class = auth.SessionConnector
	}

	// Invalidate the token and set the session.
	if err := a.completeTwofaLogin(c, token, user, class); err != nil {
		return err
	}

	// Redirect to the next page.
	return c.Redirect(http.StatusFound, next)
}

// GenerateTOTPQR generates a TOTP QR code for a user to scan with their authenticator app.
func (a *App) GenerateTOTPQR(c echo.Context) error {
	u := c.Get(auth.UserHTTPCtxKey).(auth.User)

	// If TOTP is already enabled, don't generate a new key.
	if u.TwofaType == models.TwofaTypeTOTP {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("users.twoFAAlreadyEnabled"))
	}

	// Generate a new TOTP key.
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      a.cfg.SiteName,
		AccountName: u.Email.String,
	})
	if err != nil {
		a.log.Printf("error generating TOTP key: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("globals.messages.internalError"))
	}

	// Convert the TOTP key to a QR code image.
	img, err := key.Image(200, 200)
	if err != nil {
		a.log.Printf("error generating QR code: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("globals.messages.internalError"))
	}

	// Encode the QR code as a PNG and return it as base64.
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		a.log.Printf("error encoding QR code: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("globals.messages.internalError"))
	}

	return c.JSON(http.StatusOK, okResp{struct {
		Secret string `json:"secret"`
		QR     string `json:"qr"`
	}{
		Secret: key.Secret(),
		QR:     base64.StdEncoding.EncodeToString(buf.Bytes()),
	}})
}
