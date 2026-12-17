package main

import (
	"fmt"
	"log"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/listmonk/internal/migrations"
	"github.com/knadh/stuffbin"
	"github.com/lib/pq"
	"golang.org/x/mod/semver"
)

// migFunc represents a migration function for a particular version.
// fn (generally) executes database migrations and additionally
// takes the filesystem and config objects in case there are additional bits
// of logic to be performed before executing upgrades. fn is idempotent.
type migFunc struct {
	version string
	fn      func(*sqlx.DB, stuffbin.FileSystem, *koanf.Koanf, *log.Logger) error
}

// migList is the list of available migList ordered by the semver.
// Each migration is a Go file in internal/migrations named after the semver.
// The functions are named as: v0.7.0 => migrations.V0_7_0() and are idempotent.
var migList = []migFunc{
	{"v0.4.0", migrations.V0_4_0},
	{"v0.7.0", migrations.V0_7_0},
	{"v0.8.0", migrations.V0_8_0},
	{"v0.9.0", migrations.V0_9_0},
	{"v1.0.0", migrations.V1_0_0},
	{"v2.0.0", migrations.V2_0_0},
	{"v2.1.0", migrations.V2_1_0},
	{"v2.2.0", migrations.V2_2_0},
	{"v2.3.0", migrations.V2_3_0},
	{"v2.4.0", migrations.V2_4_0},
	{"v2.5.0", migrations.V2_5_0},
	{"v3.0.0", migrations.V3_0_0},
	{"v4.0.0", migrations.V4_0_0},
	{"v4.1.0", migrations.V4_1_0},
	{"v5.0.0", migrations.V5_0_0},
	{"v5.1.0", migrations.V5_1_0},
	{"v6.0.0", migrations.V6_0_0},
	{"v6.1.0", migrations.V6_1_0},
	{"v6.2.0", migrations.V6_2_0},
	// Fork migration (erinos): campaigns.frozen_template_body — see internal/migrations/v6.2.1.go.
	{"v6.2.1", migrations.V6_2_1},
	// Fork migration (erinos): evergreen campaigns — see internal/migrations/v6.2.2.go.
	{"v6.2.2", migrations.V6_2_2},
	// Fork migration (erinos): app.lang_enable — see internal/migrations/v6.2.3.go.
	{"v6.2.3", migrations.V6_2_3},
	// Fork migration (erinos): app.required_footer_markers — see internal/migrations/v6.2.4.go.
	{"v6.2.4", migrations.V6_2_4},
	// Fork migration (erinos): app.import_presets — see internal/migrations/v6.2.5.go.
	{"v6.2.5", migrations.V6_2_5},
	// Fork migration (erinos): click-tracking settings (app.link_fallback_url, app.utm_*) — see internal/migrations/v6.2.6.go.
	{"v6.2.6", migrations.V6_2_6},
	// Fork migration (erinos): campaign_send_failures (SEND-RETRY-SPEC D5) — see internal/migrations/v6.2.7.go.
	{"v6.2.7", migrations.V6_2_7},
	// Fork migration (erinos): templates.brand (EDITOR-POLISH-SPEC D4) — see internal/migrations/v6.2.8.go.
	{"v6.2.8", migrations.V6_2_8},
	// Fork migration (erinos): media.tags (MEDIA-TAGS-SPEC D1) — see internal/migrations/v6.2.9.go.
	{"v6.2.9", migrations.V6_2_9},
	// Fork migration (erinos): holds — release trigger, held list stats, subscription_engagement (SUNSET-SPEC) — see internal/migrations/v6.2.10.go.
	{"v6.2.10", migrations.V6_2_10},
	// Fork migration (erinos): Lists-page grid -- segment/lang functions, regrouped list stats, templates.lang, draft campaign lang (LIST-GRID-SPEC) — see internal/migrations/v6.2.11.go.
	{"v6.2.11", migrations.V6_2_11},
	// Fork migration (erinos): brand health -- brand_health table, list_brand_tag(), brands:get/manage grants (BRAND-HEALTH-SPEC) — see internal/migrations/v6.2.12.go.
	{"v6.2.12", migrations.V6_2_12},
	// Fork migration (erinos): system health -- system_health table (SES-HEALTH-SPEC) — see internal/migrations/v6.2.13.go.
	{"v6.2.13", migrations.V6_2_13},
	// Fork migration (erinos): campaign review -- campaign_reviews, dispositions, structure verifications, app.review_* settings, campaigns:review grant (CAMPAIGN-INSPECT-SPEC) — see internal/migrations/v6.2.14.go.
	{"v6.2.14", migrations.V6_2_14},
	// Fork migration (erinos): inspect scope -- append-only campaign_structure_records (INSPECT-SCOPE-SPEC) — see internal/migrations/v6.2.15.go.
	{"v6.2.15", migrations.V6_2_15},
	// Fork migration (erinos): location stats -- country CHAR(2) on campaign_views and link_clicks (LOCATION-STATS-SPEC) — see internal/migrations/v6.2.16.go.
	{"v6.2.16", migrations.V6_2_16},
	// Fork migration (erinos): campaigns:review_structure grant for Super Admin (role 1) -- the grant v6.2.15 omitted — see internal/migrations/v6.2.17.go.
	{"v6.2.17", migrations.V6_2_17},
	// Fork migration (erinos): two-factor -- user_passkeys table, security.require_twofa seeded false (PASSKEY-2FA-SPEC) — see internal/migrations/v6.2.18.go.
	{"v6.2.18", migrations.V6_2_18},
	// Fork migration (erinos): client stats -- client TEXT on campaign_views and link_clicks (CLIENT-STATS-SPEC) — see internal/migrations/v6.2.19.go.
	{"v6.2.19", migrations.V6_2_19},
	// Fork migration (erinos): brand picker -- the brands table, backfilled from the lists' brand:/from:/site: tags (BRAND-PICKER-SPEC) — see internal/migrations/v6.2.20.go.
	{"v6.2.20", migrations.V6_2_20},
	// Fork migration (erinos): persona From -- personas TEXT[] on brands (PERSONA-FROM-SPEC) — see internal/migrations/v6.2.21.go.
	{"v6.2.21", migrations.V6_2_21},
	// Fork migration (erinos): sunset v2 -- lists.sunset JSONB, the final-hold guard in subscriber_lists_hold_release() (SUNSET-V2-SPEC) — see internal/migrations/v6.2.22.go.
	{"v6.2.22", migrations.V6_2_22},
	// Fork migration (erinos): list join triggers -- lists.join_trigger/transactional/trigger_set_by/trigger_set_at/trigger_sync and the lists:transactional grant to role 1 (LIST-JOIN-TRIGGER-SPEC) — see internal/migrations/v6.2.23.go.
	{"v6.2.23", migrations.V6_2_23},
	// Fork migration (erinos): shop-link rate -- the campaign_shop_link_audience snapshot table (SHOP-LINK-RATE-SPEC) — see internal/migrations/v6.2.24.go.
	{"v6.2.24", migrations.V6_2_24},
	// Fork migration (erinos): shop-link frozen -- the campaign_shop_link_recipients per-recipient kind snapshot (SHOP-LINK-FROZEN-SPEC) — see internal/migrations/v6.2.25.go.
	{"v6.2.25", migrations.V6_2_25},
	// Fork migration (erinos): campaign send series -- the campaign_send_hours table, backfilled from finished/cancelled broadcasts, campaign_sends and the campaign 217 winback seed (CAMPAIGN-SEND-SERIES-SPEC) — see internal/migrations/v6.2.26.go.
	{"v6.2.26", migrations.V6_2_26},
	// Fork migration (erinos): on-demand brand-health refresh -- the app.health_refresh_url + app.health_refresh_hmac_secret settings, seeded empty (BRANDHEALTH-REFRESH-SPEC) — see internal/migrations/v6.2.27.go.
	{"v6.2.27", migrations.V6_2_27},
	// Fork migration (erinos): campaign conversions -- the campaign_conversions table (Tracked and Matched orders, one row per (measure, order)) the integrations CampaignConversions Lambda writes (CAMPAIGN-CONVERSIONS-SPEC) — see internal/migrations/v6.2.28.go.
	{"v6.2.28", migrations.V6_2_28},
	// Fork migration (erinos): usage decisions -- the append-only usage_decisions table (Marketing's lifecycle-series decision record on Brands > Usage) with its UPDATE/DELETE/TRUNCATE-refusing trigger, and brands:decide granted to role 1 (USAGE-DECISIONS-SPEC) — see internal/migrations/v6.2.29.go.
	{"v6.2.29", migrations.V6_2_29},
	// Fork migration (erinos): usage decisions -- the decision CHECK widened to accept/reject/current/recommended (Current | Recommended | Reject on an item with a "Recommended:" line, 2026-10-31 polish) — see internal/migrations/v6.2.30.go.
	{"v6.2.30", migrations.V6_2_30},
	// Fork migration (erinos): smart sending -- the campaign_smart_skips table (the skip set a broadcast's claim records), the brand_journey_sends_24h function (the one definition of the 24-hour same-brand journey rule) and a partial index on campaign_sends.sent_at (SMART-SENDING-SPEC) — see internal/migrations/v6.2.31.go.
	{"v6.2.31", migrations.V6_2_31},
	// Fork migration (erinos): smart sending look-ahead -- the journey_due forecast table, campaign_smart_skips' look-ahead pair (the journey pair made nullable), smart_sending_brand / brand_journey_due_24h / brand_journey_skips (brand_journey_sends_24h re-created over the shared applicability rule) and the app.smart_sending_lookahead switch row, inserted false (SMART-SENDING-LOOKAHEAD-SPEC) — see internal/migrations/v6.2.32.go.
	{"v6.2.32", migrations.V6_2_32},
	// Fork migration (erinos): brand unsubscribe -- brand_marketing_list_ids (the ONE definition of a brand's marketing lists: the brand tag, transactional false) and campaign_brand (the single distinct brand tag over a campaign's lists, NULL when none or several) (BRAND-UNSUBSCRIBE-SPEC) — see internal/migrations/v6.2.33.go.
	{"v6.2.33", migrations.V6_2_33},
	// Fork migration (erinos): one engagement definition -- brand_engagement (per subscriber, the newest click, Manage Preferences links excluded, and the newest Gmail-proxy view on any campaign of any list of the brand; the ListmonkSunset brand-mode predicates' one engagement function) (DOC-ALIGNMENT-SPEC D2) — see internal/migrations/v6.2.34.go.
	{"v6.2.34", migrations.V6_2_34},
	// Fork migration (erinos): hold scope -- the app.brand_hold_scope switch row, inserted false; brand_hold_rows (the ONE brand-wide hold definition, read by the five broadcast audience readers while the switch is the JSONB true) and brand_eligible_sends (the sunset rule's broadcasts counted as sent across the brand, Smart Sending skips excluded; read by ListmonkSunset only under SUNSET_COUNT_BRAND) (HOLD-SCOPE-SPEC) — see internal/migrations/v6.2.35.go.
	{"v6.2.35", migrations.V6_2_35},
	// Fork migration (erinos): journey lists -- lists.trigger_active/trigger_active_at/trigger_active_by (the list's Active switch), every list already carrying a join_trigger activated (only when the column is new), and lists:journeys granted to roles 1, 4, 7 and 13 by id (JOURNEY-LISTS-SPEC) — see internal/migrations/v6.2.36.go.
	{"v6.2.36", migrations.V6_2_36},
	// Fork migration (erinos): join link -- brand_master_list_id (a brand's single public, non-transactional, active list), join_refusal (the fail-closed eligibility predicate) and join_plan (the one plan the {{ JoinURL }} route's GET and POST read) (JOIN-LINK-SPEC) — see internal/migrations/v6.2.37.go.
	{"v6.2.37", migrations.V6_2_37},
	// Fork migration (erinos): naming standard -- the former_names table (per campaign, list or template, its ORIGINAL name before the first rename; written by the name-only rename endpoints and the name-changing update paths, read as former_name and by core.CurrentReview) (NAMING-STANDARD-SPEC) — see internal/migrations/v6.2.38.go.
	{"v6.2.38", migrations.V6_2_38},
	// Fork migration (erinos): campaign pause time -- campaigns.paused_at (the latest transition to paused, written only by update-campaign-status), paused campaigns backfilled from updated_at (approximate) (CAMPAIGN-STATUS-FILTER-SPEC) — see internal/migrations/v6.2.39.go.
	{"v6.2.39", migrations.V6_2_39},
	// Fork migration (erinos): 60-day opens -- campaign_smart_skips.reason (lookback / lookahead / silent; existing rows backfilled by due_list_id), open_observable_provider (gmail / yahoo, the one provider set) and brand_silent_skips (the one definition of a silent member, read by the claim only while attribs.silent_skip is the JSONB true) (SIXTY-DAY-OPENS-SPEC) — see internal/migrations/v6.2.40.go.
	{"v6.2.40", migrations.V6_2_40},
	// Fork migration (erinos): promo series -- promo_purchases (the purchase feed, buyers as canonical-email hashes) and six functions: promo_email_hash, promo_applicable_tags (the one applicability rule), promo_campaign_tags, promo_matching_orders (the 60-day window), promo_feed_stale (the 24-hour limit) and promo_purchasers (the one definition of a purchaser, read by the claim as reason purchased) (PROMO-SERIES-SPEC) — see internal/migrations/v6.2.41.go.
	{"v6.2.41", migrations.V6_2_41},
	// Fork migration (erinos): brand roles -- role_brands (a list role's per-brand grants: manage or analytics, brand NULL = All brands at analytics) and role_list_grants (the one resolution of a role's grants to lists, read by get-user, get-users and get-list-roles); every list role's per-list child rows converted to brand grants once, only when the table is new, the child rows left in place and never read (BRAND-ROLES-SPEC) — see internal/migrations/v6.2.42.go.
	{"v6.2.42", migrations.V6_2_42},
	// Fork migration (erinos): brand roles G8 -- deletes the list roles' per-list child rows that v6.2.42 left as its rollback path (BRAND-ROLES-SPEC G8) — see internal/migrations/v6.2.43.go.
	{"v6.2.43", migrations.V6_2_43},
	// Fork migration (erinos): SMS Admin -- sms_promo_codes (a promotion value is an SMS code iff it has a row; unique LOWER(code); brand NULL = All brands) and the sms:manage grant to role 1 (SMS-LINKS-ADMIN-SPEC D8/D11) — see internal/migrations/v6.2.44.go.
	{"v6.2.44", migrations.V6_2_44},
	// Fork migration (erinos): the automation main-list rule -- brand_opted_in(subscriber, list) (a confirmed row on the brand's main list, brand_master_list_id; the main list, reengage queues, transactional and untagged lists exempt; no single main list fails closed), read by next-evergreen-subscribers (integrations SKU-JOURNEYS-SPEC D1) — see internal/migrations/v6.2.45.go.
	{"v6.2.45", migrations.V6_2_45},
	// Fork migration (erinos): the 60-day engaged count's speed -- idx_campaign_smart_skips_sub on campaign_smart_skips (subscriber_id, campaign_id), the index brand_silent_skips' per-member probe needs (the primary key leads with campaign_id); no result changes (SILENT-PREVIEW-SPEED-SPEC D1) — see internal/migrations/v6.2.46.go.
	{"v6.2.46", migrations.V6_2_46},
	// Fork migration (erinos): approved brand logos -- brands.logos_approved and brands.logos_rejected (TEXT[] NOT NULL DEFAULT '{}'; the campaign review's D3.5 reads them, their one writer is POST /api/brands/:slug/logos) and brands:logos granted to roles 1, 2, 3, 11 and 21 (integrations LOGO-APPROVAL-SPEC D3/D4) — see internal/migrations/v6.2.47.go.
	{"v6.2.47", migrations.V6_2_47},
	// Fork migration (erinos): charity audience -- charity_creators (one row per Komigo creator: slug and charity fields, newer as_of wins; written by PUT /api/charity/creators), idx_promo_purchases_creator, charity_applies (the one gate: regular, not evergreen, attribs.charity_audience the JSONB true) and charity_audience (the one definition of a charity-on creator's customer, read by the claim as reason charity and by get-campaign-lang-audience) (integrations CHARITY-AUDIENCE-SPEC) — see internal/migrations/v6.2.48.go.
	{"v6.2.48", migrations.V6_2_48},
	// Fork migration (erinos): audience select -- curated_creators (one row per Komigo creator identity: email hash, canceled_at; written by PUT /api/curated-creators, newer as_of wins), campaign_audience_key (the one gate: a regular non-evergreen campaign's override or stored attribs.audience) and audience_members (the one dispatch: charity -> charity_audience, minus active curated creators); converts attribs.charity_audience true to audience "charity", removes charity_audience, renames skip reason charity to audience (integrations AUDIENCE-SELECT-SPEC) — see internal/migrations/v6.2.49.go.
	{"v6.2.49", migrations.V6_2_49},
	// Fork (erinos): audience performance -- promo_purchasers and charity_audience re-created with ` OFFSET 0` on the purchaser hash lookup (a planner fence: each buyer hash probes idx_subs_promo_email_hash instead of hashing every subscriber); same signatures and results (integrations AUDIENCE-PERF-SPEC) — see internal/migrations/v6.2.50.go.
	{"v6.2.50", migrations.V6_2_50},
	// Fork migration (erinos): campaign unsubscribes -- campaign_unsubscribes (one row per person per campaign whose own unsubscribe changed a list row: route footer / one_click / preferences, the first route wins, append-only; written best-effort after the unsubscribe, read by the Campaign Matrix's UNSUBSCRIBED group) (integrations MATRIX-EXPORT-UNSUB-SPEC D1) — see internal/migrations/v6.2.51.go.
	{"v6.2.51", migrations.V6_2_51},
	// Fork migration (erinos): campaign unsubscribes, inferred route -- campaign_unsubscribes' route CHECK admits 'inferred' (pre-record unsubscribes attributed after the fact by integrations scripts/backfill-inferred-unsubs.ts; the Campaign Matrix's Inferred sub-column) (integrations MATRIX-EXPORT-UNSUB-SPEC D18) — see internal/migrations/v6.2.52.go.
	{"v6.2.52", migrations.V6_2_52},
	// Fork migration (erinos): documentation call-outs -- doc_callout_events (every Accept, Undo, Modify, comment and Publish on the Documentation page's Call-outs tab; append-only by a statement trigger; the call-outs are internal/callouts/callouts.json) (integrations listmonk/DOC-CALLOUTS-SPEC D2) — see internal/migrations/v6.2.53.go.
	{"v6.2.53", migrations.V6_2_53},
	// Fork migration (erinos): Claude connector access -- users.connector_access (BOOLEAN NOT NULL DEFAULT FALSE; written only by user administration, read by the connector from GET /api/profile), switched on for rjackson and kbrophy (the connector's deployed allowlist) only by the run that adds the column (integrations listmonk/CONNECTOR-ACCESS-SPEC D1) — see internal/migrations/v6.2.54.go.
	{"v6.2.54", migrations.V6_2_54},
	// Fork migration (erinos): utm_campaign frozen at first send -- campaign_utm (one row per sent campaign: the utm_campaign its clicks carry, source send = frozen at the first claim or set = the admin endpoint; written only by the server, no row = computed live) (integrations listmonk/CAMPAIGN-GROUP-RENAME-SPEC D8) — see internal/migrations/v6.2.55.go.
	{"v6.2.55", migrations.V6_2_55},
	// Fork migration (erinos): the brand opt-out guard -- brand_optouts (the durable "unsubscribed from the brand" record, written only by the person's own unsubscribe and seeded from today's fully-unsubscribed, non-held, non-blocklisted rows), the subscriber_lists guard trigger that skips any other writer re-adding them to the brand's marketing lists, the own_act clear trigger and join_refusal reading the record (integrations listmonk/BRAND-OPTOUT-GUARD-SPEC D1-D5); rollback is DROP TRIGGER subscriber_lists_brand_optout ON subscriber_lists — see internal/migrations/v6.2.56.go.
	{"v6.2.56", migrations.V6_2_56},
	// Fork migration (erinos): full-mailbox retry -- campaign_resends (one row per person a finished transactional campaign was re-sent to once by POST /api/campaigns/:id/resend; the primary key is the never-twice rule; sent_at / error stamped by the send worker; never retried or deleted by code) and campaigns:resend granted to role 13 (Sunset API) only (integrations listmonk/MAILBOX-FULL-RETRY-SPEC D6) — see internal/migrations/v6.2.57.go.
	{"v6.2.57", migrations.V6_2_57},
	// Fork migration (erinos): SMS Admin read -- sms:get (opens SMS Admin and its two reads, never a write) granted to role 1 only; no DDL (integrations listmonk/SMS-READ-SPEC D4) — see internal/migrations/v6.2.58.go.
	{"v6.2.58", migrations.V6_2_58},
	// Fork migration (erinos): first sign-in password -- users.password_change_required (BOOLEAN NOT NULL DEFAULT FALSE; the current password was set by somebody else and must be replaced at the next sign-in; written only by create-user, update-user and update-user-profile), set TRUE only by the run that adds the column for password users who have never signed in (integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D1/D7) — see internal/migrations/v6.2.59.go.
	{"v6.2.59", migrations.V6_2_59},
	// Fork migration (erinos): campaign action log -- campaign_actions (insert-only: one row per start, schedule, pause, resume, cancel, unschedule or delete with the acting user, plus best-effort system rows for auto-pause, auto-cancel and finish; no FK to campaigns or users, no retention) and its (campaign_id, created_at DESC) index (integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC D1) — see internal/migrations/v6.2.60.go.
	{"v6.2.60", migrations.V6_2_60},
}

