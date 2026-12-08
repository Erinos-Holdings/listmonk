package main

// Fork (Claude connector access) -- integrations listmonk/CONNECTOR-ACCESS-SPEC I2, I3 and I4 against a
// real database through the real router (the step-up fixture, suFixture), so the pm wrapper, the
// step-up gate and the session middleware are the production ones. LISTMONK_TEST_PG opt-in, as the
// other two-factor tests.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/labstack/echo/v4"
)

func (f *suFixture) connectorAccess(id int) bool {
	f.h.t.Helper()
	var on bool
	if err := f.h.db.Get(&on, `SELECT connector_access FROM users WHERE id = $1`, id); err != nil {
		f.h.t.Fatal(err)
	}
	return on
}

func (f *suFixture) setConnectorAccess(id int, on bool) {
	f.h.db.MustExec(`UPDATE users SET connector_access = $2 WHERE id = $1`, id, on)
}

// I2 -- PUT /api/users/:id sets the switch from connector_access true/false, keeps the stored value
// when the key is absent or null, never turns an API row on (nor leaves a row on that becomes api),
// POST /api/users honours it, and a users:manage holder without a step-up stamp is refused (the
// route itself is TestAdminWritesNeedStepUp's PUT /api/users/:id case).
func TestConnectorAccessAdminWrite(t *testing.T) {
	f := newSUFixture(t)
	h := f.h
	cl := h.sessionClient(f.boss)
	if rec := cl.stepUpPassword(); rec.Code != http.StatusOK {
		t.Fatalf("step-up: %d %s", rec.Code, rec.Body.String())
	}

	victim := "/api/users/" + strconv.Itoa(f.victim)
	put := func(target, extra string) {
		t.Helper()
		body := fmt.Sprintf(`{"username": "victim", "name": "victim", "email": "victim@example.test", "type": "user", "user_role_id": %d, "status": "enabled", "password_login": true%s}`, h.writerRole, extra)
		if rec := cl.do(http.MethodPut, target, echo.MIMEApplicationJSON, body); rec.Code != http.StatusOK {
			t.Fatalf("PUT %s %s: %d %s", target, extra, rec.Code, rec.Body.String())
		}
	}

	if f.connectorAccess(f.victim) {
		t.Fatal("a new user starts with the switch on")
	}
	put(victim, `, "connector_access": true`)
	if !f.connectorAccess(f.victim) {
		t.Fatal("connector_access true did not switch it on")
	}
	put(victim, ``)
	if !f.connectorAccess(f.victim) {
		t.Fatal("a body without connector_access changed the stored value (on)")
	}
	put(victim, `, "connector_access": null`)
	if !f.connectorAccess(f.victim) {
		t.Fatal("connector_access null changed the stored value (on)")
	}
	put(victim, `, "connector_access": false`)
	if f.connectorAccess(f.victim) {
		t.Fatal("connector_access false did not switch it off")
	}
	put(victim, ``)
	put(victim, `, "connector_access": null`)
	if f.connectorAccess(f.victim) {
		t.Fatal("an absent or null connector_access changed the stored value (off)")
	}

	// An API user stays off when true is sent.
	api, err := h.app.core.CreateUser(auth.User{Type: auth.UserTypeAPI, Username: "bot", Name: "bot", UserRoleID: h.writerRole, Status: auth.UserStatusEnabled})
	if err != nil {
		t.Fatal(err)
	}
	apiBody := fmt.Sprintf(`{"username": "bot", "name": "bot", "type": "api", "user_role_id": %d, "status": "enabled", "connector_access": true}`, h.writerRole)
	if rec := cl.do(http.MethodPut, "/api/users/"+strconv.Itoa(api.ID), echo.MIMEApplicationJSON, apiBody); rec.Code != http.StatusOK {
		t.Fatalf("PUT api user: %d %s", rec.Code, rec.Body.String())
	}
	if f.connectorAccess(api.ID) {
		t.Fatal("an API user was switched on")
	}

	// A user that is on and becomes api ends up off, even with true sent.
	f.setConnectorAccess(f.victim, true)
	toAPI := fmt.Sprintf(`{"username": "victim", "name": "victim", "type": "api", "user_role_id": %d, "status": "enabled", "connector_access": true}`, h.writerRole)
	if rec := cl.do(http.MethodPut, victim, echo.MIMEApplicationJSON, toAPI); rec.Code != http.StatusOK {
		t.Fatalf("PUT user -> api: %d %s", rec.Code, rec.Body.String())
	}
	if f.connectorAccess(f.victim) {
		t.Fatal("a user -> api change left the switch on")
	}

	// Create honours it: true for a user, absent is off, true for an API user is off.
	create := func(username, typ, extra string) int {
		t.Helper()
		body := fmt.Sprintf(`{"username": "%s", "name": "%s", "email": "%s@example.test", "type": "%s", "user_role_id": %d, "status": "enabled", "password_login": true, "password": "%s"%s}`,
			username, username, username, typ, h.writerRole, ppGoodPassword, extra)
		if typ == auth.UserTypeAPI {
			body = fmt.Sprintf(`{"username": "%s", "name": "%s", "type": "api", "user_role_id": %d, "status": "enabled"%s}`, username, username, h.writerRole, extra)
		}
		rec := cl.do(http.MethodPost, "/api/users", echo.MIMEApplicationJSON, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST %s: %d %s", username, rec.Code, rec.Body.String())
		}
		var out struct {
			ID              int  `json:"id"`
			ConnectorAccess bool `json:"connector_access"`
		}
		if err := json.Unmarshal(dataOf(t, rec), &out); err != nil {
			t.Fatal(err)
		}
		if out.ConnectorAccess != f.connectorAccess(out.ID) {
			t.Fatalf("POST %s answered connector_access %v, stored %v", username, out.ConnectorAccess, !out.ConnectorAccess)
		}
		return out.ID
	}
	if id := create("connon", auth.UserTypeUser, `, "connector_access": true`); !f.connectorAccess(id) {
		t.Fatal("create with connector_access true left it off")
	}
	if id := create("connabsent", auth.UserTypeUser, ``); f.connectorAccess(id) {
		t.Fatal("create without connector_access switched it on")
	}
	if id := create("connoff", auth.UserTypeUser, `, "connector_access": false`); f.connectorAccess(id) {
		t.Fatal("create with connector_access false switched it on")
	}
	if id := create("connbot", auth.UserTypeAPI, `, "connector_access": true`); f.connectorAccess(id) {
		t.Fatal("create of an API user with connector_access true switched it on")
	}

	// A users:manage holder (Super Admin) without a step-up stamp is refused; nothing changes.
	other := h.user("other", h.writerRole)
	fresh := h.sessionClient(f.boss)
	body := fmt.Sprintf(`{"username": "other", "name": "other", "email": "other@example.test", "type": "user", "user_role_id": %d, "status": "enabled", "password_login": true, "connector_access": true}`, h.writerRole)
	if rec := fresh.do(http.MethodPut, "/api/users/"+strconv.Itoa(other), echo.MIMEApplicationJSON, body); rec.Code != http.StatusForbidden {
		t.Fatalf("PUT without a stamp: want 403, got %d %s", rec.Code, rec.Body.String())
	}
	if f.connectorAccess(other) {
		t.Fatal("a refused PUT switched the user on")
	}
	before := f.count(`SELECT COUNT(*) FROM users WHERE username = 'nostamp'`)
	create2 := fmt.Sprintf(`{"username": "nostamp", "name": "nostamp", "email": "nostamp@example.test", "type": "user", "user_role_id": %d, "status": "enabled", "password_login": true, "password": "%s", "connector_access": true}`, h.writerRole, ppGoodPassword)
	if rec := fresh.do(http.MethodPost, "/api/users", echo.MIMEApplicationJSON, create2); rec.Code != http.StatusForbidden {
		t.Fatalf("POST without a stamp: want 403, got %d %s", rec.Code, rec.Body.String())
	}
	if f.count(`SELECT COUNT(*) FROM users WHERE username = 'nostamp'`) != before {
		t.Fatal("a refused POST created a user")
	}
}

