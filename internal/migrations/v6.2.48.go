package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_48 is a FORK migration (charity audience, integrations listmonk/CHARITY-AUDIENCE-SPEC D1/D5),
// not an upstream release. Additive. In one transaction (SET LOCAL lock_timeout = '5s') it creates:
//
//  1. the table charity_creators (one row per Komigo creator: the site slug and the charity fields of
//     the creator's latest Site-Config event, as_of its event time; written only by
//     PUT /api/charity/creators, newer wins) and its partial index on LOWER(slug) WHERE charity_id IS
//     NOT NULL;
//  2. the partial index idx_promo_purchases_creator on promo_purchases (value) WHERE kind = 'creator'
//     -- the purchase half's probe from a charity-on creator id to its orders (the feed holds every
//     promotion and SKU row; without it each claim would read the whole feed);
//  3. two functions -- charity_applies (the ONE gate: a regular, non-evergreen campaign whose attribs
//     charity_audience is the JSONB true, or any regular non-evergreen campaign in preview) and
//     charity_audience (the ONE definition of the audience), read by next-campaigns (the claim, reason
//     charity) and get-campaign-lang-audience (charity_skipped, the served To send).
//
// ROLLBACK: pin the previous image and re-apply the host -- ONLY after a read shows no draft,
// scheduled, paused or running campaign with attribs charity_audience on (unschedule or pause those
// first): the older binary ignores the attrib and would send to the whole list. The older binary
// never reads the table or calls the functions; a 'charity' skip row it finds is honoured as a skip by
// every reader (the reason is free text since v6.2.40), though its displays count it as skipped. No
// DDL reversal is needed.
//
// The version key sits after the fork's v6.2.47 and before any future upstream v6.3.0; re-key in
// the same rebase if upstream ships a v6.2.48. Idempotent by construction.
func V6_2_48(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(charityAudienceDDL); err != nil {
		return err
	}
	return tx.Commit()
}

// charityAudienceDDL is mirrored in schema.sql (the last block, comments aside). Keep the two
// identical (v6_2_48_db_test.go asserts it verbatim).
//
// charity_audience: the subscribers on the campaign's lists (any list status -- callers intersect
// with the claim's audience) who, for the campaign's brand (the single non-NULL list_brand_tag over
// its lists, MIN), are a customer of a charity-on creator -- by attribution (shop_links.<brand> of
// kind creator whose trimmed slug equals, case-insensitively, a charity-on row's slug) or by purchase
// (a promo_purchases row of kind creator whose value equals, exactly, a charity-on row's creator_id,
// bought under the subscriber's canonical-email hash; any time) -- and are not a creator (an active
// attribs.creator, or any self shop link). No rows without a brand. Never reads promo_feed_stale (a
// stale feed only shrinks the audience). Nothing here casts a stored value: jsonb_typeof guards and
// JSONB comparisons only, jsonb_each only over an object -- a raise inside next-campaigns stalls
// every claim.
const charityAudienceDDL = `
CREATE TABLE IF NOT EXISTS charity_creators (
    creator_id TEXT PRIMARY KEY,
    slug TEXT NULL,
    charity_id TEXT NULL,
    donation_type TEXT NULL,
    branding_name TEXT NULL,
    tier TEXT NULL,
    as_of TIMESTAMP WITH TIME ZONE NOT NULL,
    received_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_charity_creators_slug_on ON charity_creators (LOWER(slug)) WHERE charity_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_promo_purchases_creator ON promo_purchases (value) WHERE kind = 'creator';
CREATE OR REPLACE FUNCTION charity_applies(camp_id INT, p_preview BOOLEAN) RETURNS BOOLEAN AS $$
    SELECT COALESCE((
        SELECT c.type = 'regular' AND c.evergreen IS FALSE
            AND (p_preview IS TRUE OR (c.attribs->'charity_audience') = 'true'::JSONB)
        FROM campaigns c WHERE c.id = camp_id
    ), FALSE);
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
            SELECT sb.id FROM subscribers sb WHERE promo_email_hash(sb.email) = h.email_hash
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
