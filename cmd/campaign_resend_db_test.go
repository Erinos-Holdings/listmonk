package main

// Fork (full-mailbox retry) -- integrations listmonk/MAILBOX-FULL-RETRY-SPEC against a real database,
// through the handlers and the same a.auth.Perm wrapper handlers.go registers, with a RUNNING manager
// (its workers send through a recording messenger and stamp campaign_resends). Shares newLinkHarness
// (LISTMONK_TEST_PG opt-in; a plain go test skips).
//   I1  TestResendRefusesCampaign  every campaign-level refusal is a 400 with its reason, no row, no message
//   I2  TestResendGuards           each of D5's five rules refuses with its reason; first failing rule wins
//   I3  TestResendOnce             never twice: sequential, concurrent and a repeated id
//   I3b TestResendUnsent           a failure before the queue stamps error; the unsent read; resent count
//   I3c TestResendLoadsCampaign    a re-sent message carries the attachment and the FROZEN template
//   I4  TestResendDryRun           dry (explicit and absent) writes and sends nothing, same split as live
//   I7  TestResendPermission       campaigns:resend only, plus the per-campaign list check

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/manager"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

// resendRecorder is the email messenger the running manager pushes to.
type resendRecorder struct {
	mu   sync.Mutex
	msgs []models.Message
	fail bool
}

func (r *resendRecorder) Name() string { return "email" }
func (r *resendRecorder) Flush() error { return nil }
func (r *resendRecorder) Close() error { return nil }
func (r *resendRecorder) Push(m models.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.msgs = append(r.msgs, m)
	if r.fail {
		return errors.New("554 test send failure")
	}
	return nil
}
func (r *resendRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.msgs)
}

// resendTestStore is the app's manager store with the attachment blob read faked (no media store).
type resendTestStore struct {
	*store
	attach func(id int) (models.Attachment, error)
}

func (s *resendTestStore) GetAttachment(id int) (models.Attachment, error) { return s.attach(id) }

type resendFix struct {
	t                 *testing.T
	h                 *linkHarness
	rec               *resendRecorder
	st                *resendTestStore
	txn, txnDbl, mktg int
	other             int
}

// sunsetUser is role 13 as v6.2.57 leaves it: campaigns:resend plus the role's own grants.
func sunsetUser() auth.User {
	return baUser([]string{auth.PermCampaignsResend, auth.PermCampaignsGetAll, auth.PermListGetAll, auth.PermListManageAll,
		auth.PermSubscribersGet, auth.PermSubscribersGetAll, auth.PermSubscribersManage, auth.PermSubscribersSqlQuery})
}

func newResendFix(t *testing.T) *resendFix {
	t.Helper()
	h := newLinkHarness(t)
	h.app.auth = &auth.Auth{}
	f := &resendFix{t: t, h: h, rec: &resendRecorder{}}
	f.st = &resendTestStore{store: &store{queries: h.q, core: h.app.core},
		attach: func(id int) (models.Attachment, error) {
			return models.Attachment{Name: fmt.Sprintf("receipt-%d.pdf", id), Content: []byte("pdf"), Header: manager.MakeAttachmentHeader("receipt.pdf", "base64", "application/pdf")}, nil
		}}
	m := manager.New(manager.Config{
		Concurrency:  1,
		MessageRate:  100,
		UnsubURL:     "https://lm.test/subscription/%s/%s",
		OptinURL:     "https://lm.test/subscription/optin/%s?%s",
		LinkTrackURL: "https://lm.test/link/%s/%s/%s",
		ViewTrackURL: "https://lm.test/campaign/%s/%s/px.png",
		MessageURL:   "https://lm.test/campaign/%s/%s",
		ArchiveURL:   "https://lm.test/archive",
		RootURL:      "https://lm.test",
	}, f.st, h.app.i18n, h.app.log)
	m.AddMessenger(f.rec)
	go m.Run()
	t.Cleanup(m.Close)
	h.app.manager = m

	f.txn = f.list("Acme receipts", "single", true)
	f.txnDbl = f.list("Acme notices", "double", true)
	f.mktg = f.list("Acme news", "single", false)
	f.other = f.list("Zeta news", "single", false)
	return f
}

