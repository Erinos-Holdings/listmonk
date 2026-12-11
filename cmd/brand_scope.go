package main

// Fork (brand opt-out guard, integrations listmonk/BRAND-OPTOUT-GUARD-SPEC D9/D10) -- brand-scoped
// list create and import. A user whose list role grants `manage` on a brand (auth.User.ManageBrands,
// the one reader) may create a PRIVATE, non-transactional list for that brand and import into lists
// they manage, with no all-brands permission. Everything else stays where it was: lists:manage_all
// for public lists, rename and presets; lists:transactional for transactional; subscribers:import
// for blocklist imports, overwrites and other people's imports. Part A's guard (the subscriber_lists
// trigger) applies to every import, so this ships only with it.

import (
	"net/http"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/subimporter"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

// routePerm is the router's pm() check (auth.Perm) for a handler that checks in the handler: the
// Super Admin role passes, else the permission must be in the user's map.
func routePerm(u auth.User, perm string) bool {
	if u.UserRole.ID == auth.SuperAdminRoleID {
		return true
	}
	_, ok := u.PermissionsMap[perm]
	return ok
}

// checkBrandScopedCreate (D9) runs for a list create by a caller WITHOUT lists:manage_all: allowed
// only for a brand they manage, type private, never transactional.
func (a *App) checkBrandScopedCreate(user auth.User, r listReq) error {
	brand := listReqBrand(r, "")
	if brand == "" || !user.ManagesBrand(brand) {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("lists.brandScopeOnly"))
	}
	if r.Transactional != nil && *r.Transactional {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("lists.transactionalLocked"))
	}
	if listTypeOr(r.Type, "") != models.ListTypePrivate {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("lists.brandScopePrivateOnly"))
	}
	return nil
}

// checkBrandScopedUpdate (D9, R2) binds the same two rules on a list update for a caller without
// lists:manage_all: the list may not become public, and its brand may not move to (or be cleared
// to) a brand they do not manage. An unchanged type or brand is not judged.
func (a *App) checkBrandScopedUpdate(user auth.User, r listReq, cur models.List) error {
	if routePerm(user, auth.PermListManageAll) {
		return nil
	}
	if r.Type == models.ListTypePublic && cur.Type != models.ListTypePublic {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("lists.brandScopePrivateOnly"))
	}
	if r.Brand != nil {
		if next := listReqBrand(r, cur.Brand); next != cur.Brand && !user.ManagesBrand(next) {
			return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("lists.brandScopeOnly"))
		}
	}
	return nil
}

// checkListOptoutConflicts (D4, the list side of the guard) refuses 409, naming the count, a list
// update that would bring the list INTO a brand's marketing set -- its brand changes while it stays
// non-transactional, or it flips transactional -> marketing -- while it holds a non-unsubscribed row
// of a person with an opt-out record for the resulting brand. Every caller, Super Admin included.
func (a *App) checkListOptoutConflicts(id int, cur models.List, nextBrand string, nextTransactional bool) error {
	if nextBrand == "" || nextTransactional {
		return nil
	}
	if nextBrand == cur.Brand && !cur.Transactional {
		return nil
	}
	n, err := a.core.CountListOptoutConflicts(id, nextBrand)
	if err != nil {
		return err
	}
	if n > 0 {
		return echo.NewHTTPError(http.StatusConflict, a.i18n.Ts("lists.optoutConflict", "num", itoaInt(n), "brand", nextBrand))
	}
	return nil
}

// importAccess (D10) is the import routes' permission check, moved from the router into the
// handlers: subscribers:import as before (full), or at least one brand manage grant (scoped).
func (a *App) importAccess(user auth.User) (scoped bool, err error) {
	if routePerm(user, auth.PermSubscribersImport) {
		return false, nil
	}
	if len(user.ManageBrands()) > 0 {
		return true, nil
	}
	return false, echo.NewHTTPError(http.StatusForbidden, "permission denied: "+auth.PermSubscribersImport)
}

// checkScopedImport (D10) applies a brand-scoped importer's limits to the session options, before
// anything is started: every requested list in their manage scope (a dropped list is a 403, never a
// silent narrowing), mode subscribe only, all three overwrite fields forced off.
func (a *App) checkScopedImport(user auth.User, opt *subimporter.SessionOpt) error {
	if opt.Mode != subimporter.ModeSubscribe {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("import.brandScopeSubscribeOnly"))
	}
	want := map[int]bool{}
	for _, id := range opt.ListIDs {
		want[id] = true
	}
	got := map[int]bool{}
	for _, id := range user.FilterListsByPerm(auth.PermTypeManage, opt.ListIDs) {
		got[id] = true
	}
	if len(want) == 0 || len(got) != len(want) {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.Ts("globals.messages.permissionDenied", "name", "lists"))
	}
	opt.Overwrite = false
	opt.OverwriteUserInfo = false
	opt.OverwriteSubStatus = false
	return nil
}

// checkOwnImport (D10) lets a brand-scoped user read or stop only the import they started. With no
// import since the process started there is nothing to read, and the empty status is allowed (the
// Import page loads it).
func (a *App) checkOwnImport(user auth.User, scoped bool) error {
	if !scoped {
		return nil
	}
	st := a.importer.GetStats()
	if st.StartedBy == 0 && st.Status == subimporter.StatusNone {
		return nil
	}
	if st.StartedBy != user.ID {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("import.notYourImport"))
	}
	return nil
}
