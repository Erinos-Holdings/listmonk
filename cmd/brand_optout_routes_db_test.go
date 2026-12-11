package main

// Fork (brand opt-out guard) -- integrations listmonk/BRAND-OPTOUT-GUARD-SPEC I4c, I10, I11 (import),
// I12 and I13 through the real router (bpFixture, brands_db_test.go: real sessions, real API
// tokens, the production pm() wiring). LISTMONK_TEST_PG opt-in. Fixture names are acme.test /
// zeta.test only.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/knadh/listmonk/internal/auth"
)

type routeOptoutFixture struct {
	*bpFixture
}

func newRouteOptoutFixture(t *testing.T) *routeOptoutFixture {
	f := &routeOptoutFixture{bpFixture: newBPFixture(t)}
	f.brandRow("acme", "Acme <hello@acme.test>", "")
	f.brandRow("zeta", "Zeta <hello@zeta.test>", "")
	return f
}

func (f *routeOptoutFixture) person(email string) int {
	f.h.t.Helper()
	var id int
	if err := f.h.db.Get(&id, `INSERT INTO subscribers (uuid, email, name) VALUES (gen_random_uuid(), $1, 'Old') RETURNING id`, email); err != nil {
		f.h.t.Fatal(err)
	}
	return id
}

func (f *routeOptoutFixture) optOut(sub int, brand string) {
	f.h.db.MustExec(`INSERT INTO brand_optouts (subscriber_id, brand, source) VALUES ($1, $2, 'campaign')`, sub, brand)
}

func (f *routeOptoutFixture) rowStatus(sub, list int) string {
	var st []string
	f.h.db.Select(&st, `SELECT status::TEXT FROM subscriber_lists WHERE subscriber_id = $1 AND list_id = $2`, sub, list)
	if len(st) == 0 {
		return ""
	}
	return st[0]
}

func (f *routeOptoutFixture) apiClient(username string) *twofaClient {
	f.h.t.Helper()
	u, err := f.h.app.core.CreateUser(auth.User{Type: auth.UserTypeAPI, Username: username, Name: username,
		UserRoleID: auth.SuperAdminRoleID, Status: auth.UserStatusEnabled})
	if err != nil {
		f.h.t.Fatal(err)
	}
	if _, err := cacheUsers(f.h.app.core, f.h.app.auth); err != nil {
		f.h.t.Fatal(err)
	}
	cl := f.h.client()
	cl.hdr["Authorization"] = "token " + username + ":" + u.Password.String
	return cl
}

// I10 -- own_act: 403 from any session user; honored from an API user with an explicit
// non-unsubscribed status (the record is cleared); 400 from an API user with no status.
func TestBrandOptoutRoutes_I10_OwnActValidation(t *testing.T) {
	f := newRouteOptoutFixture(t)
	news := f.sqlList("acme news", "brand:acme")
	p := f.person("p@acme.test")
	f.optOut(p, "acme")
	megan, _ := f.brandRoleUser("megan", []string{"subscribers:get", "subscribers:manage"}, grant("acme", auth.BrandLevelManage))

	body := map[string]any{"ids": []int{p}, "action": "add", "target_list_ids": []int{news}, "status": "confirmed", "own_act": true}
	for name, cl := range map[string]*twofaClient{"super admin session": f.admin, "brand manager session": megan} {
		if rec := cl.json(http.MethodPut, "/api/subscribers/lists", body); rec.Code != http.StatusForbidden {
			t.Fatalf("%s own_act: %d %s, want 403", name, rec.Code, rec.Body.String())
		}
	}
	if f.rowStatus(p, news) != "" {
		t.Fatal("a refused own_act request wrote a row")
	}

	bot := f.apiClient("bot")
	noStatus := map[string]any{"ids": []int{p}, "action": "add", "target_list_ids": []int{news}, "own_act": true}
	if rec := bot.json(http.MethodPut, "/api/subscribers/lists", noStatus); rec.Code != http.StatusBadRequest {
		t.Fatalf("API own_act without status: %d %s, want 400", rec.Code, rec.Body.String())
	}
	unsub := map[string]any{"ids": []int{p}, "action": "add", "target_list_ids": []int{news}, "status": "unsubscribed", "own_act": true}
	if rec := bot.json(http.MethodPut, "/api/subscribers/lists", unsub); rec.Code != http.StatusBadRequest {
		t.Fatalf("API own_act with unsubscribed: %d %s, want 400", rec.Code, rec.Body.String())
	}
	// The same add without the flag is refused by the guard (and reported).
	plain := map[string]any{"ids": []int{p}, "action": "add", "target_list_ids": []int{news}, "status": "confirmed"}
	var rep struct {
		SkippedOptout int `json:"skipped_optout"`
	}
	json.Unmarshal(f.ok("API plain add", bot.json(http.MethodPut, "/api/subscribers/lists", plain)), &rep)
	if rep.SkippedOptout != 1 || f.rowStatus(p, news) != "" {
		t.Fatalf("plain API add: skipped %d row %q", rep.SkippedOptout, f.rowStatus(p, news))
	}
	f.ok("API own_act", bot.json(http.MethodPut, "/api/subscribers/lists", body))
	if f.rowStatus(p, news) != "confirmed" || f.count(`SELECT COUNT(*) FROM brand_optouts WHERE subscriber_id = $1`, p) != 0 {
		t.Fatalf("API own_act: row %q, records %d", f.rowStatus(p, news), f.count(`SELECT COUNT(*) FROM brand_optouts WHERE subscriber_id = $1`, p))
	}
}