func (f *resendFix) list(name, optin string, txn bool) int {
	var id int
	if err := f.h.db.Get(&id, `INSERT INTO lists (uuid, name, type, optin, tags, transactional)
		VALUES (gen_random_uuid(), $1, 'private', $2::list_optin, '{}', $3) RETURNING id`, name, optin, txn); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// camp is a finished regular email campaign started a day ago on lists (none = no campaign_lists row).
func (f *resendFix) camp(name string, lists ...int) int {
	var id int
	if err := f.h.db.Get(&id, `INSERT INTO campaigns (uuid, name, subject, from_email, body, content_type, messenger, type, status,
			started_at, to_send, sent, frozen_template_body)
		VALUES (gen_random_uuid(), $1, 'Your subscription', 'Acme <hello@acme.test>', 'Hello {{ .Subscriber.Name }}. {{ UnsubscribeURL }}',
			'html', 'email', 'regular', 'finished', NOW() - INTERVAL '1 day', 34, 34, '<html>{{ template "content" . }}</html>')
		RETURNING id`, name); err != nil {
		f.t.Fatal(err)
	}
	for _, l := range lists {
		f.h.db.MustExec(`INSERT INTO campaign_lists (campaign_id, list_id, list_name) VALUES ($1, $2, 'l')`, id, l)
	}
	return id
}

func (f *resendFix) sub(email, status string) int {
	var id int
	if err := f.h.db.Get(&id, `INSERT INTO subscribers (uuid, email, name, status) VALUES (gen_random_uuid(), $1, $1, $2) RETURNING id`, email, status); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *resendFix) row(sub, list int, status, meta string, updatedAgo string) {
	f.h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status, meta, updated_at)
		VALUES ($1, $2, $3, $4::JSONB, NOW() - $5::INTERVAL)`, sub, list, status, meta, updatedAgo)
}

func (f *resendFix) bounce(sub, camp int, typ string) {
	f.h.db.MustExec(`INSERT INTO bounces (subscriber_id, campaign_id, type, source, meta, created_at)
		VALUES ($1, $2, $3::bounce_type, 'ses', '{"bounce":{"bounceType":"Transient","bounceSubType":"MailboxFull"}}', NOW() - INTERVAL '1 day')`, sub, camp, typ)
}

// eligible is a confirmed member of list with a soft bounce on camp: accepted by every rule.
func (f *resendFix) eligible(email string, camp, list int) int {
	s := f.sub(email, "enabled")
	f.row(s, list, "confirmed", `{}`, "30 days")
	f.bounce(s, camp, "soft")
	return s
}

func (f *resendFix) rows(camp int) []string {
	var out []string
	f.h.db.Select(&out, `SELECT subscriber_id || ':' || (CASE WHEN sent_at IS NOT NULL THEN 'sent' WHEN error IS NOT NULL THEN 'error' ELSE 'claimed' END)
		FROM campaign_resends WHERE campaign_id = $1 ORDER BY subscriber_id`, camp)
	return out
}

// waitMessages waits until the recorder holds n messages (and checks no more arrive).
func (f *resendFix) waitMessages(n int) {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for f.rec.count() < n && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond)
	if got := f.rec.count(); got != n {
		f.t.Fatalf("messages sent %d, want %d", got, n)
	}
}

// waitStamped waits until no campaign_resends row of camp is unstamped.
func (f *resendFix) waitStamped(camp int) {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		f.h.db.Get(&n, `SELECT COUNT(*) FROM campaign_resends WHERE campaign_id = $1 AND sent_at IS NULL AND error IS NULL`, camp)
		if n == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.t.Fatalf("campaign %d: rows still unstamped: %v", camp, f.rows(camp))
}

type resendResult struct {
	Code     int
	Reason   string
	DryRun   bool
	Accepted []int
	Refused  map[int]string
	Body     string
}

// resendCall is POST /api/campaigns/:id/resend wrapped exactly as handlers.go registers it.
func (f *resendFix) resendCall(u auth.User, camp int, body string) resendResult {
	f.t.Helper()
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/campaigns/%d/resend", camp), bytes.NewBufferString(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues(fmt.Sprint(camp))
	c.Set(auth.UserHTTPCtxKey, u)
	out := resendResult{Refused: map[int]string{}}
	if err := f.h.app.auth.Perm(hasID(f.h.app.ResendCampaign), "campaigns:resend")(c); err != nil {
		var he *echo.HTTPError
		if errors.As(err, &he) {
			out.Code, out.Body = he.Code, fmt.Sprint(he.Message)
			return out
		}
		f.t.Fatalf("resend: %v", err)
	}
	out.Code, out.Body = rec.Code, rec.Body.String()
	if rec.Code == http.StatusBadRequest {
		var b struct {
			Reason string `json:"reason"`
		}
		json.Unmarshal(rec.Body.Bytes(), &b)
		out.Reason = b.Reason
		return out
	}
	if rec.Code == http.StatusOK {
		var b struct {
			Data struct {
				DryRun   bool  `json:"dry_run"`
				Accepted []int `json:"accepted"`
				Refused  []struct {
					ID     int    `json:"id"`
					Reason string `json:"reason"`
				} `json:"refused"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
			f.t.Fatalf("%s: %v", rec.Body.String(), err)
		}
		out.DryRun, out.Accepted = b.Data.DryRun, b.Data.Accepted
		for _, r := range b.Data.Refused {
			out.Refused[r.ID] = r.Reason
		}
		sort.Ints(out.Accepted)
	}
	return out
}

