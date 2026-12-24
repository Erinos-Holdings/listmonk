-- campaigns
-- name: create-campaign
-- This creates the campaign and inserts campaign_lists relationships.
WITH tpl AS (
    -- Select the template for the given template ID or use the default template.
    SELECT
        -- If the template is a visual template, then use it's HTML body as the campaign
        -- body and its block source as the campaign's block source,
        -- and don't set a template_id in the campaigns table, as it's essentially an
        -- HTML template body "import" during creation.
        (CASE WHEN type = 'campaign_visual' THEN NULL ELSE id END) AS id,
        (CASE WHEN type = 'campaign_visual' THEN body ELSE '' END) AS body,
        (CASE WHEN type = 'campaign_visual' THEN body_source ELSE NULL END) AS body_source,
        (CASE WHEN type = 'campaign_visual' THEN 'visual' ELSE 'richtext' END) AS content_type
    FROM templates
    WHERE
        CASE
            -- If a template ID is present, use it. If not, use the default template only if
            -- it's not a visual template.
            WHEN $14::INT IS NOT NULL THEN id = $14::INT
            ELSE $8 != 'visual' AND is_default = TRUE
        END
    LIMIT 1
),
camp AS (
    INSERT INTO campaigns (uuid, type, name, subject, from_email, body, altbody,
        content_type, send_at, headers, attribs, tags, messenger, template_id, to_send,
        max_subscriber_id, archive, archive_slug, archive_template_id, archive_meta, body_source,
        evergreen, send_delay_secs)
        SELECT $1, $2, $3, $4, $5,
            -- body
            COALESCE(NULLIF($6, ''), (SELECT body FROM tpl), ''),
            $7,
            $8::content_type,
            $9, $10, $11, $12, $13,
            (SELECT id FROM tpl),
            0,
            0,
            $16, $17,
            -- archive_template_id
            $18,
            $19,
            -- body_source
            COALESCE($21, (SELECT body_source FROM tpl)),
            -- Fork (evergreen)
            $22, $23
        RETURNING id
),
med AS (
    INSERT INTO campaign_media (campaign_id, media_id, filename)
        (SELECT (SELECT id FROM camp), id, filename FROM media WHERE id=ANY($20::INT[]))
),
insLists AS (
    INSERT INTO campaign_lists (campaign_id, list_id, list_name)
        SELECT (SELECT id FROM camp), id, name FROM lists WHERE id=ANY($15::INT[])
)
SELECT id FROM camp;

-- name: query-campaigns
-- Here, 'lists' is returned as an aggregated JSON array from campaign_lists because
-- the list reference may have been deleted.
-- While the results are sliced using offset+limit,
-- there's a COUNT() OVER() that still returns the total result count
-- for pagination in the frontend, albeit being a field that'll repeat
-- with every resultant row.
SELECT  c.*,
        -- Fork (naming standard, NAMING-STANDARD-SPEC D10) -- the former name, NULL when none.
        (SELECT f.name FROM former_names f WHERE f.kind = 'campaign' AND f.id = c.id) AS former_name,
        -- Fork (integrations CAMPAIGN-GROUP-RENAME-SPEC D11) -- the frozen utm_campaign, NULL until frozen.
        (SELECT u.utm_campaign FROM campaign_utm u WHERE u.campaign_id = c.id) AS utm_campaign,
        COUNT(*) OVER () AS total,
        (
            SELECT COALESCE(ARRAY_TO_JSON(ARRAY_AGG(l)), '[]') FROM (
                SELECT COALESCE(campaign_lists.list_id, 0) AS id,
                campaign_lists.list_name AS name
                FROM campaign_lists WHERE campaign_lists.campaign_id = c.id
        ) l
    ) AS lists
FROM campaigns c
WHERE ($1 = 0 OR id = $1)
    AND (CARDINALITY($2::campaign_status[]) = 0 OR status = ANY($2))
    AND (CARDINALITY($3::VARCHAR(100)[]) = 0 OR $3 <@ tags)
    AND ($4 = '' OR TO_TSVECTOR(CONCAT(name, ' ', subject)) @@ TO_TSQUERY($4) OR CONCAT(c.name, ' ', c.subject) ILIKE $4
        -- Fork (naming standard, NAMING-STANDARD-SPEC D9) -- the search also matches the brand of
        -- the campaign's lists, its slug or its display name (the brands row From's name part).
        -- Keep identical to query-analytics-campaigns' predicate.
        OR EXISTS (SELECT 1 FROM campaign_lists bcl JOIN lists bl ON (bl.id = bcl.list_id)
            LEFT JOIN brands bb ON (bb.slug = list_brand_tag(bl.tags))
            WHERE bcl.campaign_id = c.id AND list_brand_tag(bl.tags) IS NOT NULL
                AND (list_brand_tag(bl.tags) ILIKE REPLACE($4, '&', '%')
                    OR (POSITION('<' IN bb.from_email) > 1
                        AND BTRIM(SPLIT_PART(bb.from_email, '<', 1)) ILIKE REPLACE($4, '&', '%')))))
    -- Fork (naming standard, NAMING-STANDARD-SPEC D2) -- the language toggle. $12 '' = every
    -- campaign; else that language plus every campaign with no language (it shows under every
    -- setting). The node test's langMatches agrees (frontend/src/testdata/lang-filter.json).
    AND ($12 = '' OR c.attribs->>'lang' = $12 OR COALESCE(c.attribs->>'lang', '') = '')
    -- Get all campaigns or filter by list IDs.
    AND (
        $5 OR EXISTS (
            SELECT 1 FROM campaign_lists WHERE campaign_id = c.id AND list_id = ANY($6::INT[])
        )
    )
    -- Fork (evergreen). Scope to automations (true) or broadcasts (false). NULL applies no filter.
    AND ($9::BOOLEAN IS NULL OR c.evergreen = $9)
    -- Fork (list filter). Scope to campaigns targeting any of the given list IDs.
    -- CARDINALITY, never an IS NULL guard -- the handler binds a non-nil empty slice
    -- ('{}'), so IS NULL would never be true and the page would come up empty.
    AND (
        CARDINALITY($10::INT[]) = 0 OR EXISTS (
            SELECT 1 FROM campaign_lists cl WHERE cl.campaign_id = c.id AND cl.list_id = ANY($10)
        )
    )
    -- Fork (matrix polish, integrations MATRIX-POLISH-SPEC D10.2). Scope to the given campaign ids
    -- (the Brand Usage "Last broadcast" link). ANDed with every filter above, so it only narrows;
    -- CARDINALITY for the same '{}' reason as $10.
    AND (CARDINALITY($11::INT[]) = 0 OR c.id = ANY($11))
ORDER BY %order% OFFSET $7 LIMIT (CASE WHEN $8 < 1 THEN NULL ELSE $8 END);

