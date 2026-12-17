package main

// Fork (campaign action log) -- integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC I1, I2, I3, I4, I5b,
// I6 and I8 against a real database. The user routes go through the real router (bpFixture,
// brands_db_test.go: initHTTPHandlers, the session middleware, pm), so the actor is the session's
// user; the group Edit goes through its handler and route permission (setFx,
// campaign_set_db_test.go). LISTMONK_TEST_PG opt-in -- a plain `go test` skips every case here.
// Fixture names are acme.test / example.test only.
//
//   I1  every user route records exactly one row per affected campaign with D2's action, the
//       stored from/to and the session's user -- including `reschedule` for a moved send time on a
//       scheduled campaign (update route and group Edit, stage-4 S1); a refused or same-status
//       request, or a save that leaves the send time, records none.
//   I2  with a test-only BEFORE INSERT trigger on campaign_actions that raises, the status route,
//       the update route's unschedule and reschedule, the group Edit (both) and both deletes error
//       and change nothing.
//   I3  a request refused by a guard (the language refusal) records nothing.
//   I4  a body naming another actor is ignored.
//   I5b a system row carries the current name and no from_status; a campaign gone gets none.
//   I6  GET /api/campaigns/:id/actions is GET /api/campaigns/:id's permission; GET
//       /api/campaign-actions is campaigns:get_all only.
//   I8  rows survive both deletes.

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/models"
)

const caBody = `hello <a href="{{ UnsubscribeURL }}">unsubscribe</a>`

// caRows is the campaign's rows in insert order, one string each:
// "<action> <from>><to> <kind>:<user_id>:<user_name>:<reason>" ("-" for NULL).
func caRows(t *testing.T, db *sqlx.DB, campID int) []string {
	t.Helper()
	var out []string
	if err := db.Select(&out, `SELECT action || ' ' || COALESCE(from_status, '-') || '>' || COALESCE(to_status, '-') || ' ' ||
		actor_kind || ':' || COALESCE(user_id::TEXT, '-') || ':' || COALESCE(user_name, '-') || ':' || COALESCE(reason, '-')
		FROM campaign_actions WHERE campaign_id = $1 ORDER BY id`, campID); err != nil {
		t.Fatal(err)
	}
	return out
}

func caCount(t *testing.T, db *sqlx.DB) int {
	t.Helper()
	var n int
	if err := db.Get(&n, `SELECT COUNT(*) FROM campaign_actions`); err != nil {
		t.Fatal(err)
	}
	return n
}

func caWant(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("%s rows\n got  %q\n want %q", what, got, want)
	}
}

// refuseActionInserts installs the I2 test-only trigger; the returned func drops it.
func refuseActionInserts(t *testing.T, db *sqlx.DB) func() {
	t.Helper()
	db.MustExec(`CREATE OR REPLACE FUNCTION campaign_actions_test_refuse() RETURNS TRIGGER AS $$
		BEGIN RAISE EXCEPTION 'campaign_actions insert refused (test)'; END; $$ LANGUAGE plpgsql`)
	db.MustExec(`CREATE TRIGGER campaign_actions_test_refuse BEFORE INSERT ON campaign_actions
		FOR EACH ROW EXECUTE FUNCTION campaign_actions_test_refuse()`)
	return func() {
		db.MustExec(`DROP TRIGGER campaign_actions_test_refuse ON campaign_actions`)
		db.MustExec(`DROP FUNCTION campaign_actions_test_refuse()`)
	}
}

func newActionFixture(t *testing.T) (f *bpFixture, list int, boss string) {
	t.Helper()
	f = newBPFixture(t)
	// The URL-configured manager: the footer guard sees a rendered unsubscribe link (no review_url,
	// so the review gate is off).
	ensureReviewManager(f.h.linkHarness)
	list = f.sqlList("Seed list", "seed")
	return f, list, fmt.Sprintf("user:%d:boss:-", f.boss)
}

func (f *bpFixture) caCampaign(name string, list int, extra map[string]any) int {
	f.h.t.Helper()
	x := map[string]any{"body": caBody, "name": name}
	for k, v := range extra {
		x[k] = v
	}
	return f.campaignOf("create "+name, f.postCampaign(list, "", x)).ID
}

func caSendAt() string { return time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339) }