func idsBody(dry string, ids ...int) string {
	b, _ := json.Marshal(ids)
	if dry == "" {
		return fmt.Sprintf(`{"subscriber_ids": %s}`, b)
	}
	return fmt.Sprintf(`{"subscriber_ids": %s, "dry_run": %s}`, b, dry)
}

func TestResendRefusesCampaign(t *testing.T) {
	f := newResendFix(t)
	u := sunsetUser()

	type tc struct {
		name, reason string
		camp         int
		body         string
	}
	var cases []tc
	add := func(name, reason string, setup func(c int), lists ...int) {
		c := f.camp(name, lists...)
		s := f.eligible(fmt.Sprintf("%s@x.test", strings.ReplaceAll(name, " ", "-")), c, f.txn)
		if setup != nil {
			setup(c)
		}
		cases = append(cases, tc{name, reason, c, idsBody("false", s)})
	}
	add("optin type", "not_eligible", func(c int) { f.h.db.MustExec(`UPDATE campaigns SET type = 'optin' WHERE id = $1`, c) }, f.txn)
	add("evergreen", "not_eligible", func(c int) { f.h.db.MustExec(`UPDATE campaigns SET evergreen = true WHERE id = $1`, c) }, f.txn)
	add("running", "not_eligible", func(c int) { f.h.db.MustExec(`UPDATE campaigns SET status = 'running' WHERE id = $1`, c) }, f.txn)
	add("paused", "not_eligible", func(c int) { f.h.db.MustExec(`UPDATE campaigns SET status = 'paused' WHERE id = $1`, c) }, f.txn)
	add("postback", "not_eligible", func(c int) { f.h.db.MustExec(`UPDATE campaigns SET messenger = 'postback' WHERE id = $1`, c) }, f.txn)
	add("no lists", "not_eligible", nil)
	add("two lists", "not_eligible", nil, f.txn, f.txnDbl)
	add("deleted list", "not_eligible", func(c int) { f.h.db.MustExec(`UPDATE campaign_lists SET list_id = NULL WHERE campaign_id = $1`, c) }, f.txn)
	add("marketing list", "not_transactional", nil, f.mktg)
	// A list flipped to marketing since the send: transactional is read NOW.
	flipped := f.list("Acme flipped", "single", true)
	add("flipped list", "not_transactional", func(c int) { f.h.db.MustExec(`UPDATE lists SET transactional = false WHERE id = $1`, flipped) }, flipped)
	ok := f.camp("good", f.txn)
	good := f.eligible("good@x.test", ok, f.txn)
	many := make([]int, 101)
	for i := range many {
		many[i] = good
	}
	cases = append(cases,
		tc{"missing campaign", "not_found", 999999, idsBody("false", good)},
		tc{"zero ids", "bad_request", ok, idsBody("false")},
		tc{"101 ids", "bad_request", ok, idsBody("false", many...)},
		tc{"no ids key", "bad_request", ok, `{"dry_run": false}`},
	)

	for _, c := range cases {
		r := f.resendCall(u, c.camp, c.body)
		if r.Code != http.StatusBadRequest || r.Reason != c.reason {
			t.Fatalf("%s: %d %q (%s), want 400 %q", c.name, r.Code, r.Reason, r.Body, c.reason)
		}
	}
	var n int
	f.h.db.Get(&n, `SELECT COUNT(*) FROM campaign_resends`)
	if n != 0 {
		t.Fatalf("a refused campaign wrote %d campaign_resends row(s)", n)
	}
	f.waitMessages(0)

	// The control: the same body on the good campaign is accepted (so the refusals above refused).
	if r := f.resendCall(u, ok, idsBody("true", good)); r.Code != http.StatusOK || len(r.Accepted) != 1 {
		t.Fatalf("control: %+v", r)
	}
}

