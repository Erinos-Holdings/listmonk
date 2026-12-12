package main

// Fork (integrations listmonk/IMPORT-SHEET-SPEC) -- I7 to I14 through the real router (bpFixture,
// brands_db_test.go: real sessions, the production route wiring and in-handler checks).
// LISTMONK_TEST_PG opt-in. Fixture names are acme.test / zeta.test / example.test only.

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/subimporter"
)

type sheetFixture struct {
	*bpFixture
}

func newSheetFixture(t *testing.T) *sheetFixture {
	t.Helper()
	f := &sheetFixture{bpFixture: newBPFixture(t)}
	f.brandRow("acme", "Acme <hello@acme.test>", "")
	f.brandRow("zeta", "Zeta <hello@zeta.test>", "")
	f.h.app.db = f.h.db
	return f
}

// sheetPost posts the sheet preview (hash "") or confirm (hash given, "-" = none) request.
func sheetPost(cl *twofaClient, path string, params map[string]any, file, hash string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	p, _ := json.Marshal(params)
	w.WriteField("params", string(p))
	fw, _ := w.CreateFormFile("file", "people.csv")
	fw.Write([]byte(file))
	if hash != "" && hash != "-" {
		w.WriteField("content_hash", hash)
	}
	w.Close()
	return cl.do(http.MethodPost, path, w.FormDataContentType(), buf.String())
}

func sheetPreviewReq(cl *twofaClient, params map[string]any, file string) *httptest.ResponseRecorder {
	return sheetPost(cl, "/api/import/subscribers/sheet/preview", params, file, "")
}

func sheetConfirmReq(cl *twofaClient, params map[string]any, file string) *httptest.ResponseRecorder {
	return sheetPost(cl, "/api/import/subscribers/sheet", params, file, subimporter.ContentHash([]byte(file)))
}

type sheetPrevList struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Already       int    `json:"already"`
	WillAdd       int    `json:"will_add"`
	SkippedOptout int    `json:"skipped_optout"`
}

type sheetPrev struct {
	ContentHash        string          `json:"content_hash"`
	Rows               int             `json:"rows"`
	Subscribers        int             `json:"subscribers"`
	New                *int            `json:"new"`
	Existing           *int            `json:"existing"`
	Blocklisted        *int            `json:"blocklisted"`
	WillFillName       int             `json:"will_fill_name"`
	WillFillLang       int             `json:"will_fill_lang"`
	Lists              []sheetPrevList `json:"lists"`
	WillBlocklist      *int            `json:"will_blocklist"`
	AlreadyBlocklisted *int            `json:"already_blocklisted"`
	raw                map[string]any
}

func (f *sheetFixture) preview(what string, cl *twofaClient, params map[string]any, file string) sheetPrev {
	f.h.t.Helper()
	data := f.ok(what, sheetPreviewReq(cl, params, file))
	var p sheetPrev
	if err := json.Unmarshal(data, &p); err != nil {
		f.h.t.Fatal(err)
	}
	json.Unmarshal(data, &p.raw)
	return p
}

