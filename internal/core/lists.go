package core

import (
	"database/sql"
	"net/http"

	"github.com/gofrs/uuid/v5"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
)

type listType struct {
	ID   int    `json:"id"`
	UUID string `json:"uuid"`
	Type string `json:"type"`
}

// GetLists gets all lists optionally filtered by type and status.
func (c *Core) GetLists(typ, status string, getAll bool, permittedIDs []int) ([]models.List, error) {
	out := []models.List{}

	if err := c.q.GetLists.Select(&out, typ, status, "id", getAll, pq.Array(permittedIDs)); err != nil {
		c.log.Printf("error fetching lists: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.lists}", "error", pqErrMsg(err)))
	}

	// Replace null tags. (Fork: no Go re-sum of subscriber_statuses here -- get-lists carries no
	// counts at all, and the counted paths sum in SQL; see GetList.)
	for i, l := range out {
		if l.Tags == nil {
			out[i].Tags = []string{}
		}
	}

	return out, nil
}

// QueryLists gets multiple lists based on multiple query params. Along with the  paginated and sliced
// results, the total number of lists in the DB is returned. Fork (global brand, GLOBAL-BRAND-SPEC
// D6) -- noBrand keeps only the lists with no brand tag. Fork (campaign lists, CAMPAIGN-LISTS-SPEC
// D7) -- hideSystem drops the hidden system lists (the SQL twin of cmd isHiddenSystemList).
// Fork (brand groups, integrations BRAND-GROUPS-SPEC D5) -- brands: keep only the lists whose
// brand (list_brand_tag) equals one of them; empty = no filter. ANDed with the permission scoping.
func (c *Core) QueryLists(searchStr, typ, optin, status string, tags []string, orderBy, order string, getAll bool, permittedIDs []int, noBrand bool, brands []string, hideSystem bool, offset, limit int) ([]models.List, int, error) {
	_ = c.refreshCache(matListSubStats, false)

	if tags == nil {
		tags = []string{}
	}
	if brands == nil {
		brands = []string{}
	}

	var (
		out            = []models.List{}
		queryStr, stmt = makeSearchQuery(searchStr, orderBy, order, c.q.QueryLists, listQuerySortFields)
	)
	if err := c.db.Select(&out, stmt, 0, "", queryStr, typ, optin, status, pq.StringArray(tags), getAll, pq.Array(permittedIDs), offset, limit, noBrand, hideSystem, pq.StringArray(brands)); err != nil {
		c.log.Printf("error fetching lists: %v", err)
		return nil, 0, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.lists}", "error", pqErrMsg(err)))
	}

	total := 0
	if len(out) > 0 {
		total = out[0].Total

		// Replace null tags.
		for i, l := range out {
			if l.Tags == nil {
				out[i].Tags = []string{}
			}
		}
	}

	return out, total, nil
}

// GetList gets a list by its ID or UUID.
func (c *Core) GetList(id int, uuid string) (models.List, error) {
	var uu any
	if uuid != "" {
		uu = uuid
	}

	var res []models.List
	queryStr, stmt := makeSearchQuery("", "", "", c.q.QueryLists, nil)
	// The hide_system bind is always false here (CAMPAIGN-LISTS-SPEC D7) -- a hidden list is
	// always readable by id. Fork (brand groups, integrations BRAND-GROUPS-SPEC D5) -- the last
	// bind is the brand filter ($14), always empty here (no filter).
	if err := c.db.Select(&res, stmt, id, uu, queryStr, "", "", "", pq.StringArray{}, true, nil, 0, 1, false, false, pq.StringArray{}); err != nil {
		c.log.Printf("error fetching lists: %v", err)
		return models.List{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.lists}", "error", pqErrMsg(err)))
	}

	if len(res) == 0 {
		return models.List{}, echo.NewHTTPError(http.StatusBadRequest,
			c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.list}"))
	}

	// Fork: subscriber_count is summed by query-lists itself (the statuses CTE), so upstream's
	// re-sum of subscriber_statuses here doubled the single-list GET (found 2026-10-19: 386 on a
	// 193-member list; the paged QueryLists never re-summed and was right).
	out := res[0]
	if out.Tags == nil {
		out.Tags = []string{}
	}

	return out, nil
}

