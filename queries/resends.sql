-- name: get-resend-campaign
-- Fork (full-mailbox retry, integrations listmonk/MAILBOX-FULL-RETRY-SPEC D5/D6/D8/D9). This file
-- holds the statements behind POST /api/campaigns/:id/resend, the send worker's stamp and the unsent
-- read (the campaign list's resent count is get-campaign-stats). A transactional campaign re-sends
-- itself once to a recipient whose bounce the ListmonkBounce Lambda classed as a full mailbox; every
-- "never" of the spec is decided in resend-decide, so no caller can skip one.
-- D5's campaign-level facts for campaign $1 (no row = not_found). The handler turns them into
-- not_eligible / not_transactional; resend-decide re-checks every one of them in its own snapshot.
--   lists      every campaign_lists row (a deleted list leaves a NULL list_id row behind)
--   live_lists the rows whose list still exists
--   transactional the one live list's flag NOW (NULL when not exactly one live list)
SELECT c.id, c.type, c.evergreen, c.status, c.messenger,
    (SELECT COUNT(*) FROM campaign_lists cl WHERE cl.campaign_id = c.id) AS lists,
    (SELECT COUNT(*) FROM campaign_lists cl JOIN lists l ON (l.id = cl.list_id) WHERE cl.campaign_id = c.id) AS live_lists,
    (SELECT BOOL_AND(l.transactional) FROM campaign_lists cl JOIN lists l ON (l.id = cl.list_id)
        WHERE cl.campaign_id = c.id HAVING COUNT(*) = 1) AS transactional
FROM campaigns c WHERE c.id = $1;

-- name: resend-decide
-- D5: ONE statement decides every id and, live, claims the accepted ones. $1 campaign id, $2 the
-- subscriber ids (a repeated id is one id), $3 dry run, $4 requested_by. One row per distinct id:
-- reason '' = accepted (and, live, claimed in campaign_resends by THIS statement), else the FIRST
-- failing rule in D5's order:
--   not_found          no such subscriber
--   no_soft_bounce     (1) no `soft` bounces row for (this campaign, this subscriber) -- the bounce
--                      CLASS is the Lambda's rule (lib/bounce-rules.ts), deliberately not repeated here
--   already_resent     (2) a campaign_resends row exists -- or, live, a concurrent call claimed the id
--                      first (ON CONFLICT DO NOTHING returned nothing): never twice
--   blocklisted        (3)
--   not_subscribed     (4) the broadcast rule on the campaign's one list (next-campaigns' aud CTE):
--                      confirmed on a double opt-in list, else not unsubscribed -- refuses anyone
--                      unsubscribed or held on that list
--   unsubscribed_since (5) an unsubscribed row on ANY list whose updated_at is after the campaign's
--                      started_at (a hold is an unsubscribed row). A NULL updated_at or started_at
--                      counts as "since" (the conservative reading: it refuses)
--   engaged            (6) a campaign_views or link_clicks row for (campaign, subscriber)
-- The campaign CTE repeats get-resend-campaign's eligibility in this statement's snapshot; an
-- ineligible campaign yields NO rows (the handler refuses with not_eligible).
WITH camp AS (
    SELECT c.id, c.started_at, l.id AS list_id, l.optin
    FROM campaigns c
    JOIN campaign_lists cl ON (cl.campaign_id = c.id)
    JOIN lists l ON (l.id = cl.list_id)
    WHERE c.id = $1 AND c.type = 'regular' AND NOT c.evergreen AND c.status = 'finished'
        AND c.messenger = 'email' AND l.transactional = TRUE
        AND (SELECT COUNT(*) FROM campaign_lists x WHERE x.campaign_id = c.id) = 1
),
ids AS (
    SELECT DISTINCT UNNEST($2::INT[]) AS id
),
eval AS (
    SELECT ids.id, (CASE
        WHEN s.id IS NULL THEN 'not_found'
        WHEN NOT EXISTS (SELECT 1 FROM bounces b
            WHERE b.campaign_id = camp.id AND b.subscriber_id = s.id AND b.type = 'soft') THEN 'no_soft_bounce'
        WHEN EXISTS (SELECT 1 FROM campaign_resends r
            WHERE r.campaign_id = camp.id AND r.subscriber_id = s.id) THEN 'already_resent'
        WHEN s.status = 'blocklisted' THEN 'blocklisted'
        WHEN NOT EXISTS (SELECT 1 FROM subscriber_lists sl
            WHERE sl.subscriber_id = s.id AND sl.list_id = camp.list_id
                AND (CASE WHEN camp.optin = 'double' THEN sl.status = 'confirmed' ELSE sl.status != 'unsubscribed' END))
            THEN 'not_subscribed'
        WHEN EXISTS (SELECT 1 FROM subscriber_lists sl
            WHERE sl.subscriber_id = s.id AND sl.status = 'unsubscribed'
                AND COALESCE(sl.updated_at, 'infinity'::TIMESTAMPTZ) > COALESCE(camp.started_at, '-infinity'::TIMESTAMPTZ))
            THEN 'unsubscribed_since'
        WHEN EXISTS (SELECT 1 FROM campaign_views v WHERE v.campaign_id = camp.id AND v.subscriber_id = s.id)
            OR EXISTS (SELECT 1 FROM link_clicks k WHERE k.campaign_id = camp.id AND k.subscriber_id = s.id)
            THEN 'engaged'
        ELSE ''
    END) AS reason
    FROM ids CROSS JOIN camp LEFT JOIN subscribers s ON (s.id = ids.id)
),
ins AS (
    INSERT INTO campaign_resends (campaign_id, subscriber_id, requested_by)
    SELECT $1, e.id, $4 FROM eval e WHERE e.reason = '' AND NOT $3::BOOLEAN
    ON CONFLICT (campaign_id, subscriber_id) DO NOTHING
    RETURNING subscriber_id
)
SELECT e.id,
    (CASE WHEN e.reason = '' AND NOT $3::BOOLEAN AND ins.subscriber_id IS NULL THEN 'already_resent'
        ELSE e.reason END) AS reason