// confirm posts the confirm and waits for the import to finish; the finished status is returned
// and the importer cleared (as the page's Done button does).
func (f *sheetFixture) confirm(what string, cl *twofaClient, params map[string]any, file string) subimporter.Status {
	f.h.t.Helper()
	f.ok(what, sheetConfirmReq(cl, params, file))
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st := f.h.app.importer.GetStats()
		if st.Status == subimporter.StatusFinished || st.Status == subimporter.StatusFailed {
			if st.Status == subimporter.StatusFailed {
				f.h.t.Fatalf("%s: import failed: %s", what, f.h.app.importer.GetLogs())
			}
			f.h.app.importer.Stop()
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.h.t.Fatalf("%s: import did not finish", what)
	return subimporter.Status{}
}

func (f *sheetFixture) person(email, name, attribs string) int {
	f.h.t.Helper()
	var id int
	if err := f.h.db.Get(&id, `INSERT INTO subscribers (uuid, email, name, attribs) VALUES (gen_random_uuid(), $1, $2, $3::JSONB) RETURNING id`, email, name, attribs); err != nil {
		f.h.t.Fatal(err)
	}
	return id
}

func (f *sheetFixture) member(sub, list int, status string) {
	f.h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status) VALUES ($1, $2, $3)`, sub, list, status)
}

func (f *sheetFixture) rowStatus(sub, list int) string {
	var st []string
	f.h.db.Select(&st, `SELECT status::TEXT FROM subscriber_lists WHERE subscriber_id = $1 AND list_id = $2`, sub, list)
	if len(st) == 0 {
		return ""
	}
	return st[0]
}

// sub is one person's stored name, attribs text, status ("" when absent).
func (f *sheetFixture) sub(email string) (name, attribs, status string) {
	f.h.db.QueryRow(`SELECT name, attribs::TEXT, status FROM subscribers WHERE email = $1`, email).Scan(&name, &attribs, &status)
	return
}

// state is every subscriber, membership and list row, timestamps included.
func (f *sheetFixture) state() string {
	f.h.t.Helper()
	var a, b, c string
	f.h.db.Get(&a, `SELECT COALESCE(string_agg(id || '|' || email || '|' || name || '|' || attribs::TEXT || '|' || status || '|' || updated_at, ';' ORDER BY id), '') FROM subscribers`)
	f.h.db.Get(&b, `SELECT COALESCE(string_agg(subscriber_id || '/' || list_id || '/' || status || '/' || updated_at || '/' || COALESCE(confirmed_at::TEXT, ''), ';' ORDER BY subscriber_id, list_id), '') FROM subscriber_lists`)
	f.h.db.Get(&c, `SELECT COALESCE(string_agg(id || '|' || name || '|' || updated_at, ';' ORDER BY id), '') FROM lists`)
	return a + "#" + b + "#" + c
}

func (f *sheetFixture) noSession(what string) {
	f.h.t.Helper()
	if st := f.h.app.importer.GetStats(); st.Status != subimporter.StatusNone || st.StartedBy != 0 {
		f.h.t.Fatalf("%s: an importer session was started: %+v", what, st)
	}
}

func subParams(lists ...int) map[string]any {
	return map[string]any{"mode": "subscribe", "subscription_status": "confirmed", "lists": lists, "backfill": true}
}

// I7 -- the preview writes nothing (subscriber, membership and list rows identical) and starts no
// session, in both modes.
func TestSheetPreviewWritesNothing(t *testing.T) {
	f := newSheetFixture(t)
	l := f.sqlList("Acme news", "brand:acme")
	p := f.person("old@acme.test", "", `{}`)
	f.member(p, l, "unsubscribed")
	b := f.person("blk@acme.test", "Blk", `{}`)
	f.h.db.MustExec(`UPDATE subscribers SET status = 'blocklisted' WHERE id = $1`, b)
	file := "email,name,lang\nold@acme.test,Old Name,fr\nnew@acme.test,New,de\nblk@acme.test,,\n"

	before := f.state()
	pv := f.preview("subscribe preview", f.admin, subParams(l), file)
	if pv.Subscribers != 3 || pv.ContentHash != subimporter.ContentHash([]byte(file)) {
		t.Fatalf("preview %+v", pv)
	}
	bl := map[string]any{"mode": "blocklist", "lists": []int{}}
	f.preview("blocklist preview", f.admin, bl, file)
	if got := f.state(); got != before {
		t.Fatalf("the preview wrote:\n%s\n->\n%s", before, got)
	}
	f.noSession("preview")
}

// I8 -- a confirm whose content_hash does not match the bytes is a 400 and starts no session.
func TestSheetConfirmHashMismatch(t *testing.T) {
	f := newSheetFixture(t)
	l := f.sqlList("Acme news", "brand:acme")
	file := "email,name,lang\nnew@acme.test,New,de\n"
	before := f.state()
	for what, hash := range map[string]string{
		"wrong hash":   subimporter.ContentHash([]byte(file + "x")),
		"missing hash": "-",
	} {
		rec := sheetPost(f.admin, "/api/import/subscribers/sheet", subParams(l), file, hash)
		f.wantErr(what, rec, http.StatusBadRequest, "import.preset.hashMismatch")
		f.noSession(what)
	}
	// A file with no valid row, correctly hashed, is refused before a session starts (D3).
	empty := "email,name,lang\nnot-an-email,A,en\n,B,\n"
	rec := sheetPost(f.admin, "/api/import/subscribers/sheet", subParams(l), empty, subimporter.ContentHash([]byte(empty)))
	f.wantErr("no valid row", rec, http.StatusBadRequest, "import.preset.noRows")
	f.noSession("no valid row")
	if got := f.state(); got != before {
		t.Fatalf("a refused confirm wrote:\n%s\n->\n%s", before, got)
	}
}

// I9 -- full-access confirm fills and never overwrites.
func TestSheetConfirmFillsNeverOverwrites(t *testing.T) {
	f := newSheetFixture(t)
	l := f.sqlList("Acme news", "brand:acme")
	real := f.person("real@acme.test", "Real Person", `{"lang":"fr","shop_links":["a"],"x":1}`)
	f.member(real, l, "unsubscribed")
	f.person("john.smith@acme.test", "John Smith", `{"lang":"it"}`)
	f.person("empty@acme.test", "", `{}`)
	f.person("nolang@acme.test", "N", `{"x":"y","lang":""}`)
	file := "email,name,lang\n" +
		"real@acme.test,File Name,en\n" +
		"john.smith@acme.test,,\n" +
		"empty@acme.test,Filled Empty,de\n" +
		"nolang@acme.test,,it\n" +
		"new@acme.test,New Person,es\n" +
		"bare@acme.test,,\n"
	f.confirm("confirm", f.admin, subParams(l), file)

	if name, a, _ := f.sub("real@acme.test"); name != "Real Person" || a != `{"x": 1, "lang": "fr", "shop_links": ["a"]}` {
		t.Fatalf("a real name, a stored lang or another key changed: %q %s", name, a)
	}
	if f.rowStatus(real, l) != "unsubscribed" {
		t.Fatalf("an unsubscribed membership changed: %s", f.rowStatus(real, l))
	}
	if name, a, _ := f.sub("john.smith@acme.test"); name != "John Smith" || a != `{"lang": "it"}` {
		t.Fatalf("a placeholder-equal real name changed under a blank file name: %q %s", name, a)
	}
	if name, a, _ := f.sub("empty@acme.test"); name != "Filled Empty" || a != `{"lang": "de"}` {
		t.Fatalf("an empty name and missing lang must fill: %q %s", name, a)
	}
	if name, a, _ := f.sub("nolang@acme.test"); name != "N" || a != `{"x": "y", "lang": "it"}` {
		t.Fatalf("a blank lang must fill, other keys kept: %q %s", name, a)
	}
	if name, a, st := f.sub("new@acme.test"); name != "New Person" || a != `{"lang": "es"}` || st != "enabled" {
		t.Fatalf("new person: %q %s %s", name, a, st)
	}
	if name, a, _ := f.sub("bare@acme.test"); name != "" || a != `{}` {
		t.Fatalf("new person without name or lang: %q %s", name, a)
	}
	if n := f.count(`SELECT COUNT(*) FROM subscribers WHERE jsonb_typeof(attribs) <> 'object'`); n != 0 {
		t.Fatalf("%d subscribers with non-object attribs", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM subscriber_lists sl JOIN subscribers s ON s.id = sl.subscriber_id WHERE sl.list_id = $1 AND s.email IN ('new@acme.test','bare@acme.test','empty@acme.test') AND sl.status = 'confirmed'`, l); n != 3 {
		t.Fatalf("new memberships: %d want 3", n)
	}
}

