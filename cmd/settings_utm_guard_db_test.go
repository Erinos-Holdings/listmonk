package main

// Fork (integrations UTM-SETTINGS-GUARD-SPEC I2 to I5) -- the UTM guard on both settings save
// routes, against a real database through the real router (suFixture / twofaHarness, built by
// initHTTPHandlers, stepup_admin_db_test.go). A stamped Super Admin session makes every save, so
// the step-up gate is passed and the answer is the guard's. LISTMONK_TEST_PG opt-in; each test
// installs schema.sql into its own fresh database, and a successful save's reload signal lands in
// the harness's buffered chReload, which nothing reads.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

// utmGuardFixture is a stamped Super Admin session on a fresh database.
func utmGuardFixture(t *testing.T) (*suFixture, *twofaClient) {
	t.Helper()
	f := newSUFixture(t)
	cl := f.h.sessionClient(f.boss)
	if rec := cl.stepUpPassword(); rec.Code != http.StatusOK {
		t.Fatalf("step-up: %d %s", rec.Code, rec.Body.String())
	}
	return f, cl
}

// settingsState is every settings row, as one string.
func (f *suFixture) settingsState() string {
	var s string
	f.h.db.Get(&s, `SELECT string_agg(key || '=' || value::TEXT, '|' ORDER BY key) FROM settings`)
	return s
}

// storedSettings is the blob GET /api/settings returned, as a key -> raw value map.
func storedSettings(t *testing.T, cl *twofaClient) map[string]json.RawMessage {
	t.Helper()
	rec := cl.do(http.MethodGet, "/api/settings", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings: %d %s", rec.Code, rec.Body.String())
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(dataOf(t, rec), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// withUTMParams returns the blob with app.utm_params replaced by mut applied to the stored params
// (mut returning nil removes the key from the blob).
func withUTMParams(t *testing.T, blob map[string]json.RawMessage, mut func(map[string]string) map[string]string) map[string]json.RawMessage {
	t.Helper()
	var p map[string]string
	if err := json.Unmarshal(blob["app.utm_params"], &p); err != nil {
		t.Fatalf("stored app.utm_params: %v (%s)", err, blob["app.utm_params"])
	}
	out := make(map[string]json.RawMessage, len(blob))
	for k, v := range blob {
		out[k] = v
	}
	p = mut(p)
	if p == nil {
		delete(out, "app.utm_params")
		return out
	}
	b, _ := json.Marshal(p)
	out["app.utm_params"] = b
	return out
}

func errMessage(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("no message in %d %s", rec.Code, rec.Body.String())
	}
	return out.Message
}

// expectRefused checks a 400 naming the key and the pinned value, an unchanged settings table and
// no reload signal.
func expectRefused(t *testing.T, f *suFixture, rec *httptest.ResponseRecorder, before, key, want string) {
	t.Helper()
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d %s", rec.Code, rec.Body.String())
	}
	msg := errMessage(t, rec)
	if !strings.Contains(msg, `"`+key+`"`) || !strings.Contains(msg, `"`+want+`"`) || !strings.Contains(msg, "Nothing was saved") {
		t.Errorf("message does not name %s = %q: %s", key, want, msg)
	}
	if after := f.settingsState(); after != before {
		t.Errorf("a refused save changed the settings table:\nbefore %s\nafter  %s", before, after)
	}
	if f.reloaded(700 * time.Millisecond) {
		t.Error("a refused save signalled a reload")
	}
}

// I2 -- a full save breaking any one pinned value is refused and writes nothing.
func TestUTMGuardFullSaveRefused(t *testing.T) {
	f, cl := utmGuardFixture(t)
	blob := storedSettings(t, cl)

	cases := []struct {
		name      string
		body      map[string]json.RawMessage
		key, want string
	}{
		{"utm_enable off", func() map[string]json.RawMessage {
			b := withUTMParams(t, blob, func(p map[string]string) map[string]string { return p })
			b["app.utm_enable"] = json.RawMessage("false")
			return b
		}(), "app.utm_enable", "true"},
		{"utm_source changed", withUTMParams(t, blob, func(p map[string]string) map[string]string { p["utm_source"] = "newsletter"; return p }),
			"app.utm_params.utm_source", "listmonk"},
		{"utm_medium changed", withUTMParams(t, blob, func(p map[string]string) map[string]string { p["utm_medium"] = "e-mail"; return p }),
			"app.utm_params.utm_medium", "email"},
		{"utm_content changed", withUTMParams(t, blob, func(p map[string]string) map[string]string { p["utm_content"] = "{{.Campaign.ID}}"; return p }),
			"app.utm_params.utm_content", "{{ .Campaign.ID }}"},
		{"utm_content removed", withUTMParams(t, blob, func(p map[string]string) map[string]string { delete(p, "utm_content"); return p }),
			"app.utm_params.utm_content", "{{ .Campaign.ID }}"},
		{"utm_params absent", withUTMParams(t, blob, func(map[string]string) map[string]string { return nil }),
			"app.utm_params.utm_source", "listmonk"},
	}
	f.drainReload()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := f.settingsState()
			rec := cl.json(http.MethodPut, "/api/settings", c.body)
			expectRefused(t, f, rec, before, c.key, c.want)
		})
	}
}

