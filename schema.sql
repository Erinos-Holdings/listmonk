DROP TYPE IF EXISTS list_type CASCADE; CREATE TYPE list_type AS ENUM ('public', 'private', 'temporary');
DROP TYPE IF EXISTS list_optin CASCADE; CREATE TYPE list_optin AS ENUM ('single', 'double');
DROP TYPE IF EXISTS list_status CASCADE; CREATE TYPE list_status AS ENUM ('active', 'archived');
DROP TYPE IF EXISTS subscriber_status CASCADE; CREATE TYPE subscriber_status AS ENUM ('enabled', 'disabled', 'blocklisted');
DROP TYPE IF EXISTS subscription_status CASCADE; CREATE TYPE subscription_status AS ENUM ('unconfirmed', 'confirmed', 'unsubscribed');
DROP TYPE IF EXISTS campaign_status CASCADE; CREATE TYPE campaign_status AS ENUM ('draft', 'running', 'scheduled', 'paused', 'cancelled', 'finished');
DROP TYPE IF EXISTS campaign_type CASCADE; CREATE TYPE campaign_type AS ENUM ('regular', 'optin');
DROP TYPE IF EXISTS content_type CASCADE; CREATE TYPE content_type AS ENUM ('richtext', 'html', 'plain', 'markdown', 'visual');
DROP TYPE IF EXISTS bounce_type CASCADE; CREATE TYPE bounce_type AS ENUM ('soft', 'hard', 'complaint');
DROP TYPE IF EXISTS template_type CASCADE; CREATE TYPE template_type AS ENUM ('campaign', 'campaign_visual', 'tx');
DROP TYPE IF EXISTS user_type CASCADE; CREATE TYPE user_type AS ENUM ('user', 'api');
DROP TYPE IF EXISTS user_status CASCADE; CREATE TYPE user_status AS ENUM ('enabled', 'disabled');
DROP TYPE IF EXISTS role_type CASCADE; CREATE TYPE role_type AS ENUM ('user', 'list');
DROP TYPE IF EXISTS twofa_type CASCADE; CREATE TYPE twofa_type AS ENUM ('none', 'totp');

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- subscribers
DROP TABLE IF EXISTS subscribers CASCADE;
CREATE TABLE subscribers (
    id              SERIAL PRIMARY KEY,
    uuid uuid       NOT NULL UNIQUE,
    email           TEXT NOT NULL UNIQUE,
    name            TEXT NOT NULL,
    attribs         JSONB NOT NULL DEFAULT '{}',
    status          subscriber_status NOT NULL DEFAULT 'enabled',

    created_at      TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at      TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);
DROP INDEX IF EXISTS idx_subs_email; CREATE UNIQUE INDEX idx_subs_email ON subscribers(LOWER(email));
DROP INDEX IF EXISTS idx_subs_status; CREATE INDEX idx_subs_status ON subscribers(status);
DROP INDEX IF EXISTS idx_subs_id_status; CREATE INDEX idx_subs_id_status ON subscribers(id, status);
DROP INDEX IF EXISTS idx_subs_created_at; CREATE INDEX idx_subs_created_at ON subscribers(created_at);
DROP INDEX IF EXISTS idx_subs_updated_at; CREATE INDEX idx_subs_updated_at ON subscribers(updated_at);

-- lists
DROP TABLE IF EXISTS lists CASCADE;
CREATE TABLE lists (
    id              SERIAL PRIMARY KEY,
    uuid            uuid NOT NULL UNIQUE,
    name            TEXT NOT NULL,
    type            list_type NOT NULL,
    optin           list_optin NOT NULL DEFAULT 'single',
    status          list_status NOT NULL DEFAULT 'active',
    tags            VARCHAR(100)[],
    description     TEXT NOT NULL DEFAULT '',

    created_at      TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at      TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);
DROP INDEX IF EXISTS idx_lists_type; CREATE INDEX idx_lists_type ON lists(type);
DROP INDEX IF EXISTS idx_lists_optin; CREATE INDEX idx_lists_optin ON lists(optin);
DROP INDEX IF EXISTS idx_lists_status; CREATE INDEX idx_lists_status ON lists(status);
DROP INDEX IF EXISTS idx_lists_name; CREATE INDEX idx_lists_name ON lists(name);
DROP INDEX IF EXISTS idx_lists_created_at; CREATE INDEX idx_lists_created_at ON lists(created_at);
DROP INDEX IF EXISTS idx_lists_updated_at; CREATE INDEX idx_lists_updated_at ON lists(updated_at);


DROP TABLE IF EXISTS subscriber_lists CASCADE;
CREATE TABLE subscriber_lists (
    subscriber_id      INTEGER REFERENCES subscribers(id) ON DELETE CASCADE ON UPDATE CASCADE,
    list_id            INTEGER NULL REFERENCES lists(id) ON DELETE CASCADE ON UPDATE CASCADE,
    meta               JSONB NOT NULL DEFAULT '{}',
    status             subscription_status NOT NULL DEFAULT 'unconfirmed',

    created_at         TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at         TIMESTAMP WITH TIME ZONE DEFAULT NOW(),

    -- Fork (erinos evergreen campaigns): when this row last transitioned INTO
    -- 'confirmed' (trigger below). NULL = never confirmed, or confirmed under the
    -- listmonk.backfill session setting (bulk import / replay of people who are
    -- not new) — never eligible for an evergreen send.
    confirmed_at       TIMESTAMP WITH TIME ZONE NULL,

    PRIMARY KEY(subscriber_id, list_id)
);
DROP INDEX IF EXISTS idx_sub_lists_sub_id; CREATE INDEX idx_sub_lists_sub_id ON subscriber_lists(subscriber_id);
DROP INDEX IF EXISTS idx_sub_lists_list_id; CREATE INDEX idx_sub_lists_list_id ON subscriber_lists(list_id);
DROP INDEX IF EXISTS idx_sub_lists_confirmed_at; CREATE INDEX idx_sub_lists_confirmed_at ON subscriber_lists(list_id, confirmed_at) WHERE confirmed_at IS NOT NULL;

-- Fork (erinos evergreen campaigns): stamp confirmed_at only on the transition into
-- 'confirmed' — never on an overwrite of an already-confirmed row (CSV re-import,
-- bulk add) and never while listmonk.backfill = 'true' for the transaction.
CREATE OR REPLACE FUNCTION subscriber_lists_stamp_confirmed_at() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.status = 'confirmed'
        AND (TG_OP = 'INSERT' OR OLD.status IS DISTINCT FROM 'confirmed')
        AND COALESCE(current_setting('listmonk.backfill', true), '') <> 'true' THEN
        NEW.confirmed_at := NOW();
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS subscriber_lists_confirmed_at ON subscriber_lists;
CREATE TRIGGER subscriber_lists_confirmed_at
    BEFORE INSERT OR UPDATE OF status ON subscriber_lists
    FOR EACH ROW EXECUTE FUNCTION subscriber_lists_stamp_confirmed_at();
DROP INDEX IF EXISTS idx_sub_lists_status; CREATE INDEX idx_sub_lists_status ON subscriber_lists(status);

-- Fork (holds): a hold is status 'unsubscribed' + meta.hold on a non-blocklisted subscriber.
-- A real status change releases it (meta.hold -> meta.hold_released) and bumps updated_at;
-- the unsubscribe queries release it explicitly on an already-unsubscribed row. Mirrors
-- internal/migrations/v6.2.10.go.
CREATE OR REPLACE FUNCTION subscriber_lists_release_hold(meta JSONB, rel_to TEXT) RETURNS JSONB AS $$
    SELECT CASE WHEN meta ? 'hold'
        THEN (meta - 'hold') || JSONB_BUILD_OBJECT('hold_released', JSONB_BUILD_OBJECT(
            'at', TO_CHAR(NOW() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
            'to', rel_to,
            'hold', meta->'hold'))
        ELSE meta END;
$$ LANGUAGE sql STABLE;

CREATE OR REPLACE FUNCTION subscriber_lists_hold_release() RETURNS TRIGGER AS $$
BEGIN
    IF OLD.status IS DISTINCT FROM NEW.status AND OLD.meta ? 'hold' AND NEW.meta ? 'hold' THEN
        NEW.meta := subscriber_lists_release_hold(NEW.meta, NEW.status::TEXT);
        NEW.updated_at := NOW();
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS subscriber_lists_hold_release ON subscriber_lists;
CREATE TRIGGER subscriber_lists_hold_release
    BEFORE UPDATE OF status ON subscriber_lists
    FOR EACH ROW EXECUTE FUNCTION subscriber_lists_hold_release();

-- templates
DROP TABLE IF EXISTS templates CASCADE;
CREATE TABLE templates (
    id              SERIAL PRIMARY KEY,
    name            TEXT NOT NULL,
    type            template_type NOT NULL DEFAULT 'campaign',
    subject         TEXT NOT NULL,
    body            TEXT NOT NULL,
    body_source     TEXT NULL,
    is_default      BOOLEAN NOT NULL DEFAULT false,
    -- Fork (editor polish, EDITOR-POLISH-SPEC D4): the Templates form's "Brand swatches"
    -- dropdown selection. Editor-only metadata (swatches + rebrand-sweep provenance) — does
    -- not feed campaign brand derivation. '' means no brand.
    brand           TEXT NOT NULL DEFAULT '',
    -- Fork (list grid, LIST-GRID-SPEC D12, v6.2.11): the language the template's body is written
    -- in, one of models.CampaignLangs. Importing a visual template sets the campaign's language.
    lang            TEXT NOT NULL DEFAULT 'en',

    created_at      TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at      TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);
CREATE UNIQUE INDEX ON templates (is_default) WHERE is_default = true;


-- campaigns
DROP TABLE IF EXISTS campaigns CASCADE;
CREATE TABLE campaigns (
    id               SERIAL PRIMARY KEY,
    uuid uuid        NOT NULL UNIQUE,
    name             TEXT NOT NULL,
    subject          TEXT NOT NULL,
    from_email       TEXT NOT NULL,
    body             TEXT NOT NULL,
    body_source      TEXT NULL,
    altbody          TEXT NULL,
    content_type     content_type NOT NULL DEFAULT 'richtext',
    send_at          TIMESTAMP WITH TIME ZONE,
    headers          JSONB NOT NULL DEFAULT '[]',
    attribs          JSONB NOT NULL DEFAULT '{}',
    status           campaign_status NOT NULL DEFAULT 'draft',
    tags             VARCHAR(100)[],

    -- The subscription statuses of subscribers to which a campaign will be sent.
    -- For opt-in campaigns, this will be 'unsubscribed'.
    type campaign_type DEFAULT 'regular',

    -- The ID of the messenger backend used to send this campaign.
    messenger        TEXT NOT NULL,
    template_id      INTEGER REFERENCES templates(id) ON DELETE SET NULL,

    -- Progress and stats.
    to_send            INT NOT NULL DEFAULT 0,
    sent               INT NOT NULL DEFAULT 0,
    max_subscriber_id  INT NOT NULL DEFAULT 0,
    last_subscriber_id INT NOT NULL DEFAULT 0,

    -- Publishing.
    archive             BOOLEAN NOT NULL DEFAULT false,
    archive_slug        TEXT NULL UNIQUE,
    archive_template_id INTEGER REFERENCES templates(id) ON DELETE SET NULL,
    archive_meta        JSONB NOT NULL DEFAULT '{}',

    started_at       TIMESTAMP WITH TIME ZONE,
    created_at       TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at       TIMESTAMP WITH TIME ZONE DEFAULT NOW(),

    -- Fork (erinos template freeze): the resolved template body snapshotted on the
    -- campaign's first transition to 'running'. NULL = never ran (render the live
    -- template). Set once, never overwritten (pause/resume keeps the original).
    frozen_template_body TEXT NULL,

    -- Fork (erinos evergreen campaigns): once started, an evergreen campaign never
    -- finishes and keeps sending to subscribers who join its target list after
    -- started_at (the watermark), send_delay_secs after they join. The three
    -- nullable columns below are RESERVED for step chaining and A/B variants.
    -- See internal/migrations/v6.2.2.go and queries/evergreen.sql.
    evergreen          BOOLEAN NOT NULL DEFAULT false,
    send_delay_secs    BIGINT NOT NULL DEFAULT 0,
    parent_campaign_id INTEGER NULL REFERENCES campaigns(id) ON DELETE SET NULL,
    variant_group_id   UUID NULL,
    variant_index      INTEGER NULL
);
DROP INDEX IF EXISTS idx_camps_status; CREATE INDEX idx_camps_status ON campaigns(status);

