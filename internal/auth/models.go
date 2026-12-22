package auth

import (
	"encoding/json"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
	null "gopkg.in/volatiletech/null.v6"
)

var ErrPermDenied = echo.NewHTTPError(http.StatusForbidden, "permission denied")

// PermType indicates a generic permission type which is either get (read) or manage (write).
type PermType uint8

const (
	PermTypeGet PermType = 1 << iota
	PermTypeManage
)

const (
	// UserHTTPCtxKey is the key on which the User profile is set on echo handlers.
	UserHTTPCtxKey = "auth_user"
	SessionKey     = "auth_session"
)

const (
	// SuperAdminRoleID is the database ID of the primordial super admin role.
	SuperAdminRoleID = 1

	// User.
	UserTypeUser       = "user"
	UserTypeAPI        = "api"
	UserStatusEnabled  = "enabled"
	UserStatusDisabled = "disabled"

	// Role.
	RoleTypeUser = "user"
	RoleTypeList = "list"
)

// List of all granular permissions.
const (
	PermListGetAll            = "lists:get_all"
	PermListManageAll         = "lists:manage_all"
	PermListManage            = "list:manage"
	PermListGet               = "list:get"
	PermListAnalytics         = "list:analytics" // Fork (brand roles) -- see the note below.
	PermSubscribersGet        = "subscribers:get"
	PermSubscribersGetAll     = "subscribers:get_all"
	PermSubscribersManage     = "subscribers:manage"
	PermSubscribersImport     = "subscribers:import"
	PermSubscribersSqlQuery   = "subscribers:sql_query"
	PermTxSend                = "tx:send"
	PermCampaignsGet          = "campaigns:get"
	PermCampaignsGetAll       = "campaigns:get_all"
	PermCampaignsGetAnalytics = "campaigns:get_analytics"
	PermCampaignsManage       = "campaigns:manage"
	PermCampaignsManageAll    = "campaigns:manage_all"
	PermCampaignsSend         = "campaigns:send"
	PermBouncesGet            = "bounces:get"
	PermBouncesManage         = "bounces:manage"
	PermWebhooksPostBounce    = "webhooks:post_bounce"
	PermMediaGet              = "media:get"
	PermMediaManage           = "media:manage"
	PermTemplatesGet          = "templates:get"
	PermTemplatesManage       = "templates:manage"
	PermUsersGet              = "users:get"
	PermUsersManage           = "users:manage"
	PermRolesGet              = "roles:get"
	PermRolesManage           = "roles:manage"
	PermSettingsGet           = "settings:get"
	PermSettingsManage        = "settings:manage"
	PermSettingsMaintain      = "settings:maintain"

	// Fork (campaign review, CAMPAIGN-INSPECT-SPEC D3/D6) -- the review Lambda's write-back
	// (PATCH a review row, read the previous report, record a structure verification).
	PermCampaignsReview = "campaigns:review"
	// Fork (INSPECT-SCOPE-SPEC S7): accept an unverified rendering structure (R#/R keys) and
	// record Mailgun Inspect runs. Super Admin holds it implicitly (HasPerm's short-circuit).
	PermCampaignsReviewStructure = "campaigns:review_structure"

	// Fork (full-mailbox retry, integrations listmonk/MAILBOX-FULL-RETRY-SPEC D5/D6) -- POST
	// /api/campaigns/:id/resend and GET /api/campaigns/resends/unsent. The ONLY permission either
	// route admits: campaigns:send, campaigns:manage and campaigns:manage_all never stand in for it.
	// Granted by v6.2.57 to role 13 (Sunset API) only; Super Admin reaches the routes through
	// auth.Perm's role-id bypass.
	PermCampaignsResend = "campaigns:resend"

	// Fork (integrations listmonk/LANGUAGE-CLONE-BUTTON-SPEC B2) -- the Clone dialog's Language clone:
	// the eight /api/campaigns/:id/lang-clone routes, each with manage access to the campaign too.
	// Granting it to a person's role is the feature's go-live (gate G8); no migration grants it.
	PermCampaignsLangClone = "campaigns:lang_clone"

	// Fork (brand health, BRAND-HEALTH-SPEC D10).
	PermBrandsGet    = "brands:get"
	PermBrandsManage = "brands:manage"
	// Fork (usage decisions, integrations USAGE-DECISIONS-SPEC D3) -- accept or reject a lifecycle
	// series item on Brands > Usage. Read directly from PermissionsMap by cmd/usage_decisions.go's
	// canDecide (never HasPerm): Super Admin and API users are refused even holding it.
	PermBrandsDecide = "brands:decide"
	// Fork (approved brand logos, integrations LOGO-APPROVAL-SPEC D4) -- approve, reject or remove a
	// file on a brand's approved / rejected logo lists (POST /api/brands/:slug/logos). Grants that and
	// nothing else; it is NOT brands:manage and no route checks one for the other.
	PermBrandsLogos = "brands:logos"

	// Fork (list join triggers, LIST-JOIN-TRIGGER-SPEC D5) -- set or change a list's transactional
	// flag, and change the join trigger or brand of a list whose stored flag is true.
	PermListTransactional = "lists:transactional"

	// Fork (journey lists, integrations JOURNEY-LISTS-SPEC D6) -- edit, delete or hand-manage the
	// membership of a standard journey list (cmd isJourneyLockedList), set a standard trigger kind,
	// create a list carrying a reengage: tag. Held by Super Admin and the three system API roles
	// (granted by id in v6.2.36); the Active switch does not need it.
	PermListJourneys = "lists:journeys"
)

