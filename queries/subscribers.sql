-- subscribers
-- name: get-subscriber
-- Get a single subscriber by id or UUID or email.
SELECT * FROM subscribers WHERE
    CASE
        WHEN $1 > 0 THEN id = $1
        WHEN $2 != '' THEN uuid = $2::UUID
        WHEN $3 != '' THEN email = $3
    END;

-- name: has-subscriber-list
-- Used for checking access permission by list.
SELECT s.id AS subscriber_id,
    CASE
        WHEN EXISTS (SELECT 1 FROM subscriber_lists sl WHERE sl.subscriber_id = s.id AND sl.list_id = ANY($2))
        THEN TRUE
        ELSE FALSE
    END AS has
FROM subscribers s WHERE s.id = ANY($1);

-- name: get-subscribers-by-emails
-- Get subscribers by emails.
SELECT * FROM subscribers WHERE email=ANY($1);

-- name: lookup-subscribers-by-email
-- Fork (integrations RECONCILE-LOOKUP-SPEC D1) -- POST /api/subscribers/lookup. Exact,
-- case-insensitive match on email only ($1 already trimmed + lowercased by the handler), served by
-- the unique index idx_subs_email ON subscribers(LOWER(email)). Never a regex, LIKE or name match.
-- Every status is returned. id, email (as stored) and attribs only.
SELECT id, email, attribs FROM subscribers WHERE LOWER(email) = ANY($1::TEXT[]) ORDER BY id;

-- name: get-subscriber-lists
WITH sub AS (
    SELECT id FROM subscribers WHERE CASE WHEN $1 > 0 THEN id = $1 ELSE uuid = $2 END
)
SELECT * FROM lists
    LEFT JOIN subscriber_lists ON (lists.id = subscriber_lists.list_id)
    WHERE subscriber_id = (SELECT id FROM sub)
    -- Optional list IDs or UUIDs to filter.
    AND (CASE WHEN CARDINALITY($3::INT[]) > 0 THEN id = ANY($3::INT[])
          WHEN CARDINALITY($4::UUID[]) > 0 THEN uuid = ANY($4::UUID[])
          ELSE TRUE
    END)
    AND (CASE WHEN $5 != '' THEN subscriber_lists.status = $5::subscription_status ELSE TRUE END)
    AND (CASE WHEN $6 != '' THEN lists.optin = $6::list_optin ELSE TRUE END)
    ORDER BY id;

-- name: get-subscriber-lists-lazy
-- Get lists associations of subscribers given a list of subscriber IDs.
-- This query is used to lazy load given a list of subscriber IDs.
-- The query returns results in the same order as the given subscriber IDs, and for non-existent subscriber IDs,
-- the query still returns a row with 0 values. Thus, for lazy loading, the application simply iterate on the results in
-- the same order as the list of campaigns it would've queried and attach the results.
WITH subs AS (
    SELECT subscriber_id, JSON_AGG(
        ROW_TO_JSON(
            (SELECT l FROM (
                SELECT
                    subscriber_lists.status AS subscription_status,
                    subscriber_lists.created_at AS subscription_created_at,
                    subscriber_lists.updated_at AS subscription_updated_at,
                    -- Fork (sunset v2, SUNSET-V2-SPEC D5) -- the third input of
                    -- subscription_engagement's anchor_at, which the sunset Lambda stamps into
                    -- a hold (meta.hold.anchor_at). NULL = never confirmed or backfilled.
                    subscriber_lists.confirmed_at AS subscription_confirmed_at,
                    subscriber_lists.meta AS subscription_meta,
                    lists.*
            ) l)
        )
    ) AS lists FROM lists
    LEFT JOIN subscriber_lists ON (subscriber_lists.list_id = lists.id)
    WHERE subscriber_lists.subscriber_id = ANY($1)
    GROUP BY subscriber_id
)
SELECT id as subscriber_id,
    COALESCE(s.lists, '[]') AS lists
    FROM (SELECT id FROM UNNEST($1) AS id) x
    LEFT JOIN subs AS s ON (s.subscriber_id = id)
    ORDER BY ARRAY_POSITION($1, id);

-- name: get-subscriptions
-- Retrieves all lists a subscriber is attached to.
-- if $3 is set to true, all lists are fetched including the subscriber's subscriptions.
-- subscription_status, and subscription_created_at are null in that case.
WITH sub AS (
    SELECT id FROM subscribers WHERE CASE WHEN $1 > 0 THEN id = $1 ELSE uuid = $2 END
)
SELECT lists.*,
    subscriber_lists.status as subscription_status,
    subscriber_lists.created_at as subscription_created_at,
    subscriber_lists.meta as subscription_meta
    FROM lists LEFT JOIN subscriber_lists
    ON (subscriber_lists.list_id = lists.id AND subscriber_lists.subscriber_id = (SELECT id FROM sub))
    WHERE CASE WHEN $3 = TRUE THEN TRUE ELSE subscriber_lists.status IS NOT NULL END
    ORDER BY subscriber_lists.status;

-- name: insert-subscriber
WITH sub AS (
    INSERT INTO subscribers (uuid, email, name, status, attribs)
    VALUES($1, $2, $3, $4, $5)
    RETURNING id, status
),
listIDs AS (
    SELECT id, optin FROM lists WHERE
        (CASE WHEN CARDINALITY($6::INT[]) > 0 THEN id=ANY($6)
              ELSE uuid=ANY($7::UUID[]) END)
),
subs AS (
    INSERT INTO subscriber_lists (subscriber_id, list_id, status)
    -- Fork (evergreen). A single opt-in list has nothing to confirm, so a membership on one
    -- is stored confirmed unless the caller says otherwise. The welcome trigger fires on the
    -- transition into confirmed, so this is what makes every writer welcome a new joiner.
    SELECT (SELECT id FROM sub), l.id,
        (CASE WHEN $4='blocklisted' THEN 'unsubscribed'::subscription_status
              WHEN l.optin='single' THEN 'confirmed'::subscription_status
              ELSE $8::subscription_status END)
    FROM listIDs l
    ON CONFLICT (subscriber_id, list_id) DO UPDATE
        SET updated_at=NOW(),
            status=(
                CASE WHEN $4='blocklisted' OR (SELECT status FROM sub)='blocklisted'
                THEN 'unsubscribed'::subscription_status
                ELSE EXCLUDED.status END
            )
)
SELECT id from sub;