-- Fork (erinos evergreen campaigns): per-(campaign, subscriber) send history. A row is
-- CLAIMED when the eligibility query fetches the subscriber (claimed_at) and marked
-- SENT when the worker's delivery attempt SUCCEEDS or fails only after the message data
-- was handed to the server (sent_at -- the server may have accepted it, so the claim is
-- consumed rather than risk a duplicate). A claim that is dropped unattempted
-- (pause/cancel while queued) is DELETED by the worker; a claim whose message exhausted
-- the SMTP pool's attempts before its data was accepted is left unmarked and recorded in
-- campaign_send_failures (SEND-RETRY-SPEC I8), so like a claim older than one hour with
-- no attempt (process died mid-batch) it is ignored by the eligibility query after an
-- hour and the subscriber becomes eligible again. Fails toward one late send, never
-- toward a double send. Nothing else updates or deletes rows. No FK to subscribers on purpose — a
-- deleted-and-recreated subscriber is a new id.
CREATE TABLE IF NOT EXISTS campaign_sends (
    campaign_id   INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE ON UPDATE CASCADE,
    subscriber_id INTEGER NOT NULL,
    claimed_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    sent_at       TIMESTAMP WITH TIME ZONE NULL
);
DROP INDEX IF EXISTS idx_campaign_sends_camp_sub; CREATE INDEX idx_campaign_sends_camp_sub ON campaign_sends(campaign_id, subscriber_id, claimed_at DESC);
DROP INDEX IF EXISTS idx_campaign_sends_sub_camp; CREATE INDEX idx_campaign_sends_sub_camp ON campaign_sends(subscriber_id, campaign_id);
-- Fork (send retry, SEND-RETRY-SPEC D5): recipients a campaign could not reach. Written by
-- the manager when a message exhausts the SMTP pool's attempts (stage 'send'), fails after
-- its data reached the server so it may have been delivered (stage 'send-unconfirmed'), or
-- fails to render (stage 'render'). Append-only; the recovery list behind a sent < to_send shortfall.
-- No FK to subscribers on purpose (the email column keeps the record useful after a delete).
CREATE TABLE IF NOT EXISTS campaign_send_failures (
    id            BIGSERIAL PRIMARY KEY,
    campaign_id   INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE ON UPDATE CASCADE,
    subscriber_id INTEGER NOT NULL,
    email         TEXT NOT NULL,
    stage         TEXT NOT NULL,
    error         TEXT NOT NULL,
    created_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
DROP INDEX IF EXISTS idx_campaign_send_failures_camp; CREATE INDEX idx_campaign_send_failures_camp ON campaign_send_failures(campaign_id, created_at DESC);

DROP INDEX IF EXISTS idx_camps_name; CREATE INDEX idx_camps_name ON campaigns(name);
DROP INDEX IF EXISTS idx_camps_created_at; CREATE INDEX idx_camps_created_at ON campaigns(created_at);
DROP INDEX IF EXISTS idx_camps_updated_at; CREATE INDEX idx_camps_updated_at ON campaigns(updated_at);


DROP TABLE IF EXISTS campaign_lists CASCADE;
CREATE TABLE campaign_lists (
    id           BIGSERIAL PRIMARY KEY,
    campaign_id  INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE ON UPDATE CASCADE,

    -- Lists may be deleted, so list_id is nullable
    -- and a copy of the original list name is maintained here.
    list_id      INTEGER NULL REFERENCES lists(id) ON DELETE SET NULL ON UPDATE CASCADE,
    list_name    TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX ON campaign_lists (campaign_id, list_id);
DROP INDEX IF EXISTS idx_camp_lists_camp_id; CREATE INDEX idx_camp_lists_camp_id ON campaign_lists(campaign_id);
DROP INDEX IF EXISTS idx_camp_lists_list_id; CREATE INDEX idx_camp_lists_list_id ON campaign_lists(list_id);

DROP TABLE IF EXISTS campaign_views CASCADE;
CREATE TABLE campaign_views (
    id               BIGSERIAL PRIMARY KEY,
    campaign_id      INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE ON UPDATE CASCADE,

    -- Subscribers may be deleted, but the view counts should remain.
    subscriber_id    INTEGER NULL REFERENCES subscribers(id) ON DELETE SET NULL ON UPDATE CASCADE,
    created_at       TIMESTAMP WITH TIME ZONE DEFAULT NOW(),

    -- Fork (location stats, v6.2.16) -- ISO 3166-1 alpha-2 from CloudFront-Viewer-Country; NULL = unknown. Never an IP.
    country          CHAR(2) NULL,

    -- Fork (client stats, v6.2.19) -- closed-vocabulary email-client token classified from the User-Agent; NULL = unknown. Never the raw UA.
    client           TEXT NULL
);
DROP INDEX IF EXISTS idx_views_camp_id; CREATE INDEX idx_views_camp_id ON campaign_views(campaign_id);
DROP INDEX IF EXISTS idx_views_subscriber_id; CREATE INDEX idx_views_subscriber_id ON campaign_views(subscriber_id);
DROP INDEX IF EXISTS idx_views_date; CREATE INDEX idx_views_date ON campaign_views(created_at);

-- media
DROP TABLE IF EXISTS media CASCADE;
CREATE TABLE media (
    id               SERIAL PRIMARY KEY,
    uuid uuid        NOT NULL UNIQUE,
    provider         TEXT NOT NULL DEFAULT '',
    filename         TEXT NOT NULL,
    content_type     TEXT NOT NULL DEFAULT 'application/octet-stream',
    thumb            TEXT NOT NULL,
    meta             JSONB NOT NULL DEFAULT '{}',
    -- Fork (media tags, v6.2.9). Bare lowercase slugs; empty = untagged.
    tags             VARCHAR(100)[] NOT NULL DEFAULT '{}',
    created_at       TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);
DROP INDEX IF EXISTS idx_media_filename; CREATE INDEX idx_media_filename ON media(provider, filename);
DROP INDEX IF EXISTS idx_media_tags; CREATE INDEX idx_media_tags ON media USING GIN(tags);

-- campaign_media
DROP TABLE IF EXISTS campaign_media CASCADE;
CREATE TABLE campaign_media (
    campaign_id  INTEGER REFERENCES campaigns(id) ON DELETE CASCADE ON UPDATE CASCADE,

    -- Media items may be deleted, so media_id is nullable
    -- and a copy of the original name is maintained here.
    media_id     INTEGER NULL REFERENCES media(id) ON DELETE SET NULL ON UPDATE CASCADE,

    filename     TEXT NOT NULL DEFAULT ''
);
DROP INDEX IF EXISTS idx_camp_media_id; CREATE UNIQUE INDEX idx_camp_media_id ON campaign_media (campaign_id, media_id);
DROP INDEX IF EXISTS idx_camp_media_camp_id; CREATE INDEX idx_camp_media_camp_id ON campaign_media(campaign_id);


-- links
DROP TABLE IF EXISTS links CASCADE;
CREATE TABLE links (
    id               SERIAL PRIMARY KEY,
    uuid uuid        NOT NULL UNIQUE,
    url              TEXT NOT NULL UNIQUE,
    created_at       TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

DROP TABLE IF EXISTS link_clicks CASCADE;
CREATE TABLE link_clicks (
    id               BIGSERIAL PRIMARY KEY,
    campaign_id      INTEGER NULL REFERENCES campaigns(id) ON DELETE CASCADE ON UPDATE CASCADE,
    link_id          INTEGER NOT NULL REFERENCES links(id) ON DELETE CASCADE ON UPDATE CASCADE,

    -- Subscribers may be deleted, but the link counts should remain.
    subscriber_id    INTEGER NULL REFERENCES subscribers(id) ON DELETE SET NULL ON UPDATE CASCADE,
    created_at       TIMESTAMP WITH TIME ZONE DEFAULT NOW(),

    -- Fork (location stats, v6.2.16) -- ISO 3166-1 alpha-2 from CloudFront-Viewer-Country; NULL = unknown. Never an IP.
    country          CHAR(2) NULL,

    -- Fork (client stats, v6.2.19) -- closed-vocabulary email-client token classified from the User-Agent; NULL = unknown. Never the raw UA.
    client           TEXT NULL
);
DROP INDEX IF EXISTS idx_clicks_camp_id; CREATE INDEX idx_clicks_camp_id ON link_clicks(campaign_id);
DROP INDEX IF EXISTS idx_clicks_link_id; CREATE INDEX idx_clicks_link_id ON link_clicks(link_id);
DROP INDEX IF EXISTS idx_clicks_sub_id; CREATE INDEX idx_clicks_sub_id ON link_clicks(subscriber_id);
DROP INDEX IF EXISTS idx_clicks_date; CREATE INDEX idx_clicks_date ON link_clicks(created_at);

-- settings
DROP TABLE IF EXISTS settings CASCADE;
CREATE TABLE settings (
    key             TEXT NOT NULL UNIQUE,
    value           JSONB NOT NULL DEFAULT '{}',
    updated_at      TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);
DROP INDEX IF EXISTS idx_settings_key; CREATE INDEX idx_settings_key ON settings(key);
INSERT INTO settings (key, value) VALUES
    ('app.site_name', '"Mailing list"'),
    ('app.root_url', '"http://localhost:9000"'),
    ('app.favicon_url', '""'),
    ('app.from_email', '"listmonk <noreply@listmonk.yoursite.com>"'),
    ('app.logo_url', '""'),
    ('app.concurrency', '10'),
    ('app.message_rate', '10'),
    ('app.batch_size', '1000'),
    ('app.max_send_errors', '1000'),
    ('app.message_sliding_window', 'false'),
    ('app.message_sliding_window_duration', '"1h"'),
    ('app.message_sliding_window_rate', '10000'),
    ('app.cache_slow_queries', 'false'),
    ('app.cache_slow_queries_interval', '"0 3 * * *"'),
    ('app.enable_public_archive', 'true'),
    ('app.enable_public_subscription_page', 'true'),
    ('app.show_optin_page', 'true'),
    ('app.enable_public_archive_rss_content', 'true'),
    ('app.send_optin_confirmation', 'true'),
    ('app.check_updates', 'true'),
    ('app.evergreen_enable', 'false'),
    ('app.lang_enable', 'false'),
    ('app.required_footer_markers', '[]'),
    ('app.import_presets', '[]'),
    ('app.link_fallback_url', '"https://curatedfor.you"'),
    ('app.utm_enable', 'true'),
    ('app.utm_hosts', '["curatedfor.you","curatedby.you"]'),
    ('app.utm_params', '{"utm_source":"listmonk","utm_medium":"email","utm_campaign":"{{ .Campaign.Name }}","utm_content":"{{ .Campaign.ID }}"}'),
    ('app.review_url', '""'),
    ('app.review_hmac_secret', '""'),
    ('app.health_refresh_url', '""'),
    ('app.health_refresh_hmac_secret', '""'),
    ('app.notify_emails', '[]'),
    ('app.lang', '"en"'),
    ('privacy.individual_tracking', 'false'),
    ('privacy.disable_tracking', 'false'),
    ('privacy.unsubscribe_header', 'true'),
    ('privacy.allow_blocklist', 'true'),
    ('privacy.allow_export', 'true'),
    ('privacy.allow_wipe', 'true'),
    ('privacy.allow_preferences', 'true'),
    ('privacy.exportable', '["profile", "subscriptions", "campaign_views", "link_clicks"]'),
    ('privacy.domain_blocklist', '[]'),
    ('privacy.domain_allowlist', '[]'),
    ('privacy.record_optin_ip', 'false'),
    ('security.captcha', '{"altcha": {"enabled": false, "complexity": 300000}, "hcaptcha": {"enabled": false, "key": "", "secret": ""}}'),
    ('security.oidc', '{"enabled": false, "provider_url": "", "provider_name": "", "client_id": "", "client_secret": "", "auto_create_users": false, "default_user_role_id": null, "default_list_role_id": null}'),
    ('security.trusted_urls', '[]'),
    ('security.require_twofa', 'false'),
    ('upload.provider', '"filesystem"'),
    ('upload.max_file_size', '5000'),
    ('upload.extensions', '["jpg","jpeg","png","gif","svg","*"]'),
    ('upload.filesystem.upload_path', '"uploads"'),
    ('upload.filesystem.upload_uri', '"/uploads"'),
    ('upload.s3.url', '"https://ap-south-1.s3.amazonaws.com"'),
    ('upload.s3.public_url', '""'),
    ('upload.s3.aws_access_key_id', '""'),
    ('upload.s3.aws_secret_access_key', '""'),
    ('upload.s3.aws_default_region', '"ap-south-1"'),
    ('upload.s3.bucket', '""'),
    ('upload.s3.bucket_domain', '""'),
    ('upload.s3.bucket_path', '"/"'),
    ('upload.s3.bucket_type', '"public"'),
    ('upload.s3.expiry', '"167h"'),
    ('smtp',
        '[{"enabled":true, "host":"smtp.yoursite.com","port":25,"auth_protocol":"cram","username":"username","password":"password","hello_hostname":"","max_conns":10,"idle_timeout":"15s","wait_timeout":"5s","max_msg_retries":2,"msg_retry_delay":"10ms","tls_type":"STARTTLS","tls_skip_verify":false,"email_headers":[], "from_addresses":[]},
          {"enabled":false, "host":"smtp.gmail.com","port":465,"auth_protocol":"login","username":"username@gmail.com","password":"password","hello_hostname":"","max_conns":10,"idle_timeout":"15s","wait_timeout":"5s","max_msg_retries":2,"msg_retry_delay":"10ms","tls_type":"TLS","tls_skip_verify":false,"email_headers":[], "from_addresses":[]}]'),
    ('messengers', '[]'),
    ('bounce.enabled', 'false'),
    ('bounce.webhooks_enabled', 'false'),
    ('bounce.actions', '{"soft": {"count": 2, "action": "none"}, "hard": {"count": 1, "action": "blocklist"}, "complaint" : {"count": 1, "action": "blocklist"}}'),
    ('bounce.ses_enabled', 'false'),
    ('bounce.azure', '{"enabled": false, "shared_secret": "", "shared_secret_header": ""}'),
    ('bounce.sendgrid_enabled', 'false'),
    ('bounce.sendgrid_key', '""'),
    ('bounce.postmark', '{"enabled": false, "username": "", "password": ""}'),
    ('bounce.forwardemail', '{"enabled": false, "key": ""}'),
    ('bounce.lettermint', '{"enabled": false, "key": ""}'),
    ('bounce.mailboxes',
        '[{"enabled":false, "type": "pop", "host":"pop.yoursite.com","port":995,"auth_protocol":"userpass","username":"username","password":"password","return_path": "bounce@listmonk.yoursite.com","scan_interval":"15m","tls_enabled":true,"tls_skip_verify":false}]'),
    ('appearance.admin.custom_css', '""'),
    ('appearance.admin.custom_js', '""'),
    ('appearance.public.custom_css', '""'),
    ('appearance.public.custom_js', '""'),
    ('maintenance.db', '{"vacuum": false, "vacuum_cron_interval": "0 2 * * *"}');

-- bounces
DROP TABLE IF EXISTS bounces CASCADE;
CREATE TABLE bounces (
    id               SERIAL PRIMARY KEY,
    subscriber_id    INTEGER NOT NULL REFERENCES subscribers(id) ON DELETE CASCADE ON UPDATE CASCADE,
    campaign_id      INTEGER NULL REFERENCES campaigns(id) ON DELETE SET NULL ON UPDATE CASCADE,
    type             bounce_type NOT NULL DEFAULT 'hard',
    source           TEXT NOT NULL DEFAULT '',
    meta             JSONB NOT NULL DEFAULT '{}',
    created_at       TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);
DROP INDEX IF EXISTS idx_bounces_sub_id; CREATE INDEX idx_bounces_sub_id ON bounces(subscriber_id);
DROP INDEX IF EXISTS idx_bounces_camp_id; CREATE INDEX idx_bounces_camp_id ON bounces(campaign_id);
DROP INDEX IF EXISTS idx_bounces_source; CREATE INDEX idx_bounces_source ON bounces(source);
DROP INDEX IF EXISTS idx_bounces_date; CREATE INDEX idx_bounces_date ON bounces(created_at);

-- roles
DROP TABLE IF EXISTS roles CASCADE;
CREATE TABLE roles (
    id               SERIAL PRIMARY KEY,
    type             role_type NOT NULL DEFAULT 'user',
    parent_id        INTEGER NULL REFERENCES roles(id) ON DELETE CASCADE ON UPDATE CASCADE,
    list_id          INTEGER NULL REFERENCES lists(id) ON DELETE CASCADE ON UPDATE CASCADE,
    permissions      TEXT[] NOT NULL DEFAULT '{}',
    name             TEXT NULL,
    created_at       TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at       TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);
CREATE UNIQUE INDEX idx_roles ON roles (parent_id, list_id);
CREATE UNIQUE INDEX idx_roles_name ON roles (type, name) WHERE name IS NOT NULL;

-- users
DROP TABLE IF EXISTS users CASCADE;
CREATE TABLE users (
    id               SERIAL PRIMARY KEY,
    username         TEXT NOT NULL UNIQUE,
    password_login   BOOLEAN NOT NULL DEFAULT false,
    password         TEXT NULL,
    email            TEXT NOT NULL UNIQUE,
    name             TEXT NOT NULL,
    avatar           TEXT NULL,
    type             user_type NOT NULL DEFAULT 'user',
    user_role_id     INTEGER NOT NULL REFERENCES roles(id) ON DELETE RESTRICT,
    list_role_id     INTEGER NULL REFERENCES roles(id) ON DELETE CASCADE,
    status           user_status NOT NULL DEFAULT 'disabled',
    twofa_type       twofa_type NOT NULL DEFAULT 'none',
    twofa_key        TEXT NULL,
    loggedin_at      TIMESTAMP WITH TIME ZONE NULL,
    created_at       TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at       TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);
-- Fork (Claude connector access): may this user sign in to the Claude connector (v6.2.54,
-- integrations listmonk/CONNECTOR-ACCESS-SPEC D1). Written only by user administration (update-user,
-- create-user); mirrored in internal/migrations/v6.2.54.go.
ALTER TABLE users ADD COLUMN IF NOT EXISTS connector_access BOOLEAN NOT NULL DEFAULT FALSE;
-- Fork (first sign-in password): the current password was set by somebody else and must be
-- replaced at the next sign-in (v6.2.59, integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D1/D7).
-- Written only by create-user, update-user and update-user-profile; mirrored in
-- internal/migrations/v6.2.59.go.
ALTER TABLE users ADD COLUMN IF NOT EXISTS password_change_required BOOLEAN NOT NULL DEFAULT FALSE;

-- user sessions
DROP TABLE IF EXISTS sessions CASCADE;
CREATE TABLE sessions (
    id TEXT NOT NULL PRIMARY KEY,
    data JSONB DEFAULT '{}'::jsonb NOT NULL,
    created_at TIMESTAMP WITHOUT TIME ZONE DEFAULT now() NOT NULL
);
DROP INDEX IF EXISTS idx_sessions; CREATE INDEX idx_sessions ON sessions (id, created_at);

-- materialized views

-- dashboard stats
DROP MATERIALIZED VIEW IF EXISTS mat_dashboard_counts;
CREATE MATERIALIZED VIEW mat_dashboard_counts AS
    WITH subs AS (
        SELECT COUNT(*) AS num, status FROM subscribers GROUP BY status
    )
    SELECT NOW() AS updated_at,
        JSON_BUILD_OBJECT(
            'subscribers', JSON_BUILD_OBJECT(
                'total', (SELECT SUM(num) FROM subs),
                'blocklisted', (SELECT num FROM subs WHERE status='blocklisted'),
                'orphans', (
                    SELECT COUNT(id) FROM subscribers
                    LEFT JOIN subscriber_lists ON (subscribers.id = subscriber_lists.subscriber_id)
                    WHERE subscriber_lists.subscriber_id IS NULL
                )
            ),
            'lists', JSON_BUILD_OBJECT(
                'total', (SELECT COUNT(*) FROM lists),
                'private', (SELECT COUNT(*) FROM lists WHERE type='private'),
                'public', (SELECT COUNT(*) FROM lists WHERE type='public'),
                'optin_single', (SELECT COUNT(*) FROM lists WHERE optin='single'),
                'optin_double', (SELECT COUNT(*) FROM lists WHERE optin='double')
            ),
            'campaigns', JSON_BUILD_OBJECT(
                'total', (SELECT COUNT(*) FROM campaigns),
                'by_status', (
                    SELECT JSON_OBJECT_AGG (status, num) FROM
                    (SELECT status, COUNT(*) AS num FROM campaigns GROUP BY status) r
                )
            ),
            'messages', (SELECT SUM(sent) AS messages FROM campaigns)
        ) AS data;
DROP INDEX IF EXISTS mat_dashboard_stats_idx; CREATE UNIQUE INDEX mat_dashboard_stats_idx ON mat_dashboard_counts (updated_at);


DROP MATERIALIZED VIEW IF EXISTS mat_dashboard_charts;
CREATE MATERIALIZED VIEW mat_dashboard_charts AS
    WITH clicks AS (
        SELECT JSON_AGG(ROW_TO_JSON(row))
        FROM (
            WITH viewDates AS (
              SELECT created_at::DATE AS to_date,
                     created_at::DATE - INTERVAL '30 DAY' AS from_date
                     FROM link_clicks ORDER BY id DESC LIMIT 1
            )
            SELECT COUNT(*) AS count, created_at::DATE as date FROM link_clicks
              WHERE created_at >= (SELECT from_date FROM viewDates)
                AND created_at < (SELECT to_date FROM viewDates) + INTERVAL '1 day'
              GROUP by date ORDER BY date
        ) row
    ),
    views AS (
        SELECT JSON_AGG(ROW_TO_JSON(row))
        FROM (
            WITH viewDates AS (
              SELECT created_at::DATE AS to_date,
                     created_at::DATE - INTERVAL '30 DAY' AS from_date
                     FROM campaign_views ORDER BY id DESC LIMIT 1
            )
            SELECT COUNT(*) AS count, created_at::DATE as date FROM campaign_views
              WHERE created_at >= (SELECT from_date FROM viewDates)
                AND created_at < (SELECT to_date FROM viewDates) + INTERVAL '1 day'
              GROUP by date ORDER BY date
        ) row
    )
    SELECT NOW() AS updated_at, JSON_BUILD_OBJECT('link_clicks', COALESCE((SELECT * FROM clicks), '[]'),
                                  'campaign_views', COALESCE((SELECT * FROM views), '[]')
                                ) AS data;
DROP INDEX IF EXISTS mat_dashboard_charts_idx; CREATE UNIQUE INDEX mat_dashboard_charts_idx ON mat_dashboard_charts (updated_at);

-- subscriber counts stats for lists
-- Fork (holds): status is TEXT with a 'held' pseudo-status (v6.2.10).
-- Fork (list grid, v6.2.11): regrouped (list_id, status, segment, lang). The three functions are
-- the one definition of the segment and language partitions (integrations LIST-GRID-SPEC D1-D3).
-- EVERY reader must pre-aggregate to its own grain -- JSONB_OBJECT_AGG keeps the last duplicate
-- key, it does not sum. Mirrors listGridDDL in internal/migrations/v6.2.11.go. Keep identical.
CREATE OR REPLACE FUNCTION subscription_segment(sl_status subscription_status, sl_meta JSONB, s_status subscriber_status, l_optin list_optin) RETURNS TEXT AS $$
    SELECT CASE
        WHEN s_status = 'blocklisted' THEN 'blocked'
        WHEN sl_status = 'unsubscribed' AND COALESCE(sl_meta ? 'hold', FALSE) THEN 'held'
        WHEN sl_status = 'unsubscribed' THEN 'unsubscribed'
        WHEN sl_status = 'unconfirmed' AND l_optin = 'double' THEN 'pending'
        ELSE 'active' END;
$$ LANGUAGE sql IMMUTABLE;

CREATE OR REPLACE FUNCTION subscriber_lang(attribs JSONB) RETURNS TEXT AS $$
    SELECT CASE
        WHEN NULLIF(LOWER(LEFT(attribs->>'lang', 2)), '') IS NULL THEN 'none'
        WHEN LOWER(LEFT(attribs->>'lang', 2)) IN ('en', 'es', 'fr', 'de', 'it') THEN LOWER(LEFT(attribs->>'lang', 2))
        ELSE 'other' END;
$$ LANGUAGE sql IMMUTABLE;

CREATE OR REPLACE FUNCTION send_lang(bucket TEXT) RETURNS TEXT AS $$
    SELECT CASE WHEN bucket = 'none' THEN 'en' ELSE bucket END;
$$ LANGUAGE sql IMMUTABLE;

DROP INDEX IF EXISTS mat_list_subscriber_stats_idx;
DROP MATERIALIZED VIEW IF EXISTS mat_list_subscriber_stats;
CREATE MATERIALIZED VIEW mat_list_subscriber_stats AS
    SELECT NOW() AS updated_at, lists.id AS list_id,
        (CASE WHEN subscriber_lists.status = 'unsubscribed' AND subscriber_lists.meta ? 'hold' AND subscribers.status <> 'blocklisted'
              THEN 'held' ELSE subscriber_lists.status::TEXT END) AS status,
        (CASE WHEN subscriber_lists.status IS NULL THEN NULL
              ELSE subscription_segment(subscriber_lists.status, subscriber_lists.meta, subscribers.status, lists.optin) END) AS segment,
        (CASE WHEN subscriber_lists.status IS NULL THEN NULL ELSE subscriber_lang(subscribers.attribs) END) AS lang,
        COUNT(subscriber_lists.status) AS subscriber_count
    FROM lists
    LEFT JOIN subscriber_lists ON (subscriber_lists.list_id = lists.id)
    LEFT JOIN subscribers ON (subscribers.id = subscriber_lists.subscriber_id)
    GROUP BY lists.id, 3, 4, 5
    UNION ALL
    SELECT NOW() AS updated_at, 0 AS list_id, NULL AS status, NULL AS segment, NULL AS lang, COUNT(id) AS subscriber_count FROM subscribers;
CREATE UNIQUE INDEX mat_list_subscriber_stats_idx ON mat_list_subscriber_stats (list_id, status, segment, lang);


-- Fork (holds): per-row engagement for the sunset rule (v6.2.10).
CREATE OR REPLACE FUNCTION subscription_engagement(p_list_id INT)
RETURNS TABLE (subscriber_id INT, anchor_at TIMESTAMPTZ, eligible_sends BIGINT,
    first_eligible_send_at TIMESTAMPTZ, last_eligible_send_at TIMESTAMPTZ,
    last_view_at TIMESTAMPTZ, last_click_at TIMESTAMPTZ) AS $$
    WITH members AS (
        SELECT sl.subscriber_id, GREATEST(COALESCE(sl.confirmed_at, sl.created_at), COALESCE((sl.meta->'hold_released'->>'at')::TIMESTAMPTZ, '-infinity'::TIMESTAMPTZ)) AS anchor_at,
            COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') AS lang
        FROM subscriber_lists sl JOIN subscribers s ON (s.id = sl.subscriber_id)
        WHERE sl.list_id = p_list_id AND sl.status = 'confirmed' AND s.status <> 'blocklisted'
    ),
    list_camps AS (
        SELECT c.id, c.type, c.status, c.evergreen, c.started_at, c.max_subscriber_id, c.attribs->>'lang' AS lang
        FROM campaigns c JOIN campaign_lists cl ON (cl.campaign_id = c.id)
        WHERE cl.list_id = p_list_id
    ),
    sends AS (
        SELECT m.subscriber_id, COUNT(*) AS n, MIN(c.started_at) AS first_at, MAX(c.started_at) AS last_at
        FROM members m JOIN list_camps c ON (
            c.type = 'regular' AND c.status = 'finished' AND c.evergreen = FALSE
            AND c.started_at > m.anchor_at
            AND m.subscriber_id <= c.max_subscriber_id
            AND (c.lang IS NULL OR m.lang = c.lang))
        WHERE NOT EXISTS (SELECT 1 FROM campaign_send_failures f
            WHERE f.campaign_id = c.id AND f.subscriber_id = m.subscriber_id)
        GROUP BY m.subscriber_id
    ),
    views AS (
        SELECT m.subscriber_id, MAX(v.created_at) AS at
        FROM members m JOIN campaign_views v ON (v.subscriber_id = m.subscriber_id AND v.created_at > m.anchor_at)
        WHERE v.campaign_id IN (SELECT id FROM list_camps)
        GROUP BY m.subscriber_id
    ),
    clicks AS (
        SELECT m.subscriber_id, MAX(k.created_at) AS at
        FROM members m JOIN link_clicks k ON (k.subscriber_id = m.subscriber_id AND k.created_at > m.anchor_at)
        WHERE k.campaign_id IN (SELECT id FROM list_camps)
        GROUP BY m.subscriber_id
    )
    SELECT m.subscriber_id, m.anchor_at, COALESCE(s.n, 0), s.first_at, s.last_at, v.at, k.at
    FROM members m
    LEFT JOIN sends s ON (s.subscriber_id = m.subscriber_id)
    LEFT JOIN views v ON (v.subscriber_id = m.subscriber_id)
    LEFT JOIN clicks k ON (k.subscriber_id = m.subscriber_id);
$$ LANGUAGE sql STABLE;


-- Fork (brand health): one computed document per brand per day, and the list brand-tag rule (v6.2.12).
DROP TABLE IF EXISTS brand_health CASCADE;
CREATE TABLE IF NOT EXISTS brand_health (
    brand            TEXT NOT NULL,
    day              DATE NOT NULL,
    status           TEXT NOT NULL,
    is_default       BOOLEAN NOT NULL DEFAULT FALSE,
    doc              JSONB NOT NULL,
    computed_at      TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (brand, day)
);
CREATE INDEX IF NOT EXISTS idx_brand_health_brand_day ON brand_health (brand, day DESC);

CREATE OR REPLACE FUNCTION list_brand_tag(tags VARCHAR[]) RETURNS TEXT AS $$
    SELECT NULLIF(SUBSTRING(t FROM 7), '') FROM UNNEST(tags) AS t WHERE t LIKE 'brand:%' LIMIT 1;
$$ LANGUAGE sql IMMUTABLE;

-- Fork (system health): one computed system-wide document per kind per day (v6.2.13).
DROP TABLE IF EXISTS system_health CASCADE;
CREATE TABLE IF NOT EXISTS system_health (
    kind             TEXT NOT NULL,
    day              DATE NOT NULL,
    status           TEXT NOT NULL,
    doc              JSONB NOT NULL,
    computed_at      TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (kind, day)
);
CREATE INDEX IF NOT EXISTS idx_system_health_kind_day ON system_health (kind, day DESC);

-- Fork (campaign review): inspections, the Accept-risk log, structure verifications (v6.2.14).
DROP TABLE IF EXISTS campaign_reviews CASCADE;
DROP TABLE IF EXISTS campaign_review_dispositions CASCADE;
DROP TABLE IF EXISTS campaign_structure_verifications CASCADE;
CREATE TABLE IF NOT EXISTS campaign_reviews (
    id               BIGSERIAL PRIMARY KEY,
    campaign_id      INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE ON UPDATE CASCADE,
    bundle_hash      TEXT NOT NULL,
    job_id           UUID NOT NULL UNIQUE,
    status           TEXT NOT NULL CHECK (status IN ('running', 'complete', 'failed', 'stale')),
    progress         JSONB NOT NULL DEFAULT '{}',
    report           JSONB NULL,
    error            TEXT NOT NULL DEFAULT '',
    requested_by     TEXT NOT NULL DEFAULT '',
    requested_at     TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_campaign_reviews_campaign ON campaign_reviews (campaign_id, requested_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_campaign_reviews_one_running ON campaign_reviews (campaign_id) WHERE status = 'running';

CREATE TABLE IF NOT EXISTS campaign_review_dispositions (
    id               BIGSERIAL PRIMARY KEY,
    campaign_id      INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE ON UPDATE CASCADE,
    bundle_hash      TEXT NOT NULL,
    item_key         TEXT NOT NULL,
    rubric_id        TEXT NOT NULL,
    action           TEXT NOT NULL CHECK (action IN ('accept', 'fixme', 'fixed')),
    note             TEXT NOT NULL DEFAULT '',
    user_id          INTEGER NULL,
    username         TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_campaign_review_dispositions ON campaign_review_dispositions (campaign_id, item_key, created_at DESC);

CREATE TABLE IF NOT EXISTS campaign_structure_verifications (
    fingerprint      TEXT PRIMARY KEY,
    verified_at      TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    test_id          TEXT NOT NULL,
    components       JSONB NOT NULL DEFAULT '{}',
    verified_by      TEXT NOT NULL DEFAULT ''
);

-- Fork (inspect scope): append-only structure records (v6.2.15, INSPECT-SCOPE-SPEC S13).
DROP TABLE IF EXISTS campaign_structure_records CASCADE;
CREATE TABLE IF NOT EXISTS campaign_structure_records (
    id               BIGSERIAL PRIMARY KEY,
    fingerprint      TEXT NOT NULL,
    campaign_id      INTEGER NULL,
    verified_at      TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    verified_by      TEXT NOT NULL DEFAULT '',
    test_id          TEXT NOT NULL,
    components       JSONB NOT NULL DEFAULT '{}',
    canary           JSONB NOT NULL DEFAULT '{}',
    clients          TEXT[] NOT NULL DEFAULT '{}',
    roster           TEXT[] NOT NULL DEFAULT '{}',
    stage            TEXT NOT NULL CHECK (stage IN ('1', '2', 'all')),
    modes            TEXT[] NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS idx_campaign_structure_records_fingerprint ON campaign_structure_records (fingerprint);

-- Fork (two-factor): passkeys as a second factor (v6.2.18, PASSKEY-2FA-SPEC D1).
DROP TABLE IF EXISTS user_passkeys CASCADE;
CREATE TABLE IF NOT EXISTS user_passkeys (
    id               SERIAL PRIMARY KEY,
    user_id          INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_id    BYTEA NOT NULL UNIQUE,
    credential       JSONB NOT NULL,
    name             TEXT NOT NULL,
    created_at       TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    last_used_at     TIMESTAMP WITH TIME ZONE NULL
);
CREATE INDEX IF NOT EXISTS idx_user_passkeys_user ON user_passkeys (user_id);

-- Fork (brand picker): a brand's sending identity; lists carry its projection as tags (v6.2.20,
-- BRAND-PICKER-SPEC D1). Mirrored in internal/migrations/v6.2.20.go.
DROP TABLE IF EXISTS brands CASCADE;
CREATE TABLE IF NOT EXISTS brands (
    slug             TEXT PRIMARY KEY,
    from_email       TEXT NOT NULL,
    site             TEXT NULL,
    created_at       TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_brands_slug_lower ON brands (LOWER(slug));
-- Fork (persona From): a brand's approved persona sender display names (v6.2.21,
-- PERSONA-FROM-SPEC D1). A separate statement so the v6.2.20 mirror above stays byte-equal to its
-- migration; mirrored in internal/migrations/v6.2.21.go.
ALTER TABLE brands ADD COLUMN IF NOT EXISTS personas TEXT[] NOT NULL DEFAULT '{}';
-- Fork (approved brand logos): the files a brand's Marketing approved or rejected as its logo for the
-- campaign review's D3.5 (v6.2.47, integrations LOGO-APPROVAL-SPEC D3). Their one writer is the
-- update-brand-logos query; mirrored in internal/migrations/v6.2.47.go.
ALTER TABLE brands ADD COLUMN IF NOT EXISTS logos_approved TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE brands ADD COLUMN IF NOT EXISTS logos_rejected TEXT[] NOT NULL DEFAULT '{}';

-- Fork (sunset v2, SUNSET-V2-SPEC §4.1): the re-engagement queue countdown on lists, and the hold
-- release trigger that keeps a FINAL hold (meta.hold.final_at) unless the transaction set
-- listmonk.release_final. Replaces the v6.2.10 trigger function declared above, which stays
-- byte-equal to its migration; mirrored in internal/migrations/v6.2.22.go.

ALTER TABLE lists ADD COLUMN IF NOT EXISTS sunset JSONB NULL;

CREATE OR REPLACE FUNCTION subscriber_lists_hold_release() RETURNS TRIGGER AS $$
BEGIN
    IF OLD.status IS DISTINCT FROM NEW.status AND OLD.meta ? 'hold' AND NEW.meta ? 'hold' THEN
        IF (OLD.meta->'hold') ? 'final_at'
            AND current_setting('listmonk.release_final', true) IS DISTINCT FROM 'true' THEN
            RAISE NOTICE 'final hold kept: subscriber % list % (release needs release_final)', OLD.subscriber_id, OLD.list_id;
            RETURN NULL;
        END IF;
        NEW.meta := subscriber_lists_release_hold(NEW.meta, NEW.status::TEXT);
        NEW.updated_at := NOW();
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Fork (list join triggers, LIST-JOIN-TRIGGER-SPEC D1): a list's join trigger (shape only -- an
-- external reconciler gives it meaning), the permission-gated transactional flag, the audit
-- stamps and the reconciler's write-back. Mirrored in internal/migrations/v6.2.23.go (the role-1
-- grant there needs nothing here -- schema.sql carries no role rows).

ALTER TABLE lists ADD COLUMN IF NOT EXISTS join_trigger JSONB NULL;
ALTER TABLE lists ADD COLUMN IF NOT EXISTS transactional BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE lists ADD COLUMN IF NOT EXISTS trigger_set_by TEXT NULL;
ALTER TABLE lists ADD COLUMN IF NOT EXISTS trigger_set_at TIMESTAMP WITH TIME ZONE NULL;
ALTER TABLE lists ADD COLUMN IF NOT EXISTS trigger_sync JSONB NULL;

-- Fork (shop-link rate, SHOP-LINK-RATE-SPEC D1): a broadcast's audience by shop-link kind per
-- brand, snapshotted once at claim -- the Shop Link Attribution chart's rate denominator.
-- Mirrored in internal/migrations/v6.2.24.go (the CREATE only; the DROP is schema.sql's).
DROP TABLE IF EXISTS campaign_shop_link_audience CASCADE;
CREATE TABLE IF NOT EXISTS campaign_shop_link_audience (
    campaign_id      INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    brand            TEXT NOT NULL,
    kind             TEXT NOT NULL,
    audience         INTEGER NOT NULL,
    taken_at         TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (campaign_id, brand, kind)
);

-- Fork (shop-link frozen, SHOP-LINK-FROZEN-SPEC D1) -- the kind each recipient of a broadcast held
-- per brand at claim, written in the same statement as the summary above; clicks bucket through it.
-- No foreign key to subscribers (a deleted subscriber's clicks already read unknown); the primary
-- key is the only index. Mirrored in internal/migrations/v6.2.25.go (the CREATE only).
DROP TABLE IF EXISTS campaign_shop_link_recipients CASCADE;
CREATE TABLE IF NOT EXISTS campaign_shop_link_recipients (
    campaign_id      INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    subscriber_id    INTEGER NOT NULL,
    brand            TEXT NOT NULL,
    kind             TEXT NOT NULL,
    PRIMARY KEY (campaign_id, subscriber_id, brand)
);

-- Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D1) -- how many messages each
-- campaign sent per UTC hour (hour is always a DATE_TRUNC('hour', ...) value). Broadcasts are written
-- by the manager's sent-count statements (next-campaigns' updateCounts, update-campaign-counts),
-- evergreens by mark-evergreen-sent, each exactly once. Mirrored in internal/migrations/v6.2.26.go
-- (the CREATE only; the DROP is schema.sql's).
DROP TABLE IF EXISTS campaign_send_hours CASCADE;
CREATE TABLE IF NOT EXISTS campaign_send_hours (
    campaign_id      INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE ON UPDATE CASCADE,
    hour             TIMESTAMP WITH TIME ZONE NOT NULL,
    n                INTEGER NOT NULL,
    PRIMARY KEY (campaign_id, hour)
);

-- Fork (campaign conversions, integrations CAMPAIGN-CONVERSIONS-SPEC D6) -- the Tracked and Matched
-- orders the integrations CampaignConversions Lambda computes; at most one row per (measure, order),
-- so every dashboard scope is a plain sum. The fork stores and sums them and holds no rule. Mirrored
-- in internal/migrations/v6.2.28.go (the CREATE only; the DROP is schema.sql's).
DROP TABLE IF EXISTS campaign_conversions CASCADE;
CREATE TABLE IF NOT EXISTS campaign_conversions (
    measure          TEXT NOT NULL CHECK (measure IN ('tracked', 'matched')),
    order_id         TEXT NOT NULL,
    campaign_id      INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    brand            TEXT NOT NULL,
    purchased_at     TIMESTAMP WITH TIME ZONE NOT NULL,
    sales_usd        NUMERIC(12, 2) NOT NULL CHECK (sales_usd >= 0),
    PRIMARY KEY (measure, order_id)
);
CREATE INDEX IF NOT EXISTS idx_campaign_conversions_campaign ON campaign_conversions (campaign_id, measure);

-- Fork (usage decisions, integrations USAGE-DECISIONS-SPEC D4) -- Marketing's accept/reject record of
-- the lifecycle-series items on Brands > Usage (texts: internal/decisions/lifecycle.json). Append-only:
-- the trigger refuses UPDATE, DELETE and TRUNCATE; no foreign key to users (a deleted user's history
-- survives; user_name is a snapshot). Mirrored in internal/migrations/v6.2.29.go (everything after the
-- DROP; the function is CREATE OR REPLACE in both, since the DROP ... CASCADE drops only the trigger).
DROP TABLE IF EXISTS usage_decisions CASCADE;
CREATE TABLE IF NOT EXISTS usage_decisions (
    id               BIGSERIAL PRIMARY KEY,
    item_key         TEXT NOT NULL,
    text_hash        CHAR(64) NOT NULL,
    decision         TEXT NOT NULL CHECK (decision IN ('accept', 'reject', 'current', 'recommended')),
    note             TEXT NULL,
    user_id          INTEGER NOT NULL,
    user_name        TEXT NOT NULL,
    created_at       TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE OR REPLACE FUNCTION usage_decisions_append_only() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'usage_decisions is append-only: % refused', TG_OP;
END;
$$ LANGUAGE plpgsql;
CREATE OR REPLACE TRIGGER usage_decisions_append_only
    BEFORE UPDATE OR DELETE OR TRUNCATE ON usage_decisions
    FOR EACH STATEMENT EXECUTE FUNCTION usage_decisions_append_only();

-- Fork (smart sending, integrations listmonk/SMART-SENDING-SPEC D1/D2/D7) -- per-brand Smart Sending
-- on broadcasts. campaign_smart_skips is the skip set a broadcast's claim (next-campaigns) decided and
-- recorded: one row per subscriber it withheld, with the journey send that caused it. No FK on
-- subscriber_id or journey_campaign_id (the campaign_sends precedent: a deleted journey must not take
-- the record with it); nothing updates or deletes a row except the campaign's deletion cascade.
-- brand_journey_sends_24h is the ONE definition of the rule (brand and window only; every caller
-- joins it to the campaign's audience). Mirrored in internal/migrations/v6.2.31.go (everything after
-- the DROP; keep the two identical) EXCEPT the function, which v6.2.32 re-creates -- its current body
-- is in the look-ahead block below (one copy in this file).
DROP TABLE IF EXISTS campaign_smart_skips CASCADE;
CREATE TABLE IF NOT EXISTS campaign_smart_skips (
    campaign_id         INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    subscriber_id       INTEGER NOT NULL,
    journey_campaign_id INTEGER NOT NULL,
    journey_sent_at     TIMESTAMP WITH TIME ZONE NOT NULL,
    created_at          TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (campaign_id, subscriber_id)
);
CREATE INDEX IF NOT EXISTS idx_campaign_sends_sent_at ON campaign_sends (sent_at) WHERE sent_at IS NOT NULL;

-- Fork (smart sending look-ahead, integrations listmonk/SMART-SENDING-LOOKAHEAD-SPEC D1-D5/D7) -- the
-- look-ahead half. journey_due is the forecast feed the integrations NoPurchaseSweep and
-- ListmonkSunset Lambdas write through PUT /api/journeys/due (a row means "the run at expected_at
-- will join this subscriber to this list"; no FKs, an unknown id is inert; the fork never computes a
-- row). campaign_smart_skips gains the look-ahead pair (due_list_id, due_at) beside the now-nullable
-- journey pair -- NO CHECK constraint, a raise inside next-campaigns would stall every claim (S1).
-- smart_sending_brand is the ONE applicability rule for both halves (NULL = the rule does not
-- apply: evergreen, not regular, no tagged list, or attribs->'smart_sending' is the JSONB false);
-- brand_journey_sends_24h above is re-created here to call it (behaviour unchanged).
-- brand_journey_due_24h is the ONE look-ahead definition -- one row per subscriber (the EARLIEST
-- due) with a join (a journey_due forecast row, or the fork's own confirmed join not yet sent) to a
-- list of a RUNNING evergreen of the campaign's brand, due (join + send_delay_secs) inside the
-- window (the two INTERVAL literals in its win CTE -- the 2-hour grace is also the staleness rule),
-- the subscriber's language passing that evergreen's predicate. It is a SUPERSET (no welcome-skip,
-- no exclusion set), never a send decision. An evergreen whose send_delay_secs is outside 0..10 years
-- (315360000 s -- an API write of the wrong unit) is ignored, so the window arithmetic can never
-- raise "timestamp out of range" inside the claim (Stage 4 R1). Dark unless the settings row
-- app.smart_sending_lookahead is the JSONB true -- an uncorrelated scalar subquery at the top level
-- (a one-time filter), so a dark look-ahead scans nothing. The key is deliberately NOT a field of the
-- Go settings struct. brand_journey_skips = the look-back rows plus the look-ahead rows for
-- subscribers with no look-back row; the claim and the before-Start count read only it. Mirrored in
-- internal/migrations/v6.2.32.go (everything after the DROP; keep the two identical).
DROP TABLE IF EXISTS journey_due CASCADE;
CREATE TABLE IF NOT EXISTS journey_due (
    source        TEXT NOT NULL,
    list_id       INTEGER NOT NULL,
    subscriber_id INTEGER NOT NULL,
    expected_at   TIMESTAMP WITH TIME ZONE NOT NULL,
    created_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (source, list_id, subscriber_id, expected_at)
);
CREATE INDEX IF NOT EXISTS idx_journey_due_expected_at ON journey_due (expected_at);
ALTER TABLE campaign_smart_skips ALTER COLUMN journey_campaign_id DROP NOT NULL;
ALTER TABLE campaign_smart_skips ALTER COLUMN journey_sent_at DROP NOT NULL;
ALTER TABLE campaign_smart_skips ADD COLUMN IF NOT EXISTS due_list_id INTEGER NULL;
ALTER TABLE campaign_smart_skips ADD COLUMN IF NOT EXISTS due_at TIMESTAMP WITH TIME ZONE NULL;
INSERT INTO settings (key, value) VALUES ('app.smart_sending_lookahead', 'false') ON CONFLICT DO NOTHING;
CREATE OR REPLACE FUNCTION smart_sending_brand(camp_id INT) RETURNS TEXT AS $$
    SELECT (
        SELECT MIN(list_brand_tag(l.tags)) FROM campaign_lists cl
        JOIN lists l ON (l.id = cl.list_id)
        WHERE cl.campaign_id = c.id
    )
    FROM campaigns c
    WHERE c.id = camp_id AND NOT c.evergreen AND c.type = 'regular'
        AND (c.attribs->'smart_sending') IS DISTINCT FROM 'false'::JSONB;
$$ LANGUAGE sql STABLE;
-- The look-back half. For campaign camp_id -- one row per subscriber (the NEWEST such send) who has a
-- sent campaign_sends row inside the window (the one INTERVAL literal below) on an EVERGREEN campaign
-- of this campaign's brand. A campaign's brand, on both sides, is the single non-NULL list_brand_tag
-- over its lists (MIN -- the backend allows at most one; an untagged list contributes nothing).
CREATE OR REPLACE FUNCTION brand_journey_sends_24h(camp_id INT)
RETURNS TABLE (subscriber_id INT, journey_campaign_id INT, journey_sent_at TIMESTAMP WITH TIME ZONE) AS $$
    WITH camp AS (
        SELECT smart_sending_brand(camp_id) AS brand
    ),
    journeys AS (
        SELECT e.id FROM campaigns e, camp
        WHERE e.evergreen AND camp.brand IS NOT NULL
            AND (
                SELECT MIN(list_brand_tag(l.tags)) FROM campaign_lists cl
                JOIN lists l ON (l.id = cl.list_id)
                WHERE cl.campaign_id = e.id
            ) = camp.brand
    )
    SELECT DISTINCT ON (cs.subscriber_id) cs.subscriber_id, cs.campaign_id, cs.sent_at
    FROM campaign_sends cs
    JOIN journeys j ON (j.id = cs.campaign_id)
    WHERE cs.sent_at IS NOT NULL AND cs.sent_at >= NOW() - INTERVAL '24 hours'
    ORDER BY cs.subscriber_id, cs.sent_at DESC;
$$ LANGUAGE sql STABLE;
CREATE OR REPLACE FUNCTION brand_journey_due_24h(camp_id INT)
RETURNS TABLE (subscriber_id INT, due_list_id INT, due_at TIMESTAMP WITH TIME ZONE) AS $$
    WITH win AS (
        SELECT NOW() - INTERVAL '2 hours' AS lo, NOW() + INTERVAL '24 hours' AS hi
    ),
    camp AS (
        SELECT smart_sending_brand(camp_id) AS brand
    ),
    evs AS (
        SELECT e.id, e.started_at, e.send_delay_secs, e.attribs->>'lang' AS lang
        FROM campaigns e, camp
        WHERE e.evergreen AND e.status = 'running' AND camp.brand IS NOT NULL
            AND e.send_delay_secs BETWEEN 0 AND 315360000
            AND (
                SELECT MIN(list_brand_tag(l.tags)) FROM campaign_lists cl
                JOIN lists l ON (l.id = cl.list_id)
                WHERE cl.campaign_id = e.id
            ) = camp.brand
    ),
    evLists AS (
        SELECT evs.id, evs.started_at, evs.send_delay_secs, evs.lang, cl.list_id
        FROM evs JOIN campaign_lists cl ON (cl.campaign_id = evs.id)
        WHERE cl.list_id IS NOT NULL
    ),
    joins AS (
        SELECT d.subscriber_id, el.list_id, el.lang,
            d.expected_at + MAKE_INTERVAL(secs => el.send_delay_secs) AS due
        FROM evLists el
        JOIN journey_due d ON (d.list_id = el.list_id)
        CROSS JOIN win
        WHERE d.expected_at > win.lo - MAKE_INTERVAL(secs => el.send_delay_secs)
            AND d.expected_at <= win.hi - MAKE_INTERVAL(secs => el.send_delay_secs)
        UNION ALL
        SELECT sl.subscriber_id, el.list_id, el.lang,
            sl.confirmed_at + MAKE_INTERVAL(secs => el.send_delay_secs) AS due
        FROM evLists el
        JOIN subscriber_lists sl ON (sl.list_id = el.list_id)
        CROSS JOIN win
        WHERE sl.status = 'confirmed'
            AND sl.confirmed_at > el.started_at
            AND sl.confirmed_at > win.lo - MAKE_INTERVAL(secs => el.send_delay_secs)
            AND sl.confirmed_at <= win.hi - MAKE_INTERVAL(secs => el.send_delay_secs)
            AND NOT EXISTS (
                SELECT 1 FROM campaign_sends cs
                WHERE cs.campaign_id = el.id AND cs.subscriber_id = sl.subscriber_id
                    AND cs.sent_at >= sl.confirmed_at
            )
    )
    SELECT DISTINCT ON (j.subscriber_id) j.subscriber_id, j.list_id, j.due
    FROM joins j
    JOIN subscribers s ON (s.id = j.subscriber_id)
    WHERE (SELECT st.value FROM settings st WHERE st.key = 'app.smart_sending_lookahead') = 'true'::JSONB
        AND (j.lang IS NULL
           OR COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') = j.lang)
    ORDER BY j.subscriber_id, j.due;
$$ LANGUAGE sql STABLE;
CREATE OR REPLACE FUNCTION brand_journey_skips(camp_id INT)
RETURNS TABLE (subscriber_id INT, journey_campaign_id INT, journey_sent_at TIMESTAMP WITH TIME ZONE,
    due_list_id INT, due_at TIMESTAMP WITH TIME ZONE) AS $$
    WITH back AS (
        SELECT b.subscriber_id, b.journey_campaign_id, b.journey_sent_at FROM brand_journey_sends_24h(camp_id) b
    )
    SELECT back.subscriber_id, back.journey_campaign_id, back.journey_sent_at,
        NULL::INT, NULL::TIMESTAMP WITH TIME ZONE
    FROM back
    UNION ALL
    SELECT d.subscriber_id, NULL::INT, NULL::TIMESTAMP WITH TIME ZONE, d.due_list_id, d.due_at
    FROM brand_journey_due_24h(camp_id) d
    WHERE NOT EXISTS (SELECT 1 FROM back WHERE back.subscriber_id = d.subscriber_id);
$$ LANGUAGE sql STABLE;

-- Fork (brand unsubscribe, integrations listmonk/BRAND-UNSUBSCRIBE-SPEC D1/D2): the ONE
-- definition of "the brand's marketing lists" and the campaign's brand. An unsubscribe by the
-- person themselves means the BRAND, not the list, so both the campaign-link path
-- (unsubscribe-by-campaign) and the admin brand route (unsubscribe-brand) expand through
-- brand_marketing_list_ids. Nothing outside this file re-derives that set -- our Lambdas and
-- scripts name the brand and never a list set. Mirrored in internal/migrations/v6.2.33.go
-- (keep the two identical).
--
-- brand_marketing_list_ids: every list carrying the brand tag whose transactional flag is false,
-- irrespective of type (public, private, temporary) or optin -- the newsletter list, journey step
-- lists, first-order and SKU trigger lists, the four re-engagement queues and every imported or
-- private segment list, because all of them carry the server-written brand tag. A list with NO
-- brand tag belongs to no brand and is never reached by a brand unsubscribe.
--
-- campaign_brand: the single distinct non-NULL brand tag over the campaign's lists, NULL when
-- there is none OR more than one. COUNT(DISTINCT ...) = 1, deliberately NOT MIN(), which would
-- silently pick one of two. NULL means the campaign-link path does exactly what it did before the
-- expansion (D5).
CREATE OR REPLACE FUNCTION brand_marketing_list_ids(p_brand TEXT) RETURNS INT[] AS $$
    SELECT COALESCE(ARRAY_AGG(l.id), '{}'::INT[]) FROM lists l
        WHERE p_brand IS NOT NULL AND list_brand_tag(l.tags) = p_brand AND l.transactional = FALSE;
$$ LANGUAGE sql STABLE;

CREATE OR REPLACE FUNCTION campaign_brand(camp_uuid UUID) RETURNS TEXT AS $$
    SELECT CASE WHEN COUNT(DISTINCT list_brand_tag(l.tags)) = 1
        THEN MIN(list_brand_tag(l.tags)) ELSE NULL END
    FROM campaigns c
    JOIN campaign_lists cl ON (cl.campaign_id = c.id)
    JOIN lists l ON (l.id = cl.list_id)
    WHERE c.uuid = camp_uuid AND list_brand_tag(l.tags) IS NOT NULL;
$$ LANGUAGE sql STABLE;

-- Fork (one engagement definition, integrations listmonk/DOC-ALIGNMENT-SPEC D2): per subscriber,
-- the newest click (not on a link containing p_skip_url -- the Manage Preferences host) and the
-- newest p_view_client view (the Gmail proxy) after p_since, on any campaign of any list carrying
-- p_list_id's brand tag (evergreens included); a list with no brand tag yields its own campaigns.
-- Both arms drop NULL subscriber ids (untracked sends). Read by the ListmonkSunset predicates only
-- under its SUNSET_ENGAGEMENT_BRAND switch. Mirrored in internal/migrations/v6.2.34.go (keep the
-- two identical).
CREATE OR REPLACE FUNCTION brand_engagement(p_list_id INT, p_since TIMESTAMPTZ, p_skip_url TEXT, p_view_client TEXT)
RETURNS TABLE (subscriber_id INT, last_click_at TIMESTAMPTZ, last_view_at TIMESTAMPTZ) AS $$
    WITH brand_lists AS (
        SELECT l.id FROM lists l
        WHERE l.id = p_list_id
            OR (list_brand_tag(l.tags) IS NOT NULL
                AND list_brand_tag(l.tags) = (SELECT list_brand_tag(b.tags) FROM lists b WHERE b.id = p_list_id))
    ),
    brand_camps AS (
        SELECT DISTINCT cl.campaign_id AS id FROM campaign_lists cl WHERE cl.list_id IN (SELECT id FROM brand_lists)
    ),
    clicks AS (
        SELECT k.subscriber_id, MAX(k.created_at) AS at
        FROM link_clicks k JOIN links lk ON (lk.id = k.link_id)
        WHERE k.subscriber_id IS NOT NULL AND k.created_at > p_since
            AND k.campaign_id IN (SELECT id FROM brand_camps)
            AND (COALESCE(p_skip_url, '') = '' OR STRPOS(lk.url, p_skip_url) = 0)
        GROUP BY k.subscriber_id
    ),
    views AS (
        SELECT v.subscriber_id, MAX(v.created_at) AS at
        FROM campaign_views v
        WHERE v.subscriber_id IS NOT NULL AND v.created_at > p_since AND v.client = p_view_client
            AND v.campaign_id IN (SELECT id FROM brand_camps)
        GROUP BY v.subscriber_id
    )
    SELECT COALESCE(k.subscriber_id, v.subscriber_id), k.at, v.at
    FROM clicks k FULL OUTER JOIN views v ON (v.subscriber_id = k.subscriber_id);
$$ LANGUAGE sql STABLE;

-- Fork (hold scope, integrations listmonk/HOLD-SCOPE-SPEC D1-D3). Mirrored in
-- internal/migrations/v6.2.35.go (keep the two identical).
--
-- brand_hold_rows: the ONE definition of the brand-wide hold. For campaign p_campaign_id, the
-- (campaign list, subscriber) pairs whose row on that list does NOT qualify the subscriber because
-- they are held (status unsubscribed + meta.hold, any reason, a final hold included) on ANY
-- non-transactional list of the same brand tag. Only a regular, non-evergreen campaign; a
-- transactional campaign list, an untagged one and a re-engagement queue (reengage:<id>:<1-4>) are
-- exempt (no rows). The five audience readers (next-campaigns, next-campaign-subscribers,
-- get-campaign-lang-audience, snapshot-campaign-shop-link-audience, get-campaign-attrib-coverage)
-- drop a list row found here, so a subscriber still qualifying through another list of the
-- campaign stays in. Nothing is written. Dark unless the settings row app.brand_hold_scope is the
-- JSONB true -- an uncorrelated scalar subquery (a one-time filter), so a dark rule scans nothing.
-- The key is deliberately NOT a field of the Go settings struct.
INSERT INTO settings (key, value) VALUES ('app.brand_hold_scope', 'false') ON CONFLICT DO NOTHING;
CREATE OR REPLACE FUNCTION brand_hold_rows(p_campaign_id INT)
RETURNS TABLE (list_id INT, subscriber_id INT) AS $$
    SELECT x.id, h.subscriber_id
    FROM campaigns c
    JOIN campaign_lists cl ON (cl.campaign_id = c.id)
    JOIN lists x ON (x.id = cl.list_id)
    JOIN lists n ON (n.transactional = FALSE AND list_brand_tag(n.tags) = list_brand_tag(x.tags))
    JOIN subscriber_lists h ON (h.list_id = n.id AND h.status = 'unsubscribed' AND h.meta ? 'hold')
    WHERE c.id = p_campaign_id AND c.type = 'regular' AND c.evergreen = FALSE
        AND x.transactional = FALSE AND list_brand_tag(x.tags) IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM UNNEST(x.tags) AS t WHERE t ~ '^reengage:[0-9]+:[1-4]$')
        AND (SELECT st.value FROM settings st WHERE st.key = 'app.brand_hold_scope') = 'true'::JSONB;
$$ LANGUAGE sql STABLE PARALLEL SAFE;

-- brand_eligible_sends: the six broadcasts counted as sent, across the brand. Per member of
-- p_list_id (subscription_engagement's members and anchor exactly), the number of DISTINCT finished
-- regular non-evergreen campaigns started after the anchor, at or above the member's id cap, in the
-- member's language or none, with no send failure and no Smart Sending skip for the member, that
-- went to a non-transactional list X which is p_list_id itself, or carries p_list_id's brand tag
-- and holds a row for the member qualifying under X's opt-in rule today (confirmed; on a single
-- opt-in list, not unsubscribed) created at or before the campaign's start. An untagged p_list_id
-- counts its own campaigns only. first_eligible_send_at is the earliest counted start. Read by the
-- ListmonkSunset predicates only under its SUNSET_COUNT_BRAND switch; subscription_engagement is
-- unchanged.
CREATE OR REPLACE FUNCTION brand_eligible_sends(p_list_id INT)
RETURNS TABLE (subscriber_id INT, eligible_sends BIGINT, first_eligible_send_at TIMESTAMPTZ) AS $$
    WITH members AS (
        SELECT sl.subscriber_id, GREATEST(COALESCE(sl.confirmed_at, sl.created_at), COALESCE((sl.meta->'hold_released'->>'at')::TIMESTAMPTZ, '-infinity'::TIMESTAMPTZ)) AS anchor_at,
            COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') AS lang
        FROM subscriber_lists sl JOIN subscribers s ON (s.id = sl.subscriber_id)
        WHERE sl.list_id = p_list_id AND sl.status = 'confirmed' AND s.status <> 'blocklisted'
    ),
    brand_lists AS (
        SELECT x.id, x.optin FROM lists x
        WHERE x.transactional = FALSE
            AND (x.id = p_list_id
                OR (list_brand_tag(x.tags) IS NOT NULL
                    AND list_brand_tag(x.tags) = (SELECT list_brand_tag(b.tags) FROM lists b WHERE b.id = p_list_id)))
    ),
    camps AS (
        SELECT c.id, c.started_at, c.max_subscriber_id, c.attribs->>'lang' AS lang, cl.list_id
        FROM campaigns c JOIN campaign_lists cl ON (cl.campaign_id = c.id)
        WHERE c.type = 'regular' AND c.status = 'finished' AND c.evergreen = FALSE
            AND cl.list_id IN (SELECT id FROM brand_lists)
    ),
    reach AS (
        SELECT c.id AS campaign_id, c.started_at, c.max_subscriber_id, c.lang, m.subscriber_id, m.anchor_at, m.lang AS sub_lang
        FROM camps c JOIN members m ON (TRUE)
        WHERE c.list_id = p_list_id
        UNION ALL
        SELECT c.id, c.started_at, c.max_subscriber_id, c.lang, m.subscriber_id, m.anchor_at, m.lang
        FROM members m
        JOIN subscriber_lists r ON (r.subscriber_id = m.subscriber_id AND r.list_id <> p_list_id)
        JOIN brand_lists x ON (x.id = r.list_id)
        JOIN camps c ON (c.list_id = x.id)
        WHERE r.created_at <= c.started_at
            AND ((x.optin = 'double' AND r.status = 'confirmed') OR (x.optin <> 'double' AND r.status <> 'unsubscribed'))
    ),
    counted AS (
        SELECT e.subscriber_id, e.campaign_id, e.started_at
        FROM reach e
        WHERE e.started_at > e.anchor_at
            AND e.subscriber_id <= e.max_subscriber_id
            AND (e.lang IS NULL OR e.sub_lang = e.lang)
            AND NOT EXISTS (SELECT 1 FROM campaign_send_failures f
                WHERE f.campaign_id = e.campaign_id AND f.subscriber_id = e.subscriber_id)
            AND NOT EXISTS (SELECT 1 FROM campaign_smart_skips k
                WHERE k.campaign_id = e.campaign_id AND k.subscriber_id = e.subscriber_id)
    )
    SELECT m.subscriber_id, COUNT(DISTINCT k.campaign_id), MIN(k.started_at)
    FROM members m
    LEFT JOIN counted k ON (k.subscriber_id = m.subscriber_id)
    GROUP BY m.subscriber_id;
$$ LANGUAGE sql STABLE;

-- Fork (journey lists, integrations JOURNEY-LISTS-SPEC D1): the list's Active switch beside its
-- join trigger -- a list's joins are live only while trigger_active is true; the stamps record
-- the last change either way. Mirrored in internal/migrations/v6.2.36.go (the activation of the
-- existing triggered lists and the lists:journeys grant need nothing here: a fresh install has
-- no triggered list and no role rows).
ALTER TABLE lists ADD COLUMN IF NOT EXISTS trigger_active BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE lists ADD COLUMN IF NOT EXISTS trigger_active_at TIMESTAMP WITH TIME ZONE NULL;
ALTER TABLE lists ADD COLUMN IF NOT EXISTS trigger_active_by TEXT NULL;

-- Fork (join link, integrations listmonk/JOIN-LINK-SPEC D3/D4/D6): the read half of the
-- {{ JoinURL }} route. Nothing here writes; the one write is queries/subscribers.sql join-brand,
-- which re-evaluates join_plan in its own statement. Mirrored in internal/migrations/v6.2.37.go
-- (keep the two identical).
--
-- brand_master_list_id: a brand's master opt-in list -- the SINGLE list carrying the brand tag
-- that is public, non-transactional and active; NULL when there is none or more than one (liyora).
--
-- join_refusal: NULL when the subscriber may join the brand, else the reason (never shown to the
-- person). Fails closed: an unknown subscriber, and any hold whose reason is not never-engaged
-- (an unknown reason included), refuse. Any unsubscribed row on a marketing list of the brand --
-- a brand opt-out, the person's own unsubscribe from the win-back mail included -- refuses.
--
-- join_plan: the ONE plan both verbs read (D4, first match wins) -- no_campaign, no_brand,
-- no_master, refused, already (master row confirmed), cannot (any other master row), cannot (row
-- 6a, S4-2/S4b -- what the send renders carries no {{ JoinURL }} action, or the subscriber holds
-- no non-unsubscribed row on any of the campaign's lists), join (no master row). "What the send
-- renders" is the campaign's body or altbody plus COALESCE(frozen_template_body, the live
-- template's body, the default template's body) -- the send's own COALESCE (queries/campaigns.sql)
-- -- matched as the template action, never the bare word. lang is the campaign's attribs.lang.
CREATE OR REPLACE FUNCTION brand_master_list_id(p_brand TEXT) RETURNS INT AS $$
    SELECT CASE WHEN COUNT(*) = 1 THEN MIN(l.id) ELSE NULL END FROM lists l
        WHERE p_brand IS NOT NULL AND list_brand_tag(l.tags) = p_brand
            AND l.type = 'public' AND l.transactional = FALSE AND l.status = 'active';
$$ LANGUAGE sql STABLE;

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
        WHEN EXISTS (SELECT 1 FROM subscriber_lists sl WHERE sl.subscriber_id = s.id AND sl.status = 'unsubscribed'
            AND sl.list_id = ANY(brand_marketing_list_ids(p_brand))) THEN 'brand_optout'
        ELSE NULL END
    FROM (SELECT 1) AS one LEFT JOIN subscribers s ON (s.id = p_sub_id);
$$ LANGUAGE sql STABLE;

CREATE OR REPLACE FUNCTION join_plan(p_sub_uuid UUID, p_camp_uuid UUID)
RETURNS TABLE (outcome TEXT, brand TEXT, list_id INT, lang TEXT) AS $$
    WITH c AS (SELECT cp.id, NULLIF(cp.attribs->>'lang', '') AS lang,
            (COALESCE(cp.body, '') ~ '\{\{-?\s*JoinURL\y'
                OR COALESCE(cp.altbody, '') ~ '\{\{-?\s*JoinURL\y'
                OR COALESCE(cp.frozen_template_body, t.body,
                    (SELECT d.body FROM templates d WHERE d.is_default = true LIMIT 1), '') ~ '\{\{-?\s*JoinURL\y') AS tagged
        FROM campaigns cp LEFT JOIN templates t ON (t.id = cp.template_id) WHERE cp.uuid = p_camp_uuid),
    b AS (SELECT campaign_brand(p_camp_uuid) AS brand),
    m AS (SELECT brand_master_list_id((SELECT b.brand FROM b)) AS list_id),
    s AS (SELECT sb.id FROM subscribers sb WHERE sb.uuid = p_sub_uuid),
    r AS (SELECT sl.status FROM subscriber_lists sl
        WHERE sl.subscriber_id = (SELECT s.id FROM s) AND sl.list_id = (SELECT m.list_id FROM m))
    SELECT CASE
            WHEN NOT EXISTS (SELECT 1 FROM c) THEN 'no_campaign'
            WHEN (SELECT b.brand FROM b) IS NULL THEN 'no_brand'
            WHEN (SELECT m.list_id FROM m) IS NULL THEN 'no_master'
            WHEN join_refusal((SELECT s.id FROM s), (SELECT b.brand FROM b)) IS NOT NULL THEN 'refused'
            WHEN (SELECT r.status FROM r) = 'confirmed' THEN 'already'
            WHEN EXISTS (SELECT 1 FROM r) THEN 'cannot'
            WHEN NOT COALESCE((SELECT c.tagged FROM c), FALSE)
                OR NOT EXISTS (SELECT 1 FROM subscriber_lists rl JOIN campaign_lists cl ON (cl.list_id = rl.list_id)
                    WHERE rl.subscriber_id = (SELECT s.id FROM s) AND cl.campaign_id = (SELECT c.id FROM c)
                        AND rl.status <> 'unsubscribed') THEN 'cannot'
            ELSE 'join' END,
        (SELECT b.brand FROM b), (SELECT m.list_id FROM m), (SELECT c.lang FROM c);
$$ LANGUAGE sql STABLE;

-- Fork (automation main-list rule, integrations lambda/integrations/komigo/SKU-JOURNEYS-SPEC D1): an
-- automation (evergreen) sends to a subscriber on its target list only while that subscriber holds a
-- confirmed row on the brand's main list -- brand_master_list_id of the list's brand tag. Exempt (TRUE
-- for everyone) when the target list is the main list itself, a reengage queue (its members are held
-- by definition), transactional, or untagged. A brand tag with no single main list fails CLOSED
-- (FALSE). The rule is resolved PER LIST, once per statement (stage 4 R1): brand_opt_in_rule(list)
-- returns (exempt, main_list_id) and is the ONE definition, read only by queries/evergreen.sql
-- next-evergreen-subscribers, whose per-member part is a plain EXISTS on the main-list row.
-- brand_opted_in(subscriber, list) is a thin wrapper for read-only checks (no query calls it).
-- Mirrored in internal/migrations/v6.2.45.go (keep the two identical).
CREATE OR REPLACE FUNCTION brand_opt_in_rule(p_list_id INT) RETURNS TABLE (exempt BOOLEAN, main_list_id INT) AS $$
    SELECT CASE
            WHEN l.id IS NULL THEN FALSE
            WHEN list_brand_tag(l.tags) IS NULL THEN TRUE
            WHEN l.transactional THEN TRUE
            WHEN EXISTS (SELECT 1 FROM UNNEST(l.tags) AS t WHERE BTRIM(t, E' \t\n\r\f\x0B') LIKE 'reengage:%') THEN TRUE
            ELSE l.id IS NOT DISTINCT FROM m.id
        END,
        m.id
    FROM (SELECT 1) AS one
        LEFT JOIN lists l ON (l.id = p_list_id)
        LEFT JOIN LATERAL (SELECT brand_master_list_id(list_brand_tag(l.tags)) AS id) m ON TRUE;
$$ LANGUAGE sql STABLE;

CREATE OR REPLACE FUNCTION brand_opted_in(p_subscriber_id INT, p_list_id INT) RETURNS BOOLEAN AS $$
    SELECT r.exempt OR EXISTS (SELECT 1 FROM subscriber_lists m
        WHERE m.subscriber_id = p_subscriber_id AND m.list_id = r.main_list_id AND m.status = 'confirmed')
    FROM brand_opt_in_rule(p_list_id) r;
$$ LANGUAGE sql STABLE;

-- Fork (the 60-day engaged count's speed, integrations listmonk/SILENT-PREVIEW-SPEED-SPEC D1):
-- campaign_smart_skips is probed by subscriber (brand_silent_skips' per-member NOT EXISTS), and its
-- primary key leads with campaign_id. Mirrored in internal/migrations/v6.2.46.go (keep the two
-- identical; v6_2_46_db_test.go asserts it verbatim).
CREATE INDEX IF NOT EXISTS idx_campaign_smart_skips_sub ON campaign_smart_skips (subscriber_id, campaign_id);

-- Fork (naming standard, integrations listmonk/NAMING-STANDARD-SPEC D10 §4.1): a renamed record's
-- ORIGINAL name (campaign, list or template), written by the rename endpoints and the name-changing
-- update paths, read as the API rows' former_name and by core.CurrentReview. No foreign key (three
-- kinds; ids are never reused). Mirrored in internal/migrations/v6.2.38.go.
CREATE TABLE IF NOT EXISTS former_names (
    kind        TEXT NOT NULL CHECK (kind IN ('campaign', 'list', 'template')),
    id          INTEGER NOT NULL,
    name        TEXT NOT NULL,
    renamed_at  TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (kind, id)
);

-- Fork (campaign pause time, integrations listmonk/CAMPAIGN-STATUS-FILTER-SPEC D1): the instant of
-- the campaign's latest transition to paused, written only by update-campaign-status. Mirrored in
-- internal/migrations/v6.2.39.go.
ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS paused_at TIMESTAMP WITH TIME ZONE NULL;

-- Fork (60-day opens, integrations listmonk/SIXTY-DAY-OPENS-SPEC D1/D3). Mirrored in
-- internal/migrations/v6.2.40.go (keep the two identical; the migration also backfills reason).
--
-- campaign_smart_skips.reason -- the campaign's skip record now holds every reason: lookback,
-- lookahead (Smart Sending's two halves) or silent (the 60-day opens toggle). NULL is reachable
-- (an older image's claim names no reason) and is read as lookahead when due_list_id is set, else
-- lookback. NO CHECK constraint -- a raise inside next-campaigns would stall every claim.
--
-- open_observable_provider -- the ONE set of providers where an open is reliably observable:
-- gmail, yahoo (the Yahoo/AOL family), NULL otherwise. The two patterns are the Gmail-gap query's
-- (queries_parse_test asserts they agree).
--
-- brand_silent_skips -- the ONE definition of "silent". For broadcast camp_id, the members of its
-- lists at an observable provider who (2) were sent at least floor observable finished broadcasts
-- of the brand started inside the window (brand_eligible_sends' "sent" with the window and the
-- row-unchanged-and-confirmed-before-the-send test in place of the sunset anchor), (3) have no view, no click and
-- no starter stamp (attribs.open_seed.<brand>.at, compared as text) of the brand inside the window,
-- and (4) have never had a view from an image-blocking client. Window and floor are the two
-- literals of the cfg CTE. No rows unless the campaign is regular, not evergreen, has a brand and
-- -- when p_preview is false -- attribs.silent_skip is the JSONB true (an uncorrelated one-time
-- filter, so a toggle-off campaign scans nothing). No checkpoint bound (the claim applies it).
-- Callers intersect the rows with the campaign's audience. Nothing here casts a stored value.
ALTER TABLE campaign_smart_skips ADD COLUMN IF NOT EXISTS reason TEXT NULL;
CREATE OR REPLACE FUNCTION open_observable_provider(p_email TEXT) RETURNS TEXT AS $$
    SELECT CASE
        WHEN p_email ~* '@(gmail|googlemail)\.com$' THEN 'gmail'
        WHEN p_email ~* '@(yahoo|aol|ymail|rocketmail)\.' THEN 'yahoo'
        ELSE NULL END;
$$ LANGUAGE sql IMMUTABLE PARALLEL SAFE;
CREATE OR REPLACE FUNCTION brand_silent_skips(camp_id INT, p_preview BOOLEAN)
RETURNS TABLE (subscriber_id INT, provider TEXT) AS $$
    WITH cfg AS (
        SELECT NOW() - INTERVAL '60 days' AS since, 3 AS floor
    ),
    camp AS MATERIALIZED (
        SELECT c.id, (
            SELECT MIN(list_brand_tag(l.tags)) FROM campaign_lists cl
            JOIN lists l ON (l.id = cl.list_id)
            WHERE cl.campaign_id = c.id
        ) AS brand
        FROM campaigns c
        WHERE c.id = camp_id AND c.type = 'regular' AND NOT c.evergreen
            AND (p_preview IS TRUE OR (c.attribs->'silent_skip') = 'true'::JSONB)
    ),
    mem AS MATERIALIZED (
        SELECT DISTINCT sl.subscriber_id, open_observable_provider(s.email) AS provider,
            COALESCE(NULLIF(LOWER(LEFT(s.attribs->>'lang', 2)), ''), 'en') AS lang
        FROM campaign_lists cl
        JOIN subscriber_lists sl ON (sl.list_id = cl.list_id AND sl.status <> 'unsubscribed')
        JOIN subscribers s ON (s.id = sl.subscriber_id AND s.status <> 'blocklisted')
        WHERE EXISTS (SELECT 1 FROM camp WHERE camp.brand IS NOT NULL)
            AND cl.campaign_id = camp_id
            AND open_observable_provider(s.email) IS NOT NULL
    ),
    blists AS (
        SELECT l.id, l.optin FROM lists l
        WHERE l.transactional = FALSE AND list_brand_tag(l.tags) = (SELECT camp.brand FROM camp)
    ),
    bcasts AS MATERIALIZED (
        SELECT DISTINCT c.id, c.started_at, c.max_subscriber_id, c.attribs->>'lang' AS lang, bl.id AS list_id, bl.optin
        FROM campaigns c
        JOIN campaign_lists cl ON (cl.campaign_id = c.id)
        JOIN blists bl ON (bl.id = cl.list_id)
        WHERE EXISTS (SELECT 1 FROM mem)
            AND c.type = 'regular' AND c.status = 'finished' AND c.evergreen = FALSE
            AND c.started_at >= (SELECT cfg.since FROM cfg)
            AND EXISTS (SELECT 1 FROM campaign_views v WHERE v.campaign_id = c.id AND v.subscriber_id IS NOT NULL)
    ),
    fair AS MATERIALIZED (
        SELECT m.subscriber_id, m.provider
        FROM mem m
        JOIN subscriber_lists r ON (r.subscriber_id = m.subscriber_id)
        JOIN bcasts b ON (b.list_id = r.list_id)
        WHERE r.created_at <= b.started_at AND r.updated_at <= b.started_at
            AND COALESCE(r.confirmed_at, r.created_at) <= b.started_at
            AND ((b.optin = 'double' AND r.status = 'confirmed') OR (b.optin <> 'double' AND r.status <> 'unsubscribed'))
            AND m.subscriber_id <= b.max_subscriber_id
            AND (b.lang IS NULL OR m.lang = b.lang)
            AND NOT EXISTS (SELECT 1 FROM campaign_send_failures f
                WHERE f.campaign_id = b.id AND f.subscriber_id = m.subscriber_id)
            AND NOT EXISTS (SELECT 1 FROM campaign_smart_skips k
                WHERE k.campaign_id = b.id AND k.subscriber_id = m.subscriber_id)
        GROUP BY m.subscriber_id, m.provider
        HAVING COUNT(DISTINCT b.id) >= (SELECT cfg.floor FROM cfg)
    ),
    bcamps AS MATERIALIZED (
        SELECT DISTINCT cl.campaign_id AS id FROM campaign_lists cl
        JOIN lists l ON (l.id = cl.list_id)
        WHERE EXISTS (SELECT 1 FROM fair) AND list_brand_tag(l.tags) = (SELECT camp.brand FROM camp)
    )
    SELECT f.subscriber_id, f.provider
    FROM fair f
    WHERE NOT EXISTS (SELECT 1 FROM campaign_views v
            WHERE v.subscriber_id = f.subscriber_id AND v.created_at >= (SELECT cfg.since FROM cfg)
                AND v.campaign_id IN (SELECT bcamps.id FROM bcamps))
        AND NOT EXISTS (SELECT 1 FROM link_clicks k
            WHERE k.subscriber_id = f.subscriber_id AND k.created_at >= (SELECT cfg.since FROM cfg)
                AND k.campaign_id IN (SELECT bcamps.id FROM bcamps))
        AND NOT EXISTS (SELECT 1 FROM subscribers s
            WHERE s.id = f.subscriber_id
                AND (s.attribs->'open_seed'->(SELECT camp.brand FROM camp)->>'at') COLLATE "C"
                    >= TO_CHAR((SELECT cfg.since FROM cfg) AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') COLLATE "C")
        AND NOT EXISTS (SELECT 1 FROM campaign_views v
            WHERE v.subscriber_id = f.subscriber_id
                AND v.client = ANY(ARRAY['outlook-windows', 'outlook-mac', 'outlook-mobile', 'thunderbird']));
$$ LANGUAGE sql STABLE;

-- Fork (promo series, integrations listmonk/PROMO-SERIES-SPEC D2-D4). Mirrored in
-- internal/migrations/v6.2.41.go (keep the two identical; v6_2_41_db_test.go asserts it verbatim).
-- promo_purchasers' body here is superseded by the v6.2.50 block below (the hash-lookup fence).
--
-- promo_purchases -- the purchase feed the order leg of the integrations HandleListmonkSync writes
-- (PUT /api/promo/purchases): one row per (order, kind, value), kind promotion or sku (validated by
-- the API, no CHECK), the buyer as a hash of the canonical email only (most buyers never subscribe).
-- Never deleted; canceled or refunded orders still count.
--
-- promo_email_hash -- lower-case hex SHA-256 of integrations lib/email-canonical.ts canonicalEmail,
-- re-stated (trimmed of spaces, lower-cased; a gmail.com / googlemail.com domain after the LAST @,
-- not at position 1, loses the local part's dots and becomes gmail.com; +tags kept). One case file,
-- models/testdata/email-canonical.json, pins both homes.
--
-- promo_applicable_tags -- the ONE applicability rule: the lower-cased, trimmed string tags when the
-- campaign is regular, not evergreen, carries a non-empty JSONB string Code and the JSONB Step 2 or
-- 3; else an empty array. JSONB comparison and jsonb_typeof guards only -- no stored value can raise.
-- promo_campaign_tags is that rule over a campaign's stored values (the claim's and the counts' entry).
--
-- promo_matching_orders -- rule 1 and the 60-day window literal: feed rows inside the window that are
-- a promotion EQUAL to a tag without * or a SKU STARTING WITH the prefix of a tag ending in * (left()
-- comparison, so no character of a tag is a pattern). Not gated on staleness.
-- promo_feed_stale -- rule 4 and the 24-hour literal: no feed row was written in the last 24 hours.
-- promo_purchasers -- the subscribers on the campaign's lists, any status, whose canonical-email hash
-- is a matching order's; no rows when the tags are empty or the feed is stale (fail open). The
-- matching orders first, then the subscribers holding those hashes (by idx_subs_promo_email_hash,
-- one probe per matching hash), then their membership of the campaign's lists. No checkpoint bound
-- (the claim applies it); callers intersect the rows with the campaign's audience.
--
-- idx_subs_promo_email_hash -- the expression index the purchaser lookup probes (integrations
-- PROMO-SERIES-SPEC Stage 4 V1). It depends on promo_email_hash's definition: CHANGING THAT FUNCTION
-- REQUIRES `REINDEX INDEX idx_subs_promo_email_hash` IN THE SAME MIGRATION (a stale index answers
-- the old hashes). So does a PostgreSQL major-version upgrade or any change of the database's
-- collation / lc_ctype (Stage 4b W2: the function is declared IMMUTABLE, but LOWER follows lc_ctype,
-- so stored entries for non-ASCII addresses can go stale). Its build takes a write lock on
-- subscribers for its duration (seconds), so the migration runs only inside the release gate's
-- no-broadcast window.
CREATE TABLE IF NOT EXISTS promo_purchases (
    order_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    value TEXT NOT NULL,
    value_lc TEXT NOT NULL,
    email_hash TEXT NOT NULL,
    ordered_at TIMESTAMP WITH TIME ZONE NOT NULL,
    received_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (order_id, kind, value)
);
CREATE INDEX IF NOT EXISTS idx_promo_purchases_ordered_at ON promo_purchases (ordered_at);
CREATE OR REPLACE FUNCTION promo_email_hash(email TEXT) RETURNS TEXT AS $$
    SELECT ENCODE(SHA256(CONVERT_TO(
        CASE WHEN x.p > 1 AND SUBSTR(x.e, x.p + 1) IN ('gmail.com', 'googlemail.com')
            THEN REPLACE(LEFT(x.e, x.p - 1), '.', '') || '@gmail.com'
            ELSE x.e END, 'UTF8')), 'hex')
    FROM (
        SELECT y.e, (CASE WHEN STRPOS(REVERSE(y.e), '@') > 0
            THEN LENGTH(y.e) - STRPOS(REVERSE(y.e), '@') + 1 ELSE 0 END) AS p
        FROM (SELECT LOWER(BTRIM(COALESCE(email, ''), ' ')) AS e) y
    ) x;
$$ LANGUAGE sql IMMUTABLE PARALLEL SAFE;
CREATE INDEX IF NOT EXISTS idx_subs_promo_email_hash ON subscribers (promo_email_hash(email));
CREATE OR REPLACE FUNCTION promo_applicable_tags(p_type TEXT, p_evergreen BOOLEAN, p_code JSONB, p_step JSONB, p_tags JSONB)
RETURNS TEXT[] AS $$
    SELECT CASE
        WHEN p_type = 'regular' AND p_evergreen IS FALSE
            AND JSONB_TYPEOF(p_code) = 'string' AND BTRIM(p_code #>> '{}', ' ') <> ''
            AND (p_step = '2'::JSONB OR p_step = '3'::JSONB)
        THEN COALESCE((
            SELECT ARRAY_AGG(DISTINCT LOWER(BTRIM(t.v #>> '{}', ' ')))
            FROM JSONB_ARRAY_ELEMENTS(CASE WHEN JSONB_TYPEOF(p_tags) = 'array' THEN p_tags ELSE '[]'::JSONB END) t(v)
            WHERE JSONB_TYPEOF(t.v) = 'string' AND BTRIM(t.v #>> '{}', ' ') <> ''
        ), ARRAY[]::TEXT[])
        ELSE ARRAY[]::TEXT[] END;
$$ LANGUAGE sql IMMUTABLE;
CREATE OR REPLACE FUNCTION promo_campaign_tags(camp_id INT) RETURNS TEXT[] AS $$
    SELECT COALESCE((
        SELECT promo_applicable_tags(c.type::TEXT, c.evergreen,
            c.attribs->'promo_code', c.attribs->'promo_step', c.attribs->'promo_tags')
        FROM campaigns c WHERE c.id = camp_id
    ), ARRAY[]::TEXT[]);
$$ LANGUAGE sql STABLE;
CREATE OR REPLACE FUNCTION promo_matching_orders(p_tags TEXT[]) RETURNS TABLE (order_id TEXT, email_hash TEXT) AS $$
    SELECT DISTINCT p.order_id, p.email_hash
    FROM promo_purchases p
    WHERE COALESCE(CARDINALITY(p_tags), 0) > 0
        AND p.ordered_at >= NOW() - INTERVAL '60 days'
        AND EXISTS (
            SELECT 1 FROM UNNEST(p_tags) t(tag)
            WHERE (p.kind = 'promotion' AND RIGHT(t.tag, 1) <> '*' AND p.value_lc = LOWER(t.tag))
                OR (p.kind = 'sku' AND RIGHT(t.tag, 1) = '*' AND LENGTH(t.tag) > 3
                    AND LEFT(p.value_lc, LENGTH(t.tag) - 1) = LOWER(LEFT(t.tag, LENGTH(t.tag) - 1)))
        );
$$ LANGUAGE sql STABLE;
CREATE OR REPLACE FUNCTION promo_feed_stale() RETURNS BOOLEAN AS $$
    SELECT NOT EXISTS (SELECT 1 FROM promo_purchases p WHERE p.received_at >= NOW() - INTERVAL '24 hours');
$$ LANGUAGE sql STABLE;
CREATE OR REPLACE FUNCTION promo_purchasers(p_camp_id INT, p_tags TEXT[]) RETURNS TABLE (subscriber_id INT) AS $$
    WITH m AS MATERIALIZED (
        SELECT DISTINCT o.email_hash FROM promo_matching_orders(p_tags) o
        WHERE COALESCE(CARDINALITY(p_tags), 0) > 0 AND NOT promo_feed_stale()
    ),
    s AS MATERIALIZED (
        SELECT x.id FROM m
        CROSS JOIN LATERAL (
            SELECT sb.id FROM subscribers sb WHERE promo_email_hash(sb.email) = m.email_hash
        ) x
    )
    SELECT DISTINCT sl.subscriber_id
    FROM s
    JOIN subscriber_lists sl ON (sl.subscriber_id = s.id)
    WHERE EXISTS (SELECT 1 FROM campaign_lists cl WHERE cl.campaign_id = p_camp_id AND cl.list_id = sl.list_id);
$$ LANGUAGE sql STABLE;

-- Fork (brand roles, integrations listmonk/BRAND-ROLES-SPEC D1/D2). Mirrored in
-- internal/migrations/v6.2.42.go (keep the two identical; v6_2_42_db_test.go asserts it verbatim).
--
-- role_brands -- a list role's grants, per brand: level manage or analytics; brand NULL is All
-- brands, analytics only (manage across every brand is lists:manage_all). Unique per
-- (role_id, COALESCE(brand, '*')). The per-list child rows of roles (parent_id set) are never read.
--
-- role_list_grants -- the ONE resolution of a role's grants to lists (get-user, get-users,
-- get-list-roles): per list carrying a brand: tag reached by a grant on its brand or an All brands
-- grant, list:get + list:manage when any reaching grant is manage, else list:analytics. A list with
-- no brand tag is never reached; lists of every status.
CREATE TABLE IF NOT EXISTS role_brands (
    role_id  INTEGER NOT NULL REFERENCES roles(id) ON DELETE CASCADE ON UPDATE CASCADE,
    brand    TEXT NULL REFERENCES brands(slug) ON DELETE CASCADE ON UPDATE CASCADE,
    level    TEXT NOT NULL CHECK (level IN ('manage', 'analytics')),
    CHECK (brand IS NOT NULL OR level = 'analytics')
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_role_brands ON role_brands (role_id, COALESCE(brand, '*'));
CREATE OR REPLACE FUNCTION role_list_grants(p_role_id INT) RETURNS TABLE (list_id INT, list_name TEXT, brand TEXT, permissions TEXT[]) AS $$
    SELECT l.id, l.name::TEXT, list_brand_tag(l.tags),
        CASE WHEN BOOL_OR(g.level = 'manage') THEN ARRAY['list:get', 'list:manage']::TEXT[]
            ELSE ARRAY['list:analytics']::TEXT[] END
    FROM role_brands g
    JOIN lists l ON list_brand_tag(l.tags) IS NOT NULL AND (g.brand IS NULL OR g.brand = list_brand_tag(l.tags))
    WHERE g.role_id = p_role_id
    GROUP BY l.id, l.name, list_brand_tag(l.tags)
    ORDER BY l.id;
$$ LANGUAGE sql STABLE;

-- Fork (SMS Admin, integrations listmonk/SMS-LINKS-ADMIN-SPEC D8). Mirrored in
-- internal/migrations/v6.2.44.go (keep the two identical; v6_2_44_db_test.go asserts it verbatim).
--
-- sms_promo_codes -- a promotion value is an SMS code iff it has a row. code is stored trimmed
-- (the feed's value rule), unique case-insensitively; it matches promo_purchases rows of kind
-- promotion by value_lc = LOWER(code). brand is the marking's (the feed carries none), NULL = All
-- brands.
CREATE TABLE IF NOT EXISTS sms_promo_codes (
    id          SERIAL PRIMARY KEY,
    code        TEXT NOT NULL,
    brand       TEXT NULL REFERENCES brands(slug) ON UPDATE CASCADE ON DELETE SET NULL,
    created_by  TEXT NOT NULL,
    created_at  TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_sms_promo_codes_code ON sms_promo_codes (LOWER(code));

-- Fork (charity audience, integrations listmonk/CHARITY-AUDIENCE-SPEC D1/D5). Mirrored in
-- internal/migrations/v6.2.48.go (keep the two identical; v6_2_48_db_test.go asserts it verbatim).
-- charity_audience's body here is superseded by the v6.2.50 block below (the hash-lookup fence).
--
-- charity_creators -- one row per Komigo creator: the site slug and the charity fields of the
-- creator's latest Site-Config event (the integrations HandleListmonkSync Site-Config leg and
-- scripts/backfill-charity-creators.ts, through PUT /api/charity/creators). as_of is the event time;
-- a row is replaced only by one with as_of >= the stored, and a NULL incoming slug keeps the stored
-- one. charity_id NULL = the creator's charity is turned off. tier, branding_name and donation_type
-- are stored, never read by a rule.
--
-- idx_promo_purchases_creator -- the purchase half's probe from a charity-on creator id to its
-- orders (promo_purchases rows of kind creator, written by the order leg's feed).
--
-- charity_applies -- the ONE gate: the campaign is regular, not evergreen and (unless p_preview)
-- its attribs.charity_audience is the JSONB true. The claim (next-campaigns) and the served To send
-- (get-campaign-lang-audience) read it; neither restates it.
--
-- charity_audience -- the ONE definition (UNGATED: it answers whatever the toggle says). The
-- subscribers on the campaign's lists, any list status (callers intersect with the claim's audience),
-- who for the campaign's brand (MIN list_brand_tag over its lists) are a customer of a charity-on
-- creator -- by attribution (shop_links.<brand>.kind creator, LOWER(BTRIM(slug)) equal to a charity-on
-- row's LOWER(slug)) or by purchase (a creator feed row whose value equals a charity-on creator_id,
-- exact and case-sensitive, under the subscriber's promo_email_hash; any time) -- and are not a
-- creator (attribs.creator an object with a non-empty string id and no non-empty string canceledAt,
-- or any shop_links.*.kind self). No rows without a brand; the purchase half is read even when the
-- feed is stale (it only shrinks the audience). No checkpoint bound (the claim applies it). Nothing
-- casts a stored value or can raise on a malformed attrib.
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

-- Fork (audience select, integrations listmonk/AUDIENCE-SELECT-SPEC D1/D2/D9). Mirrored in
-- internal/migrations/v6.2.49.go (keep the two identical; v6_2_49_db_test.go asserts it verbatim). The
-- migration's data statements (charity_audience -> audience, reason charity -> audience) live there
-- only. charity_applies above is no longer read but stays defined (the .549 rollback binary prepares
-- it).
--
-- curated_creators -- one row per Komigo creator identity: the canonical-email hash (promo_email_hash,
-- sent by the client) and canceled_at (NULL = active). Written only by PUT /api/curated-creators (the
-- integrations HandleListmonkSync Creator leg and the hourly CreatorMirrorReconcile), newer as_of wins.
-- No CHECK constraint (validated by the API -- a raise must never reach the claim).
--
-- campaign_audience_key -- the ONE gate: NULL unless the campaign is regular and not evergreen; then
-- p_override when not NULL ('' = the whole list), else a non-empty JSON string attribs.audience, else
-- NULL. Lists no keys. Read by next-campaigns (the claim) and the three count queries
-- (get-campaign-lang-audience, get-campaign-silent-audience, get-campaign-promo-audience).
--
-- audience_members -- the ONE dispatch: p_key -> its membership function (charity -> charity_audience;
-- any other key -> nobody, so an unknown stored key fails CLOSED), minus every subscriber whose
-- promo_email_hash is an ACTIVE curated creator's email_hash (one active identity on an email excludes
-- it). The keys here and models.Audiences agree (cmd/audience_db_test.go).
CREATE TABLE IF NOT EXISTS curated_creators (
    creator_id TEXT PRIMARY KEY,
    email_hash TEXT NOT NULL,
    canceled_at TIMESTAMP WITH TIME ZONE NULL,
    as_of TIMESTAMP WITH TIME ZONE NOT NULL,
    received_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_curated_creators_email_hash ON curated_creators (email_hash);
CREATE OR REPLACE FUNCTION campaign_audience_key(camp_id INT, p_override TEXT DEFAULT NULL) RETURNS TEXT AS $$
    SELECT (
        SELECT CASE
            WHEN c.type <> 'regular' OR c.evergreen IS NOT FALSE THEN NULL
            WHEN p_override IS NOT NULL THEN NULLIF(p_override, '')
            WHEN JSONB_TYPEOF(c.attribs->'audience') = 'string' THEN NULLIF(c.attribs->>'audience', '')
            ELSE NULL END
        FROM campaigns c WHERE c.id = camp_id
    );
$$ LANGUAGE sql STABLE;
CREATE OR REPLACE FUNCTION audience_members(camp_id INT, p_key TEXT) RETURNS TABLE (subscriber_id INT) AS $$
    WITH raw AS MATERIALIZED (
        SELECT x.subscriber_id FROM charity_audience(camp_id) x WHERE p_key = 'charity'
    ),
    active AS MATERIALIZED (
        SELECT DISTINCT cc.email_hash FROM curated_creators cc
        WHERE cc.canceled_at IS NULL AND EXISTS (SELECT 1 FROM raw)
    )
    SELECT DISTINCT r.subscriber_id
    FROM raw r
    JOIN subscribers s ON (s.id = r.subscriber_id)
    WHERE NOT EXISTS (SELECT 1 FROM active a WHERE a.email_hash = promo_email_hash(s.email));
$$ LANGUAGE sql STABLE;

-- Fork (audience performance, integrations listmonk/AUDIENCE-PERF-SPEC D1/D3). Mirrored in
-- internal/migrations/v6.2.50.go (keep the two identical; v6_2_50_db_test.go asserts it verbatim).
-- Replaces promo_purchasers (v6.2.41 block above) and charity_audience (v6.2.48 block above) with
-- bodies that differ by exactly ` OFFSET 0` on the purchaser hash lookup; same signatures, results.
--
-- The purchaser hash lookups carry a planner fence. Without `OFFSET 0` the planner pulls the lateral
-- subquery `SELECT sb.id FROM subscribers sb WHERE promo_email_hash(sb.email) = <hash>` up into a Hash
-- Join that computes promo_email_hash() for EVERY subscriber (production 2026-12-01: 5.1 s on 148k
-- subscribers, charity_audience 5.7 s); with it each buyer hash is one probe of
-- idx_subs_promo_email_hash (0.43 s). NEVER REMOVE THE `OFFSET 0` FROM THE HASH LOOKUPS. With the
-- fence the lookup REQUIRES a valid idx_subs_promo_email_hash (without it, one sequential scan per
-- hash): never drop it or leave it invalid (a DROP + re-create, or a failed CREATE INDEX
-- CONCURRENTLY) outside the release gate's no-broadcast window; REINDEX ... CONCURRENTLY is safe. A new function that looks subscribers up by promo_email_hash needs the same fence
-- (integrations runbook hazard 126).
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

-- Fork (campaign unsubscribes, integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC D1). Mirrored in
-- internal/migrations/v6.2.51.go (keep the two identical; v6_2_51_db_test.go asserts it verbatim).
-- Which campaign a person's own unsubscribe came from, and by which route (footer / one_click /
-- preferences). One row per person per campaign, the first route wins (ON CONFLICT DO NOTHING);
-- append-only except the campaign-delete cascade; no FK on subscriber_id. Written best-effort AFTER
-- the unsubscribe and only when it changed a list row -- recording never fails an unsubscribe.
-- (The DROP, as campaign_smart_skips', is outside the mirrored DDL: a fresh install re-creates it.)
DROP TABLE IF EXISTS campaign_unsubscribes CASCADE;
CREATE TABLE IF NOT EXISTS campaign_unsubscribes (
    campaign_id   INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    subscriber_id INTEGER NOT NULL,
    route         TEXT NOT NULL CHECK (route IN ('footer', 'one_click', 'preferences')),
    created_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (campaign_id, subscriber_id)
);
CREATE INDEX IF NOT EXISTS idx_campaign_unsubscribes_created ON campaign_unsubscribes (campaign_id, created_at);

-- Fork (campaign unsubscribes, integrations MATRIX-EXPORT-UNSUB-SPEC D18) -- the route CHECK admits
-- 'inferred' (pre-record unsubscribes attributed after the fact). Mirrored in
-- internal/migrations/v6.2.52.go.
ALTER TABLE campaign_unsubscribes DROP CONSTRAINT IF EXISTS campaign_unsubscribes_route_check;
ALTER TABLE campaign_unsubscribes ADD CONSTRAINT campaign_unsubscribes_route_check
    CHECK (route IN ('footer', 'one_click', 'preferences', 'inferred'));

-- Fork (documentation call-outs, integrations listmonk/DOC-CALLOUTS-SPEC D2). Mirrored in
-- internal/migrations/v6.2.53.go (keep the two identical; v6_2_53_db_test.go asserts it verbatim).
-- Every Accept, Undo, Modify, comment and Publish on the Documentation page's Call-outs tab, keyed
-- by the call-out (internal/callouts/callouts.json) and the text hash it was made against.
-- Append-only: a statement trigger refuses UPDATE, DELETE and TRUNCATE. No FK to users.
DROP TABLE IF EXISTS doc_callout_events CASCADE;
CREATE TABLE IF NOT EXISTS doc_callout_events (
    id               BIGSERIAL PRIMARY KEY,
    callout_key      TEXT NOT NULL,
    text_hash        CHAR(64) NOT NULL,
    action           TEXT NOT NULL CHECK (action IN ('accept', 'unaccept', 'modify', 'comment', 'publish')),
    note             TEXT NULL,
    user_id          INTEGER NOT NULL,
    user_name        TEXT NOT NULL,
    created_at       TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_doc_callout_events_key ON doc_callout_events (callout_key);
CREATE OR REPLACE FUNCTION doc_callout_events_append_only() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'doc_callout_events is append-only: % refused', TG_OP;
END;
$$ LANGUAGE plpgsql;
CREATE OR REPLACE TRIGGER doc_callout_events_append_only
    BEFORE UPDATE OR DELETE OR TRUNCATE ON doc_callout_events
    FOR EACH STATEMENT EXECUTE FUNCTION doc_callout_events_append_only();

-- Fork (utm_campaign frozen at first send, integrations listmonk/CAMPAIGN-GROUP-RENAME-SPEC D8).
-- Mirrored in internal/migrations/v6.2.55.go (keep the two identical; v6_2_55_db_test.go asserts it
-- verbatim). The utm_campaign a sent campaign's clicks carry -- source 'send' (frozen at the first
-- claim) or 'set' (the admin endpoint). Written only by the server; no row = computed live.
DROP TABLE IF EXISTS campaign_utm CASCADE;
CREATE TABLE IF NOT EXISTS campaign_utm (
    campaign_id  INTEGER PRIMARY KEY REFERENCES campaigns(id) ON DELETE CASCADE,
    utm_campaign TEXT NOT NULL,
    source       TEXT NOT NULL CHECK (source IN ('send', 'set')),
    frozen_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

-- Fork (brand opt-out guard, integrations listmonk/BRAND-OPTOUT-GUARD-SPEC D1-D5). Mirrored in
-- internal/migrations/v6.2.56.go (keep the two identical; v6_2_56_db_test.go asserts it verbatim;
-- the migration's seed is not mirrored -- a fresh install has no rows). brand_optouts is the durable
-- "unsubscribed from the brand" record: written only by the person's own unsubscribe
-- (unsubscribe-by-campaign 'campaign', unsubscribe-brand 'preferences') and the seed, deleted only by
-- their own re-subscribe (the clear trigger, under listmonk.own_act) or with the subscriber. The
-- guard trigger skips (never raises) a write that would put an opted-out person's row on a marketing
-- list of the brand into a non-unsubscribed status. Its rollback is one statement:
-- DROP TRIGGER subscriber_lists_brand_optout ON subscriber_lists;
-- join_refusal replaces the v6.2.37 function declared above (which stays byte-equal to its
-- migration): a record with no rows still refuses.
DROP TABLE IF EXISTS brand_optouts CASCADE;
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

-- Fork (full-mailbox retry, integrations listmonk/MAILBOX-FULL-RETRY-SPEC D6) -- v6.2.57. One row per
-- (campaign, subscriber) a transactional campaign was re-sent to once by POST
-- /api/campaigns/:id/resend; the primary key is the "never twice" rule. sent_at / error are stamped
-- by the send worker (or error by the endpoint before the queue). Never retried, never deleted by
-- code. No FK to subscribers, like campaign_sends.
DROP TABLE IF EXISTS campaign_resends CASCADE;
CREATE TABLE IF NOT EXISTS campaign_resends (
    campaign_id   INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE ON UPDATE CASCADE,
    subscriber_id INTEGER NOT NULL,
    claimed_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    sent_at       TIMESTAMP WITH TIME ZONE NULL,
    error         TEXT NULL,
    requested_by  TEXT NOT NULL,
    PRIMARY KEY (campaign_id, subscriber_id)
);

-- Fork (campaign action log, integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC D1) -- v6.2.60. Mirrored
-- in internal/migrations/v6.2.60.go (keep the two identical; v6_2_60_db_test.go asserts it
-- verbatim). Who started, scheduled, paused, resumed, cancelled, unscheduled or deleted each
-- campaign (user rows atomic with the change), plus best-effort system rows (auto_pause,
-- auto_cancel, finish). Insert-only: no application query updates or deletes a row. No FK to
-- campaigns or users -- rows outlive both; names are snapshots.
DROP TABLE IF EXISTS campaign_actions CASCADE;
CREATE TABLE IF NOT EXISTS campaign_actions (
    id            BIGSERIAL PRIMARY KEY,
    campaign_id   INTEGER NOT NULL,
    campaign_name TEXT NOT NULL,
    action        TEXT NOT NULL,
    from_status   TEXT NULL,
    to_status     TEXT NULL,
    actor_kind    TEXT NOT NULL CHECK (actor_kind IN ('user', 'api', 'system')),
    user_id       INTEGER NULL,
    user_name     TEXT NULL,
    reason        TEXT NULL,
    created_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_campaign_actions_campaign ON campaign_actions (campaign_id, created_at DESC);