func TestResendGuards(t *testing.T) {
	f := newResendFix(t)
	u := sunsetUser()
	c := f.camp("Quadra", f.txn)
	cDbl := f.camp("Quadra double", f.txnDbl)
	otherCamp := f.camp("Another", f.txn)

	accepted := f.eligible("ok@x.test", c, f.txn)

	noSoft := f.sub("hard@x.test", "enabled") // a hard bounce here, a soft one on another campaign
	f.row(noSoft, f.txn, "confirmed", `{}`, "30 days")
	f.bounce(noSoft, c, "hard")
	f.bounce(noSoft, otherCamp, "soft")

	already := f.eligible("again@x.test", c, f.txn)
	f.h.db.MustExec(`INSERT INTO campaign_resends (campaign_id, subscriber_id, requested_by, sent_at) VALUES ($1, $2, 'x', NOW())`, c, already)

	blocked := f.sub("bl@x.test", "blocklisted")
	f.row(blocked, f.txn, "confirmed", `{}`, "30 days")
	f.bounce(blocked, c, "soft")

	unsub := f.sub("unsub@x.test", "enabled") // unsubscribed from the campaign's list before the send
	f.row(unsub, f.txn, "unsubscribed", `{}`, "30 days")
	f.bounce(unsub, c, "soft")
	held := f.sub("held@x.test", "enabled") // held on the campaign's list (an unsubscribed row + meta.hold)
	f.row(held, f.txn, "unsubscribed", `{"hold":{"reason":"deliverability"}}`, "30 days")
	f.bounce(held, c, "soft")
	unconfirmedDbl := f.sub("dbl@x.test", "enabled") // double opt-in list: unconfirmed does not qualify
	f.row(unconfirmedDbl, f.txnDbl, "unconfirmed", `{}`, "30 days")
	f.bounce(unconfirmedDbl, cDbl, "soft")
	confirmedDbl := f.eligible("dblok@x.test", cDbl, f.txnDbl)

	// An unsubscribe or hold on ANOTHER list never refuses, before or after the send: a
	// transactional notice is not marketing (the same rule as the original send).
	since := f.sub("since@x.test", "enabled") // unsubscribed from ANOTHER list after the send: accepted
	f.row(since, f.txn, "confirmed", `{}`, "30 days")
	f.row(since, f.other, "unsubscribed", `{}`, "1 hour")
	f.bounce(since, c, "soft")
	heldSince := f.sub("heldsince@x.test", "enabled") // held on the marketing list after the send: accepted
	f.row(heldSince, f.txn, "confirmed", `{}`, "30 days")
	f.row(heldSince, f.mktg, "unsubscribed", `{"hold":{"reason":"never-engaged"}}`, "2 hours")
	f.bounce(heldSince, c, "soft")
	before := f.sub("before@x.test", "enabled") // unsubscribed from another list BEFORE the send: accepted
	f.row(before, f.txn, "confirmed", `{}`, "30 days")
	f.row(before, f.other, "unsubscribed", `{}`, "3 days")
	f.bounce(before, c, "soft")

	viewed := f.eligible("viewed@x.test", c, f.txn)
	f.h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id) VALUES ($1, $2)`, c, viewed)
	clicked := f.eligible("clicked@x.test", c, f.txn)
	var link int
	f.h.db.Get(&link, `INSERT INTO links (uuid, url) VALUES (gen_random_uuid(), 'https://acme.test/x') RETURNING id`)
	f.h.db.MustExec(`INSERT INTO link_clicks (campaign_id, link_id, subscriber_id) VALUES ($1, $2, $3)`, c, link, clicked)
	viewedElsewhere := f.eligible("elsewhere@x.test", c, f.txn) // engagement on ANOTHER campaign does not refuse
	f.h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id) VALUES ($1, $2)`, otherCamp, viewedElsewhere)

	// Several failing rules: the first in D5's order wins.
	multiA := f.sub("multia@x.test", "blocklisted") // no soft bounce + blocklisted + engaged
	f.row(multiA, f.txn, "unsubscribed", `{}`, "1 hour")
	f.h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id) VALUES ($1, $2)`, c, multiA)
	multiB := f.eligible("multib@x.test", c, f.txn) // already re-sent + blocklisted + engaged
	f.h.db.MustExec(`UPDATE subscribers SET status = 'blocklisted' WHERE id = $1`, multiB)
	f.h.db.MustExec(`INSERT INTO campaign_resends (campaign_id, subscriber_id, requested_by) VALUES ($1, $2, 'x')`, c, multiB)
	f.h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id) VALUES ($1, $2)`, c, multiB)
	multiC := f.eligible("multic@x.test", c, f.txn) // blocklisted + engaged
	f.h.db.MustExec(`UPDATE subscribers SET status = 'blocklisted' WHERE id = $1`, multiC)
	f.h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id) VALUES ($1, $2)`, c, multiC)

	const missing = 987654
	r := f.resendCall(u, c, idsBody("true", accepted, noSoft, already, blocked, unsub, held, since, heldSince, before, viewed, clicked,
		viewedElsewhere, multiA, multiB, multiC, missing))
	if r.Code != http.StatusOK {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	if fmt.Sprint(r.Accepted) != fmt.Sprint(sortedInts(accepted, since, heldSince, before, viewedElsewhere)) {
		t.Fatalf("accepted %v, want %v", r.Accepted, sortedInts(accepted, since, heldSince, before, viewedElsewhere))
	}
	want := map[int]string{
		missing: "not_found", noSoft: "no_soft_bounce", already: "already_resent", blocked: "blocklisted",
		unsub: "not_subscribed", held: "not_subscribed",
		viewed: "engaged", clicked: "engaged", multiA: "no_soft_bounce", multiB: "already_resent", multiC: "blocklisted",
	}
	if fmt.Sprint(r.Refused) != fmt.Sprint(want) {
		t.Fatalf("refused %v, want %v", r.Refused, want)
	}

	// The double opt-in list: only confirmed qualifies.
	r = f.resendCall(u, cDbl, idsBody("true", unconfirmedDbl, confirmedDbl))
	if fmt.Sprint(r.Accepted) != fmt.Sprint([]int{confirmedDbl}) || r.Refused[unconfirmedDbl] != "not_subscribed" {
		t.Fatalf("double opt-in: %+v", r)
	}
}

func TestResendOnce(t *testing.T) {
	f := newResendFix(t)
	u := sunsetUser()
	c := f.camp("Quadra", f.txn)
	a := f.eligible("a@x.test", c, f.txn)

	// Sequential: the second live call refuses already_resent and inserts nothing.
	if r := f.resendCall(u, c, idsBody("false", a)); fmt.Sprint(r.Accepted) != fmt.Sprint([]int{a}) || r.DryRun {
		t.Fatalf("first live call: %+v", r)
	}
	f.waitMessages(1)
	f.waitStamped(c)
	if r := f.resendCall(u, c, idsBody("false", a)); len(r.Accepted) != 0 || r.Refused[a] != "already_resent" {
		t.Fatalf("second live call: %+v", r)
	}
	if got := f.rows(c); fmt.Sprint(got) != fmt.Sprint([]string{fmt.Sprintf("%d:sent", a)}) {
		t.Fatalf("rows %v", got)
	}
	f.waitMessages(1)

	// One call naming an id twice: one row, one message.
	c2 := f.camp("Quadra 2", f.txn)
	b := f.eligible("b@x.test", c2, f.txn)
	if r := f.resendCall(u, c2, idsBody("false", b, b, b)); fmt.Sprint(r.Accepted) != fmt.Sprint([]int{b}) || len(r.Refused) != 0 {
		t.Fatalf("repeated id: %+v", r)
	}
	f.waitMessages(2)
	f.waitStamped(c2)
	if got := f.rows(c2); len(got) != 1 {
		t.Fatalf("repeated id rows %v", got)
	}

	// Concurrent: two live calls for one id -- exactly one accepts, one row, one message.
	for round := 0; round < 5; round++ {
		cc := f.camp(fmt.Sprintf("Quadra c%d", round), f.txn)
		s := f.eligible(fmt.Sprintf("c%d@x.test", round), cc, f.txn)
		var wg sync.WaitGroup
		start := make(chan struct{})
		res := make([]resendResult, 2)
		for i := range res {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				res[i] = f.resendCall(u, cc, idsBody("false", s))
			}(i)
		}
		close(start)
		wg.Wait()
		acc := len(res[0].Accepted) + len(res[1].Accepted)
		if acc != 1 || res[0].Code != 200 || res[1].Code != 200 {
			t.Fatalf("round %d: concurrent calls accepted %d: %+v", round, acc, res)
		}
		for _, r := range res {
			if len(r.Accepted) == 0 && r.Refused[s] != "already_resent" {
				t.Fatalf("round %d: the losing call said %+v", round, r)
			}
		}
		f.waitMessages(3 + round)
		f.waitStamped(cc)
		if got := f.rows(cc); len(got) != 1 {
			t.Fatalf("round %d rows %v", round, got)
		}
	}
}

func TestResendUnsent(t *testing.T) {
	f := newResendFix(t)
	u := sunsetUser()

	// A failure between the claim and the queue stamps error at once: an attachment that will not
	// load (campaign-level, every claimed row) and a template that will not compile.
	cAtt := f.camp("Attach fails", f.txn)
	f.h.db.MustExec(`INSERT INTO media (uuid, filename, thumb) VALUES (gen_random_uuid(), 'r.pdf', '')`)
	f.h.db.MustExec(`INSERT INTO campaign_media (campaign_id, media_id, filename) VALUES ($1, (SELECT MAX(id) FROM media), 'r.pdf')`, cAtt)
	x1 := f.eligible("x1@x.test", cAtt, f.txn)
	x2 := f.eligible("x2@x.test", cAtt, f.txn)
	f.st.attach = func(id int) (models.Attachment, error) { return models.Attachment{}, errors.New("blob gone") }
	if r := f.resendCall(u, cAtt, idsBody("false", x1, x2)); len(r.Accepted) != 2 {
		t.Fatalf("attach: %+v", r)
	}
	if got := f.rows(cAtt); fmt.Sprint(got) != fmt.Sprint([]string{fmt.Sprintf("%d:error", x1), fmt.Sprintf("%d:error", x2)}) {
		t.Fatalf("attach rows %v", got)
	}
	cTpl := f.camp("Template fails", f.txn)
	f.h.db.MustExec(`UPDATE campaigns SET frozen_template_body = '<html>{{ template "content" . }}{{ .Nope' WHERE id = $1`, cTpl)
	x3 := f.eligible("x3@x.test", cTpl, f.txn)
	if r := f.resendCall(u, cTpl, idsBody("false", x3)); len(r.Accepted) != 1 {
		t.Fatalf("template: %+v", r)
	}
	if got := f.rows(cTpl); fmt.Sprint(got) != fmt.Sprint([]string{fmt.Sprintf("%d:error", x3)}) {
		t.Fatalf("template rows %v", got)
	}
	f.waitMessages(0)

	// A send that fails at the messenger: the worker stamps error.
	f.st.attach = func(id int) (models.Attachment, error) { return models.Attachment{Name: "ok.pdf"}, nil }
	cSend := f.camp("Send fails", f.txn)
	x4 := f.eligible("x4@x.test", cSend, f.txn)
	f.rec.mu.Lock()
	f.rec.fail = true
	f.rec.mu.Unlock()
	f.resendCall(u, cSend, idsBody("false", x4))
	f.waitMessages(1)
	f.waitStamped(cSend)
	if got := f.rows(cSend); fmt.Sprint(got) != fmt.Sprint([]string{fmt.Sprintf("%d:error", x4)}) {
		t.Fatalf("send-failure rows %v", got)
	}
	f.rec.mu.Lock()
	f.rec.fail = false
	f.rec.mu.Unlock()

	// A successful one, and hand-placed rows for the time bounds.
	cOK := f.camp("Sent", f.txn)
	x5 := f.eligible("x5@x.test", cOK, f.txn)
	f.resendCall(u, cOK, idsBody("false", x5))
	f.waitMessages(2)
	f.waitStamped(cOK)
	place := func(sub int, claimedAgo string, sent bool, errText string) {
		var e any
		if errText != "" {
			e = errText
		}
		f.h.db.MustExec(`INSERT INTO campaign_resends (campaign_id, subscriber_id, requested_by, claimed_at, sent_at, error)
			VALUES ($1, $2, 'x', NOW() - $3::INTERVAL, CASE WHEN $4 THEN NOW() END, $5)`, cOK, sub, claimedAgo, sent, e)
	}
	place(9001, "2 hours", false, "")         // unconfirmed, over an hour: in
	place(9002, "10 minutes", false, "")      // unconfirmed, under an hour: out
	place(9003, "10 minutes", false, "boom")  // errored, fresh: in
	place(9004, "8 days", false, "boom")      // errored, older than 7 days: out
	place(9005, "8 days", false, "")          // unconfirmed, older than 7 days: out
	place(9006, "3 hours", true, "")          // sent: out
	place(9007, "6 days 23 hours", false, "") // unconfirmed, inside 7 days: in

	code, body := convCall(t, u, http.MethodGet, "/api/campaigns/resends/unsent", "", f.h.app.auth.Perm(f.h.app.GetUnsentResends, "campaigns:resend"))
	if code != http.StatusOK {
		t.Fatalf("unsent: %d %s", code, body)
	}
	var resp struct {
		Data []models.UnsentResend `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	var got []string
	for _, r := range resp.Data {
		got = append(got, fmt.Sprintf("%d/%d/%v", r.CampaignID, r.SubscriberID, r.Error.Valid))
	}
	sort.Strings(got)
	wantRows := []string{
		fmt.Sprintf("%d/%d/true", cAtt, x1), fmt.Sprintf("%d/%d/true", cAtt, x2), fmt.Sprintf("%d/%d/true", cTpl, x3),
		fmt.Sprintf("%d/%d/true", cSend, x4), fmt.Sprintf("%d/9001/false", cOK), fmt.Sprintf("%d/9003/true", cOK), fmt.Sprintf("%d/9007/false", cOK),
	}
	sort.Strings(wantRows)
	if fmt.Sprint(got) != fmt.Sprint(wantRows) {
		t.Fatalf("unsent %v, want %v", got, wantRows)
	}
	if strings.Contains(body, "@") {
		t.Fatalf("the unsent read carries an address: %s", body)
	}

	// resent counts only rows with sent_at: x5 and 9006 on cOK; 0 on the failed campaigns.
	for camp, want := range map[int]int{cOK: 2, cAtt: 0, cTpl: 0, cSend: 0} {
		cm, err := f.h.app.core.GetCampaign(camp, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if cm.Resent != want {
			t.Fatalf("campaign %d resent %d, want %d", camp, cm.Resent, want)
		}
		if cm.Sent != 34 || cm.ToSend != 34 {
			t.Fatalf("campaign %d sent/to_send changed: %d/%d", camp, cm.Sent, cm.ToSend)
		}
	}
	var failures int
	f.h.db.Get(&failures, `SELECT COUNT(*) FROM campaign_send_failures`)
	if failures != 0 {
		t.Fatalf("a re-send wrote %d campaign_send_failures row(s)", failures)
	}
}