-- name: query-analytics-campaigns
-- Fork (brand analytics, BRAND-ANALYTICS-SPEC D3/D4/D11). The Campaign Analytics picker -- only
-- the fields the picker needs, never bodies, templates or review data. Scoping is the same
-- ANY-list rule query-campaigns and campaign-has-lists use (D2).
--   $1 requested ids; non-empty = exactly those ids that pass scoping, search and limit ignored
--   $2 search string (makeSearchString; empty = all), the query-campaigns predicate except
--      PLAINTO_TSQUERY, because the picker searches per keystroke and TO_TSQUERY 500s on syntax characters
--   $3 exact id for a numeric search (0 = none)
--   $4 all campaigns (campaigns get_all, or blanket list access); else $5 permitted list ids
--   $6 started campaigns only (analytics-only users, D11)
--   $7 limit in search mode
--   $8 the global brand's list ids (GLOBAL-BRAND-SPEC D9), a SEPARATE scope predicate ANDed with
--      the permission one above (query-campaigns' list filter pattern); empty = no scope
--   $9 (integrations BRAND-ROLES-SPEC D3, S4) the user's get|manage list ids; unless $4, a campaign
--      none of whose lists is in $9 -- reached only through analytics-level lists -- is returned only
--      once started (the started-only rule applied per campaign)
--   $10 the campaign tag (integrations CAMPAIGN-TAG-FILTER-SPEC D7; '' = All), bound -- only the
--      campaigns whose tags contain exactly $10. A filter ANDed with the scoping, never in its place.
--   c.sent feeds the page's rates (views / clicks / bounces over Sent, the campaigns list's rule).
--   skipped and smart_off (integrations DOC-ALIGNMENT-SPEC D7) are derived exactly as
--   get-campaign-matrix derives them -- a broadcast's campaign_smart_skips rows (NULL for a
--   journey) and a broadcast switched off -- so the Campaign Analytics Skipped figure is the Matrix's.
--   skipped_lookback / skipped_lookahead / skipped_silent (integrations SIXTY-DAY-OPENS-SPEC D5) are
--   the matrix's reason counts, by the same NULL-reason column test.
--   (integrations AUDIENCE-SELECT-SPEC D3, was CHARITY-AUDIENCE-SPEC D4) a DISPLAY reader -- skipped
--   excludes reason audience (outside the campaign's audience -- never a recipient, not a skip), so the
--   reason counts still sum to it.
SELECT c.id, c.name, c.status, c.evergreen, c.started_at, c.created_at, c.sent,
    CASE WHEN NOT c.evergreen THEN (SELECT COUNT(*) FROM campaign_smart_skips sk WHERE sk.campaign_id = c.id
        AND sk.reason IS DISTINCT FROM 'audience') END AS skipped,
    CASE WHEN NOT c.evergreen THEN (SELECT COUNT(*) FROM campaign_smart_skips sk WHERE sk.campaign_id = c.id
        AND COALESCE(sk.reason, CASE WHEN sk.due_list_id IS NOT NULL THEN 'lookahead' ELSE 'lookback' END) = 'lookback') END AS skipped_lookback,
    CASE WHEN NOT c.evergreen THEN (SELECT COUNT(*) FROM campaign_smart_skips sk WHERE sk.campaign_id = c.id
        AND COALESCE(sk.reason, CASE WHEN sk.due_list_id IS NOT NULL THEN 'lookahead' ELSE 'lookback' END) = 'lookahead') END AS skipped_lookahead,
    CASE WHEN NOT c.evergreen THEN (SELECT COUNT(*) FROM campaign_smart_skips sk WHERE sk.campaign_id = c.id
        AND COALESCE(sk.reason, CASE WHEN sk.due_list_id IS NOT NULL THEN 'lookahead' ELSE 'lookback' END) = 'silent') END AS skipped_silent,
    -- Fork (promo series, integrations PROMO-SERIES-SPEC D5/D7) -- the purchased reason count (the four
    -- sum to skipped) and the picker label's Code and Step, read without a cast.
    CASE WHEN NOT c.evergreen THEN (SELECT COUNT(*) FROM campaign_smart_skips sk WHERE sk.campaign_id = c.id
        AND sk.reason = 'purchased') END AS skipped_purchased,
    CASE WHEN JSONB_TYPEOF(c.attribs->'promo_code') = 'string' THEN c.attribs->>'promo_code' END AS promo_code,
    CASE WHEN c.attribs->'promo_step' = '1'::JSONB THEN 1 WHEN c.attribs->'promo_step' = '2'::JSONB THEN 2
        WHEN c.attribs->'promo_step' = '3'::JSONB THEN 3 END AS promo_step,
    (NOT c.evergreen AND (c.attribs->'smart_sending') IS NOT DISTINCT FROM 'false'::JSONB) AS smart_off
FROM campaigns c
WHERE (
    CASE WHEN CARDINALITY($1::INT[]) > 0 THEN c.id = ANY($1::INT[])
    ELSE (
        $2::TEXT = ''
        OR TO_TSVECTOR(CONCAT(c.name, ' ', c.subject)) @@ PLAINTO_TSQUERY($2::TEXT)
        OR CONCAT(c.name, ' ', c.subject) ILIKE $2::TEXT
        OR c.id = $3::INT
        -- Fork (naming standard, NAMING-STANDARD-SPEC D9) -- query-campaigns' brand predicate.
        OR EXISTS (SELECT 1 FROM campaign_lists bcl JOIN lists bl ON (bl.id = bcl.list_id)
            LEFT JOIN brands bb ON (bb.slug = list_brand_tag(bl.tags))
            WHERE bcl.campaign_id = c.id AND list_brand_tag(bl.tags) IS NOT NULL
                AND (list_brand_tag(bl.tags) ILIKE REPLACE($2::TEXT, '&', '%')
                    OR (POSITION('<' IN bb.from_email) > 1
                        AND BTRIM(SPLIT_PART(bb.from_email, '<', 1)) ILIKE REPLACE($2::TEXT, '&', '%'))))
    ) END
)
    AND (
        $4::BOOLEAN OR EXISTS (
            SELECT 1 FROM campaign_lists cl WHERE cl.campaign_id = c.id AND cl.list_id = ANY($5::INT[])
        )
    )
    AND (NOT $6::BOOLEAN OR c.started_at IS NOT NULL)
    AND (
        $4::BOOLEAN OR c.started_at IS NOT NULL OR EXISTS (
            SELECT 1 FROM campaign_lists cl WHERE cl.campaign_id = c.id AND cl.list_id = ANY($9::INT[])
        )
    )
    AND (
        CARDINALITY($8::INT[]) = 0 OR EXISTS (
            SELECT 1 FROM campaign_lists cl WHERE cl.campaign_id = c.id AND cl.list_id = ANY($8::INT[])
        )
    )
    AND ($10::TEXT = '' OR $10::TEXT = ANY(c.tags))
ORDER BY c.created_at DESC, c.id DESC
LIMIT (CASE WHEN CARDINALITY($1::INT[]) > 0 THEN NULL ELSE $7::INT END);

-- name: get-campaign
-- Fork (template freeze) — a campaign that has run renders its frozen_template_body
-- snapshot, not the live template — but only for the sending template; an archive
-- template ($4 != 'default') is a display concern and stays live.
SELECT campaigns.*,
    -- Fork (naming standard, NAMING-STANDARD-SPEC D10) -- the former name, NULL when none.
    (SELECT f.name FROM former_names f WHERE f.kind = 'campaign' AND f.id = campaigns.id) AS former_name,
    -- Fork (integrations CAMPAIGN-GROUP-RENAME-SPEC D11) -- the frozen utm_campaign, NULL until frozen.
    (SELECT u.utm_campaign FROM campaign_utm u WHERE u.campaign_id = campaigns.id) AS utm_campaign,
    COALESCE(CASE WHEN $4 = 'default' THEN campaigns.frozen_template_body END, templates.body, (SELECT body FROM templates WHERE is_default = true LIMIT 1), '') AS template_body
    FROM campaigns
    LEFT JOIN templates ON (
        CASE WHEN $4 = 'default' THEN templates.id = campaigns.template_id
        ELSE templates.id = campaigns.archive_template_id END
    )
    WHERE CASE
            WHEN $1 > 0 THEN campaigns.id = $1
            WHEN $3 != '' THEN campaigns.archive_slug = $3
            ELSE uuid = $2
          END;

-- name: get-archived-campaigns
SELECT COUNT(*) OVER () AS total, campaigns.*,
    -- Fork (template freeze) — archived campaigns rendering through their sending
    -- template ($3 = 'default') would show the frozen snapshot; a dedicated archive
    -- template stays live. NOTE — today's only caller (core.GetArchivedCampaigns) always
    -- passes the archive selector, so the freeze branch here is currently unreachable —
    -- public archive pages always render live. Kept for symmetry with get-campaign and
    -- for any future default-selector caller; the frozen in-browser view is
    -- {{ MessageURL }} (ViewCampaignMessage), which fetches with the default type.
    COALESCE(CASE WHEN $3 = 'default' THEN campaigns.frozen_template_body END, templates.body, (SELECT body FROM templates WHERE is_default = true LIMIT 1), '') AS template_body
    FROM campaigns
    LEFT JOIN templates ON (
        CASE WHEN $3 = 'default' THEN templates.id = campaigns.template_id
        ELSE templates.id = campaigns.archive_template_id END
    )
    WHERE campaigns.archive=true AND campaigns.type='regular' AND campaigns.status=ANY('{running, paused, finished}')
    ORDER by campaigns.created_at DESC OFFSET $1 LIMIT $2;

-- name: get-campaign-stats
-- raw: true
-- This query is used to lazy load campaign stats (views, counts, list of lists) given a list of campaign IDs.
-- The query returns results in the same order as the given campaign IDs, and for non-existent campaign IDs,
-- the query still returns a row with 0 values. Thus, for lazy loading, the application simply iterate on the results in
-- the same order as the list of campaigns it would've queried and attach the results.
-- Fork (campaign list rates, CAMPAIGN-RATES-SPEC D1/D3) -- prepared on boot (cmd/init.go) beside the
-- analytics view and click counts, which interpolates the counted expression per individual tracking.
-- ON counts DISTINCT subscriber_id for views and clicks (NULL-subscriber rows excluded, like the link
-- and country counts), OFF counts raw rows (campaign_id). Bounces stay a raw row count in both modes.
WITH lists AS (
    SELECT campaign_id, JSON_AGG(JSON_BUILD_OBJECT('id', list_id, 'name', list_name)) AS lists FROM campaign_lists
    WHERE campaign_id = ANY($1) GROUP BY campaign_id
),
media AS (
    SELECT campaign_id, JSON_AGG(JSON_BUILD_OBJECT('id', media_id, 'filename', filename)) AS media FROM campaign_media
    WHERE campaign_id = ANY($1) GROUP BY campaign_id
),
views AS (
    SELECT campaign_id, COUNT(%[1]s) as num FROM campaign_views
    WHERE campaign_id = ANY($1)
    GROUP BY campaign_id
),
clicks AS (
    SELECT campaign_id, COUNT(%[1]s) as num FROM link_clicks
    WHERE campaign_id = ANY($1)
    GROUP BY campaign_id
),
-- Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D8) -- hard_bounces and
-- complaints are the raw rows of those two types, in both modes, beside the UNCHANGED combined
-- bounces (a new number is a new field).
bounces AS (
    SELECT campaign_id, COUNT(campaign_id) as num,
        COUNT(campaign_id) FILTER (WHERE type = 'hard') AS hard,
        COUNT(campaign_id) FILTER (WHERE type = 'complaint') AS complaint
    FROM bounces
    WHERE campaign_id = ANY($1)
    GROUP BY campaign_id
),
-- Fork (smart sending, integrations SMART-SENDING-SPEC D5) -- skipped = the recipients the campaign's
-- claim recorded as Smart Sending skips (campaign_smart_skips rows); 0 when none.
-- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D3, was CHARITY-AUDIENCE-SPEC D4) -- a
-- DISPLAY reader. An audience row (outside the campaign's audience -- never a recipient) is not a skip
-- and is not counted.
skips AS (
    SELECT campaign_id, COUNT(*) AS num FROM campaign_smart_skips
    WHERE campaign_id = ANY($1) AND reason IS DISTINCT FROM 'audience'
    GROUP BY campaign_id
),
-- Fork (full-mailbox retry, integrations listmonk/MAILBOX-FULL-RETRY-SPEC D9.2) -- resent = the
-- campaign's re-sends that WERE sent (campaign_resends rows with sent_at); a claimed, errored or
-- unconfirmed row never counts. 0 when none.
resends AS (
    SELECT campaign_id, COUNT(*) AS num FROM campaign_resends
    WHERE campaign_id = ANY($1) AND sent_at IS NOT NULL
    GROUP BY campaign_id
)
SELECT id as campaign_id,
    COALESCE(v.num, 0) AS views,
    COALESCE(c.num, 0) AS clicks,
    COALESCE(b.num, 0) AS bounces,
    COALESCE(b.hard, 0) AS hard_bounces,
    COALESCE(b.complaint, 0) AS complaints,
    COALESCE(k.num, 0) AS skipped,
    COALESCE(r.num, 0) AS resent,
    COALESCE(l.lists, '[]') AS lists,
    COALESCE(m.media, '[]') AS media
FROM (SELECT id FROM UNNEST($1) AS id) x
LEFT JOIN lists AS l ON (l.campaign_id = id)
LEFT JOIN media AS m ON (m.campaign_id = id)
LEFT JOIN views AS v ON (v.campaign_id = id)
LEFT JOIN clicks AS c ON (c.campaign_id = id)
LEFT JOIN bounces AS b ON (b.campaign_id = id)
LEFT JOIN skips AS k ON (k.campaign_id = id)
LEFT JOIN resends AS r ON (r.campaign_id = id)
ORDER BY ARRAY_POSITION($1, id);

-- name: get-campaign-for-preview
-- Fork (template freeze) — with no explicit template override ($2 = 0), preview what
-- recipients actually get — the frozen snapshot once the campaign has run. An explicit
-- $2 is honored live. NOTE the Vue editor ALWAYS passes the campaign's template_id on
-- in-editor preview and test sends (Editor.vue / Campaign.vue), so those show the LIVE
-- template even for a started campaign; only the campaigns-list preview (no templateId)
-- renders the snapshot. Accepted bound, recorded in LISTMONK-RUNBOOK Message fidelity —
-- the send path is what the freeze guarantees.
SELECT campaigns.*, COALESCE(CASE WHEN $2 = 0 THEN campaigns.frozen_template_body END, templates.body, '') AS template_body,
(
	SELECT COALESCE(ARRAY_TO_JSON(ARRAY_AGG(l)), '[]') FROM (
		SELECT COALESCE(campaign_lists.list_id, 0) AS id,
        campaign_lists.list_name AS name
        FROM campaign_lists WHERE campaign_lists.campaign_id = campaigns.id
	) l
) AS lists
FROM campaigns
LEFT JOIN templates ON (templates.id = (CASE WHEN $2=0 THEN campaigns.template_id ELSE $2 END))
WHERE campaigns.id = $1;

-- name: get-campaign-status
SELECT id, status, to_send, sent, started_at, updated_at FROM campaigns WHERE status=$1;

-- name: campaign-has-lists
-- Returns TRUE if the campaign $1 has any of the lists given in $2.
SELECT EXISTS (
    SELECT TRUE FROM campaign_lists WHERE campaign_id = $1 AND list_id = ANY($2::INT[])
);

-- name: next-campaigns
-- Retreives campaigns that are running (or scheduled and the time's up) and need
-- to be processed. It updates the to_send count and max_subscriber_id of the campaign,
-- that is, the total number of subscribers to be processed across all lists of a campaign.
-- Thus, it has a sideaffect.
-- In addition, it finds the max_subscriber_id, the upper limit across all lists of
-- a campaign. This is used to fetch and slice subscribers for the campaign in next-campaign-subscribers.
WITH camps AS (
    -- Get all running campaigns and their template bodies (if the template's deleted, the default template body instead)
    -- Fork (template freeze) — a previously-frozen campaign renders its snapshot; a
    -- first-time claim reads the live template here and the u CTE below snapshots
    -- exactly this value (same statement snapshot), so what is sent = what is frozen.
    SELECT campaigns.*, COALESCE(campaigns.frozen_template_body, templates.body, (SELECT body FROM templates WHERE is_default = true LIMIT 1), '') AS template_body
    FROM campaigns
    LEFT JOIN templates ON (templates.id = campaigns.template_id)
    WHERE (status='running' OR (status='scheduled' AND NOW() >= campaigns.send_at))
    AND NOT(campaigns.id = ANY($1::INT[]))
),
campLists AS (
    -- Get the list_ids and their optin statuses for the campaigns found in the previous step.
    SELECT lists.id AS list_id, campaign_id, optin FROM lists
    INNER JOIN campaign_lists ON (campaign_lists.list_id = lists.id)
    WHERE campaign_lists.campaign_id = ANY(SELECT id FROM camps)
),
campMedia AS (
    -- Get the list_ids and their optin statuses for the campaigns found in the previous step.
    SELECT campaign_id, ARRAY_AGG(campaign_media.media_id)::INT[] AS media_id FROM campaign_media
    WHERE campaign_id = ANY(SELECT id FROM camps) AND media_id IS NOT NULL
    GROUP BY campaign_id
),
-- Fork (hold scope, integrations HOLD-SCOPE-SPEC D1) -- the brand-hold set, computed ONCE per claimed
-- campaign (as jsends is for brand_journey_skips) so aud anti-joins to it; called inside aud with
-- camps.id it would be a correlated SubPlan run once per audience row. MATERIALIZED, because a CTE
-- read once is otherwise inlined and planned as a parameterised inner side probed per audience row.
held AS MATERIALIZED (
    SELECT camps.id AS campaign_id, bh.list_id, bh.subscriber_id
    FROM camps
    CROSS JOIN LATERAL brand_hold_rows(camps.id) bh
    WHERE NOT camps.evergreen
),
-- Fork (smart sending, integrations SMART-SENDING-SPEC D2) -- the audience join, lifted out of counts
-- unchanged: one row per (claimed non-evergreen campaign, subscriber it would send to).
aud AS (
    SELECT DISTINCT camps.id AS campaign_id, sl.subscriber_id
    FROM camps
    JOIN campLists cl ON cl.campaign_id = camps.id
    JOIN subscriber_lists sl ON sl.list_id = cl.list_id
        AND (
            CASE
                WHEN camps.type = 'optin' THEN sl.status = 'unconfirmed' AND cl.optin = 'double'
                WHEN cl.optin = 'double' THEN sl.status = 'confirmed'
                ELSE sl.status != 'unsubscribed'
            END
        )
    JOIN subscribers s ON (s.id = sl.subscriber_id AND s.status != 'blocklisted')
        -- Fork (multi-language campaigns) -- a campaign carrying attribs.lang counts only
        -- subscribers of that language. Absent = everyone. A subscriber with no lang is
        -- English (COALESCE), so the EN campaign reaches the unknowns too. The subscriber
        -- value is normalised (LOWER, primary subtag) so an imported 'FR' or 'fr-CA' counts.
        AND (camps.attribs->>'lang' IS NULL OR COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') = camps.attribs->>'lang')
    -- Fork (evergreen) -- an evergreen campaign is discovered by this query (it is
    -- returned below so the manager pipes it) but never CLAIMED. Its to_send,
    -- max_subscriber_id, status and freeze are not this query's business; its
    -- started_at is stamped by update-campaign-status at the API start instead.
    WHERE NOT camps.evergreen
        -- Fork (hold scope, integrations HOLD-SCOPE-SPEC D1) -- a list row of a subscriber held on
        -- any non-transactional list of that list's brand does not qualify (brand_hold_rows, the
        -- one definition; dark unless app.brand_hold_scope is true). Not a Smart Sending skip -- no
        -- campaign_smart_skips row, simply not in the audience. The set is the held CTE above.
        AND NOT EXISTS (SELECT 1 FROM held bh
            WHERE bh.campaign_id = camps.id AND bh.list_id = sl.list_id AND bh.subscriber_id = sl.subscriber_id)
),
-- Fork (smart sending, D1/D2) -- the skip set is decided HERE, once per claim, and recorded. skips =
-- the audience rows brand_journey_skips also returns for that campaign (the one definition of both
-- halves -- integrations SMART-SENDING-LOOKAHEAD-SPEC D4), above the checkpoint -- a re-claim after
-- a pause must never record a skip for a subscriber already sent (id at or below
-- last_subscriber_id), which would drive to_send below sent. A look-back row carries the journey
-- pair, a look-ahead row the due pair (D5); both are written as they come.
jsends AS (
    SELECT camps.id AS campaign_id, j.subscriber_id, j.journey_campaign_id, j.journey_sent_at,
        j.due_list_id, j.due_at
    FROM camps
    CROSS JOIN LATERAL brand_journey_skips(camps.id) j
    WHERE NOT camps.evergreen
),
-- Fork (60-day opens, integrations SIXTY-DAY-OPENS-SPEC D1/D3) -- the silent set, computed ONCE per
-- claimed broadcast (brand_silent_skips, the one definition; no rows unless attribs.silent_skip is the
-- JSONB true, so a toggle-off campaign scans nothing). MATERIALIZED for the held CTE's reason.
silent AS MATERIALIZED (
    SELECT camps.id AS campaign_id, x.subscriber_id
    FROM camps
    CROSS JOIN LATERAL brand_silent_skips(camps.id, FALSE) x
    WHERE NOT camps.evergreen
),
-- Fork (promo series, integrations PROMO-SERIES-SPEC D3/D5) -- the purchasers, computed ONCE per
-- claimed broadcast (promo_purchasers, the one definition, over promo_campaign_tags -- an empty array,
-- and so no rows and no feed read, unless the campaign is a regular non-evergreen step 2 or 3 with a
-- Code and Purchase tags). MATERIALIZED for the held CTE's reason.
promo AS MATERIALIZED (
    SELECT camps.id AS campaign_id, x.subscriber_id
    FROM camps
    CROSS JOIN LATERAL promo_purchasers(camps.id, promo_campaign_tags(camps.id)) x
    WHERE NOT camps.evergreen
),
-- Fork (audience select, integrations listmonk/AUDIENCE-SELECT-SPEC D2/D3; was the charity audience,
-- CHARITY-AUDIENCE-SPEC D1/D3) -- the claimed broadcasts the ONE gate gives an audience
-- (campaign_audience_key, NULL = the whole list), the members of each (audience_members, the ONE
-- dispatch -- computed only for a campaign with an audience, so a whole-list claim scans nothing), and
-- the claim's audience rows NOT among them (audOut), who are recorded with reason audience below. An
-- unknown stored key -- the dispatch returns nobody, everyone is an audience row (fail closed).
-- MATERIALIZED for the held CTE's reason.
audOn AS MATERIALIZED (
    SELECT g.campaign_id, g.audience_key FROM (
        SELECT camps.id AS campaign_id, campaign_audience_key(camps.id) AS audience_key FROM camps
        WHERE NOT camps.evergreen
    ) g
    WHERE g.audience_key IS NOT NULL
),
audIn AS MATERIALIZED (
    SELECT ao.campaign_id, x.subscriber_id
    FROM audOn ao
    CROSS JOIN LATERAL audience_members(ao.campaign_id, ao.audience_key) x
),
audOut AS MATERIALIZED (
    SELECT a.campaign_id, a.subscriber_id
    FROM aud a
    JOIN audOn ao ON (ao.campaign_id = a.campaign_id)
    WHERE NOT EXISTS (SELECT 1 FROM audIn ai WHERE ai.campaign_id = a.campaign_id AND ai.subscriber_id = a.subscriber_id)
),
-- Audience (D3) -- an audience row FIRST, for every claim audience member outside the campaign's
-- audience; every later branch is written only for members (NOT EXISTS audOut), so an outsider gets
-- exactly one row. Then the Smart Sending rows, unchanged, with their reason (lookahead when the due
-- pair is set, else lookback); then a purchased row ONLY for an audience member with no Smart Sending
-- row in this claim; then a silent row ONLY for one with neither (precedence -- audience, Smart Sending,
-- purchased, silent; neither promo nor the toggle ever changes a Smart Sending row or count). Same
-- checkpoint bound.
skips AS (
    SELECT a.campaign_id, a.subscriber_id, NULL::INT AS journey_campaign_id,
        NULL::TIMESTAMP WITH TIME ZONE AS journey_sent_at, NULL::INT AS due_list_id,
        NULL::TIMESTAMP WITH TIME ZONE AS due_at, 'audience'::TEXT AS reason
    FROM audOut a
    JOIN camps ON (camps.id = a.campaign_id)
    WHERE a.subscriber_id > camps.last_subscriber_id
    UNION ALL
    SELECT a.campaign_id, a.subscriber_id, js.journey_campaign_id, js.journey_sent_at,
        js.due_list_id, js.due_at,
        (CASE WHEN js.due_list_id IS NOT NULL THEN 'lookahead' ELSE 'lookback' END) AS reason
    FROM aud a
    JOIN camps ON (camps.id = a.campaign_id)
    JOIN jsends js ON (js.campaign_id = a.campaign_id AND js.subscriber_id = a.subscriber_id)
    WHERE a.subscriber_id > camps.last_subscriber_id
        AND NOT EXISTS (SELECT 1 FROM audOut co WHERE co.campaign_id = a.campaign_id AND co.subscriber_id = a.subscriber_id)
    UNION ALL
    SELECT a.campaign_id, a.subscriber_id, NULL::INT, NULL::TIMESTAMP WITH TIME ZONE,
        NULL::INT, NULL::TIMESTAMP WITH TIME ZONE, 'purchased'
    FROM aud a
    JOIN camps ON (camps.id = a.campaign_id)
    JOIN promo pr ON (pr.campaign_id = a.campaign_id AND pr.subscriber_id = a.subscriber_id)
    WHERE a.subscriber_id > camps.last_subscriber_id
        AND NOT EXISTS (SELECT 1 FROM audOut co WHERE co.campaign_id = a.campaign_id AND co.subscriber_id = a.subscriber_id)
        AND NOT EXISTS (SELECT 1 FROM jsends js WHERE js.campaign_id = a.campaign_id AND js.subscriber_id = a.subscriber_id)
    UNION ALL
    SELECT a.campaign_id, a.subscriber_id, NULL::INT, NULL::TIMESTAMP WITH TIME ZONE,
        NULL::INT, NULL::TIMESTAMP WITH TIME ZONE, 'silent'
    FROM aud a
    JOIN camps ON (camps.id = a.campaign_id)
    JOIN silent si ON (si.campaign_id = a.campaign_id AND si.subscriber_id = a.subscriber_id)
    WHERE a.subscriber_id > camps.last_subscriber_id
        AND NOT EXISTS (SELECT 1 FROM audOut co WHERE co.campaign_id = a.campaign_id AND co.subscriber_id = a.subscriber_id)
        AND NOT EXISTS (SELECT 1 FROM jsends js WHERE js.campaign_id = a.campaign_id AND js.subscriber_id = a.subscriber_id)
        AND NOT EXISTS (SELECT 1 FROM promo pr WHERE pr.campaign_id = a.campaign_id AND pr.subscriber_id = a.subscriber_id)
),
insSkips AS (
    INSERT INTO campaign_smart_skips (campaign_id, subscriber_id, journey_campaign_id, journey_sent_at, due_list_id, due_at, reason)
    SELECT campaign_id, subscriber_id, journey_campaign_id, journey_sent_at, due_list_id, due_at, reason FROM skips
    ON CONFLICT DO NOTHING
),
-- to_send = the audience minus every skip: this claim's (the skips CTE) and an earlier claim's (the
-- table, a re-claim after a pause). A data-modifying CTE's rows are INVISIBLE to its siblings in the
-- same statement (one snapshot), so counts reads the skips CTE, never the INSERT's effect.
counts AS (
    SELECT a.campaign_id,
        COUNT(*) FILTER (WHERE NOT EXISTS (
            SELECT 1 FROM skips k WHERE k.campaign_id = a.campaign_id AND k.subscriber_id = a.subscriber_id
        ) AND NOT EXISTS (
            SELECT 1 FROM campaign_smart_skips t WHERE t.campaign_id = a.campaign_id AND t.subscriber_id = a.subscriber_id
        )) AS to_send,
        COALESCE(MAX(a.subscriber_id), 0) AS max_subscriber_id
    FROM aud a
    GROUP BY a.campaign_id
),
updateCounts AS (
    WITH uc (campaign_id, sent_count) AS (SELECT * FROM unnest($1::INT[], $2::INT[]))
    UPDATE campaigns
    SET sent = sent + uc.sent_count
    FROM uc WHERE campaigns.id = uc.campaign_id
    RETURNING campaigns.id, campaigns.evergreen, uc.sent_count
),
sendHours AS (
    -- Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D2) -- the tick flush's
    -- delta lands in the current UTC hour, in this same statement. Broadcasts only -- an evergreen's
    -- sends are counted by mark-evergreen-sent, one per delivery, so they never count twice.
    INSERT INTO campaign_send_hours (campaign_id, hour, n)
    SELECT id, DATE_TRUNC('hour', NOW(), 'UTC'), sent_count FROM updateCounts
    WHERE sent_count > 0 AND NOT evergreen
    ON CONFLICT (campaign_id, hour) DO UPDATE SET n = campaign_send_hours.n + EXCLUDED.n
),
u AS (
    -- For each campaign, update the to_send count and set the max_subscriber_id.
    UPDATE campaigns AS ca
    SET to_send = co.to_send,
        status = (CASE WHEN status != 'running' THEN 'running' ELSE status END),
        max_subscriber_id = co.max_subscriber_id,
        started_at=(CASE WHEN ca.started_at IS NULL THEN NOW() ELSE ca.started_at END),
        -- Fork (template freeze) — first claim snapshots the resolved template body
        -- (camps.template_body — the exact value this claim renders). IS NULL guard —
        -- pause/resume must never overwrite the original snapshot.
        frozen_template_body = COALESCE(ca.frozen_template_body, (SELECT camps.template_body FROM camps WHERE camps.id = ca.id))
    FROM (SELECT * FROM counts) co
    WHERE ca.id = co.campaign_id
)
SELECT camps.*, campMedia.media_id FROM camps LEFT JOIN campMedia ON (campMedia.campaign_id = camps.id);

-- name: get-campaign-analytics-unique-counts
-- Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D5) -- buckets are Mountain
-- (America/Denver, DST-aware) wall-clock. The bucket is a NAIVE timestamp carrying Mountain time,
-- which the API serializes without an offset and the page shows verbatim -- never convert it back
-- to timestamptz. The zone is the ONE literal in the intval CTE and must equal the Dashboard
-- statements' (a fork test asserts it).
WITH intval AS (
    -- For intervals < a week, aggregate counts hourly, otherwise daily.
    SELECT CASE WHEN (EXTRACT (EPOCH FROM ($3::TIMESTAMP - $2::TIMESTAMP)) / 86400) >= 7 THEN 'day' ELSE 'hour' END AS iv,
        'America/Denver'::TEXT AS tz
),
uniqIDs AS (
    SELECT DISTINCT ON(subscriber_id, campaign_id) subscriber_id, campaign_id,
        DATE_TRUNC((SELECT iv FROM intval), created_at AT TIME ZONE (SELECT tz FROM intval)) AS "timestamp"
    FROM %s
    WHERE campaign_id=ANY($1) AND created_at >= $2 AND created_at <= $3
    ORDER BY subscriber_id, campaign_id, "timestamp"
)
SELECT COUNT(*) AS "count", campaign_id, "timestamp"
    FROM uniqIDs GROUP BY campaign_id, "timestamp" ORDER BY "timestamp" ASC;

-- name: get-campaign-brand
-- Fork (brand unsubscribe, integrations BRAND-UNSUBSCRIBE-SPEC D11): the campaign's brand, for
-- the public unsubscribe confirmation page -- non-empty means the brand expansion applied and the
-- page renders the generic confirmation rather than naming lists. An unknown campaign UUID, a
-- campaign with no tagged list, or one spanning two brands all yield the empty string, which is
-- the "name the lists, as before" branch.
SELECT COALESCE(campaign_brand($1::UUID), '');

-- name: get-campaign-list-names
-- Names of the lists the unsubscribe-by-campaign for subscriber $2 acts on, for the public
-- unsubscribe pages. That is the campaign's lists intersected with the subscriber's own
-- memberships (any status, so a repeat click still names the list), which is exactly the
-- set unsubscribe-by-campaign updates. A list deleted after the send has a NULL list_id
-- and drops out, as it does there. Private lists are hidden, as on the preferences page.
SELECT campaign_lists.list_name FROM campaign_lists
    JOIN campaigns ON campaigns.id = campaign_lists.campaign_id
    JOIN lists ON lists.id = campaign_lists.list_id
    JOIN subscriber_lists ON subscriber_lists.list_id = campaign_lists.list_id
    JOIN subscribers ON subscribers.id = subscriber_lists.subscriber_id
    WHERE campaigns.uuid = $1 AND subscribers.uuid = $2 AND lists.type != 'private'
    ORDER BY campaign_lists.list_name;

-- name: get-campaign-analytics-counts
-- raw: true
-- Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D5) -- Mountain wall-clock
-- buckets, the unique counts' rule (a naive timestamp, never converted back to timestamptz).
WITH intval AS (
    -- For intervals < a week, aggregate counts hourly, otherwise daily.
    SELECT CASE WHEN (EXTRACT (EPOCH FROM ($3::TIMESTAMP - $2::TIMESTAMP)) / 86400) >= 7 THEN 'day' ELSE 'hour' END AS iv,
        'America/Denver'::TEXT AS tz
)
SELECT campaign_id, COUNT(*) AS "count", DATE_TRUNC((SELECT iv FROM intval), created_at AT TIME ZONE (SELECT tz FROM intval)) AS "timestamp"
    FROM %s
    WHERE campaign_id=ANY($1) AND created_at >= $2 AND created_at <= $3
    GROUP BY campaign_id, "timestamp" ORDER BY "timestamp" ASC;

