package core

// Fork (campaign mode Phase 5, integrations listmonk/CAMPAIGN-GROUP-EDIT-SPEC D1/D5/D6) -- the group
// Edit's database half: the set resolver and the collision check (both built at call time from the
// campaign_groups.go constants -- no second copy of the grouping rule), the tags rule of a set write,
// and the one write transaction (lock first, then each member's statements). The decisions -- which
// fields apply, which are writable, what is validated -- are cmd/campaign_set.go's.

import (
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"sort"
	"unicode/utf8"

	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
	"gopkg.in/volatiletech/null.v6"
)

// CampaignSetAttribs are the six attribs keys a set write may set or remove (D6). No other key is
// ever written by WriteCampaignSet.
var CampaignSetAttribs = []string{
	models.SmartSendingAttrib, models.PromoCodeAttrib, models.PromoStepAttrib, models.PromoTagsAttrib,
	models.AudienceAttrib, models.SilentSkipAttrib,
}

// campaignSetStmt is the resolver (D1): over the anchor $1 -- whether it exists, its set key, and the
// ids of every campaign whose set key equals it (any status, kind, list or caller scope), ascending.
// The name-key pre-filter only narrows the scan; equality is on the whole set key.
func campaignSetStmt() string {
	key := func(alias string) string {
		return SetKeySQL(GroupBrandSQL(alias+".id"), CodeKeySQL(alias), NameKeySQL(alias+".name"))
	}
	return `WITH a AS (SELECT ` + key("ac") + ` AS k, ` + NameKeySQL("ac.name") + ` AS nk FROM campaigns ac WHERE ac.id = $1)
SELECT EXISTS (SELECT 1 FROM a) AS found, (SELECT k FROM a) AS k,
    COALESCE((SELECT ARRAY_AGG(c.id ORDER BY c.id) FROM campaigns c
        WHERE ` + NameKeySQL("c.name") + ` = (SELECT nk FROM a) AND ` + key("c") + ` = (SELECT k FROM a)), '{}') AS ids`
}

// ResolveCampaignSet returns the ids of the anchor's set, ascending: 404 for an unknown anchor, 400
// campaigns.group.notASet for an anchor with no group brand (its set key is NULL).
func (c *Core) ResolveCampaignSet(anchor int) ([]int, error) {
	var row struct {
		Found bool          `db:"found"`
		Key   null.String   `db:"k"`
		IDs   pq.Int64Array `db:"ids"`
	}
	if err := c.db.Get(&row, campaignSetStmt(), anchor); err != nil {
		c.log.Printf("error resolving campaign set: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaigns}", "error", pqErrMsg(err)))
	}
	if !row.Found {
		return nil, echo.NewHTTPError(http.StatusNotFound, c.i18n.Ts("globals.messages.notFound", "name", "{globals.terms.campaign}"))
	}
	if !row.Key.Valid {
		return nil, echo.NewHTTPError(http.StatusBadRequest, c.i18n.T("campaigns.group.notASet"))
	}
	out := make([]int, 0, len(row.IDs))
	for _, id := range row.IDs {
		out = append(out, int(id))
	}
	return out, nil
}

// CampaignSetPair is one member's (name, code) after a write (D5 Collision): NewName / NewCode say
// whether the request's value replaces the stored one for that member.
type CampaignSetPair struct {
	ID      int
	NewName bool
	NewCode bool
}

// CampaignSetCollides (D5 Collision) reports whether a campaign that is NOT one of the members, of the
// anchor's group brand, holds any member's (name key, code key) pair after the write. Pairs compare
// with the code key's NULL read as the empty string, as SetKeySQL does. It reads every campaign of the brand and answers one
// bit -- never an id or a name.
func (c *Core) CampaignSetCollides(anchor int, pairs []CampaignSetPair, name, code string) (bool, error) {
	ids := make([]int, 0, len(pairs))
	newName := make([]bool, 0, len(pairs))
	newCode := make([]bool, 0, len(pairs))
	for _, p := range pairs {
		ids = append(ids, p.ID)
		newName = append(newName, p.NewName)
		newCode = append(newCode, p.NewCode)
	}
	stmt := `WITH b AS (SELECT ` + GroupBrandSQL("$1::INT") + ` AS brand),
p AS (
    SELECT (CASE WHEN x.nn THEN ` + NameKeySQL("$5::TEXT") + ` ELSE ` + NameKeySQL("c.name") + ` END) AS nk,
        COALESCE(CASE WHEN x.nc THEN NULLIF(` + NameKeySQL("$6::TEXT") + `, '') ELSE ` + CodeKeySQL("c") + ` END, '') AS ck
    FROM UNNEST($2::INT[], $3::BOOLEAN[], $4::BOOLEAN[]) AS x(id, nn, nc) JOIN campaigns c ON (c.id = x.id)
)
SELECT EXISTS (
    SELECT 1 FROM campaigns o JOIN p ON (` + NameKeySQL("o.name") + ` = p.nk AND COALESCE(` + CodeKeySQL("o") + `, '') = p.ck)
    WHERE NOT (o.id = ANY($2::INT[])) AND ` + GroupBrandSQL("o.id") + ` = (SELECT brand FROM b)
)`
	var out bool
	if err := c.db.Get(&out, stmt, anchor, pq.Array(ids), pq.Array(newName), pq.Array(newCode), name, code); err != nil {
		c.log.Printf("error checking campaign set collision: %v", err)
		return false, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.campaigns}", "error", pqErrMsg(err)))
	}
	return out, nil
}