-- name: upsert-subscriber
-- Upserts a subscriber where existing subscribers get their names and attributes overwritten.
-- If $7 = true, update name/attribs. If $8 = true, update subscription status.
WITH sub AS (
    INSERT INTO subscribers as s (uuid, email, name, attribs, status)
    VALUES($1, $2, $3, $4, 'enabled')
    ON CONFLICT (email)
    DO UPDATE SET
        name=(CASE WHEN $7 THEN $3 ELSE s.name END),
        attribs=(CASE WHEN $7 THEN $4 ELSE s.attribs END),
        updated_at=NOW()
    RETURNING uuid, id, status
),
subs AS (
    INSERT INTO subscriber_lists (subscriber_id, list_id, status)
    SELECT sub.id, listID, CASE WHEN sub.status = 'blocklisted' THEN 'unsubscribed' ELSE $6::subscription_status END
    FROM sub, UNNEST($5::INT[]) AS listID
    ON CONFLICT (subscriber_id, list_id) DO UPDATE
    SET updated_at = NOW(),
        status = CASE WHEN $8 THEN EXCLUDED.status ELSE subscriber_lists.status END
)
-- Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D6) -- skipped_optout: how many of
-- the requested lists the guard trigger refused as a NEW row for this person (brand_optout_skips,
-- read in this statement's snapshot, i.e. before the write). A blocklisted person's forced
-- 'unsubscribed' row and an 'unsubscribed' import are never refused, so never counted.
SELECT uuid, id, (SELECT COUNT(*) FROM brand_optout_skips(ARRAY[sub.id], $5::INT[])
    WHERE sub.status <> 'blocklisted' AND $6::subscription_status <> 'unsubscribed') AS skipped_optout
FROM sub;

-- name: upsert-subscriber-fill
-- Fork (import preset). Like upsert-subscriber but with FILL semantics for an existing
-- subscriber. name is set only when the stored name is empty or equals the placeholder
-- listmonk derives from the email ($7, computed in Go by PlaceholderName so the two rules
-- cannot drift). attribs are MERGED, never replaced, and lang is written only when the
-- stored value is absent or blank. BOTH sides of || are guarded because a stored attribs of
-- JSON null (prod has such rows) raises on concatenation and would fail the whole batch.
-- Membership rows keep their existing status. Parameters are $1 uuid, $2 email, $3 name,
-- $4 attribs, $5 list ids, $6 subscription status, $7 placeholder name.
-- The conflict target is LOWER(email) (idx_subs_email), not the plain column, because the
-- preview matches existing subscribers case-insensitively and the incoming email is always
-- lowercased -- a stored Mixed.Case address would otherwise miss the plain conflict and
-- raise on the lower-cased unique index, failing the whole batch.
WITH sub AS (
    INSERT INTO subscribers as s (uuid, email, name, attribs, status)
    VALUES($1, $2, $3, $4, 'enabled')
    ON CONFLICT (LOWER(email))
    DO UPDATE SET
        name = CASE WHEN s.name = '' OR s.name = $7 THEN $3 ELSE s.name END,
        attribs = (CASE WHEN jsonb_typeof(s.attribs) = 'object' THEN s.attribs ELSE '{}'::JSONB END
                   || ((CASE WHEN jsonb_typeof($4::JSONB) = 'object' THEN $4::JSONB ELSE '{}'::JSONB END) - 'lang'))
                  || CASE WHEN COALESCE(s.attribs->>'lang', '') = '' AND ($4::JSONB ? 'lang')
                          THEN jsonb_build_object('lang', $4::JSONB->'lang') ELSE '{}'::JSONB END,
        updated_at = NOW()
    RETURNING uuid, id, status
),
subs AS (
    INSERT INTO subscriber_lists (subscriber_id, list_id, status)
    SELECT sub.id, listID, CASE WHEN sub.status = 'blocklisted' THEN 'unsubscribed' ELSE $6::subscription_status END
    FROM sub, UNNEST($5::INT[]) AS listID
    ON CONFLICT (subscriber_id, list_id) DO UPDATE
    SET updated_at = NOW()
)
-- Fork (brand opt-out guard, D6) -- skipped_optout as upsert-subscriber.
SELECT uuid, id, (SELECT COUNT(*) FROM brand_optout_skips(ARRAY[sub.id], $5::INT[])
    WHERE sub.status <> 'blocklisted' AND $6::subscription_status <> 'unsubscribed') AS skipped_optout
FROM sub;

-- name: upsert-blocklist-subscriber
-- Upserts a subscriber where the update will only set the status to blocklisted
-- unlike upsert-subscribers where name and attributes are updated. In addition, all
-- existing subscriptions are marked as 'unsubscribed'.
-- This is used in the bulk importer.
WITH sub AS (
    INSERT INTO subscribers (uuid, email, name, attribs, status)
    VALUES($1, $2, $3, $4, 'blocklisted')
    ON CONFLICT (email) DO UPDATE SET status='blocklisted', updated_at=NOW()
    RETURNING id
)
UPDATE subscriber_lists SET status='unsubscribed', updated_at=NOW()
    WHERE subscriber_id = (SELECT id FROM sub);

-- name: update-subscriber
UPDATE subscribers SET
    email=(CASE WHEN $2 != '' THEN $2 ELSE email END),
    name=$3,
    status=(CASE WHEN $4 != '' THEN $4::subscriber_status ELSE status END),
    attribs=(CASE WHEN $5 != '' THEN $5::JSONB ELSE attribs END),
    updated_at=NOW()
WHERE id = $1;

-- name: update-subscriber-with-lists
-- Updates a subscriber's data, and given a list of list_ids, inserts subscriptions
-- for them while deleting existing subscriptions not in the list.
WITH s AS (
    UPDATE subscribers SET
        email=(CASE WHEN $2 != '' THEN $2 ELSE email END),
        name=$3,
        status=(CASE WHEN $4 != '' THEN $4::subscriber_status ELSE status END),
        attribs=(CASE WHEN $5 != '' THEN $5::JSONB ELSE attribs END),
        updated_at=NOW()
    WHERE id = $1 RETURNING id, status
),
listIDs AS (
    SELECT id, optin FROM lists WHERE
        (CASE WHEN CARDINALITY($6::INT[]) > 0 THEN id=ANY($6)
              ELSE uuid=ANY($7::UUID[]) END)
),
d AS (
    DELETE FROM subscriber_lists WHERE $9 = TRUE AND subscriber_id = $1
        AND list_id != ALL(SELECT id FROM listIDs)
        AND (CARDINALITY($10::INT[]) = 0 OR list_id = ANY($10::INT[]))
),
ins AS (
INSERT INTO subscriber_lists (subscriber_id, list_id, status)
    -- Fork (evergreen). A NEW membership on a single opt-in list is stored confirmed (see
    -- insert-subscriber). A blocklisted subscriber never gets a confirmed row. An EXISTING row
    -- keeps upstream's rules below, so an unrelated edit never promotes a legacy unconfirmed row.
    SELECT (SELECT id FROM s), l.id,
        (CASE WHEN $4='blocklisted' OR (SELECT status FROM s)='blocklisted' THEN 'unsubscribed'::subscription_status
              WHEN l.optin='single' THEN 'confirmed'::subscription_status
              ELSE $8::subscription_status END)
    FROM listIDs l
    ON CONFLICT (subscriber_id, list_id) DO UPDATE
    SET status = (
        CASE
            WHEN $4='blocklisted' OR (SELECT status FROM s)='blocklisted' THEN 'unsubscribed'::subscription_status
            -- When $11 (allow resubscribe) is true, override existing statuses except confirmed (used by
            -- public subscription form).
            WHEN subscriber_lists.status = 'confirmed' THEN 'confirmed'
            WHEN $11 = TRUE THEN EXCLUDED.status
            -- When subscriber is edited from the admin form, retain the status. Otherwise, a blocklisted
            -- subscriber when being re-enabled, their subscription statuses change.
            WHEN subscriber_lists.status = 'unsubscribed' THEN 'unsubscribed'::subscription_status
            ELSE $8::subscription_status
        END
    )
)
-- Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D6) -- the list ids the guard
-- trigger refused as NEW rows (brand_optout_skips, this statement's snapshot = before the write). A
-- list the person is already on (the form re-sends every current list) is never in it, nor is a
-- blocklisted person's (forced 'unsubscribed') row.
SELECT COALESCE(ARRAY_AGG(k.list_id ORDER BY k.list_id), '{}'::INT[])
    FROM brand_optout_skips(ARRAY[$1::INT], ARRAY(SELECT id FROM listIDs)) k
    WHERE $4 != 'blocklisted' AND (SELECT status FROM s) <> 'blocklisted';

-- name: delete-subscribers
-- Delete one or more subscribers by ID or UUID.
DELETE FROM subscribers WHERE CASE WHEN ARRAY_LENGTH($1::INT[], 1) > 0 THEN id = ANY($1) ELSE uuid = ANY($2::UUID[]) END;

-- name: delete-blocklisted-subscribers
DELETE FROM subscribers WHERE status = 'blocklisted';

-- name: delete-orphan-subscribers
-- Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D1) -- a row-less subscriber who
-- holds a brand opt-out record is not an orphan: their list was deleted, and the record is the only
-- thing that keeps a later import from adding them back.
DELETE FROM subscribers a WHERE NOT EXISTS
    (SELECT 1 FROM subscriber_lists b WHERE b.subscriber_id = a.id)
    AND NOT EXISTS (SELECT 1 FROM brand_optouts o WHERE o.subscriber_id = a.id);