// I10 -- brand-scoped preview: blocklist mode and an out-of-scope list are 403; no new, existing
// or blocklisted; nothing filled.
func TestSheetScopedPreview(t *testing.T) {
	f := newSheetFixture(t)
	a := f.sqlList("ACME Sheet", "brand:acme")
	z := f.sqlList("ZETA Sheet", "brand:zeta")
	megan, _ := f.brandRoleUser("megan", []string{"campaigns:get"}, grant("acme", auth.BrandLevelManage))
	plain, _ := f.brandRoleUser("plain", []string{"campaigns:get"})
	f.person("old@acme.test", "", `{}`)
	b := f.person("blk@acme.test", "Blocked Person", `{}`)
	f.h.db.MustExec(`UPDATE subscribers SET status = 'blocklisted' WHERE id = $1`, b)
	file := "email,name,lang\nold@acme.test,Old,fr\nblk@acme.test,B,\nnew@acme.test,New,\n"

	f.wantErr("blocklist", sheetPreviewReq(megan, map[string]any{"mode": "blocklist", "lists": []int{a}}, file),
		http.StatusForbidden, "import.brandScopeSubscribeOnly")
	for what, lists := range map[string][]int{"outside scope": {a, z}, "only outside": {z}, "no list": {}} {
		f.wantErr(what, sheetPreviewReq(megan, subParams(lists...), file), http.StatusForbidden,
			"globals.messages.permissionDenied", "name", "lists")
	}
	if rec := sheetPreviewReq(plain, subParams(a), file); rec.Code != http.StatusForbidden {
		t.Fatalf("no grant: %d", rec.Code)
	}

	pv := f.preview("scoped preview", megan, subParams(a), file)
	for _, k := range []string{"new", "existing", "blocklisted"} {
		if _, has := pv.raw[k]; has {
			t.Fatalf("a scoped preview carries %q: %v", k, pv.raw)
		}
	}
	if pv.WillFillName != 0 || pv.WillFillLang != 0 {
		t.Fatalf("a scoped preview fills: %+v", pv)
	}
	// will_add includes the blocklisted person (an unsubscribed row), so nothing leaks by subtraction.
	if len(pv.Lists) != 1 || pv.Lists[0].ID != a || pv.Lists[0].Already != 0 || pv.Lists[0].WillAdd != 3 {
		t.Fatalf("scoped lists %+v", pv.Lists)
	}
	// The same file previewed with full access does carry them.
	full := f.preview("full preview", f.admin, subParams(a), file)
	if full.New == nil || *full.New != 1 || *full.Existing != 2 || *full.Blocklisted != 1 || full.WillFillName != 1 || full.WillFillLang != 1 {
		t.Fatalf("full preview %+v", full)
	}
}

