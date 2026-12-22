package main

// Fork -- integrations listmonk/LANGUAGE-CLONE-BUTTON-SPEC B-I8 (the permission half): each of the
// eight routes needs campaigns:lang_clone AND manage access to the campaign. A user without the
// permission -> 403 on all eight; with it but without access to the campaign's list -> 403 on all
// eight; with it and list read access but no campaigns:manage -> 403 on all eight (stage-4 S4-1);
// with both (and the review URL empty) -> 503, the first thing past the checks. Runs with
// LISTMONK_TEST_PG (newLinkHarness skips without it). The stub-door half is lang_clone_test.go.

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/labstack/echo/v4"
)

func TestLangClonePermissionDB(t *testing.T) {
	h := newLinkHarness(t)
	listA := h.baList("Lang A", "private", "single")
	listB := h.baList("Lang B", "private", "single")
	camp := h.baCamp("Lang clone source", "draft", 0, listA)
	ko.Set("app.review_url", "")

	// A per-list manager of list B only (not the campaign's list A).
	listOnly := func(perms ...string) auth.User {
		u := baUser(perms)
		u.ManageListIDs = append(u.ManageListIDs, listB)
		u.GetListIDs = append(u.GetListIDs, listB)
		u.ListPermissionsMap[listB] = map[string]struct{}{auth.PermListGet: {}, auth.PermListManage: {}}
		return u
	}
	users := []struct {
		name string
		u    auth.User
		want int
	}{
		{"no lang_clone (manage_all)", baUser([]string{"campaigns:manage_all", "campaigns:get_all", "campaigns:manage"}), http.StatusForbidden},
		{"lang_clone without access to the campaign", listOnly("campaigns:lang_clone", "campaigns:manage", "campaigns:get"), http.StatusForbidden},
		// S4-1: list read access passes checkCampaignPerm; without campaigns:manage the route refuses.
		{"lang_clone + campaigns:get + lists:get_all (no manage)", baUser([]string{"campaigns:lang_clone", "campaigns:get", "lists:get_all"}), http.StatusForbidden},
		{"lang_clone and manage_all", baUser([]string{"campaigns:lang_clone", "campaigns:manage_all"}), http.StatusServiceUnavailable},
	}
	routes := lcRoutes(t)
	if len(routes) != 8 {
		t.Fatalf("%d routes, want 8", len(routes))
	}
	for _, u := range users {
		for i, r := range routes {
			// The campaign is the harness's; the route's other params stay.
			r.params[1] = strconv.Itoa(camp)
			inner := r.handler
			r.handler = func(a *App) echo.HandlerFunc { return h.app.auth.Perm(inner(a), "campaigns:lang_clone") }
			rec, err := lcCall(t, h.app, u.u, r)
			got := rec.Code
			if err != nil {
				got = httpCode(err)
			}
			if got != u.want {
				t.Errorf("%s, route %d: %d (%v), want %d", u.name, i, got, err, u.want)
			}
		}
	}
}