-- name: get-campaign-bounce-counts
-- Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D5/D6) -- Mountain wall-clock
-- buckets (the analytics counts' rule), and $4 narrows to one bounce type (hard, soft or
-- complaint) for the analytics page's three type charts. An empty $4 counts every type, so the
-- three typed series sum to the untyped one. Raw rows under every privacy setting.
WITH intval AS (
    -- For intervals < a week, aggregate counts hourly, otherwise daily.
    SELECT CASE WHEN (EXTRACT (EPOCH FROM ($3::TIMESTAMP - $2::TIMESTAMP)) / 86400) >= 7 THEN 'day' ELSE 'hour' END AS iv,
        'America/Denver'::TEXT AS tz
)
SELECT campaign_id, COUNT(*) AS "count", DATE_TRUNC((SELECT iv FROM intval), created_at AT TIME ZONE (SELECT tz FROM intval)) AS "timestamp"
    FROM bounces
    WHERE campaign_id=ANY($1) AND created_at >= $2 AND created_at <= $3
        AND ($4::TEXT = '' OR type::TEXT = $4::TEXT)
    GROUP BY campaign_id, "timestamp" ORDER BY "timestamp" ASC;

-- name: get-campaign-send-counts
-- Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D5) -- the selected campaigns'
-- sends per bucket from campaign_send_hours, for the analytics charts' send bars. Same intval rule
-- and Mountain wall-clock buckets as the analytics counts, so a send bar and a metric point land on
-- the same Mountain hour or day. At the DST fall-back the two repeated hours merge into one bucket
-- (accepted, one hour a year).
WITH intval AS (
    -- For intervals < a week, aggregate counts hourly, otherwise daily.
    SELECT CASE WHEN (EXTRACT (EPOCH FROM ($3::TIMESTAMP - $2::TIMESTAMP)) / 86400) >= 7 THEN 'day' ELSE 'hour' END AS iv,
        'America/Denver'::TEXT AS tz
)
SELECT campaign_id, SUM(n) AS "count", DATE_TRUNC((SELECT iv FROM intval), hour AT TIME ZONE (SELECT tz FROM intval)) AS "timestamp"
    FROM campaign_send_hours
    WHERE campaign_id=ANY($1) AND hour >= $2 AND hour <= $3
    GROUP BY campaign_id, "timestamp" ORDER BY "timestamp" ASC;

-- name: get-campaign-country-counts
-- raw: true
-- Fork (location stats, LOCATION-STATS-SPEC D6/D7) -- views and clicks per country for the analytics
-- page. Prepared on boot (cmd/init.go) like the view and click counts, which interpolates the counted
-- expression and the row filter per individual tracking. ON counts distinct
-- (subscriber_id, campaign_id) pairs among rows with a subscriber, so NULL-subscriber rows (deleted
-- subscribers, rows older than individual tracking) are excluded, not collapsed into one. OFF counts raw
-- rows. Unknown country (NULL) is reported as the empty string.
WITH v AS (
    SELECT COALESCE(country, '') AS country, COUNT(%[1]s) AS n
    FROM campaign_views
    WHERE campaign_id=ANY($1) AND created_at >= $2 AND created_at <= $3 %[2]s
    GROUP BY 1
),
c AS (
    SELECT COALESCE(country, '') AS country, COUNT(%[1]s) AS n
    FROM link_clicks
    WHERE campaign_id=ANY($1) AND created_at >= $2 AND created_at <= $3 %[2]s
    GROUP BY 1
)
SELECT TRIM(COALESCE(v.country, c.country)) AS country, COALESCE(v.n, 0) AS views, COALESCE(c.n, 0) AS clicks
    FROM v FULL OUTER JOIN c ON v.country = c.country;

-- name: get-campaign-client-counts
-- raw: true
-- Fork (client stats, CLIENT-STATS-SPEC D5) -- views and clicks per email-client token for the
-- analytics page, in the get-campaign-country-counts shape, prepared on boot (cmd/init.go) with the same
-- counted expression and row filter per individual tracking (ON counts distinct (subscriber_id,
-- campaign_id) pairs among rows with a subscriber, OFF counts raw rows). Unknown client (NULL) is
-- reported as the empty string. The combined column (views + clicks) is the UI's, not a stored fact.
WITH v AS (
    SELECT COALESCE(client, '') AS client, COUNT(%[1]s) AS n
    FROM campaign_views
    WHERE campaign_id=ANY($1) AND created_at >= $2 AND created_at <= $3 %[2]s
    GROUP BY 1
),
c AS (
    SELECT COALESCE(client, '') AS client, COUNT(%[1]s) AS n
    FROM link_clicks
    WHERE campaign_id=ANY($1) AND created_at >= $2 AND created_at <= $3 %[2]s
    GROUP BY 1
)
SELECT COALESCE(v.client, c.client) AS client, COALESCE(v.n, 0) AS views, COALESCE(c.n, 0) AS clicks
    FROM v FULL OUTER JOIN c ON v.client = c.client;

-- name: get-campaign-link-counts
-- raw: true
-- %s = * or DISTINCT subscriber_id (prepared based on based on individual tracking=on/off). Prepared on boot.
SELECT COUNT(%s) AS "count", url
    FROM link_clicks
    LEFT JOIN links ON (link_clicks.link_id = links.id)
    WHERE campaign_id=ANY($1) AND link_clicks.created_at >= $2 AND link_clicks.created_at <= $3
    GROUP BY links.url ORDER BY "count" DESC LIMIT 50;

-- name: get-campaign-shop-link-counts
-- raw: true
-- Fork (shop-link attribution, integrations SHOP-LINK-ATTRIBUTION-SPEC D1-D3) -- clicks on the
-- campaign's shop links (a stored links.url that contains shop_links, the unexpanded expression)
-- bucketed by the clicking subscriber's stored kind for the brand named in the expression (the first
-- token after shop_links, in either grammar the resolver accepts). A known subscriber with no entry
-- (or an entry with no kind) is none, a click with no subscriber is unknown. The counted expression
-- is the link counts' own, prepared on boot (cmd/init.go) with the same linkSel. The substring test
-- is POSITION, never a LIKE pattern, because this text goes through Sprintf on boot.
-- Fork (shop-link rate, integrations SHOP-LINK-RATE-SPEC D3/D5) -- each kind also carries its
-- audience, the SUM of the selected campaigns' send-time snapshot rows for that kind across their
-- brands (campaign_shop_link_audience; a kind absent from an existing snapshot reads 0), NULL on
-- every row when no selected campaign has a snapshot and NULL for unknown always; and snapshots,
-- how many of the selected campaigns have one. A kind with audience but no clicks is a row with
-- count 0. The brand regex below is linkresolve.ShopLinkBrandPattern verbatim (pinned by its test).
-- Fork (shop-link frozen, integrations SHOP-LINK-FROZEN-SPEC D4) -- a click buckets by the kind its
-- subscriber held at send, the campaign_shop_link_recipients row for (the click's campaign, its
-- subscriber, the brand in the link's expression), a primary-key lookup with at most one row per
-- click, so neither linkSel preparation's count changes. With no such row (an evergreen, a campaign
-- sent before the table existed, a failed snapshot, a member who joined after the first claim) it
-- falls back to the kind held today, as before, and a click with no subscriber stays unknown. The
-- lateral exposes only frozen_kind so the counted expression's bare subscriber_id stays unambiguous.
WITH clicks AS (
    SELECT COUNT(%s) AS n,
        (CASE WHEN link_clicks.subscriber_id IS NULL THEN 'unknown'
            ELSE COALESCE(frozen.frozen_kind, NULLIF(subscribers.attribs->'shop_links'->lb.brand->>'kind', ''), 'none')
        END) AS kind
        FROM link_clicks
        JOIN links ON (link_clicks.link_id = links.id)
        CROSS JOIN LATERAL (SELECT SUBSTRING(links.url FROM 'shop_links[."[:space:]]*([A-Za-z0-9_-]+)') AS brand) lb
        LEFT JOIN LATERAL (
            SELECT r.kind AS frozen_kind FROM campaign_shop_link_recipients r
                WHERE r.campaign_id = link_clicks.campaign_id AND r.subscriber_id = link_clicks.subscriber_id
                    AND r.brand = lb.brand
        ) frozen ON TRUE
        LEFT JOIN subscribers ON (subscribers.id = link_clicks.subscriber_id)
        WHERE link_clicks.campaign_id=ANY($1) AND link_clicks.created_at >= $2 AND link_clicks.created_at <= $3
            AND POSITION('shop_links' IN links.url) > 0
        GROUP BY 2
),
aud AS (
    SELECT kind, SUM(audience)::INT AS audience FROM campaign_shop_link_audience
        WHERE campaign_id = ANY($1) GROUP BY kind
),
snaps AS (
    SELECT COUNT(DISTINCT campaign_id)::INT AS n FROM campaign_shop_link_audience WHERE campaign_id = ANY($1)
)
SELECT COALESCE(clicks.n, 0) AS "count", COALESCE(clicks.kind, aud.kind) AS kind,
    (CASE WHEN snaps.n = 0 OR COALESCE(clicks.kind, aud.kind) = 'unknown' THEN NULL
        ELSE COALESCE(aud.audience, 0) END) AS audience,
    snaps.n AS snapshots
    FROM clicks FULL OUTER JOIN aud ON (aud.kind = clicks.kind)
    CROSS JOIN snaps
    ORDER BY "count" DESC, kind;