// I10 -- brand-scoped confirm: the same 403s, and an existing person's name and attributes are
// byte-identical afterwards (the stock statement with overwrites off).
func TestSheetScopedConfirm(t *testing.T) {
	f := newSheetFixture(t)
	a := f.sqlList("ACME Sheet", "brand:acme")
	z := f.sqlList("ZETA Sheet", "brand:zeta")
	megan, meganID := f.brandRoleUser("megan", []string{"campaigns:get"}, grant("acme", auth.BrandLevelManage))
	f.person("old@acme.test", "", `{"k": "v"}`)
	f.person("named@acme.test", "Named", `{"lang": "fr", "shop_links": ["s"]}`)
	file := "email,name,lang\nold@acme.test,New Name,de\nnamed@acme.test,Other,it\nnew@acme.test,New,es\n"

	before := f.state()
	bl := map[string]any{"mode": "blocklist", "lists": []int{a}}
	f.wantErr("blocklist", sheetConfirmReq(megan, bl, file), http.StatusForbidden, "import.brandScopeSubscribeOnly")
	f.wantErr("outside scope", sheetConfirmReq(megan, subParams(a, z), file), http.StatusForbidden,
		"globals.messages.permissionDenied", "name", "lists")
	if got := f.state(); got != before {
		t.Fatal("a refused scoped confirm wrote")
	}
	f.noSession("refused scoped confirm")

	_, oldA, _ := f.sub("old@acme.test")
	_, namedA, _ := f.sub("named@acme.test")
	params := subParams(a)
	params["overwrite"], params["overwrite_userinfo"] = true, true
	st := f.confirm("scoped confirm", megan, params, file)
	if st.Imported != 3 || st.StartedBy != meganID {
		t.Fatalf("status %+v", st)
	}
	if name, at, _ := f.sub("old@acme.test"); name != "" || at != oldA {
		t.Fatalf("scoped confirm changed an existing person: %q %s (was %s)", name, at, oldA)
	}
	if name, at, _ := f.sub("named@acme.test"); name != "Named" || at != namedA {
		t.Fatalf("scoped confirm changed an existing person: %q %s (was %s)", name, at, namedA)
	}
	if name, at, _ := f.sub("new@acme.test"); name != "New" || at != `{"lang": "es"}` {
		t.Fatalf("new person: %q %s", name, at)
	}
}

