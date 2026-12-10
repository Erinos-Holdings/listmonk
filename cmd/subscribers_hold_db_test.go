package main

// Fork (holds) -- integrations SUNSET-SPEC I1, I2, I3, I4 and the DB half of I8, against a real
// database. Shares newLinkHarness (LISTMONK_TEST_PG opt-in; see link_redirect_db_test.go), whose
// schema.sql carries the v6.2.10 trigger and functions.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/goyesql/v2"
	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

type holdRow struct {
	Status      string          `db:"status"`
	Meta        json.RawMessage `db:"meta"`
	UpdatedAt   time.Time       `db:"updated_at"`
	ConfirmedAt *time.Time      `db:"confirmed_at"`
}

func (r holdRow) meta(t *testing.T) map[string]any {
	t.Helper()
	m := map[string]any{}
	if err := json.Unmarshal(r.Meta, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

type holdFixture struct {
	*linkHarness
	brandUUID string
	brandID   int
}

func newHoldFixture(t *testing.T) *holdFixture {
	h := newLinkHarness(t)
	f := &holdFixture{linkHarness: h}
	if err := h.db.QueryRow(`INSERT INTO lists (uuid, name, type, optin) VALUES (gen_random_uuid(), 'Brand', 'private', 'single') RETURNING id, uuid`).Scan(&f.brandID, &f.brandUUID); err != nil {
		t.Fatal(err)
	}
	return f
}

// sub creates a subscriber with a row on list at status, its updated_at pushed back an hour so
// every later bump is observable.
func (f *holdFixture) sub(email string, list int, status string) (int, string) {
	var (
		id int
		uu string
	)
	if err := f.db.QueryRow(`INSERT INTO subscribers (uuid, email, name) VALUES (gen_random_uuid(), $1, $1) RETURNING id, uuid`, email).Scan(&id, &uu); err != nil {
		f.t.Fatal(err)
	}
	f.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status) VALUES ($1, $2, $3)`, id, list, status)
	f.age(id, list)
	return id, uu
}

func (f *holdFixture) age(id, list int) {
	f.db.MustExec(`UPDATE subscriber_lists SET updated_at = NOW() - INTERVAL '1 hour' WHERE subscriber_id=$1 AND list_id=$2`, id, list)
}

func (f *holdFixture) row(id, list int) holdRow {
	var r holdRow
	if err := f.db.Get(&r, `SELECT status, meta, updated_at, confirmed_at FROM subscriber_lists WHERE subscriber_id=$1 AND list_id=$2`, id, list); err != nil {
		f.t.Fatalf("row %d/%d: %v", id, list, err)
	}
	return r
}

func (f *holdFixture) rows(list int) int {
	var n int
	f.db.Get(&n, `SELECT COUNT(*) FROM subscriber_lists WHERE list_id=$1`, list)
	return n
}

func (f *holdFixture) hold(ids []int, rule string, bound *time.Time, relabel bool) models.HoldResult {
	f.t.Helper()
	out, err := f.app.core.HoldSubscriptions(ids, f.brandID, map[string]any{
		"reason": "never-engaged", "source": "test", "rule": rule,
	}, bound, relabel)
	if err != nil {
		f.t.Fatalf("HoldSubscriptions: %v", err)
	}
	return out
}

// finalize stamps meta.hold.final_at on a held row the way the sunset Lambda's archive phase does
// (sunset v2, SUNSET-V2-SPEC D5): a same-rule hold call, merged into the stored hold.
func (f *holdFixture) finalize(id int, rule string) {
	f.t.Helper()
	res, err := f.app.core.HoldSubscriptions([]int{id}, f.brandID, map[string]any{
		"reason": "never-engaged", "source": "test", "rule": rule, "final_at": "2027-10-12T15:00:00Z",
	}, nil, false)
	if err != nil || res.Held != 1 {
		f.t.Fatalf("finalize %d: %+v %v", id, res, err)
	}
}

func skipWhy(res models.HoldResult, id int) string {
	for _, s := range res.Skipped {
		if s.ID == id {
			return s.Why
		}
	}
	return ""
}

// manage calls ManageSubscriberLists as a user holding every list permission, so the handler's
// own validation and response shape are what is exercised.
func (f *holdFixture) manage(body string) (int, string) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodPut, "/api/subscribers/lists", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.Set(auth.UserHTTPCtxKey, auth.User{PermissionsMap: map[string]struct{}{
		auth.PermListGetAll: {}, auth.PermListManageAll: {},
	}})
	if err := f.app.ManageSubscriberLists(c); err != nil {
		if he, ok := err.(*echo.HTTPError); ok {
			return he.Code, strings.TrimSpace(func() string { b, _ := json.Marshal(he.Message); return string(b) }())
		}
		f.t.Fatalf("ManageSubscriberLists: %v", err)
	}
	return rec.Code, rec.Body.String()
}

// TestHold_FlipsConfirmedNeverInserts -- I1. The default mode turns a confirmed and an
// unconfirmed row into a hold (unsubscribed + meta.hold, updated_at bumped, at stamped), never
// inserts a row for an id that is not on the list, and reports that id. The handler validates
// reason/source, rejects more than one list, and answers {held, skipped}.
func TestHold_FlipsConfirmedNeverInserts(t *testing.T) {
	f := newHoldFixture(t)
	conf, _ := f.sub("c@x", f.brandID, "confirmed")
	unconf, _ := f.sub("u@x", f.brandID, "unconfirmed")
	var stranger int
	f.db.Get(&stranger, `INSERT INTO subscribers (uuid, email, name) VALUES (gen_random_uuid(), 's@x', 's') RETURNING id`)
	before := f.row(conf, f.brandID).UpdatedAt
	nRows := f.rows(f.brandID)

	code, body := f.manage(`{"action":"hold","ids":[` + itoa(conf) + `,` + itoa(unconf) + `,` + itoa(stranger) + `],"target_list_ids":[` + itoa(f.brandID) + `],"hold":{"reason":"never-engaged","source":"test","rule":"r1","at":"1999-01-01T00:00:00Z"}}`)
	if code != http.StatusOK {
		t.Fatalf("hold: %d %s", code, body)
	}
	var resp struct {
		Data models.HoldResult `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.Held != 2 || len(resp.Data.Skipped) != 1 || resp.Data.Skipped[0].ID != stranger || resp.Data.Skipped[0].Why != "not_on_list" {
		t.Fatalf("response: %s", body)
	}
	if f.rows(f.brandID) != nRows {
		t.Fatal("hold inserted a row")
	}

	for _, id := range []int{conf, unconf} {
		r := f.row(id, f.brandID)
		hold, _ := r.meta(t)["hold"].(map[string]any)
		if r.Status != "unsubscribed" || hold == nil || hold["reason"] != "never-engaged" || hold["source"] != "test" || hold["rule"] != "r1" {
			t.Fatalf("row %d: status %s meta %s", id, r.Status, r.Meta)
		}
		if at, _ := hold["at"].(string); at == "" || strings.HasPrefix(at, "1999") {
			t.Fatalf("row %d: at not server-stamped: %v", id, hold["at"])
		}
		if !r.UpdatedAt.After(before) {
			t.Fatalf("row %d: updated_at not bumped", id)
		}
	}

	// A hold on the D2 definition counts as held.
	var held int
	f.db.Get(&held, `SELECT COUNT(*) FROM subscriber_lists sl JOIN subscribers s ON s.id = sl.subscriber_id
		WHERE sl.list_id=$1 AND sl.status='unsubscribed' AND sl.meta ? 'hold' AND s.status <> 'blocklisted'`, f.brandID)
	if held != 2 {
		t.Fatalf("held by definition = %d, want 2", held)
	}

	// Validation.
	for name, b := range map[string]string{
		"no reason":  `{"action":"hold","ids":[1],"target_list_ids":[` + itoa(f.brandID) + `],"hold":{"source":"test"}}`,
		"bad reason": `{"action":"hold","ids":[1],"target_list_ids":[` + itoa(f.brandID) + `],"hold":{"reason":"bored","source":"test"}}`,
		"no source":  `{"action":"hold","ids":[1],"target_list_ids":[` + itoa(f.brandID) + `],"hold":{"reason":"manual"}}`,
		"two lists":  `{"action":"hold","ids":[1],"target_list_ids":[` + itoa(f.brandID) + `,999],"hold":{"reason":"manual","source":"test"}}`,
		"bad bound":  `{"action":"hold","ids":[1],"target_list_ids":[` + itoa(f.brandID) + `],"hold":{"reason":"manual","source":"test"},"if_updated_before":"yesterday"}`,
	} {
		if code, body := f.manage(b); code != http.StatusBadRequest {
			t.Fatalf("%s: want 400, got %d %s", name, code, body)
		}
	}
}

// TestHold_NeverRelabelsOptOut_IdempotentSameRule -- I2 (default mode). A plain unsubscribed row
// is a real opt-out and is never stamped; a re-run under the same rule is a no-op; a changed
// rule re-stamps without touching updated_at or releasing the hold.
func TestHold_NeverRelabelsOptOut_IdempotentSameRule(t *testing.T) {
	f := newHoldFixture(t)
	optOut, _ := f.sub("o@x", f.brandID, "unsubscribed")
	conf, _ := f.sub("c@x", f.brandID, "confirmed")

	res := f.hold([]int{optOut, conf}, "r1", nil, false)
	if res.Held != 1 || skipWhy(res, optOut) != "opt_out" {
		t.Fatalf("first run: %+v", res)
	}
	if r := f.row(optOut, f.brandID); r.meta(t)["hold"] != nil {
		t.Fatalf("opt-out stamped: %s", r.Meta)
	}

	f.age(conf, f.brandID)
	first := f.row(conf, f.brandID)
	res = f.hold([]int{conf}, "r1", nil, false)
	if res.Held != 0 || skipWhy(res, conf) != "already_held" {
		t.Fatalf("same-rule re-run: %+v", res)
	}
	if again := f.row(conf, f.brandID); !again.UpdatedAt.Equal(first.UpdatedAt) || string(again.Meta) != string(first.Meta) {
		t.Fatalf("same-rule re-run changed the row: %s -> %s", first.Meta, again.Meta)
	}

	res = f.hold([]int{conf}, "r2", nil, false)
	if res.Held != 1 {
		t.Fatalf("changed rule: %+v", res)
	}
	r := f.row(conf, f.brandID)
	m := r.meta(t)
	if hold, _ := m["hold"].(map[string]any); hold == nil || hold["rule"] != "r2" || m["hold_released"] != nil {
		t.Fatalf("re-stamp: %s", r.Meta)
	}
	if !r.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatal("re-stamp bumped updated_at")
	}

	// Same rule, new bookkeeping (the re-permission asks counter): merged in, at and updated_at
	// kept, still held. Repeating the identical call is a no-op again.
	stampedAt := m["hold"].(map[string]any)["at"]
	book := map[string]any{"reason": "never-engaged", "source": "test", "rule": "r2", "asks": 1}
	if res, err := f.app.core.HoldSubscriptions([]int{conf}, f.brandID, book, nil, false); err != nil || res.Held != 1 {
		t.Fatalf("bookkeeping merge: %+v %v", res, err)
	}
	r = f.row(conf, f.brandID)
	hold := r.meta(t)["hold"].(map[string]any)
	if hold["asks"] != float64(1) || hold["at"] != stampedAt || hold["rule"] != "r2" || !r.UpdatedAt.Equal(first.UpdatedAt) || r.Status != "unsubscribed" {
		t.Fatalf("bookkeeping merge wrote %s", r.Meta)
	}
	if res, _ := f.app.core.HoldSubscriptions([]int{conf}, f.brandID, book, nil, false); res.Held != 0 || skipWhy(res, conf) != "already_held" {
		t.Fatalf("identical bookkeeping call: %+v", res)
	}
}

