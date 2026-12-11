package main

// Fork (brand opt-out guard) -- integrations listmonk/BRAND-OPTOUT-GUARD-SPEC invariants I1-I7, I4b,
// I11 (bulk and form) and I15 against a real database, through the real queries and core writers.
// The guard is a trigger (D4), so every writer is asserted once: an opted-out person is never put
// into confirmed/unconfirmed on a marketing list of the brand by anyone but themselves (own_act).
// Shares newBrandFixture / newLinkHarness (LISTMONK_TEST_PG opt-in; a plain go test skips). Fixture
// names are acme.test / zeta.test only.

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/models"
	"github.com/lib/pq"
)

type optoutFixture struct {
	*brandFixture
}

func newOptoutFixture(t *testing.T) *optoutFixture {
	return &optoutFixture{brandFixture: newBrandFixture(t)}
}

// person creates a subscriber with no rows.
func (f *optoutFixture) person(email string) (int, string) {
	f.t.Helper()
	return f.sub(email)
}

// optOut writes a brand opt-out record directly (the seed's shape).
func (f *optoutFixture) optOut(sub int, brand string) {
	f.t.Helper()
	f.db.MustExec(`INSERT INTO brand_optouts (subscriber_id, brand, source) VALUES ($1, $2, 'seed')`, sub, brand)
}

// record is the (subscriber, brand) record's source, "" when there is none.
func (f *optoutFixture) record(sub int, brand string) string {
	f.t.Helper()
	var src []string
	if err := f.db.Select(&src, `SELECT source FROM brand_optouts WHERE subscriber_id = $1 AND brand = $2`, sub, brand); err != nil {
		f.t.Fatal(err)
	}
	if len(src) == 0 {
		return ""
	}
	return src[0]
}

// status is the row's status, "" when there is no row.
func (f *optoutFixture) status(sub, list int) string {
	f.t.Helper()
	var st []string
	if err := f.db.Select(&st, `SELECT status::TEXT FROM subscriber_lists WHERE subscriber_id = $1 AND list_id = $2`, sub, list); err != nil {
		f.t.Fatal(err)
	}
	if len(st) == 0 {
		return ""
	}
	return st[0]
}