// GetListsByOptin returns lists by optin type.
func (c *Core) GetListsByOptin(ids []int, optinType string) ([]models.List, error) {
	out := []models.List{}
	if err := c.q.GetListsByOptin.Select(&out, optinType, pq.Array(ids), nil); err != nil {
		c.log.Printf("error fetching lists for opt-in: %s", pqErrMsg(err))
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.list}", "error", pqErrMsg(err)))
	}

	return out, nil
}

// GetListTypes returns lists by their IDs or UUIDs.
// If ids is given, then the map returned has the list IDs as keys,
// otherwise, they have UUIDs as the keys.
// Note: This is a really weird and awkward API. Ideally, Go Generics
// should've somehow supported generic struct methods.
func (c *Core) GetListTypes(ids []int, uuids []string) (map[any]string, error) {
	res := []listType{}

	out := map[any]string{}
	if err := c.q.GetListTypes.Select(&res, pq.Array(ids), pq.StringArray(uuids)); err != nil {
		c.log.Printf("error fetching list types: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.list}", "error", pqErrMsg(err)))
	}

	isIDs := ids != nil
	for _, r := range res {
		if isIDs {
			out[r.ID] = r.Type
		} else {
			out[r.UUID] = r.Type
		}
	}

	return out, nil
}

// CreateList creates a new list.
func (c *Core) CreateList(l models.List) (models.List, error) {
	uu, err := uuid.NewV4()
	if err != nil {
		c.log.Printf("error generating UUID: %v", err)
		return models.List{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUUID", "error", err.Error()))
	}

	if l.Type == "" {
		l.Type = models.ListTypePrivate
	}
	if l.Optin == "" {
		l.Optin = models.ListOptinSingle
	}
	if l.Status == "" {
		l.Status = models.ListStatusActive
	}

	// Insert and read ID.
	var newID int
	l.UUID = uu.String()
	if err := c.q.CreateList.Get(&newID, l.UUID, l.Name, l.Type, l.Optin, l.Status, pq.StringArray(normalizeListTags(l.Tags)), l.Description); err != nil {
		c.log.Printf("error creating list: %v", err)
		return models.List{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorCreating", "name", "{globals.terms.list}", "error", pqErrMsg(err)))
	}

	return c.GetList(newID, "")
}

// UpdateList updates a given list. l.Tags is stored as given (the caller has already added the
// brand projection when the request named a brand); keepReserved (the request carried no brand)
// keeps the list's current brand:/from:/site: tags, merged in the one update-list statement
// (BRAND-PICKER-SPEC D2). Fork (journey lists, JOURNEY-LISTS-SPEC review F4) -- by is the
// request's user: archiving an active list turns its Active switch off, stamped with it.
func (c *Core) UpdateList(id int, l models.List, keepReserved bool, by string) (models.List, error) {
	errUpd := func(err error) error {
		c.log.Printf("error updating list: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.list}", "error", pqErrMsg(err)))
	}
	// Fork (naming standard, NAMING-STANDARD-SPEC §4.2) -- the former-name rule in the same
	// transaction, before the write (it reads the stored name); a no-op for an unchanged or empty
	// (kept) name.
	tx, err := c.db.Beginx()
	if err != nil {
		return models.List{}, errUpd(err)
	}
	defer tx.Rollback()
	if err := c.recordFormerNameTx(tx, models.NameKindList, id, l.Name); err != nil {
		return models.List{}, errUpd(err)
	}
	res, err := tx.Stmtx(c.q.UpdateList).Exec(id, l.Name, l.Type, l.Optin, l.Status, pq.StringArray(normalizeListTags(l.Tags)), l.Description, keepReserved, by)
	if err != nil {
		return models.List{}, errUpd(err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return models.List{}, echo.NewHTTPError(http.StatusBadRequest,
			c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.list}"))
	}
	if err := tx.Commit(); err != nil {
		return models.List{}, errUpd(err)
	}

	return c.GetList(id, "")
}

// UpdateListSunset stores a list's re-engagement queue countdown verbatim (fork, sunset v2 --
// integrations SUNSET-V2-SPEC D8; the caller has validated its shape). A missing list is a 404.
func (c *Core) UpdateListSunset(id int, sunset []byte) error {
	res, err := c.q.UpdateListSunset.Exec(id, string(sunset))
	if err != nil {
		c.log.Printf("error updating list sunset: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.list}", "error", pqErrMsg(err)))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return echo.NewHTTPError(http.StatusNotFound,
			c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.list}"))
	}
	return nil
}

// UpdateListTrigger stores a list's RESULTING join trigger (nil = NULL) and transactional flag
// with the audit stamp user (fork, list join triggers -- LIST-JOIN-TRIGGER-SPEC D4; the caller
// has validated and normalized the trigger). One statement that no-ops when neither differs from
// the stored row; changed reports whether it wrote.
//
// Fork (journey lists, integrations JOURNEY-LISTS-SPEC D3) -- brandChanged is "the request changed
// the list's brand": with a join_trigger or transactional change it turns an active list's Active
// switch off in the same statement.
func (c *Core) UpdateListTrigger(id int, joinTrigger []byte, transactional bool, setBy string, brandChanged bool) (bool, error) {
	var jt any
	if len(joinTrigger) > 0 {
		jt = string(joinTrigger)
	}
	res, err := c.q.UpdateListTrigger.Exec(id, jt, transactional, setBy, brandChanged)
	if err != nil {
		c.log.Printf("error updating list trigger: %v", err)
		return false, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.list}", "error", pqErrMsg(err)))
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// UpdateListActive writes a list's Active switch with its two stamps (fork, journey lists --
// integrations JOURNEY-LISTS-SPEC D2.4). changed is false when the value was already stored.
func (c *Core) UpdateListActive(id int, active bool, by string) (bool, error) {
	res, err := c.q.UpdateListActive.Exec(id, active, by)
	if err != nil {
		c.log.Printf("error updating list active: %v", err)
		return false, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.list}", "error", pqErrMsg(err)))
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ListHasRunningEvergreen reports whether a running evergreen campaign targets the list -- the ONE
// definition of "a running automation on this list" (JOURNEY-LISTS-SPEC D2.3/D2a).
func (c *Core) ListHasRunningEvergreen(id int) (bool, error) {
	var ok bool
	if err := c.q.GetListRunningEvergreen.Get(&ok, id); err != nil {
		c.log.Printf("error reading list running evergreen: %v", err)
		return false, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaigns}", "error", pqErrMsg(err)))
	}
	return ok, nil
}

// CountListOptoutConflicts (fork, brand opt-out guard -- integrations BRAND-OPTOUT-GUARD-SPEC D4) is
// the list side of the guard: list id's non-unsubscribed rows whose subscriber holds a brand opt-out
// record for brand.
func (c *Core) CountListOptoutConflicts(id int, brand string) (int, error) {
	var n int
	if err := c.q.CountListOptoutConflicts.Get(&n, id, brand); err != nil {
		c.log.Printf("error counting list opt-out conflicts: %v", err)
		return 0, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.list}", "error", pqErrMsg(err)))
	}
	return n, nil
}

// UpdateListTriggerSync stores the reconciler's write-back verbatim (fork, list join triggers --
// LIST-JOIN-TRIGGER-SPEC D6; the caller has validated its shape). A missing list is a 404.
func (c *Core) UpdateListTriggerSync(id int, doc []byte) error {
	res, err := c.q.UpdateListTriggerSync.Exec(id, string(doc))
	if err != nil {
		c.log.Printf("error updating list trigger sync: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.list}", "error", pqErrMsg(err)))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return echo.NewHTTPError(http.StatusNotFound,
			c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.list}"))
	}
	return nil
}

