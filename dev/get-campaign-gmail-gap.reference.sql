-- REFERENCE ONLY -- never executed by the application (integrations GMAIL-GAP-SPEED-SPEC D2).
-- This is get-campaign-gmail-gap exactly as released in v6.2.0-erinos.643 (fork 270341dd), the
-- statement before the one-audience-per-key rewrite. It is the oracle for
-- cmd/campaign_matrix_db_test.go TestCampaignGmailGapMatchesReference (the live statement's JSON
-- must equal this one's, byte for byte, over the fixture) and for the dev benchmark dev/gapbench.
-- Never edit it to the new shape -- internal/migrations/queries_parse_test.go pins its old CTEs
-- (grecip, ghrep). No comment line in this file may carry a colon (goyesql reads one as a tag).
-- name: get-campaign-gmail-gap
-- Fork (integrations GMAIL-GAP-SPEC D5) -- the Campaign pane's Gmail gap block. Per selected
-- campaign $1, its broadcast recipients at Gmail and at Yahoo/AOL and, of those, the DISTINCT
-- recipients with a view of client gmail-proxy (resp. yahoo) created in [$2, $3], whatever the
-- tracking mode. The recipients are NOT date-bounded. Two callers -- the Campaign pane, with its
-- date range, and the Campaign Matrix's second request over its broadcast ids, with an open-ended
-- range (a broadcast's matrix numbers are everything recorded for it). The recipient CTEs glists,
-- lmem and grecip are the send predicate of next-campaign-subscribers bounded by
-- last_subscriber_id (queries_parse_test pins them). lmem computes each list's Gmail and
-- Yahoo/AOL membership ONCE (provider flags, list status, opt-in, the send language), and grecip
-- reuses it for every campaign on that list. A journey's four counts are NULL. gap_thresholds =
-- campaignThresholds.gmailGap verbatim from the newest ses system_health document THAT CARRIES it
-- (a newer document without the key never nulls it), NULL when no document does. The UI pools
-- the rows and computes the rates and the gap. The openers come from ONE pre-aggregated pass over
-- campaign_views (gviews, one row per campaign and subscriber with a proxy view in the range),
-- joined once to the recipients -- a person counts once whatever the tracking mode.
-- Fork (integrations GMAIL-GAP-BASE-SPEC D1) -- the base is the members the send was addressed to,
-- the send predicate INCLUDING both of the sender's exclusions -- every campaign_smart_skips row of
-- the campaign, whatever its reason, and every brand_hold_rows pair, read per list row exactly as
-- next-campaign-subscribers reads it (a member still qualifying through another list stays in),
-- for a regular campaign only, the function called once per distinct list (ghrep, gheld).
-- Holds are read as they stand now, not at the send (D2).
WITH camps AS (
    SELECT id, evergreen, type FROM campaigns WHERE id = ANY($1::INT[])
),
gviews AS (
    SELECT cv.campaign_id, cv.subscriber_id,
        BOOL_OR(cv.client = 'gmail-proxy') AS g, BOOL_OR(cv.client = 'yahoo') AS y
    FROM campaign_views cv
    JOIN camps k ON (k.id = cv.campaign_id)
    WHERE NOT k.evergreen AND cv.subscriber_id IS NOT NULL AND cv.client IN ('gmail-proxy', 'yahoo')
        AND cv.created_at >= $2 AND cv.created_at <= $3
    GROUP BY 1, 2
),
-- The brand-hold pairs, read ONCE PER LIST, not once per selected broadcast (GMAIL-GAP-BASE-SPEC D1,
-- second attempt -- once per broadcast timed out over the Matrix's window). For a regular,
-- non-evergreen campaign the function's rows for a campaign list do not depend on which such
-- campaign asked, so ghrep picks ONE representative per distinct list of the selection (the
-- lowest-id selected regular non-evergreen campaign on it), and gheld calls brand_hold_rows for the
-- distinct representatives only, keeping DISTINCT (list, member) pairs. MATERIALIZED so it is not
-- inlined into a per-row SubPlan. The function is dark unless app.brand_hold_scope is the JSONB true.
ghrep AS (
    SELECT cl.list_id, MIN(k.id) AS campaign_id
    FROM camps k
    JOIN campaign_lists cl ON (cl.campaign_id = k.id)
    WHERE NOT k.evergreen AND k.type = 'regular'
    GROUP BY cl.list_id
),
gheld AS MATERIALIZED (
    SELECT DISTINCT bh.list_id, bh.subscriber_id
    FROM (SELECT DISTINCT campaign_id FROM ghrep) r
    CROSS JOIN LATERAL brand_hold_rows(r.campaign_id) bh
),
glists AS (
    SELECT DISTINCT cl.list_id FROM campaign_lists cl JOIN camps k ON (k.id = cl.campaign_id) WHERE NOT k.evergreen
),
lmem AS (
    SELECT sl.list_id, sl.subscriber_id, sl.status AS sl_status, l.optin,
        s.email ~* '@(gmail|googlemail)\.com$' AS is_gmail,
        s.email ~* '@(yahoo|aol|ymail|rocketmail)\.' AS is_yahoo,
        COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') AS lang2
    FROM glists g
    JOIN lists l ON (l.id = g.list_id)
    JOIN subscriber_lists sl ON (sl.list_id = g.list_id)
    JOIN subscribers s ON (s.id = sl.subscriber_id AND s.status != 'blocklisted')
    WHERE s.email ~* '@(gmail|googlemail)\.com$' OR s.email ~* '@(yahoo|aol|ymail|rocketmail)\.'
),
grecip AS (
    SELECT DISTINCT k.id AS campaign_id, m.subscriber_id, m.is_gmail, m.is_yahoo
    FROM camps k
    JOIN campaigns c ON (c.id = k.id)
    JOIN campaign_lists cl ON (cl.campaign_id = k.id)
    JOIN lmem m ON (m.list_id = cl.list_id)
    WHERE NOT k.evergreen AND m.subscriber_id <= c.last_subscriber_id
        AND (CASE WHEN c.type = 'optin' THEN m.sl_status = 'unconfirmed' AND m.optin = 'double'
                  WHEN m.optin = 'double' THEN m.sl_status = 'confirmed'
                  ELSE m.sl_status != 'unsubscribed' END)
        AND (c.attribs->>'lang' IS NULL OR m.lang2 = c.attribs->>'lang')
        -- Fork (integrations GMAIL-GAP-BASE-SPEC D1) -- a DELIVERY reader, so a member the claim recorded
        -- as skipped (any reason, NULL included -- never sent) is no recipient.
        AND NOT EXISTS (SELECT 1 FROM campaign_smart_skips sk
            WHERE sk.campaign_id = k.id AND sk.subscriber_id = m.subscriber_id)
        -- A list row brand_hold_rows returns does not qualify the member (the send path's own rule),
        -- ONLY for a regular campaign -- the function returns nothing for any other type, so an
        -- opt-in campaign on the same list keeps its members. The type test sits inside the NOT
        -- EXISTS so the planner keeps an anti-join.
        AND NOT EXISTS (SELECT 1 FROM gheld bh
            WHERE c.type = 'regular' AND bh.list_id = m.list_id AND bh.subscriber_id = m.subscriber_id)
),
gcnt AS (
    SELECT r.campaign_id,
        COUNT(*) FILTER (WHERE r.is_gmail) AS gmail,
        COUNT(*) FILTER (WHERE r.is_gmail AND v.g) AS gmail_proxy,
        COUNT(*) FILTER (WHERE r.is_yahoo) AS yahoo,
        COUNT(*) FILTER (WHERE r.is_yahoo AND v.y) AS yahoo_proxy
    FROM grecip r
    LEFT JOIN gviews v ON (v.campaign_id = r.campaign_id AND v.subscriber_id = r.subscriber_id)
    GROUP BY r.campaign_id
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
        FROM camps k
        LEFT JOIN gcnt gc ON (gc.campaign_id = k.id)
    ), '[]'::JSON),
    'gap_thresholds', (SELECT doc->'campaignThresholds'->'gmailGap' FROM system_health
        WHERE kind = 'ses' AND doc->'campaignThresholds' ? 'gmailGap' ORDER BY day DESC LIMIT 1)
) AS data;