FROM eval e LEFT JOIN ins ON (ins.subscriber_id = e.id)
ORDER BY e.id;

-- name: get-campaign-for-resend
-- D8: the campaign as the send path loads it (next-campaigns' final SELECT) -- campaigns.*, the
-- FROZEN template body first (the template as sent), and its campaign_media attachment ids.
SELECT campaigns.*,
    COALESCE(campaigns.frozen_template_body, templates.body, (SELECT body FROM templates WHERE is_default = true LIMIT 1), '') AS template_body,
    (SELECT ARRAY_AGG(cm.media_id)::INT[] FROM campaign_media cm WHERE cm.campaign_id = campaigns.id AND cm.media_id IS NOT NULL) AS media_id
FROM campaigns
LEFT JOIN templates ON (templates.id = campaigns.template_id)
WHERE campaigns.id = $1;

-- name: mark-resend-attempted
-- D6: the one stamp per claimed row -- sent_at on a successful attempt ($3 NULL), else error = $3.
-- Only an unstamped row is stamped: a row is never re-stamped, retried or deleted.
UPDATE campaign_resends SET
    sent_at = (CASE WHEN $3::TEXT IS NULL THEN NOW() ELSE NULL END),
    error = $3::TEXT
WHERE campaign_id = $1 AND subscriber_id = $2 AND sent_at IS NULL AND error IS NULL;

-- name: get-unsent-resends
-- D9.3: rows claimed in the last 7 days with no sent_at that either carry an error or were claimed
-- over one hour ago (the process died between the claim and the attempt). Never a row with sent_at.
SELECT campaign_id, subscriber_id, claimed_at, error
FROM campaign_resends
WHERE sent_at IS NULL
    AND claimed_at >= NOW() - INTERVAL '7 days'
    AND (error IS NOT NULL OR claimed_at < NOW() - INTERVAL '1 hour')
ORDER BY claimed_at, campaign_id, subscriber_id;