// PermListAnalytics (fork, brand roles, integrations listmonk/BRAND-ROLES-SPEC D2/D3) is the
// analytics level of a brand role, on a resolved list entry only. It is NEVER placed in
// ListPermissionsMap, GetListIDs or ManageListIDs (hazard H3): it reaches the analytics reads
// through AnalyticsScope alone.

// Base holds common fields shared across models.
type Base struct {
	ID        int       `db:"id" json:"id"`
	CreatedAt null.Time `db:"created_at" json:"created_at"`
	UpdatedAt null.Time `db:"updated_at" json:"updated_at"`
}

// User represents an admin user.
type User struct {
	Base

	Username string `db:"username" json:"username"`

	// For API users, this stores the SHA-256 token hash.
	Password null.String `db:"password" json:"password,omitempty"`

	PasswordLogin bool             `db:"password_login" json:"password_login"`
	Email         null.String      `db:"email" json:"email"`
	Name          string           `db:"name" json:"name"`
	Type          string           `db:"type" json:"type"`
	Status        string           `db:"status" json:"status"`
	Avatar        null.String      `db:"avatar" json:"avatar"`
	TwofaType     string           `db:"twofa_type" json:"twofa_type"`
	TwofaKey      null.String      `db:"twofa_key" json:"-"`
	LoggedInAt    null.Time        `db:"loggedin_at" json:"loggedin_at"`
	UserRoleID    int              `db:"user_role_id" json:"user_role_id,omitempty"`
	UserRoleName  string           `db:"user_role_name" json:"-"`
	ListRoleID    *int             `db:"list_role_id" json:"list_role_id,omitempty"`
	ListRoleName  null.String      `db:"list_role_name" json:"-"`
	UserRolePerms pq.StringArray   `db:"user_role_permissions" json:"-"`
	ListsPermsRaw *json.RawMessage `db:"list_role_perms" json:"-"`
	// Fork (brand roles, BRAND-ROLES-SPEC D4) -- the list role's brand grants, as stored.
	ListBrandsRaw *json.RawMessage `db:"list_role_brands" json:"-"`

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC D1). PasskeyCount is a get-user/get-users
	// subselect (zero on a login-user row). TwofaEnforced is IsTwofaEnforced() and TwofaRequired is
	// enforced AND the running process's security.require_twofa, both filled in setupUserFields.
	PasskeyCount  int  `db:"passkey_count" json:"passkey_count"`
	TwofaEnforced bool `db:"-" json:"twofa_enforced"`
	TwofaRequired bool `db:"-" json:"twofa_required"`

	// Fork (Claude connector access, integrations listmonk/CONNECTOR-ACCESS-SPEC D1/D2) -- may this
	// user sign in to the Claude connector. Read here; written only by user administration
	// (cmd/users.go binds a *bool that shadows this field), never by PUT /api/profile.
	ConnectorAccess bool `db:"connector_access" json:"connector_access"`

	// Fork (first sign-in password, integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D1/D2) -- the
	// current password was set by somebody else and must be replaced at the next sign-in. Read
	// here; written only by the create-user, update-user and update-user-profile queries, from the
	// value the handlers pass. A request body's value is never honoured.
	PasswordChangeRequired bool `db:"password_change_required" json:"password_change_required"`

	// Non-DB fields filled post-retrieval.
	UserRole struct {
		ID          int      `db:"-" json:"id"`
		Name        string   `db:"-" json:"name"`
		Permissions []string `db:"-" json:"permissions"`
	} `db:"-" json:"user_role"`

	ListRole           *ListRolePermissions        `db:"-" json:"list_role"`
	PermissionsMap     map[string]struct{}         `db:"-" json:"-"`
	ListPermissionsMap map[int]map[string]struct{} `db:"-" json:"-"`
	GetListIDs         []int                       `db:"-" json:"-"`
	ManageListIDs      []int                       `db:"-" json:"-"`
	// Fork (brand roles, BRAND-ROLES-SPEC D3) -- the lists reached only at the analytics level.
	// Read only through AnalyticsScope.
	AnalyticsListIDs []int `db:"-" json:"-"`
	HasPassword      bool  `db:"-" json:"-"`
}