func (f *optoutFixture) addRowStatus(sub, list int, status string) {
	f.t.Helper()
	f.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status) VALUES ($1, $2, $3)`, sub, list, status)
	f.db.MustExec(`UPDATE subscriber_lists SET updated_at = NOW() - INTERVAL '1 hour' WHERE subscriber_id = $1 AND list_id = $2`, sub, list)
}

// violations is I15: (subscriber, brand) pairs with both a record and a non-unsubscribed row on a
// marketing list of that brand.
func (f *optoutFixture) violations() int {
	f.t.Helper()
	var n int
	if err := f.db.Get(&n, `SELECT COUNT(*) FROM brand_optouts o JOIN subscriber_lists sl ON (sl.subscriber_id = o.subscriber_id)
		WHERE sl.status <> 'unsubscribed' AND sl.list_id = ANY(brand_marketing_list_ids(o.brand))`); err != nil {
		f.t.Fatal(err)
	}
	return n
}

type upsertOut struct {
	UUID    string `db:"uuid"`
	ID      int    `db:"id"`
	Skipped int    `db:"skipped_optout"`
}

func (f *optoutFixture) upsert(email string, lists []int, status string, overwrite bool) upsertOut {
	f.t.Helper()
	var out upsertOut
	if err := f.q.UpsertSubscriber.Get(&out, newUUID(f.t), email, email, `{}`, pq.Array(lists), status, overwrite, overwrite); err != nil {
		f.t.Fatalf("upsert-subscriber: %v", err)
	}
	return out
}

func (f *optoutFixture) upsertFill(email string, lists []int, status string) upsertOut {
	f.t.Helper()
	var out upsertOut
	if err := f.q.UpsertSubscriberFill.Get(&out, newUUID(f.t), email, email, `{}`, pq.Array(lists), status, email); err != nil {
		f.t.Fatalf("upsert-subscriber-fill: %v", err)
	}
	return out
}

func newUUID(t *testing.T) string {
	t.Helper()
	u, err := uuid.NewV4()
	if err != nil {
		t.Fatal(err)
	}
	return u.String()
}

// I1 -- every named writer, non-flagged, refuses both the insert of a new row (segment) and the flip
// of an existing unsubscribed row (step) for a person opted out of acme.
func TestBrandOptout_I1_EveryWriterRefuses(t *testing.T) {
	f := newOptoutFixture(t)
	type writer struct {
		name string
		run  func(id int, email string)
	}
	writers := []writer{
		{"upsert-subscriber overwrite off", func(id int, email string) {
			f.upsert(email, []int{f.segment, f.step}, "confirmed", false)
		}},
		{"upsert-subscriber overwrite on", func(id int, email string) {
			f.upsert(email, []int{f.segment, f.step}, "confirmed", true)
		}},
		{"upsert-subscriber-fill", func(id int, email string) {
			// I11 (the preset import path): the refused new segment row reports the person once; the
			// refused flip of the existing unsubscribed step row is enforced but not reported (D6).
			if out := f.upsertFill(email, []int{f.segment, f.step}, "confirmed"); out.Skipped != 1 {
				t.Errorf("upsert-subscriber-fill: skipped_optout %d, want 1", out.Skipped)
			}
		}},
		{"add-subscribers-to-lists no status", func(id int, email string) {
			if _, err := f.app.core.AddSubscriptionsFlags([]int{id}, []int{f.segment, f.step}, "", core.SessionFlags{}); err != nil {
				t.Fatal(err)
			}
		}},
		{"add-subscribers-to-lists confirmed", func(id int, email string) {
			if _, err := f.app.core.AddSubscriptionsFlags([]int{id}, []int{f.segment, f.step}, "confirmed", core.SessionFlags{}); err != nil {
				t.Fatal(err)
			}
		}},
		{"add-subscribers-to-lists-by-query", func(id int, email string) {
			if _, err := f.app.core.AddSubscriptionsByQuery("", "subscribers.id = "+itoa(id), nil, []int{f.segment, f.step}, "confirmed", "", models.SubscriberFilter{}, false); err != nil {
				t.Fatal(err)
			}
		}},
		{"update-subscriber-with-lists allow resubscribe", func(id int, email string) {
			if _, _, _, err := f.app.core.UpdateSubscriberWithListsReport(id, models.Subscriber{Email: email, Name: email}, []int{f.segment, f.step}, nil, true, false, false, nil, true); err != nil {
				t.Fatal(err)
			}
		}},
		{"update-subscriber-with-lists no resubscribe", func(id int, email string) {
			if _, _, _, err := f.app.core.UpdateSubscriberWithListsReport(id, models.Subscriber{Email: email, Name: email}, []int{f.segment, f.step}, nil, true, false, false, nil, false); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for i, w := range writers {
		email := "w" + itoa(i) + "@acme.test"
		id, _ := f.person(email)
		f.addRowStatus(id, f.step, "unsubscribed")
		f.optOut(id, "acme")
		w.run(id, email)
		if got := f.status(id, f.segment); got != "" {
			t.Errorf("%s: a new marketing row was written (%q)", w.name, got)
		}
		if got := f.status(id, f.step); got != "unsubscribed" {
			t.Errorf("%s: the unsubscribed row was flipped to %q", w.name, got)
		}
		if f.record(id, "acme") == "" {
			t.Errorf("%s: the record was cleared by a non-flagged write", w.name)
		}
	}
	if n := f.violations(); n != 0 {
		t.Fatalf("I15: %d violations", n)
	}
}

// I2 -- a transactional list of the same brand and another brand's list are never refused.
func TestBrandOptout_I2_TransactionalAndOtherBrand(t *testing.T) {
	f := newOptoutFixture(t)
	id, _ := f.person("t@acme.test")
	f.optOut(id, "acme")
	if _, err := f.app.core.AddSubscriptionsFlags([]int{id}, []int{f.txn, f.zeta, f.untagged, f.news}, "confirmed", core.SessionFlags{}); err != nil {
		t.Fatal(err)
	}
	for name, l := range map[string]int{"transactional": f.txn, "zeta": f.zeta, "untagged": f.untagged} {
		if got := f.status(id, l); got != "confirmed" {
			t.Errorf("%s: %q, want confirmed", name, got)
		}
	}
	if got := f.status(id, f.news); got != "" {
		t.Errorf("acme news: %q, want no row", got)
	}
}

// I3 -- own_act passes and clears; a flagged transactional add clears nothing; a flagged ON CONFLICT
// that leaves the row unsubscribed clears nothing; release_final alone neither passes nor clears.
func TestBrandOptout_I3_OwnAct(t *testing.T) {
	f := newOptoutFixture(t)

	// release_final alone: refused, kept.
	rf, _ := f.person("rf@acme.test")
	f.optOut(rf, "acme")
	if _, err := f.app.core.AddSubscriptionsFlags([]int{rf}, []int{f.news}, "confirmed", core.SessionFlags{ReleaseFinal: true}); err != nil {
		t.Fatal(err)
	}
	if f.status(rf, f.news) != "" || f.record(rf, "acme") == "" {
		t.Fatalf("release_final alone: row %q record %q", f.status(rf, f.news), f.record(rf, "acme"))
	}

	// Transactional under own_act: written (never refused), the record stays.
	tx, _ := f.person("tx@acme.test")
	f.optOut(tx, "acme")
	if _, err := f.app.core.AddSubscriptionsFlags([]int{tx}, []int{f.txn}, "confirmed", core.SessionFlags{OwnAct: true}); err != nil {
		t.Fatal(err)
	}
	if f.status(tx, f.txn) != "confirmed" || f.record(tx, "acme") == "" {
		t.Fatalf("own_act on transactional: row %q record %q", f.status(tx, f.txn), f.record(tx, "acme"))
	}

	// ON CONFLICT keeping unsubscribed under own_act: nothing cleared.
	kc, _ := f.person("kc@acme.test")
	f.addRowStatus(kc, f.news, "unsubscribed")
	f.optOut(kc, "acme")
	dbtx := f.db.MustBegin()
	dbtx.MustExec(`SET LOCAL listmonk.own_act = 'true'`)
	dbtx.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status) VALUES ($1, $2, 'confirmed')
		ON CONFLICT (subscriber_id, list_id) DO UPDATE SET status = subscriber_lists.status`, kc, f.news)
	if err := dbtx.Commit(); err != nil {
		t.Fatal(err)
	}
	if f.status(kc, f.news) != "unsubscribed" || f.record(kc, "acme") == "" {
		t.Fatalf("own_act conflict kept unsubscribed: row %q record %q", f.status(kc, f.news), f.record(kc, "acme"))
	}

	// own_act on the newsletter: passes (an unsubscribed row flips) and clears the record.
	if _, err := f.app.core.AddSubscriptionsFlags([]int{kc, rf}, []int{f.news}, "confirmed", core.SessionFlags{OwnAct: true, ReleaseFinal: true}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{kc, rf} {
		if f.status(id, f.news) != "confirmed" || f.record(id, "acme") != "" {
			t.Fatalf("own_act add %d: row %q record %q", id, f.status(id, f.news), f.record(id, "acme"))
		}
	}
	// A cleared person is no longer guarded: a staff add now writes.
	if _, err := f.app.core.AddSubscriptionsFlags([]int{kc}, []int{f.segment}, "confirmed", core.SessionFlags{}); err != nil {
		t.Fatal(err)
	}
	if f.status(kc, f.segment) != "confirmed" {
		t.Fatalf("after own_act, staff add: %q", f.status(kc, f.segment))
	}
	if n := f.violations(); n != 0 {
		t.Fatalf("I15: %d violations", n)
	}
}