-- name: get-campaign-gmail-gap
-- Fork (integrations GMAIL-GAP-SPEC D5) -- the Campaign pane's Gmail gap block. Per selected
-- campaign $1, its broadcast recipients at Gmail and at Yahoo/AOL and, of those, the DISTINCT
-- recipients with a view of client gmail-proxy (resp. yahoo) created in [$2, $3], whatever the
-- tracking mode. The recipients are NOT date-bounded. Two callers -- the Campaign pane, with its
-- date range, and the Campaign Matrix's second request over its broadcast ids, with an open-ended
-- range (a broadcast's matrix numbers are everything recorded for it). The recipients are the send
-- predicate of next-campaign-subscribers bounded by last_subscriber_id (lmem, gaud and the
-- checkpoint bound; queries_parse_test pins them). A journey's four counts are NULL. gap_thresholds =
-- campaignThresholds.gmailGap verbatim from the newest ses system_health document THAT CARRIES it
-- (a newer document without the key never nulls it), NULL when no document does. The UI pools
-- the rows and computes the rates and the gap. The openers come from ONE pre-aggregated pass over
-- campaign_views (gviews, one row per campaign and subscriber with a proxy view in the range) --
-- a person counts once whatever the tracking mode.
-- Fork (integrations GMAIL-GAP-BASE-SPEC D1) -- the base is the members the send was addressed to,
-- the send predicate INCLUDING both of the sender's exclusions -- every campaign_smart_skips row of
-- the campaign, whatever its reason, and every brand_hold_rows pair, read per list row exactly as
-- next-campaign-subscribers reads it (a member still qualifying through another list stays in),
-- for a regular campaign only, the function called once per distinct list (gheld).
-- Holds are read as they stand now, not at the send (D2).
-- Fork (integrations GMAIL-GAP-SPEED-SPEC D1) -- the same four counts without the campaigns x members
-- work. Broadcasts sharing their sorted campaign lists, type and language share ONE audience, keyed
-- by the lowest selected id among them (gcamp.key_id, gkl its lists); they differ only by checkpoint,
-- skips and views. gheld calls brand_hold_rows for ONE regular key per distinct list; lmem is the
-- lists' member rows less unsubscribed ones (no opt-in branch accepts one); lmemh folds the holds in
-- by ONE GROUP BY over lmem UNION ALL gheld; gaud is each key's qualifying members. gev is one
-- stream per key ordered by subscriber id (members, one marker per campaign at its checkpoint, its
-- skip rows and its gviews rows) and gwin's two window passes give each row the member's provider
-- flags and the audience count at or under its id; gcnt = marker count less skipped members, plus
-- the proxy viewers who are members. dev/get-campaign-gmail-gap.reference.sql is the previous
-- statement, held equal by TestCampaignGmailGapMatchesReference; dev/gapbench times both.
-- THE SHAPE RULE -- no two large sets (lmem/lmemh, gheld, gaud, gviews, the stream) are ever joined
-- to each other. They meet only through UNION ALL + GROUP BY or a window. A join pairs a large set
-- with a set bounded by the selected campaigns (gcamp, gkl), or a base table by its key
-- (campaign_smart_skips, campaign_views, subscribers). Every large CTE is MATERIALIZED, so the plan
-- does not hang on a row estimate (the live database cannot be EXPLAINed).
WITH gcamp AS MATERIALIZED (
    SELECT x.id, x.type, x.lang, x.last_subscriber_id,
        MIN(x.id) OVER (PARTITION BY x.lists, x.type, x.lang) AS key_id
    FROM (
        SELECT c.id, c.type, c.attribs->>'lang' AS lang, c.last_subscriber_id,
            (SELECT ARRAY_AGG(cl.list_id ORDER BY cl.list_id) FROM campaign_lists cl
                WHERE cl.campaign_id = c.id AND cl.list_id IS NOT NULL) AS lists
        FROM campaigns c WHERE c.id = ANY($1::INT[]) AND NOT c.evergreen
    ) x
),
gkl AS MATERIALIZED (
    SELECT k.id AS key_id, k.type, k.lang, cl.list_id
    FROM gcamp k
    JOIN campaign_lists cl ON (cl.campaign_id = k.id AND cl.list_id IS NOT NULL)
    WHERE k.id = k.key_id
),
-- The brand-hold pairs, read ONCE PER LIST (GMAIL-GAP-BASE-SPEC D1, second attempt). For a regular,
-- non-evergreen campaign the function's rows for a campaign list do not depend on which such
-- campaign asked, so ONE representative regular key per distinct list is enough. The function is
-- dark unless app.brand_hold_scope is the JSONB true.
gheld AS MATERIALIZED (
    SELECT DISTINCT bh.list_id, bh.subscriber_id
    FROM (SELECT MIN(key_id) AS campaign_id FROM gkl WHERE type = 'regular' GROUP BY list_id) r
    CROSS JOIN LATERAL brand_hold_rows(r.campaign_id) bh
),
lmem AS MATERIALIZED (
    SELECT sl.list_id, sl.subscriber_id, sl.status AS sl_status, l.optin,
        s.email ~* '@(gmail|googlemail)\.com$' AS is_gmail,
        s.email ~* '@(yahoo|aol|ymail|rocketmail)\.' AS is_yahoo,
        COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') AS lang2
    FROM (SELECT DISTINCT list_id FROM gkl) g
    JOIN lists l ON (l.id = g.list_id)
    JOIN subscriber_lists sl ON (sl.list_id = g.list_id AND sl.status != 'unsubscribed')
    JOIN subscribers s ON (s.id = sl.subscriber_id AND s.status != 'blocklisted')
),
-- gheld is read here only, as one arm of the UNION ALL -- never the inner side of a join or EXISTS.
-- A held pair with no member row is dropped (HAVING).
lmemh AS MATERIALIZED (
    SELECT u.list_id, u.subscriber_id, BOOL_OR(u.held) AS held,
        MAX(u.sl_status::TEXT) AS sl_status, MAX(u.optin::TEXT) AS optin,
        BOOL_OR(u.is_gmail) AS is_gmail, BOOL_OR(u.is_yahoo) AS is_yahoo, MAX(u.lang2) AS lang2
    FROM (
        SELECT list_id, subscriber_id, FALSE AS held, sl_status, optin, is_gmail, is_yahoo, lang2
            FROM lmem WHERE is_gmail OR is_yahoo
        UNION ALL
        SELECT list_id, subscriber_id, TRUE, NULL, NULL, NULL, NULL, NULL FROM gheld
    ) u
    GROUP BY u.list_id, u.subscriber_id
    HAVING MAX(u.lang2) IS NOT NULL
),
-- The send predicate per key. A held list row does not qualify the member ONLY for a regular key
-- (brand_hold_rows returns nothing for any other type); a NULL type keeps the member.
gaud AS MATERIALIZED (
    SELECT DISTINCT k.key_id, m.subscriber_id, m.is_gmail, m.is_yahoo
    FROM gkl k
    JOIN lmemh m ON (m.list_id = k.list_id)
    WHERE (CASE WHEN k.type = 'optin' THEN m.sl_status = 'unconfirmed' AND m.optin = 'double'
                WHEN m.optin = 'double' THEN m.sl_status = 'confirmed'
                ELSE m.sl_status != 'unsubscribed' END)
        AND (k.lang IS NULL OR m.lang2 = k.lang)
        AND (k.type = 'regular' AND m.held) IS NOT TRUE
),
-- The openers' side, one row per campaign and subscriber with a proxy view in [$2, $3] at or under
-- the checkpoint. A DELIVERY reader -- a member the claim recorded as skipped (any reason, NULL
-- included -- never sent) is no recipient, so the skip test carries no reason filter.
-- The checkpoint and date tests sit INSIDE the aggregates, not in WHERE, so campaign_views is
-- reached by campaign_id only. In WHERE the planner (a generic plan above all, where the dates are
-- unknown) may walk the created_at or subscriber_id index once per campaign. A view above the
-- checkpoint or outside the range leaves g and y false or NULL, which count as no view.
gviews AS MATERIALIZED (
    SELECT cv.campaign_id, cv.subscriber_id, c.key_id,
        BOOL_OR(cv.client = 'gmail-proxy' AND cv.subscriber_id <= c.last_subscriber_id
            AND cv.created_at >= $2 AND cv.created_at <= $3) AS g,
        BOOL_OR(cv.client = 'yahoo' AND cv.subscriber_id <= c.last_subscriber_id
            AND cv.created_at >= $2 AND cv.created_at <= $3) AS y
    FROM gcamp c
    JOIN campaign_views cv ON (cv.campaign_id = c.id)
    WHERE cv.subscriber_id IS NOT NULL
        AND cv.client IN ('gmail-proxy', 'yahoo')
        AND NOT EXISTS (SELECT 1 FROM campaign_smart_skips sk
            WHERE sk.campaign_id = cv.campaign_id AND sk.subscriber_id = cv.subscriber_id)
    GROUP BY 1, 2, 3
),
-- src 0 an audience member, 1 a campaign's marker at its checkpoint, 2 a skip row at or under the
-- checkpoint, 3 a gviews row.
gev AS (
    SELECT key_id, subscriber_id AS sid, 0 AS src, NULL::INT AS campaign_id, is_gmail AS g, is_yahoo AS y FROM gaud
    UNION ALL
    SELECT key_id, last_subscriber_id, 1, id, FALSE, FALSE FROM gcamp
    UNION ALL
    SELECT c.key_id, sk.subscriber_id, 2, c.id, FALSE, FALSE
        FROM gcamp c JOIN campaign_smart_skips sk ON (sk.campaign_id = c.id AND sk.subscriber_id <= c.last_subscriber_id)
    UNION ALL
    SELECT v.key_id, v.subscriber_id, 3, v.campaign_id, v.g, v.y FROM gviews v
),
gwin AS (
    SELECT e.src, e.campaign_id, e.g, e.y,
        COALESCE(BOOL_OR(e.src = 0 AND e.g) OVER m, FALSE) AS mg,
        COALESCE(BOOL_OR(e.src = 0 AND e.y) OVER m, FALSE) AS my,
        SUM((e.src = 0 AND e.g)::INT) OVER p AS pg,
        SUM((e.src = 0 AND e.y)::INT) OVER p AS py
    FROM gev e
    WINDOW m AS (PARTITION BY e.key_id, e.sid),
        p AS (PARTITION BY e.key_id ORDER BY e.sid RANGE BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW)
),
gcnt AS MATERIALIZED (
    SELECT w.campaign_id,
        SUM(CASE WHEN w.src = 1 THEN w.pg WHEN w.src = 2 AND w.mg THEN -1 ELSE 0 END) AS gmail,
        COUNT(*) FILTER (WHERE w.src = 3 AND w.mg AND w.g) AS gmail_proxy,
        SUM(CASE WHEN w.src = 1 THEN w.py WHEN w.src = 2 AND w.my THEN -1 ELSE 0 END) AS yahoo,
        COUNT(*) FILTER (WHERE w.src = 3 AND w.my AND w.y) AS yahoo_proxy
    FROM gwin w
    WHERE w.src > 0
    GROUP BY w.campaign_id
)
SELECT JSON_BUILD_OBJECT(
    'rows', COALESCE((
        SELECT JSON_AGG(JSON_BUILD_OBJECT(
            'campaign_id', k.id,
            'gmail', CASE WHEN NOT k.evergreen THEN COALESCE(gc.gmail, 0) END,
            'gmail_proxy', CASE WHEN NOT k.evergreen THEN COALESCE(gc.gmail_proxy, 0) END,
            'yahoo', CASE WHEN NOT k.evergreen THEN COALESCE(gc.yahoo, 0) END,
            'yahoo_proxy', CASE WHEN NOT k.evergreen THEN COALESCE(gc.yahoo_proxy, 0) END
        ) ORDER BY k.id)
        FROM campaigns k
        LEFT JOIN gcnt gc ON (gc.campaign_id = k.id)
        WHERE k.id = ANY($1::INT[])
    ), '[]'::JSON),
    'gap_thresholds', (SELECT doc->'campaignThresholds'->'gmailGap' FROM system_health
        WHERE kind = 'ses' AND doc->'campaignThresholds' ? 'gmailGap' ORDER BY day DESC LIMIT 1)
) AS data;

-- name: snapshot-campaign-shop-link-audience
-- Fork (shop-link rate, integrations SHOP-LINK-RATE-SPEC D1/D2/D4) -- the audience snapshot taken
-- at claim. Campaign $1's audience under get-campaign-lang-audience's predicate (its lists' opt-in
-- rules, not blocklisted, its attribs.lang), counted once per subscriber per (brand, kind) for each
-- brand in $2 (the brands its body's shop-link expressions name). The kind vocabulary is the click
-- query's, with none for no entry, no kind or an empty kind. Inserted ONLY when the campaign has no
-- snapshot yet, so a pause/resume, a restart or a re-claim never overwrites the original. A kind
-- nobody in the audience holds gets no row (absent reads 0).
-- Fork (shop-link frozen, integrations SHOP-LINK-FROZEN-SPEC D2) -- ONE statement writes both
-- tables. r inserts one campaign_shop_link_recipients row per audience member per brand with the
-- kind held now, under the one NOT EXISTS guard on the summary, and RETURNs what it inserted; the
-- summary is the GROUP BY of exactly those rows, so it equals the recipients by construction. A
-- re-run inserts nothing into either table (an empty r). A concurrent double claim aborts the
-- loser's whole statement on a primary key, leaving the tables consistent (one logged error line).
WITH camp AS (
    SELECT id, type, attribs->>'lang' AS lang FROM campaigns WHERE id = $1::INT
),
campLists AS (
    SELECT lists.id AS list_id, optin FROM lists
    INNER JOIN campaign_lists ON (campaign_lists.list_id = lists.id)
    WHERE campaign_lists.campaign_id = $1::INT
),
aud AS (
    SELECT b.brand,
        COALESCE(NULLIF(s.attribs->'shop_links'->b.brand->>'kind', ''), 'none') AS kind,
        sl.subscriber_id
    FROM camp
    JOIN campLists cl ON TRUE
    JOIN subscriber_lists sl ON sl.list_id = cl.list_id
        AND (
            CASE
                WHEN camp.type = 'optin' THEN sl.status = 'unconfirmed' AND cl.optin = 'double'
                WHEN cl.optin = 'double' THEN sl.status = 'confirmed'
                ELSE sl.status != 'unsubscribed'
            END
        )
    JOIN subscribers s ON (s.id = sl.subscriber_id AND s.status != 'blocklisted')
        AND (camp.lang IS NULL OR COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') = camp.lang)
    CROSS JOIN UNNEST($2::TEXT[]) AS b(brand)
    -- Fork (hold scope, integrations HOLD-SCOPE-SPEC D1) -- the claim's brand-hold rule, so no
    -- recipient row is written for someone the claim never sends to.
    WHERE NOT EXISTS (SELECT 1 FROM brand_hold_rows($1::INT) bh WHERE bh.list_id = sl.list_id AND bh.subscriber_id = sl.subscriber_id)
        -- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D3; CHARITY-AUDIENCE-SPEC D4) -- a
        -- DELIVERY reader, so no recipient row for a member the claim recorded with reason audience
        -- (never sent). Only audience -- Shop Link Rate's existing Smart Sending behaviour is unchanged.
        -- The snapshot runs after the claim's statement has committed, so its rows are visible here.
        AND NOT EXISTS (SELECT 1 FROM campaign_smart_skips k
            WHERE k.campaign_id = $1::INT AND k.subscriber_id = sl.subscriber_id AND k.reason = 'audience')
),
r AS (
    INSERT INTO campaign_shop_link_recipients (campaign_id, subscriber_id, brand, kind)
        SELECT DISTINCT $1::INT, subscriber_id, brand, kind FROM aud
        WHERE NOT EXISTS (SELECT 1 FROM campaign_shop_link_audience WHERE campaign_id = $1::INT)
        RETURNING campaign_id, subscriber_id, brand, kind
)
INSERT INTO campaign_shop_link_audience (campaign_id, brand, kind, audience)
    SELECT campaign_id, brand, kind, COUNT(*)::INT FROM r GROUP BY 1, 2, 3;

-- name: export-campaign-views
SELECT campaign_views.campaign_id,
       COALESCE(campaigns.uuid::TEXT, '') AS campaign_uuid,
       COALESCE(campaigns.name, '') AS campaign_name,
       COALESCE(campaign_views.subscriber_id, 0) AS subscriber_id,
       COALESCE(subscribers.uuid::TEXT, '') AS subscriber_uuid,
       COALESCE(subscribers.email, '') AS email,
       COALESCE(subscribers.name, '') AS subscriber_name,
       campaign_views.created_at
    FROM campaign_views
    LEFT JOIN campaigns ON (campaigns.id = campaign_views.campaign_id)
    LEFT JOIN subscribers ON (subscribers.id = campaign_views.subscriber_id)
    WHERE campaign_views.created_at >= $1
    ORDER BY campaign_views.id ASC LIMIT $2 OFFSET $3;

-- name: export-campaign-link-clicks
SELECT link_clicks.campaign_id,
       COALESCE(campaigns.uuid::TEXT, '') AS campaign_uuid,
       COALESCE(campaigns.name, '') AS campaign_name,
       COALESCE(link_clicks.subscriber_id, 0) AS subscriber_id,
       COALESCE(subscribers.uuid::TEXT, '') AS subscriber_uuid,
       COALESCE(subscribers.email, '') AS email,
       COALESCE(subscribers.name, '') AS subscriber_name,
       links.url, link_clicks.created_at
    FROM link_clicks
    LEFT JOIN campaigns ON (campaigns.id = link_clicks.campaign_id)
    LEFT JOIN links ON (links.id = link_clicks.link_id)
    LEFT JOIN subscribers ON (subscribers.id = link_clicks.subscriber_id)
    WHERE link_clicks.created_at >= $1
    ORDER BY link_clicks.id ASC LIMIT $2 OFFSET $3;

-- name: export-campaign-clicks-keyset
-- Fork (campaign conversions, integrations CAMPAIGN-CONVERSIONS-SPEC D7) -- the click export the
-- CampaignConversions Lambda reads, export-campaign-link-clicks' shape cut to what Matched needs, with
-- keyset pagination on link_clicks.id (after $1) instead of OFFSET. Only rows with a subscriber AND a
-- campaign. Raw rows, no computation. Subscriber data, so its route is gated on subscribers get_all,
-- never on analytics.
SELECT link_clicks.id, link_clicks.campaign_id, subscribers.email, link_clicks.created_at
    FROM link_clicks
    JOIN subscribers ON (subscribers.id = link_clicks.subscriber_id)
    WHERE link_clicks.id > $1 AND link_clicks.created_at >= $2
        AND link_clicks.campaign_id IS NOT NULL
    ORDER BY link_clicks.id ASC LIMIT $3;

-- name: delete-campaign-conversions
-- Fork (campaign conversions, D7) -- the first half of the one-measure replace (same transaction as
-- insert-campaign-conversions). The other measure is untouched.
DELETE FROM campaign_conversions WHERE measure = $1;

-- name: insert-campaign-conversions
-- Fork (campaign conversions, D7) -- the second half, every row of one measure from a validated JSON
-- array. The primary key (measure, order_id) refuses an order twice.
INSERT INTO campaign_conversions (measure, order_id, campaign_id, brand, purchased_at, sales_usd)
    SELECT $1, r->>'order_id', (r->>'campaign_id')::INT, r->>'brand', (r->>'purchased_at')::TIMESTAMPTZ,
        (r->>'sales_usd')::NUMERIC(12, 2)
    FROM JSONB_ARRAY_ELEMENTS($2::JSONB) AS r;

-- name: delete-journey-due
-- Fork (smart sending look-ahead, integrations SMART-SENDING-LOOKAHEAD-SPEC D6) -- the first half of
-- the forecast replace (same transaction as insert-journey-due). It removes the rows of this
-- (source, expected_at) and every row older than the retention, and leaves the other source and
-- the other times.
DELETE FROM journey_due
    WHERE (source = $1 AND expected_at = $2) OR expected_at < NOW() - INTERVAL '7 days';

-- name: insert-journey-due
-- Fork (smart sending look-ahead, D6) -- the second half, the validated (list, subscriber) pairs of
-- one feed. A repeated pair in one body is absorbed by the primary key (a retried PUT converges).
INSERT INTO journey_due (source, list_id, subscriber_id, expected_at)
    SELECT $1, u.list_id, u.subscriber_id, $2
    FROM UNNEST($3::INT[], $4::INT[]) AS u(list_id, subscriber_id)
    ON CONFLICT DO NOTHING;

-- name: get-journey-due-feeds
-- Fork (smart sending look-ahead, D6/D7) -- the dark proof and the feed-freshness read. lookahead is
-- the switch as brand_journey_due_24h reads it (true only for the JSONB true; an absent row is
-- false); feeds are the retained (source, expected_at) groups with their row counts. No subscriber
-- ids. Fork (hold scope, integrations HOLD-SCOPE-SPEC D2) -- brand_hold is the brand-wide hold switch
-- as brand_hold_rows reads it (true only for the JSONB true).
SELECT JSON_BUILD_OBJECT(
    'lookahead', COALESCE((SELECT st.value = 'true'::JSONB FROM settings st WHERE st.key = 'app.smart_sending_lookahead'), FALSE),
    'brand_hold', COALESCE((SELECT st.value = 'true'::JSONB FROM settings st WHERE st.key = 'app.brand_hold_scope'), FALSE),
    'feeds', COALESCE((
        SELECT JSON_AGG(JSON_BUILD_OBJECT('source', f.source, 'expected_at', f.expected_at,
            'rows', f.n, 'created_at', f.created_at) ORDER BY f.expected_at, f.source)
        FROM (
            SELECT source, expected_at, COUNT(*) AS n, MAX(created_at) AS created_at
            FROM journey_due GROUP BY source, expected_at
        ) f
    ), '[]'::JSON)
);

-- name: get-existing-campaign-ids
SELECT id FROM campaigns WHERE id = ANY($1::INT[]);

-- name: get-campaign-conversion-orders
-- Fork (campaign conversions, 2026-10-29 drill-down) -- the stored orders behind the Conversions card,
-- one row per (order, campaign) for the requested campaigns with purchased_at in [$2, $3], the
-- measures that credit it (tracked, matched), its brand-only sales, and the campaign's name, start
-- and evergreen flag (the page derives the day after send). Newest first, capped at 5000 rows.
-- Stored rows only, no rule; no subscriber data is stored, so none is returned.
SELECT COALESCE(JSON_AGG(r), '[]') FROM (
    SELECT cc.order_id, cc.campaign_id, c.name AS campaign_name, c.started_at, c.evergreen,
        MIN(cc.purchased_at) AS purchased_at,
        BOOL_OR(cc.measure = 'tracked') AS tracked,
        BOOL_OR(cc.measure = 'matched') AS matched,
        MAX(cc.sales_usd) AS sales_usd
    FROM campaign_conversions cc
    JOIN campaigns c ON (c.id = cc.campaign_id)
    WHERE cc.campaign_id = ANY($1::INT[]) AND cc.purchased_at >= $2::TIMESTAMPTZ AND cc.purchased_at <= $3::TIMESTAMPTZ
    GROUP BY cc.order_id, cc.campaign_id, c.name, c.started_at, c.evergreen
    ORDER BY MIN(cc.purchased_at) DESC, cc.order_id
    LIMIT 5000
) r;

-- name: get-campaign-conversions-meta
-- Fork (integrations SYNC-ALL-SPEC D3) -- the latest conversions doc's meta ONLY (asOf, the two
-- floors, trackedStale), the same projection get-campaign-conversions carries, for the navbar sync
-- indicator. An empty object when no doc is stored. No per-campaign or per-person field.
SELECT COALESCE((
    SELECT JSON_BUILD_OBJECT('as_of', doc->'asOf', 'tracked_floor', doc->'trackedFloor',
        'matched_floor', doc->'matchedFloor', 'tracked_stale', doc->'trackedStale')
    FROM system_health WHERE kind = 'conversions' ORDER BY day DESC LIMIT 1
), '{}'::JSON);

-- name: get-campaign-conversions
-- Fork (campaign conversions, integrations CAMPAIGN-CONVERSIONS-SPEC D7/D8) -- per requested campaign,
-- the Tracked and Matched orders and sales with purchased_at in [$2, $3], NULL for a measure the latest
-- conversions doc does not cover (its trackedCampaigns / matchedCampaigns arrays) -- a missing campaign
-- is not zero. With no doc every measure is NULL. Also the doc's asOf, the two floors and trackedStale,
-- projected verbatim. Sums only, no rule.
WITH doc AS (
    SELECT doc FROM system_health WHERE kind = 'conversions' ORDER BY day DESC LIMIT 1
),
cov AS (
    SELECT
        CASE WHEN JSONB_TYPEOF(doc->'trackedCampaigns') = 'array' THEN doc->'trackedCampaigns' ELSE '[]'::JSONB END AS tracked,
        CASE WHEN JSONB_TYPEOF(doc->'matchedCampaigns') = 'array' THEN doc->'matchedCampaigns' ELSE '[]'::JSONB END AS matched
    FROM doc
),
ids AS (
    SELECT DISTINCT UNNEST($1::INT[]) AS id
),
agg AS (
    SELECT campaign_id, measure, COUNT(*) AS orders, COALESCE(SUM(sales_usd), 0) AS sales
    FROM campaign_conversions
    WHERE campaign_id = ANY($1::INT[]) AND purchased_at >= $2::TIMESTAMPTZ AND purchased_at <= $3::TIMESTAMPTZ
    GROUP BY 1, 2
)
SELECT JSON_BUILD_OBJECT(
    'as_of', (SELECT doc->'asOf' FROM doc),
    'tracked_floor', (SELECT doc->'trackedFloor' FROM doc),
    'matched_floor', (SELECT doc->'matchedFloor' FROM doc),
    'tracked_stale', (SELECT doc->'trackedStale' FROM doc),
    'campaigns', COALESCE((
        SELECT JSON_AGG(JSON_BUILD_OBJECT(
            'campaign_id', i.id,
            'tracked', CASE WHEN EXISTS (SELECT 1 FROM cov WHERE cov.tracked @> TO_JSONB(i.id))
                THEN JSON_BUILD_OBJECT('orders', COALESCE(t.orders, 0), 'sales_usd', COALESCE(t.sales, 0)) END,
            'matched', CASE WHEN EXISTS (SELECT 1 FROM cov WHERE cov.matched @> TO_JSONB(i.id))
                THEN JSON_BUILD_OBJECT('orders', COALESCE(m.orders, 0), 'sales_usd', COALESCE(m.sales, 0)) END
        ) ORDER BY i.id)
        FROM ids i
        LEFT JOIN agg t ON (t.campaign_id = i.id AND t.measure = 'tracked')
        LEFT JOIN agg m ON (m.campaign_id = i.id AND m.measure = 'matched')
    ), '[]'::JSON)
) AS data;

-- name: get-campaign-matrix
-- raw: true
-- Fork (campaign matrix, integrations listmonk/CAMPAIGN-MATRIX-SPEC D4-D10). The Campaign Matrix
-- pane of Campaigns > Analytics -- one row per campaign in scope with activity in the window, live.
-- Prepared on boot (cmd/init.go) with the Brand Matrix's tracking-mode constant as the first
-- interpolated value and the campaign-mode grouping expressions (CAMPAIGN-MODE-SPEC D2) as the
-- second to fourth -- so this text holds no bare percent sign (the house rule for raw statements).
--   $1 all campaigns, else $2 the permitted list ids; $3 started campaigns only (analytics-only
--      users); $4 the global brand's list ids (empty = no scope), ANDed with the permission scope.
--      Exactly query-analytics-campaigns' scoping predicate (D10) -- keep the two identical.
--   $5 evergreen (NULL = every kind; the Campaigns page's kind pill, D4); $6 compute GP (the caller
--      holds the brands get permission, D7; otherwise the GP fields are NULL). No comment line here
--      may carry a colon (goyesql would read it as a tag).
--   $7 (integrations BRAND-ROLES-SPEC D3, S4) the get or manage list ids; unless $1, a campaign none
--      of whose lists is in $7 is in only once started -- query-analytics-campaigns' $9, identical.
--   window = the America/Denver calendar days from 60 days back through TODAY, [t0, t1) with t1 the
--     next Mountain midnight (integrations HOURLY-HEALTH-SPEC D1 -- a broadcast started today is a
--     row; the Brand Matrix still ends yesterday). The zone is the ONE literal in the zone CTE below
--     and MUST equal get-dashboard-brand-matrix's.
--   a broadcast (NOT evergreen) is in when started_at is in [t0, t1) and sent > 0; its numbers are
--     everything recorded for it before t1 (lo = -infinity). Its Sent is campaigns.sent.
--   a journey (evergreen) is in when a campaign_send_hours row has its hour in [t0, t1); its Sent is
--     those rows' sum and its events are those in [t0, t1) (lo = t0).
--   views / clicks follow the tracking mode -- TRUE = each (campaign, subscriber) once, counted when
--     the pair's FIRST view/click of the campaign is at or after lo (the Brand Matrix's rule, so a
--     journey never recounts a person), NULL subscribers never; FALSE = raw rows in [lo, t1).
--     (Fork, matrix polish, integrations MATRIX-POLISH-SPEC D4 -- Views is one column; the per-token
--     view_clients and client_floor are gone.)
--   shop_founder / shop_self / shop_creator / shop_corp (MATRIX-POLISH-SPEC D5) = the shop-link clicks
--     bucketed by the clicker's kind, get-campaign-shop-link-counts' rule (a links.url containing
--     shop_links, the brand the first token after it, the frozen send-time kind from
--     campaign_shop_link_recipients falling back to the kind held now; corp = kind corporate)
--     counted by the clicks rule above (TRUE = the counted click pairs, each subscriber once per
--     kind; FALSE = raw rows in [lo, t1)). NULL in all four when the stored body holds no shop_links
--     expression (links has no campaign column, so the body decides); 0 for an unclicked one.
--   hard_bounces / soft_bounces / complaints = raw bounces rows of that type in [lo, t1).
--   unsub_total / unsub_footer / unsub_one_click / unsub_preferences / unsub_inferred (integrations
--     MATRIX-EXPORT-UNSUB-SPEC D6, D18) = campaign_unsubscribes rows in [lo, t1), all and per route (0
--     when none; inferred = pre-record unsubscribes attributed after the fact, created_at = the
--     unsubscribe's time).
--   skipped (integrations SMART-SENDING-SPEC D5) = a broadcast's campaign_smart_skips rows (the
--     recipients its claim withheld), NULL for a journey; smart_off = a broadcast switched off
--     (attribs smart_sending is the JSONB false -- the Matrix shows off). skipped_lookback /
--     skipped_lookahead / skipped_silent (integrations SIXTY-DAY-OPENS-SPEC D5) = those rows by
--     reason, a NULL reason read as lookahead when due_list_id is set, else lookback; they sum to
--     skipped, NULL for a journey. skipped_purchased (integrations PROMO-SERIES-SPEC D5) = the rows
--     of reason purchased (a NULL reason is never purchased); the four sum to skipped.
--   promo_code / promo_step (integrations PROMO-SERIES-SPEC D7) = the stored Code when a string and
--     the stored Step when the JSONB 1, 2 or 3, else NULL (no cast, so no stored value can raise).
--   tracked / matched = campaign_conversions in [lo, t1) as orders and sales, NULL when the latest
--     conversions doc does not cover the campaign (get-campaign-conversions' coverage rule).
--   the GMAIL GAP group's counts are NOT here (integrations GMAIL-GAP-SPEC) -- the Matrix fills them
--     in afterwards with a second request, get-campaign-gmail-gap over its broadcast ids.
--   brand = the ONE brand of the campaign's ACTIVE lists (list_brand_tag, unattributed excluded --
--     the Brand Matrix's lst rule); NULL with zero or several.
--   tags (integrations CAMPAIGN-TAG-FILTER-SPEC D7) = the stored tags ([] for none). There is no tag
--     parameter -- the pane filters its rows by the selected tag, as it does the language.
--   gp_rate / gp_thresholds (broadcasts with a brand, $6 only) = the GP point of the broadcast's
--     Mountain send day from brand_health rows of that brand with day in [sendDay, sendDay + 14] --
--     the newest row whose series holds the day with ANY Gmail rate (Brands.vue's spamSeries rule),
--     its spamRate when a number (else NULL) and that row's spamRate.detail.thresholds verbatim.
WITH zone AS (
    SELECT 'America/Denver'::TEXT AS tz
),
win AS (
    SELECT tz, (NOW() AT TIME ZONE tz)::DATE - 60 AS d0, (NOW() AT TIME ZONE tz)::DATE AS d1 FROM zone
),
bounds AS (
    SELECT tz, d0, d1, (d0::TIMESTAMP AT TIME ZONE tz) AS t0, ((d1 + 1)::TIMESTAMP AT TIME ZONE tz) AS t1 FROM win
),
scoped AS (
    SELECT c.id, c.name, c.status, c.evergreen, c.started_at, c.sent,
        POSITION('shop_links' IN c.body) > 0 AS has_shop,
        (NOT c.evergreen AND (c.attribs->'smart_sending') IS NOT DISTINCT FROM 'false'::JSONB) AS smart_off
    FROM campaigns c
    WHERE (
        $1::BOOLEAN OR EXISTS (
            SELECT 1 FROM campaign_lists cl WHERE cl.campaign_id = c.id AND cl.list_id = ANY($2::INT[])
        )
    )
        AND (NOT $3::BOOLEAN OR c.started_at IS NOT NULL)
        AND (
            $1::BOOLEAN OR c.started_at IS NOT NULL OR EXISTS (
                SELECT 1 FROM campaign_lists cl WHERE cl.campaign_id = c.id AND cl.list_id = ANY($7::INT[])
            )
        )
        AND (
            CARDINALITY($4::INT[]) = 0 OR EXISTS (
                SELECT 1 FROM campaign_lists cl WHERE cl.campaign_id = c.id AND cl.list_id = ANY($4::INT[])
            )
        )
        AND ($5::BOOLEAN IS NULL OR c.evergreen = $5::BOOLEAN)
),
jsent AS (
    SELECT h.campaign_id, SUM(h.n)::BIGINT AS sent, MAX(h.hour) AS last_hour FROM campaign_send_hours h
    WHERE h.campaign_id IN (SELECT id FROM scoped WHERE evergreen)
        AND h.hour >= (SELECT t0 FROM bounds) AND h.hour < (SELECT t1 FROM bounds)
    GROUP BY h.campaign_id
),
camps AS (
    SELECT s.id, s.name, s.status, s.evergreen, s.started_at, s.has_shop, s.smart_off,
        CASE WHEN s.evergreen THEN j.sent ELSE s.sent::BIGINT END AS sent,
        j.last_hour,
        (s.started_at AT TIME ZONE (SELECT tz FROM bounds))::DATE AS send_day,
        CASE WHEN s.evergreen THEN (SELECT t0 FROM bounds) ELSE '-infinity'::TIMESTAMPTZ END AS lo
    FROM scoped s
    LEFT JOIN jsent j ON (j.campaign_id = s.id)
    WHERE (s.evergreen AND j.campaign_id IS NOT NULL)
        OR (NOT s.evergreen AND s.sent > 0
            AND s.started_at >= (SELECT t0 FROM bounds) AND s.started_at < (SELECT t1 FROM bounds))
),
vrows AS (
    SELECT cv.campaign_id, cv.subscriber_id FROM campaign_views cv
    JOIN camps k ON (k.id = cv.campaign_id)
    WHERE cv.created_at >= k.lo AND cv.created_at < (SELECT t1 FROM bounds)
),
vpairs AS (
    SELECT DISTINCT v.campaign_id, v.subscriber_id FROM vrows v
    JOIN camps k ON (k.id = v.campaign_id)
    WHERE %[1]s AND v.subscriber_id IS NOT NULL
        AND (NOT k.evergreen OR NOT EXISTS (
            SELECT 1 FROM campaign_views p
            WHERE p.campaign_id = v.campaign_id AND p.subscriber_id = v.subscriber_id AND p.created_at < k.lo
        ))
),
views AS (
    SELECT campaign_id, COUNT(*) AS n FROM vpairs GROUP BY campaign_id
    UNION ALL
    SELECT campaign_id, COUNT(*) AS n FROM vrows WHERE NOT %[1]s GROUP BY campaign_id
),
crows AS (
    SELECT lc.campaign_id, lc.subscriber_id FROM link_clicks lc
    JOIN camps k ON (k.id = lc.campaign_id)
    WHERE lc.created_at >= k.lo AND lc.created_at < (SELECT t1 FROM bounds)
),
cpairs AS (
    SELECT DISTINCT c.campaign_id, c.subscriber_id FROM crows c
    JOIN camps k ON (k.id = c.campaign_id)
    WHERE %[1]s AND c.subscriber_id IS NOT NULL
        AND (NOT k.evergreen OR NOT EXISTS (
            SELECT 1 FROM link_clicks p
            WHERE p.campaign_id = c.campaign_id AND p.subscriber_id = c.subscriber_id AND p.created_at < k.lo
        ))
),
clicks AS (
    SELECT campaign_id, COUNT(*) AS n FROM cpairs GROUP BY campaign_id
    UNION ALL
    SELECT campaign_id, COUNT(*) AS n FROM crows WHERE NOT %[1]s GROUP BY campaign_id
),
slrows AS (
    SELECT lc.campaign_id, lc.subscriber_id,
        (CASE WHEN lc.subscriber_id IS NULL THEN 'unknown'
            ELSE COALESCE(frozen.frozen_kind, NULLIF(s.attribs->'shop_links'->lb.brand->>'kind', ''), 'none')
        END) AS kind
    FROM link_clicks lc
    JOIN camps k ON (k.id = lc.campaign_id AND k.has_shop)
    JOIN links ON (links.id = lc.link_id)
    CROSS JOIN LATERAL (SELECT SUBSTRING(links.url FROM 'shop_links[."[:space:]]*([A-Za-z0-9_-]+)') AS brand) lb
    LEFT JOIN LATERAL (
        SELECT r.kind AS frozen_kind FROM campaign_shop_link_recipients r
            WHERE r.campaign_id = lc.campaign_id AND r.subscriber_id = lc.subscriber_id AND r.brand = lb.brand
    ) frozen ON TRUE
    LEFT JOIN subscribers s ON (s.id = lc.subscriber_id)
    WHERE lc.created_at >= k.lo AND lc.created_at < (SELECT t1 FROM bounds)
        AND POSITION('shop_links' IN links.url) > 0
),
slk AS (
    SELECT r.campaign_id, r.kind, COUNT(DISTINCT r.subscriber_id) AS n FROM slrows r
    JOIN cpairs p ON (p.campaign_id = r.campaign_id AND p.subscriber_id = r.subscriber_id)
    GROUP BY r.campaign_id, r.kind
    UNION ALL
    SELECT campaign_id, kind, COUNT(*) AS n FROM slrows WHERE NOT %[1]s GROUP BY campaign_id, kind
),
shop AS (
    SELECT campaign_id,
        COALESCE(SUM(n) FILTER (WHERE kind = 'founder'), 0) AS founder,
        COALESCE(SUM(n) FILTER (WHERE kind = 'self'), 0) AS self,
        COALESCE(SUM(n) FILTER (WHERE kind = 'creator'), 0) AS creator,
        COALESCE(SUM(n) FILTER (WHERE kind = 'corporate'), 0) AS corp
    FROM slk GROUP BY campaign_id
),
bnc AS (
    SELECT b.campaign_id,
        COUNT(*) FILTER (WHERE b.type = 'hard') AS hard,
        COUNT(*) FILTER (WHERE b.type = 'soft') AS soft,
        COUNT(*) FILTER (WHERE b.type = 'complaint') AS complaint
    FROM bounces b
    JOIN camps k ON (k.id = b.campaign_id)
    WHERE b.created_at >= k.lo AND b.created_at < (SELECT t1 FROM bounds)
    GROUP BY b.campaign_id
),
-- Fork (campaign unsubscribes, integrations MATRIX-EXPORT-UNSUB-SPEC D6) -- the UNSUBSCRIBED group,
-- on the bnc pattern -- campaign_unsubscribes rows in [lo, t1), in all and per route (one row per
-- person per campaign, the first route).
unsub AS (
    SELECT u.campaign_id, COUNT(*) AS total,
        COUNT(*) FILTER (WHERE u.route = 'footer') AS footer,
        COUNT(*) FILTER (WHERE u.route = 'one_click') AS one_click,
        COUNT(*) FILTER (WHERE u.route = 'preferences') AS preferences,
        COUNT(*) FILTER (WHERE u.route = 'inferred') AS inferred
    FROM campaign_unsubscribes u
    JOIN camps k ON (k.id = u.campaign_id)
    WHERE u.created_at >= k.lo AND u.created_at < (SELECT t1 FROM bounds)
    GROUP BY u.campaign_id
),
skp AS (
    SELECT sk.campaign_id, COUNT(*) AS n,
        COUNT(*) FILTER (WHERE COALESCE(sk.reason, CASE WHEN sk.due_list_id IS NOT NULL THEN 'lookahead' ELSE 'lookback' END) = 'lookback') AS lookback,
        COUNT(*) FILTER (WHERE COALESCE(sk.reason, CASE WHEN sk.due_list_id IS NOT NULL THEN 'lookahead' ELSE 'lookback' END) = 'lookahead') AS lookahead,
        COUNT(*) FILTER (WHERE COALESCE(sk.reason, CASE WHEN sk.due_list_id IS NOT NULL THEN 'lookahead' ELSE 'lookback' END) = 'silent') AS silent,
        COUNT(*) FILTER (WHERE sk.reason = 'purchased') AS purchased
    FROM campaign_smart_skips sk
    WHERE sk.campaign_id IN (SELECT id FROM camps WHERE NOT evergreen)
        -- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D3; CHARITY-AUDIENCE-SPEC D4) -- a
        -- DISPLAY reader. An audience row is never a recipient and not a skip.
        AND sk.reason IS DISTINCT FROM 'audience'
    GROUP BY sk.campaign_id
),
convdoc AS (
    SELECT doc FROM system_health WHERE kind = 'conversions' ORDER BY day DESC LIMIT 1
),
cov AS (
    SELECT
        CASE WHEN JSONB_TYPEOF(doc->'trackedCampaigns') = 'array' THEN doc->'trackedCampaigns' ELSE '[]'::JSONB END AS tracked,
        CASE WHEN JSONB_TYPEOF(doc->'matchedCampaigns') = 'array' THEN doc->'matchedCampaigns' ELSE '[]'::JSONB END AS matched
    FROM convdoc
),
conv AS (
    SELECT cc.campaign_id, cc.measure, COUNT(*) AS orders, COALESCE(SUM(cc.sales_usd), 0) AS sales
    FROM campaign_conversions cc
    JOIN camps k ON (k.id = cc.campaign_id)
    WHERE cc.purchased_at >= k.lo AND cc.purchased_at < (SELECT t1 FROM bounds)
    GROUP BY cc.campaign_id, cc.measure
),
-- Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D2/D7) -- the brand is core.GroupBrandSQL,
-- interpolated at boot as the second argument, so the displayed brand and the grouping brand are
-- one expression. gkey holds the set_key / series_key columns (the third and fourth arguments,
-- core.SetKeySQL / core.SeriesKeySQL over the code key and the name key of the campaign).
cbrand AS (
    SELECT k.id AS campaign_id, %[2]s AS brand FROM camps k
),
gkey AS (
    SELECT cb.campaign_id, %[3]s AS set_key, %[4]s AS series_key
    FROM cbrand cb JOIN campaigns cp ON (cp.id = cb.campaign_id)
),
gp AS (
    SELECT k.id AS campaign_id, pt.rate, pt.thresholds FROM camps k
    JOIN cbrand cb ON (cb.campaign_id = k.id AND cb.brand IS NOT NULL)
    CROSS JOIN LATERAL (
        SELECT CASE WHEN JSONB_TYPEOF(x->'spamRate') = 'number' THEN x->'spamRate' END AS rate,
            bh.doc->'inputs'->'spamRate'->'detail'->'thresholds' AS thresholds
        FROM brand_health bh
        CROSS JOIN LATERAL JSONB_ARRAY_ELEMENTS(
            CASE WHEN JSONB_TYPEOF(bh.doc->'inputs'->'spamRate'->'detail'->'series') = 'array'
                THEN bh.doc->'inputs'->'spamRate'->'detail'->'series' ELSE '[]'::JSONB END) x
        WHERE bh.brand = cb.brand AND bh.day BETWEEN k.send_day AND k.send_day + 14
            AND x->>'day' = TO_CHAR(k.send_day, 'YYYY-MM-DD')
            AND (JSONB_TYPEOF(x->'spamRate') = 'number' OR JSONB_TYPEOF(x->'spf') = 'number'
                OR JSONB_TYPEOF(x->'dkim') = 'number' OR JSONB_TYPEOF(x->'dmarc') = 'number'
                OR JSONB_TYPEOF(x->'deliveryErrorRate') = 'number' OR JSONB_TYPEOF(x->'tlsOut') = 'number')
        ORDER BY bh.day DESC
        LIMIT 1
    ) pt
    WHERE $6::BOOLEAN AND NOT k.evergreen
)
SELECT JSON_BUILD_OBJECT(
    'window', (SELECT JSON_BUILD_OBJECT('from', TO_CHAR(d0, 'YYYY-MM-DD'), 'to', TO_CHAR(d1, 'YYYY-MM-DD')) FROM bounds),
    'gp', $6::BOOLEAN,
    'conversions', (SELECT JSON_BUILD_OBJECT('as_of', doc->'asOf', 'tracked_floor', doc->'trackedFloor',
        'matched_floor', doc->'matchedFloor', 'tracked_stale', doc->'trackedStale') FROM convdoc),
    'rows', COALESCE((
        SELECT JSON_AGG(JSON_BUILD_OBJECT(
            'id', k.id,
            'name', k.name,
            -- Fork (naming standard, NAMING-STANDARD-SPEC D1/D10) -- the language chip and the
            -- former-name hover of the title cell.
            'lang', (SELECT NULLIF(cp.attribs->>'lang', '') FROM campaigns cp WHERE cp.id = k.id),
            'former_name', (SELECT f.name FROM former_names f WHERE f.kind = 'campaign' AND f.id = k.id),
            'tags', (SELECT COALESCE(cp.tags, '{}') FROM campaigns cp WHERE cp.id = k.id),
            'status', k.status,
            'evergreen', k.evergreen,
            'started_at', k.started_at,
            'send_day', CASE WHEN NOT k.evergreen THEN TO_CHAR(k.send_day, 'YYYY-MM-DD') END,
            'last_sent', CASE WHEN k.evergreen THEN TO_CHAR((k.last_hour AT TIME ZONE (SELECT tz FROM bounds))::DATE, 'YYYY-MM-DD') END,
            'brand', cb.brand,
            'sent', k.sent,
            'skipped', CASE WHEN NOT k.evergreen THEN COALESCE(sk.n, 0) END,
            'skipped_lookback', CASE WHEN NOT k.evergreen THEN COALESCE(sk.lookback, 0) END,
            'skipped_lookahead', CASE WHEN NOT k.evergreen THEN COALESCE(sk.lookahead, 0) END,
            'skipped_silent', CASE WHEN NOT k.evergreen THEN COALESCE(sk.silent, 0) END,
            'skipped_purchased', CASE WHEN NOT k.evergreen THEN COALESCE(sk.purchased, 0) END,
            'promo_code', (SELECT CASE WHEN JSONB_TYPEOF(cp.attribs->'promo_code') = 'string' THEN cp.attribs->>'promo_code' END
                FROM campaigns cp WHERE cp.id = k.id),
            'promo_step', (SELECT CASE WHEN cp.attribs->'promo_step' = '1'::JSONB THEN 1
                    WHEN cp.attribs->'promo_step' = '2'::JSONB THEN 2
                    WHEN cp.attribs->'promo_step' = '3'::JSONB THEN 3 END
                FROM campaigns cp WHERE cp.id = k.id),
            'smart_off', k.smart_off,
            'views', COALESCE(v.n, 0),
            'clicks', COALESCE(c.n, 0),
            'shop_founder', CASE WHEN k.has_shop THEN COALESCE(sh.founder, 0) END,
            'shop_self', CASE WHEN k.has_shop THEN COALESCE(sh.self, 0) END,
            'shop_creator', CASE WHEN k.has_shop THEN COALESCE(sh.creator, 0) END,
            'shop_corp', CASE WHEN k.has_shop THEN COALESCE(sh.corp, 0) END,
            'hard_bounces', COALESCE(b.hard, 0),
            'soft_bounces', COALESCE(b.soft, 0),
            'complaints', COALESCE(b.complaint, 0),
            'unsub_total', COALESCE(us.total, 0),
            'unsub_footer', COALESCE(us.footer, 0),
            'unsub_one_click', COALESCE(us.one_click, 0),
            'unsub_preferences', COALESCE(us.preferences, 0),
            'unsub_inferred', COALESCE(us.inferred, 0),
            'tracked', CASE WHEN EXISTS (SELECT 1 FROM cov WHERE cov.tracked @> TO_JSONB(k.id))
                THEN JSON_BUILD_OBJECT('orders', COALESCE(t.orders, 0), 'sales_usd', COALESCE(t.sales, 0)) END,
            'matched', CASE WHEN EXISTS (SELECT 1 FROM cov WHERE cov.matched @> TO_JSONB(k.id))
                THEN JSON_BUILD_OBJECT('orders', COALESCE(m.orders, 0), 'sales_usd', COALESCE(m.sales, 0)) END,
            'gp_rate', g.rate,
            'gp_thresholds', CASE WHEN g.rate IS NOT NULL THEN g.thresholds END,
            -- Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D7) -- the grouping keys, every row.
            'set_key', gk.set_key,
            'series_key', gk.series_key
        ) ORDER BY k.id)
        FROM camps k
        LEFT JOIN views v ON (v.campaign_id = k.id)
        LEFT JOIN clicks c ON (c.campaign_id = k.id)
        LEFT JOIN shop sh ON (sh.campaign_id = k.id)
        LEFT JOIN bnc b ON (b.campaign_id = k.id)
        LEFT JOIN unsub us ON (us.campaign_id = k.id)
        LEFT JOIN skp sk ON (sk.campaign_id = k.id)
        LEFT JOIN conv t ON (t.campaign_id = k.id AND t.measure = 'tracked')
        LEFT JOIN conv m ON (m.campaign_id = k.id AND m.measure = 'matched')
        LEFT JOIN cbrand cb ON (cb.campaign_id = k.id)
        LEFT JOIN gkey gk ON (gk.campaign_id = k.id)
        LEFT JOIN gp g ON (g.campaign_id = k.id)
    ), '[]'::JSON)
) AS data;