-- name: blocklist-subscribers
WITH b AS (
    UPDATE subscribers SET status='blocklisted', updated_at=NOW()
    WHERE id = ANY($1::INT[])
)
UPDATE subscriber_lists SET status='unsubscribed', updated_at=NOW()
    WHERE subscriber_id = ANY($1::INT[]);

-- name: add-subscribers-to-lists
-- Fork (evergreen). With no explicit status, a NEW membership on a single opt-in list is
-- stored confirmed (see insert-subscriber) unless the subscriber is blocklisted. An existing
-- row keeps its status unless a status is given (upstream rule). The LEFT JOIN keeps an
-- unknown list id failing on the foreign key exactly as before.
-- Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D6) -- returns skipped_optout: the
-- people with at least one list the guard trigger refused as a NEW row (brand_optout_skips, this
-- statement's snapshot = before the write). An explicit 'unsubscribed' add and a blocklisted
-- person's row are never refused, so never counted; under listmonk.own_act nothing is.
WITH ins AS (
INSERT INTO subscriber_lists (subscriber_id, list_id, status)
    (SELECT a, b,
        (CASE WHEN $3 != '' THEN $3::subscription_status
              WHEN sub.status = 'blocklisted' THEN 'unsubscribed'::subscription_status
              WHEN l.optin = 'single' THEN 'confirmed'::subscription_status
              ELSE 'unconfirmed' END)
     FROM UNNEST($1::INT[]) a CROSS JOIN UNNEST($2::INT[]) b
     LEFT JOIN lists l ON l.id = b
     LEFT JOIN subscribers sub ON sub.id = a)
    ON CONFLICT (subscriber_id, list_id) DO UPDATE SET status=(CASE WHEN $3 != '' THEN $3::subscription_status ELSE subscriber_lists.status END)
)
SELECT COUNT(DISTINCT k.subscriber_id) AS skipped_optout
    FROM brand_optout_skips($1::INT[], $2::INT[]) k JOIN subscribers sub ON (sub.id = k.subscriber_id)
    WHERE ($3 = '' OR $3 <> 'unsubscribed') AND sub.status <> 'blocklisted';

-- name: delete-subscriptions
DELETE FROM subscriber_lists
    WHERE (subscriber_id, list_id) = ANY(SELECT a, b FROM UNNEST($1::INT[]) a, UNNEST($2::INT[]) b);

-- name: confirm-subscription-optin
WITH subID AS (
    SELECT id FROM subscribers WHERE uuid = $1::UUID
),
listIDs AS (
    SELECT id FROM lists WHERE uuid = ANY($2::UUID[])
)
UPDATE subscriber_lists SET status='confirmed', meta=meta || $3, updated_at=NOW()
    WHERE subscriber_id = (SELECT id FROM subID) AND list_id = ANY(SELECT id FROM listIDs);

-- name: unsubscribe-subscribers-from-lists
WITH listIDs AS (
    SELECT ARRAY(
        SELECT id FROM lists WHERE
        (CASE WHEN CARDINALITY($2::INT[]) > 0 THEN id=ANY($2) ELSE uuid=ANY($3::UUID[]) END)
    ) id
)
-- Fork (holds). An unsubscribe landing on a HELD row is a real opt-out, so it releases the
-- hold (meta.hold -> meta.hold_released, to unsubscribed). A status change releases through
-- the trigger instead, so only the already-unsubscribed case is handled here.
UPDATE subscriber_lists SET status='unsubscribed', updated_at=NOW(),
    meta=(CASE WHEN status = 'unsubscribed' THEN subscriber_lists_release_hold(meta, 'unsubscribed') ELSE meta END)
    WHERE (subscriber_id, list_id) = ANY(SELECT a, b FROM UNNEST($1::INT[]) a, UNNEST((SELECT id FROM listIDs)) b);

-- name: unsubscribe-by-campaign
-- Unsubscribes a subscriber given a campaign UUID and the subscriber UUID.
-- If $3 is TRUE, then all subscriptions of the subscriber is blocklisted
-- and all existing subscriptions, irrespective of lists, unsubscribed.
--
-- Fork (brand unsubscribe, integrations BRAND-UNSUBSCRIBE-SPEC D3). This is the person's own act
-- on R1 (the footer Unsubscribe link) and R2 (the one-click List-Unsubscribe header POST) -- the
-- same handler, the same call -- and an unsubscribe means the BRAND, not the list. Three changes
-- from upstream:
--   1. Target set: campaign_brand($1) ∪ the campaign's own lists. The union is load-bearing, not
--      belt-and-braces: brand_marketing_list_ids excludes transactional lists and an untagged
--      list is in no brand set, so without it a campaign sent from a transactional list of the
--      brand (or from a tagged list beside an untagged one) would stop unsubscribing the very
--      list the person was emailed from -- a one-click unsubscribe doing LESS than it used to is
--      a compliance regression. When campaign_brand is NULL (no tagged list, or more than one
--      brand) the target is the campaign's own lists: exactly the old behaviour (D5).
--   2. Row predicate: status is not 'unsubscribed' OR the row carries meta.hold. A held row is a
--      never-engaged/Kickbox/deliverability suppression, and the person's own unsubscribe is a
--      real opt-out on it (D10).
--   3. An already-unsubscribed HELD row is released explicitly with
--      subscriber_lists_release_hold(meta, 'unsubscribed') -- the same release
--      unsubscribe-subscribers-from-lists performs, FINAL holds included, because the person's
--      own act is the one thing that ends a final hold (SUNSET-V4 D5). A status change releases
--      through the trigger instead, so only the already-unsubscribed case is handled here.
-- A plain already-unsubscribed row (no hold) is left alone: no status write, no updated_at bump.
--
-- BOTH halves of change 2/3 -- the `meta ? 'hold'` predicate and the meta release -- are scoped to
-- the NON-blocklist branch ($3 IS FALSE), because D6 is literal: the blocklist path is unchanged.
-- Unscoped, a blocklist would release a held row's hold and bump its updated_at, which the admin
-- blocklist writer (blocklist-subscribers) does not do, so two blocklist writers would disagree
-- over a route that is dead today (privacy.allow_blocklist is false).
WITH lists AS (
    SELECT list_id FROM campaign_lists
    LEFT JOIN campaigns ON (campaign_lists.campaign_id = campaigns.id)
    WHERE campaigns.uuid = $1
),
targets AS (
    SELECT list_id FROM lists WHERE list_id IS NOT NULL
    UNION
    SELECT UNNEST(brand_marketing_list_ids(campaign_brand($1::UUID)))
),
sub AS (
    UPDATE subscribers SET status = (CASE WHEN $3 IS TRUE THEN 'blocklisted' ELSE status END)
    WHERE uuid = $2 RETURNING id
),
-- Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D2) -- the person's own click
-- records the brand opt-out (source 'campaign'), whether or not a row changed, when the campaign
-- resolves to one brand (a campaign sent from a transactional list of the brand included). The
-- blocklist branch, an untagged or two-brand campaign and an unknown subscriber record nothing.
-- The first record stands.
rec AS (
    INSERT INTO brand_optouts (subscriber_id, brand, source)
    SELECT sub.id, campaign_brand($1::UUID), 'campaign' FROM sub
    WHERE $3 IS FALSE AND campaign_brand($1::UUID) IS NOT NULL
    ON CONFLICT (subscriber_id, brand) DO NOTHING
)
UPDATE subscriber_lists SET status = 'unsubscribed', updated_at=NOW(),
    meta=(CASE WHEN $3 IS FALSE AND status = 'unsubscribed'
        THEN subscriber_lists_release_hold(meta, 'unsubscribed') ELSE meta END)
    WHERE
    subscriber_id = (SELECT id FROM sub) AND
    (status != 'unsubscribed' OR ($3 IS FALSE AND meta ? 'hold')) AND
    -- If $3 is false, unsubscribe from the brand's marketing lists ∪ the campaign's own lists,
    -- otherwise all lists.
    CASE WHEN $3 IS FALSE THEN list_id = ANY(SELECT list_id FROM targets) ELSE list_id != 0 END;