// I1 (status route: start, pause, resume, cancel, schedule, unschedule, resume-to-scheduled) + I4.
func TestCampaignActionsStatusRoute(t *testing.T) {
	f, list, boss := newActionFixture(t)
	db := f.h.db

	c := f.caCampaign("Launch", list, nil)
	f.ok("start", f.putStatus(c, "running"))
	// I4 -- the body names another actor; the row names the session's user.
	f.ok("pause", f.admin.json(http.MethodPut, "/api/campaigns/"+itoa(c)+"/status", map[string]any{
		"status": "paused", "user_name": "mallory", "user_id": 999, "actor_kind": "system", "actor": "mallory"}))
	f.ok("resume", f.putStatus(c, "running"))
	f.ok("cancel", f.putStatus(c, "cancelled"))
	caWant(t, "start/pause/resume/cancel", caRows(t, db, c),
		"start draft>running "+boss, "pause running>paused "+boss,
		"resume paused>running "+boss, "cancel running>cancelled "+boss)

	// A Start on a campaign with a send time stores scheduled: the row is the STORED status.
	s := f.caCampaign("Later", list, map[string]any{"send_at": caSendAt()})
	f.ok("start with send_at", f.putStatus(s, "running"))
	if st := f.campaignStatus(s); st != "scheduled" {
		t.Fatalf("stored %s", st)
	}
	f.ok("unschedule", f.putStatus(s, "draft"))
	f.ok("schedule", f.putStatus(s, "scheduled"))
	caWant(t, "schedule/unschedule", caRows(t, db, s),
		"schedule draft>scheduled "+boss, "unschedule scheduled>draft "+boss, "schedule draft>scheduled "+boss)

	// A paused campaign with a send time resumed: stored scheduled, action resume.
	p := f.caCampaign("Paused later", list, map[string]any{"send_at": caSendAt()})
	db.MustExec(`UPDATE campaigns SET status = 'paused' WHERE id = $1`, p)
	f.ok("resume to scheduled", f.putStatus(p, "running"))
	caWant(t, "resume to scheduled", caRows(t, db, p), "resume paused>scheduled "+boss)

	// Refused transitions (core's rule) record nothing: pausing a draft, re-pausing a paused one.
	before := caCount(t, db)
	d := f.caCampaign("Draft", list, nil)
	f.wantErr("pause a draft", f.putStatus(d, "paused"), http.StatusBadRequest, "campaigns.onlyActivePause")
	f.wantErr("re-pause", f.putStatus(p, "running"), http.StatusBadRequest, "campaigns.onlyPausedDraft")
	if n := caCount(t, db); n != before {
		t.Fatalf("refused requests recorded %d row(s)", n-before)
	}

	// The read endpoint answers the same rows, newest first.
	var rows []models.CampaignAction
	if err := json.Unmarshal(f.ok("read", f.admin.json(http.MethodGet, "/api/campaigns/"+itoa(c)+"/actions", nil)), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || rows[0].Action != "cancel" || rows[3].Action != "start" || rows[0].CampaignName != "Launch" ||
		rows[0].UserName.String != "boss" || rows[0].UserID.Int != f.boss {
		t.Fatalf("GET actions: %+v", rows)
	}
}

// I1 (update route): a scheduled campaign saved with no send time is an unschedule; a save that keeps
// the status records nothing. I1 (deletes) + I8: one delete row per campaign, earlier rows kept.
func TestCampaignActionsUpdateAndDelete(t *testing.T) {
	f, list, boss := newActionFixture(t)
	db := f.h.db

	at1 := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Minute).Format(time.RFC3339)
	at2 := time.Now().Add(96 * time.Hour).UTC().Truncate(time.Minute).Format(time.RFC3339)
	s := f.caCampaign("Sched", list, map[string]any{"send_at": at1})
	f.ok("schedule", f.putStatus(s, "scheduled"))
	// A save that keeps the send time (scheduled stays scheduled) records nothing.
	f.campaignOf("save scheduled", f.putCampaign(s, list, "", map[string]any{"body": caBody, "name": "Sched", "send_at": at1}))
	// Stage-4 S1 -- a save that moves the send time of a scheduled campaign is a reschedule.
	f.campaignOf("move send_at", f.putCampaign(s, list, "", map[string]any{"body": caBody, "name": "Sched", "send_at": at2}))
	f.campaignOf("save without send_at", f.putCampaign(s, list, "", map[string]any{"body": caBody, "name": "Sched", "send_at": nil}))
	if st := f.campaignStatus(s); st != "draft" {
		t.Fatalf("stored %s", st)
	}
	// A draft save records nothing.
	f.campaignOf("save draft", f.putCampaign(s, list, "", map[string]any{"body": caBody, "name": "Sched"}))
	caWant(t, "update", caRows(t, db, s), "schedule draft>scheduled "+boss, "reschedule scheduled>scheduled "+boss,
		"unschedule scheduled>draft "+boss)

	// Single delete: the row's from_status is the deleted row's status; the earlier rows remain.
	f.ok("delete", f.admin.json(http.MethodDelete, "/api/campaigns/"+itoa(s), nil))
	if n := f.count(`SELECT COUNT(*) FROM campaigns WHERE id = $1`, s); n != 0 {
		t.Fatal("not deleted")
	}
	caWant(t, "after delete", caRows(t, db, s),
		"schedule draft>scheduled "+boss, "reschedule scheduled>scheduled "+boss, "unschedule scheduled>draft "+boss,
		"delete draft>- "+boss)
	var name string
	db.Get(&name, `SELECT campaign_name FROM campaign_actions WHERE campaign_id = $1 AND action = 'delete'`, s)
	if name != "Sched" {
		t.Fatalf("delete row name %q", name)
	}

	// Bulk delete by ids: one row each.
	a := f.caCampaign("Bulk A", list, nil)
	b := f.caCampaign("Bulk B", list, nil)
	keep := f.caCampaign("Keeper", list, nil)
	f.ok("start A", f.putStatus(a, "running"))
	f.ok("pause A", f.putStatus(a, "paused"))
	f.ok("bulk delete ids", f.admin.json(http.MethodDelete, "/api/campaigns?id="+itoa(a)+"&id="+itoa(b), nil))
	caWant(t, "bulk A", caRows(t, db, a), "start draft>running "+boss, "pause running>paused "+boss, "delete paused>- "+boss)
	caWant(t, "bulk B", caRows(t, db, b), "delete draft>- "+boss)

	// Bulk delete by query: one row per matched campaign; the unmatched campaign is untouched.
	z1 := f.caCampaign("Zephyr one", list, nil)
	z2 := f.caCampaign("Zephyr two", list, nil)
	f.ok("bulk delete query", f.admin.json(http.MethodDelete, "/api/campaigns?query=Zephyr&all=true", nil))
	caWant(t, "query z1", caRows(t, db, z1), "delete draft>- "+boss)
	caWant(t, "query z2", caRows(t, db, z2), "delete draft>- "+boss)
	if n := f.count(`SELECT COUNT(*) FROM campaigns WHERE id = $1`, keep); n != 1 {
		t.Fatal("the unmatched campaign was deleted")
	}
	caWant(t, "keeper", caRows(t, db, keep))

	// A deleted campaign's rows are still readable by full-access staff (D7) -- both endpoints.
	var rows []models.CampaignAction
	json.Unmarshal(f.ok("read deleted", f.admin.json(http.MethodGet, "/api/campaigns/"+itoa(a)+"/actions", nil)), &rows)
	if len(rows) != 3 || rows[0].Action != "delete" {
		t.Fatalf("deleted campaign's rows: %+v", rows)
	}
	var page struct {
		Results []models.CampaignAction `json:"results"`
		Total   int                     `json:"total"`
	}
	json.Unmarshal(f.ok("all rows", f.admin.json(http.MethodGet, "/api/campaign-actions?campaign_id="+itoa(a), nil)), &page)
	if page.Total != 3 || len(page.Results) != 3 || page.Results[0].Action != "delete" {
		t.Fatalf("campaign-actions?campaign_id: %+v", page)
	}
	json.Unmarshal(f.ok("all rows paged", f.admin.json(http.MethodGet, "/api/campaign-actions?per_page=2&page=1", nil)), &page)
	if page.Total != caCount(t, db) || len(page.Results) != 2 {
		t.Fatalf("campaign-actions paged: total %d, %d rows", page.Total, len(page.Results))
	}
	f.wantErr("bad campaign_id", f.admin.json(http.MethodGet, "/api/campaign-actions?campaign_id=x", nil), http.StatusBadRequest, "")
	// An id with no rows: 200 [].
	if got := string(f.ok("no rows", f.admin.json(http.MethodGet, "/api/campaigns/999999/actions", nil))); got != "[]" {
		t.Fatalf("no rows: %s", got)
	}
}