// I3 -- PUT /api/profile with connector_access true changes nothing, for a user without
// users:manage and for a Super Admin with a step-up stamp alike; and false never switches one off.
func TestConnectorAccessNotSelfService(t *testing.T) {
	f := newSUFixture(t)
	h := f.h

	profile := func(cl *twofaClient, username, extra string) {
		t.Helper()
		body := fmt.Sprintf(`{"name": "%s renamed", "email": "%s@example.test"%s}`, username, username, extra)
		if rec := cl.do(http.MethodPut, "/api/profile", echo.MIMEApplicationJSON, body); rec.Code != http.StatusOK {
			t.Fatalf("PUT /api/profile (%s): %d %s", username, rec.Code, rec.Body.String())
		}
	}

	writer := h.sessionClient(f.victim)
	profile(writer, "victim", `, "connector_access": true`)
	if f.connectorAccess(f.victim) {
		t.Fatal("a user switched themselves on through PUT /api/profile")
	}
	if f.count(`SELECT COUNT(*) FROM users WHERE id = $1 AND name = 'victim renamed'`, f.victim) != 1 {
		t.Fatal("the profile save did not take effect (the test proves nothing)")
	}

	boss := h.sessionClient(f.boss)
	if rec := boss.stepUpPassword(); rec.Code != http.StatusOK {
		t.Fatalf("step-up: %d", rec.Code)
	}
	profile(boss, "boss", `, "connector_access": true`)
	if f.connectorAccess(f.boss) {
		t.Fatal("PUT /api/profile switched a Super Admin on")
	}

	f.setConnectorAccess(f.victim, true)
	profile(writer, "victim", `, "connector_access": false`)
	if !f.connectorAccess(f.victim) {
		t.Fatal("PUT /api/profile switched a user off")
	}
}