-- name: unsubscribe-brand
-- Fork (brand unsubscribe, integrations BRAND-UNSUBSCRIBE-SPEC D4). The admin route behind R3
-- (our Manage Preferences page, unticking a brand -- both the listmonk-channel leg and the
-- ZMA-channel mirror leg) and behind the backwards repair. Subscribers $1, brand $2; the target
-- set is brand_marketing_list_ids($2) and nothing else -- the caller never names a list, so D1's
-- definition is the only one there is. Same row predicate and same explicit hold release as
-- unsubscribe-by-campaign above, for the same reasons; a plain already-unsubscribed row is left
-- alone. No row is ever inserted (D9).
-- Fork (campaign unsubscribes, integrations MATRIX-EXPORT-UNSUB-SPEC D2): RETURNING subscriber_id --
-- one row per changed subscriber_lists row, so the caller (DISTINCT in Go) knows whose rows changed
-- and records the Preferences route for those only. Nothing else in the statement changed.
-- Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D2) -- every EXISTING subscriber
-- passed records the brand opt-out (source 'preferences') whether or not a row changed (the
-- person's act is the fact); an unknown id is a silent no-op. The first record stands.
WITH rec AS (
    INSERT INTO brand_optouts (subscriber_id, brand, source)
    SELECT id, $2::TEXT, 'preferences' FROM subscribers WHERE id = ANY($1::INT[])
    ON CONFLICT (subscriber_id, brand) DO NOTHING
)
UPDATE subscriber_lists SET status = 'unsubscribed', updated_at=NOW(),
    meta=(CASE WHEN status = 'unsubscribed' THEN subscriber_lists_release_hold(meta, 'unsubscribed') ELSE meta END)
    WHERE subscriber_id = ANY($1::INT[])
        AND list_id = ANY(brand_marketing_list_ids($2))
        AND (status != 'unsubscribed' OR meta ? 'hold')
    RETURNING subscriber_id;

-- name: record-campaign-unsubscribe
-- Fork (campaign unsubscribes, integrations MATRIX-EXPORT-UNSUB-SPEC D1/D4). The footer / one-click
-- record: campaign UUID $1, subscriber UUID $2, route $3. Run by the public unsubscribe handler AFTER
-- unsubscribe-by-campaign changed at least one row, as a separate best-effort statement (an error is
-- logged and swallowed -- recording never fails an unsubscribe). An unknown or dummy campaign UUID
-- matches no campaign and inserts nothing. The first route wins (ON CONFLICT DO NOTHING).
INSERT INTO campaign_unsubscribes (campaign_id, subscriber_id, route)
    SELECT c.id, s.id, $3 FROM campaigns c, subscribers s
    WHERE c.uuid = $1::UUID AND s.uuid = $2::UUID
    ON CONFLICT (campaign_id, subscriber_id) DO NOTHING;

-- name: record-brand-unsubscribes
-- Fork (campaign unsubscribes, integrations MATRIX-EXPORT-UNSUB-SPEC D5). The Preferences record:
-- campaign UUID $1 (the Manage Preferences page's c, forwarded as campaign_uuid), subscribers $2 (the
-- ones whose rows unsubscribe-brand changed), brand $3. Inserts only when the campaign exists AND its
-- brand (campaign_brand) equals the unsubscribed brand -- a mismatched or unknown campaign records
-- nothing. A non-UUID $1 raises a cast error inside this statement, which the caller swallows.
INSERT INTO campaign_unsubscribes (campaign_id, subscriber_id, route)
    SELECT c.id, sid, 'preferences' FROM campaigns c, UNNEST($2::INT[]) sid
    WHERE c.uuid = $1::UUID AND campaign_brand($1::UUID) = $3::TEXT
    ON CONFLICT (campaign_id, subscriber_id) DO NOTHING;

-- name: get-join-plan
-- Fork (join link, integrations listmonk/JOIN-LINK-SPEC D2/D4/D10). The plan both verbs of
-- /subscription/join read, for subscriber $1 and campaign $2, plus what the page shows (the
-- address, the subscriber's own language for the page-language fallback, the brand's From for
-- its display name). Read-only -- the GET calls this and nothing else.
SELECT p.outcome, COALESCE(p.brand, '') AS brand, COALESCE(p.list_id, 0) AS list_id, COALESCE(p.lang, '') AS lang,
    COALESCE(s.email, '') AS email, COALESCE(s.attribs->>'lang', '') AS sub_lang,
    COALESCE(b.from_email, '') AS from_email
FROM join_plan($1::UUID, $2::UUID) p
LEFT JOIN subscribers s ON (s.uuid = $1::UUID)
LEFT JOIN brands b ON (b.slug = p.brand);

-- name: join-brand
-- Fork (join link, integrations listmonk/JOIN-LINK-SPEC D5/D7/D8). The ONE write of the join
-- route, one statement, subscriber $1 and campaign $2. It re-evaluates join_plan in its own
-- snapshot and INSERTs the brand master row only when the outcome is join, as a NEW subscriber
-- (status confirmed, NO listmonk.backfill, so the trigger stamps confirmed_at and a running
-- welcome on the master list in the joiner's language selects them), with meta.join = {at,
-- campaign_id}. ON CONFLICT DO NOTHING RETURNING -- and every other write is conditioned on a row
-- having been returned, so a concurrent writer that won the row (S2-7) leaves no stamp, no
-- language and no deletion behind. When a row was returned
--   (a) attribs.confirms[brand] = {at, from = join}, merged into the existing confirms;
--   (b) attribs.lang = the campaign's language, ONLY when the subscriber has none;
--   (c) the person's row on the campaign's own list is DELETED when, and only when, that list
--       carries the tag winback. A row on any other list is never touched (a journey step or
--       queue row is a processed marker).
-- No signups key and no IP are written. An existing master row is never changed (join_plan
-- never says join while one exists, and the conflict clause covers the race).
WITH p AS (
    SELECT * FROM join_plan($1::UUID, $2::UUID)
),
s AS (SELECT id FROM subscribers WHERE uuid = $1::UUID),
c AS (SELECT id FROM campaigns WHERE uuid = $2::UUID),
ts AS (SELECT TO_CHAR(NOW() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') AS at),
ins AS (
    INSERT INTO subscriber_lists (subscriber_id, list_id, status, meta)
    SELECT s.id, p.list_id, 'confirmed',
        JSONB_BUILD_OBJECT('join', JSONB_BUILD_OBJECT('at', ts.at, 'campaign_id', c.id))
    FROM p, s, c, ts
    WHERE p.outcome = 'join' AND p.list_id IS NOT NULL
    ON CONFLICT (subscriber_id, list_id) DO NOTHING
    RETURNING subscriber_id, list_id
),
stamp AS (
    UPDATE subscribers sb SET
        attribs = (sb.attribs
            || JSONB_BUILD_OBJECT('confirms',
                (CASE WHEN JSONB_TYPEOF(sb.attribs->'confirms') = 'object' THEN sb.attribs->'confirms' ELSE '{}'::JSONB END)
                || JSONB_BUILD_OBJECT(p.brand, JSONB_BUILD_OBJECT('at', ts.at, 'from', 'join'))))
            || (CASE WHEN NULLIF(sb.attribs->>'lang', '') IS NULL AND NULLIF(p.lang, '') IS NOT NULL
                THEN JSONB_BUILD_OBJECT('lang', p.lang) ELSE '{}'::JSONB END),
        updated_at = NOW()
    FROM ins, p, ts
    WHERE sb.id = ins.subscriber_id
    RETURNING sb.id
),
del AS (
    DELETE FROM subscriber_lists d
    USING ins, c, campaign_lists cl, lists wl
    WHERE d.subscriber_id = ins.subscriber_id
        AND cl.campaign_id = c.id AND wl.id = cl.list_id AND d.list_id = wl.id
        AND 'winback' = ANY(wl.tags) AND wl.id <> ins.list_id
    RETURNING d.list_id
)
SELECT (SELECT COUNT(*) FROM ins) > 0 AS joined;

-- name: hold-subscribers-lists
-- Fork (holds). Puts subscribers $1 on list $2 on HOLD with the hold object $3 (at is stamped
-- here). $4 is the consent-time bound (NULL = none), a row updated at or after it is skipped.
-- $5 false is the default mode, where a confirmed or unconfirmed row flips to unsubscribed and
-- updated_at bumps, an unsubscribed row WITHOUT a hold is a real opt-out and is never stamped,
-- and a held row is re-stamped only when hold.rule differs (updated_at untouched). A held row
-- under the SAME rule whose stored hold would change by merging $3 into it gets that merge with
-- its at kept (the asks bookkeeping of the re-permission flow), and an identical call is a no-op.
-- $5 true is relabel mode for a backfill, stamping only plain unsubscribed rows and never
-- changing status or updated_at, and skipping a row that carries hold_released (an opt-out recorded
-- after an earlier hold is consent, reported as opt_out_after_hold). A NEW stamp (either mode) drops a
-- stale hold_released so a row is never both held and released. No row is ever inserted.
-- Returns one row per distinct input id with held and, when not held, why.
WITH ids AS (
    SELECT DISTINCT UNNEST($1::INT[]) AS id
),
cur AS (
    SELECT ids.id, sl.status, sl.meta, sl.updated_at
    FROM ids LEFT JOIN subscriber_lists sl ON (sl.subscriber_id = ids.id AND sl.list_id = $2)
),
upd AS (
    UPDATE subscriber_lists sl SET
        status = (CASE WHEN $5 THEN sl.status ELSE 'unsubscribed'::subscription_status END),
        meta = (CASE
            WHEN NOT $5 AND sl.status = 'unsubscribed' AND sl.meta ? 'hold'
                AND sl.meta->'hold'->>'rule' IS NOT DISTINCT FROM $3::JSONB->>'rule'
            THEN sl.meta
            ELSE sl.meta - 'hold_released'
        END) || JSONB_BUILD_OBJECT('hold', (CASE
            WHEN NOT $5 AND sl.status = 'unsubscribed' AND sl.meta ? 'hold'
                AND sl.meta->'hold'->>'rule' IS NOT DISTINCT FROM $3::JSONB->>'rule'
            THEN (sl.meta->'hold') || ($3::JSONB - 'at')
            ELSE $3::JSONB || JSONB_BUILD_OBJECT('at', TO_CHAR(NOW() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'))
        END)),
        updated_at = (CASE WHEN NOT $5 AND sl.status <> 'unsubscribed' THEN NOW() ELSE sl.updated_at END)
    WHERE sl.list_id = $2 AND sl.subscriber_id = ANY(SELECT id FROM ids)
        AND ($4::TIMESTAMPTZ IS NULL OR sl.updated_at < $4::TIMESTAMPTZ)
        AND (CASE WHEN $5
            THEN sl.status = 'unsubscribed' AND NOT sl.meta ? 'hold' AND NOT sl.meta ? 'hold_released'
            ELSE sl.status <> 'unsubscribed' OR (sl.meta ? 'hold' AND (
                sl.meta->'hold'->>'rule' IS DISTINCT FROM $3::JSONB->>'rule'
                OR (sl.meta->'hold') || ($3::JSONB - 'at') IS DISTINCT FROM sl.meta->'hold'))
        END)
    RETURNING sl.subscriber_id
)
SELECT cur.id, (upd.subscriber_id IS NOT NULL) AS held,
    (CASE
        WHEN upd.subscriber_id IS NOT NULL THEN ''
        WHEN cur.status IS NULL THEN 'not_on_list'
        WHEN $4::TIMESTAMPTZ IS NOT NULL AND cur.updated_at >= $4::TIMESTAMPTZ THEN 'updated_after_bound'
        WHEN cur.status = 'unsubscribed' AND cur.meta ? 'hold' THEN 'already_held'
        WHEN cur.status = 'unsubscribed' AND cur.meta ? 'hold_released' THEN 'opt_out_after_hold'
        WHEN cur.status = 'unsubscribed' THEN 'opt_out'
        ELSE cur.status::TEXT
    END) AS why
FROM cur LEFT JOIN upd ON (upd.subscriber_id = cur.id)
ORDER BY cur.id;

-- name: delete-unconfirmed-subscriptions
WITH optins AS (
    SELECT id FROM lists WHERE optin = 'double'
)
DELETE FROM subscriber_lists
    WHERE status = 'unconfirmed' AND list_id IN (SELECT id FROM optins) AND created_at < $1;


-- Partial and RAW queries used to construct arbitrary subscriber
-- queries for segmentation follow.

-- name: query-subscribers
-- raw: true
-- Unprepared statement for issuring arbitrary WHERE conditions for
-- searching subscribers. While the results are sliced using offset+limit,
-- there's a COUNT() OVER() that still returns the total result count
-- for pagination in the frontend, albeit being a field that'll repeat
-- with every resultant row.
SELECT subscribers.* FROM subscribers
    LEFT JOIN subscriber_lists
    ON (
        -- Optional list filtering.
        (CASE WHEN CARDINALITY($1::INT[]) > 0 THEN true ELSE false END)
        AND subscriber_lists.subscriber_id = subscribers.id
        AND ($2 = '' OR subscriber_lists.status = $2::subscription_status)
    )
    WHERE (CARDINALITY($1) = 0 OR subscriber_lists.list_id = ANY($1::INT[]))
    AND (CASE WHEN $3 != '' THEN name ~* $3 OR email ~* $3 ELSE TRUE END)
    AND %query%
    ORDER BY %order% OFFSET $4 LIMIT (CASE WHEN $5 < 1 THEN NULL ELSE $5 END);

-- name: query-subscribers-count
-- Replica of query-subscribers for obtaining the results count.
SELECT COUNT(*) AS total FROM subscribers
    LEFT JOIN subscriber_lists
    ON (
        -- Optional list filtering.
        (CASE WHEN CARDINALITY($1::INT[]) > 0 THEN true ELSE false END)
        AND subscriber_lists.subscriber_id = subscribers.id
        AND ($2 = '' OR subscriber_lists.status = $2::subscription_status)
    )
    WHERE (CARDINALITY($1) = 0 OR subscriber_lists.list_id = ANY($1::INT[]))
    AND (CASE WHEN $3 != '' THEN name ~* $3 OR email ~* $3 ELSE TRUE END)
    AND %query%;

-- name: query-subscribers-count-all
-- Cached query for getting the "all" subscriber count without arbitrary conditions.
SELECT COALESCE(SUM(subscriber_count), 0) AS total FROM mat_list_subscriber_stats
    WHERE list_id = ANY(CASE WHEN CARDINALITY($1::INT[]) > 0 THEN $1 ELSE '{0}' END)
    -- Fork (holds). status is TEXT in the view since v6.2.10 (it carries the held
    -- pseudo-status), so compare as text. A cast to subscription_status raises there.
    AND ($2 = '' OR status = $2);

-- name: query-subscribers-for-export
-- raw: true
-- Unprepared statement for issuring arbitrary WHERE conditions for
-- searching subscribers to do bulk CSV export.
SELECT subscribers.id,
       subscribers.uuid,
       subscribers.email,
       subscribers.name,
       subscribers.status,
       subscribers.attribs,
       subscribers.created_at,
       subscribers.updated_at
       FROM subscribers
    LEFT JOIN subscriber_lists
    ON (
        -- Optional list filtering.
        (CASE WHEN CARDINALITY($1::INT[]) > 0 THEN true ELSE false END)
        AND subscriber_lists.subscriber_id = subscribers.id
        AND ($4 = '' OR subscriber_lists.status = $4::subscription_status)
    )
    WHERE subscriber_lists.list_id = ALL($1::INT[]) AND id > $2
    AND (CASE WHEN CARDINALITY($3::INT[]) > 0 THEN id=ANY($3) ELSE true END)
    AND (CASE WHEN $5 != '' THEN name ~* $5 OR email ~* $5 ELSE TRUE END)
    AND %query%
    ORDER BY subscribers.id ASC LIMIT (CASE WHEN $6 < 1 THEN NULL ELSE $6 END);

-- name: query-subscribers-template
-- raw: true
-- This raw query is reused in multiple queries (blocklist, add to list, delete)
-- etc., so it's kept has a raw template to be injected into other raw queries,
-- and for the same reason, it is not terminated with a semicolon.
--
-- All queries that embed this query should expect
-- $1=true/false (dry-run or not) and $2=[]INT (option list IDs).
-- That is, their positional arguments should start from $4.
SELECT subscribers.id FROM subscribers
LEFT JOIN subscriber_lists
ON (
    -- Optional list filtering.
    (CASE WHEN CARDINALITY($2::INT[]) > 0 THEN true ELSE false END)
    AND subscriber_lists.subscriber_id = subscribers.id
    AND ($3 = '' OR subscriber_lists.status = $3::subscription_status)
)
WHERE subscriber_lists.list_id = ALL($2::INT[])
    AND (CASE WHEN $4 != '' THEN name ~* $4 OR email ~* $4 ELSE TRUE END)
    AND %query%
LIMIT (CASE WHEN $1 THEN 1 END)

-- name: delete-subscribers-by-query
-- raw: true
WITH subs AS (%query%)
DELETE FROM subscribers WHERE id=ANY(SELECT id FROM subs);

-- name: blocklist-subscribers-by-query
-- raw: true
WITH subs AS (%query%),
b AS (
    UPDATE subscribers SET status='blocklisted', updated_at=NOW()
    WHERE id = ANY(SELECT id FROM subs)
)
UPDATE subscriber_lists SET status='unsubscribed', updated_at=NOW()
    WHERE subscriber_id = ANY(SELECT id FROM subs);

-- name: add-subscribers-to-lists-by-query
-- raw: true
-- Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D6) -- returns skipped_optout, as
-- add-subscribers-to-lists.
WITH subs AS (%query%),
ins AS (
INSERT INTO subscriber_lists (subscriber_id, list_id, status)
    -- Fork (evergreen). Same default as add-subscribers-to-lists.
    (SELECT a, b,
        (CASE WHEN $6 != '' THEN $6::subscription_status
              WHEN sub.status = 'blocklisted' THEN 'unsubscribed'::subscription_status
              WHEN l.optin = 'single' THEN 'confirmed'::subscription_status
              ELSE 'unconfirmed' END)
     FROM UNNEST(ARRAY(SELECT id FROM subs)) a CROSS JOIN UNNEST($5::INT[]) b
     LEFT JOIN lists l ON l.id = b
     LEFT JOIN subscribers sub ON sub.id = a)
    ON CONFLICT (subscriber_id, list_id) DO NOTHING
)
SELECT COUNT(DISTINCT k.subscriber_id) AS skipped_optout
    FROM brand_optout_skips(ARRAY(SELECT id FROM subs), $5::INT[]) k JOIN subscribers sub ON (sub.id = k.subscriber_id)
    WHERE ($6 = '' OR $6 <> 'unsubscribed') AND sub.status <> 'blocklisted';

-- name: delete-subscriptions-by-query
-- raw: true
WITH subs AS (%query%)
DELETE FROM subscriber_lists
    WHERE (subscriber_id, list_id) = ANY(SELECT a, b FROM UNNEST(ARRAY(SELECT id FROM subs)) a, UNNEST($5::INT[]) b);

-- name: unsubscribe-subscribers-from-lists-by-query
-- raw: true
WITH subs AS (%query%)
-- Fork (holds). Same release rule as unsubscribe-subscribers-from-lists.
UPDATE subscriber_lists SET status='unsubscribed', updated_at=NOW(),
    meta=(CASE WHEN status = 'unsubscribed' THEN subscriber_lists_release_hold(meta, 'unsubscribed') ELSE meta END)
    WHERE (subscriber_id, list_id) = ANY(SELECT a, b FROM UNNEST(ARRAY(SELECT id FROM subs)) a, UNNEST($5::INT[]) b);


-- privacy
-- name: export-subscriber-data
WITH prof AS (
    SELECT id, uuid, email, name, attribs, status, created_at, updated_at FROM subscribers WHERE
    CASE WHEN $1 > 0 THEN id = $1 ELSE uuid = $2 END
),
subs AS (
    SELECT subscriber_lists.status AS subscription_status,
            (CASE WHEN lists.type = 'private' THEN 'Private list' ELSE lists.name END) as name,
            lists.type, subscriber_lists.created_at,
            -- Fork (holds). meta carries a hold and its release, so a person's own export shows them.
            subscriber_lists.meta
    FROM lists
    LEFT JOIN subscriber_lists ON (subscriber_lists.list_id = lists.id)
    WHERE subscriber_lists.subscriber_id = (SELECT id FROM prof)
),
views AS (
    SELECT subject as campaign, COUNT(subscriber_id) as views FROM campaign_views
        LEFT JOIN campaigns ON (campaigns.id = campaign_views.campaign_id)
        WHERE subscriber_id = (SELECT id FROM prof)
        GROUP BY campaigns.id ORDER BY campaigns.id
),
clicks AS (
    SELECT url, COUNT(subscriber_id) as clicks FROM link_clicks
        LEFT JOIN links ON (links.id = link_clicks.link_id)
        WHERE subscriber_id = (SELECT id FROM prof)
        GROUP BY links.id ORDER BY links.id
)
SELECT (SELECT email FROM prof) as email,
        COALESCE((SELECT JSON_AGG(t) FROM prof t), '{}') AS profile,
        COALESCE((SELECT JSON_AGG(t) FROM subs t), '[]') AS subscriptions,
        COALESCE((SELECT JSON_AGG(t) FROM views t), '[]') AS campaign_views,
        COALESCE((SELECT JSON_AGG(t) FROM clicks t), '[]') AS link_clicks;

-- name: get-subscriber-activity
-- Gets the subscriber's campaign views and link clicks with detailed information
-- for display in the Activity tab
WITH views AS (
    SELECT
        c.id,
        c.uuid,
        c.name,
        c.subject,
        COUNT(*) as view_count,
        MAX(cv.created_at) as last_viewed_at
    FROM campaign_views cv
    LEFT JOIN campaigns c ON c.id = cv.campaign_id
    WHERE cv.subscriber_id = $1
    GROUP BY c.id, c.uuid, c.name, c.subject
    ORDER BY last_viewed_at DESC
),
clicks AS (
    SELECT
        l.id as link_id,
        l.url,
        c.id as campaign_id,
        c.uuid as campaign_uuid,
        c.name as campaign_name,
        c.subject as campaign_subject,
        COUNT(*) as click_count,
        MAX(lc.created_at) as last_clicked_at
    FROM link_clicks lc
    LEFT JOIN links l ON l.id = lc.link_id
    LEFT JOIN campaigns c ON c.id = lc.campaign_id
    WHERE lc.subscriber_id = $1
    GROUP BY l.id, l.url, c.id, c.uuid, c.name, c.subject
    ORDER BY last_clicked_at DESC
)
SELECT
    COALESCE((SELECT JSON_AGG(v) FROM views v), '[]') as campaign_views,
    COALESCE((SELECT JSON_AGG(c) FROM clicks c), '[]') as link_clicks;