-- name: get-running-campaign
-- Returns the metadata for a running campaign that is required by next-campaign-subscribers to retrieve
-- a batch of campaign subscribers for processing.
-- Fork (multi-language campaigns) -- lang is read from the row on EVERY batch, never cached in Go.
SELECT campaigns.id AS campaign_id, campaigns.type as campaign_type, last_subscriber_id, max_subscriber_id, lists.id AS list_id,
    campaigns.attribs->>'lang' AS lang
    FROM campaigns
    JOIN campaign_lists ON (campaign_lists.campaign_id = campaigns.id)
    JOIN lists ON (lists.id = campaign_lists.list_id)
    WHERE campaigns.id = $1 AND campaigns.status='running';

-- name: next-campaign-subscribers
-- Returns a batch of subscribers in a given campaign starting from the last checkpoint
-- (last_subscriber_id). Every fetch updates the checkpoint and the sent count, which means
-- every fetch returns a new batch of subscribers until all rows are exhausted.
--
-- In previous versions, get-running-campaign + this was a single query spread across multiple
-- CTEs, but despite numerous permutations and combinations, Postgres query planner simply would not use
-- the right indexes on subscriber_lists when the JOIN or ids were referenced dynamically from campLists
-- (be it a CTE or various kinds of joins). However, statically providing the list IDs to JOIN on ($5::INT[])
-- the query planner works as expected. The difference is staggering. ~15 seconds on a subscribers table with 15m
-- rows and a subscriber_lists table with 70 million rows when fetching subscribers for a campaign with a single list,
-- vs. a few million seconds using this current approach.
WITH campLists AS (
    SELECT lists.id AS list_id, optin FROM lists
    LEFT JOIN campaign_lists ON campaign_lists.list_id = lists.id
    WHERE campaign_lists.campaign_id = $1
),
subs AS (
    SELECT s.*
    FROM (
        SELECT DISTINCT s.id
        FROM subscriber_lists sl
        JOIN campLists ON sl.list_id = campLists.list_id
        JOIN subscribers s ON s.id = sl.subscriber_id
        WHERE
            sl.list_id = ANY($5::INT[])
            -- last_subscriber_id
            AND s.id > $3
             -- max_subscriber_id
            AND s.id <= $4
             -- Subscriber should not be blacklisted.
            AND s.status != 'blocklisted'
            -- Fork (multi-language campaigns) -- same predicate as the next-campaigns count.
            AND ($7::TEXT IS NULL OR COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') = $7::TEXT)
            -- Fork (smart sending, integrations SMART-SENDING-SPEC D2) -- never a subscriber the claim
            -- recorded as a Smart Sending skip. The recorded set only, nothing re-evaluated per batch, so
            -- the claim's to_send and the batches agree by construction (hazard 56, sent == to_send).
            AND NOT EXISTS (SELECT 1 FROM campaign_smart_skips k WHERE k.campaign_id = $1 AND k.subscriber_id = s.id)
            -- Fork (hold scope, integrations HOLD-SCOPE-SPEC D1) -- the claim's brand-hold rule, the
            -- same function, per list row.
            AND NOT EXISTS (SELECT 1 FROM brand_hold_rows($1) bh WHERE bh.list_id = sl.list_id AND bh.subscriber_id = s.id)
            AND (
                -- If it's an optin campaign and the list is double-optin, only pick unconfirmed subscribers.
                ($2 = 'optin' AND sl.status = 'unconfirmed' AND campLists.optin = 'double')
                OR (
                    -- It is a regular campaign.
                    $2 != 'optin' AND (
                        -- It is a double optin list. Only pick confirmed subscribers.
                        (campLists.optin = 'double' AND sl.status = 'confirmed') OR

                        -- It is a single optin list. Pick all non-unsubscribed subscribers.
                        (campLists.optin != 'double' AND sl.status != 'unsubscribed')
                    )
                )
            )
        ORDER BY s.id LIMIT $6
    ) subIDs JOIN subscribers s ON (s.id = subIDs.id) ORDER BY s.id
),
u AS (
    UPDATE campaigns
    SET last_subscriber_id = (SELECT MAX(id) FROM subs), updated_at = NOW()
    WHERE (SELECT COUNT(id) FROM subs) > 0 AND id=$1
)
SELECT * FROM subs;

-- name: get-campaign-unreachable-lang
-- Fork (list grid, LIST-GRID-SPEC D13). How many ACTIVE subscribers on campaign $1's lists
-- carry an unrecognised language (the other bucket). No language-scoped broadcast reaches
-- them. Counted LIVE through the same two functions the stats view groups by -- a view read
-- would need a refresh on every campaign save and status change (implementation review L3),
-- and a live count also counts a subscriber on two of the lists once.
SELECT COUNT(DISTINCT sl.subscriber_id)::INT
    FROM campaign_lists cl
    JOIN lists l ON (l.id = cl.list_id)
    JOIN subscriber_lists sl ON (sl.list_id = cl.list_id)
    JOIN subscribers s ON (s.id = sl.subscriber_id)
    WHERE cl.campaign_id = $1
      AND subscription_segment(sl.status, sl.meta, s.status, l.optin) = 'active'
      AND subscriber_lang(s.attribs) = 'other';

-- name: get-campaign-lang-audience
-- Fork (multi-language campaigns). The number of subscribers campaign $1 would send to
-- under its lists' opt-in rules AND its attribs.lang -- the next-campaigns count, for one
-- campaign, without the side effects. Drives the zero-audience warning at start and the
-- To send count on the Campaigns list and the Campaign page. `no_lang` is how many of
-- them carry NO language (subscriber_lang = 'none', the rows an English send reaches by
-- COALESCE-EN); it is zero for a non-English campaign by construction, and the UI splits
-- the EN+ count as "n en + m no language" with it, as the Lists grid does.
-- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D4) -- the form's state as overrides, $2 the
-- audience key (NULL = the stored attribs.audience, '' = the whole list) and $3 the language (NULL =
-- the stored attribs.lang), so the Send display follows the form before a save (the audience-preview
-- endpoint); the served campaign JSON passes NULL, NULL. Every predicate that read the stored language
-- reads camp.lang, which carries the override.
WITH camp AS (
    SELECT id, type, COALESCE($3::TEXT, attribs->>'lang') AS lang FROM campaigns WHERE id = $1
),
campLists AS (
    SELECT lists.id AS list_id, optin FROM lists
    INNER JOIN campaign_lists ON (campaign_lists.list_id = lists.id)
    WHERE campaign_lists.campaign_id = $1
),
-- Fork (smart sending, integrations SMART-SENDING-SPEC D3) -- the would-be Smart Sending skips (one row
-- per subscriber, so the LEFT JOIN below never multiplies). `skipped` is how many of the audience the
-- claim would skip if the campaign went out now -- the same function over the same join, in one scan
-- (brand_journey_skips, both halves -- integrations SMART-SENDING-LOOKAHEAD-SPEC D4).
jsends AS (
    SELECT subscriber_id FROM brand_journey_skips($1)
),
-- Fork (60-day opens, integrations SIXTY-DAY-OPENS-SPEC D4) -- the would-be silent skips under the
-- STORED toggle (zero while it is off), counted only for audience members Smart Sending does not skip
-- (the claim's precedence). The served total skip count is skipped + silent_skipped.
silent AS MATERIALIZED (
    SELECT subscriber_id FROM brand_silent_skips($1, FALSE)
),
-- Fork (promo series, integrations PROMO-SERIES-SPEC D5) -- the would-be purchased skips under the
-- STORED promo fields (none unless the campaign is applicable and the feed is current), counted only
-- for audience members Smart Sending does not skip; silent_skipped excludes them (the claim's
-- precedence). The served total skip count is skipped + purchased_skipped + silent_skipped.
-- promo_stale -- the campaign is applicable and the feed is stale (the start warning); CASE keeps the
-- feed read off every campaign that is not applicable.
promo AS MATERIALIZED (
    SELECT subscriber_id FROM promo_purchasers($1, promo_campaign_tags($1))
),
-- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D2/D4; was CHARITY-AUDIENCE-SPEC D2) --
-- audience_excluded is the audience members NOT in audience_members (the ONE dispatch) for the key the
-- ONE gate returns (campaign_audience_key, with $2 the override). A NULL key (the whole list) is an
-- uncorrelated one-time filter, so a whole-list campaign scans nothing. FIRST in precedence, as in the
-- claim -- the three skip counts exclude the excluded. total and no_lang stay the raw audience; the
-- served To send subtracts audience_excluded beside the skip total. audience_key is the gate's answer.
agate AS (
    SELECT campaign_audience_key($1, $2::TEXT) AS audience_key
),
amem AS MATERIALIZED (
    SELECT x.subscriber_id FROM audience_members($1, (SELECT ag.audience_key FROM agate ag)) x
)
SELECT COUNT(DISTINCT sl.subscriber_id) AS total,
       COUNT(DISTINCT sl.subscriber_id) FILTER (WHERE subscriber_lang(s.attribs) = 'none') AS no_lang,
       COUNT(DISTINCT sl.subscriber_id) FILTER (WHERE (ag.audience_key IS NOT NULL AND am.subscriber_id IS NULL) IS NOT TRUE
           AND j.subscriber_id IS NOT NULL) AS skipped,
       COUNT(DISTINCT sl.subscriber_id) FILTER (WHERE (ag.audience_key IS NOT NULL AND am.subscriber_id IS NULL) IS NOT TRUE
           AND j.subscriber_id IS NULL AND pr.subscriber_id IS NOT NULL) AS purchased_skipped,
       COUNT(DISTINCT sl.subscriber_id) FILTER (WHERE (ag.audience_key IS NOT NULL AND am.subscriber_id IS NULL) IS NOT TRUE
           AND j.subscriber_id IS NULL AND pr.subscriber_id IS NULL AND si.subscriber_id IS NOT NULL) AS silent_skipped,
       COUNT(DISTINCT sl.subscriber_id) FILTER (WHERE ag.audience_key IS NOT NULL AND am.subscriber_id IS NULL) AS audience_excluded,
       (SELECT ag2.audience_key FROM agate ag2) AS audience_key,
       (CASE WHEN CARDINALITY(promo_campaign_tags($1)) > 0 THEN promo_feed_stale() ELSE FALSE END) AS promo_stale
    FROM camp
    CROSS JOIN agate ag
    JOIN campLists cl ON TRUE
    JOIN subscriber_lists sl ON sl.list_id = cl.list_id
        AND (
            CASE
                WHEN camp.type = 'optin' THEN sl.status = 'unconfirmed' AND cl.optin = 'double'
                WHEN cl.optin = 'double' THEN sl.status = 'confirmed'
                ELSE sl.status != 'unsubscribed'
            END
        )
    JOIN subscribers s ON (s.id = sl.subscriber_id AND s.status != 'blocklisted')
        AND (camp.lang IS NULL OR COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') = camp.lang)
    LEFT JOIN jsends j ON (j.subscriber_id = sl.subscriber_id)
    LEFT JOIN silent si ON (si.subscriber_id = sl.subscriber_id)
    LEFT JOIN promo pr ON (pr.subscriber_id = sl.subscriber_id)
    LEFT JOIN amem am ON (am.subscriber_id = sl.subscriber_id)
    -- Fork (hold scope, integrations HOLD-SCOPE-SPEC D1) -- the claim's brand-hold rule.
    WHERE NOT EXISTS (SELECT 1 FROM brand_hold_rows($1) bh WHERE bh.list_id = sl.list_id AND bh.subscriber_id = sl.subscriber_id);

-- name: get-campaign-silent-audience
-- Fork (60-day opens, integrations SIXTY-DAY-OPENS-SPEC D4) -- the live preview behind the page's
-- switch. Of campaign $1's audience (get-campaign-lang-audience's join and brand-hold rule), the
-- members brand_silent_skips($1, TRUE) returns -- the toggle's stored value ignored -- who are not
-- Smart Sending skips, in all and by provider. Read-only. Promo series (integrations
-- PROMO-SERIES-SPEC D5) -- the purchasers under the STORED promo fields are excluded the same way
-- (the claim's precedence -- purchased before silent).
-- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D4) -- the form's overrides, as in
-- get-campaign-lang-audience -- $2 the audience key (NULL = stored, '' = the whole list), $3 the language
-- (NULL = stored). The count is intersected with the overridden audience exactly as the claim would
-- (audience first) -- a member outside it is never a silent skip here.
WITH camp AS (
    SELECT id, type, COALESCE($3::TEXT, attribs->>'lang') AS lang FROM campaigns WHERE id = $1
),
campLists AS (
    SELECT lists.id AS list_id, optin FROM lists
    INNER JOIN campaign_lists ON (campaign_lists.list_id = lists.id)
    WHERE campaign_lists.campaign_id = $1
),
jsends AS (
    SELECT subscriber_id FROM brand_journey_skips($1)
),
silent AS MATERIALIZED (
    SELECT subscriber_id, provider FROM brand_silent_skips($1, TRUE)
),
promo AS MATERIALIZED (
    SELECT subscriber_id FROM promo_purchasers($1, promo_campaign_tags($1))
),
agate AS (
    SELECT campaign_audience_key($1, $2::TEXT) AS audience_key
),
amem AS MATERIALIZED (
    SELECT x.subscriber_id FROM audience_members($1, (SELECT ag.audience_key FROM agate ag)) x
),
aud AS (
    SELECT DISTINCT si.subscriber_id, si.provider
    FROM camp
    JOIN campLists cl ON TRUE
    JOIN subscriber_lists sl ON sl.list_id = cl.list_id
        AND (
            CASE
                WHEN camp.type = 'optin' THEN sl.status = 'unconfirmed' AND cl.optin = 'double'
                WHEN cl.optin = 'double' THEN sl.status = 'confirmed'
                ELSE sl.status != 'unsubscribed'
            END
        )
    JOIN subscribers s ON (s.id = sl.subscriber_id AND s.status != 'blocklisted')
        AND (camp.lang IS NULL OR COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') = camp.lang)
    JOIN silent si ON (si.subscriber_id = sl.subscriber_id)
    WHERE NOT EXISTS (SELECT 1 FROM jsends j WHERE j.subscriber_id = sl.subscriber_id)
        AND NOT EXISTS (SELECT 1 FROM promo pr WHERE pr.subscriber_id = sl.subscriber_id)
        AND ((SELECT ag.audience_key FROM agate ag) IS NULL
            OR EXISTS (SELECT 1 FROM amem am WHERE am.subscriber_id = sl.subscriber_id))
        AND NOT EXISTS (SELECT 1 FROM brand_hold_rows($1) bh WHERE bh.list_id = sl.list_id AND bh.subscriber_id = sl.subscriber_id)
)
SELECT COUNT(*) AS skipped,
    COUNT(*) FILTER (WHERE provider = 'gmail') AS gmail,
    COUNT(*) FILTER (WHERE provider = 'yahoo') AS yahoo
FROM aud;

-- name: get-campaign-promo-audience
-- Fork (promo series, integrations PROMO-SERIES-SPEC D5) -- the live preview behind the Promo series
-- group. $2 / $3 / $4 are the Code, Step and Purchase tags as JSONB text standing in for the stored
-- values (NULL = the stored value), so stored and unsaved values go through the same SQL
-- (promo_applicable_tags, lower-casing included).
--   orders = distinct order ids promo_matching_orders returns for the tags given, whatever the step
--     and whether or not the feed is stale (the tags reach it through promo_applicable_tags called as
--     applicable, the one home of the tag extraction and lower-casing).
--   skipped = audience members (get-campaign-lang-audience's join and brand-hold rule) who would be
--     recorded purchased -- promo_purchasers under the given values, not Smart Sending skips.
--   stale = promo_feed_stale(); last_received_at = the newest feed write. Read-only, counts only.
-- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D4) -- $5 the audience key (NULL = stored,
-- '' = the whole list) and $6 the language (NULL = stored), the form's overrides; skipped is
-- intersected with the overridden audience exactly as the claim would (audience first).
WITH c AS (
    SELECT id, type::TEXT AS type, evergreen, COALESCE($6::TEXT, attribs->>'lang') AS lang,
        COALESCE($2::JSONB, attribs->'promo_code') AS code,
        COALESCE($3::JSONB, attribs->'promo_step') AS step,
        COALESCE($4::JSONB, attribs->'promo_tags') AS tags
    FROM campaigns WHERE id = $1
),
campLists AS (
    SELECT lists.id AS list_id, optin FROM lists
    INNER JOIN campaign_lists ON (campaign_lists.list_id = lists.id)
    WHERE campaign_lists.campaign_id = $1
),
jsends AS (
    SELECT subscriber_id FROM brand_journey_skips($1)
),
promo AS MATERIALIZED (
    SELECT x.subscriber_id FROM c
    CROSS JOIN LATERAL promo_purchasers($1, promo_applicable_tags(c.type, c.evergreen, c.code, c.step, c.tags)) x
),
agate AS (
    SELECT campaign_audience_key($1, $5::TEXT) AS audience_key
),
amem AS MATERIALIZED (
    SELECT x.subscriber_id FROM audience_members($1, (SELECT ag.audience_key FROM agate ag)) x
),
aud AS (
    SELECT DISTINCT sl.subscriber_id
    FROM c
    JOIN campLists cl ON TRUE
    JOIN subscriber_lists sl ON sl.list_id = cl.list_id
        AND (
            CASE
                WHEN c.type = 'optin' THEN sl.status = 'unconfirmed' AND cl.optin = 'double'
                WHEN cl.optin = 'double' THEN sl.status = 'confirmed'
                ELSE sl.status != 'unsubscribed'
            END
        )
    JOIN subscribers s ON (s.id = sl.subscriber_id AND s.status != 'blocklisted')
        AND (c.lang IS NULL OR COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') = c.lang)
    JOIN promo pr ON (pr.subscriber_id = sl.subscriber_id)
    WHERE NOT EXISTS (SELECT 1 FROM jsends j WHERE j.subscriber_id = sl.subscriber_id)
        AND ((SELECT ag.audience_key FROM agate ag) IS NULL
            OR EXISTS (SELECT 1 FROM amem am WHERE am.subscriber_id = sl.subscriber_id))
        AND NOT EXISTS (SELECT 1 FROM brand_hold_rows($1) bh WHERE bh.list_id = sl.list_id AND bh.subscriber_id = sl.subscriber_id)
)
SELECT
    (SELECT COUNT(DISTINCT o.order_id) FROM c
        CROSS JOIN LATERAL promo_matching_orders(promo_applicable_tags('regular', FALSE, '"x"'::JSONB, '2'::JSONB, c.tags)) o) AS orders,
    (SELECT COUNT(*) FROM aud) AS skipped,
    promo_feed_stale() AS stale,
    (SELECT MAX(received_at) FROM promo_purchases) AS last_received_at;

-- name: upsert-promo-purchases
-- Fork (promo series, integrations PROMO-SERIES-SPEC D4) -- the feed write, one statement (so one
-- transaction). $1..$5 are parallel arrays (order id, kind, value, email hash, ordered at), already
-- validated and de-duplicated by (order id, kind, value) in Go. Idempotent; never deletes.
INSERT INTO promo_purchases (order_id, kind, value, value_lc, email_hash, ordered_at, received_at)
SELECT x.o, x.k, x.v, LOWER(x.v), x.h, x.t, NOW()
    FROM UNNEST($1::TEXT[], $2::TEXT[], $3::TEXT[], $4::TEXT[], $5::TIMESTAMP WITH TIME ZONE[]) AS x(o, k, v, h, t)
ON CONFLICT (order_id, kind, value) DO UPDATE SET email_hash = EXCLUDED.email_hash,
    ordered_at = EXCLUDED.ordered_at, value_lc = EXCLUDED.value_lc, received_at = NOW();

-- name: get-promo-purchases-summary
-- Fork (promo series, integrations PROMO-SERIES-SPEC D4) -- the freshness read and the dark proof.
-- stale is promo_feed_stale(), the one home of the staleness limit.
SELECT COUNT(*) AS "rows", COUNT(DISTINCT order_id) AS orders, MAX(received_at) AS last_received_at,
    promo_feed_stale() AS stale, MIN(ordered_at) AS oldest_ordered_at
FROM promo_purchases;

-- name: get-promo-purchases-order
-- Fork (promo series, integrations PROMO-SERIES-SPEC D4) -- one order's rows (the backfill's canary
-- read-back). No address is stored, so none is served.
SELECT kind, value, email_hash, ordered_at, received_at FROM promo_purchases
WHERE order_id = $1 ORDER BY kind, value;

-- name: upsert-charity-creators
-- Fork (charity audience, integrations CHARITY-AUDIENCE-SPEC D5) -- the charity feed write, one
-- statement (so one transaction). $1..$7 are parallel arrays (creator id, slug, charity id, donation
-- type, branding name, tier, as_of), already validated and de-duplicated by creator id (newest as_of
-- kept) in Go; an empty string is never passed (NULL instead). Newer wins -- a row replaces the stored
-- row only when its as_of >= the stored as_of (equal rewrites -- a re-delivery is idempotent), and a
-- NULL incoming slug keeps the stored one. Returns the rows NOT written (kept, because the stored
-- as_of is newer) with the STORED as_of and charity_id -- the outer SELECT reads the statement's snapshot,
-- i.e. the row as it was before this write. Never deletes.
WITH x AS (
    SELECT * FROM UNNEST($1::TEXT[], $2::TEXT[], $3::TEXT[], $4::TEXT[], $5::TEXT[], $6::TEXT[],
        $7::TIMESTAMP WITH TIME ZONE[]) AS x(creator_id, slug, charity_id, donation_type, branding_name, tier, as_of)
),
w AS (
    INSERT INTO charity_creators AS cc (creator_id, slug, charity_id, donation_type, branding_name, tier, as_of, received_at)
    SELECT x.creator_id, x.slug, x.charity_id, x.donation_type, x.branding_name, x.tier, x.as_of, NOW() FROM x
    ON CONFLICT (creator_id) DO UPDATE SET slug = COALESCE(EXCLUDED.slug, cc.slug),
        charity_id = EXCLUDED.charity_id, donation_type = EXCLUDED.donation_type,
        branding_name = EXCLUDED.branding_name, tier = EXCLUDED.tier, as_of = EXCLUDED.as_of, received_at = NOW()
    WHERE EXCLUDED.as_of >= cc.as_of
    RETURNING cc.creator_id
)
SELECT x.creator_id, c.as_of, c.charity_id
FROM x
JOIN charity_creators c ON (c.creator_id = x.creator_id)
WHERE NOT EXISTS (SELECT 1 FROM w WHERE w.creator_id = x.creator_id)
ORDER BY x.creator_id;

-- name: get-charity-creators-summary
-- Fork (charity audience, integrations CHARITY-AUDIENCE-SPEC D5) -- the backfill's census check and
-- the dark proof -- rows, rows with a charity on, and the newest write.
SELECT COUNT(*) AS "rows", COUNT(*) FILTER (WHERE charity_id IS NOT NULL) AS "on",
    MAX(received_at) AS last_received_at
FROM charity_creators;

-- name: get-charity-creator
-- Fork (charity audience, integrations CHARITY-AUDIENCE-SPEC D5) -- one creator's row (the live leg's
-- gate read and the backfill's canary read-back).
SELECT creator_id, slug, charity_id, donation_type, branding_name, tier, as_of, received_at
FROM charity_creators WHERE creator_id = $1;

-- name: get-charity-creators-page
-- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D9/D10) -- keyset paging of every row for the
-- integrations CreatorMirrorReconcile -- the rows with creator_id > $1 ('' = from the start), ordered by
-- creator_id (the primary key), at most $2.
SELECT creator_id, slug, charity_id, donation_type, branding_name, tier, as_of, received_at
FROM charity_creators WHERE creator_id > $1 ORDER BY creator_id LIMIT $2;