// I4 -- the two own-act unsubscribe routes write the record; everything else writes none.
func TestBrandOptout_I4_UnsubscribeRecords(t *testing.T) {
	f := newOptoutFixture(t)

	// Footer / one-click: brand resolves (newsletter campaign) -> 'campaign'.
	a, aUU := f.sub("a@acme.test", f.news, f.step)
	if _, err := f.app.core.UnsubscribeByCampaign(aUU, f.camp("acme news c", f.news), false); err != nil {
		t.Fatal(err)
	}
	if got := f.record(a, "acme"); got != "campaign" {
		t.Fatalf("campaign unsubscribe: record %q", got)
	}

	// A campaign sent from a transactional list of the brand also resolves the brand.
	b, bUU := f.sub("b@acme.test", f.txn, f.news)
	if _, err := f.app.core.UnsubscribeByCampaign(bUU, f.camp("acme receipt c", f.txn), false); err != nil {
		t.Fatal(err)
	}
	if got := f.record(b, "acme"); got != "campaign" {
		t.Fatalf("transactional-list campaign: record %q", got)
	}

	// Untagged campaign and the blocklist branch: nothing.
	c, cUU := f.sub("c@acme.test", f.untagged, f.news)
	if _, err := f.app.core.UnsubscribeByCampaign(cUU, f.camp("untagged c", f.untagged), false); err != nil {
		t.Fatal(err)
	}
	d, dUU := f.sub("d@acme.test", f.news)
	if _, err := f.app.core.UnsubscribeByCampaign(dUU, f.camp("acme news bl", f.news), true); err != nil {
		t.Fatal(err)
	}
	var n int
	f.db.Get(&n, `SELECT COUNT(*) FROM brand_optouts WHERE subscriber_id = ANY($1)`, pq.Array([]int{c, d}))
	if n != 0 {
		t.Fatalf("untagged campaign / blocklist branch wrote %d records", n)
	}

	// Manage Preferences: every existing id, changed or not; an unknown id is a silent no-op.
	e, _ := f.sub("e@acme.test", f.news)
	g, _ := f.sub("g@acme.test")
	if _, err := f.app.core.UnsubscribeBrand([]int{e, g, 99999999}, "acme"); err != nil {
		t.Fatalf("unsubscribe-brand with an unknown id: %v", err)
	}
	if f.record(e, "acme") != "preferences" || f.record(g, "acme") != "preferences" {
		t.Fatalf("unsubscribe-brand: records %q %q", f.record(e, "acme"), f.record(g, "acme"))
	}

	// A second unsubscribe keeps the first record.
	if _, err := f.app.core.UnsubscribeBrand([]int{a}, "acme"); err != nil {
		t.Fatal(err)
	}
	if got := f.record(a, "acme"); got != "campaign" {
		t.Fatalf("second unsubscribe replaced the record: %q", got)
	}
}