// DeleteList deletes a list.
func (c *Core) DeleteList(id int) error {
	return c.DeleteLists([]int{id}, "", true, nil)
}

// DeleteLists deletes multiple lists.
func (c *Core) DeleteLists(ids []int, query string, getAll bool, permittedIDs []int) error {
	var queryStr string

	if len(ids) > 0 {
		queryStr = ""
	} else {
		queryStr = makeSearchString(query)
	}

	if _, err := c.q.DeleteLists.Exec(pq.Array(ids), queryStr, getAll, pq.Array(permittedIDs)); err != nil {
		c.log.Printf("error deleting lists: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorDeleting", "name", "{globals.terms.lists}", "error", pqErrMsg(err)))
	}
	return nil
}

// Fork (BRAND-PICKER-SPEC D4) -- the locked lists (models.LockedListNames).

type lockedList struct {
	ID   int    `db:"id"`
	Name string `db:"name"`
}

// LockedListsOf returns the names of the given lists that are locked, in id order.
func (c *Core) LockedListsOf(ids []int) ([]string, error) {
	var res []lockedList
	if err := c.q.GetLockedLists.Select(&res, pq.Array(ids), pq.StringArray(models.LockedListNames)); err != nil {
		c.log.Printf("error reading locked lists: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.lists}", "error", pqErrMsg(err)))
	}
	out := make([]string, 0, len(res))
	for _, r := range res {
		out = append(out, r.Name)
	}
	return out, nil
}