// I3 (and I5) -- the blob GET returned, from the schema seed, with an unrelated setting and
// utm_campaign changed, saves and both changes are stored.
func TestUTMGuardFullSaveUnrelatedPasses(t *testing.T) {
	f, cl := utmGuardFixture(t)
	blob := storedSettings(t, cl)
	if string(blob["app.check_updates"]) != "true" {
		t.Fatalf("fixture: app.check_updates is %s, want true", blob["app.check_updates"])
	}
	body := withUTMParams(t, blob, func(p map[string]string) map[string]string { p["utm_campaign"] = "spring-sale"; return p })
	body["app.check_updates"] = json.RawMessage("false")

	f.drainReload()
	rec := cl.json(http.MethodPut, "/api/settings", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("full save: %d %s", rec.Code, rec.Body.String())
	}
	if v := f.setting("app.check_updates"); v != "false" {
		t.Errorf("app.check_updates stored %s, want false", v)
	}
	var camp string
	f.h.db.Get(&camp, `SELECT value->>'utm_campaign' FROM settings WHERE key = 'app.utm_params'`)
	if camp != "spring-sale" {
		t.Errorf("utm_campaign stored %q, want spring-sale", camp)
	}
	// The pinned values are untouched.
	var p map[string]string
	if err := json.Unmarshal([]byte(f.setting("app.utm_params")), &p); err != nil {
		t.Fatal(err)
	}
	if _, _, bad := utmGuardViolation(f.setting("app.utm_enable") == "true", p); bad {
		t.Errorf("stored UTM settings break the guard after a passing save: %v", p)
	}
}

// I4 -- the per-key route.
func TestUTMGuardByKey(t *testing.T) {
	f, cl := utmGuardFixture(t)
	put := func(key, body string) *httptest.ResponseRecorder {
		return cl.do(http.MethodPut, "/api/settings/"+key, echo.MIMEApplicationJSON, body)
	}

	refusals := []struct {
		name, key, body string
		wantKey, want   string
	}{
		{"params without utm_content", "app.utm_params", `{"utm_source":"listmonk","utm_medium":"email","utm_campaign":"{{ .Campaign.Name }}"}`,
			"app.utm_params.utm_content", "{{ .Campaign.ID }}"},
		{"params with utm_medium changed", "app.utm_params", `{"utm_source":"listmonk","utm_medium":"mail","utm_content":"{{ .Campaign.ID }}"}`,
			"app.utm_params.utm_medium", "email"},
		{"utm_enable false", "app.utm_enable", `false`, "app.utm_enable", "true"},
		{"params unparseable", "app.utm_params", `"utm_source=listmonk"`, "app.utm_params.utm_source", "listmonk"},
		{"params with a non-string value", "app.utm_params", `{"utm_source":"listmonk","utm_medium":"email","utm_content":7}`,
			"app.utm_params.utm_source", "listmonk"},
		{"utm_enable unparseable", "app.utm_enable", `"yes"`, "app.utm_enable", "true"},
	}
	f.drainReload()
	for _, c := range refusals {
		t.Run(c.name, func(t *testing.T) {
			before := f.settingsState()
			expectRefused(t, f, put(c.key, c.body), before, c.wantKey, c.want)
		})
	}

	t.Run("params with the pinned values and a new utm_campaign", func(t *testing.T) {
		rec := put("app.utm_params", `{"utm_source":"listmonk","utm_medium":"email","utm_content":"{{ .Campaign.ID }}","utm_campaign":"by-key"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		var camp string
		f.h.db.Get(&camp, `SELECT value->>'utm_campaign' FROM settings WHERE key = 'app.utm_params'`)
		if camp != "by-key" {
			t.Errorf("utm_campaign stored %q, want by-key", camp)
		}
	})
	t.Run("utm_enable true", func(t *testing.T) {
		if rec := put("app.utm_enable", `true`); rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("unrelated key", func(t *testing.T) {
		if rec := put("app.check_updates", `false`); rec.Code != http.StatusOK || f.setting("app.check_updates") != "false" {
			t.Fatalf("%d %s, stored %s", rec.Code, rec.Body.String(), f.setting("app.check_updates"))
		}
	})
}