func TestResendLoadsCampaign(t *testing.T) {
	f := newResendFix(t)
	u := sunsetUser()
	var tpl int
	f.h.db.Get(&tpl, `INSERT INTO templates (name, type, subject, body, is_default) VALUES ('live', 'campaign', '', '<html>LIVE-TEMPLATE {{ template "content" . }}</html>', true) RETURNING id`)
	c := f.camp("Quadra", f.txn)
	f.h.db.MustExec(`UPDATE campaigns SET template_id = $2, frozen_template_body = '<html>FROZEN-TEMPLATE {{ template "content" . }}</html>' WHERE id = $1`, c, tpl)
	var media int
	f.h.db.Get(&media, `INSERT INTO media (uuid, filename, thumb) VALUES (gen_random_uuid(), 'receipt.pdf', '') RETURNING id`)
	f.h.db.MustExec(`INSERT INTO campaign_media (campaign_id, media_id, filename) VALUES ($1, $2, 'receipt.pdf')`, c, media)
	s := f.eligible("full@x.test", c, f.txn)

	if r := f.resendCall(u, c, idsBody("false", s)); fmt.Sprint(r.Accepted) != fmt.Sprint([]int{s}) {
		t.Fatalf("%+v", r)
	}
	f.waitMessages(1)
	f.waitStamped(c)
	m := f.rec.msgs[0]
	body := string(m.Body)
	if !strings.Contains(body, "FROZEN-TEMPLATE") || strings.Contains(body, "LIVE-TEMPLATE") {
		t.Fatalf("the re-send did not render the frozen template: %s", body)
	}
	if !strings.Contains(body, "Hello full@x.test") {
		t.Fatalf("the re-send did not render the campaign body for the subscriber: %s", body)
	}
	var names []string
	for _, a := range m.Attachments {
		if !a.IsInline {
			names = append(names, a.Name)
		}
	}
	if fmt.Sprint(names) != fmt.Sprint([]string{fmt.Sprintf("receipt-%d.pdf", media)}) {
		t.Fatalf("attachments %v", names)
	}
	if m.Subject != "Your subscription" || m.Campaign == nil || m.Campaign.ID != c {
		t.Fatalf("subject %q campaign %+v -- no prefix, the original campaign", m.Subject, m.Campaign)
	}
	if got := m.Headers.Get(models.EmailHeaderCampaignUUID); got == "" {
		t.Fatal("the re-send carries no campaign UUID header")
	}
	var uuid string
	f.h.db.Get(&uuid, `SELECT uuid FROM campaigns WHERE id = $1`, c)
	if m.Headers.Get(models.EmailHeaderCampaignUUID) != uuid {
		t.Fatal("the re-send's campaign UUID is not the original campaign's")
	}
}