// TestHold_RelabelMode -- I2 (relabel). Stamps exactly the plain-unsubscribed rows, never changes
// status or updated_at, and skips+reports a confirmed id and an already-held id.
func TestHold_RelabelMode(t *testing.T) {
	f := newHoldFixture(t)
	plain, _ := f.sub("p@x", f.brandID, "unsubscribed")
	conf, _ := f.sub("c@x", f.brandID, "confirmed")
	held, _ := f.sub("h@x", f.brandID, "confirmed")
	f.hold([]int{held}, "old", nil, false)
	f.age(held, f.brandID)
	// An opt-out recorded after an earlier hold (hold_released to unsubscribed) is consent and is
	// never relabelled (review L2).
	rel, _ := f.sub("rel@x", f.brandID, "unsubscribed")
	f.db.MustExec(`UPDATE subscriber_lists SET meta='{"hold_released":{"at":"2026-09-01T00:00:00Z","to":"unsubscribed","hold":{"rule":"x"}}}' WHERE subscriber_id=$1 AND list_id=$2`, rel, f.brandID)
	relBefore := f.row(rel, f.brandID)

	plainBefore := f.row(plain, f.brandID)
	confBefore := f.row(conf, f.brandID)
	heldBefore := f.row(held, f.brandID)

	res := f.hold([]int{plain, conf, held, rel}, "hcn-tier-D", nil, true)
	if res.Held != 1 || skipWhy(res, conf) != "confirmed" || skipWhy(res, held) != "already_held" || skipWhy(res, rel) != "opt_out_after_hold" {
		t.Fatalf("relabel: %+v", res)
	}
	if rr := f.row(rel, f.brandID); string(rr.Meta) != string(relBefore.Meta) || !rr.UpdatedAt.Equal(relBefore.UpdatedAt) {
		t.Fatalf("released opt-out touched: %s", rr.Meta)
	}

	p := f.row(plain, f.brandID)
	if hold, _ := p.meta(t)["hold"].(map[string]any); p.Status != "unsubscribed" || hold == nil || hold["rule"] != "hcn-tier-D" {
		t.Fatalf("plain row: %s %s", p.Status, p.Meta)
	}
	if !p.UpdatedAt.Equal(plainBefore.UpdatedAt) {
		t.Fatal("relabel bumped updated_at")
	}
	if c := f.row(conf, f.brandID); c.Status != "confirmed" || c.meta(t)["hold"] != nil || !c.UpdatedAt.Equal(confBefore.UpdatedAt) {
		t.Fatalf("confirmed row touched: %s %s", c.Status, c.Meta)
	}
	if hr := f.row(held, f.brandID); string(hr.Meta) != string(heldBefore.Meta) || !hr.UpdatedAt.Equal(heldBefore.UpdatedAt) {
		t.Fatalf("held row touched: %s", hr.Meta)
	}
}

// TestHold_ConsentBoundAtomic -- I3. if_updated_before is evaluated in the writing statement: a
// row updated at or after the bound is skipped and reported, in both modes.
func TestHold_ConsentBoundAtomic(t *testing.T) {
	f := newHoldFixture(t)
	old, _ := f.sub("old@x", f.brandID, "confirmed")
	fresh, _ := f.sub("fresh@x", f.brandID, "confirmed")
	plainFresh, _ := f.sub("pf@x", f.brandID, "unsubscribed")

	bound := time.Now().Add(-30 * time.Minute)
	f.db.MustExec(`UPDATE subscriber_lists SET updated_at = $1 WHERE subscriber_id = ANY($2)`, bound, "{"+itoa(fresh)+","+itoa(plainFresh)+"}")

	res := f.hold([]int{old, fresh}, "r", &bound, false)
	if res.Held != 1 || skipWhy(res, fresh) != "updated_after_bound" {
		t.Fatalf("default mode: %+v", res)
	}
	if r := f.row(fresh, f.brandID); r.Status != "confirmed" {
		t.Fatalf("bound ignored: %s", r.Status)
	}

	res = f.hold([]int{plainFresh}, "r", &bound, true)
	if res.Held != 0 || skipWhy(res, plainFresh) != "updated_after_bound" {
		t.Fatalf("relabel mode: %+v", res)
	}
}