type ListPermission struct {
	ID          int            `json:"id"`
	Name        string         `json:"name"`
	Permissions pq.StringArray `json:"permissions"`
	// Fork (brand roles, BRAND-ROLES-SPEC D4) -- the list's brand on a resolved brand-role entry.
	Brand string `json:"brand,omitempty"`
}

// BrandGrant (fork, brand roles, BRAND-ROLES-SPEC D1) is one role_brands row: Brand nil is All
// brands (analytics level only); Level is BrandLevelManage or BrandLevelAnalytics.
type BrandGrant struct {
	Brand *string `json:"brand"`
	Level string  `json:"level"`
}

const (
	BrandLevelManage    = "manage"
	BrandLevelAnalytics = "analytics"
)

type ListRolePermissions struct {
	ID    int              `db:"-" json:"id"`
	Name  string           `db:"-" json:"name"`
	Lists []ListPermission `db:"-" json:"lists"`
	// Fork (brand roles, BRAND-ROLES-SPEC D4) -- the role's brand grants; Lists is their resolution.
	Brands []BrandGrant `db:"-" json:"brands"`
}

type Role struct {
	Base

	Type        string         `db:"type" json:"type"`
	Name        null.String    `db:"name" json:"name"`
	Permissions pq.StringArray `db:"permissions" json:"permissions"`

	ListID   null.Int         `db:"list_id" json:"-"`
	ParentID null.Int         `db:"parent_id" json:"-"`
	ListsRaw json.RawMessage  `db:"list_permissions" json:"-"`
	Lists    []ListPermission `db:"-" json:"lists"`
}

type ListRole struct {
	Base

	Name null.String `db:"name" json:"name"`

	ListID   null.Int         `db:"list_id" json:"-"`
	ParentID null.Int         `db:"parent_id" json:"-"`
	ListsRaw json.RawMessage  `db:"list_permissions" json:"-"`
	Lists    []ListPermission `db:"-" json:"lists"`

	// Fork (brand roles, BRAND-ROLES-SPEC D5) -- the role's brand grants (role_brands); Lists is
	// their resolution (role_list_grants), kept for display.
	BrandsRaw json.RawMessage `db:"brand_grants" json:"-"`
	Brands    []BrandGrant    `db:"-" json:"brands"`
}