// I2 -- atomicity: with every campaign_actions insert refused, each user route errors and changes
// nothing (status route, update unschedule, single delete, bulk delete by ids and by query).
func TestCampaignActionsAtomic(t *testing.T) {
	f, list, _ := newActionFixture(t)
	db := f.h.db

	run := f.caCampaign("Running", list, nil)
	f.ok("start", f.putStatus(run, "running"))
	sched := f.caCampaign("Scheduled", list, map[string]any{"send_at": caSendAt()})
	f.ok("schedule", f.putStatus(sched, "scheduled"))
	del := f.caCampaign("Doomed", list, nil)
	bulk := f.caCampaign("Bulk", list, nil)
	q := f.caCampaign("Quasar", list, nil)
	before := caCount(t, db)

	drop := refuseActionInserts(t, db)
	for _, st := range []string{"paused", "cancelled"} {
		if rec := f.putStatus(run, st); rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s with the insert refused: %d %s", st, rec.Code, rec.Body.String())
		}
		if s := f.campaignStatus(run); s != "running" {
			t.Fatalf("%s rolled back to %s", st, s)
		}
	}
	if rec := f.putStatus(sched, "draft"); rec.Code != http.StatusInternalServerError || f.campaignStatus(sched) != "scheduled" {
		t.Fatalf("status unschedule: %d, stored %s", rec.Code, f.campaignStatus(sched))
	}
	if rec := f.putCampaign(sched, list, "", map[string]any{"body": caBody, "name": "Scheduled", "send_at": nil}); rec.Code != http.StatusInternalServerError {
		t.Fatalf("update unschedule with the insert refused: %d %s", rec.Code, rec.Body.String())
	}
	if f.campaignStatus(sched) != "scheduled" || f.count(`SELECT COUNT(*) FROM campaigns WHERE id = $1 AND send_at IS NOT NULL`, sched) != 1 {
		t.Fatal("update unschedule was not rolled back")
	}
	// Stage-4 S1 -- a refused reschedule leaves the send time as it was.
	var sendAt0 string
	db.Get(&sendAt0, `SELECT send_at::TEXT FROM campaigns WHERE id = $1`, sched)
	moved := time.Now().Add(120 * time.Hour).UTC().Truncate(time.Minute).Format(time.RFC3339)
	if rec := f.putCampaign(sched, list, "", map[string]any{"body": caBody, "name": "Scheduled", "send_at": moved}); rec.Code != http.StatusInternalServerError {
		t.Fatalf("update reschedule with the insert refused: %d %s", rec.Code, rec.Body.String())
	}
	var sendAt1 string
	db.Get(&sendAt1, `SELECT send_at::TEXT FROM campaigns WHERE id = $1`, sched)
	if sendAt1 != sendAt0 || f.campaignStatus(sched) != "scheduled" {
		t.Fatalf("update reschedule was not rolled back: %s -> %s", sendAt0, sendAt1)
	}
	if rec := f.admin.json(http.MethodDelete, "/api/campaigns/"+itoa(del), nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.admin.json(http.MethodDelete, "/api/campaigns?id="+itoa(bulk), nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("bulk delete: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.admin.json(http.MethodDelete, "/api/campaigns?query=Quasar&all=true", nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("query delete: %d %s", rec.Code, rec.Body.String())
	}
	for _, id := range []int{del, bulk, q} {
		if f.count(`SELECT COUNT(*) FROM campaigns WHERE id = $1`, id) != 1 {
			t.Fatalf("campaign %d deleted although its row was refused", id)
		}
	}
	drop()
	if n := caCount(t, db); n != before {
		t.Fatalf("rows changed under the refusal: %d -> %d", before, n)
	}
	// With the trigger gone the same request goes through.
	f.ok("pause after", f.putStatus(run, "paused"))
}

// I3 -- a request refused by an existing guard (the language refusal, before the DB write) records
// nothing, on the handler and on core.
func TestCampaignActionsGuardRefusal(t *testing.T) {
	h := newLinkHarness(t)
	var list int
	h.db.Get(&list, `INSERT INTO lists (uuid, name, type, optin) VALUES (gen_random_uuid(), 'Acme', 'public', 'single') RETURNING id`)
	id := langlessDraft(t, h, list)
	for _, st := range []string{"running", "scheduled"} {
		if code, _ := putCampaignStatus(t, h, id, st); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", st, code)
		}
		if _, err := h.app.core.UpdateCampaignStatus(id, st, testActor); err == nil {
			t.Fatalf("core %s: not refused", st)
		}
	}
	if n := caCount(t, h.db); n != 0 {
		t.Fatalf("a refused request recorded %d row(s)", n)
	}
}