// I10b -- full-access blocklist mode through the sheet: new addresses created blocklisted, an
// existing person blocklisted with every membership unsubscribed, no list needed, named lists
// ignored; the preview's will_blocklist and already_blocklisted match.
func TestSheetConfirmBlocklist(t *testing.T) {
	f := newSheetFixture(t)
	l1 := f.sqlList("Acme news", "brand:acme")
	l2 := f.sqlList("Zeta news", "brand:zeta")
	p := f.person("p@acme.test", "P", `{}`)
	f.member(p, l1, "confirmed")
	f.member(p, l2, "unconfirmed")
	b := f.person("b@acme.test", "B", `{}`)
	f.h.db.MustExec(`UPDATE subscribers SET status = 'blocklisted' WHERE id = $1`, b)
	file := "email,name,lang\np@acme.test,P,\nb@acme.test,,\nn@acme.test,N,fr\n"

	pv := f.preview("blocklist preview, no lists", f.admin, map[string]any{"mode": "blocklist", "lists": []int{}}, file)
	if pv.WillBlocklist == nil || *pv.WillBlocklist != 2 || *pv.AlreadyBlocklisted != 1 || len(pv.Lists) != 0 {
		t.Fatalf("blocklist preview %+v", pv)
	}
	before := f.count(`SELECT COUNT(*) FROM subscribers WHERE email IN ('p@acme.test','b@acme.test','n@acme.test') AND status = 'blocklisted'`)

	st := f.confirm("blocklist confirm naming a list", f.admin, map[string]any{"mode": "blocklist", "lists": []int{l1}}, file)
	if st.Imported != 3 {
		t.Fatalf("status %+v", st)
	}
	after := f.count(`SELECT COUNT(*) FROM subscribers WHERE email IN ('p@acme.test','b@acme.test','n@acme.test') AND status = 'blocklisted'`)
	if after != 3 || after-before != *pv.WillBlocklist {
		t.Fatalf("blocklisted %d -> %d, preview said %d", before, after, *pv.WillBlocklist)
	}
	if f.rowStatus(p, l1) != "unsubscribed" || f.rowStatus(p, l2) != "unsubscribed" {
		t.Fatalf("memberships: %s %s", f.rowStatus(p, l1), f.rowStatus(p, l2))
	}
	if n := f.count(`SELECT COUNT(*) FROM subscriber_lists sl JOIN subscribers s ON s.id = sl.subscriber_id WHERE s.email = 'n@acme.test'`); n != 0 {
		t.Fatalf("a named list was not ignored: %d memberships for the new address", n)
	}

	// No list at all.
	f.confirm("blocklist confirm, no lists", f.admin, map[string]any{"mode": "blocklist"}, "email,name,lang\nq@acme.test,,\n")
	if _, _, st := f.sub("q@acme.test"); st != "blocklisted" {
		t.Fatalf("no-list blocklist: %s", st)
	}
}