// TestHoldRelease_EveryStatusWriter -- I4, table-driven over the status writers that can reach a
// held row. A real status change and an explicit unsubscribe release the hold (hold_released,
// updated_at bumped); the hold action's re-stamp, the blocklist writers and upstream's
// retain-status paths (admin edit, bulk add with no status, CSV import without overwrite) do
// not; unsubscribe-by-campaign never reaches a held row; a status write with no hold present
// never writes hold_released.
func TestHoldRelease_EveryStatusWriter(t *testing.T) {
	f := newHoldFixture(t)
	co := f.app.core
	qs := parseQueries(t)
	stmt := func(name string) *sqlx.Stmt {
		st, err := f.db.Preparex(qs[name].Query)
		if err != nil {
			t.Fatalf("prepare %s: %v", name, err)
		}
		return st
	}

	var campUUID string
	var campID int
	f.db.QueryRow(`INSERT INTO campaigns (uuid, name, subject, from_email, body, messenger, template_id) VALUES (gen_random_uuid(), 'c', 's', 'f@x', 'b', 'email', (SELECT id FROM templates LIMIT 1)) RETURNING id, uuid`).Scan(&campID, &campUUID)
	f.db.MustExec(`INSERT INTO campaign_lists (campaign_id, list_id, list_name) VALUES ($1, $2, 'Brand')`, campID, f.brandID)

	const (
		released     = "released"
		releasedOut  = "released-unsubscribed"
		kept         = "kept"
		keptNotCount = "kept-not-counted"
	)
	n := 0
	cases := []struct {
		name  string
		want  string
		write func(id int, uu, email string)
	}{
		{"add confirmed (mirror, D9 b)", released, func(id int, _, _ string) {
			if err := co.AddSubscriptions([]int{id}, []int{f.brandID}, "confirmed", true); err != nil {
				t.Fatal(err)
			}
		}},
		{"confirm-subscription-optin on the brand list", released, func(_ int, uu, _ string) {
			if err := co.ConfirmOptionSubscription(uu, []string{f.brandUUID}, models.JSON{}); err != nil {
				t.Fatal(err)
			}
		}},
		{"unsubscribe-subscribers-from-lists", releasedOut, func(id int, _, _ string) {
			if err := co.UnsubscribeLists([]int{id}, []int{f.brandID}, nil); err != nil {
				t.Fatal(err)
			}
		}},
		{"unsubscribe-subscribers-from-lists-by-query", releasedOut, func(id int, _, _ string) {
			if err := co.UnsubscribeListsByQuery("", "subscribers.id = "+itoa(id), nil, []int{f.brandID}, "", models.SubscriberFilter{}); err != nil {
				t.Fatal(err)
			}
		}},
		{"hold re-stamp with a changed rule", kept, func(id int, _, _ string) {
			f.hold([]int{id}, "other-rule", nil, false)
		}},
		{"blocklist-subscribers", keptNotCount, func(id int, _, _ string) {
			if err := co.BlocklistSubscribers([]int{id}); err != nil {
				t.Fatal(err)
			}
		}},
		{"blocklist-subscribers-by-query", keptNotCount, func(id int, _, _ string) {
			if err := co.BlocklistSubscribersByQuery("", "subscribers.id = "+itoa(id), nil, "", models.SubscriberFilter{}); err != nil {
				t.Fatal(err)
			}
		}},
		{"upsert-blocklist-subscriber (import)", keptNotCount, func(_ int, _, email string) {
			if _, err := stmt("upsert-blocklist-subscriber").Exec("00000000-0000-0000-0000-000000000001", email, "n", "{}"); err != nil {
				t.Fatal(err)
			}
		}},
		{"record-bounce unsubscribe action (same-status, no meta)", kept, func(_ int, uu, email string) {
			if _, err := stmt("record-bounce").Exec(uu, email, "", "hard", "test", "{}", time.Now(), 1, "unsubscribe"); err != nil {
				t.Fatal(err)
			}
		}},
		// Fork (brand unsubscribe, integrations BRAND-UNSUBSCRIBE-SPEC D3/D10): the campaign-link
		// path is the person's OWN act (the footer link and the one-click header), so a held row
		// it lands on is a real opt-out and the hold is released to 'unsubscribed' -- the same
		// release unsubscribe-subscribers-from-lists performs. It was a guarded no-op before
		// 2026-11-09, which meant an Unsubscribe click by a held person recorded nothing.
		{"unsubscribe-by-campaign (the person's own act)", releasedOut, func(_ int, uu, _ string) {
			if _, err := co.UnsubscribeByCampaign(uu, campUUID, false); err != nil {
				t.Fatal(err)
			}
		}},
		{"admin edit form (update-subscriber-with-lists, retain)", kept, func(id int, _, email string) {
			if _, _, err := co.UpdateSubscriberWithLists(id, models.Subscriber{Email: email, Name: "renamed", Status: "enabled"},
				[]int{f.brandID}, nil, false, false, false, nil, false); err != nil {
				t.Fatal(err)
			}
		}},
		{"bulk add with no status", kept, func(id int, _, _ string) {
			if err := co.AddSubscriptions([]int{id}, []int{f.brandID}, "", false); err != nil {
				t.Fatal(err)
			}
		}},
		{"upsert-subscriber (import, no status overwrite)", kept, func(_ int, _, email string) {
			if _, err := stmt("upsert-subscriber").Exec("00000000-0000-0000-0000-000000000002", email, "n", "{}", "{"+itoa(f.brandID)+"}", "confirmed", false, false); err != nil {
				t.Fatal(err)
			}
		}},
		// Fork (sunset v2, SUNSET-V2-SPEC J4) -- the writer that releases an ordinary hold above
		// keeps a FINAL hold when the write does not carry release_final.
		{"add confirmed on a FINAL hold, no release_final", kept, func(id int, _, _ string) {
			f.finalize(id, "r1")
			if err := co.AddSubscriptions([]int{id}, []int{f.brandID}, "confirmed", true); err != nil {
				t.Fatal(err)
			}
			if r := f.row(id, f.brandID); r.meta(t)["hold"].(map[string]any)["final_at"] == nil {
				t.Fatalf("final hold lost its final_at: %s", r.Meta)
			}
		}},
	}

	for _, tc := range cases {
		n++
		email := "w" + itoa(n) + "@x"
		id, uu := f.sub(email, f.brandID, "confirmed")
		f.hold([]int{id}, "r1", nil, false)
		f.age(id, f.brandID)
		before := f.row(id, f.brandID)

		tc.write(id, uu, email)

		r := f.row(id, f.brandID)
		m := r.meta(t)
		rel, _ := m["hold_released"].(map[string]any)
		var counted int
		f.db.Get(&counted, `SELECT COUNT(*) FROM subscriber_lists sl JOIN subscribers s ON s.id = sl.subscriber_id
			WHERE sl.subscriber_id=$1 AND sl.list_id=$2 AND sl.status='unsubscribed' AND sl.meta ? 'hold' AND s.status <> 'blocklisted'`, id, f.brandID)

		switch tc.want {
		case released, releasedOut:
			to := "confirmed"
			if tc.want == releasedOut {
				to = "unsubscribed"
			}
			if m["hold"] != nil || rel == nil || rel["to"] != to || rel["hold"] == nil || rel["at"] == nil {
				t.Fatalf("%s: want released to %s, got %s %s", tc.name, to, r.Status, r.Meta)
			}
			if r.Status != to {
				t.Fatalf("%s: status %s", tc.name, r.Status)
			}
			if !r.UpdatedAt.After(before.UpdatedAt) {
				t.Fatalf("%s: updated_at not bumped on release", tc.name)
			}
		case kept:
			if m["hold"] == nil || rel != nil || r.Status != "unsubscribed" || counted != 1 {
				t.Fatalf("%s: want hold kept and counted, got %s %s (counted %d)", tc.name, r.Status, r.Meta, counted)
			}
		case keptNotCount:
			if m["hold"] == nil || rel != nil || r.Status != "unsubscribed" || counted != 0 {
				t.Fatalf("%s: want hold key kept, not counted, got %s %s (counted %d)", tc.name, r.Status, r.Meta, counted)
			}
		}
	}

	// A status write with no hold present never writes hold_released: confirm then unsubscribe
	// then re-confirm a plain row.
	id, _ := f.sub("plain@x", f.brandID, "confirmed")
	if err := co.UnsubscribeLists([]int{id}, []int{f.brandID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := co.UnsubscribeLists([]int{id}, []int{f.brandID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := co.AddSubscriptions([]int{id}, []int{f.brandID}, "confirmed", false); err != nil {
		t.Fatal(err)
	}
	if m := f.row(id, f.brandID).meta(t); len(m) != 0 {
		t.Fatalf("no-hold writes produced meta %v", m)
	}
}

// TestHoldRelease_FinalRequiresFlag -- integrations SUNSET-V2-SPEC J4 (§4.5). A hold carrying
// final_at (the 365-day archive) is released ONLY by a write carrying release_final: an unflagged
// `add confirmed` (admin bulk add, with or without backfill), a CSV import with the status
// overwrite, listmonk's public-form re-join (the insert conflict arm: update-subscriber-with-lists
// with allowResubscribe) and an unflagged lists-action add all leave the row exactly as it was --
// and the API answers OK (silent). A flagged lists-action add, with or without backfill, releases it
// to hold_released{to:'confirmed'}. A real unsubscribe still releases it to 'unsubscribed'. The
// session flag never leaks to a later unflagged write.
func TestHoldRelease_FinalRequiresFlag(t *testing.T) {
	f := newHoldFixture(t)
	co := f.app.core
	qs := parseQueries(t)
	upsert, err := f.db.Preparex(qs["upsert-subscriber"].Query)
	if err != nil {
		t.Fatal(err)
	}

	const (
		kept        = "kept"
		released    = "released"
		releasedOut = "released-unsubscribed"
	)
	addBody := func(id int, extra string) string {
		return `{"action":"add","status":"confirmed","ids":[` + itoa(id) + `],"target_list_ids":[` + itoa(f.brandID) + `]` + extra + `}`
	}
	manageOK := func(body string) {
		if code, resp := f.manage(body); code != http.StatusOK {
			t.Fatalf("lists action %s: %d %s", body, code, resp)
		}
	}
	n := 0
	cases := []struct {
		name     string
		want     string
		backfill bool
		write    func(id int, email string)
	}{
		{"admin add confirmed (no flag)", kept, false, func(id int, _ string) {
			if err := co.AddSubscriptions([]int{id}, []int{f.brandID}, "confirmed", false); err != nil {
				t.Fatal(err)
			}
		}},
		{"admin add confirmed + backfill (no flag)", kept, false, func(id int, _ string) {
			if err := co.AddSubscriptions([]int{id}, []int{f.brandID}, "confirmed", true); err != nil {
				t.Fatal(err)
			}
		}},
		{"import overwrite (upsert-subscriber, status overwrite)", kept, false, func(_ int, email string) {
			if _, err := upsert.Exec("00000000-0000-0000-0000-000000000003", email, "n", "{}", "{"+itoa(f.brandID)+"}", "confirmed", false, true); err != nil {
				t.Fatal(err)
			}
		}},
		{"public form re-join (insert conflict arm)", kept, false, func(id int, email string) {
			if _, _, err := co.UpdateSubscriberWithLists(id, models.Subscriber{Email: email, Name: "n", Status: "enabled"},
				nil, []string{f.brandUUID}, false, false, true, nil, true); err != nil {
				t.Fatal(err)
			}
		}},
		{"lists action add confirmed, no release_final (silent at the API)", kept, false, func(id int, _ string) {
			manageOK(addBody(id, ""))
		}},
		{"flagged add without backfill", released, false, func(id int, _ string) {
			manageOK(addBody(id, `,"release_final":true`))
		}},
		{"flagged add with backfill", released, true, func(id int, _ string) {
			manageOK(addBody(id, `,"backfill":true,"release_final":true`))
		}},
		{"admin add after a flagged write (SET LOCAL does not leak)", kept, false, func(id int, _ string) {
			if err := co.AddSubscriptions([]int{id}, []int{f.brandID}, "confirmed", false); err != nil {
				t.Fatal(err)
			}
		}},
		{"real unsubscribe (SET-clause release)", releasedOut, false, func(id int, _ string) {
			if err := co.UnsubscribeLists([]int{id}, []int{f.brandID}, nil); err != nil {
				t.Fatal(err)
			}
		}},
	}

	for _, tc := range cases {
		n++
		email := "final" + itoa(n) + "@x"
		id, _ := f.sub(email, f.brandID, "confirmed")
		f.hold([]int{id}, "r1", nil, false)
		f.finalize(id, "r1")
		f.age(id, f.brandID)
		before := f.row(id, f.brandID)

		tc.write(id, email)

		r := f.row(id, f.brandID)
		m := r.meta(t)
		rel, _ := m["hold_released"].(map[string]any)
		switch tc.want {
		case kept:
			if r.Status != "unsubscribed" || string(r.Meta) != string(before.Meta) || !r.UpdatedAt.Equal(before.UpdatedAt) {
				t.Fatalf("%s: want the final hold untouched, got %s %s (updated %v -> %v)", tc.name, r.Status, r.Meta, before.UpdatedAt, r.UpdatedAt)
			}
		case released, releasedOut:
			to := "confirmed"
			if tc.want == releasedOut {
				to = "unsubscribed"
			}
			if r.Status != to || m["hold"] != nil || rel == nil || rel["to"] != to {
				t.Fatalf("%s: want released to %s, got %s %s", tc.name, to, r.Status, r.Meta)
			}
			if h, _ := rel["hold"].(map[string]any); h == nil || h["final_at"] == nil {
				t.Fatalf("%s: the released record lost the final hold: %s", tc.name, r.Meta)
			}
			// backfill keeps confirmed_at as it was (no welcome); without it the transition stamps it.
			if tc.want == released && sameTime(r.ConfirmedAt, before.ConfirmedAt) != tc.backfill {
				t.Fatalf("%s: confirmed_at %v -> %v with backfill=%v", tc.name, before.ConfirmedAt, r.ConfirmedAt, tc.backfill)
			}
		}
	}

	// An ordinary (non-final) hold is released by an unflagged add exactly as before.
	id, _ := f.sub("ordinary@x", f.brandID, "confirmed")
	f.hold([]int{id}, "r1", nil, false)
	if err := co.AddSubscriptions([]int{id}, []int{f.brandID}, "confirmed", true); err != nil {
		t.Fatal(err)
	}
	if r := f.row(id, f.brandID); r.Status != "confirmed" {
		t.Fatalf("an ordinary hold must still release on an unflagged add: %s %s", r.Status, r.Meta)
	}
}

// TestSunsetV2Predicates_PassTableAllowlist -- integrations SUNSET-V2-SPEC §4.3 / D4, updated to
// SUNSET-V3-SPEC §4 / K12a and SUNSET-V4-SPEC §4 / K10. The queue predicates of lib/sunset.ts
// queuePredicates and its rulePredicate (copied verbatim for brand list $L, queues $Q1..$Q4, run
// start 2027-11-01T15:00:00Z; keep in step with that file) run through the subscriber query API:
// each passes validateQueryTables. SUNSET-V4 deleted the "ask received" and archive predicates (the
// stages and the archive run from hold.at, computed in the Lambda); the decline predicate's both
// arms span the four queues, so an Unsubscribe on the queue-4 confirmation behind an ARCHIVED brand
// row is a decline.
func TestSunsetV2Predicates_PassTableAllowlist(t *testing.T) {
	f := newHoldFixture(t)
	var q1, q2, q3, q4 int
	f.db.Get(&q1, `INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), 'Brand re-engagement 1', 'private', 'single', '{reengage:1:1}') RETURNING id`)
	f.db.Get(&q2, `INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), 'Brand re-engagement 2', 'private', 'single', '{reengage:1:2}') RETURNING id`)
	f.db.Get(&q3, `INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), 'Brand re-engagement 3', 'private', 'single', '{reengage:1:3}') RETURNING id`)
	f.db.Get(&q4, `INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), 'Brand re-engagement 4', 'private', 'single', '{reengage:1:4}') RETURNING id`)
	L, Q1, Q2, Q3, Q4 := itoa(f.brandID), itoa(q1), itoa(q2), itoa(q3), itoa(q4)
	Qs := Q1 + ", " + Q2 + ", " + Q3 + ", " + Q4

	// integrations SUNSET-NAMED-CLIENT-OPENS-SPEC D6: the seven labels the named texts carry are
	// classifyClient's constants, so a renamed constant cannot silently empty the clause.
	if want := []string{clientOutlookWindows, clientOutlookMac, clientOutlookMobile, clientThunderbird,
		clientBrowserAndroid, clientBrowserIOS, clientBrowserMac}; strings.Join(sunsetNamedLabels, ",") != strings.Join(want, ",") {
		t.Fatalf("named labels %v are not the classifyClient constants %v", sunsetNamedLabels, want)
	}

	// SUNSET-V4-SPEC §3 / K10 (2026-11-01): releases reason-scoped and final_at-excluded over the
	// four queues and the brand list, a Gmail-open release, the decline over the four queues with
	// its late arm, and the rule predicate's Gmail NOT IN (unchanged).
	cutoff := func(days string) string { return "'2027-11-01T15:00:00Z'::timestamptz - INTERVAL '" + days + " days'" }
	releasable := "b.status = 'unsubscribed' AND b.meta ? 'hold' AND b.meta->'hold'->>'reason' = 'never-engaged' AND NOT (b.meta->'hold' ? 'final_at')"
	clickRelease := "subscribers.id IN (SELECT k.subscriber_id FROM link_clicks k JOIN links l ON l.id = k.link_id " +
		"JOIN campaign_lists cl ON cl.campaign_id = k.campaign_id " +
		"JOIN subscriber_lists b ON b.subscriber_id = k.subscriber_id AND b.list_id = " + L + " " +
		"WHERE cl.list_id IN (" + Qs + ", " + L + ") AND " + releasable + " " +
		"AND k.created_at > (b.meta->'hold'->>'at')::timestamptz AND l.url NOT LIKE '%manage-preferences.curatedfor.you%')"
	viewRelease := "subscribers.id IN (SELECT v.subscriber_id FROM campaign_views v " +
		"JOIN campaign_lists cl ON cl.campaign_id = v.campaign_id " +
		"JOIN subscriber_lists b ON b.subscriber_id = v.subscriber_id AND b.list_id = " + L + " " +
		"WHERE cl.list_id IN (" + Qs + ", " + L + ") AND v.client = 'gmail-proxy' AND " + releasable + " " +
		"AND v.created_at > (b.meta->'hold'->>'at')::timestamptz)"
	// Decorrelated via the bs join alias since 2026-10-23 (integrations lib/sunset.ts, the win-back
	// scale work): a bare outer `subscribers.` reference inside the IN-subquery made Postgres
	// re-evaluate it per outer row — quadratic past ~100K subscribers.
	decline := "subscribers.id IN (SELECT b.subscriber_id FROM subscriber_lists b JOIN subscribers bs ON bs.id = b.subscriber_id WHERE b.list_id = " + L + " AND (" +
		"(b.status = 'unsubscribed' AND b.meta ? 'hold' AND EXISTS (SELECT 1 FROM subscriber_lists q " +
		"WHERE q.subscriber_id = b.subscriber_id AND q.list_id IN (" + Qs + ") " +
		"AND (q.status = 'unsubscribed' OR bs.status = 'blocklisted'))) " +
		"OR (b.meta->'hold_released'->>'to' = 'confirmed' AND EXISTS (SELECT 1 FROM subscriber_lists q " +
		"WHERE q.subscriber_id = b.subscriber_id AND q.list_id IN (" + Qs + ") " +
		"AND q.status = 'unsubscribed' AND q.updated_at > (b.meta->'hold_released'->>'at')::timestamptz))))"
	rule := "subscribers.id IN (SELECT subscriber_id FROM subscription_engagement(" + L + ") " +
		"WHERE anchor_at <= " + cutoff("180") + " AND eligible_sends >= 6 AND first_eligible_send_at >= '2026-08-31T00:00:00Z' " +
		"AND (last_click_at IS NULL OR last_click_at <= " + cutoff("180") + ")) " +
		"AND subscribers.id NOT IN (SELECT v.subscriber_id FROM campaign_views v JOIN campaign_lists cl ON cl.campaign_id = v.campaign_id " +
		"WHERE cl.list_id = " + L + " AND v.client = 'gmail-proxy' AND v.subscriber_id IS NOT NULL AND v.created_at > " + cutoff("180") + ")"

	// integrations DOC-ALIGNMENT-SPEC D2 / I7: the BRAND-mode texts of lib/sunset.ts (mode
	// "brand"), copied verbatim for the same $L and run start; the list-mode texts above stay pinned.
	brandEng := func(since string) string {
		return "brand_engagement(" + L + ", " + since + ", 'manage-preferences.curatedfor.you', 'gmail-proxy')"
	}
	brandRelease := func(col string) string {
		return "subscribers.id IN (SELECT e.subscriber_id FROM " + brandEng(cutoff("187")) + " e " +
			"JOIN subscriber_lists b ON b.subscriber_id = e.subscriber_id AND b.list_id = " + L + " " +
			"WHERE " + releasable + " AND e." + col + " > (b.meta->'hold'->>'at')::timestamptz)"
	}
	brandRule := "subscribers.id IN (SELECT subscriber_id FROM subscription_engagement(" + L + ") " +
		"WHERE anchor_at <= " + cutoff("180") + " AND eligible_sends >= 6 AND first_eligible_send_at >= '2026-08-31T00:00:00Z') " +
		"AND subscribers.id NOT IN (SELECT subscriber_id FROM " + brandEng(cutoff("180")) + " WHERE last_click_at IS NOT NULL OR last_view_at IS NOT NULL)"

	// integrations HOLD-SCOPE-SPEC D4 / I10: the COUNT-brand texts of lib/sunset.ts (count "brand",
	// both engagement modes), copied verbatim for the same $L and run start -- brand_eligible_sends
	// reads campaign_smart_skips, on the allowlist since v6.2.35.
	counted := "subscribers.id IN (SELECT e.subscriber_id FROM subscription_engagement(" + L + ") e " +
		"JOIN brand_eligible_sends(" + L + ") n ON n.subscriber_id = e.subscriber_id " +
		"WHERE e.anchor_at <= " + cutoff("180") + " AND n.eligible_sends >= 6 AND n.first_eligible_send_at >= '2026-08-31T00:00:00Z'"
	countRule := counted + " AND (e.last_click_at IS NULL OR e.last_click_at <= " + cutoff("180") + ")) " +
		"AND subscribers.id NOT IN (SELECT v.subscriber_id FROM campaign_views v JOIN campaign_lists cl ON cl.campaign_id = v.campaign_id " +
		"WHERE cl.list_id = " + L + " AND v.client = 'gmail-proxy' AND v.subscriber_id IS NOT NULL AND v.created_at > " + cutoff("180") + ")"
	countBrandRule := counted + ") " +
		"AND subscribers.id NOT IN (SELECT subscriber_id FROM " + brandEng(cutoff("180")) + " WHERE last_click_at IS NOT NULL OR last_view_at IS NOT NULL)"

	// integrations SUNSET-YAHOO-OPENS-SPEC D3/D4: with SUNSET_YAHOO_OPENS on, the Yahoo view release
	// (the Gmail text with the client swapped, both modes) and the rule with the Yahoo clause appended
	// (all four engagement x count combinations), copied verbatim for the same $L and run start.
	yahooViewRelease := strings.Replace(viewRelease, "'gmail-proxy'", "'yahoo'", 1)
	brandEngYahoo := "brand_engagement(" + L + ", " + cutoff("187") + ", 'manage-preferences.curatedfor.you', 'yahoo')"
	yahooBrandRelease := "subscribers.id IN (SELECT e.subscriber_id FROM " + brandEngYahoo + " e " +
		"JOIN subscriber_lists b ON b.subscriber_id = e.subscriber_id AND b.list_id = " + L + " " +
		"WHERE " + releasable + " AND e.last_view_at > (b.meta->'hold'->>'at')::timestamptz)"
	yahooList := " AND subscribers.id NOT IN (SELECT v.subscriber_id FROM campaign_views v JOIN campaign_lists cl ON cl.campaign_id = v.campaign_id " +
		"WHERE cl.list_id = " + L + " AND v.client = 'yahoo' AND v.subscriber_id IS NOT NULL AND v.created_at > " + cutoff("180") + ")"
	yahooBrand := " AND subscribers.id NOT IN (SELECT subscriber_id FROM brand_engagement(" + L + ", " + cutoff("180") +
		", 'manage-preferences.curatedfor.you', 'yahoo') WHERE last_view_at IS NOT NULL)"

	for name, pred := range map[string]string{
		"clickRelease": clickRelease, "viewRelease": viewRelease, "decline": decline, "rule": rule,
		"brand clickRelease": brandRelease("last_click_at"), "brand viewRelease": brandRelease("last_view_at"), "brand rule": brandRule,
		"count-brand rule": countRule, "count-brand brand rule": countBrandRule,
		"yahoo viewRelease": yahooViewRelease, "yahoo brand viewRelease": yahooBrandRelease,
		"yahoo rule": rule + yahooList, "yahoo brand rule": brandRule + yahooBrand,
		"yahoo count-brand rule": countRule + yahooList, "yahoo count-brand brand rule": countBrandRule + yahooBrand,
		// integrations SUNSET-NAMED-CLIENT-OPENS-SPEC D3/D4: with SUNSET_NAMED_CLIENT_OPENS on (Yahoo
		// on), the rule with the named clause appended (all four combinations) and the named view
		// release (both modes).
		"named rule":                   rule + yahooList + sunsetNamedRule(L, cutoff("180"), false),
		"named brand rule":             brandRule + yahooBrand + sunsetNamedRule(L, cutoff("180"), true),
		"named count-brand rule":       countRule + yahooList + sunsetNamedRule(L, cutoff("180"), false),
		"named count-brand brand rule": countBrandRule + yahooBrand + sunsetNamedRule(L, cutoff("180"), true),
		"named viewRelease":            sunsetNamedRelease(L, Qs, cutoff("187"), false),
		"named brand viewRelease":      sunsetNamedRelease(L, Qs, cutoff("187"), true),
	} {
		if _, _, err := f.app.core.QuerySubscribers("", pred, nil, "", models.SubscriberFilter{}, "", "", 0, 100); err != nil {
			t.Fatalf("%s rejected: %v", name, err)
		}
	}

	// F3: two held subscribers, one with an UNSUBSCRIBED queue-4 row (the confirmation email's
	// Unsubscribe), one with a confirmed queue-4 row — only the first is a decline.
	unsub, _ := f.sub("q4unsub@x", f.brandID, "confirmed")
	stay, _ := f.sub("q4stay@x", f.brandID, "confirmed")
	f.hold([]int{unsub, stay}, "r1", nil, false)
	f.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status) VALUES ($1, $3, 'unsubscribed'), ($2, $3, 'confirmed')`, unsub, stay, q4)
	got, _, err := f.app.core.QuerySubscribers("", decline, nil, "", models.SubscriberFilter{}, "", "", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != unsub {
		ids := []int{}
		for _, s := range got {
			ids = append(ids, s.ID)
		}
		t.Fatalf("decline on queue 4 = %v, want [%d]", ids, unsub)
	}
}

// TestRepermission_ConfirmStampsOnlyItsRow -- I8's DB half. Confirming via the opt-in link on the
// re-permission list stamps confirmed_at (and flips status) on that row only; the held brand-list
// row is untouched.
func TestRepermission_ConfirmStampsOnlyItsRow(t *testing.T) {
	f := newHoldFixture(t)
	var repID int
	var repUUID string
	f.db.QueryRow(`INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), 'Brand updates', 'private', 'double', '{repermission}') RETURNING id, uuid`).Scan(&repID, &repUUID)

	id, uu := f.sub("r@x", f.brandID, "confirmed")
	f.hold([]int{id}, "r1", nil, false)
	if err := f.app.core.AddSubscriptions([]int{id}, []int{repID}, "unconfirmed", false); err != nil {
		t.Fatal(err)
	}
	f.age(id, f.brandID)
	brandBefore := f.row(id, f.brandID)
	if r := f.row(id, repID); r.Status != "unconfirmed" || r.ConfirmedAt != nil {
		t.Fatalf("re-permission row before confirm: %+v", r)
	}

	if err := f.app.core.ConfirmOptionSubscription(uu, []string{repUUID}, models.JSON{}); err != nil {
		t.Fatal(err)
	}

	if r := f.row(id, repID); r.Status != "confirmed" || r.ConfirmedAt == nil {
		t.Fatalf("re-permission row after confirm: %s %v", r.Status, r.ConfirmedAt)
	}
	b := f.row(id, f.brandID)
	if b.Status != "unsubscribed" || !sameTime(b.ConfirmedAt, brandBefore.ConfirmedAt) || string(b.Meta) != string(brandBefore.Meta) || !b.UpdatedAt.Equal(brandBefore.UpdatedAt) {
		t.Fatalf("brand row touched by the opt-in confirm: %s %s (confirmed_at %v, updated %v vs %v)", b.Status, b.Meta, b.ConfirmedAt, b.UpdatedAt, brandBefore.UpdatedAt)
	}
}

func parseQueries(t *testing.T) goyesql.Queries {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join("..", "queries", "*.sql"))
	qs := goyesql.Queries{}
	for _, fn := range files {
		b, err := os.ReadFile(fn)
		if err != nil {
			t.Fatal(err)
		}
		mp, err := goyesql.ParseBytes(b)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range mp {
			qs[k] = v
		}
	}
	return qs
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// TestHold_NewStampDropsReleased -- a NEW hold on a row that carries a stale hold_released
// (declined or opted out after an earlier hold, then re-joined) drops the released record, so a
// row is never both held and released and the §6 report queries count it once (review L1).
func TestHold_NewStampDropsReleased(t *testing.T) {
	f := newHoldFixture(t)
	id, _ := f.sub("again@x", f.brandID, "confirmed")
	f.db.MustExec(`UPDATE subscriber_lists SET meta='{"hold_released":{"at":"2026-09-01T00:00:00Z","to":"unsubscribed","hold":{"rule":"x"}}}' WHERE subscriber_id=$1 AND list_id=$2`, id, f.brandID)
	if res := f.hold([]int{id}, "r2", nil, false); res.Held != 1 {
		t.Fatalf("hold: %+v", res)
	}
	m := f.row(id, f.brandID).meta(t)
	if m["hold"] == nil || m["hold_released"] != nil {
		t.Fatalf("stale hold_released survived a new stamp: %v", m)
	}
}

// TestHold_ByQueryRefused -- the SQL-fragment endpoint refuses action hold by name (spec D3:
// ids only), before any list permission filtering could turn it into a write.
func TestHold_ByQueryRefused(t *testing.T) {
	f := newHoldFixture(t)
	e := echo.New()
	body := `{"query":"subscribers.id = 1","action":"hold","target_list_ids":[` + itoa(f.brandID) + `],"hold":{"reason":"manual","source":"test","rule":"r"}}`
	req := httptest.NewRequest(http.MethodPut, "/api/subscribers/query/lists", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.Set(auth.UserHTTPCtxKey, auth.User{PermissionsMap: map[string]struct{}{
		auth.PermListGetAll: {}, auth.PermListManageAll: {}, auth.PermSubscribersSqlQuery: {},
	}})
	err := f.app.ManageSubscriberListsByQuery(c)
	he, ok := err.(*echo.HTTPError)
	if !ok || he.Code != http.StatusBadRequest || !strings.Contains(strings.ToLower(he.Message.(string)), "explicit ids") {
		t.Fatalf("want 400 refusing hold by query, got %v / %d %s", err, rec.Code, rec.Body.String())
	}
	var n int
	f.db.Get(&n, `SELECT COUNT(*) FROM subscriber_lists WHERE meta ? 'hold'`)
	if n != 0 {
		t.Fatalf("by-query hold wrote %d rows", n)
	}
}

// TestSunsetPredicate_PassesTableAllowlist -- the D7 rule predicate, run through the subscriber
// query API, must pass validateQueryTables: the EXPLAIN plan of subscription_engagement(list)
// names campaign_send_failures, which the allowlist has to carry (found live 2026-09-16).
func TestSunsetPredicate_PassesTableAllowlist(t *testing.T) {
	f := newHoldFixture(t)
	pred := "subscribers.id IN (SELECT subscriber_id FROM subscription_engagement(" + itoa(f.brandID) + ") " +
		"WHERE anchor_at <= NOW() - INTERVAL '120 days' AND eligible_sends >= 6 " +
		"AND first_eligible_send_at >= '2026-08-31T00:00:00Z' AND last_view_at IS NULL AND last_click_at IS NULL)"
	if _, _, err := f.app.core.QuerySubscribers("", pred, []int{f.brandID}, "", models.SubscriberFilter{}, "", "", 0, 10); err != nil {
		t.Fatalf("sunset predicate rejected: %v", err)
	}
}

// TestBrandEngagement_OneDefinition -- integrations DOC-ALIGNMENT-SPEC D2 / I7: brand_engagement
// (v6.2.34) is the ONE engagement the brand-mode hold decision and both releases read. A click or
// a Gmail-proxy view on a step, first-order or queue campaign of the brand counts; a click on the
// Manage Preferences link never does; another brand's engagement does not; a non-Gmail view does
// not; engagement before p_since does not; and anonymous (NULL-subscriber) clicks and views are
// filtered, so the hold predicate's NOT IN still selects the unengaged members.
func TestBrandEngagement_OneDefinition(t *testing.T) {
	f := newHoldFixture(t)
	L := itoa(f.brandID)
	f.db.MustExec(`UPDATE lists SET tags = '{brand:acme}' WHERE id = $1`, f.brandID)
	list := func(name, tags string) int {
		var id int
		if err := f.db.Get(&id, `INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), $1, 'private', 'single', $2) RETURNING id`, name, tags); err != nil {
			t.Fatal(err)
		}
		return id
	}
	step := list("Acme step", "{brand:acme}")
	first := list("Acme first order", "{brand:acme}")
	queue := list("Acme re-engagement 1", "{brand:acme,reengage:1:1}")
	other := list("Zeta", "{brand:zeta}")
	camp := func(listID int) int {
		var id int
		if err := f.db.Get(&id, `INSERT INTO campaigns (uuid, name, subject, from_email, body, messenger, template_id) VALUES (gen_random_uuid(), 'c', 's', 'f@x', 'b', 'email', (SELECT id FROM templates LIMIT 1)) RETURNING id`); err != nil {
			t.Fatal(err)
		}
		f.db.MustExec(`INSERT INTO campaign_lists (campaign_id, list_id, list_name) VALUES ($1, $2, 'x')`, id, listID)
		return id
	}
	cBrand, cStep, cFirst, cQueue, cOther := camp(f.brandID), camp(step), camp(first), camp(queue), camp(other)
	link := func(u string) int {
		var id int
		if err := f.db.Get(&id, `INSERT INTO links (uuid, url) VALUES (gen_random_uuid(), $1) RETURNING id`, u); err != nil {
			t.Fatal(err)
		}
		return id
	}
	mp := link("https://manage-preferences.curatedfor.you/?email=x&uuid=y")
	shop := link("https://acme.example.test/products/x")

	sMP, _ := f.sub("mp@x", f.brandID, "confirmed")
	sStep, _ := f.sub("step@x", f.brandID, "confirmed")
	sFirstView, _ := f.sub("firstview@x", f.brandID, "confirmed")
	sQueue, _ := f.sub("queue@x", f.brandID, "confirmed")
	sOther, _ := f.sub("other@x", f.brandID, "confirmed")
	sAppleView, _ := f.sub("apple@x", f.brandID, "confirmed")
	sOld, _ := f.sub("old@x", f.brandID, "confirmed")
	sNone, _ := f.sub("none@x", f.brandID, "confirmed")
	all := []int{sMP, sStep, sFirstView, sQueue, sOther, sAppleView, sOld, sNone}
	// Every member held first, so engagement inserted after is later than hold.at.
	f.hold(all, "r1", nil, false)

	click := func(c, sub, l int, at string) {
		f.db.MustExec(`INSERT INTO link_clicks (campaign_id, subscriber_id, link_id, created_at) VALUES ($1, NULLIF($2, 0), $3, `+at+`)`, c, sub, l)
	}
	view := func(c, sub int, client, at string) {
		f.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id, client, created_at) VALUES ($1, NULLIF($2, 0), $3, `+at+`)`, c, sub, client)
	}
	soon := "NOW() + INTERVAL '1 minute'"
	click(cBrand, sMP, mp, soon)                  // the Manage Preferences link: never counts
	click(cStep, sStep, shop, soon)               // a step campaign of the brand: counts
	view(cFirst, sFirstView, "gmail-proxy", soon) // a Gmail open of a first-order campaign: counts
	click(cQueue, sQueue, shop, soon)             // a queue campaign: counts
	click(cOther, sOther, shop, soon)             // another brand: never
	view(cBrand, sAppleView, "apple-mpp", soon)   // a non-Gmail view: never
	click(cStep, sOld, shop, "NOW() - INTERVAL '400 days'")
	// Anonymous (untracked) rows on the brand's campaigns: filtered, never a NULL under NOT IN.
	click(cBrand, 0, shop, soon)
	view(cBrand, 0, "gmail-proxy", soon)

	since := "NOW() - INTERVAL '187 days'"
	ids := func(q string) map[int]bool {
		var got []int
		if err := f.db.Select(&got, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		out := map[int]bool{}
		for _, id := range got {
			out[id] = true
		}
		return out
	}
	want := func(name string, got map[int]bool, ids ...int) {
		t.Helper()
		if len(got) != len(ids) {
			t.Fatalf("%s = %v, want %v", name, got, ids)
		}
		for _, id := range ids {
			if !got[id] {
				t.Fatalf("%s = %v, want %v", name, got, ids)
			}
		}
	}
	be := "brand_engagement(" + L + ", " + since + ", 'manage-preferences.curatedfor.you', 'gmail-proxy')"
	want("engaged", ids("SELECT subscriber_id FROM "+be), sStep, sFirstView, sQueue)
	var nulls int
	f.db.Get(&nulls, "SELECT COUNT(*) FROM "+be+" WHERE subscriber_id IS NULL")
	if nulls != 0 {
		t.Fatalf("brand_engagement returned %d NULL subscriber rows", nulls)
	}

	// The hold decision's half: members NOT IN the engaged set (the anonymous rows present).
	q := func(pred string) map[int]bool {
		subs, _, err := f.app.core.QuerySubscribers("", pred, nil, "", models.SubscriberFilter{}, "", "", 0, 100)
		if err != nil {
			t.Fatalf("query rejected: %v\n%s", err, pred)
		}
		out := map[int]bool{}
		for _, s := range subs {
			out[s.ID] = true
		}
		return out
	}
	unengaged := "subscribers.id IN (SELECT subscriber_id FROM subscriber_lists WHERE list_id = " + L + ") " +
		"AND subscribers.id NOT IN (SELECT subscriber_id FROM " + be + " WHERE last_click_at IS NOT NULL OR last_view_at IS NOT NULL)"
	want("hold NOT IN", q(unengaged), sMP, sOther, sAppleView, sOld, sNone)

	// The releases, as lib/sunset.ts emits them in brand mode (the same function).
	releasable := "b.status = 'unsubscribed' AND b.meta ? 'hold' AND b.meta->'hold'->>'reason' = 'never-engaged' AND NOT (b.meta->'hold' ? 'final_at')"
	release := func(col string) string {
		return "subscribers.id IN (SELECT e.subscriber_id FROM " + be + " e " +
			"JOIN subscriber_lists b ON b.subscriber_id = e.subscriber_id AND b.list_id = " + L + " " +
			"WHERE " + releasable + " AND e." + col + " > (b.meta->'hold'->>'at')::timestamptz)"
	}
	want("click release", q(release("last_click_at")), sStep, sQueue)
	want("view release", q(release("last_view_at")), sFirstView)

	// A list with NO brand tag yields its own campaigns only.
	plain := list("Plain", "{}")
	cPlain := camp(plain)
	sPlain, _ := f.sub("plain@x", plain, "confirmed")
	click(cPlain, sPlain, shop, soon)
	want("untagged list", ids("SELECT subscriber_id FROM brand_engagement("+itoa(plain)+", "+since+", 'manage-preferences.curatedfor.you', 'gmail-proxy')"), sPlain)

	// integrations SUNSET-YAHOO-OPENS-SPEC I9: the Yahoo call (p_view_client 'yahoo') keeps the brand
	// scope -- a yahoo view on another brand's campaign is not returned for this brand; one on this
	// brand's campaign is.
	sYahooOther, _ := f.sub("yahoo-other@x", f.brandID, "confirmed")
	sYahooBrand, _ := f.sub("yahoo-brand@x", f.brandID, "confirmed")
	view(cOther, sYahooOther, "yahoo", soon)
	view(cStep, sYahooBrand, "yahoo", soon)
	beYahoo := "brand_engagement(" + L + ", " + since + ", 'manage-preferences.curatedfor.you', 'yahoo')"
	want("yahoo engaged", ids("SELECT subscriber_id FROM "+beYahoo+" WHERE last_view_at IS NOT NULL"), sYahooBrand)

	// integrations SUNSET-NAMED-CLIENT-OPENS-SPEC I11: a named label keeps the brand scope too -- a
	// browser-ios view on another brand's campaign is not returned for this brand; one on this
	// brand's campaign is.
	sIOSOther, _ := f.sub("ios-other@x", f.brandID, "confirmed")
	sIOSBrand, _ := f.sub("ios-brand@x", f.brandID, "confirmed")
	view(cOther, sIOSOther, clientBrowserIOS, soon)
	view(cStep, sIOSBrand, clientBrowserIOS, soon)
	beIOS := "brand_engagement(" + L + ", " + since + ", 'manage-preferences.curatedfor.you', 'browser-ios')"
	want("browser-ios engaged", ids("SELECT subscriber_id FROM "+beIOS+" WHERE last_view_at IS NOT NULL"), sIOSBrand)
}