// upgrade upgrades the database to the current version by running SQL migration files
// for all version from the last known version to the current one.
// If record is false, migration versions are not recorded in the DB (used for nightly builds).
func upgrade(db *sqlx.DB, fs stuffbin.FileSystem, prompt bool, record bool) {
	if prompt {
		var ok string
		fmt.Printf("** IMPORTANT: Take a backup of the database before upgrading.\n")
		fmt.Print("continue (y/n)?  ")
		if _, err := fmt.Scanf("%s", &ok); err != nil {
			lo.Fatalf("error reading value from terminal: %v", err)
		}
		if strings.ToLower(ok) != "y" {
			fmt.Println("upgrade cancelled")
			return
		}
	}

	_, toRun, err := getPendingMigrations(db)
	if err != nil {
		lo.Fatalf("error checking migrations: %v", err)
	}

	// No migrations to run.
	if len(toRun) == 0 {
		lo.Printf("no upgrades to run. Database is up to date.")
		return
	}

	// Execute migrations in succession.
	for _, m := range toRun {
		lo.Printf("running migration %s", m.version)
		if err := m.fn(db, fs, ko, lo); err != nil {
			lo.Fatalf("error running migration %s: %v", m.version, err)
		}

		// Record the migration version in the settings table. There was no
		// settings table until v0.7.0, so ignore the no-table errors.
		// For nightly builds, skip recording so migrations re-run on each boot.
		if record {
			if err := recordMigrationVersion(m.version, db); err != nil {
				if isTableNotExistErr(err) {
					continue
				}
				lo.Fatalf("error recording migration version %s: %v", m.version, err)
			}
		}
	}

	lo.Printf("upgrade complete")
}