-- name: upsert-curated-creators
-- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D9) -- the curated-creator registry write,
-- one statement. $1..$4 are parallel arrays (creator id, email hash, canceled_at (NULL = active),
-- as_of), validated and de-duplicated by creator id (newest as_of kept) in Go. Newer wins -- a row
-- replaces the stored row only when its as_of >= the stored as_of (equal rewrites). Returns the rows NOT
-- written (kept) with the STORED as_of and canceled_at. Never deletes.
WITH x AS (
    SELECT * FROM UNNEST($1::TEXT[], $2::TEXT[], $3::TIMESTAMP WITH TIME ZONE[],
        $4::TIMESTAMP WITH TIME ZONE[]) AS x(creator_id, email_hash, canceled_at, as_of)
),
w AS (
    INSERT INTO curated_creators AS cc (creator_id, email_hash, canceled_at, as_of, received_at)
    SELECT x.creator_id, x.email_hash, x.canceled_at, x.as_of, NOW() FROM x
    ON CONFLICT (creator_id) DO UPDATE SET email_hash = EXCLUDED.email_hash,
        canceled_at = EXCLUDED.canceled_at, as_of = EXCLUDED.as_of, received_at = NOW()
    WHERE EXCLUDED.as_of >= cc.as_of
    RETURNING cc.creator_id
)
SELECT x.creator_id, c.as_of, c.canceled_at
FROM x
JOIN curated_creators c ON (c.creator_id = x.creator_id)
WHERE NOT EXISTS (SELECT 1 FROM w WHERE w.creator_id = x.creator_id)
ORDER BY x.creator_id;

