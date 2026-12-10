-- dev/gapbench/seed.sql -- synthetic, production-sized data for timing get-campaign-gmail-gap
-- (integrations GMAIL-GAP-SPEED-SPEC D3). A dev tool, not a test; CI does not run it.
--
-- SCRATCH DATABASE ONLY. Never the dev database the DB tests use (listmonk-dev), never production.
--   docker exec dev-db-1 psql -U listmonk-dev -d postgres -c 'CREATE DATABASE gapbench'
--   docker exec -i dev-db-1 psql -q -U listmonk-dev -d gapbench < schema.sql
--   docker exec -i dev-db-1 psql -q -U listmonk-dev -d gapbench < dev/gapbench/seed.sql
--   (optional) docker exec -i dev-db-1 psql -q -U listmonk-dev -d gapbench < dev/gapbench/double.sql
-- then python3 dev/gapbench/bench.py (see its header). Drop it after with DROP DATABASE gapbench.
--
-- Sizes follow the live reads of 2026-12-09: 148k subscribers (about 48% Gmail, 19% Yahoo/AOL), the
-- 12 broadcast lists' row counts and held shares (list 23 mostly brand-held), 213 broadcasts over
-- the live 37 (list, language) keys, a few hundred thousand view rows, about 13k skip rows, the hold
-- rule on. Ids 214-220 are the edge campaigns -- a journey, an opt-in campaign on the double opt-in
-- list, a two-list campaign, no language (plus a deleted-list row), a NULL type, no lists, and
-- checkpoint 0. The data is deterministic (gapbench_h, a hash of two integers); only the
-- timestamps are relative to the load time.
\set ON_ERROR_STOP on
SET client_min_messages = warning;
-- Refuse any database whose name does not start with gapbench (a mistyped -d stops here).
DO $$ BEGIN IF current_database() NOT LIKE 'gapbench%' THEN RAISE EXCEPTION 'gapbench seed refused in database %', current_database(); END IF; END $$;

-- gapbench_h is also the marker bench.py checks before it runs (it refuses a database without it).
CREATE OR REPLACE FUNCTION gapbench_h(a BIGINT, b BIGINT) RETURNS INT AS $$
    SELECT (('x' || SUBSTR(MD5(a::TEXT || ':' || b::TEXT), 1, 7))::BIT(28)::INT) % 100000;
$$ LANGUAGE sql IMMUTABLE;

INSERT INTO subscribers (id, uuid, email, name, attribs, status)
SELECT i, gen_random_uuid(),
    'user' || i || '@' || (CASE WHEN gapbench_h(i,1) < 47000 THEN 'gmail.com' WHEN gapbench_h(i,1) < 48300 THEN 'GoogleMail.com'
        WHEN gapbench_h(i,1) < 62000 THEN 'yahoo.com' WHEN gapbench_h(i,1) < 65500 THEN 'aol.com' WHEN gapbench_h(i,1) < 66800 THEN 'ymail.com'
        WHEN gapbench_h(i,1) < 67600 THEN 'yahoo.co.uk' WHEN gapbench_h(i,1) < 80000 THEN 'hotmail.com' WHEN gapbench_h(i,1) < 90000 THEN 'icloud.com'
        ELSE 'example' || (gapbench_h(i,2) % 500) || '.org' END),
    'Name ' || i,
    JSONB_BUILD_OBJECT('lang', (CASE WHEN gapbench_h(i,3) < 55000 THEN 'en' WHEN gapbench_h(i,3) < 58000 THEN 'EN-us' WHEN gapbench_h(i,3) < 70000 THEN 'es'
            WHEN gapbench_h(i,3) < 82000 THEN 'fr' WHEN gapbench_h(i,3) < 90000 THEN 'de' WHEN gapbench_h(i,3) < 98000 THEN 'it' ELSE '' END),
        'shop_links', JSONB_BUILD_OBJECT('curated', JSONB_BUILD_OBJECT('kind', 'creator', 'url', 'https://curatedfor.you/?ref=' || MD5(i::TEXT)),
                                         'younique', JSONB_BUILD_OBJECT('kind', 'founder', 'url', 'https://younique.com/?ref=' || MD5((i+1)::TEXT))),
        'first_name', 'First' || i, 'source', REPEAT('x', 40 + gapbench_h(i,4) % 120)),
    (CASE WHEN gapbench_h(i,5) < 520 THEN 'blocklisted' ELSE 'enabled' END)::subscriber_status
