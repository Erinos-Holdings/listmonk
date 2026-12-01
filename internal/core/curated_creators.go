package core

import (
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
	"gopkg.in/volatiletech/null.v6"
)

// Fork (audience select, integrations listmonk/AUDIENCE-SELECT-SPEC D9/D10). The curated-creator
// registry's store: the integrations HandleListmonkSync Creator leg and CreatorMirrorReconcile PUT one
// row per Komigo creator identity; audience_members (schema.sql) excludes every active one's email hash
// from every audience. The fork stores; it decides no audience here.

// CuratedCreatorRow is one registry row to upsert (already validated and de-duplicated by the handler).
// A nil CanceledAt is SQL NULL (active).
type CuratedCreatorRow struct {
	CreatorID  string
	EmailHash  string
	CanceledAt *time.Time
	AsOf       time.Time
}

// CuratedKept is a row the upsert did NOT write because the stored as_of is newer: the STORED as_of and
// canceled_at.
type CuratedKept struct {
	CreatorID  string    `db:"creator_id" json:"creator_id"`
	AsOf       time.Time `db:"as_of" json:"as_of"`
	CanceledAt null.Time `db:"canceled_at" json:"canceled_at"`
}

// UpsertCuratedCreators writes every row in one statement (newer wins). Returns the rows written (input
// rows minus kept) and the kept rows.
func (c *Core) UpsertCuratedCreators(rows []CuratedCreatorRow) (int, []CuratedKept, error) {
	kept := []CuratedKept{}
	if len(rows) == 0 {
		return 0, kept, nil
	}
	var (
		ids    = make([]string, len(rows))
		hashes = make([]string, len(rows))
		cans   = make([]null.Time, len(rows))
		ats    = make([]time.Time, len(rows))
	)
	for i, r := range rows {
		ids[i], hashes[i], ats[i] = r.CreatorID, r.EmailHash, r.AsOf
		if r.CanceledAt != nil {
			cans[i] = null.TimeFrom(*r.CanceledAt)
		}
	}
	if err := c.q.UpsertCuratedCreators.Select(&kept, pq.Array(ids), pq.Array(hashes), pq.Array(cans), pq.Array(ats)); err != nil {
		c.log.Printf("error upserting curated_creators: %v", err)
		return 0, nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "curated_creators", "error", pqErrMsg(err)))
	}
	return len(rows) - len(kept), kept, nil
}

// CuratedCreatorsSummary is the freshness read and the census check (no parameter).
type CuratedCreatorsSummary struct {
	Rows           int       `db:"rows" json:"rows"`
	Active         int       `db:"active" json:"active"`
	LastReceivedAt null.Time `db:"last_received_at" json:"last_received_at"`
}

// GetCuratedCreatorsSummary returns {rows, active, last_received_at}.
func (c *Core) GetCuratedCreatorsSummary() (CuratedCreatorsSummary, error) {
	var out CuratedCreatorsSummary
	if err := c.q.GetCuratedCreatorsSummary.Get(&out); err != nil {
		c.log.Printf("error fetching curated_creators summary: %v", err)
		return out, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "curated_creators", "error", pqErrMsg(err)))
	}
	return out, nil
}

// CuratedCreatorOut is one stored row.
type CuratedCreatorOut struct {
	CreatorID  string    `db:"creator_id" json:"creator_id"`
	EmailHash  string    `db:"email_hash" json:"email_hash"`
	CanceledAt null.Time `db:"canceled_at" json:"canceled_at"`
	AsOf       time.Time `db:"as_of" json:"as_of"`
	ReceivedAt time.Time `db:"received_at" json:"received_at"`
}

// GetCuratedCreator returns one identity's row, or nil when none is stored.
func (c *Core) GetCuratedCreator(id string) (*CuratedCreatorOut, error) {
	out := []CuratedCreatorOut{}
	if err := c.q.GetCuratedCreator.Select(&out, id); err != nil {
		c.log.Printf("error fetching curated_creators row: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "curated_creators", "error", pqErrMsg(err)))
	}
	if len(out) == 0 {
		return nil, nil
	}
	return &out[0], nil
}

// GetCuratedCreatorsPage returns the rows with creator_id > after, ordered by id, at most limit (D10).
func (c *Core) GetCuratedCreatorsPage(after string, limit int) ([]CuratedCreatorOut, error) {
	out := []CuratedCreatorOut{}
	if err := c.q.GetCuratedCreatorsPage.Select(&out, after, limit); err != nil {
		c.log.Printf("error paging curated_creators: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "curated_creators", "error", pqErrMsg(err)))
	}
	return out, nil
}

// GetCharityCreatorsPage returns the charity feed rows with creator_id > after, ordered by id, at most
// limit (D10).
func (c *Core) GetCharityCreatorsPage(after string, limit int) ([]CharityCreatorOut, error) {
	out := []CharityCreatorOut{}
	if err := c.q.GetCharityCreatorsPage.Select(&out, after, limit); err != nil {
		c.log.Printf("error paging charity_creators: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "charity_creators", "error", pqErrMsg(err)))
	}
	return out, nil
}