// checkUpgrade checks if the current database schema matches the expected
// binary version.
func checkUpgrade(db *sqlx.DB) {
	lastVer, toRun, err := getPendingMigrations(db)
	if err != nil {
		lo.Fatalf("error checking migrations: %v", err)
	}

	// No migrations to run.
	if len(toRun) == 0 {
		return
	}

	var vers []string
	for _, m := range toRun {
		vers = append(vers, m.version)
	}

	lo.Fatalf(`there are %d pending database upgrade(s): %v. The last upgrade was %s. Backup the database and run listmonk --upgrade`,
		len(toRun), vers, lastVer)
}

// getPendingMigrations gets the pending migrations by comparing the last
// recorded migration in the DB against all migrations listed in `migrations`.
func getPendingMigrations(db *sqlx.DB) (string, []migFunc, error) {
	lastVer, err := getLastMigrationVersion(db)
	if err != nil {
		return "", nil, err
	}

	// Iterate through the migration versions and get everything above the last
	// upgraded semver.
	var toRun []migFunc
	for i, m := range migList {
		if semver.Compare(m.version, lastVer) > 0 {
			toRun = migList[i:]
			break
		}
	}

	return lastVer, toRun, nil
}

// getLastMigrationVersion returns the last migration semver recorded in the DB.
// If there isn't any, `v0.0.0` is returned.
func getLastMigrationVersion(db *sqlx.DB) (string, error) {
	var v string
	if err := db.Get(&v, `
		SELECT COALESCE(
			(SELECT value->>-1 FROM settings WHERE key='migrations'),
		'v0.0.0')`); err != nil {
		if isTableNotExistErr(err) {
			return "v0.0.0", nil
		}
		return v, err
	}
	return v, nil
}

// isTableNotExistErr checks if the given error represents a Postgres/pq
// "table does not exist" error.
func isTableNotExistErr(err error) bool {
	if p, ok := err.(*pq.Error); ok {
		// `settings` table does not exist. It was introduced in v0.7.0.
		if p.Code == "42P01" {
			return true
		}
	}
	return false
}