// I4b -- the Maintenance orphan cleanup keeps a row-less subscriber with a record.
func TestBrandOptout_I4b_OrphanCleanupKeepsRecords(t *testing.T) {
	f := newOptoutFixture(t)
	keep, _ := f.person("keep@acme.test")
	f.optOut(keep, "acme")
	gone, _ := f.person("gone@acme.test")
	if _, err := f.app.core.DeleteOrphanSubscribers(); err != nil {
		t.Fatal(err)
	}
	var ids []int
	f.db.Select(&ids, `SELECT id FROM subscribers WHERE id = ANY($1) ORDER BY id`, pq.Array([]int{keep, gone}))
	if len(ids) != 1 || ids[0] != keep {
		t.Fatalf("orphan cleanup left %v, want only %d", ids, keep)
	}
}

// I5 -- staff/API unsubscribe, blocklist and hold never write a record.
func TestBrandOptout_I5_NoOtherWriter(t *testing.T) {
	f := newOptoutFixture(t)
	u, _ := f.sub("u@acme.test", f.news)
	bl, _ := f.sub("bl@acme.test", f.news)
	h, _ := f.sub("h@acme.test", f.news)
	if err := f.app.core.UnsubscribeLists([]int{u}, []int{f.news}, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.app.core.BlocklistSubscribers([]int{bl}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.core.HoldSubscriptions([]int{h}, f.news, map[string]any{"reason": "never-engaged", "source": "test", "rule": "r"}, nil, false); err != nil {
		t.Fatal(err)
	}
	var n int
	f.db.Get(&n, `SELECT COUNT(*) FROM brand_optouts`)
	if n != 0 {
		t.Fatalf("%d records written by staff unsubscribe / blocklist / hold", n)
	}
}

// I6 -- never RAISE: a 3-row batch with one refused row commits the other two; a refused conflict
// row's updated_at is unchanged.
func TestBrandOptout_I6_NeverRaises(t *testing.T) {
	f := newOptoutFixture(t)
	a, _ := f.person("a@acme.test")
	b, _ := f.person("b@acme.test")
	c, _ := f.person("c@acme.test")
	f.optOut(b, "acme")
	if _, err := f.app.core.AddSubscriptionsFlags([]int{a, b, c}, []int{f.segment}, "confirmed", core.SessionFlags{}); err != nil {
		t.Fatalf("batch failed: %v", err)
	}
	if f.status(a, f.segment) != "confirmed" || f.status(c, f.segment) != "confirmed" || f.status(b, f.segment) != "" {
		t.Fatalf("batch rows: %q %q %q", f.status(a, f.segment), f.status(b, f.segment), f.status(c, f.segment))
	}

	f.addRowStatus(b, f.step, "unsubscribed")
	var before, after time.Time
	f.db.Get(&before, `SELECT updated_at FROM subscriber_lists WHERE subscriber_id = $1 AND list_id = $2`, b, f.step)
	f.upsert("b@acme.test", []int{f.step}, "confirmed", true)
	f.db.Get(&after, `SELECT updated_at FROM subscriber_lists WHERE subscriber_id = $1 AND list_id = $2`, b, f.step)
	if !after.Equal(before) || f.status(b, f.step) != "unsubscribed" {
		t.Fatalf("refused conflict row: status %q, updated_at %v -> %v", f.status(b, f.step), before, after)
	}
}

// I7 -- brand_optout_refuses agrees with brand_marketing_list_ids over every list.
func TestBrandOptout_I7_AgreesWithBrandSet(t *testing.T) {
	f := newOptoutFixture(t)
	id, _ := f.person("p@acme.test")
	f.optOut(id, "acme")
	var set []int64
	if err := f.db.Get((*pq.Int64Array)(&set), `SELECT brand_marketing_list_ids('acme')`); err != nil {
		t.Fatal(err)
	}
	in := map[int]bool{}
	for _, v := range set {
		in[int(v)] = true
	}
	var lists []int
	f.db.Select(&lists, `SELECT id FROM lists ORDER BY id`)
	for _, l := range lists {
		var refuses bool
		f.db.Get(&refuses, `SELECT brand_optout_refuses($1, $2)`, id, l)
		if refuses != in[l] {
			t.Errorf("list %d: brand_optout_refuses %v, in brand_marketing_list_ids %v", l, refuses, in[l])
		}
	}
	for _, l := range []int{f.news, f.step, f.queue, f.segment} {
		if !in[l] {
			t.Errorf("acme marketing list %d missing from the set", l)
		}
	}
	for _, l := range []int{f.txn, f.zeta, f.untagged} {
		if in[l] {
			t.Errorf("list %d must not be in acme's set", l)
		}
	}

	// I9's function half: a record with no row anywhere refuses the join.
	var reason string
	f.db.Get(&reason, `SELECT COALESCE(join_refusal($1, 'acme'), '')`, id)
	if reason != "brand_optout" {
		t.Fatalf("join_refusal for a record with no rows: %q", reason)
	}
}

// I11 (bulk and form) -- the reported counts equal D6's set: a new row refused. A list the person
// is already on (re-sent by the form, or an unsubscribed row flipped) reports nothing, nor does a
// blocklisted person, nor an explicit unsubscribed add.
func TestBrandOptout_I11_ReportedCounts(t *testing.T) {
	f := newOptoutFixture(t)
	ok, _ := f.person("ok@acme.test")
	out, _ := f.person("out@acme.test")
	flip, _ := f.person("flip@acme.test")
	bl, _ := f.person("bl@acme.test")
	f.optOut(out, "acme")
	f.optOut(flip, "acme")
	f.addRowStatus(flip, f.segment, "unsubscribed")
	f.optOut(bl, "acme")
	f.db.MustExec(`UPDATE subscribers SET status = 'blocklisted' WHERE id = $1`, bl)

	n, err := f.app.core.AddSubscriptionsFlags([]int{ok, out, flip, bl}, []int{f.segment, f.news}, "confirmed", core.SessionFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 { // out (both lists) and flip (news is new); bl and ok never
		t.Fatalf("bulk add by ids: skipped_optout %d, want 2", n)
	}
	if n, _ := f.app.core.AddSubscriptionsFlags([]int{out}, []int{f.queue}, "unsubscribed", core.SessionFlags{}); n != 0 {
		t.Fatalf("an unsubscribed add reported %d", n)
	}
	if n, _ := f.app.core.AddSubscriptionsFlags([]int{out}, []int{f.queue}, "confirmed", core.SessionFlags{OwnAct: true}); n != 0 {
		t.Fatalf("an own_act add reported %d", n)
	}

	// By query: out2 has no row on step; ok2 none.
	out2, _ := f.person("out2@acme.test")
	ok2, _ := f.person("ok2@acme.test")
	f.optOut(out2, "acme")
	n, err = f.app.core.AddSubscriptionsByQuery("", "subscribers.id IN ("+itoa(out2)+","+itoa(ok2)+","+itoa(bl)+")", nil, []int{f.step}, "", "", models.SubscriberFilter{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("bulk add by query: skipped_optout %d, want 1", n)
	}

	// The form: re-sending lists the person is already on reports nothing; a new marketing list is
	// reported; a transactional one is not.
	form, _ := f.person("form@acme.test")
	f.addRowStatus(form, f.step, "unsubscribed")
	f.optOut(form, "acme")
	_, _, skipped, err := f.app.core.UpdateSubscriberWithListsReport(form, models.Subscriber{Email: "form@acme.test", Name: "Form"}, []int{f.step}, nil, false, true, false, nil, false)
	if err != nil || len(skipped) != 0 {
		t.Fatalf("form re-send: skipped %v err %v", skipped, err)
	}
	_, _, skipped, err = f.app.core.UpdateSubscriberWithListsReport(form, models.Subscriber{Email: "form@acme.test", Name: "Form"}, []int{f.step, f.segment, f.txn}, nil, false, true, false, nil, false)
	if err != nil || len(skipped) != 1 || skipped[0] != f.segment {
		t.Fatalf("form new list: skipped %v err %v, want [%d]", skipped, err, f.segment)
	}
	if f.status(form, f.txn) == "" {
		t.Fatal("the transactional list was not added")
	}
	// A blocklisted person on the form reports nothing.
	_, _, skipped, err = f.app.core.UpdateSubscriberWithListsReport(bl, models.Subscriber{Email: "bl@acme.test", Name: "B"}, []int{f.queue}, nil, false, true, false, nil, false)
	if err != nil || len(skipped) != 0 {
		t.Fatalf("blocklisted form: skipped %v err %v", skipped, err)
	}
	if n := f.violations(); n != 0 {
		t.Fatalf("I15: %d violations", n)
	}
}

// I15 -- the consistency invariant over a mixed history: own unsubscribes, staff re-adds, an own
// re-subscribe, a list deleted under a sheet-only person.
func TestBrandOptout_I15_NoRecordBesideALiveRow(t *testing.T) {
	f := newOptoutFixture(t)
	p, pUU := f.sub("p@acme.test", f.news, f.step)
	q, _ := f.sub("q@acme.test", f.news)
	if _, err := f.app.core.UnsubscribeByCampaign(pUU, f.camp("c", f.news), false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.core.UnsubscribeBrand([]int{q}, "acme"); err != nil {
		t.Fatal(err)
	}
	// Staff re-add attempts.
	f.app.core.AddSubscriptionsFlags([]int{p, q}, []int{f.news, f.step, f.segment}, "confirmed", core.SessionFlags{})
	f.upsert("p@acme.test", []int{f.news, f.queue}, "confirmed", true)
	if n := f.violations(); n != 0 {
		t.Fatalf("after staff re-adds: %d violations", n)
	}
	// A sheet list holding only an unsubscribed row is deleted: the record survives.
	sheet := f.list("acme sheet", "private", "brand:acme")
	f.addRowStatus(q, sheet, "unsubscribed")
	f.db.MustExec(`DELETE FROM lists WHERE id = $1`, sheet)
	if f.record(q, "acme") == "" {
		t.Fatal("deleting a list erased the record")
	}
	// q's own re-subscribe clears and confirms.
	if _, err := f.app.core.AddSubscriptionsFlags([]int{q}, []int{f.news}, "confirmed", core.SessionFlags{OwnAct: true}); err != nil {
		t.Fatal(err)
	}
	if f.record(q, "acme") != "" || f.status(q, f.news) != "confirmed" {
		t.Fatalf("own re-subscribe: record %q row %q", f.record(q, "acme"), f.status(q, f.news))
	}
	if n := f.violations(); n != 0 {
		t.Fatalf("final: %d violations", n)
	}
}
