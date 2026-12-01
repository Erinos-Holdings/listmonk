package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_49 is a FORK migration (audience select, integrations listmonk/AUDIENCE-SELECT-SPEC D2/D6/D9),
// not an upstream release. In one transaction (SET LOCAL lock_timeout = '5s'):
//
//  1. DDL (audienceSelectDDL, mirrored verbatim in schema.sql): the table curated_creators (one row per
//     Komigo creator identity -- the canonical-email hash and whether it is canceled; written only by
//     PUT /api/curated-creators, newer as_of wins) and its email_hash index; the gate
//     campaign_audience_key (the ONE home: a regular non-evergreen campaign's override or stored
//     attribs.audience, else NULL -- it lists no keys); the dispatch audience_members (the ONE home:
//     a key to its membership function -- today charity -> charity_audience -- minus every active
//     curated creator by email hash; an unknown key returns nobody, so a targeted message fails CLOSED).
//  2. Data (here only, the fork's convention -- never in schema.sql): every campaign whose
//     attribs.charity_audience is the JSONB true gets attribs.audience = "charity"; the
//     charity_audience key is removed from every campaign; every stored campaign_smart_skips row of
//     reason charity is renamed audience.
//
// charity_applies is NOT dropped: the v6.2.0-erinos.549 binary prepares statements calling it at
// boot, so dropping it would break the one-step rollback (D2). A later release drops it.
//
// ROLLBACK: pin v6.2.0-erinos.549 and re-apply the host -- ONLY after every draft, scheduled, paused or
// running campaign with attribs.audience set has been unscheduled or paused (.549 ignores the key and
// would send to the whole list). An audience row written under this release is still never sent under
// .549 (next-campaign-subscribers matches any reason), but .549's display readers count it as a skip
// and its shop-link snapshot / Gmail gap count it as a recipient -- report figures only. No DDL
// reversal is needed.
//
// The version key sits after the fork's v6.2.48; re-key in the same rebase if upstream ships a
// v6.2.49. Idempotent by construction (a second run converts and renames nothing).
func V6_2_49(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(audienceSelectDDL); err != nil {
		return err
	}
	if _, err := tx.Exec(audienceSelectData); err != nil {
		return err
	}
	return tx.Commit()
}

// audienceSelectData converts the retired charity toggle and renames the stored reason (D6). Migration
// only.
const audienceSelectData = `
UPDATE campaigns SET attribs = (attribs - 'charity_audience') || '{"audience": "charity"}'::JSONB
    WHERE attribs->'charity_audience' = 'true'::JSONB;
UPDATE campaigns SET attribs = attribs - 'charity_audience' WHERE attribs ? 'charity_audience';
UPDATE campaign_smart_skips SET reason = 'audience' WHERE reason = 'charity';
`

// audienceSelectDDL is mirrored in schema.sql (the last block, comments aside). Keep the two identical
// (v6_2_49_db_test.go asserts it verbatim).
//
// campaign_audience_key: NULL unless the campaign is regular and not evergreen; then p_override when
// it is not NULL ('' = the whole list, NULL), else the stored attribs.audience when it is a non-empty
// JSON string, else NULL. Lists no keys -- an unknown stored key is returned and the dispatch answers
// nobody (fail closed). Nothing casts a stored value.
//
// audience_members: the subscribers of the campaign's audience p_key -- the dispatched membership
// function's rows (charity -> charity_audience, CHARITY-AUDIENCE-SPEC D1, unchanged; any other key ->
// no rows) -- minus every subscriber whose promo_email_hash equals the email_hash of a curated_creators
// row with canceled_at NULL (an active curated creator, site or not, is never an audience member --
// AUDIENCE-SELECT-SPEC D9; applied ONCE here, so every audience excludes creators). A second audience
// is one new membership function, one UNION ALL branch here and one models.Audiences row.
const audienceSelectDDL = `
CREATE TABLE IF NOT EXISTS curated_creators (
    creator_id TEXT PRIMARY KEY,
    email_hash TEXT NOT NULL,
    canceled_at TIMESTAMP WITH TIME ZONE NULL,
    as_of TIMESTAMP WITH TIME ZONE NOT NULL,
    received_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_curated_creators_email_hash ON curated_creators (email_hash);
CREATE OR REPLACE FUNCTION campaign_audience_key(camp_id INT, p_override TEXT DEFAULT NULL) RETURNS TEXT AS $$
    SELECT (
        SELECT CASE
            WHEN c.type <> 'regular' OR c.evergreen IS NOT FALSE THEN NULL
            WHEN p_override IS NOT NULL THEN NULLIF(p_override, '')
            WHEN JSONB_TYPEOF(c.attribs->'audience') = 'string' THEN NULLIF(c.attribs->>'audience', '')
            ELSE NULL END
        FROM campaigns c WHERE c.id = camp_id
    );
$$ LANGUAGE sql STABLE;
CREATE OR REPLACE FUNCTION audience_members(camp_id INT, p_key TEXT) RETURNS TABLE (subscriber_id INT) AS $$
    WITH raw AS MATERIALIZED (
        SELECT x.subscriber_id FROM charity_audience(camp_id) x WHERE p_key = 'charity'
    ),
    active AS MATERIALIZED (
        SELECT DISTINCT cc.email_hash FROM curated_creators cc
        WHERE cc.canceled_at IS NULL AND EXISTS (SELECT 1 FROM raw)
    )
    SELECT DISTINCT r.subscriber_id
    FROM raw r
    JOIN subscribers s ON (s.id = r.subscriber_id)
    WHERE NOT EXISTS (SELECT 1 FROM active a WHERE a.email_hash = promo_email_hash(s.email));
$$ LANGUAGE sql STABLE;
`