func TestResendDryRun(t *testing.T) {
	f := newResendFix(t)
	u := sunsetUser()
	c := f.camp("Quadra", f.txn)
	a := f.eligible("a@x.test", c, f.txn)
	b := f.eligible("b@x.test", c, f.txn)
	f.h.db.MustExec(`INSERT INTO campaign_views (campaign_id, subscriber_id) VALUES ($1, $2)`, c, b)
	noBounce := f.sub("nb@x.test", "enabled")
	f.row(noBounce, f.txn, "confirmed", `{}`, "30 days")
	body := func(dry string) string { return idsBody(dry, a, b, noBounce) }

	var dry []resendResult
	for _, d := range []string{"true", ""} {
		r := f.resendCall(u, c, body(d))
		if r.Code != http.StatusOK || !r.DryRun {
			t.Fatalf("dry_run %q: %+v", d, r)
		}
		dry = append(dry, r)
	}
	if got := f.rows(c); len(got) != 0 {
		t.Fatalf("a dry call wrote rows %v", got)
	}
	f.waitMessages(0)
	if fmt.Sprint(dry[0]) != fmt.Sprint(dry[1]) {
		t.Fatalf("explicit and absent dry_run differ: %+v / %+v", dry[0], dry[1])
	}
	// The null literal is not false either.
	if r := f.resendCall(u, c, idsBody("null", a)); !r.DryRun {
		t.Fatalf("dry_run null sent live: %+v", r)
	}

	live := f.resendCall(u, c, body("false"))
	if live.DryRun || fmt.Sprint(live.Accepted) != fmt.Sprint(dry[0].Accepted) || fmt.Sprint(live.Refused) != fmt.Sprint(dry[0].Refused) {
		t.Fatalf("live split %+v differs from dry %+v", live, dry[0])
	}
	f.waitMessages(1)
}

