-- dev/gapbench/double.sql -- OPTIONAL, loaded after seed.sql to double the broadcasts (213 -> 426)
-- and see how each statement grows with them (integrations GMAIL-GAP-SPEED-SPEC section 0). Copies
-- broadcasts 1-213 to ids 1001-1213 with their lists, skip rows and view rows. Scratch database
-- gapbench only (see seed.sql's header); never the dev database the DB tests use, never production.
\set ON_ERROR_STOP on
SET client_min_messages = warning;
DO $$ BEGIN IF current_database() NOT LIKE 'gapbench%' THEN RAISE EXCEPTION 'gapbench double refused in database %', current_database(); END IF; END $$;
INSERT INTO campaigns (id, uuid, name, subject, from_email, body, attribs, status, type, messenger, last_subscriber_id, evergreen, started_at)
SELECT id + 1000, gen_random_uuid(), name || ' (copy)', subject, from_email, body, attribs, status, type, messenger,
    last_subscriber_id, evergreen, started_at
FROM campaigns WHERE id BETWEEN 1 AND 213;
INSERT INTO campaign_lists (campaign_id, list_id, list_name)
SELECT campaign_id + 1000, list_id, list_name FROM campaign_lists WHERE campaign_id BETWEEN 1 AND 213;
INSERT INTO campaign_smart_skips (campaign_id, subscriber_id, journey_campaign_id, journey_sent_at)
SELECT campaign_id + 1000, subscriber_id, journey_campaign_id, journey_sent_at FROM campaign_smart_skips
WHERE campaign_id BETWEEN 1 AND 213;
INSERT INTO campaign_views (campaign_id, subscriber_id, created_at, client)
SELECT campaign_id + 1000, subscriber_id, created_at, client FROM campaign_views WHERE campaign_id BETWEEN 1 AND 213;
ANALYZE;
SELECT 'campaigns' t, COUNT(*) FROM campaigns UNION ALL SELECT 'campaign_views', COUNT(*) FROM campaign_views;
