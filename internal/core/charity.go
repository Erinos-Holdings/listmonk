package core

import (
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
	"gopkg.in/volatiletech/null.v6"
)

// Fork (charity audience, integrations listmonk/CHARITY-AUDIENCE-SPEC D5). The charity feed's store:
// the integrations HandleListmonkSync Site-Config leg and scripts/backfill-charity-creators.ts PUT one
// row per creator; charity_audience (schema.sql) reads them at the claim and the count. The fork
// stores and counts; it decides no audience here.

// CharityCreatorRow is one feed row to upsert (already validated and de-duplicated by the handler).
// A nil pointer is SQL NULL.
type CharityCreatorRow struct {
	CreatorID    string
	Slug         *string
	CharityID    *string
	DonationType *string
	BrandingName *string
	Tier         *string
	AsOf         time.Time
}

// CharityKept is a row the upsert did NOT write because the stored as_of is newer: the STORED as_of
// and charity_id.
type CharityKept struct {
	CreatorID string      `db:"creator_id" json:"creator_id"`
	AsOf      time.Time   `db:"as_of" json:"as_of"`
	CharityID null.String `db:"charity_id" json:"charity_id"`
}

// UpsertCharityCreators writes every row in one statement (newer wins; a NULL slug keeps the stored
// one). Returns the rows written (input rows minus kept) and the kept rows.
func (c *Core) UpsertCharityCreators(rows []CharityCreatorRow) (int, []CharityKept, error) {
	kept := []CharityKept{}
	if len(rows) == 0 {
		return 0, kept, nil
	}
	var (
		ids   = make([]string, len(rows))
		slugs = make([]*string, len(rows))
		chs   = make([]*string, len(rows))
		dts   = make([]*string, len(rows))
		bns   = make([]*string, len(rows))
		tiers = make([]*string, len(rows))
		ats   = make([]time.Time, len(rows))
	)
	for i, r := range rows {
		ids[i], slugs[i], chs[i], dts[i], bns[i], tiers[i], ats[i] = r.CreatorID, r.Slug, r.CharityID, r.DonationType, r.BrandingName, r.Tier, r.AsOf
	}
	if err := c.q.UpsertCharityCreators.Select(&kept, pq.Array(ids), nullableArray(slugs), nullableArray(chs),
		nullableArray(dts), nullableArray(bns), nullableArray(tiers), pq.Array(ats)); err != nil {
		c.log.Printf("error upserting charity_creators: %v", err)
		return 0, nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "charity_creators", "error", pqErrMsg(err)))
	}
	return len(rows) - len(kept), kept, nil
}

// nullableArray turns []*string into a TEXT[] with NULL elements for nil.
func nullableArray(v []*string) interface{} {
	out := make([]null.String, len(v))
	for i, s := range v {
		if s != nil {
			out[i] = null.StringFrom(*s)
		}
	}
	return pq.Array(out)
}

// CharityCreatorsSummary is the freshness read and the census check (no parameter).
type CharityCreatorsSummary struct {
	Rows           int       `db:"rows" json:"rows"`
	On             int       `db:"on" json:"on"`
	LastReceivedAt null.Time `db:"last_received_at" json:"last_received_at"`
}

// GetCharityCreatorsSummary returns {rows, on, last_received_at}.
func (c *Core) GetCharityCreatorsSummary() (CharityCreatorsSummary, error) {
	var out CharityCreatorsSummary
	if err := c.q.GetCharityCreatorsSummary.Get(&out); err != nil {
		c.log.Printf("error fetching charity_creators summary: %v", err)
		return out, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "charity_creators", "error", pqErrMsg(err)))
	}
	return out, nil
}

// CharityCreatorOut is one stored row (the ?creator_id= read).
type CharityCreatorOut struct {
	CreatorID    string      `db:"creator_id" json:"creator_id"`
	Slug         null.String `db:"slug" json:"slug"`
	CharityID    null.String `db:"charity_id" json:"charity_id"`
	DonationType null.String `db:"donation_type" json:"donation_type"`
	BrandingName null.String `db:"branding_name" json:"branding_name"`
	Tier         null.String `db:"tier" json:"tier"`
	AsOf         time.Time   `db:"as_of" json:"as_of"`
	ReceivedAt   time.Time   `db:"received_at" json:"received_at"`
}

// GetCharityCreator returns one creator's row, or nil when none is stored.
func (c *Core) GetCharityCreator(id string) (*CharityCreatorOut, error) {
	out := []CharityCreatorOut{}
	if err := c.q.GetCharityCreator.Select(&out, id); err != nil {
		c.log.Printf("error fetching charity_creators row: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "charity_creators", "error", pqErrMsg(err)))
	}
	if len(out) == 0 {
		return nil, nil
	}
	return &out[0], nil
}