// I4 -- GET /api/profile and GET /api/users carry connector_access.
func TestConnectorAccessExposed(t *testing.T) {
	f := newSUFixture(t)
	h := f.h
	f.setConnectorAccess(f.victim, true)

	type row struct {
		ID              int   `json:"id"`
		ConnectorAccess *bool `json:"connector_access"`
	}

	var me row
	if err := json.Unmarshal(dataOf(t, h.sessionClient(f.victim).do(http.MethodGet, "/api/profile", "", "")), &me); err != nil {
		t.Fatal(err)
	}
	if me.ID != f.victim || me.ConnectorAccess == nil || !*me.ConnectorAccess {
		t.Fatalf("GET /api/profile (on): %+v", me)
	}
	var boss row
	if err := json.Unmarshal(dataOf(t, h.sessionClient(f.boss).do(http.MethodGet, "/api/profile", "", "")), &boss); err != nil {
		t.Fatal(err)
	}
	if boss.ConnectorAccess == nil || *boss.ConnectorAccess {
		t.Fatalf("GET /api/profile (off): %+v", boss)
	}

	var all []row
	if err := json.Unmarshal(dataOf(t, h.sessionClient(f.boss).do(http.MethodGet, "/api/users", "", "")), &all); err != nil {
		t.Fatal(err)
	}
	if len(all) < 2 {
		t.Fatalf("GET /api/users: %d rows", len(all))
	}
	for _, u := range all {
		if u.ConnectorAccess == nil {
			t.Fatalf("GET /api/users row %d has no connector_access", u.ID)
		}
		if *u.ConnectorAccess != (u.ID == f.victim) {
			t.Fatalf("GET /api/users row %d connector_access %v", u.ID, *u.ConnectorAccess)
		}
	}
}