// integrations SUNSET-NAMED-CLIENT-OPENS-SPEC D3/D4: the seven NAMED_CLIENTS labels of
// lib/sunset.ts, literal, in its order (the allowlist test pins them to the classifyClient
// constants), and the texts it emits with them, copied verbatim (keep in step with that file).
var sunsetNamedLabels = []string{"outlook-windows", "outlook-mac", "outlook-mobile", "thunderbird", "browser-android", "browser-ios", "browser-mac"}

const sunsetMailbox = "open_observable_provider(subscribers.email)"

func sunsetNamedIn() string {
	q := make([]string, len(sunsetNamedLabels))
	for i, c := range sunsetNamedLabels {
		q[i] = "'" + c + "'"
	}
	return "(" + strings.Join(q, ", ") + ")"
}

// sunsetNamedRule is the D3 clause appended to the rule (after the Yahoo clause): brand mode one
// brand_engagement call per label, list mode the list view clause with an IN list.
func sunsetNamedRule(L, cutoff string, brand bool) string {
	if !brand {
		return " AND (" + sunsetMailbox + " IS NOT NULL OR subscribers.id NOT IN (SELECT v.subscriber_id FROM campaign_views v " +
			"JOIN campaign_lists cl ON cl.campaign_id = v.campaign_id WHERE cl.list_id = " + L + " AND v.client IN " + sunsetNamedIn() +
			" AND v.subscriber_id IS NOT NULL AND v.created_at > " + cutoff + "))"
	}
	parts := make([]string, len(sunsetNamedLabels))
	for i, c := range sunsetNamedLabels {
		parts[i] = "subscribers.id NOT IN (SELECT subscriber_id FROM brand_engagement(" + L + ", " + cutoff +
			", 'manage-preferences.curatedfor.you', '" + c + "') WHERE last_view_at IS NOT NULL)"
	}
	return " AND (" + sunsetMailbox + " IS NOT NULL OR (" + strings.Join(parts, " AND ") + "))"
}