func TestResendPermission(t *testing.T) {
	f := newResendFix(t)
	c := f.camp("Quadra", f.txn)
	s := f.eligible("p@x.test", c, f.txn)

	// The routes are registered with exactly campaigns:resend.
	b, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, re := range []string{
		`g\.POST\("/api/campaigns/:id/resend", pm\(hasID\(a\.ResendCampaign\), "campaigns:resend"\)\)`,
		`g\.GET\("/api/campaigns/resends/unsent", pm\(a\.GetUnsentResends, "campaigns:resend"\)\)`,
	} {
		if !regexp.MustCompile(re).Match(b) {
			t.Fatalf("handlers.go does not register %s", re)
		}
	}

	unsent := func(u auth.User) int {
		code, _ := convCall(t, u, http.MethodGet, "/api/campaigns/resends/unsent", "", f.h.app.auth.Perm(f.h.app.GetUnsentResends, "campaigns:resend"))
		return code
	}
	everything := []string{auth.PermCampaignsGetAll, auth.PermListGetAll, auth.PermListManageAll}
	for _, p := range []string{auth.PermCampaignsSend, auth.PermCampaignsManage, auth.PermCampaignsManageAll} {
		u := baUser(append([]string{p}, everything...))
		if r := f.resendCall(u, c, idsBody("true", s)); r.Code != http.StatusForbidden {
			t.Fatalf("%s without campaigns:resend: POST %d", p, r.Code)
		}
		if code := unsent(u); code != http.StatusForbidden {
			t.Fatalf("%s without campaigns:resend: GET unsent %d", p, code)
		}
	}
	allThree := baUser(append([]string{auth.PermCampaignsSend, auth.PermCampaignsManage, auth.PermCampaignsManageAll}, everything...))
	if r := f.resendCall(allThree, c, idsBody("true", s)); r.Code != http.StatusForbidden {
		t.Fatalf("send + manage + manage_all without campaigns:resend: POST %d", r.Code)
	}

	// A campaigns:resend holder whose list role does not cover the campaign's list.
	scoped := auth.User{PermissionsMap: map[string]struct{}{auth.PermCampaignsResend: {}},
		ListPermissionsMap: map[int]map[string]struct{}{f.other: {auth.PermListGet: {}, auth.PermListManage: {}}},
		GetListIDs:         []int{f.other}, ManageListIDs: []int{f.other}}
	if r := f.resendCall(scoped, c, idsBody("true", s)); r.Code != http.StatusForbidden {
		t.Fatalf("resend holder outside the campaign's list: POST %d %s", r.Code, r.Body)
	}
	// The same holder covering the list passes.
	covered := auth.User{PermissionsMap: map[string]struct{}{auth.PermCampaignsResend: {}},
		ListPermissionsMap: map[int]map[string]struct{}{f.txn: {auth.PermListGet: {}, auth.PermListManage: {}}},
		GetListIDs:         []int{f.txn}, ManageListIDs: []int{f.txn}}
	if r := f.resendCall(covered, c, idsBody("true", s)); r.Code != http.StatusOK || len(r.Accepted) != 1 {
		t.Fatalf("resend holder covering the list: %+v", r)
	}
	if r := f.resendCall(sunsetUser(), c, idsBody("true", s)); r.Code != http.StatusOK {
		t.Fatalf("role 13: %+v", r)
	}
	if code := unsent(sunsetUser()); code != http.StatusOK {
		t.Fatalf("role 13 GET unsent: %d", code)
	}
	var n int
	f.h.db.Get(&n, `SELECT COUNT(*) FROM campaign_resends`)
	if n != 0 {
		t.Fatalf("permission checks wrote %d row(s)", n)
	}
}