// I11 (the form) -- PUT /api/subscribers/:id reports the refused list ids in skipped_optout_lists:
// the opted-out brand's new marketing list only, never a list the person is already on, never
// another brand's list.
func TestBrandOptoutRoutes_I11_FormReport(t *testing.T) {
	f := newRouteOptoutFixture(t)
	news := f.sqlList("acme news", "brand:acme")
	zl := f.sqlList("zeta news", "brand:zeta")
	zold := f.sqlList("zeta old", "brand:zeta")
	p := f.person("p@acme.test")
	f.h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status) VALUES ($1, $2, 'confirmed')`, p, zold)
	f.optOut(p, "acme")

	body := map[string]any{"email": "p@acme.test", "name": "Old", "status": "enabled",
		"lists": []int{news, zl, zold}, "preconfirm_subscriptions": true}
	var rep struct {
		ID                 int   `json:"id"`
		SkippedOptoutLists []int `json:"skipped_optout_lists"`
	}
	if err := json.Unmarshal(f.ok("form save", f.admin.json(http.MethodPut, "/api/subscribers/"+itoa(p), body)), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.ID != p || len(rep.SkippedOptoutLists) != 1 || rep.SkippedOptoutLists[0] != news {
		t.Fatalf("response: %+v, want skipped_optout_lists [%d]", rep, news)
	}
	if f.rowStatus(p, news) != "" || f.rowStatus(p, zl) == "" {
		t.Fatalf("rows: news %q zeta %q", f.rowStatus(p, news), f.rowStatus(p, zl))
	}
}

// I4c -- a brand change or a transactional -> marketing flip is 409 (naming the count) while the list
// holds a live row of a person opted out of the resulting brand; it succeeds once there is none.
// Super Admin included.
func TestBrandOptoutRoutes_I4c_ListSideGuard(t *testing.T) {
	f := newRouteOptoutFixture(t)
	f.h.db.MustExec(`UPDATE roles SET permissions = permissions || '{lists:transactional}' WHERE id = $1`, auth.SuperAdminRoleID)
	p := f.person("p@acme.test")
	other := f.person("o@acme.test")

	// A zeta list moving to acme.
	z := f.sqlList("zeta sheet", "brand:zeta")
	f.h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status) VALUES ($1, $2, 'confirmed'), ($3, $2, 'confirmed')`, p, z, other)
	f.optOut(p, "acme")
	rec := f.admin.json(http.MethodPut, "/api/lists/"+itoa(z), map[string]any{"name": "zeta sheet", "brand": "acme"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("brand change: %d %s, want 409", rec.Code, rec.Body.String())
	}
	f.wantErr("brand change message", rec, http.StatusConflict, "lists.optoutConflict", "num", "1", "brand", "acme")
	if f.tags(z) != "brand:zeta|from:Zeta <hello@zeta.test>" && f.count(`SELECT COUNT(*) FROM lists WHERE id = $1 AND 'brand:zeta' = ANY(tags)`, z) != 1 {
		t.Fatal("a refused brand change applied")
	}
	f.h.db.MustExec(`UPDATE subscriber_lists SET status = 'unsubscribed' WHERE subscriber_id = $1 AND list_id = $2`, p, z)
	f.ok("brand change after the unsubscribe", f.admin.json(http.MethodPut, "/api/lists/"+itoa(z), map[string]any{"name": "zeta sheet", "brand": "acme"}))

	// A transactional acme list flipped to marketing.
	tx := f.sqlList("acme receipts", "brand:acme")
	f.h.db.MustExec(`UPDATE lists SET transactional = TRUE WHERE id = $1`, tx)
	f.h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status) VALUES ($1, $2, 'confirmed')`, p, tx)
	if rec := f.admin.json(http.MethodPut, "/api/lists/"+itoa(tx), map[string]any{"name": "acme receipts", "transactional": false}); rec.Code != http.StatusConflict {
		t.Fatalf("transactional flip: %d %s, want 409", rec.Code, rec.Body.String())
	}
	if f.count(`SELECT COUNT(*) FROM lists WHERE id = $1 AND transactional`, tx) != 1 {
		t.Fatal("a refused flip applied")
	}
	f.h.db.MustExec(`DELETE FROM subscriber_lists WHERE subscriber_id = $1 AND list_id = $2`, p, tx)
	f.ok("flip after the removal", f.admin.json(http.MethodPut, "/api/lists/"+itoa(tx), map[string]any{"name": "acme receipts", "transactional": false}))

	// An edit that changes neither is never judged.
	f.h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status) VALUES ($1, $2, 'confirmed')`, p, z)
	f.ok("plain edit", f.admin.json(http.MethodPut, "/api/lists/"+itoa(z), map[string]any{"name": "zeta sheet", "description": "x"}))
}