// sunsetNamedRelease is the D4 release: a covered mailbox with a named view of the brand after
// hold.at (brand mode: the seven brand-release texts OR'd; list mode: the list view release).
func sunsetNamedRelease(L, Qs, since string, brand bool) string {
	releasable := "b.status = 'unsubscribed' AND b.meta ? 'hold' AND b.meta->'hold'->>'reason' = 'never-engaged' AND NOT (b.meta->'hold' ? 'final_at')"
	if !brand {
		return sunsetMailbox + " IS NULL AND subscribers.id IN (SELECT v.subscriber_id FROM campaign_views v " +
			"JOIN campaign_lists cl ON cl.campaign_id = v.campaign_id " +
			"JOIN subscriber_lists b ON b.subscriber_id = v.subscriber_id AND b.list_id = " + L + " " +
			"WHERE cl.list_id IN (" + Qs + ", " + L + ") AND v.client IN " + sunsetNamedIn() + " AND " + releasable + " " +
			"AND v.created_at > (b.meta->'hold'->>'at')::timestamptz)"
	}
	parts := make([]string, len(sunsetNamedLabels))
	for i, c := range sunsetNamedLabels {
		parts[i] = "subscribers.id IN (SELECT e.subscriber_id FROM brand_engagement(" + L + ", " + since +
			", 'manage-preferences.curatedfor.you', '" + c + "') e " +
			"JOIN subscriber_lists b ON b.subscriber_id = e.subscriber_id AND b.list_id = " + L + " " +
			"WHERE " + releasable + " AND e.last_view_at > (b.meta->'hold'->>'at')::timestamptz)"
	}
	return sunsetMailbox + " IS NULL AND (" + strings.Join(parts, " OR ") + ")"
}