// StepListAdd returns the first step list (no_purchase or post_purchase) among listIDs on which the write would add
// a membership row (fork, integrations JOURNEY-UX-SPEC A1.1): any of them when existing is empty
// (a new subscriber, an import, a by-query add), else one on which some subscriber in existing
// has no row yet. found is false when the write adds no step-list row.
func (c *Core) StepListAdd(existing, listIDs []int) (id int, name string, found bool, err error) {
	if len(listIDs) == 0 {
		return 0, "", false, nil
	}
	if existing == nil {
		existing = []int{}
	}
	var row lockedList
	err = c.q.GetStepListAdd.Get(&row, pq.Array(existing), pq.Array(listIDs))
	if err == sql.ErrNoRows {
		return 0, "", false, nil
	}
	if err != nil {
		c.log.Printf("error reading step lists: %v", err)
		return 0, "", false, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.lists}", "error", pqErrMsg(err)))
	}
	return row.ID, row.Name, true, nil
}

// GetSubscriberListIDs returns every list the subscriber has a membership row on, any status
// (fork, journey lists -- integrations JOURNEY-LISTS-SPEC D7 M2/M3).
func (c *Core) GetSubscriberListIDs(subID int) ([]int, error) {
	out := []int{}
	if err := c.q.GetSubscriberListIDs.Select(&out, subID); err != nil {
		c.log.Printf("error reading subscriber lists: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.lists}", "error", pqErrMsg(err)))
	}
	return out, nil
}

// CountListsByName returns how many lists carry exactly this name.
func (c *Core) CountListsByName(name string) (int, error) {
	var n int
	if err := c.q.CountListsByName.Get(&n, name); err != nil {
		c.log.Printf("error counting lists: %v", err)
		return 0, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.lists}", "error", pqErrMsg(err)))
	}
	return n, nil
}

// ListsMatchingDeleteQuery returns the ids and names a by-query DeleteLists would remove (the
// delete-lists predicate exactly), so the caller can refuse it whole when one is locked.
func (c *Core) ListsMatchingDeleteQuery(query string, getAll bool, permittedIDs []int) ([]int, []string, error) {
	var res []lockedList
	if err := c.q.GetDeleteListsByQ.Select(&res, makeSearchString(query), getAll, pq.Array(permittedIDs)); err != nil {
		c.log.Printf("error reading lists to delete: %v", err)
		return nil, nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.lists}", "error", pqErrMsg(err)))
	}
	ids := make([]int, 0, len(res))
	names := make([]string, 0, len(res))
	for _, r := range res {
		ids = append(ids, r.ID)
		names = append(names, r.Name)
	}
	return ids, names, nil
}