// ManageBrands (fork, brand opt-out guard -- integrations BRAND-OPTOUT-GUARD-SPEC D9/D10) returns
// the brand slugs the user's list role grants at the manage level, from the grants setupUserFields
// parsed once (ListRole.Brands). The All-brands grant is analytics-only and never counts
// (BRAND-ROLES D1), nor does an analytics grant on a brand. The one reader of "which brands may
// this user create lists for and import into".
func (u *User) ManageBrands() []string {
	if u.ListRole == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, g := range u.ListRole.Brands {
		if g.Brand == nil || *g.Brand == "" || g.Level != BrandLevelManage || seen[*g.Brand] {
			continue
		}
		seen[*g.Brand] = true
		out = append(out, *g.Brand)
	}
	return out
}

// ManagesBrand reports whether brand is one of ManageBrands.
func (u *User) ManagesBrand(brand string) bool {
	if brand == "" {
		return false
	}
	for _, b := range u.ManageBrands() {
		if b == brand {
			return true
		}
	}
	return false
}

// HasPerm checks if the user has a specific permission.
func (u *User) HasPerm(perm string) bool {
	// Short-circuit if the user is the primordial super admin.
	if u.UserRoleID == SuperAdminRoleID {
		return true
	}

	_, ok := u.PermissionsMap[perm]
	return ok
}

// HasListPerm checks if the user has get or manage access to the given list.
// perm is either PermGet or PermManage.
func (u *User) HasListPerm(types PermType, listIDs ...int) error {
	var permAll, perm string

	if types == 0 {
		return ErrPermDenied
	}

	if types&PermTypeGet != 0 {
		permAll = PermListGetAll
		perm = PermListGet
	} else if types&PermTypeManage != 0 {
		permAll = PermListManageAll
		perm = PermListManage
	}

	// Check if the user has permissions for all lists or the specific list.
	if u.HasPerm(permAll) {
		return nil
	}

	for _, id := range listIDs {
		if id > 0 {
			if !u.hasListPerm(perm, id) {
				return ErrPermDenied
			}
		}
	}

	return nil
}

func (u *User) hasListPerm(perm string, listID int) bool {
	// Short-circuit if the user is the primordial super admin.
	if u.UserRoleID == SuperAdminRoleID {
		return true
	}

	if _, ok := u.ListPermissionsMap[listID]; !ok {
		return false
	}

	_, ok := u.ListPermissionsMap[listID][perm]
	return ok
}

// GetPermittedLists returns a list of IDs the user has access to based on
// the given get / manage permissions. If the user has the blanket "*_all"
// permission (or the user is a super admin), then the bool is set to true and
// the list is nil as all lists are permitted.
func (u *User) GetPermittedLists(types PermType) (bool, []int) {
	if types == 0 {
		return false, nil
	}

	// Short-circuit if the user is the primordial super admin.
	if u.UserRoleID == SuperAdminRoleID {
		return true, nil
	}

	var (
		get    = types&PermTypeGet != 0
		manage = types&PermTypeManage != 0
	)

	// If the user has the list:get_all or list:manage_all permission, no
	// further checks are required.
	if get {
		if _, ok := u.PermissionsMap[PermListGetAll]; ok {
			return true, nil
		}
	}
	if manage {
		if _, ok := u.PermissionsMap[PermListManageAll]; ok {
			return true, nil
		}
	}

	if get {
		// If the user has per-list permissions, return that. Otherwise, let the
		// 'manage' permission check run.
		if len(u.GetListIDs) > 0 {
			out := make([]int, len(u.GetListIDs))
			copy(out, u.GetListIDs)
			return false, out
		}
	}

	if manage {
		// User has per-list permissions.
		out := make([]int, len(u.ManageListIDs))
		copy(out, u.ManageListIDs)
		return false, out
	}

	return false, nil
}