FROM GENERATE_SERIES(1, 148000) i;
SELECT SETVAL('subscribers_id_seq', 148000);

INSERT INTO lists (id, uuid, name, type, optin, tags) VALUES
 (5, gen_random_uuid(), 'Curated Emails', 'private', 'single', '{brand:curated}'),
 (105, gen_random_uuid(), 'CURATED Drop 2', 'private', 'single', '{brand:curated}'),
 (23, gen_random_uuid(), 'Younique Emails', 'private', 'single', '{brand:younique}'),
 (49, gen_random_uuid(), 'YOUNIQUE Re-engage D180', 'private', 'single', '{reengage:23:1,brand:younique}'),
 (16, gen_random_uuid(), 'Shala Emails', 'private', 'single', '{brand:shala}'),
 (32, gen_random_uuid(), 'SHALA Re-engage D180', 'private', 'single', '{reengage:16:1,brand:shala}'),
 (96, gen_random_uuid(), 'SHALA Win-back FR', 'private', 'single', '{winback,brand:shala}'),
 (15, gen_random_uuid(), 'Ruze', 'private', 'single', '{brand:ruze}'),
 (14, gen_random_uuid(), 'BNKD', 'private', 'single', '{brand:bnkd}'),
 (12, gen_random_uuid(), 'JoyBelle', 'private', 'single', '{brand:joybelle}'),
 (7, gen_random_uuid(), 'LIYORA', 'private', 'single', '{brand:liyora}'),
 (6, gen_random_uuid(), 'Thirsty Girl', 'private', 'double', '{brand:thirstygirl}'),
 (200, gen_random_uuid(), 'Curated journey step (sibling, holds)', 'private', 'single', '{brand:curated}'),
 (201, gen_random_uuid(), 'Other brand list', 'private', 'single', '{brand:other}');
SELECT SETVAL('lists_id_seq', 300);

-- size = rows on the list; held = share (per 100000) held; unsub = share plainly unsubscribed.
CREATE TEMP TABLE lsize (list_id INT, size INT, held INT, unsub INT);
INSERT INTO lsize VALUES (5, 23395, 0, 4470), (105, 12171, 0, 1770), (23, 112639, 88000, 1360), (49, 72424, 0, 3),
 (16, 5737, 54700, 3100), (32, 3140, 0, 0), (96, 157, 0, 600), (15, 2534, 2200, 8200), (14, 1539, 0, 8300),
 (12, 766, 0, 5100), (7, 1825, 770, 3070), (6, 2632, 0, 8900), (200, 6000, 30000, 1000), (201, 40000, 0, 2000);
INSERT INTO subscriber_lists (subscriber_id, list_id, status, meta)
SELECT s.id, z.list_id,
    (CASE WHEN gapbench_h(s.id, z.list_id + 2000) < z.held + z.unsub THEN 'unsubscribed'
          WHEN z.list_id = 6 AND gapbench_h(s.id, z.list_id + 3000) < 4000 THEN 'unconfirmed' ELSE 'confirmed' END)::subscription_status,
    (CASE WHEN gapbench_h(s.id, z.list_id + 2000) < z.held THEN '{"hold": {"reason": "sunset", "at": "2026-11-01T00:00:00Z"}}' ELSE '{}' END)::JSONB
FROM lsize z JOIN subscribers s ON (gapbench_h(s.id, z.list_id + 1000) < (z.size::BIGINT * 100000 / 148000));

INSERT INTO settings (key, value) VALUES ('app.brand_hold_scope', 'true')
    ON CONFLICT (key) DO UPDATE SET value = 'true';