// I1 (group Edit) + I2 (group Edit): clearing the send time of a set unschedules its scheduled member
// only -- one row, by the request's user -- and with the insert refused the whole write rolls back.
func TestCampaignActionsGroupEdit(t *testing.T) {
	f := newSetFx(t)
	u := setEditor
	u.ID = 77
	u.Type = auth.UserTypeUser
	sAt := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Minute).Format(time.RFC3339)

	s1 := f.add(sc{name: "Clear Sale", status: "scheduled", sendAt: sAt})
	s2 := f.add(sc{name: "Clear Sale", lang: "es", sendAt: sAt})
	// Stage-4 S1 -- the same send time again moves nothing and records nothing (whether the set
	// write answers 200 or "nothing to do").
	f.put(t, u, s1, []int{s1, s2}, false, map[string]any{"send_at": sAt})
	if n := caCount(t, f.h.db); n != 0 {
		t.Fatalf("rows after an unchanged send time: %d", n)
	}
	// A moved send time: one reschedule for the scheduled member, nothing for the draft member.
	moved := time.Now().Add(96 * time.Hour).UTC().Truncate(time.Minute).Format(time.RFC3339)
	if code, body := f.put(t, u, s1, []int{s1, s2}, false, map[string]any{"send_at": moved}); code != http.StatusOK {
		t.Fatalf("move: %d %s", code, body)
	}
	// Stage-4b R1 -- a write on the scheduled member that leaves its send time (from_email, then
	// smart_sending) is answered 200 and records nothing: the one reschedule row stays the only row.
	// (The unchanged-send_at write above is answered 400 before WriteCampaignSet runs.)
	for _, ch := range []map[string]any{{"from_email": setNatFrom}, {"smart_sending": false}} {
		if code, body := f.put(t, u, s1, []int{s1, s2}, false, ch); code != http.StatusOK {
			t.Fatalf("send-time-free write %v: %d %s", ch, code, body)
		}
		if n := caCount(t, f.h.db); n != 1 {
			t.Fatalf("rows after send-time-free write %v: %d, want 1", ch, n)
		}
	}
	if f.status(t, s1) != "scheduled" || f.row(t, s1)["from_email"] != setNatFrom {
		t.Fatal("the send-time-free writes did not land on the scheduled member")
	}
	if code, body := f.put(t, u, s1, []int{s1, s2}, false, map[string]any{"send_at": nil}); code != http.StatusOK {
		t.Fatalf("clear: %d %s", code, body)
	}
	caWant(t, "scheduled member", caRows(t, f.h.db, s1),
		"reschedule scheduled>scheduled user:77:setEditor:-", "unschedule scheduled>draft user:77:setEditor:-")
	caWant(t, "draft member", caRows(t, f.h.db, s2))

	// A rename-only write records nothing (no status change).
	if code, body := f.put(t, u, s1, []int{s1, s2}, false, map[string]any{"name": "Clear Sale Two"}); code != http.StatusOK {
		t.Fatalf("rename: %d %s", code, body)
	}
	if n := caCount(t, f.h.db); n != 2 {
		t.Fatalf("rows after a rename-only write: %d", n)
	}

	// I2 -- refused insert: 500, the scheduled member keeps its status and send time.
	t1 := f.add(sc{name: "Hold Sale", status: "scheduled", sendAt: sAt})
	t2 := f.add(sc{name: "Hold Sale", lang: "es", sendAt: sAt})
	before1, before2 := f.row(t, t1)["send_at"], f.row(t, t2)["send_at"]
	drop := refuseActionInserts(t, f.h.db)
	if code, body := f.put(t, u, t1, []int{t1, t2}, false, map[string]any{"send_at": nil}); code != http.StatusInternalServerError {
		t.Fatalf("clear with the insert refused: %d %s", code, body)
	}
	// Stage-4 S1 -- a refused reschedule rolls the moved send time back too.
	if code, body := f.put(t, u, t1, []int{t1, t2}, false, map[string]any{"send_at": moved}); code != http.StatusInternalServerError {
		t.Fatalf("move with the insert refused: %d %s", code, body)
	}
	drop()
	if f.status(t, t1) != "scheduled" || f.row(t, t1)["send_at"] != before1 || f.row(t, t2)["send_at"] != before2 || before1 == nil {
		t.Fatal("the group write was not rolled back")
	}
}