// I12 -- brand-scoped list create and the update's two rules; lists:manage_all unchanged; the
// All-brands analytics grant never counts.
func TestBrandOptoutRoutes_I12_BrandScopedLists(t *testing.T) {
	f := newRouteOptoutFixture(t)
	megan, _ := f.brandRoleUser("megan", []string{"campaigns:get"}, grant("acme", auth.BrandLevelManage), grant("", auth.BrandLevelAnalytics))
	viewer, _ := f.brandRoleUser("viewer", []string{"campaigns:get"}, grant("", auth.BrandLevelAnalytics))
	plain, _ := f.brandRoleUser("plain", []string{"campaigns:get"})

	ok := map[string]any{"name": "ACME Sheet", "type": "private", "optin": "single", "brand": "acme"}
	var l listResp
	json.Unmarshal(f.ok("brand manager create", megan.json(http.MethodPost, "/api/lists", ok)), &l)
	if l.Brand != "acme" || f.count(`SELECT COUNT(*) FROM lists WHERE id = $1 AND type = 'private' AND NOT transactional`, l.ID) != 1 {
		t.Fatalf("created %+v", l)
	}
	for _, c := range []struct {
		what string
		cl   *twofaClient
		body map[string]any
	}{
		{"unmanaged brand", megan, map[string]any{"name": "ZETA Sheet", "type": "private", "brand": "zeta"}},
		{"no brand", megan, map[string]any{"name": "Sheet", "type": "private"}},
		{"empty brand", megan, map[string]any{"name": "Sheet", "type": "private", "brand": ""}},
		{"public", megan, map[string]any{"name": "ACME Public", "type": "public", "brand": "acme"}},
		{"default type (private) is fine but transactional is not", megan, map[string]any{"name": "ACME Txn", "brand": "acme", "transactional": true}},
		{"All-brands analytics grant", viewer, ok},
		{"no grant", plain, ok},
	} {
		if rec := c.cl.json(http.MethodPost, "/api/lists", c.body); rec.Code != http.StatusForbidden {
			t.Fatalf("create %s: %d %s, want 403", c.what, rec.Code, rec.Body.String())
		}
	}
	// lists:manage_all unchanged: any type, any brand.
	f.ok("admin public create", f.admin.json(http.MethodPost, "/api/lists", map[string]any{"name": "Zeta Public", "type": "public", "optin": "single", "brand": "zeta"}))

	// The update: a list of megan's brand.
	mine := f.sqlList("ACME Mine", "brand:acme")
	for _, c := range []struct {
		what string
		body map[string]any
	}{
		{"make public", map[string]any{"name": "ACME Mine", "type": "public"}},
		{"move to zeta", map[string]any{"name": "ACME Mine", "brand": "zeta"}},
		{"clear the brand", map[string]any{"name": "ACME Mine", "brand": ""}},
	} {
		if rec := megan.json(http.MethodPut, "/api/lists/"+itoa(mine), c.body); rec.Code != http.StatusForbidden {
			t.Fatalf("update %s: %d %s, want 403", c.what, rec.Code, rec.Body.String())
		}
	}
	f.ok("brand manager plain edit", megan.json(http.MethodPut, "/api/lists/"+itoa(mine), map[string]any{"name": "ACME Mine", "description": "d", "type": "private", "brand": "acme"}))
	f.ok("admin makes it public", f.admin.json(http.MethodPut, "/api/lists/"+itoa(mine), map[string]any{"name": "ACME Mine", "type": "public"}))
}

