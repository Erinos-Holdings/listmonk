-- Fork (utm_campaign frozen at first send, integrations listmonk/CAMPAIGN-GROUP-RENAME-SPEC D8-D12).
-- campaign_utm is written only here. NO COLON IN ANY COMMENT LINE (goyesql tags).

-- name: get-campaign-utm
-- A campaign's frozen utm_campaign, or no row.
SELECT utm_campaign FROM campaign_utm WHERE campaign_id = $1;

-- name: freeze-campaign-utm
-- D9 -- the first freeze wins. $1 campaign id, $2 the standard value. A concurrent or earlier row is
-- kept (ON CONFLICT DO NOTHING); the caller reads the row back in a separate statement so every
-- caller agrees on the stored value.
INSERT INTO campaign_utm (campaign_id, utm_campaign, source) VALUES ($1, $2, 'send')
    ON CONFLICT (campaign_id) DO NOTHING;

-- name: set-campaign-utm
-- D12 -- the admin endpoint's text form. Upserts, overwriting any existing row, with source set.
INSERT INTO campaign_utm (campaign_id, utm_campaign, source) VALUES ($1, $2, 'set')
    ON CONFLICT (campaign_id) DO UPDATE SET utm_campaign = EXCLUDED.utm_campaign, source = 'set', frozen_at = NOW();

-- name: get-unfrozen-campaign-ids
-- D10 -- of the given campaign ids, the ones with no campaign_utm row (one read per claim).
SELECT x.id FROM UNNEST($1::INT[]) AS x(id)
    WHERE NOT EXISTS (SELECT 1 FROM campaign_utm u WHERE u.campaign_id = x.id);
