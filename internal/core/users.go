package core

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/utils"
	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
	"gopkg.in/volatiletech/null.v6"
)

func (c *Core) GetUsers() ([]auth.User, error) {
	out := []auth.User{}
	if err := c.q.GetUsers.Select(&out); err != nil {
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.users}", "error", pqErrMsg(err)))
	}

	return c.setupUserFields(out), nil
}

// GetUser retrieves a specific user based on any one given identifier.
func (c *Core) GetUser(id int, username, email string) (auth.User, error) {
	var out auth.User
	if err := c.q.GetUser.Get(&out, id, username, email); err != nil {
		if err == sql.ErrNoRows {
			return out, echo.NewHTTPError(http.StatusNotFound,
				c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.user}"))

		}

		return out, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.users}", "error", pqErrMsg(err)))
	}

	return c.setupUserFields([]auth.User{out})[0], nil
}

// CreateUser creates a new user.
func (c *Core) CreateUser(u auth.User) (auth.User, error) {
	var (
		apiToken   string
		dbPassword = u.Password
	)

	// If it's an API user, generate a random token for password
	// and set the e-mail to default.
	if u.Type == auth.UserTypeAPI {
		// Generate a random API token.
		tk, err := utils.GenerateRandomString(48)
		if err != nil {
			return auth.User{}, err
		}
		apiToken = tk

		u.Email = null.String{String: u.Username + "@api", Valid: true}
		u.PasswordLogin = false
		u.Password = null.String{String: tk, Valid: true}
		dbPassword = null.String{String: auth.HashAPIToken(tk), Valid: true}
	}

	var id int
	// Fork (integrations listmonk/CONNECTOR-ACCESS-SPEC D2) -- u.ConnectorAccess is set only by the
	// users:manage create route; create-user stores false for an API user whatever is sent.
	// Fork (integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D2) -- u.PasswordChangeRequired is set
	// only by the users:manage create route; create-user stores it only for a password user.
	if err := c.q.CreateUser.Get(&id, u.Username, u.PasswordLogin, dbPassword, u.Email, u.Name, u.Type, u.UserRoleID, u.ListRoleID, u.Status, u.ConnectorAccess, u.PasswordChangeRequired); err != nil {
		return auth.User{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorCreating", "name", "{globals.terms.user}", "error", pqErrMsg(err)))
	}

	// Hide the password field in the response except for when the user type is an API token,
	// where the frontend shows the token on the UI just once.
	if u.Type != auth.UserTypeAPI {
		u.Password = null.String{Valid: false}
	}

	out, err := c.GetUser(id, "", "")
	if u.Type == auth.UserTypeAPI {
		out.Password = null.String{String: apiToken, Valid: true}
	}

	return out, err
}

// UpdateUser updates a given user.
//
// Fork (integrations listmonk/CONNECTOR-ACCESS-SPEC D2) -- connectorAccess nil keeps the stored
// value; update-user stores false whenever the row's resulting type is api.
func (c *Core) UpdateUser(id int, u auth.User, connectorAccess *bool) (auth.User, error) {
	listRoleID := 0
	if u.ListRoleID == nil {
		listRoleID = -1
	} else {
		listRoleID = *u.ListRoleID
	}

	// Fork (integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D2) -- u.PasswordChangeRequired is the
	// handler's own value (another user's row or not); update-user stores it only with a password.
	res, err := c.q.UpdateUser.Exec(id, u.Username, u.PasswordLogin, u.Password, u.Email, u.Name, u.Type, u.UserRoleID, listRoleID, u.Status, connectorAccess, u.PasswordChangeRequired)
	if err != nil {
		return auth.User{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.user}", "error", pqErrMsg(err)))
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return auth.User{}, echo.NewHTTPError(http.StatusBadRequest, c.i18n.T("users.needSuper"))
	}

	out, err := c.GetUser(id, "", "")

	return out, err
}

// UpdateUserProfile updates the basic fields of a given uesr (name, email, password).
// Fork (integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D6) -- a non-empty ifHash saves only while it
// is still the stored password hash; otherwise nothing is written and the answer is a 400.
func (c *Core) UpdateUserProfile(id int, u auth.User, ifHash string) (auth.User, error) {
	res, err := c.q.UpdateUserProfile.Exec(id, u.Name, u.Email, u.PasswordLogin, u.Password, ifHash)
	if err != nil {
		return auth.User{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.user}", "error", pqErrMsg(err)))
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return auth.User{}, echo.NewHTTPError(http.StatusBadRequest,
			c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.user}"))
	}

	return c.GetUser(id, "", "")
}

// UpdateUserLogin updates a user's record post-login.
func (c *Core) UpdateUserLogin(id int, avatar string) error {
	if _, err := c.q.UpdateUserLogin.Exec(id, avatar); err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.user}", "error", pqErrMsg(err)))
	}

	return nil
}

// DeleteUserSessions deletes all sessions for a given user ID, optionally
// excluding a specific session ID (to keep the current session alive).
func (c *Core) DeleteUserSessions(userID int, excludeID string) error {
	if _, err := c.q.DeleteUserSessions.Exec(strconv.Itoa(userID), excludeID); err != nil {
		return err
	}
	return nil
}