-- 213 broadcasts over the live 37 (list, language) keys (ids 1-213).
CREATE TEMP TABLE ckey (list_id INT, lang TEXT, n INT);
INSERT INTO ckey VALUES (6,'en',19),(15,'en',15),(14,'en',11),(12,'en',10),(12,'es',10),(12,'fr',10),(12,'de',10),
 (5,'en',9),(5,'es',9),(5,'fr',9),(5,'de',9),(5,'it',9),(12,'it',8),(23,'en',7),(23,'fr',7),(23,'it',7),(23,'es',7),(23,'de',7),
 (16,'en',4),(7,'en',4),(16,'fr',3),(7,'es',3),(7,'fr',3),(7,'de',3),(7,'it',3),(105,'en',2),(105,'es',2),(105,'fr',2),(105,'de',2),(105,'it',2),
 (49,'en',1),(49,'fr',1),(49,'de',1),(49,'es',1),(49,'it',1),(32,'fr',1),(96,'fr',1);
CREATE TEMP TABLE cplan AS
    SELECT ROW_NUMBER() OVER (ORDER BY k.list_id, k.lang, g)::INT AS id, k.list_id, k.lang, g
    FROM ckey k, GENERATE_SERIES(1, k.n) g;
INSERT INTO campaigns (id, uuid, name, subject, from_email, body, attribs, status, type, messenger, last_subscriber_id, evergreen, started_at)
SELECT id, gen_random_uuid(), 'Broadcast ' || id, 's', 'a@b.c', 'body', JSONB_BUILD_OBJECT('lang', lang), 'finished', 'regular', 'email',
    -- most reach the end of the table; every fourth was sent earlier (a lower checkpoint), one in ten was cancelled midway.
    (CASE WHEN id % 10 = 0 THEN 60000 + id * 97 WHEN id % 4 = 0 THEN 148000 - id * 211 ELSE 148000 END), FALSE,
    NOW() - (id || ' hours')::INTERVAL
FROM cplan;
INSERT INTO campaign_lists (campaign_id, list_id, list_name) SELECT id, list_id, '' FROM cplan;

-- The edge campaigns (ids 214-220).
INSERT INTO campaigns (id, uuid, name, subject, from_email, body, attribs, status, type, messenger, last_subscriber_id, evergreen, started_at) VALUES
 (214, gen_random_uuid(), 'Journey', 's', 'a@b.c', 'body', '{"lang":"en"}', 'running', 'regular', 'email', 0, TRUE, NOW()),
 (215, gen_random_uuid(), 'Opt-in', 's', 'a@b.c', 'body', '{}', 'finished', 'optin', 'email', 148000, FALSE, NOW()),
 (216, gen_random_uuid(), 'Two lists', 's', 'a@b.c', 'body', '{"lang":"en"}', 'finished', 'regular', 'email', 140000, FALSE, NOW()),
 (217, gen_random_uuid(), 'No language', 's', 'a@b.c', 'body', '{}', 'finished', 'regular', 'email', 148000, FALSE, NOW()),
 (218, gen_random_uuid(), 'NULL type', 's', 'a@b.c', 'body', '{"lang":"en"}', 'finished', NULL, 'email', 148000, FALSE, NOW()),
 (219, gen_random_uuid(), 'No lists', 's', 'a@b.c', 'body', '{}', 'finished', 'regular', 'email', 148000, FALSE, NOW()),
 (220, gen_random_uuid(), 'Checkpoint 0', 's', 'a@b.c', 'body', '{"lang":"en"}', 'cancelled', 'regular', 'email', 0, FALSE, NOW());
-- 217 also carries a deleted list (list_id NULL, as ON DELETE SET NULL leaves it).
INSERT INTO campaign_lists (campaign_id, list_id, list_name) VALUES (214, 5, ''), (215, 6, ''), (216, 5, ''), (216, 15, ''),
 (217, NULL, 'deleted list'), (217, 5, ''), (218, 5, ''), (220, 5, '');
SELECT SETVAL('campaigns_id_seq', 2000);

