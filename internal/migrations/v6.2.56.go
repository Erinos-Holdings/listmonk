package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_56 is a FORK migration (the brand opt-out guard, integrations
// listmonk/BRAND-OPTOUT-GUARD-SPEC D1-D5), not an upstream release. In one transaction
// (SET LOCAL lock_timeout = '5s') it
//   - creates brand_optouts: one row per (subscriber, brand) the person unsubscribed from
//     themselves. Written only by unsubscribe-by-campaign ('campaign') and unsubscribe-brand
//     ('preferences') and by this migration's seed ('seed'); deleted only by the person's own
//     re-subscribe (the clear trigger under listmonk.own_act) or with the subscriber;
//   - creates brand_optout_refuses(sub, list), the guard's one predicate (through
//     brand_marketing_list_ids, so the two agree by construction), and brand_optout_skips, the
//     admin routes' "not added" report read in the writing statement's own snapshot;
//   - creates the BEFORE trigger subscriber_lists_brand_optout (named to fire before
//     subscriber_lists_confirmed_at and subscriber_lists_hold_release) that skips (RETURN NULL,
//     never RAISE) a write putting an opted-out person's row on a marketing list of the brand
//     into a non-unsubscribed status, unless listmonk.own_act is set; and the AFTER trigger
//     subscriber_lists_brand_optout_clear that deletes the record when an own_act write leaves
//     the row non-unsubscribed on a marketing list of the brand;
//   - replaces join_refusal so a record with no rows still refuses ('brand_optout');
//   - seeds the record (D3): every non-blocklisted subscriber whose every row on the brand's
//     marketing lists is unsubscribed and carries no hold. Logs the seeded count per brand.
//
// ROLLBACK (D14): re-release the previous image, then run
// `DROP TRIGGER subscriber_lists_brand_optout ON subscriber_lists;`.
// The table, functions and the clear trigger are inert without it (the clear trigger acts only
// under listmonk.own_act, which no older image sets).
//
// The version key sits after the fork's v6.2.55; re-key in the same rebase if upstream ships a
// v6.2.56. Idempotent by construction (the seed is ON CONFLICT DO NOTHING).
func V6_2_56(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(brandOptoutsDDL); err != nil {
		return err
	}
	if _, err := tx.Exec(brandOptoutsSeed); err != nil {
		return err
	}

	var counts []struct {
		Brand string `db:"brand"`
		N     int    `db:"n"`
	}
	if err := tx.Select(&counts, `SELECT brand, COUNT(*) AS n FROM brand_optouts WHERE source = 'seed' GROUP BY brand ORDER BY brand`); err != nil {
		return err
	}
	for _, c := range counts {
		lo.Printf("v6.2.56: brand_optouts seeded %s %d", c.Brand, c.N)
	}
	if len(counts) == 0 {
		lo.Printf("v6.2.56: brand_optouts seeded 0")
	}
	return tx.Commit()
}

// brandOptoutsSeed is D3's consent-safe proxy. Not in schema.sql (a fresh install has no rows).
// The brand set is brand_marketing_list_ids' predicate (brand tag, transactional false).
const brandOptoutsSeed = `
INSERT INTO brand_optouts (subscriber_id, brand, source)
SELECT sl.subscriber_id, list_brand_tag(l.tags), 'seed'
    FROM subscriber_lists sl
    JOIN lists l ON (l.id = sl.list_id)
    JOIN subscribers s ON (s.id = sl.subscriber_id)
    WHERE s.status <> 'blocklisted' AND l.transactional = FALSE AND list_brand_tag(l.tags) IS NOT NULL
    GROUP BY sl.subscriber_id, list_brand_tag(l.tags)
    HAVING BOOL_AND(sl.status = 'unsubscribed' AND NOT (sl.meta ? 'hold'))
ON CONFLICT (subscriber_id, brand) DO NOTHING;
`

// brandOptoutsDDL is mirrored in schema.sql (the last block, comments aside). Keep the two
// identical (v6_2_56_db_test.go asserts it verbatim, and that it follows the v6.2.55 block).
const brandOptoutsDDL = `
CREATE TABLE IF NOT EXISTS brand_optouts (
    subscriber_id INTEGER NOT NULL REFERENCES subscribers(id) ON DELETE CASCADE ON UPDATE CASCADE,
    brand         TEXT NOT NULL,
    source        TEXT NOT NULL CHECK (source IN ('campaign', 'preferences', 'seed')),
    created_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (subscriber_id, brand)
);

CREATE OR REPLACE FUNCTION brand_optout_refuses(p_sub INT, p_list INT) RETURNS BOOLEAN AS $$
    SELECT EXISTS (SELECT 1 FROM brand_optouts o
        WHERE o.subscriber_id = p_sub AND p_list = ANY(brand_marketing_list_ids(o.brand)));
$$ LANGUAGE sql STABLE;

CREATE OR REPLACE FUNCTION brand_optout_skips(p_subs INT[], p_lists INT[]) RETURNS TABLE (subscriber_id INT, list_id INT) AS $$
    SELECT s.id, l.id FROM subscribers s, lists l
        WHERE s.id = ANY(p_subs) AND l.id = ANY(p_lists)
            AND current_setting('listmonk.own_act', true) IS DISTINCT FROM 'true'
            AND NOT EXISTS (SELECT 1 FROM subscriber_lists sl WHERE sl.subscriber_id = s.id AND sl.list_id = l.id)
            AND brand_optout_refuses(s.id, l.id);
$$ LANGUAGE sql STABLE;

CREATE OR REPLACE FUNCTION subscriber_lists_brand_optout_guard() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.status <> 'unsubscribed'
        AND (TG_OP = 'INSERT' OR OLD.status = 'unsubscribed')
        AND current_setting('listmonk.own_act', true) IS DISTINCT FROM 'true'
        AND brand_optout_refuses(NEW.subscriber_id, NEW.list_id) THEN
        RETURN NULL;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS subscriber_lists_brand_optout ON subscriber_lists;
CREATE TRIGGER subscriber_lists_brand_optout
    BEFORE INSERT OR UPDATE OF status ON subscriber_lists
    FOR EACH ROW EXECUTE FUNCTION subscriber_lists_brand_optout_guard();

CREATE OR REPLACE FUNCTION subscriber_lists_brand_optout_clear() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.status <> 'unsubscribed' AND current_setting('listmonk.own_act', true) = 'true' THEN
        DELETE FROM brand_optouts o WHERE o.subscriber_id = NEW.subscriber_id
            AND NEW.list_id = ANY(brand_marketing_list_ids(o.brand));
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS subscriber_lists_brand_optout_clear ON subscriber_lists;
CREATE TRIGGER subscriber_lists_brand_optout_clear
    AFTER INSERT OR UPDATE OF status ON subscriber_lists
    FOR EACH ROW EXECUTE FUNCTION subscriber_lists_brand_optout_clear();

CREATE OR REPLACE FUNCTION join_refusal(p_sub_id INT, p_brand TEXT) RETURNS TEXT AS $$
    SELECT CASE
        WHEN s.id IS NULL THEN 'no_subscriber'
        WHEN s.status IN ('blocklisted', 'disabled') THEN s.status::TEXT
        WHEN EXISTS (SELECT 1 FROM bounces b WHERE b.subscriber_id = s.id AND b.type = 'complaint') THEN 'complaint'
        WHEN EXISTS (SELECT 1 FROM subscriber_lists sl WHERE sl.subscriber_id = s.id AND sl.status = 'unsubscribed'
            AND sl.meta ? 'hold' AND sl.meta->'hold'->>'reason' IS DISTINCT FROM 'never-engaged') THEN 'hold'
        WHEN EXISTS (SELECT 1 FROM subscriber_lists sl WHERE sl.subscriber_id = s.id AND sl.status = 'unsubscribed'
            AND sl.meta->'hold_released'->>'to' = 'unsubscribed'
            AND sl.meta->'hold_released'->'hold'->>'reason' IS DISTINCT FROM 'never-engaged') THEN 'hold_released'
        WHEN EXISTS (SELECT 1 FROM brand_optouts o WHERE o.subscriber_id = s.id AND o.brand = p_brand) THEN 'brand_optout'
        WHEN EXISTS (SELECT 1 FROM subscriber_lists sl WHERE sl.subscriber_id = s.id AND sl.status = 'unsubscribed'
            AND sl.list_id = ANY(brand_marketing_list_ids(p_brand))) THEN 'brand_optout'
        ELSE NULL END
    FROM (SELECT 1) AS one LEFT JOIN subscribers s ON (s.id = p_sub_id);
$$ LANGUAGE sql STABLE;
`