func (f *routeOptoutFixture) waitImport(cl *twofaClient) map[string]any {
	f.h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var st map[string]any
		json.Unmarshal(f.ok("import status", cl.json(http.MethodGet, "/api/import/subscribers", nil)), &st)
		if st["status"] == "finished" || st["status"] == "failed" {
			return st
		}
		time.Sleep(50 * time.Millisecond)
	}
	f.h.t.Fatal("import did not finish")
	return nil
}

// I13 + I11 (import) -- brand-scoped import: 403 on a list outside scope, blocklist mode or a
// preset; overwrites forced off (overwrite: true included); status/logs/stop only on their own
// import; subscribers:import holders unchanged. The finished import reports "not added" as a subset
// of "imported", and the log carries one summary line and no address.
func TestBrandOptoutRoutes_I13_BrandScopedImport(t *testing.T) {
	f := newRouteOptoutFixture(t)
	a := f.sqlList("ACME Sheet", "brand:acme")
	z := f.sqlList("ZETA Sheet", "brand:zeta")
	megan, meganID := f.brandRoleUser("megan", []string{"campaigns:get"}, grant("acme", auth.BrandLevelManage))
	bob, _ := f.brandRoleUser("bob", []string{"campaigns:get"}, grant("zeta", auth.BrandLevelManage))
	plain, _ := f.brandRoleUser("plain", []string{"campaigns:get"})

	old := f.person("old@acme.test")
	out := f.person("out@acme.test")
	f.optOut(out, "acme")
	held := f.person("held@acme.test")
	f.h.db.MustExec(`INSERT INTO subscriber_lists (subscriber_id, list_id, status, meta) VALUES ($1, $2, 'unsubscribed', '{"hold":{"reason":"never-engaged"}}')`, held, a)
	// A blocklisted person with a record: their write is forced to unsubscribed, so it is not "not
	// added" (D6) and must not count.
	blk := f.person("blk@acme.test")
	f.h.db.MustExec(`UPDATE subscribers SET status = 'blocklisted' WHERE id = $1`, blk)
	f.optOut(blk, "acme")

	// Nothing has run yet: the empty status is readable.
	f.ok("empty status", megan.json(http.MethodGet, "/api/import/subscribers", nil))
	if rec := plain.json(http.MethodGet, "/api/import/subscribers", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("no grant, status: %d", rec.Code)
	}

	csv := "email,name\nold@acme.test,New Name\nout@acme.test,Out\nheld@acme.test,Held\nblk@acme.test,Blk\n"
	base := map[string]any{"mode": "subscribe", "subscription_status": "confirmed", "delim": ",", "lists": []int{a},
		"overwrite": true, "overwrite_userinfo": true, "overwrite_subscription_status": true}
	refuse := func(what string, cl *twofaClient, params map[string]any) {
		if rec := importForm(cl, params, csv); rec.Code != http.StatusForbidden {
			t.Fatalf("%s: %d %s, want 403", what, rec.Code, rec.Body.String())
		}
	}
	withLists := func(ids ...int) map[string]any {
		m := map[string]any{}
		for k, v := range base {
			m[k] = v
		}
		m["lists"] = ids
		return m
	}
	refuse("a list outside scope", megan, withLists(a, z))
	refuse("only a list outside scope", megan, withLists(z))
	bl := withLists(a)
	bl["mode"] = "blocklist"
	refuse("blocklist mode", megan, bl)
	refuse("no grant", plain, withLists(a))
	if rec := presetForm(megan, "x", "s.csv", []byte(csv)); rec.Code != http.StatusForbidden {
		t.Fatalf("preset: %d, want 403", rec.Code)
	}

	f.ok("brand manager import", importForm(megan, withLists(a), csv))
	st := f.waitImport(megan)
	if st["imported"] != float64(4) || st["skipped_optout"] != float64(1) {
		t.Fatalf("status %v: want imported 4, skipped_optout 1 (the blocklisted person not counted)", st)
	}
	if got := f.rowStatus(blk, a); got == "confirmed" || got == "unconfirmed" {
		t.Fatalf("blocklisted person's row: %q", got)
	}
	if f.h.app.importer.GetStats().StartedBy != meganID {
		t.Fatal("the importer did not record the starting user")
	}
	// Overwrites forced off: the name and the held row are as they were; the opted-out person is
	// not on the list; the new address is.
	var name string
	f.h.db.Get(&name, `SELECT name FROM subscribers WHERE id = $1`, old)
	if name != "Old" {
		t.Fatalf("overwrite_userinfo was honored: name %q", name)
	}
	if got := f.rowStatus(held, a); got != "unsubscribed" {
		t.Fatalf("overwrite_subscription_status was honored: held row %q", got)
	}
	if f.rowStatus(out, a) != "" || f.rowStatus(old, a) != "confirmed" {
		t.Fatalf("rows: out %q old %q", f.rowStatus(out, a), f.rowStatus(old, a))
	}
	var logs string
	json.Unmarshal(f.ok("own logs", megan.json(http.MethodGet, "/api/import/subscribers/logs", nil)), &logs)
	if !bytes.Contains([]byte(logs), []byte("1 not added: unsubscribed from the brand")) || bytes.Contains([]byte(logs), []byte("out@acme.test")) {
		t.Fatalf("log: %s", logs)
	}

	// Another brand manager: 403 on status, logs and stop; holders of subscribers:import unchanged.
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/api/import/subscribers"}, {http.MethodGet, "/api/import/subscribers/logs"}, {http.MethodDelete, "/api/import/subscribers"},
	} {
		if rec := bob.json(r.method, r.path, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("other brand manager %s %s: %d, want 403", r.method, r.path, rec.Code)
		}
	}
	f.ok("admin status", f.admin.json(http.MethodGet, "/api/import/subscribers", nil))
	f.ok("own stop (clears)", megan.json(http.MethodDelete, "/api/import/subscribers", nil))

	// A subscribers:import holder still imports in blocklist mode with overwrites.
	f.ok("admin blocklist import", importForm(f.admin, map[string]any{"mode": "blocklist", "delim": ",", "lists": []int{}}, "email,name\nbad@zeta.test,Bad\n"))
	f.waitImport(f.admin)
	if f.count(`SELECT COUNT(*) FROM subscribers WHERE email = 'bad@zeta.test' AND status = 'blocklisted'`) != 1 {
		t.Fatal("admin blocklist import did not run")
	}
}