-- Skips: about 3% of the audience of every third campaign on lists 5, 6, 7, 12, 15 (and of the edge
-- campaigns 216-220 on them -- the NULL type's, and checkpoint 0's, which are all above it), a few
-- of them for members who are no longer in the base.
INSERT INTO campaign_smart_skips (campaign_id, subscriber_id, journey_campaign_id, journey_sent_at)
SELECT c.id, sl.subscriber_id, 214, NOW()
FROM campaigns c JOIN campaign_lists cl ON (cl.campaign_id = c.id) JOIN subscriber_lists sl ON (sl.list_id = cl.list_id)
WHERE cl.list_id IN (5, 6, 7, 12, 15) AND (c.id % 3 = 0 OR c.id >= 216) AND gapbench_h(sl.subscriber_id, c.id) < 3000
ON CONFLICT DO NOTHING;

-- Views: 37% of each campaign's language audience viewed, 1-3 rows each. A Gmail member's view is
-- a gmail-proxy fetch 16% of the time, a Yahoo member's a yahoo fetch 13% of the time; the rest are
-- other clients. A few views have no subscriber, and a few are by people outside the base.
INSERT INTO campaign_views (campaign_id, subscriber_id, created_at, client)
SELECT c.id, (CASE WHEN gapbench_h(s.id, c.id + 7000) < 300 THEN NULL ELSE s.id END),
    NOW() - ((gapbench_h(s.id, c.id + 8000) % 1400) || ' hours')::INTERVAL,
    (CASE WHEN s.email ~* '@(gmail|googlemail)\.com$' AND gapbench_h(s.id, c.id + 9000) < 16000 + r * 20000 THEN 'gmail-proxy'
          WHEN s.email ~* '@(yahoo|aol|ymail|rocketmail)\.' AND gapbench_h(s.id, c.id + 9000) < 13000 + r * 20000 THEN 'yahoo'
          WHEN gapbench_h(s.id, c.id + 9500 + r) < 40000 THEN 'apple-proxy' WHEN gapbench_h(s.id, c.id + 9500 + r) < 70000 THEN 'outlook' ELSE NULL END)
FROM campaigns c JOIN campaign_lists cl ON (cl.campaign_id = c.id)
JOIN subscriber_lists sl ON (sl.list_id = cl.list_id)
JOIN subscribers s ON (s.id = sl.subscriber_id)
CROSS JOIN GENERATE_SERIES(0, 2) r
WHERE NOT c.evergreen AND c.id <= 217 AND gapbench_h(s.id, c.id + 6000) < 37000 AND (r = 0 OR gapbench_h(s.id, c.id + 6500 + r) < 50000)
    AND (c.attribs->>'lang' IS NULL OR COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') = c.attribs->>'lang'
         OR gapbench_h(s.id, c.id + 6900) < 500)
    AND (sl.status != 'unsubscribed' OR gapbench_h(s.id, c.id + 6950) < 2000);
-- 218-220: a gmail-proxy view by every 40th subscriber up to 59960 (members and non-members; for
-- 219, which has no lists, all non-members; for 220, all above its checkpoint).
INSERT INTO campaign_views (campaign_id, subscriber_id, created_at, client)
SELECT c, g * 40, NOW(), 'gmail-proxy' FROM UNNEST(ARRAY[218, 219, 220]) c, GENERATE_SERIES(1, 1499) g;

INSERT INTO system_health (kind, day, status, doc) VALUES ('ses', CURRENT_DATE, 'ok', '{"campaignThresholds": {"gmailGap": {"warn": 0.9, "red": 0.5, "minControl": 200}}}');
ANALYZE;
SELECT 'subscribers' t, COUNT(*) FROM subscribers UNION ALL SELECT 'subscriber_lists', COUNT(*) FROM subscriber_lists
UNION ALL SELECT 'campaign_views', COUNT(*) FROM campaign_views UNION ALL SELECT 'skips', COUNT(*) FROM campaign_smart_skips
UNION ALL SELECT 'campaigns', COUNT(*) FROM campaigns;