-- name: get-curated-creators-summary
-- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D9) -- rows, active rows (canceled_at NULL)
-- and the newest write.
SELECT COUNT(*) AS "rows", COUNT(*) FILTER (WHERE canceled_at IS NULL) AS "active",
    MAX(received_at) AS last_received_at
FROM curated_creators;

-- name: get-curated-creator
-- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D9) -- one creator identity's row.
SELECT creator_id, email_hash, canceled_at, as_of, received_at
FROM curated_creators WHERE creator_id = $1;

-- name: get-curated-creators-page
-- Fork (audience select, integrations AUDIENCE-SELECT-SPEC D10) -- keyset paging of every row (creator_id
-- > $1, '' = from the start), ordered by creator_id, at most $2.
SELECT creator_id, email_hash, canceled_at, as_of, received_at
FROM curated_creators WHERE creator_id > $1 ORDER BY creator_id LIMIT $2;

-- name: get-evergreen-sent-split
-- Fork (campaign-page audience box). Of the subscribers evergreen campaign $1 has SENT to
-- (campaign_sends rows with sent_at -- the per-recipient record an evergreen keeps; a
-- broadcast keeps none), how many carry English and how many no language TODAY
-- (subscriber_lang). Both shares come from the same rows so the UI's "n en + m no
-- language" never goes negative -- campaigns.sent is a separate counter (bumped on the
-- next scan tick, and not on a maybe-delivered failure), so the two need not sum to it.
-- The send-time language is not recorded: a subscriber who set a language after their
-- welcome moves between shares, and a since-deleted subscriber (no FK) drops out of both.
SELECT COUNT(DISTINCT cs.subscriber_id) FILTER (WHERE subscriber_lang(s.attribs) = 'en')::INT AS en,
       COUNT(DISTINCT cs.subscriber_id) FILTER (WHERE subscriber_lang(s.attribs) = 'none')::INT AS no_lang
    FROM campaign_sends cs
    JOIN subscribers s ON (s.id = cs.subscriber_id)
    WHERE cs.campaign_id = $1
      AND cs.sent_at IS NOT NULL;