// I10c -- subscribe mode: every D8 count equals what the rows show after the import.
func TestSheetPreviewMatchesConfirm(t *testing.T) {
	f := newSheetFixture(t)
	l1 := f.sqlList("Acme news", "brand:acme")
	l2 := f.sqlList("Acme other", "brand:acme")
	e1 := f.person("e1@acme.test", "", `{}`)
	f.member(e1, l1, "unsubscribed")
	e2 := f.person("e2@acme.test", "Real", `{"lang":"fr"}`)
	f.member(e2, l2, "confirmed")
	b := f.person("blk@acme.test", "Blk", `{}`)
	f.h.db.MustExec(`UPDATE subscribers SET status = 'blocklisted' WHERE id = $1`, b)
	f.person("pat.doe@acme.test", "Pat Doe", `{"lang":"de"}`)
	f.person("e5@acme.test", "", `{"lang":""}`)
	emails := []string{"e1@acme.test", "e2@acme.test", "blk@acme.test", "pat.doe@acme.test", "e5@acme.test", "n1@acme.test", "n2@acme.test"}
	file := "email,name,lang\n" +
		"e1@acme.test,Eve One,fr\n" +
		"e2@acme.test,Other,en\n" +
		"blk@acme.test,,it\n" +
		"pat.doe@acme.test,Patricia Doe,\n" +
		"e5@acme.test,,\n" +
		"n1@acme.test,N One,de\n" +
		"n2@acme.test,,\n"

	type rec struct {
		exists      bool
		name, lang  string
		status      string
		memberships map[int]bool
	}
	read := func() map[string]rec {
		out := map[string]rec{}
		for _, e := range emails {
			var r rec
			r.memberships = map[int]bool{}
			if err := f.h.db.QueryRow(`SELECT name, COALESCE(attribs->>'lang', ''), status FROM subscribers WHERE email = $1`, e).Scan(&r.name, &r.lang, &r.status); err == nil {
				r.exists = true
				var ls []int
				f.h.db.Select(&ls, `SELECT sl.list_id FROM subscriber_lists sl JOIN subscribers s ON s.id = sl.subscriber_id WHERE s.email = $1`, e)
				for _, x := range ls {
					r.memberships[x] = true
				}
			}
			out[e] = r
		}
		return out
	}

	pre := read()
	pv := f.preview("preview", f.admin, subParams(l1, l2), file)
	f.confirm("confirm", f.admin, subParams(l1, l2), file)
	post := read()

	var nNew, nExisting, nBlocked, fillName, fillLang int
	already := map[int]int{}
	added := map[int]int{}
	for _, e := range emails {
		a, z := pre[e], post[e]
		if a.exists {
			nExisting++
		} else {
			nNew++
		}
		if z.status == "blocklisted" {
			nBlocked++
		}
		if a.exists && a.name != z.name {
			fillName++
		}
		if a.exists && a.lang != z.lang {
			fillLang++
		}
		for _, l := range []int{l1, l2} {
			if a.memberships[l] {
				already[l]++
			} else if z.memberships[l] {
				added[l]++
			}
		}
	}
	if pv.New == nil || *pv.New != nNew || *pv.Existing != nExisting || *pv.Blocklisted != nBlocked {
		t.Fatalf("new/existing/blocklisted %v/%v/%v, rows show %d/%d/%d", *pv.New, *pv.Existing, *pv.Blocklisted, nNew, nExisting, nBlocked)
	}
	if pv.WillFillName != fillName || pv.WillFillLang != fillLang {
		t.Fatalf("will_fill_name %d will_fill_lang %d, rows show %d %d", pv.WillFillName, pv.WillFillLang, fillName, fillLang)
	}
	if fillName != 2 || fillLang != 2 {
		t.Fatalf("fixture: fills %d %d want 2 2", fillName, fillLang)
	}
	if len(pv.Lists) != 2 {
		t.Fatalf("lists %+v", pv.Lists)
	}
	for _, pl := range pv.Lists {
		if pl.Already != already[pl.ID] || pl.WillAdd != added[pl.ID] {
			t.Fatalf("list %d: already %d will_add %d, rows show %d %d", pl.ID, pl.Already, pl.WillAdd, already[pl.ID], added[pl.ID])
		}
	}
}