// DeleteUserConnectorSessions deletes the user's connector-class sessions only (Fork, integrations
// CONNECTOR-SESSION-LENGTH-SPEC D5); their browser sessions are kept.
func (c *Core) DeleteUserConnectorSessions(userID int) error {
	if _, err := c.q.DeleteUserConnectorSessions.Exec(strconv.Itoa(userID)); err != nil {
		return err
	}
	return nil
}

// DeleteUsers deletes a given user.
func (c *Core) DeleteUsers(ids []int) error {
	res, err := c.q.DeleteUsers.Exec(pq.Array(ids))
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorDeleting", "name", "{globals.terms.user}", "error", pqErrMsg(err)))
	}
	if num, err := res.RowsAffected(); err != nil || num == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, c.i18n.T("users.needSuper"))
	}

	return nil
}

// LoginUser attempts to log the given user_id in by matching the password.
func (c *Core) LoginUser(username, password string) (auth.User, error) {
	var out auth.User
	if err := c.q.LoginUser.Get(&out, username, password); err != nil {
		if err == sql.ErrNoRows {
			return out, echo.NewHTTPError(http.StatusForbidden, c.i18n.T("users.invalidLogin"))
		}

		return out, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.users}", "error", pqErrMsg(err)))
	}

	return out, nil
}

// setupUserFields prepares and sets up various user fields.
func (c *Core) setupUserFields(users []auth.User) []auth.User {
	for n, u := range users {
		u := u

		if u.Password.String != "" {
			u.HasPassword = true
			u.PasswordLogin = true
		}

		if u.Type == auth.UserTypeAPI {
			u.Email = null.String{}
		}

		u.UserRole.ID = u.UserRoleID
		u.UserRole.Name = u.UserRoleName
		u.UserRole.Permissions = u.UserRolePerms
		u.UserRoleID = 0

		// Prepare lookup maps.
		u.ListPermissionsMap = make(map[int]map[string]struct{})
		u.PermissionsMap = make(map[string]struct{})
		for _, p := range u.UserRolePerms {
			u.PermissionsMap[p] = struct{}{}
		}

		if u.ListRoleID != nil {
			// Unmarshall the raw list perms map.
			var listPerms []auth.ListPermission
			if u.ListsPermsRaw != nil {
				if err := json.Unmarshal(*u.ListsPermsRaw, &listPerms); err != nil {
					c.log.Printf("error unmarshalling list permissions for role %d: %v", u.ID, err)
				}
			}

			// Fork (brand roles, integrations BRAND-ROLES-SPEC D4) -- the role's brand grants.
			brands := []auth.BrandGrant{}
			if u.ListBrandsRaw != nil {
				if err := json.Unmarshal(*u.ListBrandsRaw, &brands); err != nil {
					c.log.Printf("error unmarshalling brand grants for role %d: %v", u.ID, err)
				}
			}
			if listPerms == nil {
				listPerms = []auth.ListPermission{}
			}

			u.ListRole = &auth.ListRolePermissions{ID: *u.ListRoleID, Name: u.ListRoleName.String, Lists: listPerms, Brands: brands}

			// Iterate each list in the list permissions and setup get/manage list IDs.
			for _, p := range listPerms {
				// Fork (brand roles, BRAND-ROLES-SPEC D3, hazard H3) -- an analytics-level entry goes
				// to AnalyticsListIDs ONLY, never into ListPermissionsMap / GetListIDs /
				// ManageListIDs, so no list-permission call site can read it as access.
				if isAnalyticsEntry(p) {
					u.AnalyticsListIDs = append(u.AnalyticsListIDs, p.ID)
					continue
				}

				u.ListPermissionsMap[p.ID] = make(map[string]struct{})

				for _, perm := range p.Permissions {
					u.ListPermissionsMap[p.ID][perm] = struct{}{}

					// List IDs with get / manage permissions.
					if perm == auth.PermListGet {
						u.GetListIDs = append(u.GetListIDs, p.ID)
					}
					if perm == auth.PermListManage {
						u.ManageListIDs = append(u.ManageListIDs, p.ID)
					}
				}
			}
		}

		// Fork (two-factor, integrations PASSKEY-2FA-SPEC D1/D3) -- after the role fields above.
		u.TwofaEnforced = u.IsTwofaEnforced()
		u.TwofaRequired = u.TwofaEnforced && c.consts.RequireTwofa

		users[n] = u
	}

	return users
}

// isAnalyticsEntry (fork, brand roles, BRAND-ROLES-SPEC D3) reports whether a resolved list entry
// is analytics-level: it carries list:analytics. role_list_grants never puts list:analytics beside
// list:get or list:manage (manage wins per list, D2); an entry carrying both is still treated as
// analytics-only, so no combination can turn the analytics level into get or manage.
func isAnalyticsEntry(p auth.ListPermission) bool {
	for _, perm := range p.Permissions {
		if perm == auth.PermListAnalytics {
			return true
		}
	}
	return false
}
