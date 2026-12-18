package auth

// Fork (Claude connector session class) -- integrations
// lambda/claude-connector/CONNECTOR-SESSION-LENGTH-SPEC I5b: a session-class read that errors is
// answered as an invalid session and the row is left in place (never a fall-back to the browser
// class, which would skip D4 and D5). The session manager's store is an interface (UseStore), so a
// double stands in for the postgres store; no database is needed.

import (
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/zerodha/simplesessions/stores/postgres/v3"
	"github.com/zerodha/simplesessions/v3"
)

// kindFailStore is a session store holding one live row whose "kind" read fails.
type kindFailStore struct {
	vals      map[string]any
	destroyed bool
	written   bool
}

var errKindRead = errors.New("kind read failed")

func (s *kindFailStore) Create(string) error { return nil }
func (s *kindFailStore) Get(_, key string) (any, error) {
	if key == sessKindKey {
		return nil, errKindRead
	}
	return s.vals[key], nil
}
func (s *kindFailStore) GetMulti(_ string, keys ...string) (map[string]any, error) {
	out := map[string]any{}
	for _, k := range keys {
		out[k] = s.vals[k]
	}
	return out, nil
}
func (s *kindFailStore) GetAll(string) (map[string]any, error) { return s.vals, nil }
func (s *kindFailStore) Set(string, string, any) error         { s.written = true; return nil }
func (s *kindFailStore) SetMulti(string, map[string]any) error { s.written = true; return nil }
func (s *kindFailStore) Delete(string, ...string) error        { s.written = true; return nil }
func (s *kindFailStore) Clear(string) error                    { s.written = true; return nil }
func (s *kindFailStore) Destroy(string) error                  { s.destroyed = true; return nil }

// The typed helpers delegate to the postgres store's, which never touch the database.
var pgHelpers = &postgres.Store{}

func (s *kindFailStore) Int(v any, err error) (int, error)         { return pgHelpers.Int(v, err) }
func (s *kindFailStore) Int64(v any, err error) (int64, error)     { return pgHelpers.Int64(v, err) }
func (s *kindFailStore) UInt64(v any, err error) (uint64, error)   { return pgHelpers.UInt64(v, err) }
func (s *kindFailStore) Float64(v any, err error) (float64, error) { return pgHelpers.Float64(v, err) }
func (s *kindFailStore) String(v any, err error) (string, error)   { return pgHelpers.String(v, err) }
func (s *kindFailStore) Bytes(v any, err error) ([]byte, error)    { return pgHelpers.Bytes(v, err) }
func (s *kindFailStore) Bool(v any, err error) (bool, error)       { return pgHelpers.Bool(v, err) }

func TestSessionKindReadErrorIsRefused(t *testing.T) {
	st := &kindFailStore{vals: map[string]any{"user_id": float64(7), "oidc_token": "", "login_at": float64(time.Now().Unix())}}
	userFetched := false

	mgr := simplesessions.New(simplesessions.Options{Cookie: simplesessions.CookieOptions{IsHTTPOnly: true, MaxAge: sessTTL}})
	mgr.UseStore(st)
	mgr.SetCookieHooks(
		func(name string, r any) (*http.Cookie, error) { return r.(echo.Context).Cookie(name) },
		func(ck *http.Cookie, w any) error { w.(echo.Context).SetCookie(ck); return nil },
	)
	a := &Auth{
		sess:      mgr,
		sessStore: pgHelpers,
		log:       log.New(io.Discard, "", 0),
		// Reaching the user load means the class read was treated as the browser class; the load
		// fails so a broken build reports that, not a nil-statement panic in touchSession.
		cb: &Callbacks{GetUser: func(int) (User, error) {
			userFetched = true
			return User{}, errors.New("user load reached")
		}},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/profile", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: "kind-fails"})
	c := echo.New().NewContext(req, httptest.NewRecorder())

	reached := false
	if err := a.Middleware(func(c echo.Context) error { reached = true; return nil })(c); err != nil {
		t.Fatalf("middleware: %v", err)
	}
	if !reached {
		t.Fatal("the middleware did not hand on to the next handler")
	}
	he, ok := c.Get(UserHTTPCtxKey).(*echo.HTTPError)
	if !ok {
		t.Fatalf("a failed kind read was accepted: context user %#v", c.Get(UserHTTPCtxKey))
	}
	if he.Code != http.StatusForbidden || !strings.Contains(he.Message.(string), "invalid session") {
		t.Fatalf("want 403 invalid session, got %d %v", he.Code, he.Message)
	}
	if st.destroyed {
		t.Fatal("a failed kind read destroyed the row")
	}
	if userFetched {
		t.Fatal("a failed kind read went on to load the user (fell through to the browser class)")
	}
	if c.Get(SessionKey) != nil {
		t.Fatal("a failed kind read set the session on the context")
	}
}