// I11 -- a step list and a journey-locked list are refused on the preview AND the confirm.
func TestSheetListRefusals(t *testing.T) {
	l := newLockFixture(t)
	l.h.app.db = l.h.db
	file := "email,name,lang\nimp@example.test,Imp,\n"
	before := l.state()
	for _, path := range []string{"/api/import/subscribers/sheet/preview", "/api/import/subscribers/sheet"} {
		hash := subimporter.ContentHash([]byte(file))
		l.wantErr(path+" step list", sheetPost(l.mkt, path, subParams(l.plain, l.step), file, hash),
			http.StatusBadRequest, "lists.noPurchaseManualAdd", "name", "Acme No purchase 2 days")
		l.refusedName(path+" journey-locked list", sheetPost(l.mkt, path, subParams(l.plain, l.fo), file, hash), "Acme first order", before)
	}
	if got := l.state(); got != before {
		t.Fatal("a refused request wrote")
	}
	if st := l.h.app.importer.GetStats().Status; st != subimporter.StatusNone {
		t.Fatalf("a refused request started a session: %s", st)
	}
}

// I12 -- overwrite, overwrite_userinfo, overwrite_subscription_status and merge in the sheet
// params change nothing.
func TestSheetParamsCannotOverwrite(t *testing.T) {
	f := newSheetFixture(t)
	l := f.sqlList("Acme news", "brand:acme")
	p := f.person("keep@acme.test", "Keep", `{"lang":"fr","k":"v"}`)
	f.member(p, l, "unsubscribed")
	params := subParams(l)
	params["overwrite"] = true
	params["overwrite_userinfo"] = true
	params["overwrite_subscription_status"] = true
	params["merge"] = ""
	params["Merge"] = "overwrite"
	_, before, _ := f.sub("keep@acme.test")
	f.confirm("confirm with overwrite params", f.admin, params, "email,name,lang\nkeep@acme.test,,en\n")
	if name, a, _ := f.sub("keep@acme.test"); name != "Keep" || a != before {
		t.Fatalf("overwrite params honored: %q %s (was %s)", name, a, before)
	}
	if f.rowStatus(p, l) != "unsubscribed" {
		t.Fatalf("overwrite_subscription_status honored: %s", f.rowStatus(p, l))
	}
}