// CampaignSetTags applies UpdateCampaignTags' rule to a set write's tags (D4): both arrays normalised
// (normalizeTags), nothing left in either, a tag over MaxTagLen and a tag in both are a 400;
// duplicates inside add collapse. UpdateCampaignTags is not shared because its statement runs outside
// the set write's transaction (CAMPAIGN-GROUP-EDIT-SPEC D8 keeps it unmodified).
func (c *Core) CampaignSetTags(add, remove []string) ([]string, []string, error) {
	invalid := echo.NewHTTPError(http.StatusBadRequest, c.i18n.Ts("globals.messages.invalidFields", "name", "tags"))
	add, remove = normalizeTags(add), normalizeTags(remove)
	if len(add)+len(remove) == 0 {
		return nil, nil, invalid
	}
	uniq := []string{}
	for _, t := range add {
		if utf8.RuneCountInString(t) > MaxTagLen || slices.Contains(remove, t) {
			return nil, nil, invalid
		}
		if !slices.Contains(uniq, t) {
			uniq = append(uniq, t)
		}
	}
	for _, t := range remove {
		if utf8.RuneCountInString(t) > MaxTagLen {
			return nil, nil, invalid
		}
	}
	if remove == nil {
		remove = []string{}
	}
	return uniq, remove, nil
}

// CampaignSetWrite is one member's write (D6). Status is the status D5 evaluated (the lock compares
// it). Name non-nil renames; TagsAdd/TagsRemove non-nil run the tags statement; Fields runs
// update-campaign-set-fields with the named columns and attribs keys only.
type CampaignSetWrite struct {
	ID     int
	Status string

	Name *string

	Tags       bool
	TagsAdd    []string
	TagsRemove []string

	Fields        bool
	SetSendAt     bool
	SendAt        null.Time
	SetFromEmail  bool
	FromEmail     string
	AttribsSet    map[string]any
	AttribsRemove []string
}

// WriteCampaignSet runs the set write in ONE transaction (D6): the row lock first over every member
// of the set (ids, ascending) -- the locked rows must be exactly the set and each status the one D5
// evaluated (status), else 409 campaigns.group.changed and nothing is written -- then each write's
// statements. beforeLock (nil in production) runs just before the lock (the E11 test hook). Any
// other error rolls back with a 500.
// Fork (campaign action log) -- actor is recorded for each member the write unschedules or
// reschedules.
func (c *Core) WriteCampaignSet(ids []int, status map[int]string, writes []CampaignSetWrite, beforeLock func(), actor models.CampaignActor) error {
	fail := func(err error) error {
		c.log.Printf("error writing campaign set: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.campaigns}", "error", pqErrMsg(err)))
	}

	tx, err := c.db.Beginx()
	if err != nil {
		return fail(err)
	}
	defer tx.Rollback()

	if beforeLock != nil {
		beforeLock()
	}

	var locked []struct {
		ID     int    `db:"id"`
		Status string `db:"status"`
	}
	if err := tx.Stmtx(c.q.LockCampaignSet).Select(&locked, pq.Array(ids)); err != nil {
		return fail(err)
	}
	want := append([]int(nil), ids...)
	sort.Ints(want)
	changed := echo.NewHTTPError(http.StatusConflict, c.i18n.T("campaigns.group.changed"))
	if len(locked) != len(want) {
		return changed
	}
	for i, l := range locked {
		if l.ID != want[i] || status[l.ID] != l.Status {
			return changed
		}
	}

	// Fork (campaign action log, stage-4 S1) -- each fields write's member as locked: its status and
	// send time before the write (the rows are already locked above), for the action rows below.
	prev := map[int]campaignActionState{}
	for _, w := range writes {
		if !w.Fields {
			continue
		}
		st, err := c.lockCampaignActionStateTx(tx, w.ID)
		if err != nil {
			return fail(err)
		}
		prev[w.ID] = st
	}

	for _, w := range writes {
		if w.Name != nil {
			if _, err := tx.Stmtx(c.q.RecordFormerName).Exec(models.NameKindCampaign, w.ID, *w.Name); err != nil {
				return fail(err)
			}
			var got int
			if err := tx.Stmtx(c.q.RenameCampaign).Get(&got, w.ID, *w.Name); err != nil {
				return fail(err)
			}
		}
		if w.Tags {
			var out pq.StringArray
			if err := tx.Stmtx(c.q.UpdateCampaignTags).Get(&out, w.ID, pq.StringArray(w.TagsAdd), pq.StringArray(w.TagsRemove)); err != nil {
				return fail(err)
			}
		}
		if w.Fields {
			set := models.JSON{}
			for k, v := range w.AttribsSet {
				if slices.Contains(CampaignSetAttribs, k) {
					set[k] = v
				}
			}
			remove := []string{}
			for _, k := range w.AttribsRemove {
				if slices.Contains(CampaignSetAttribs, k) {
					remove = append(remove, k)
				}
			}
			var got int
			if err := tx.Stmtx(c.q.UpdateCampaignSetFields).Get(&got, w.ID, w.SetSendAt, w.SendAt, w.SetFromEmail, w.FromEmail,
				set, pq.StringArray(remove)); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return changed
				}
				return fail(err)
			}
		}
	}

	// Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D3 (c)) -- one row per member whose
	// fields write changed its status (a cleared send time on a scheduled member: an unschedule) or
	// moved a scheduled member's send time (a reschedule, stage-4 S1), against the state read above,
	// in this transaction. After every write, so the row carries the member's name as this write
	// leaves it.
	var recorded []models.CampaignAction
	for _, w := range writes {
		if !w.Fields {
			continue
		}
		row, err := c.recordTransitionTx(tx, w.ID, prev[w.ID], actor)
		if err != nil {
			return fail(err)
		}
		if row != nil {
			recorded = append(recorded, *row)
		}
	}

	if err := tx.Commit(); err != nil {
		return fail(err)
	}
	c.logCampaignActions(recorded...)
	return nil
}