// FilterListsByPerm returns list IDs filtered by either of the given perms.
func (u *User) FilterListsByPerm(types PermType, listIDs []int) []int {
	if types == 0 {
		return nil
	}

	var (
		get    = types&PermTypeGet != 0
		manage = types&PermTypeManage != 0
	)

	// If the user has full list management permission,
	// no further checks are required.
	if get {
		if _, ok := u.PermissionsMap[PermListGetAll]; ok {
			return listIDs
		}
	}
	if manage {
		if _, ok := u.PermissionsMap[PermListManageAll]; ok {
			return listIDs
		}
	}

	out := make([]int, 0, len(listIDs))
	for _, id := range listIDs {
		// Check if it exists in the map.
		if l, ok := u.ListPermissionsMap[id]; ok {
			// Check if any of the given permission exists for it.
			if get {
				if _, ok := l[PermListGet]; ok {
					out = append(out, id)
				}
			} else if manage {
				if _, ok := l[PermListManage]; ok {
					out = append(out, id)
				}
			}
		}
	}

	return out
}

// GetPermittedListIDs filters the given list IDs by the user's get/manage
// permissions and returns the filtered set. Unlike `FilterListsByPerm()`, if no
// IDs are present (empty input or 0 permitted lists), it falls back to the user's
// permitted list IDs if any. This is useful for endpoints which accept a few IDs
// or the lack of which implies "all".
func (u *User) GetPermittedListIDs(listIDs []int) []int {
	listIDs = u.FilterListsByPerm(PermTypeGet|PermTypeManage, listIDs)
	if len(listIDs) == 0 {
		if _, ok := u.PermissionsMap[PermSubscribersGetAll]; !ok {
			if len(u.GetListIDs) > 0 {
				return u.GetListIDs
			}
			return []int{-1}
		}
	}
	return listIDs
}

// AnalyticsScope (fork, brand roles, integrations listmonk/BRAND-ROLES-SPEC D3) is the list scope
// of the ANALYTICS reads only -- the Campaign Analytics picker, the Campaign Matrix, the
// per-campaign analytics read and the Dashboard -- and the only reader of AnalyticsListIDs: the
// existing get|manage scope (GetPermittedLists) united with the lists reached only at the analytics
// level. hasAll is GetPermittedLists' (Super Admin, lists:get_all, lists:manage_all). Every other
// list-permission call site keeps GetPermittedLists and never sees an analytics-only list (H3).
func (u *User) AnalyticsScope() (bool, []int) {
	hasAll, ids := u.GetPermittedLists(PermTypeGet | PermTypeManage)
	if hasAll {
		return true, nil
	}

	out := make([]int, 0, len(ids)+len(u.AnalyticsListIDs))
	seen := make(map[int]struct{}, cap(out))
	for _, set := range [][]int{ids, u.AnalyticsListIDs} {
		for _, id := range set {
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				out = append(out, id)
			}
		}
	}
	return false, out
}

// FilterAnalyticsLists (fork, brand roles, BRAND-ROLES-SPEC D3) narrows requested list ids to the
// AnalyticsScope -- the analytics reads' replacement for FilterListsByPerm(get|manage, ids). Under
// blanket access the ids are returned unchanged. Never nil.
func (u *User) FilterAnalyticsLists(listIDs []int) []int {
	hasAll, scope := u.AnalyticsScope()
	if hasAll {
		if listIDs == nil {
			return []int{}
		}
		return listIDs
	}
	in := make(map[int]struct{}, len(scope))
	for _, id := range scope {
		in[id] = struct{}{}
	}
	out := make([]int, 0, len(listIDs))
	for _, id := range listIDs {
		if _, ok := in[id]; ok {
			out = append(out, id)
		}
	}
	return out
}