// I5b -- the sender's system row (through the real manager store): the campaign's CURRENT name,
// from_status NULL, actor system, no user; a campaign that is gone gets no row and no error.
func TestCampaignActionsSystemRow(t *testing.T) {
	h := newLinkHarness(t)
	st := newManagerStore(h.q, h.app.core, nil, h.db, log.New(io.Discard, "", 0), nil)
	id := h.pausedAtCampaign("Old name", models.CampaignStatusRunning)
	h.db.MustExec(`UPDATE campaigns SET name = 'New name' WHERE id = $1`, id)

	if err := st.UpdateCampaignStatus(id, models.CampaignStatusPaused); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordCampaignAction(id, models.CampaignActionAutoPause, models.CampaignStatusPaused, models.CampaignActionReasonTooManyErrors); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordCampaignAction(id, models.CampaignActionFinish, models.CampaignStatusFinished, ""); err != nil {
		t.Fatal(err)
	}
	caWant(t, "system", caRows(t, h.db, id),
		"auto_pause ->paused system:-:-:too many errors", "finish ->finished system:-:-:-")
	var name string
	h.db.Get(&name, `SELECT DISTINCT campaign_name FROM campaign_actions WHERE campaign_id = $1`, id)
	if name != "New name" {
		t.Fatalf("system row name %q, want the current name", name)
	}

	// Gone: no row, no error.
	if err := st.RecordCampaignAction(987654, models.CampaignActionAutoCancel, models.CampaignStatusCancelled, ""); err != nil {
		t.Fatalf("gone campaign: %v", err)
	}
	caWant(t, "gone", caRows(t, h.db, 987654))
}