// TestSunsetNamedClientOpens_ReleaseAndRuleOverRows -- integrations SUNSET-NAMED-CLIENT-OPENS-SPEC
// I11. Over rows, for a run instant 300 days after NOW(): the D4 brand-mode release selects a held
// covered address with a browser-ios view after hold.at, never the same view on a held @gmail.com
// or @yahoo.com address; and the D3 brand-mode rule (Yahoo on, named on) over three members past
// the thresholds does NOT return a covered address with a browser-ios view in the window, DOES
// return the same view on a @gmail.com address, and DOES return a covered address with no named view.
func TestSunsetNamedClientOpens_ReleaseAndRuleOverRows(t *testing.T) {
	f := newHoldFixture(t)
	L := itoa(f.brandID)
	var Qs []string
	for i := 1; i <= 4; i++ {
		var id int
		if err := f.db.Get(&id, `INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), $1, 'private', 'single', $2) RETURNING id`,
			"Brand re-engagement "+itoa(i), "{reengage:1:"+itoa(i)+"}"); err != nil {
			t.Fatal(err)
		}
		Qs = append(Qs, itoa(id))
	}
	// Every date is relative to NOW() (the members' anchor and hold.at are NOW()), so the test does
	// not depend on the day it runs: the run instant is NOW() + 300 days, so the rule cutoff is
	// NOW() + 120 days and the release window opens at NOW() + 113 days.
	run := "(NOW() + INTERVAL '300 days')"
	cutoff := func(days string) string { return run + " - INTERVAL '" + days + " days'" }

	// Six finished regular broadcasts of the brand list, started NOW() + 1..6 days -- after every
	// member's anchor and before the rule's cutoff, so the rule members are past the thresholds.
	camp := func(days int) int {
		var id int
		if err := f.db.Get(&id, `INSERT INTO campaigns (uuid, name, subject, from_email, body, messenger, template_id, status, started_at, max_subscriber_id)
			VALUES (gen_random_uuid(), 'c', 's', 'f@x', 'b', 'email', (SELECT id FROM templates LIMIT 1), 'finished', NOW() + make_interval(days => $1), 2147483647) RETURNING id`, days); err != nil {
			t.Fatal(err)
		}
		f.db.MustExec(`INSERT INTO campaign_lists (campaign_id, list_id, list_name) VALUES ($1, $2, 'x')`, id, f.brandID)
		return id
	}
	var cs []int
	for d := 1; d <= 6; d++ {
		cs = append(cs, camp(d))
	}
	// A view at NOW() + 200 days: after hold.at, inside the release window and the rule's window.
	view := func(sub int, client string) {
		f.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id, client, created_at) VALUES ($1, $2, $3, NOW() + INTERVAL '200 days')`, cs[5], sub, client)
	}
	q := func(name, pred string) map[int]bool {
		t.Helper()
		subs, _, err := f.app.core.QuerySubscribers("", pred, nil, "", models.SubscriberFilter{}, "", "", 0, 100)
		if err != nil {
			t.Fatalf("%s rejected: %v\n%s", name, err, pred)
		}
		out := map[int]bool{}
		for _, s := range subs {
			out[s.ID] = true
		}
		return out
	}
	want := func(name string, got map[int]bool, ids ...int) {
		t.Helper()
		if len(got) != len(ids) {
			t.Fatalf("%s = %v, want %v", name, got, ids)
		}
		for _, id := range ids {
			if !got[id] {
				t.Fatalf("%s = %v, want %v", name, got, ids)
			}
		}
	}

	// D4: held members (hold.at is now), each with a browser-ios view of the brand after it.
	hCovered, _ := f.sub("held-covered@example.test", f.brandID, "confirmed")
	hGmail, _ := f.sub("held@gmail.com", f.brandID, "confirmed")
	hYahoo, _ := f.sub("held@yahoo.com", f.brandID, "confirmed")
	f.hold([]int{hCovered, hGmail, hYahoo}, "r1", nil, false)
	for _, id := range []int{hCovered, hGmail, hYahoo} {
		view(id, clientBrowserIOS)
	}
	want("named brand release", q("named brand release", sunsetNamedRelease(L, strings.Join(Qs, ", "), cutoff("187"), true)), hCovered)

	// D3: the brand-mode rule (engagement brand, count list) with the Yahoo and named clauses.
	be := func(client string) string {
		return "brand_engagement(" + L + ", " + cutoff("180") + ", 'manage-preferences.curatedfor.you', '" + client + "')"
	}
	rule := "subscribers.id IN (SELECT subscriber_id FROM subscription_engagement(" + L + ") " +
		"WHERE anchor_at <= " + cutoff("180") + " AND eligible_sends >= 6 AND first_eligible_send_at >= '2026-08-31T00:00:00Z') " +
		"AND subscribers.id NOT IN (SELECT subscriber_id FROM " + be("gmail-proxy") + " WHERE last_click_at IS NOT NULL OR last_view_at IS NOT NULL)" +
		" AND subscribers.id NOT IN (SELECT subscriber_id FROM " + be("yahoo") + " WHERE last_view_at IS NOT NULL)" +
		sunsetNamedRule(L, cutoff("180"), true)
	rCoveredViewed, _ := f.sub("rule-covered@example.test", f.brandID, "confirmed")
	rGmailViewed, _ := f.sub("rule@gmail.com", f.brandID, "confirmed")
	rCoveredSilent, _ := f.sub("rule-silent@example.test", f.brandID, "confirmed")
	view(rCoveredViewed, clientBrowserIOS)
	view(rGmailViewed, clientBrowserIOS)
	want("named brand rule", q("named brand rule", rule), rGmailViewed, rCoveredSilent)
}