-- name: get-campaign-attrib-coverage
-- Fork (click tracking, CLICK-TRACKING-SPEC D11). For campaign $1 and attribute key $2, the
-- number of targeted subscribers (same opt-in and language predicate as the audience count
-- above) whose attribs lack the key or hold an empty string, and the total targeted. Drives
-- the Start-time coverage warning for personalized button URLs.
WITH camp AS (
    SELECT id, type, attribs->>'lang' AS lang FROM campaigns WHERE id = $1
),
campLists AS (
    SELECT lists.id AS list_id, optin FROM lists
    INNER JOIN campaign_lists ON (campaign_lists.list_id = lists.id)
    WHERE campaign_lists.campaign_id = $1
),
audience AS (
    SELECT DISTINCT s.id, COALESCE(s.attribs->>$2::TEXT, '') = '' AS missing
    FROM camp
    JOIN campLists cl ON TRUE
    JOIN subscriber_lists sl ON sl.list_id = cl.list_id
        AND (
            CASE
                WHEN camp.type = 'optin' THEN sl.status = 'unconfirmed' AND cl.optin = 'double'
                WHEN cl.optin = 'double' THEN sl.status = 'confirmed'
                ELSE sl.status != 'unsubscribed'
            END
        )
    JOIN subscribers s ON (s.id = sl.subscriber_id AND s.status != 'blocklisted')
        AND (camp.lang IS NULL OR COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') = camp.lang)
    -- Fork (hold scope, integrations HOLD-SCOPE-SPEC D1) -- the claim's brand-hold rule.
    WHERE NOT EXISTS (SELECT 1 FROM brand_hold_rows($1) bh WHERE bh.list_id = sl.list_id AND bh.subscriber_id = sl.subscriber_id)
)
SELECT COUNT(*) FILTER (WHERE missing) AS missing, COUNT(*) AS total FROM audience;

-- name: delete-campaign-views
DELETE FROM campaign_views WHERE created_at < $1;

-- name: delete-campaign-link-clicks
DELETE FROM link_clicks WHERE created_at < $1;

-- name: delete-campaign-shop-link-snapshots
-- Fork (shop-link frozen, integrations SHOP-LINK-FROZEN-SPEC D6) -- the snapshot serves the click
-- join, so it is GC'd with the clicks, keyed by the summary's taken_at. ONE statement deletes the
-- summary rows and the recipient rows of the same campaigns, so recipients can never be gone while
-- a summary stays (which the click join would read as drift).
WITH gone AS (
    DELETE FROM campaign_shop_link_audience WHERE taken_at < $1 RETURNING campaign_id
)
DELETE FROM campaign_shop_link_recipients WHERE campaign_id IN (SELECT campaign_id FROM gone);

-- name: get-one-campaign-subscriber
SELECT * FROM subscribers
LEFT JOIN subscriber_lists ON (subscribers.id = subscriber_lists.subscriber_id AND subscriber_lists.status != 'unsubscribed')
WHERE subscriber_lists.list_id=ANY(
    SELECT list_id FROM campaign_lists where campaign_id=$1 AND list_id IS NOT NULL
)
ORDER BY RANDOM() LIMIT 1;

-- name: update-campaign
WITH camp AS (
    UPDATE campaigns SET
        name=$2,
        subject=$3,
        from_email=$4,
        body=$5,
        altbody=(CASE WHEN $6 = '' THEN NULL ELSE $6 END),
        content_type=$7::content_type,
        send_at=$8::TIMESTAMP WITH TIME ZONE,
        status=(
            CASE
                WHEN status = 'scheduled' AND $8 IS NULL THEN 'draft'
                ELSE status
            END
        ),
        headers=$9,
        -- Fork -- a NULL bind (attribs not sent) keeps the stored value. JSON null is a
        -- value, not NULL, so the Go side must bind a driver NULL, never a nil map.
        attribs=COALESCE($10::JSONB, attribs),
        tags=$11::VARCHAR(100)[],
        messenger=$12,
        -- template_id shouldn't be saved for visual campaigns.
        template_id=(CASE WHEN $7::content_type = 'visual' THEN NULL ELSE $13::INT END),
        archive=$15,
        archive_slug=$16,
        archive_template_id=(CASE WHEN $7::content_type = 'visual' THEN NULL ELSE $17::INT END),
        archive_meta=$18,
        body_source=$20,
        -- Fork (evergreen)
        evergreen=$21,
        send_delay_secs=$22,
        updated_at=NOW()
    WHERE id = $1 RETURNING id
),
clists AS (
    -- Reset list relationships
    DELETE FROM campaign_lists WHERE campaign_id = $1 AND NOT(list_id = ANY($14))
),
med AS (
    DELETE FROM campaign_media WHERE campaign_id = $1
    AND ( media_id IS NULL or NOT(media_id = ANY($19))) RETURNING media_id
),
medi AS (
    INSERT INTO campaign_media (campaign_id, media_id, filename)
        (SELECT $1 AS campaign_id, id, filename FROM media WHERE id=ANY($19::INT[]))
        ON CONFLICT (campaign_id, media_id) DO NOTHING
)
INSERT INTO campaign_lists (campaign_id, list_id, list_name)
    (SELECT $1 as campaign_id, id, name FROM lists WHERE id=ANY($14::INT[]))
    ON CONFLICT (campaign_id, list_id) DO UPDATE SET list_name = EXCLUDED.list_name;

-- name: update-campaign-counts
-- Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D2) -- the pipe cleanup's
-- residual (what was sent since the last tick flush) lands in the current UTC hour in the same
-- statement; nothing for a zero residual or an evergreen (mark-evergreen-sent counts those).
WITH u AS (
    UPDATE campaigns SET
        to_send=(CASE WHEN $2 != 0 THEN $2 ELSE to_send END),
        sent=sent+$3,
        last_subscriber_id=(CASE WHEN $4 > 0 THEN $4 ELSE last_subscriber_id END),
        updated_at=NOW()
    WHERE id=$1
    RETURNING id, evergreen
)
INSERT INTO campaign_send_hours (campaign_id, hour, n)
SELECT id, DATE_TRUNC('hour', NOW(), 'UTC'), $3::INT FROM u
WHERE $3::INT > 0 AND NOT evergreen
ON CONFLICT (campaign_id, hour) DO UPDATE SET n = campaign_send_hours.n + EXCLUDED.n;

-- name: record-send-failure
-- Fork (send retry, SEND-RETRY-SPEC D5) -- one row per recipient a campaign could not
-- reach, written by the manager when a message exhausts the SMTP pool's attempts
-- (stage 'send'), fails after its data was handed to the server so it MAY have been
-- delivered (stage 'send-unconfirmed' -- re-sending risks a duplicate), or fails to
-- render (stage 'render'). The recovery list behind a
-- sent < to_send shortfall. Append-only; nothing reads it back at send time.
INSERT INTO campaign_send_failures (campaign_id, subscriber_id, email, stage, error)
VALUES ($1, $2, $3, $4, $5);

-- name: count-send-failures
-- The campaign's total for the completion shortfall line (a resumed campaign's pipe
-- cannot know what an earlier pipe recorded).
SELECT COUNT(*) FROM campaign_send_failures WHERE campaign_id = $1;

-- name: update-campaign-status
-- Fork (template freeze) — a direct start (effective status 'running' — no send_at)
-- snapshots the resolved template body once (IS NULL guard; pause/resume keeps the
-- original). A scheduled start freezes later, at claim time in next-campaigns.
-- Fork (evergreen) -- an evergreen is never claimed by next-campaigns, so its
-- started_at (the eligibility watermark) is stamped HERE on the first start and
-- preserved after that. Its template snapshot is re-taken on every start, including
-- a resume, so pause / edit / resume is how a running welcome is changed.
UPDATE campaigns SET
    status=(
        CASE
            WHEN send_at IS NOT NULL AND $2 = 'running' THEN 'scheduled'
            ELSE $2::campaign_status
        END
    ),
    started_at=(
        CASE
            WHEN $2 = 'running' AND evergreen THEN COALESCE(started_at, NOW())
            ELSE started_at
        END
    ),
    frozen_template_body=(
        CASE
            WHEN $2 = 'running' AND send_at IS NULL AND (frozen_template_body IS NULL OR evergreen)
            THEN COALESCE(
                (SELECT body FROM templates WHERE id = campaigns.template_id),
                (SELECT body FROM templates WHERE is_default = true LIMIT 1),
                '')
            ELSE frozen_template_body
        END
    ),
    paused_at=(CASE WHEN $2 = 'paused' THEN NOW() ELSE paused_at END),
    updated_at=NOW()
WHERE id = $1;

-- name: update-campaign-archive
UPDATE campaigns SET
    archive=$2,
    archive_slug=(CASE WHEN $3::TEXT = '' THEN NULL ELSE $3 END),
    archive_template_id=(CASE WHEN $4 > 0 THEN $4 ELSE archive_template_id END),
    archive_meta=(CASE WHEN $5::TEXT != '' THEN $5::JSONB ELSE archive_meta END),
    updated_at=NOW()
    WHERE id=$1;

-- name: update-campaign-tags
-- Fork (integrations listmonk/CAMPAIGN-TAG-FILTER-SPEC D2) -- the tags-only write, any status. $2 =
-- add, $3 = remove (normalised and validated by the handler, $2 without duplicates). One atomic
-- UPDATE -- the existing tags minus $3, then the $2 tags not already present, existing order kept.
-- NULL tags read as empty and an empty result is stored as an empty array. It writes tags and
-- nothing else (updated_at is not bumped, the name-only rename's precedent).
UPDATE campaigns SET tags = ARRAY(
    SELECT x.tag FROM (
        SELECT t.tag, 0 AS part, t.o FROM UNNEST(campaigns.tags) WITH ORDINALITY AS t(tag, o)
            WHERE NOT (t.tag = ANY($3::TEXT[]))
        UNION ALL
        SELECT a.tag, 1 AS part, a.o FROM UNNEST($2::TEXT[]) WITH ORDINALITY AS a(tag, o)
            WHERE NOT (a.tag = ANY(COALESCE(campaigns.tags, '{}')::TEXT[]))
    ) x ORDER BY x.part, x.o
)::VARCHAR(100)[]
WHERE id = $1
RETURNING tags;

-- name: lock-campaign-set
-- Fork (integrations listmonk/CAMPAIGN-GROUP-EDIT-SPEC D6) -- the group Edit write's first statement,
-- in its transaction. Every member of the set ($1), locked in id order, with the status the handler
-- compares with the one it evaluated. The lock serialises other writers of these rows and makes that
-- comparison stable against a scheduler claim that has already committed. It does not stop a claim
-- that is already in flight (its update carries no status predicate) -- the same exposure
-- update-campaign has.
SELECT id, status FROM campaigns WHERE id = ANY($1::INT[]) ORDER BY id FOR UPDATE;

-- name: update-campaign-set-fields
-- Fork (integrations listmonk/CAMPAIGN-GROUP-EDIT-SPEC D6) -- the group Edit's one write besides the
-- rename and tags statements. $1 id; $2 whether send_at is written, $3 its value (NULL clears it);
-- $4 whether from_email is written, $5 its value; $6 the attribs keys to set (an object); $7 the
-- attribs keys to remove. The handler names only the six keys smart_sending, promo_code, promo_step,
-- promo_tags, audience and silent_skip. Nothing else is written -- not lists, media, body, subject,
-- headers, template, messenger, archive, evergreen, delay, attribs.lang or attribs.preheader. The
-- status changes only as update-campaign changes it -- scheduled to draft when the send time is
-- cleared. updated_at is bumped.
UPDATE campaigns SET
    send_at=(CASE WHEN $2::BOOLEAN THEN $3::TIMESTAMP WITH TIME ZONE ELSE send_at END),
    status=(
        CASE
            WHEN $2::BOOLEAN AND $3::TIMESTAMP WITH TIME ZONE IS NULL AND status = 'scheduled' THEN 'draft'
            ELSE status
        END
    ),
    from_email=(CASE WHEN $4::BOOLEAN THEN $5::TEXT ELSE from_email END),
    attribs=(
        CASE
            WHEN CARDINALITY($7::TEXT[]) = 0 AND $6::JSONB = '{}'::JSONB THEN attribs
            ELSE (COALESCE(attribs, '{}'::JSONB) - $7::TEXT[]) || $6::JSONB
        END
    ),
    updated_at=NOW()
WHERE id = $1
RETURNING id;

-- name: get-campaign-tags
-- Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D3) -- the distinct tags, sorted, of the campaigns $1.
-- The ids come from query-campaigns and query-analytics-campaigns, the one home of each scope.
SELECT DISTINCT t.tag FROM campaigns c CROSS JOIN LATERAL UNNEST(c.tags) AS t(tag)
WHERE c.id = ANY($1::INT[])
ORDER BY t.tag;

-- name: delete-campaign
-- Fork (campaign action log, integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC D3 (d)) -- ONE statement
-- deletes the campaign and records its `delete` row (from_status = the deleted row's status,
-- to_status NULL), so neither happens without the other. $2 actor_kind, $3 user_id, $4 user_name.
-- No row returned = no campaign deleted.
-- Fork (integrations LANGUAGE-CLONE-CLEANUP-SPEC D3) -- `gone` also returns what the delete's cleanup
-- needs from the deleted row itself (a language version or not, its lang_clone.media, started_at,
-- sent); each action row is returned joined to them. Still one statement.
WITH gone AS (
    DELETE FROM campaigns WHERE id=$1
    RETURNING id, name, status, (attribs -> 'lang_clone') IS NOT NULL AS lang_clone,
        (attribs -> 'lang_clone' -> 'media')::TEXT AS clone_media, started_at, sent
),
logged AS (
    INSERT INTO campaign_actions (campaign_id, campaign_name, action, from_status, to_status, actor_kind, user_id, user_name)
        SELECT id, name, 'delete', status::TEXT, NULL, $2, $3, $4 FROM gone
        RETURNING *
)
SELECT logged.*, gone.lang_clone AS cleanup_lang_clone, gone.clone_media AS cleanup_media,
    gone.started_at AS cleanup_started_at, gone.sent AS cleanup_sent
    FROM logged JOIN gone ON gone.id = logged.campaign_id;

-- name: delete-campaigns
-- Fork (campaign action log, D3 (d)) -- the bulk delete records one `delete` row per deleted
-- campaign in the same statement. $6 actor_kind, $7 user_id, $8 user_name.
WITH gone AS (
DELETE FROM campaigns c
WHERE (
    CASE
        WHEN CARDINALITY($1::INT[]) > 0 THEN id = ANY($1)
        ELSE $2 = '' OR TO_TSVECTOR(CONCAT(name, ' ', subject)) @@ TO_TSQUERY($2) OR CONCAT(c.name, ' ', c.subject) ILIKE $2
    END
)
-- Get all campaigns or filter by permitted list IDs.
AND (
    $3 OR EXISTS (
        SELECT 1 FROM campaign_lists WHERE campaign_id = c.id AND list_id = ANY($4::INT[])
    )
)
-- Fork (evergreen). The by-query delete is scoped to automations (true) or broadcasts (false).
-- NULL applies no filter, and an explicit id list is never scoped.
AND (CARDINALITY($1::INT[]) > 0 OR $5::BOOLEAN IS NULL OR c.evergreen = $5)
-- Fork (LANGUAGE-CLONE-CLEANUP-SPEC D3) -- the cleanup fields, as delete-campaign.
RETURNING c.id, c.name, c.status, (c.attribs -> 'lang_clone') IS NOT NULL AS lang_clone,
    (c.attribs -> 'lang_clone' -> 'media')::TEXT AS clone_media, c.started_at, c.sent
),
logged AS (
    INSERT INTO campaign_actions (campaign_id, campaign_name, action, from_status, to_status, actor_kind, user_id, user_name)
        SELECT id, name, 'delete', status::TEXT, NULL, $6, $7, $8 FROM gone
        RETURNING *
)
SELECT logged.*, gone.lang_clone AS cleanup_lang_clone, gone.clone_media AS cleanup_media,
    gone.started_at AS cleanup_started_at, gone.sent AS cleanup_sent
    FROM logged JOIN gone ON gone.id = logged.campaign_id;

-- name: register-campaign-view
WITH view AS (
    SELECT campaigns.id as campaign_id, subscribers.id AS subscriber_id FROM campaigns
    LEFT JOIN subscribers ON (CASE WHEN $2::TEXT != '' THEN subscribers.uuid = $2::UUID ELSE FALSE END)
    WHERE campaigns.uuid = $1
)
-- Fork (location stats) -- $3 is the normalized CloudFront-Viewer-Country code, or '' for unknown (stored NULL).
-- Fork (client stats, CLIENT-STATS-SPEC D2/D4) -- $4 is the classified User-Agent token, or '' for unknown (stored NULL).
INSERT INTO campaign_views (campaign_id, subscriber_id, country, client)
    VALUES((SELECT campaign_id FROM view), (SELECT subscriber_id FROM view), NULLIF($3::TEXT, ''), NULLIF($4::TEXT, ''));