// I6 -- GET /api/campaigns/:id/actions carries GET /api/campaigns/:id's permission (a brand-scoped
// user reads its own brand's campaign and is refused another brand's, and a deleted campaign of its
// own brand); GET /api/campaign-actions is campaigns:get_all only.
func TestCampaignActionsPermissions(t *testing.T) {
	r := newRBFixture(t)
	shala, _ := r.brandRoleUser("shalaUser", []string{auth.PermCampaignsGet}, grant("shala", auth.BrandLevelManage))
	getAll, _ := r.brandRoleUser("allReader", []string{auth.PermCampaignsGetAll}, grant("shala", auth.BrandLevelManage))
	none, _ := r.brandRoleUser("noCampaigns", []string{}, grant("shala", auth.BrandLevelManage))

	actions := func(id int) string { return "/api/campaigns/" + itoa(id) + "/actions" }
	r.ok("own brand", shala.json(http.MethodGet, actions(r.shalaDraft), nil))
	if rec := shala.json(http.MethodGet, actions(r.ruzeDraft), nil); rec.Code != http.StatusForbidden {
		t.Fatalf("other brand's campaign: %d %s", rec.Code, rec.Body.String())
	}
	// The campaign GET agrees.
	if rec := shala.json(http.MethodGet, "/api/campaigns/"+itoa(r.ruzeDraft), nil); rec.Code != http.StatusForbidden {
		t.Fatalf("other brand's campaign GET: %d", rec.Code)
	}
	if rec := none.json(http.MethodGet, actions(r.shalaDraft), nil); rec.Code != http.StatusForbidden {
		t.Fatalf("no campaigns:get: %d", rec.Code)
	}

	// A deleted campaign of the user's own brand: its lists cascaded away, so refused; staff read it.
	r.ok("delete", r.admin.json(http.MethodDelete, "/api/campaigns/"+itoa(r.shalaDraft), nil))
	if rec := shala.json(http.MethodGet, actions(r.shalaDraft), nil); rec.Code != http.StatusForbidden {
		t.Fatalf("deleted campaign, brand user: %d", rec.Code)
	}
	r.ok("deleted campaign, admin", r.admin.json(http.MethodGet, actions(r.shalaDraft), nil))

	// The cross-campaign view: campaigns:get_all only.
	if rec := shala.json(http.MethodGet, "/api/campaign-actions", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("campaign-actions without get_all: %d", rec.Code)
	}
	r.ok("campaign-actions with get_all", getAll.json(http.MethodGet, "/api/campaign-actions", nil))
	r.ok("campaign-actions admin", r.admin.json(http.MethodGet, "/api/campaign-actions", nil))
}
