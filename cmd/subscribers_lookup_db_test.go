package main

// Fork (integrations lambda/clerk-sms/RECONCILE-LOOKUP-SPEC) -- I2 (the permission through the real
// auth.Perm wrapper), I3 (exact, case-insensitive, email-only matching and the result shape) and I5
// (the named query is served by idx_subs_email), against a real database (LISTMONK_TEST_PG opt-in,
// newLinkHarness).

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/knadh/goyesql/v2"
	"github.com/knadh/listmonk/internal/auth"
)

func lookupCall(t *testing.T, h *linkHarness, u auth.User, body string) (int, string) {
	t.Helper()
	return convCall(t, u, http.MethodPost, "/api/subscribers/lookup", body, h.app.auth.Perm(h.app.LookupSubscribers, "subscribers:get_all"))
}

func seedLookupSubscribers(h *linkHarness) {
	h.db.MustExec(`INSERT INTO subscribers (uuid, email, name, status, attribs) VALUES
		(gen_random_uuid(), 'a+b@x.com', 'Plus', 'enabled', '{"shop_links": {"ruze": {"url": "https://x.test/?ref=a"}}}'),
		(gen_random_uuid(), 'axb@x.com', 'Ex', 'enabled', '{}'),
		(gen_random_uuid(), 'Mixed.Case@X.com', 'Mixed', 'disabled', '{"k": 1}'),
		(gen_random_uuid(), 'blocked@x.com', 'Blocked', 'blocklisted', '{}'),
		(gen_random_uuid(), 'other@x.com', 'named@x.com', 'enabled', '{}')`)
}

// I2 -- a user holding only subscribers:get gets 403; a subscribers:get_all user gets 200.
func TestLookupPermission(t *testing.T) {
	h := newLinkHarness(t)
	h.app.auth = &auth.Auth{}
	seedLookupSubscribers(h)
	body := `{"emails": ["a+b@x.com"]}`

	if code, resp := lookupCall(t, h, perms("scoped", auth.PermSubscribersGet), body); code != http.StatusForbidden {
		t.Fatalf("a subscribers:get-only user: %d %s, want 403", code, resp)
	}
	if code, resp := lookupCall(t, h, perms("nobody"), body); code != http.StatusForbidden {
		t.Fatalf("a user with no permission: %d %s, want 403", code, resp)
	}
	code, resp := lookupCall(t, h, perms("listmonk_clerk", auth.PermSubscribersGet, auth.PermSubscribersGetAll), body)
	if code != http.StatusOK || !strings.Contains(resp, `"a+b@x.com"`) {
		t.Fatalf("a subscribers:get_all user: %d %s, want 200 with the subscriber", code, resp)
	}
}

// I3 -- exact and case-insensitive on email only; duplicates collapse; absent addresses are
// absent; id/email/attribs only; every status.
func TestLookupMatching(t *testing.T) {
	h := newLinkHarness(t)
	h.app.auth = &auth.Auth{}
	seedLookupSubscribers(h)
	reader := perms("listmonk_clerk", auth.PermSubscribersGetAll)

	lookup := func(body string) []map[string]json.RawMessage {
		t.Helper()
		code, resp := lookupCall(t, h, reader, body)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", body, code, resp)
		}
		var out struct {
			Data struct {
				Results []map[string]json.RawMessage `json:"results"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(resp), &out); err != nil {
			t.Fatalf("%s: %v", resp, err)
		}
		if out.Data.Results == nil {
			t.Fatalf("%s: results is not an array: %s", body, resp)
		}
		return out.Data.Results
	}
	emails := func(rs []map[string]json.RawMessage) string {
		var s []string
		for _, r := range rs {
			var e string
			json.Unmarshal(r["email"], &e)
			s = append(s, e)
		}
		sort.Strings(s)
		return strings.Join(s, " ")
	}

	// Case-insensitive both ways; the stored email is returned as stored.
	rs := lookup(`{"emails": ["A+B@x.com", "mixed.case@x.COM"]}`)
	if got := emails(rs); got != "Mixed.Case@X.com a+b@x.com" {
		t.Fatalf("case-insensitive: %q", got)
	}
	// Only id, email and attribs.
	for _, r := range rs {
		keys := []string{}
		for k := range r {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if strings.Join(keys, ",") != "attribs,email,id" {
			t.Fatalf("result fields %v, want attribs,email,id", keys)
		}
	}
	for _, r := range rs {
		var e string
		json.Unmarshal(r["email"], &e)
		if e == "a+b@x.com" && !strings.Contains(string(r["attribs"]), `"https://x.test/?ref=a"`) {
			t.Fatalf("attribs not carried: %s", r["attribs"])
		}
	}

	// Not a pattern: a.b does not find axb ('.' is not a wildcard), and '+' is literal.
	if got := emails(lookup(`{"emails": ["a.b@x.com", "a%b@x.com", "a_b@x.com", ".*@x.com"]}`)); got != "" {
		t.Fatalf("a pattern matched: %q", got)
	}
	// Not by name: a subscriber whose NAME is the address is not returned.
	if got := emails(lookup(`{"emails": ["named@x.com"]}`)); got != "" {
		t.Fatalf("matched by name: %q", got)
	}
	// Duplicates collapse (one result per subscriber); absent addresses are absent.
	if got := emails(lookup(`{"emails": ["a+b@x.com", " A+B@X.COM ", "a+b@x.com", "absent@x.com"]}`)); got != "a+b@x.com" {
		t.Fatalf("duplicates/absent: %q", got)
	}
	// Every status is returned.
	if got := emails(lookup(`{"emails": ["blocked@x.com", "mixed.case@x.com", "axb@x.com"]}`)); got != "Mixed.Case@X.com axb@x.com blocked@x.com" {
		t.Fatalf("statuses: %q", got)
	}
	// Nothing to read: an empty array of results, never null.
	if got := lookup(`{"emails": ["  "]}`); len(got) != 0 {
		t.Fatalf("empty-after-trim: %v", got)
	}
	// A refused body is a 400 through the handler.
	if code, resp := lookupCall(t, h, reader, `{"emails": []}`); code != http.StatusBadRequest {
		t.Fatalf("empty array: %d %s, want 400", code, resp)
	}
}

// I5 -- the named query is served by idx_subs_email.
func TestLookupUsesEmailIndex(t *testing.T) {
	h := newLinkHarness(t)
	b, err := os.ReadFile(filepath.Join("..", "queries", "subscribers.sql"))
	if err != nil {
		t.Fatal(err)
	}
	qs, err := goyesql.ParseBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	q, ok := qs["lookup-subscribers-by-email"]
	if !ok {
		t.Fatal("queries/subscribers.sql has no lookup-subscribers-by-email")
	}
	text := strings.TrimSuffix(strings.TrimSpace(q.Query), ";")

	tx, err := h.db.Beginx()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	tx.MustExec(`SET LOCAL enable_seqscan = off`)
	var lines []string
	if err := tx.Select(&lines, `EXPLAIN `+text, `{a@x.com,b@x.com}`); err != nil {
		t.Fatal(err)
	}
	plan := strings.Join(lines, "\n")
	if !strings.Contains(plan, "idx_subs_email") {
		t.Fatalf("the lookup's plan does not use idx_subs_email:\n%s", plan)
	}
}