// I13 -- an opted-out person is not added to the brand's marketing list by a sheet confirm; with
// one list the preview's skipped_optout equals the finished import's; a blocklisted person with an
// opt-out record is counted by neither.
func TestSheetOptoutPreviewMatchesImport(t *testing.T) {
	f := newSheetFixture(t)
	a := f.sqlList("ACME Sheet", "brand:acme")
	out := f.person("out@acme.test", "Out", `{}`)
	f.h.db.MustExec(`INSERT INTO brand_optouts (subscriber_id, brand, source) VALUES ($1, 'acme', 'campaign')`, out)
	blk := f.person("blk@acme.test", "Blk", `{}`)
	f.h.db.MustExec(`UPDATE subscribers SET status = 'blocklisted' WHERE id = $1`, blk)
	f.h.db.MustExec(`INSERT INTO brand_optouts (subscriber_id, brand, source) VALUES ($1, 'acme', 'campaign')`, blk)
	f.person("old@acme.test", "Old", `{}`)
	file := "email,name,lang\nout@acme.test,,\nblk@acme.test,,\nold@acme.test,,\nnew@acme.test,New,\n"

	unsub := subParams(a)
	unsub["subscription_status"] = "unsubscribed"
	if pv := f.preview("unsubscribed-status preview", f.admin, unsub, file); pv.Lists[0].SkippedOptout != 0 {
		t.Fatalf("an unsubscribed-status import refuses nobody: %+v", pv.Lists)
	}
	pv := f.preview("preview", f.admin, subParams(a), file)
	st := f.confirm("confirm", f.admin, subParams(a), file)
	if pv.Lists[0].SkippedOptout != 1 || st.SkippedOptout != pv.Lists[0].SkippedOptout {
		t.Fatalf("preview skipped_optout %d, import %d (want 1 each)", pv.Lists[0].SkippedOptout, st.SkippedOptout)
	}
	if f.rowStatus(out, a) != "" {
		t.Fatalf("the opted-out person was added: %s", f.rowStatus(out, a))
	}
	if got := f.rowStatus(blk, a); got != "unsubscribed" {
		t.Fatalf("blocklisted person's row: %q", got)
	}
	if pv.Lists[0].WillAdd != 3 || f.count(`SELECT COUNT(*) FROM subscriber_lists WHERE list_id = $1`, a) != 3 {
		t.Fatalf("will_add %d, rows %d", pv.Lists[0].WillAdd, f.count(`SELECT COUNT(*) FROM subscriber_lists WHERE list_id = $1`, a))
	}
}

// I14 -- a sheet session started with the not-new flag writes no confirmed_at (no welcome); the
// same import without it does (the contrast proves the flag is what suppresses it).
func TestSheetBackfill(t *testing.T) {
	f := newSheetFixture(t)
	l := f.sqlList("Acme news", "brand:acme")
	f.confirm("backfill", f.admin, subParams(l), "email,name,lang\nold1@acme.test,A,\nold2@acme.test,B,fr\n")
	if n := f.count(`SELECT COUNT(*) FROM subscriber_lists WHERE list_id = $1 AND confirmed_at IS NOT NULL`, l); n != 0 {
		t.Fatalf("%d memberships stamped confirmed_at under backfill", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM subscriber_lists WHERE list_id = $1 AND status = 'confirmed'`, l); n != 2 {
		t.Fatalf("memberships %d", n)
	}
	live := subParams(l)
	live["backfill"] = false
	f.confirm("not backfill", f.admin, live, "email,name,lang\nfresh@acme.test,F,\n")
	if n := f.count(`SELECT COUNT(*) FROM subscriber_lists WHERE list_id = $1 AND confirmed_at IS NOT NULL`, l); n != 1 {
		t.Fatalf("a live import stamped %d (want 1)", n)
	}
}

// The template (D7) comes from the parser's own set and is behind importAccess. (/api/config's
// import_sheet.headers is read after release, gate G4: this harness cannot serve that route.)
func TestSheetTemplateRoute(t *testing.T) {
	f := newSheetFixture(t)
	plain, _ := f.brandRoleUser("plain", []string{"campaigns:get"})
	megan, _ := f.brandRoleUser("megan", []string{"campaigns:get"}, grant("acme", auth.BrandLevelManage))
	if rec := plain.do(http.MethodGet, "/api/import/subscribers/sheet/template", "", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("no grant: %d", rec.Code)
	}
	rec := megan.do(http.MethodGet, "/api/import/subscribers/sheet/template", "", "")
	if rec.Code != http.StatusOK || rec.Body.String() != string(subimporter.SheetTemplate()) ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), subimporter.SheetTemplateName) ||
		!strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("template: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	if !strings.HasSuffix(strings.TrimSpace(rec.Body.String()), "email,name,lang") {
		t.Fatalf("template line: %q", rec.Body.String())
	}
}
