package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/labstack/echo/v4"
	"github.com/zerodha/simplesessions/stores/postgres/v3"
	"github.com/zerodha/simplesessions/v3"
	"golang.org/x/oauth2"
)

type OIDCclaim struct {
	Email             string `json:"email"`
	EmailVerified     bool   `json:"email_verified"`
	Sub               string `json:"sub"`
	Picture           string `json:"picture"`
	Name              string `json:"name"`
	PreferredUsername string `json:"preferred_username"`
}

type OIDCConfig struct {
	Enabled           bool   `json:"enabled"`
	ProviderURL       string `json:"provider_url"`
	RedirectURL       string `json:"redirect_url"`
	ClientID          string `json:"client_id"`
	ClientSecret      string `json:"client_secret"`
	AutoCreateUsers   bool   `json:"auto_create_users"`
	DefaultUserRoleID int    `json:"default_user_role_id"`
	DefaultListRoleID int    `json:"default_list_role_id"`
}

type BasicAuthConfig struct {
	Enabled  bool   `json:"enabled"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type Config struct {
	OIDC      OIDCConfig
	BasicAuth BasicAuthConfig

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC D4) -- security.require_twofa, read once at
	// init; a settings save reloads the app, which is how a flip takes effect.
	RequireTwofa bool
}

// Callbacks takes two callback functions required by simplesessions.
type Callbacks struct {
	SetCookie func(cookie *http.Cookie, w any) error
	GetCookie func(name string, r any) (*http.Cookie, error)
	GetUser   func(id int) (User, error)
}

type Auth struct {
	apiUsers map[string]User
	sync.RWMutex

	cfg       Config
	oauthCfg  oauth2.Config
	verifier  *oidc.IDTokenVerifier
	provider  *oidc.Provider
	sess      *simplesessions.Manager
	sessStore *postgres.Store
	sessTouch *sql.Stmt
	// Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D3) -- writes a connector-class row's anchor.
	sessAnchor *sql.Stmt
	cb         *Callbacks
	log        *log.Logger

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC D6) -- the atomic step-up attempt counter.
	stepUpCount *sql.Stmt
}

var sessPruneInterval = time.Hour * 12

// Fork (session expiry). Upstream left the store's TTL at its 24h default while issuing a
// 7d cookie, so a browser kept presenting a cookie the server had already expired and the
// admin found out at Save, losing the edits. Both lifetimes now share one constant, and the
// session is sliding (Middleware touches created_at at most hourly and re-issues the cookie)
// up to an absolute cap counted from login_at. Integrations DISABLED-USER-SESSIONS-SPEC
// Amendment A (D4): 3 days idle, re-authentication at least every 7 days (TestSessionLengths).
const (
	sessTTL         = time.Hour * 24 * 3
	sessTouchAfter  = time.Hour
	sessAbsoluteMax = time.Hour * 24 * 7

	// Fork (integrations lambda/claude-connector/CONNECTOR-SESSION-LENGTH-SPEC D1): the connector
	// class -- 90 days idle (sliding) and 180 days from login_at. The Claude connector's grant
	// (lambda/claude-connector/contract.ts TTL.grantS) is pinned to connSessAbsoluteMax (I13).
	connSessTTL         = time.Hour * 24 * 90
	connSessAbsoluteMax = time.Hour * 24 * 180
)

// SessionClass is a session's class (integrations CONNECTOR-SESSION-LENGTH-SPEC D1), stored as the
// server-side session variable "kind". Absent or any value other than SessionConnector is the
// browser class.
type SessionClass string

const (
	// SessionBrowser is the browser class: sessTTL idle, sessAbsoluteMax absolute. It is never
	// written to the row (a browser-class session carries no "kind").
	SessionBrowser SessionClass = ""
	// SessionConnector is the connector class: connSessTTL idle, connSessAbsoluteMax absolute,
	// read-only (D4), alive only while the user's Claude connector switch is on (D5). Only the
	// authenticator-code login step with a valid connector proof opens one (D2).
	SessionConnector SessionClass = "connector"

	sessKindKey = "kind"
)

// idleOffset is the expiry-anchor offset of a class (D3): sessions.created_at is written as
// NOW() + idleOffset, so the store's unchanged sessTTL rule expires the row idleOffset + sessTTL
// after its last use. Zero for the browser class.
func (c SessionClass) idleOffset() time.Duration {
	if c == SessionConnector {
		return connSessTTL - sessTTL
	}
	return 0
}

// absoluteMax is the class's cap counted from login_at (D3).
func (c SessionClass) absoluteMax() time.Duration {
	if c == SessionConnector {
		return connSessAbsoluteMax
	}
	return sessAbsoluteMax
}

// New returns an initialize Auth instance.
func New(cfg Config, db *sql.DB, cb *Callbacks, lo *log.Logger) (*Auth, error) {
	a := &Auth{
		cfg: cfg,
		cb:  cb,
		log: lo,

		apiUsers: map[string]User{},
	}

	// Initialize session manager.
	a.sess = simplesessions.New(simplesessions.Options{
		EnableAutoCreate: false,
		SessionIDLength:  64,
		Cookie: simplesessions.CookieOptions{
			IsHTTPOnly: true,
			MaxAge:     sessTTL,
		},
	})
	st, err := postgres.New(postgres.Opt{TTL: sessTTL}, db)
	if err != nil {
		return nil, err
	}
	a.sessStore = st
	a.sess.UseStore(st)
	a.sess.SetCookieHooks(cb.GetCookie, cb.SetCookie)

	// Fork (session expiry). The store exposes no touch, so the sliding window is a direct
	// statement on the sessions table. The WHERE makes it idempotent under concurrent
	// requests and bounds writes to one per session per hour.
	// Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D3): $3 is the class's anchor offset in
	// seconds (0 for a browser session), in both the SET and the WHERE -- an offset in SET alone
	// would never match a future anchor and the session would never slide.
	touch, err := db.Prepare(`UPDATE sessions SET created_at = NOW() + INTERVAL '1 second' * $3
		WHERE id = $1 AND created_at < NOW() + INTERVAL '1 second' * $3 - INTERVAL '1 second' * $2`)
	if err != nil {
		return nil, err
	}
	a.sessTouch = touch

	// Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D3): the expiry anchor written when a
	// connector-class session is saved.
	anchor, err := db.Prepare(`UPDATE sessions SET created_at = NOW() + INTERVAL '1 second' * $2 WHERE id = $1`)
	if err != nil {
		return nil, err
	}
	a.sessAnchor = anchor

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC D6). One statement reserves a step-up attempt
	// on the session row (data is JSONB; the store writes values as JSON numbers), so concurrent
	// guesses on one session are counted exactly. See StepUpAttempt.
	stepUpCount, err := db.Prepare(`UPDATE sessions SET data = jsonb_set(data, '{stepup_fails}',
		TO_JSONB(COALESCE((data->>'stepup_fails')::INT, 0) + 1)) WHERE id = $1
		RETURNING (data->>'stepup_fails')::INT`)
	if err != nil {
		return nil, err
	}
	a.stepUpCount = stepUpCount

	// Prune dead sessions from the DB periodically.
	// Fork (session expiry). Upstream ran this once at boot (no loop); rows only died at restart.
	go func() {
		for {
			if err := st.Prune(); err != nil {
				lo.Printf("error pruning login sessions: %v", err)
			}
			time.Sleep(sessPruneInterval)
		}
	}()

	return a, nil
}

// CacheAPIUsers caches API users for authenticating requests. It wipes
// the existing cache every time and is meant for syncing all API users
// in the database in one shot.
func (o *Auth) CacheAPIUsers(users []User) {
	o.Lock()
	defer o.Unlock()

	o.apiUsers = map[string]User{}
	for _, u := range users {
		o.apiUsers[u.Username] = u
	}
}

// CacheAPIUser caches an API user for authenticating requests.
func (o *Auth) CacheAPIUser(u User) {
	o.Lock()
	o.apiUsers[u.Username] = u
	o.Unlock()
}

// GetAPIToken validates an API user+token.
func (o *Auth) GetAPIToken(user string, token string) (User, bool) {
	o.RLock()
	t, ok := o.apiUsers[user]
	o.RUnlock()

	if !ok || subtle.ConstantTimeCompare([]byte(t.Password.String), []byte(HashAPIToken(token))) != 1 {
		return User{}, false
	}

	return t, true
}

// initOIDC initializes the OIDC provider, verifier, and OAuth config.
func (o *Auth) initOIDC() error {
	if !o.cfg.OIDC.Enabled {
		return fmt.Errorf("OIDC is not enabled")
	}

	provider, err := oidc.NewProvider(context.Background(), o.cfg.OIDC.ProviderURL)
	if err != nil {
		return fmt.Errorf("error initializing OIDC OAuth provider: %v", err)
	}

	o.verifier = provider.Verifier(&oidc.Config{
		ClientID: o.cfg.OIDC.ClientID,
	})

	o.oauthCfg = oauth2.Config{
		ClientID:     o.cfg.OIDC.ClientID,
		ClientSecret: o.cfg.OIDC.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  o.cfg.OIDC.RedirectURL,
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}
	o.provider = provider

	return nil
}

// getProvider returns the OIDC provider, initializing it if necessary.
func (o *Auth) getProvider() (*oidc.Provider, error) {
	o.Lock()
	defer o.Unlock()

	if o.provider == nil {
		if err := o.initOIDC(); err != nil {
			return nil, err
		}
	}
	return o.provider, nil
}

// getVerifier returns the OIDC verifier, initializing it if necessary.
func (o *Auth) getVerifier() (*oidc.IDTokenVerifier, error) {
	o.Lock()
	defer o.Unlock()

	if o.verifier == nil {
		if err := o.initOIDC(); err != nil {
			return nil, err
		}
	}
	return o.verifier, nil
}

// getOAuthConfig returns the OAuth config, initializing it if necessary.
func (o *Auth) getOAuthConfig() (*oauth2.Config, error) {
	o.Lock()
	defer o.Unlock()

	if o.oauthCfg.ClientID == "" {
		if err := o.initOIDC(); err != nil {
			return nil, err
		}
	}
	return &o.oauthCfg, nil
}

// GetOIDCAuthURL returns the OIDC provider's auth URL to redirect to.
func (o *Auth) GetOIDCAuthURL(state, nonce string) string {
	cfg, err := o.getOAuthConfig()
	if err != nil {
		o.log.Printf("error getting OAuth config: %v", err)
		return ""
	}
	return cfg.AuthCodeURL(state, oidc.Nonce(nonce))
}

// ExchangeOIDCToken takes an OIDC authorization code (recieved via redirect from the OIDC provider),
// validates it, and returns an OIDC token for subsequent auth.
func (o *Auth) ExchangeOIDCToken(code, nonce string) (string, OIDCclaim, error) {
	cfg, err := o.getOAuthConfig()
	if err != nil {
		return "", OIDCclaim{}, echo.NewHTTPError(http.StatusUnauthorized, fmt.Sprintf("error getting OAuth config: %v", err))
	}

	tk, err := cfg.Exchange(context.TODO(), code)
	if err != nil {
		return "", OIDCclaim{}, echo.NewHTTPError(http.StatusUnauthorized, fmt.Sprintf("error exchanging token: %v", err))
	}

	rawIDTk, ok := tk.Extra("id_token").(string)
	if !ok {
		return "", OIDCclaim{}, echo.NewHTTPError(http.StatusUnauthorized, "`id_token` missing.")
	}

	verifier, err := o.getVerifier()
	if err != nil {
		return "", OIDCclaim{}, echo.NewHTTPError(http.StatusUnauthorized, fmt.Sprintf("error getting verifier: %v", err))
	}

	idTk, err := verifier.Verify(context.TODO(), rawIDTk)
	if err != nil {
		return "", OIDCclaim{}, echo.NewHTTPError(http.StatusUnauthorized, fmt.Sprintf("error verifying ID token: %v", err))
	}

	if idTk.Nonce != nonce {
		return "", OIDCclaim{}, echo.NewHTTPError(http.StatusUnauthorized, "nonce did not match")
	}

	var claims OIDCclaim
	if err := idTk.Claims(&claims); err != nil {
		return "", OIDCclaim{}, errors.New("error getting user from OIDC")
	}

	// If claims doesn't have the e-mail, attempt to fetch it from the userinfo endpoint.
	if claims.Email == "" {
		provider, err := o.getProvider()
		if err != nil {
			return "", OIDCclaim{}, fmt.Errorf("error getting provider: %v", err)
		}

		userInfo, err := provider.UserInfo(context.TODO(), oauth2.StaticTokenSource(tk))
		if err != nil {
			return "", OIDCclaim{}, errors.New("error fetching user info from OIDC")
		}

		// Parse the UserInfo claims into the claims struct
		if err := userInfo.Claims(&claims); err != nil {
			return "", OIDCclaim{}, errors.New("error parsing user info claims")
		}
	}

	return rawIDTk, claims, nil
}

// Middleware is the HTTP middleware used for wrapping HTTP handlers registered on the echo router.
// It authorizes token (BasicAuth/token) based and cookie based sessions and on successful auth,
// sets the authenticated User{} on the echo context on the key UserKey. On failure, it sets an Error{}
// instead on the same key.
func (o *Auth) Middleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		// It's an `Authorization` header request.
		hdr := strings.TrimSpace(c.Request().Header.Get("Authorization"))

		// If cookie is set, ignore BasicAuth. This is to preserve backwards compatibility
		// in v3 -> v4 upgrade where the user browser sessions would still have old
		// BasicAuth credentials, which no longer work in the new system which expects
		// session cookies instead, which causes a redirect loop despite loggin in and session
		// cookies being set.
		//
		// TODO: This should be removed in a future version.
		if c := strings.TrimSpace(c.Request().Header.Get("Cookie")); strings.Contains(c, "session=") {
			hdr = ""
		}

		if len(hdr) > 0 {
			key, token, err := parseAuthHeader(hdr)
			if err != nil {
				c.Set(UserHTTPCtxKey, echo.NewHTTPError(http.StatusForbidden, err.Error()))
				return next(c)
			}

			// Validate the token.
			user, ok := o.GetAPIToken(key, token)
			if !ok {
				c.Set(UserHTTPCtxKey, echo.NewHTTPError(http.StatusForbidden, "invalid API credentials"))
				return next(c)
			}

			// Set the user details on the handler context.
			c.Set(UserHTTPCtxKey, user)
			return next(c)
		}

		// Is it a cookie based session?
		// Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D5): order in this branch -- validate
		// (absolute cap by class) -> two-factor enforcement -> disabled user -> switch (D5) ->
		// read-only (D4) -> touch.
		sess, class, user, err := o.validateSession(c)
		if err != nil {
			c.Set(UserHTTPCtxKey, echo.NewHTTPError(http.StatusForbidden, "invalid session"))
			return next(c)
		}

		// Fork (two-factor, integrations PASSKEY-2FA-SPEC D4) -- switch ON: a cookie session whose
		// user is enforced and holds no factor (a session from before the flip, a role upgraded
		// past read, factors cleared by an admin) is ended and answered as an invalid session.
		if o.cfg.RequireTwofa && user.IsTwofaEnforced() && !user.HasTwofaFactor() {
			if err := sess.Destroy(); err != nil {
				o.log.Printf("error destroying factorless session: %v", err)
			}
			c.Set(UserHTTPCtxKey, echo.NewHTTPError(http.StatusForbidden, "invalid session"))
			return next(c)
		}

		// Fork (integrations DISABLED-USER-SESSIONS-SPEC D1): a disabled user has no session. A
		// cookie session opened before the disable (browser or the Claude connector's stored copy)
		// is ended and answered as an invalid session, before touchSession slides it.
		if user.Status == UserStatusDisabled {
			if err := sess.Destroy(); err != nil {
				o.log.Printf("error destroying disabled user's session: %v", err)
			}
			c.Set(UserHTTPCtxKey, echo.NewHTTPError(http.StatusForbidden, "invalid session"))
			return next(c)
		}

		if class == SessionConnector {
			// Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D5): a connector-class session exists
			// only while its user is a `user` with the Claude connector switch on. Otherwise it is
			// ended and answered as an invalid session; a browser session of the user is unaffected.
			if user.Type != UserTypeUser || !user.ConnectorAccess {
				if err := sess.Destroy(); err != nil {
					o.log.Printf("error destroying switched-off connector session: %v", err)
				}
				c.Set(UserHTTPCtxKey, echo.NewHTTPError(http.StatusForbidden, "invalid session"))
				return next(c)
			}

			// Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D4): a connector-class session can
			// only read. Anything but GET, HEAD or POST /api/logout is refused with 403; the session
			// is neither ended nor slid.
			if !connectorMayRequest(c) {
				c.Set(UserHTTPCtxKey, echo.NewHTTPError(http.StatusForbidden, "a Claude connector session can only read"))
				return next(c)
			}
		}

		// Fork (session expiry): sliding window + absolute cap. See sessTTL.
		o.touchSession(sess, class)

		// Set the user details on the handler context.
		c.Set(UserHTTPCtxKey, user)
		c.Set(SessionKey, sess)
		return next(c)
	}
}

// Perm is an HTTP handler middleware that checks if the authenticated user has the required permissions.
func (o *Auth) Perm(next echo.HandlerFunc, perms ...string) echo.HandlerFunc {
	return func(c echo.Context) error {
		u, ok := c.Get(UserHTTPCtxKey).(User)
		if !ok {
			c.Set(UserHTTPCtxKey, echo.NewHTTPError(http.StatusForbidden, "invalid session"))
			return next(c)
		}

		// If the current user is a Super Admin user, do no checks.
		if u.UserRole.ID == SuperAdminRoleID {
			return next(c)
		}

		// Check if the current handler's permission is in the user's permission map.
		var (
			has  = false
			perm = ""
		)
		for _, perm = range perms {
			if _, ok := u.PermissionsMap[perm]; ok {
				has = true
				break
			}
		}

		if !has {
			return echo.NewHTTPError(http.StatusForbidden, fmt.Sprintf("permission denied: %s", perm))
		}

		return next(c)
	}
}

// SaveSession creates and sets a session (post successful login/auth). Fork (integrations
// CONNECTOR-SESSION-LENGTH-SPEC D2): class is the session's class; every caller but the
// authenticator-code login step passes SessionBrowser.
func (o *Auth) SaveSession(u User, oidcToken string, class SessionClass, c echo.Context) error {
	sess, err := o.sess.NewSession(c, c)
	if err != nil {
		o.log.Printf("error creating login session: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "error creating session")
	}

	// Fork (session expiry): login_at anchors the absolute cap. created_at on the row is
	// "last touched" once the sliding window has moved it, so it cannot serve that role.
	vars := map[string]any{"user_id": u.ID, "oidc_token": oidcToken, "login_at": time.Now().Unix()}
	if class == SessionConnector {
		vars[sessKindKey] = string(SessionConnector)
	}
	if err := sess.SetMulti(vars); err != nil {
		o.log.Printf("error setting login session: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "error creating session")
	}

	// Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D3): a connector-class row's created_at is
	// its expiry anchor. A failed write leaves it at the browser idle length until its first touch
	// (it fails short, never long).
	if off := class.idleOffset(); off > 0 {
		if _, err := o.sessAnchor.Exec(sess.ID(), int(off.Seconds())); err != nil {
			o.log.Printf("error anchoring connector session: %v", err)
		}
	}

	return nil
}

// connectorMayRequest is D4's allow-list for a connector-class session: GET, HEAD, or
// POST /api/logout.
func connectorMayRequest(c echo.Context) bool {
	switch m := c.Request().Method; m {
	case http.MethodGet, http.MethodHead:
		return true
	case http.MethodPost:
		return c.Path() == "/api/logout"
	}
	return false
}

// touchSession slides the session's server-side window forward (at most once per
// sessTouchAfter) and, when it did, re-issues the cookie so the browser's expiry slides
// with it. Failures are logged and ignored: a keep-alive that did not land must never fail
// an otherwise authenticated request. Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D3): the
// class's anchor offset moves a connector-class row to NOW() + offset.
func (o *Auth) touchSession(sess *simplesessions.Session, class SessionClass) {
	res, err := o.sessTouch.Exec(sess.ID(), int(sessTouchAfter.Seconds()), int(class.idleOffset().Seconds()))
	if err != nil {
		o.log.Printf("error touching session: %v", err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return
	}

	// WriteCookie rebuilds the cookie from the manager's CookieOptions (name, Path=/,
	// HttpOnly, fresh MaxAge) and routes through the SetCookie hook. Never rebuild it from
	// the request cookie, which carries only name=value and would land with Path="".
	if err := sess.WriteCookie(sess.ID()); err != nil {
		o.log.Printf("error re-issuing session cookie: %v", err)
	}
}

// GetSessionID returns the current session ID from the echo context.
func GetSessionID(c echo.Context) string {
	sess, ok := c.Get(SessionKey).(*simplesessions.Session)
	if !ok || sess == nil {
		return ""
	}

	return sess.ID()
}

// HashAPIToken returns the SHA-256 hex digest of an API token.
func HashAPIToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// validateSession checks if the cookie session is valid (in the DB) and returns the session, its
// class and user details.
func (o *Auth) validateSession(c echo.Context) (*simplesessions.Session, SessionClass, User, error) {
	// Cookie session.
	sess, err := o.sess.Acquire(context.TODO(), c, c)
	if err != nil {
		return nil, SessionBrowser, User{}, echo.NewHTTPError(http.StatusForbidden, err.Error())
	}

	// Get the session variables.
	vars, err := sess.GetMulti("user_id", "oidc_token")
	if err != nil {
		return nil, SessionBrowser, User{}, echo.NewHTTPError(http.StatusInternalServerError, err.Error())
	}

	// Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D1): the session's class. A read that
	// errors is answered as an invalid session and the row is left alone -- it must never fall
	// back to the browser class, which would skip the connector checks (D4, D5). Absent (nil) or
	// any other value is the browser class.
	class := SessionBrowser
	kind, err := sess.Get(sessKindKey)
	if err != nil {
		o.log.Printf("error reading session class: %v", err)
		return nil, SessionBrowser, User{}, echo.NewHTTPError(http.StatusForbidden, "invalid session")
	}
	if s, ok := kind.(string); ok && s == string(SessionConnector) {
		class = SessionConnector
	}

	// Fork (session expiry): absolute cap. A session older than sessAbsoluteMax since login
	// is destroyed regardless of activity, so a leaked cookie cannot be kept alive forever.
	// A session created before login_at existed gets stamped on first sight, so it is capped
	// from here on rather than never. Read separately from the keys above — the postgres
	// store's GetMulti returns a nil map when ANY requested key is absent, which would fail
	// the user_id read for every pre-deploy session.
	loginAt := 0
	if v, err := sess.Get("login_at"); err == nil {
		loginAt, _ = o.sessStore.Int(v, nil)
	}
	if loginAt <= 0 {
		if err := sess.Set("login_at", time.Now().Unix()); err != nil {
			o.log.Printf("error stamping session login_at: %v", err)
		}
	} else if time.Since(time.Unix(int64(loginAt), 0)) > class.absoluteMax() {
		// Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D3): the cap of the session's class.
		if err := sess.Destroy(); err != nil {
			o.log.Printf("error destroying expired session: %v", err)
		}
		return nil, SessionBrowser, User{}, echo.NewHTTPError(http.StatusForbidden, "session expired")
	}

	// Validate the user ID in the session.
	userID, err := o.sessStore.Int(vars["user_id"], nil)
	if err != nil || userID < 1 {
		o.log.Printf("error fetching session user ID: %v", err)
		return nil, SessionBrowser, User{}, echo.NewHTTPError(http.StatusInternalServerError, "invalid session.")
	}

	// Fetch user details from the database.
	user, err := o.cb.GetUser(userID)
	if err != nil {
		o.log.Printf("error fetching session user: %v", err)
	}

	return sess, class, user, err
}

// GetUser retrieves and returns the User object from an authenticated
// HTTP handler request.
func GetUser(c echo.Context) User {
	return c.Get(UserHTTPCtxKey).(User)
}

// parseAuthHeader parses the Authorization header and returns the api_key and access_token.
func parseAuthHeader(h string) (string, string, error) {
	const authBasic = "Basic"
	const authToken = "token"

	var (
		pair  []string
		delim = ":"
	)

	if strings.HasPrefix(h, authToken) {
		// token api_key:access_token.
		pair = strings.SplitN(strings.Trim(h[len(authToken):], " "), delim, 2)
	} else if strings.HasPrefix(h, authBasic) {
		// HTTP BasicAuth. This is supported for backwards compatibility.
		payload, err := base64.StdEncoding.DecodeString(string(strings.Trim(h[len(authBasic):], " ")))
		if err != nil {
			return "", "", echo.NewHTTPError(http.StatusBadRequest, "invalid Base64 value in Basic Authorization header")
		}
		pair = strings.SplitN(string(payload), delim, 2)
	} else {
		return "", "", echo.NewHTTPError(http.StatusBadRequest, "unknown Authorization scheme")
	}

	if len(pair) < 2 {
		return "", "", echo.NewHTTPError(http.StatusBadRequest, "api_key:token missing")
	}

	if len(pair[0]) == 0 || len(pair[1]) == 0 {
		return "", "", echo.NewHTTPError(http.StatusBadRequest, "empty `api_key` or `token`")
	}

	return pair[0], pair[1], nil
}
