package main

// Fork (campaign review) -- integrations LIST-START-GLYPH-SPEC I1/I2 against a real database,
// through GET /api/campaigns: with the gate on, a draft/paused non-optin row carries
// review_passed, true exactly when reviewGate(id, "running") passes; every other row, and every
// row with the gate off, carries no field. Shares newLinkHarness (LISTMONK_TEST_PG opt-in).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/internal/review"
	"github.com/knadh/listmonk/models"
	"github.com/knadh/paginator"
	"github.com/labstack/echo/v4"
)

func TestCampaignsListReviewPassed(t *testing.T) {
	h := newLinkHarness(t)
	ensureReviewManager(h)
	h.app.pg = paginator.New(paginator.Opt{DefaultPerPage: 20, MaxPerPage: 50, NumPageNums: 10,
		PageParam: "page", PerPageParam: "per_page", AllowAll: true})

	var list, optinList int
	h.db.Get(&list, `INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), 'Acme', 'public', 'single', '{brand:acme,"from:Acme <hello@acme.test>"}') RETURNING id`)
	h.db.Get(&optinList, `INSERT INTO lists (uuid, name, type, optin) VALUES (gen_random_uuid(), 'Double', 'public', 'double') RETURNING id`)

	passed := newReviewCampaign(t, h, models.CampaignTypeRegular, list).ID // draft, passing review
	paused := newReviewCampaign(t, h, models.CampaignTypeRegular, list).ID // paused, no review
	optin := newReviewCampaign(t, h, models.CampaignTypeOptin, optinList).ID
	others := map[string]int{}
	for _, st := range []string{"running", "scheduled", "finished", "cancelled"} {
		id := newReviewCampaign(t, h, models.CampaignTypeRegular, list).ID
		h.db.MustExec(`UPDATE campaigns SET status = $2::campaign_status, send_at = CASE WHEN $2 = 'scheduled' THEN NOW() + INTERVAL '2 days' END WHERE id = $1`, id, st)
		others[st] = id
	}
	h.db.MustExec(`UPDATE campaigns SET status = 'paused' WHERE id = $1`, paused)

	// A passing complete review of the fetched row's current bundle hash.
	cm, err := h.app.core.GetCampaign(passed, "", "")
	if err != nil {
		t.Fatal(err)
	}
	hash := review.BundleHash(cm, core.CampaignListIDs(cm))
	insertReview(t, h, passed, hash, "complete", reviewReport(hash, passItems), 2)

	// rows is the list response keyed by id, each row as raw JSON keys (absence is visible).
	rows := func() map[int]map[string]json.RawMessage {
		t.Helper()
		code, body := baCall(t, reviewSender, "/api/campaigns?per_page=all&no_body=true", h.app.GetCampaigns)
		if code != http.StatusOK {
			t.Fatalf("GetCampaigns: %d %s", code, body)
		}
		var resp struct {
			Data struct {
				Results []map[string]json.RawMessage `json:"results"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatalf("GetCampaigns: %s: %v", body, err)
		}
		out := map[int]map[string]json.RawMessage{}
		for _, r := range resp.Data.Results {
			var id int
			json.Unmarshal(r["id"], &id)
			out[id] = r
		}
		return out
	}
	field := func(r map[string]json.RawMessage) (bool, bool) {
		raw, ok := r["review_passed"]
		if !ok {
			return false, false
		}
		var v bool
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("review_passed %s: %v", raw, err)
		}
		return v, true
	}
	// agree asserts the row's field equals the gate's verdict for a Start, and equals want.
	agree := func(name string, rs map[int]map[string]json.RawMessage, id int, want bool) {
		t.Helper()
		v, ok := field(rs[id])
		if !ok {
			t.Fatalf("%s: review_passed absent on a gated row", name)
		}
		gateOK := h.app.reviewGate(id, models.CampaignStatusRunning) == nil
		if v != gateOK {
			t.Fatalf("%s: review_passed %v disagrees with reviewGate pass=%v", name, v, gateOK)
		}
		if v != want {
			t.Fatalf("%s: review_passed %v, want %v", name, v, want)
		}
	}
	absent := func(name string, rs map[int]map[string]json.RawMessage, id int) {
		t.Helper()
		if rs[id] == nil {
			t.Fatalf("%s: campaign %d missing from the page", name, id)
		}
		if _, ok := field(rs[id]); ok {
			t.Fatalf("%s: review_passed present: %s", name, rs[id]["review_passed"])
		}
	}

	// I2: gate off -- absent on every row.
	setReviewGate(t, "")
	off := rows()
	if len(off) != 3+len(others) {
		t.Fatalf("gate off: %d rows", len(off))
	}
	for id := range off {
		absent(fmt.Sprintf("gate off, campaign %d", id), off, id)
	}

	lambda := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusAccepted) }))
	defer lambda.Close()
	setReviewGate(t, lambda.URL)

	// I1: a passing complete review of the current hash -> true; no review -> false.
	on := rows()
	agree("passed draft", on, passed, true)
	agree("paused without review", on, paused, false)

	// I2: gate on -- absent on optin and every non-draft/paused status.
	absent("optin", on, optin)
	for st, id := range others {
		absent(st, on, id)
	}

	// I1: a save that changes the bundle hash -> false.
	body := fmt.Sprintf(`{"lists": [%d], "subject": "Changed"}`, list)
	if code, msg := putCampaign(t, h, passed, body); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, msg)
	}
	agree("edited since the pass", rows(), passed, false)
}

// TestCampaignsListReviewState -- integrations CAMPAIGN-INSPECT-ROW-SPEC R1-R3 against a real
// database. R1: each of reviewGateReason's seven branches yields its code and its unchanged
// reason, and reviewGate refuses exactly when the reason is non-empty, with the same message.
// R2: with the gate on and review_state=true, every non-optin row of every status carries
// review_state (review_blockers only on blocked, = the gate's count), the grouped list's member rows
// carry the same values, and optin rows, gate-off rows and requests without the param carry
// neither. R3: review_passed keeps its draft/paused-only rule and equals review_state == passed.
// INSPECT-EDITED-START E4: the edited row alone carries review_job = its latest review's job id, on
// the ungrouped and grouped lists alike; every row that carries no review_state carries none.
func TestCampaignsListReviewState(t *testing.T) {
	h := newLinkHarness(t)
	ensureReviewManager(h)
	h.app.pg = paginator.New(paginator.Opt{DefaultPerPage: 20, MaxPerPage: 50, NumPageNums: 10,
		PageParam: "page", PerPageParam: "per_page", AllowAll: true})

	var list, optinList int
	h.db.Get(&list, `INSERT INTO lists (uuid, name, type, optin, tags) VALUES (gen_random_uuid(), 'Acme', 'public', 'single', '{brand:acme,"from:Acme <hello@acme.test>"}') RETURNING id`)
	h.db.Get(&optinList, `INSERT INTO lists (uuid, name, type, optin) VALUES (gen_random_uuid(), 'Double', 'public', 'double') RETURNING id`)

	newDraft := func() int { return newReviewCampaign(t, h, models.CampaignTypeRegular, list).ID }
	optin := newReviewCampaign(t, h, models.CampaignTypeOptin, optinList).ID
	passed, blocked, none, running, edited, failed := newDraft(), newDraft(), newDraft(), newDraft(), newDraft(), newDraft()

	insertReview(t, h, passed, currentHash(t, h, passed), "complete", reviewReport(currentHash(t, h, passed), passItems), 2)
	insertReview(t, h, blocked, currentHash(t, h, blocked), "complete", reviewReport(currentHash(t, h, blocked), failItems), 2)
	insertReview(t, h, running, currentHash(t, h, running), "running", "", 0)
	// INSPECT-EDITED-START E4: an older review first, so review_job must be the LATEST one's job.
	insertReview(t, h, edited, "1111111111111111111111111111111111111111111111111111111111111111", "complete", reviewReport("y", passItems), 10)
	insertReview(t, h, edited, "0000000000000000000000000000000000000000000000000000000000000000", "complete", reviewReport("x", passItems), 3)
	insertReview(t, h, failed, currentHash(t, h, failed), "failed", "", 1)

	lambda := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusAccepted) }))
	defer lambda.Close()
	setReviewGate(t, lambda.URL)

	// R1: the seven branches, in the D1 table's order.
	T := h.app.i18n.T
	branches := []struct {
		name, code, reason string
		id, blockers       int
	}{
		{"optin", "", "", optin, 0},
		{"passed", reviewStatePassed, "", passed, 0},
		{"blocked", reviewStateBlocked, h.app.i18n.Ts("campaigns.reviewReasonBlocked", "n", "1"), blocked, 1},
		{"none", reviewStateNone, T("campaigns.reviewReasonNotInspected"), none, 0},
		{"running", reviewStateRunning, T("campaigns.reviewReasonRunning"), running, 0},
		{"edited", reviewStateEdited, T("campaigns.reviewReasonEdited"), edited, 0},
		{"failed", reviewStateFailed, T("campaigns.reviewReasonNotInspected"), failed, 0},
	}
	for _, b := range branches {
		cm, err := h.app.core.GetCampaign(b.id, "", "")
		if err != nil {
			t.Fatal(err)
		}
		code, reason, n, err := h.app.reviewGateReason(cm)
		if err != nil {
			t.Fatalf("%s: %v", b.name, err)
		}
		if code != b.code || reason != b.reason || n != b.blockers {
			t.Fatalf("%s: got (%q, %q, %d), want (%q, %q, %d)", b.name, code, reason, n, b.code, b.reason, b.blockers)
		}
		gerr := h.app.reviewGate(b.id, models.CampaignStatusRunning)
		if b.reason == "" {
			if gerr != nil {
				t.Fatalf("%s: gate refused with no reason: %v", b.name, gerr)
			}
			continue
		}
		he, ok := gerr.(*echo.HTTPError)
		if !ok || he.Code != http.StatusBadRequest {
			t.Fatalf("%s: gate did not refuse: %v", b.name, gerr)
		}
		if want := h.app.i18n.Ts("campaigns.reviewRequired", "reason", b.reason); fmt.Sprint(he.Message) != want {
			t.Fatalf("%s: gate message %q, want %q", b.name, he.Message, want)
		}
	}

	// Every other status, each with no review (state none) -- and a finished one with a blocked review.
	others := map[string]int{}
	for _, st := range []string{"paused", "running", "scheduled", "finished", "cancelled"} {
		id := newDraft()
		h.db.MustExec(`UPDATE campaigns SET status = $2::campaign_status, send_at = CASE WHEN $2 = 'scheduled' THEN NOW() + INTERVAL '2 days' END WHERE id = $1`, id, st)
		others[st] = id
	}
	finishedBlocked := newDraft()
	insertReview(t, h, finishedBlocked, currentHash(t, h, finishedBlocked), "complete", reviewReport(currentHash(t, h, finishedBlocked), failItems), 2)
	h.db.MustExec(`UPDATE campaigns SET status = 'finished' WHERE id = $1`, finishedBlocked)

	want := map[int]string{passed: "passed", blocked: "blocked", none: "none", running: "running", edited: "edited", failed: "failed", finishedBlocked: "blocked"}
	for _, id := range others {
		want[id] = "none"
	}
	wantBlockers := map[int]int{blocked: 1, finishedBlocked: 1}

	// INSPECT-EDITED-START E4: the edited row's latest review job (core.GetLatestReview), which is
	// not the older review's.
	editedCm, err := h.app.core.GetCampaign(edited, "", "")
	if err != nil {
		t.Fatal(err)
	}
	latest, err := h.app.core.GetLatestReview(editedCm)
	if err != nil || latest.Review == nil || latest.Review.JobID == "" {
		t.Fatalf("edited latest review: %+v %v", latest.Review, err)
	}
	wantJob := latest.Review.JobID
	var olderJob string
	h.db.Get(&olderJob, `SELECT job_id FROM campaign_reviews WHERE campaign_id = $1 AND bundle_hash LIKE '1111%'`, edited)
	if olderJob == "" || olderJob == wantJob {
		t.Fatalf("older job %q vs latest %q", olderJob, wantJob)
	}

	type row = map[string]json.RawMessage
	flat := func(q string) map[int]row {
		t.Helper()
		code, body := baCall(t, reviewSender, "/api/campaigns?per_page=all&no_body=true"+q, h.app.GetCampaigns)
		if code != http.StatusOK {
			t.Fatalf("GetCampaigns%s: %d %s", q, code, body)
		}
		var resp struct {
			Data struct {
				Results []row `json:"results"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatalf("GetCampaigns: %s: %v", body, err)
		}
		out := map[int]row{}
		for _, r := range resp.Data.Results {
			var id int
			json.Unmarshal(r["id"], &id)
			out[id] = r
		}
		return out
	}
	grouped := func(q string) map[int]row {
		t.Helper()
		code, body := baCall(t, reviewSender, "/api/campaigns?grouped=true&per_page=all&no_body=true"+q, h.app.GetCampaigns)
		if code != http.StatusOK {
			t.Fatalf("grouped%s: %d %s", q, code, body)
		}
		var resp struct {
			Data struct {
				Results []struct {
					Campaigns []row `json:"campaigns"`
				} `json:"results"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatalf("grouped: %s: %v", body, err)
		}
		out := map[int]row{}
		for _, g := range resp.Data.Results {
			for _, r := range g.Campaigns {
				var id int
				json.Unmarshal(r["id"], &id)
				out[id] = r
			}
		}
		return out
	}
	str := func(r row, k string) (string, bool) {
		raw, ok := r[k]
		if !ok {
			return "", false
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatalf("%s %s: %v", k, raw, err)
		}
		return s, true
	}
	num := func(r row, k string) (int, bool) {
		raw, ok := r[k]
		if !ok {
			return 0, false
		}
		var n int
		if err := json.Unmarshal(raw, &n); err != nil {
			t.Fatalf("%s %s: %v", k, raw, err)
		}
		return n, true
	}
	noState := func(name string, rs map[int]row, id int) {
		t.Helper()
		if rs[id] == nil {
			t.Fatalf("%s: campaign %d missing", name, id)
		}
		if _, ok := rs[id]["review_state"]; ok {
			t.Fatalf("%s: review_state present on %d: %s", name, id, rs[id]["review_state"])
		}
		if _, ok := rs[id]["review_blockers"]; ok {
			t.Fatalf("%s: review_blockers present on %d", name, id)
		}
		if _, ok := rs[id]["review_job"]; ok {
			t.Fatalf("%s: review_job present on %d", name, id)
		}
	}
	// check asserts R2 and R3 over one response.
	check := func(name string, rs map[int]row) {
		t.Helper()
		noState(name+" optin", rs, optin)
		if _, ok := rs[optin]["review_passed"]; ok {
			t.Fatalf("%s: review_passed on optin", name)
		}
		for id, w := range want {
			r := rs[id]
			if r == nil {
				t.Fatalf("%s: campaign %d missing", name, id)
			}
			got, ok := str(r, "review_state")
			if !ok || got != w {
				t.Fatalf("%s: campaign %d review_state %q (present %v), want %q", name, id, got, ok, w)
			}
			n, ok := num(r, "review_blockers")
			if wb := wantBlockers[id]; wb > 0 {
				if !ok || n != wb {
					t.Fatalf("%s: campaign %d review_blockers %d (present %v), want %d", name, id, n, ok, wb)
				}
				cm, _ := h.app.core.GetCampaign(id, "", "")
				if _, _, gn, _ := h.app.reviewGateReason(cm); gn != n {
					t.Fatalf("%s: campaign %d review_blockers %d, gate count %d", name, id, n, gn)
				}
			} else if ok {
				t.Fatalf("%s: campaign %d review_blockers on a %s row", name, id, w)
			}
			// E4: review_job on the edited row only, = its latest review's job id.
			job, hasJob := str(r, "review_job")
			if id == edited {
				if !hasJob || job != wantJob {
					t.Fatalf("%s: edited review_job %q (present %v), want %q", name, job, hasJob, wantJob)
				}
			} else if hasJob {
				t.Fatalf("%s: campaign %d review_job on a %s row", name, id, w)
			}
			// R3: review_passed only on draft/paused, equal to review_state == passed.
			var status string
			json.Unmarshal(r["status"], &status)
			raw, has := r["review_passed"]
			gatedRow := status == models.CampaignStatusDraft || status == models.CampaignStatusPaused
			if has != gatedRow {
				t.Fatalf("%s: campaign %d (%s) review_passed present=%v", name, id, status, has)
			}
			if has {
				var v bool
				json.Unmarshal(raw, &v)
				if v != (got == reviewStatePassed) {
					t.Fatalf("%s: campaign %d review_passed %v vs review_state %q", name, id, v, got)
				}
			}
		}
	}

	// R2: gate on, opted in -- the ungrouped list and the grouped list's members agree.
	on := flat("&review_state=true")
	check("ungrouped", on)
	g := grouped("&review_state=true")
	check("grouped", g)
	for id := range want {
		if string(on[id]["review_state"]) != string(g[id]["review_state"]) ||
			string(on[id]["review_blockers"]) != string(g[id]["review_blockers"]) ||
			string(on[id]["review_job"]) != string(g[id]["review_job"]) {
			t.Fatalf("campaign %d: grouped member differs from the ungrouped row", id)
		}
	}

	// R2: without the param -- no row carries either field; review_passed unchanged (R3).
	for name, rs := range map[string]map[int]row{"ungrouped": flat(""), "grouped": grouped("")} {
		for id := range rs {
			noState(name+" without param", rs, id)
		}
		for id, w := range want {
			var status string
			json.Unmarshal(rs[id]["status"], &status)
			raw, has := rs[id]["review_passed"]
			if has != (status == models.CampaignStatusDraft || status == models.CampaignStatusPaused) {
				t.Fatalf("%s without param: campaign %d (%s) review_passed present=%v", name, id, status, has)
			}
			if has && string(raw) != fmt.Sprint(w == reviewStatePassed) {
				t.Fatalf("%s without param: campaign %d review_passed %s, state %s", name, id, raw, w)
			}
		}
	}

	// R2: gate off -- neither field, even opted in.
	setReviewGate(t, "")
	for name, rs := range map[string]map[int]row{"ungrouped": flat("&review_state=true"), "grouped": grouped("&review_state=true")} {
		for id := range rs {
			noState(name+" gate off", rs, id)
		}
	}
}
