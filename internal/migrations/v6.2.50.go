package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_50 is a FORK migration (audience performance, integrations listmonk/AUDIENCE-PERF-SPEC D1/D2),
// not an upstream release. In one transaction (SET LOCAL lock_timeout = '5s') it replaces two
// functions with bodies that differ from v6.2.41's / v6.2.48's by exactly ` OFFSET 0` appended to the
// purchaser hash lookup: promo_purchasers (CTE s, `... = m.email_hash OFFSET 0`) and charity_audience
// (CTE buyers, `... = h.email_hash OFFSET 0`). Same names, signatures, RETURNS, language, volatility
// and CTEs; identical results (OFFSET 0 returns every row). No table, index, data or ANALYZE
// statement.
//
// The comment header in schema.sql's v6.2.50 block says the same:
//
// The purchaser hash lookups carry a planner fence. Without `OFFSET 0` the planner pulls the lateral
// subquery `SELECT sb.id FROM subscribers sb WHERE promo_email_hash(sb.email) = <hash>` up into a Hash
// Join that computes promo_email_hash() for EVERY subscriber (production 2026-12-01: 5.1 s on 148k
// subscribers, charity_audience 5.7 s); with it each buyer hash is one probe of
// idx_subs_promo_email_hash (0.43 s). NEVER REMOVE THE `OFFSET 0` FROM THE HASH LOOKUPS. With the
// fence the lookup REQUIRES a valid idx_subs_promo_email_hash (without it, one sequential scan per
// hash): never drop it or leave it invalid (a DROP + re-create, or a failed CREATE INDEX
// CONCURRENTLY) outside the release gate's no-broadcast window; REINDEX ... CONCURRENTLY is safe. A new function that looks subscribers up by promo_email_hash needs the same fence
// (integrations runbook hazard 126).
//
// ROLLBACK: hand-run integrations listmonk/audience-perf/rollback-v6.2.50.sql over the runbook's SSM
// psql recipe -- it restores the pre-v6.2.50 bodies (byte-identical to the v6.2.41 / v6.2.48 function
// statements) in one transaction. The binary never needs rolling back (same signatures and results);
// the settings row v6.2.50 may stay (a re-run re-applies the fence, the intended state).
//
// The version key sits after the fork's v6.2.49; re-key in the same rebase if upstream ships a
// v6.2.50. Idempotent by construction.
func V6_2_50(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(audiencePerfDDL); err != nil {
		return err
	}
	return tx.Commit()
}

// audiencePerfDDL is mirrored in schema.sql (the last block, comments aside). Keep the two identical
// (v6_2_50_db_test.go asserts it verbatim, and that it follows the v6.2.49 block). Removing the string
// ` OFFSET 0` from each function statement yields promoSeriesDDL's / charityAudienceDDL's statement
// byte for byte (v6_2_50_db_test.go asserts that too).
const audiencePerfDDL = `
CREATE OR REPLACE FUNCTION promo_purchasers(p_camp_id INT, p_tags TEXT[]) RETURNS TABLE (subscriber_id INT) AS $$
    WITH m AS MATERIALIZED (
        SELECT DISTINCT o.email_hash FROM promo_matching_orders(p_tags) o
        WHERE COALESCE(CARDINALITY(p_tags), 0) > 0 AND NOT promo_feed_stale()
    ),
    s AS MATERIALIZED (
        SELECT x.id FROM m
        CROSS JOIN LATERAL (
            SELECT sb.id FROM subscribers sb WHERE promo_email_hash(sb.email) = m.email_hash OFFSET 0
        ) x
    )
    SELECT DISTINCT sl.subscriber_id
    FROM s
    JOIN subscriber_lists sl ON (sl.subscriber_id = s.id)
    WHERE EXISTS (SELECT 1 FROM campaign_lists cl WHERE cl.campaign_id = p_camp_id AND cl.list_id = sl.list_id);
$$ LANGUAGE sql STABLE;
CREATE OR REPLACE FUNCTION charity_audience(camp_id INT) RETURNS TABLE (subscriber_id INT) AS $$
    WITH camp AS MATERIALIZED (
        SELECT (
            SELECT MIN(list_brand_tag(l.tags)) FROM campaign_lists cl
            JOIN lists l ON (l.id = cl.list_id)
            WHERE cl.campaign_id = camp_id
        ) AS brand
    ),
    slugs AS MATERIALIZED (
        SELECT DISTINCT LOWER(cc.slug) AS slug FROM charity_creators cc
        WHERE cc.charity_id IS NOT NULL AND cc.slug IS NOT NULL
            AND EXISTS (SELECT 1 FROM camp WHERE camp.brand IS NOT NULL)
    ),
    hashes AS MATERIALIZED (
        SELECT DISTINCT p.email_hash FROM charity_creators cc
        JOIN promo_purchases p ON (p.kind = 'creator' AND p.value = cc.creator_id)
        WHERE cc.charity_id IS NOT NULL
            AND EXISTS (SELECT 1 FROM camp WHERE camp.brand IS NOT NULL)
    ),
    buyers AS MATERIALIZED (
        SELECT DISTINCT x.id FROM hashes h
        CROSS JOIN LATERAL (
            SELECT sb.id FROM subscribers sb WHERE promo_email_hash(sb.email) = h.email_hash OFFSET 0
        ) x
    ),
    mem AS MATERIALIZED (
        SELECT DISTINCT sl.subscriber_id FROM campaign_lists cl
        JOIN subscriber_lists sl ON (sl.list_id = cl.list_id)
        WHERE cl.campaign_id = camp_id AND EXISTS (SELECT 1 FROM camp WHERE camp.brand IS NOT NULL)
    )
    SELECT m.subscriber_id
    FROM mem m
    JOIN subscribers s ON (s.id = m.subscriber_id)
    CROSS JOIN camp
    WHERE (
            JSONB_TYPEOF(s.attribs->'creator') = 'object'
            AND JSONB_TYPEOF(s.attribs->'creator'->'id') = 'string'
            AND BTRIM(s.attribs->'creator'->>'id') <> ''
            AND (JSONB_TYPEOF(s.attribs->'creator'->'canceledAt') = 'string'
                AND BTRIM(s.attribs->'creator'->>'canceledAt') <> '') IS NOT TRUE
        ) IS NOT TRUE
        AND NOT EXISTS (
            SELECT 1 FROM JSONB_EACH(CASE WHEN JSONB_TYPEOF(s.attribs->'shop_links') = 'object'
                THEN s.attribs->'shop_links' ELSE '{}'::JSONB END) e(k, v)
            WHERE JSONB_TYPEOF(e.v) = 'object' AND e.v->'kind' = '"self"'::JSONB
        )
        AND (
            EXISTS (SELECT 1 FROM buyers b WHERE b.id = m.subscriber_id)
            OR (
                JSONB_TYPEOF(s.attribs->'shop_links'->camp.brand) = 'object'
                AND s.attribs->'shop_links'->camp.brand->'kind' = '"creator"'::JSONB
                AND JSONB_TYPEOF(s.attribs->'shop_links'->camp.brand->'slug') = 'string'
                AND LOWER(BTRIM(s.attribs->'shop_links'->camp.brand->>'slug')) IN (SELECT slugs.slug FROM slugs)
            )
        );
$$ LANGUAGE sql STABLE;
`
