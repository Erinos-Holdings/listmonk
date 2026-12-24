package models

import (
	"context"
	"database/sql"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// Queries contains all prepared SQL queries.
type Queries struct {
	// Fork (brand analytics, BRAND-ANALYTICS-SPEC D7) -- live Dashboard reads for list-scoped users.
	// Fork (dashboard counts, integrations DASHBOARD-COUNTS-SPEC D5) -- GetDashboardCountsScoped is
	// the ONE counts statement for both paths (upstream's get-dashboard-counts, a
	// mat_dashboard_counts read, is retired); it is interpolated at boot (cmd/init.go).
	// Fork (dashboard sends, integrations DASHBOARD-SENDS-SPEC D2) -- likewise
	// GetDashboardChartsScoped is the ONE charts statement (upstream's get-dashboard-charts, a
	// mat_dashboard_charts read, is retired), interpolated at boot with the clicks mode.
	GetDashboardCountsScoped *sqlx.Stmt `query:"get-dashboard-counts-scoped"`
	GetDashboardChartsScoped *sqlx.Stmt `query:"get-dashboard-charts-scoped"`
	// Fork (brand matrix, integrations BRAND-MATRIX-SPEC D3) -- the Dashboard's Brand Matrix pane,
	// interpolated at boot with the charts statement's clicks mode.
	GetDashboardBrandMatrix *sqlx.Stmt `query:"get-dashboard-brand-matrix"`
	// Fork (integrations DASHBOARDS-POLISH3-SPEC D5) -- the Brand Usage pane's Languages / Skipped
	// counts, merged onto the matrix rows (core.GetDashboardBrandMatrix).
	GetDashboardSkippedLangs *sqlx.Stmt `query:"get-dashboard-skipped-langs"`

	// Fork (client stats, CLIENT-STATS-SPEC D6/D7) -- the Dashboard's live client panel.
	GetDashboardClients       *sqlx.Stmt `query:"get-dashboard-clients"`
	GetDashboardClientsScoped *sqlx.Stmt `query:"get-dashboard-clients-scoped"`

	// Fork (dashboard counts, integrations DASHBOARD-COUNTS-SPEC R4) -- the Dashboard's live
	// Location panel: the client panel's queries keyed by country.
	GetDashboardCountries       *sqlx.Stmt `query:"get-dashboard-countries"`
	GetDashboardCountriesScoped *sqlx.Stmt `query:"get-dashboard-countries-scoped"`

	InsertSubscriber                *sqlx.Stmt `query:"insert-subscriber"`
	UpsertSubscriber                *sqlx.Stmt `query:"upsert-subscriber"`
	UpsertSubscriberFill            *sqlx.Stmt `query:"upsert-subscriber-fill"`
	UpsertBlocklistSubscriber       *sqlx.Stmt `query:"upsert-blocklist-subscriber"`
	GetSubscriber                   *sqlx.Stmt `query:"get-subscriber"`
	HasSubscriberLists              *sqlx.Stmt `query:"has-subscriber-list"`
	GetSubscribersByEmails          *sqlx.Stmt `query:"get-subscribers-by-emails"`
	LookupSubscribersByEmail        *sqlx.Stmt `query:"lookup-subscribers-by-email"` // Fork (RECONCILE-LOOKUP-SPEC D1).
	GetSubscriberLists              *sqlx.Stmt `query:"get-subscriber-lists"`
	GetSubscriptions                *sqlx.Stmt `query:"get-subscriptions"`
	GetSubscriberListsLazy          *sqlx.Stmt `query:"get-subscriber-lists-lazy"`
	UpdateSubscriber                *sqlx.Stmt `query:"update-subscriber"`
	UpdateSubscriberWithLists       *sqlx.Stmt `query:"update-subscriber-with-lists"`
	BlocklistSubscribers            *sqlx.Stmt `query:"blocklist-subscribers"`
	AddSubscribersToLists           *sqlx.Stmt `query:"add-subscribers-to-lists"`
	DeleteSubscriptions             *sqlx.Stmt `query:"delete-subscriptions"`
	DeleteUnconfirmedSubscriptions  *sqlx.Stmt `query:"delete-unconfirmed-subscriptions"`
	ConfirmSubscriptionOptin        *sqlx.Stmt `query:"confirm-subscription-optin"`
	UnsubscribeSubscribersFromLists *sqlx.Stmt `query:"unsubscribe-subscribers-from-lists"`
	HoldSubscribersLists            *sqlx.Stmt `query:"hold-subscribers-lists"` // Fork (holds).
	DeleteSubscribers               *sqlx.Stmt `query:"delete-subscribers"`
	DeleteBlocklistedSubscribers    *sqlx.Stmt `query:"delete-blocklisted-subscribers"`
	DeleteOrphanSubscribers         *sqlx.Stmt `query:"delete-orphan-subscribers"`
	UnsubscribeByCampaign           *sqlx.Stmt `query:"unsubscribe-by-campaign"`
	// Fork (brand unsubscribe, BRAND-UNSUBSCRIBE-SPEC D4) -- the brand-scoped unsubscribe.
	UnsubscribeBrand *sqlx.Stmt `query:"unsubscribe-brand"`
	// Fork (campaign unsubscribes, MATRIX-EXPORT-UNSUB-SPEC D1-D5) -- the best-effort records written
	// after an unsubscribe that changed rows.
	RecordCampaignUnsubscribe *sqlx.Stmt `query:"record-campaign-unsubscribe"`
	RecordBrandUnsubscribes   *sqlx.Stmt `query:"record-brand-unsubscribes"`
	// Fork (join link, JOIN-LINK-SPEC D4/D7) -- the plan both verbs read, and the one write.
	GetJoinPlan *sqlx.Stmt `query:"get-join-plan"`
	JoinBrand   *sqlx.Stmt `query:"join-brand"`
	ExportSubscriberData            *sqlx.Stmt `query:"export-subscriber-data"`
	GetSubscriberActivity           *sqlx.Stmt `query:"get-subscriber-activity"`

	// Non-prepared arbitrary subscriber queries.
	QuerySubscribers                       string     `query:"query-subscribers"`
	QuerySubscribersCount                  string     `query:"query-subscribers-count"`
	QuerySubscribersCountAll               *sqlx.Stmt `query:"query-subscribers-count-all"`
	QuerySubscribersForExport              string     `query:"query-subscribers-for-export"`
	QuerySubscribersTpl                    string     `query:"query-subscribers-template"`
	DeleteSubscribersByQuery               string     `query:"delete-subscribers-by-query"`
	AddSubscribersToListsByQuery           string     `query:"add-subscribers-to-lists-by-query"`
	BlocklistSubscribersByQuery            string     `query:"blocklist-subscribers-by-query"`
	DeleteSubscriptionsByQuery             string     `query:"delete-subscriptions-by-query"`
	UnsubscribeSubscribersFromListsByQuery string     `query:"unsubscribe-subscribers-from-lists-by-query"`

	CreateList           *sqlx.Stmt `query:"create-list"`
	QueryLists           string     `query:"query-lists"`
	GetLists             *sqlx.Stmt `query:"get-lists"`
	GetListsByOptin      *sqlx.Stmt `query:"get-lists-by-optin"`
	GetCampaignListNames *sqlx.Stmt `query:"get-campaign-list-names"`
	// Fork (brand unsubscribe, BRAND-UNSUBSCRIBE-SPEC D11) -- the confirmation page's branch.
	GetCampaignBrand *sqlx.Stmt `query:"get-campaign-brand"`
	GetListTypes         *sqlx.Stmt `query:"get-list-types"`
	UpdateList           *sqlx.Stmt `query:"update-list"`
	UpdateListsDate      *sqlx.Stmt `query:"update-lists-date"`
	DeleteLists          *sqlx.Stmt `query:"delete-lists"`
	// Fork (sunset v2, SUNSET-V2-SPEC D8) -- the queue countdown write.
	UpdateListSunset *sqlx.Stmt `query:"update-list-sunset"`
	// Fork (list join triggers, LIST-JOIN-TRIGGER-SPEC D4/D6) -- the trigger write and the
	// reconciler's write-back.
	UpdateListTrigger     *sqlx.Stmt `query:"update-list-trigger"`
	UpdateListTriggerSync *sqlx.Stmt `query:"update-list-trigger-sync"`
	// Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D4) -- the list-side guard's count.
	CountListOptoutConflicts *sqlx.Stmt `query:"count-list-optout-conflicts"`
	// Fork (journey lists, integrations JOURNEY-LISTS-SPEC D2) -- the Active switch and its one
	// running-automation definition.
	UpdateListActive        *sqlx.Stmt `query:"update-list-active"`
	GetListRunningEvergreen *sqlx.Stmt `query:"get-list-running-evergreen"`
	// Fork (BRAND-PICKER-SPEC D4) -- the locked-list checks.
	GetLockedLists    *sqlx.Stmt `query:"get-locked-lists"`
	CountListsByName  *sqlx.Stmt `query:"count-lists-by-name"`
	GetDeleteListsByQ *sqlx.Stmt `query:"get-delete-lists-by-query"`
	// Fork (integrations JOURNEY-UX-SPEC A1.1) -- the step-list membership-add check.
	GetStepListAdd *sqlx.Stmt `query:"get-step-list-add"`
	// Fork (journey lists, integrations JOURNEY-LISTS-SPEC D7) -- the subscriber's lists, for the lock.
	GetSubscriberListIDs *sqlx.Stmt `query:"get-subscriber-list-ids"`

	CreateCampaign        *sqlx.Stmt `query:"create-campaign"`
	QueryCampaigns        string     `query:"query-campaigns"`
	GetCampaign           *sqlx.Stmt `query:"get-campaign"`
	GetCampaignForPreview *sqlx.Stmt `query:"get-campaign-for-preview"`
	GetCampaignStats      *sqlx.Stmt `query:"get-campaign-stats"`
	GetCampaignStatus     *sqlx.Stmt `query:"get-campaign-status"`
	GetArchivedCampaigns  *sqlx.Stmt `query:"get-archived-campaigns"`
	CampaignHasLists      *sqlx.Stmt `query:"campaign-has-lists"`

	// Fork (brand analytics, BRAND-ANALYTICS-SPEC D3) -- the Campaign Analytics picker.
	QueryAnalyticsCampaigns *sqlx.Stmt `query:"query-analytics-campaigns"`
	// Fork (campaign mode, integrations CAMPAIGN-MODE-SPEC D2/D6) -- the picker's grouped statement,
	// built at boot (cmd/init.go) from the query-analytics-campaigns text by core.GroupedStmt. Not in
	// any SQL file.
	QueryAnalyticsCampaignsGrouped *sqlx.Stmt `query:"query-analytics-campaigns-grouped"`
	// Review S2 -- the grouped picker's hit step: the same text as its id set (core.IDsStmt).
	QueryAnalyticsCampaignIDs *sqlx.Stmt `query:"query-analytics-campaign-ids"`
	// Fork (campaign matrix, integrations CAMPAIGN-MATRIX-SPEC D4-D10) -- the Campaign Matrix pane,
	// interpolated at boot with the Brand Matrix's tracking-mode constant.
	GetCampaignMatrix *sqlx.Stmt `query:"get-campaign-matrix"`

	// These two queries are read as strings and based on settings.individual_tracking=on/off,
	// are interpolated and copied to view and click counts. Same query, different tables.
	GetCampaignAnalyticsCounts string     `query:"get-campaign-analytics-counts"`
	GetCampaignViewCounts      *sqlx.Stmt `query:"get-campaign-view-counts"`
	GetCampaignClickCounts     *sqlx.Stmt `query:"get-campaign-click-counts"`
	GetCampaignLinkCounts      *sqlx.Stmt `query:"get-campaign-link-counts"`
	GetCampaignBounceCounts    *sqlx.Stmt `query:"get-campaign-bounce-counts"`
	// Fork (campaign send series, integrations CAMPAIGN-SEND-SERIES-SPEC D5) -- sends per bucket from
	// campaign_send_hours (no boot-time interpolation).
	GetCampaignSendCounts *sqlx.Stmt `query:"get-campaign-send-counts"`
	DeleteCampaignViews        *sqlx.Stmt `query:"delete-campaign-views"`
	DeleteCampaignLinkClicks   *sqlx.Stmt `query:"delete-campaign-link-clicks"`
	ExportCampaignViews        *sqlx.Stmt `query:"export-campaign-views"`
	ExportCampaignLinkClicks   *sqlx.Stmt `query:"export-campaign-link-clicks"`

	// Fork (location stats) -- interpolated on boot like the link counts (cmd/init.go).
	GetCampaignCountryCounts *sqlx.Stmt `query:"get-campaign-country-counts"`

	// Fork (client stats, CLIENT-STATS-SPEC D5) -- interpolated on boot like the country counts.
	GetCampaignClientCounts *sqlx.Stmt `query:"get-campaign-client-counts"`

	// Fork (campaign conversions, integrations CAMPAIGN-CONVERSIONS-SPEC D6/D7) -- the one-measure
	// replace (delete + insert in one transaction), the existence check of its campaign ids, the
	// keyset click export (subscriber data, behind subscribers:get_all) and the per-campaign sums.
	DeleteCampaignConversions   *sqlx.Stmt `query:"delete-campaign-conversions"`
	InsertCampaignConversions   *sqlx.Stmt `query:"insert-campaign-conversions"`
	GetExistingCampaignIDs      *sqlx.Stmt `query:"get-existing-campaign-ids"`
	ExportCampaignClicksKeyset  *sqlx.Stmt `query:"export-campaign-clicks-keyset"`
	GetCampaignConversions      *sqlx.Stmt `query:"get-campaign-conversions"`
	GetCampaignConversionOrders *sqlx.Stmt `query:"get-campaign-conversion-orders"`
	// Fork (integrations SYNC-ALL-SPEC D3) -- the latest conversions doc's meta only.
	GetCampaignConversionsMeta *sqlx.Stmt `query:"get-campaign-conversions-meta"`

	// Fork (smart sending look-ahead, integrations SMART-SENDING-LOOKAHEAD-SPEC D6) -- the forecast
	// feed's replace of one (source, expected_at) (delete + insert in one transaction) and its
	// per-feed counts with the switch (no subscriber ids).
	DeleteJourneyDue   *sqlx.Stmt `query:"delete-journey-due"`
	InsertJourneyDue   *sqlx.Stmt `query:"insert-journey-due"`
	GetJourneyDueFeeds *sqlx.Stmt `query:"get-journey-due-feeds"`

	// Fork (shop-link attribution, integrations SHOP-LINK-ATTRIBUTION-SPEC D3) -- interpolated on
	// boot with the link counts' counted expression.
	GetCampaignShopLinkCounts *sqlx.Stmt `query:"get-campaign-shop-link-counts"`

	// Fork (integrations GMAIL-GAP-SPEC D5) -- the Campaign pane's Gmail gap counts, one JSON object.
	GetCampaignGmailGap *sqlx.Stmt `query:"get-campaign-gmail-gap"`

	// Fork (shop-link rate, integrations SHOP-LINK-RATE-SPEC D2/D4) -- the audience snapshot the
	// manager's store takes once per broadcast at claim.
	SnapshotCampaignShopLinkAudience *sqlx.Stmt `query:"snapshot-campaign-shop-link-audience"`

	// Fork (shop-link frozen, integrations SHOP-LINK-FROZEN-SPEC D6) -- the GC of both snapshot
	// tables, run with the click GC.
	DeleteCampaignShopLinkSnapshots *sqlx.Stmt `query:"delete-campaign-shop-link-snapshots"`

	NextCampaigns           *sqlx.Stmt `query:"next-campaigns"`
	GetRunningCampaign      *sqlx.Stmt `query:"get-running-campaign"`
	NextCampaignSubscribers *sqlx.Stmt `query:"next-campaign-subscribers"`
	// Fork (multi-language campaigns) -- see queries/campaigns.sql.
	GetCampaignLangAudience    *sqlx.Stmt `query:"get-campaign-lang-audience"`
	// Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4) -- the switch's live preview.
	GetCampaignSilentAudience *sqlx.Stmt `query:"get-campaign-silent-audience"`
	// Fork (promo series, PROMO-SERIES-SPEC D4/D5) -- the group's live preview and the purchase feed.
	GetCampaignPromoAudience *sqlx.Stmt `query:"get-campaign-promo-audience"`
	UpsertPromoPurchases     *sqlx.Stmt `query:"upsert-promo-purchases"`
	GetPromoPurchasesSummary *sqlx.Stmt `query:"get-promo-purchases-summary"`
	GetPromoPurchasesOrder   *sqlx.Stmt `query:"get-promo-purchases-order"`
	// Fork (charity audience, integrations CHARITY-AUDIENCE-SPEC D5) -- the charity feed.
	UpsertCharityCreators     *sqlx.Stmt `query:"upsert-charity-creators"`
	GetCharityCreatorsSummary *sqlx.Stmt `query:"get-charity-creators-summary"`
	GetCharityCreator         *sqlx.Stmt `query:"get-charity-creator"`
	// Fork (audience select, integrations AUDIENCE-SELECT-SPEC D9/D10) -- the keyset page of the
	// charity feed and the curated-creator registry.
	GetCharityCreatorsPage    *sqlx.Stmt `query:"get-charity-creators-page"`
	UpsertCuratedCreators     *sqlx.Stmt `query:"upsert-curated-creators"`
	GetCuratedCreatorsSummary *sqlx.Stmt `query:"get-curated-creators-summary"`
	GetCuratedCreator         *sqlx.Stmt `query:"get-curated-creator"`
	GetCuratedCreatorsPage    *sqlx.Stmt `query:"get-curated-creators-page"`
	// Fork (SMS Admin, integrations SMS-LINKS-ADMIN-SPEC D8-D10) -- queries/sms.sql: the SMS promo
	// code report (rows, feed, known) and the marking.
	GetSMSPromoRows    *sqlx.Stmt `query:"get-sms-promo-rows"`
	GetSMSPromoFeed    *sqlx.Stmt `query:"get-sms-promo-feed"`
	GetSMSPromoKnown   *sqlx.Stmt `query:"get-sms-promo-known"`
	InsertSMSPromoCode *sqlx.Stmt `query:"insert-sms-promo-code"`
	DeleteSMSPromoCode *sqlx.Stmt `query:"delete-sms-promo-code"`
	GetCampaignUnreachableLang *sqlx.Stmt `query:"get-campaign-unreachable-lang"`
	GetEvergreenSentSplit      *sqlx.Stmt `query:"get-evergreen-sent-split"`
	// Fork (SHALA-CUTOVER-SPEC D9/I8) -- non-English subscribers on a campaign's lists.
	// Fork (click tracking) -- see queries/campaigns.sql.
	GetCampaignAttribCoverage *sqlx.Stmt `query:"get-campaign-attrib-coverage"`
	// Fork (evergreen) -- see queries/evergreen.sql.
	NextEvergreenSubscribers *sqlx.Stmt `query:"next-evergreen-subscribers"`
	GetEvergreenCollision    *sqlx.Stmt `query:"get-evergreen-collision"`
	GetListDelayedEvergreen  *sqlx.Stmt `query:"get-list-delayed-evergreen"`
	MarkEvergreenSent        *sqlx.Stmt `query:"mark-evergreen-sent"`
	ReleaseEvergreenClaim    *sqlx.Stmt `query:"release-evergreen-claim"`
	// Fork (send retry, SEND-RETRY-SPEC D5) -- see queries/campaigns.sql.
	RecordSendFailure        *sqlx.Stmt `query:"record-send-failure"`
	CountSendFailures        *sqlx.Stmt `query:"count-send-failures"`
	// Fork (full-mailbox retry, integrations listmonk/MAILBOX-FULL-RETRY-SPEC D5/D6/D8/D9) -- see
	// queries/resends.sql.
	GetResendCampaign        *sqlx.Stmt `query:"get-resend-campaign"`
	ResendDecide             *sqlx.Stmt `query:"resend-decide"`
	GetCampaignForResend     *sqlx.Stmt `query:"get-campaign-for-resend"`
	MarkResendAttempted      *sqlx.Stmt `query:"mark-resend-attempted"`
	GetUnsentResends         *sqlx.Stmt `query:"get-unsent-resends"`
	GetOneCampaignSubscriber *sqlx.Stmt `query:"get-one-campaign-subscriber"`
	UpdateCampaign           *sqlx.Stmt `query:"update-campaign"`
	UpdateCampaignStatus     *sqlx.Stmt `query:"update-campaign-status"`
	UpdateCampaignCounts     *sqlx.Stmt `query:"update-campaign-counts"`
	UpdateCampaignArchive    *sqlx.Stmt `query:"update-campaign-archive"`
	// Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D2/D3) -- the tags-only write and the tag options.
	UpdateCampaignTags *sqlx.Stmt `query:"update-campaign-tags"`
	GetCampaignTags    *sqlx.Stmt `query:"get-campaign-tags"`
	// Fork (integrations CAMPAIGN-GROUP-EDIT-SPEC D6) -- the group Edit's lock and its fields write.
	LockCampaignSet         *sqlx.Stmt `query:"lock-campaign-set"`
	UpdateCampaignSetFields *sqlx.Stmt `query:"update-campaign-set-fields"`
	RegisterCampaignView     *sqlx.Stmt `query:"register-campaign-view"`
	DeleteCampaign           *sqlx.Stmt `query:"delete-campaign"`
	DeleteCampaigns          *sqlx.Stmt `query:"delete-campaigns"`
	// Fork (campaign action log, integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC) -- see
	// queries/campaign_actions.sql. Insert-only: no statement updates or deletes a row.
	LockCampaignActionState    *sqlx.Stmt `query:"lock-campaign-action-state"`
	InsertCampaignAction       *sqlx.Stmt `query:"insert-campaign-action"`
	InsertSystemCampaignAction *sqlx.Stmt `query:"insert-system-campaign-action"`
	GetCampaignActions         *sqlx.Stmt `query:"get-campaign-actions"`
	QueryCampaignActions       *sqlx.Stmt `query:"query-campaign-actions"`

	InsertMedia *sqlx.Stmt `query:"insert-media"`
	GetMedia    *sqlx.Stmt `query:"get-media"`
	QueryMedia  *sqlx.Stmt `query:"query-media"`
	DeleteMedia *sqlx.Stmt `query:"delete-media"`
	// Fork (integrations LANGUAGE-CLONE-CLEANUP-SPEC D3).
	DeleteUnreferencedMedia *sqlx.Stmt `query:"delete-unreferenced-media"`
	// Fork (dark-mode readiness) -- DARK-MODE-SPEC D4/D5.
	UpdateMediaMeta *sqlx.Stmt `query:"update-media-meta"`
	// Fork (media tags) -- MEDIA-TAGS-SPEC 3.3.
	UpdateMediaTags *sqlx.Stmt `query:"update-media-tags"`
	GetMediaTags    *sqlx.Stmt `query:"get-media-tags"`

	// Fork (brand health) -- queries/brands.sql, BRAND-HEALTH-SPEC D2.
	UpsertBrandHealth     *sqlx.Stmt `query:"upsert-brand-health"`
	GetBrandHealthLatest  *sqlx.Stmt `query:"get-brand-health-latest"`
	GetBrandHealthHistory *sqlx.Stmt `query:"get-brand-health-history"`
	// Fork (brand roles, integrations listmonk/BRAND-ROLES-SPEC D8) -- the one-bit launch state.
	GetBrandsLaunch *sqlx.Stmt `query:"get-brands-launch"`

	// Fork (brand picker) -- queries/brands.sql, BRAND-PICKER-SPEC D1.
	GetBrands           *sqlx.Stmt `query:"get-brands"`
	GetBrand            *sqlx.Stmt `query:"get-brand"`
	CreateBrand         *sqlx.Stmt `query:"create-brand"`
	UpdateBrand         *sqlx.Stmt `query:"update-brand"`
	ReprojectBrandLists *sqlx.Stmt `query:"reproject-brand-lists"`
	// Fork (persona From) -- queries/brands.sql, PERSONA-FROM-SPEC D4.
	UpdateBrandPersonas      *sqlx.Stmt `query:"update-brand-personas"`
	GetCampaignsCarryingFrom *sqlx.Stmt `query:"get-campaigns-carrying-from"`
	// Fork (approved brand logos) -- queries/brands.sql, LOGO-APPROVAL-SPEC D5: the ONE writer of
	// brands.logos_approved / logos_rejected.
	UpdateBrandLogos *sqlx.Stmt `query:"update-brand-logos"`
	// Fork (usage decisions) -- queries/brands.sql, USAGE-DECISIONS-SPEC D4. An INSERT and a SELECT
	// only: the table is append-only (TestNoMutatingQueries, and the v6.2.29 trigger).
	InsertUsageDecision *sqlx.Stmt `query:"insert-usage-decision"`
	GetUsageDecisions   *sqlx.Stmt `query:"get-usage-decisions"`
	GetUsageApprovers   *sqlx.Stmt `query:"get-usage-approvers"`
	// Fork (documentation call-outs) -- queries/docs.sql, DOC-CALLOUTS-SPEC D2. An INSERT and a
	// SELECT only: the table is append-only (TestNoMutatingCalloutQueries, and the v6.2.53 trigger).
	InsertDocCalloutEvent *sqlx.Stmt `query:"insert-doc-callout-event"`
	GetDocCalloutEvents   *sqlx.Stmt `query:"get-doc-callout-events"`

	// Fork (system health) -- queries/system.sql, SES-HEALTH-SPEC D6.
	UpsertSystemHealth     *sqlx.Stmt `query:"upsert-system-health"`
	GetSystemHealthHistory *sqlx.Stmt `query:"get-system-health-history"`

	// Fork (naming standard) -- queries/naming.sql, NAMING-STANDARD-SPEC §4.2.
	RecordFormerName *sqlx.Stmt `query:"record-former-name"`
	GetFormerName    *sqlx.Stmt `query:"get-former-name"`
	RenameCampaign   *sqlx.Stmt `query:"rename-campaign"`
	RenameList       *sqlx.Stmt `query:"rename-list"`
	RenameTemplate   *sqlx.Stmt `query:"rename-template"`

	// Fork (utm_campaign frozen at first send) -- queries/campaign_utm.sql,
	// integrations CAMPAIGN-GROUP-RENAME-SPEC D8-D12.
	GetCampaignUTM         *sqlx.Stmt `query:"get-campaign-utm"`
	FreezeCampaignUTM      *sqlx.Stmt `query:"freeze-campaign-utm"`
	SetCampaignUTM         *sqlx.Stmt `query:"set-campaign-utm"`
	GetUnfrozenCampaignIDs *sqlx.Stmt `query:"get-unfrozen-campaign-ids"`

	// Fork (campaign review) -- queries/reviews.sql, CAMPAIGN-INSPECT-SPEC D5.
	GetCampaignReviewCurrent     *sqlx.Stmt `query:"get-campaign-review-current"`
	InsertCampaignReview         *sqlx.Stmt `query:"insert-campaign-review"`
	UpdateCampaignReviewProgress *sqlx.Stmt `query:"update-campaign-review-progress"`
	UpdateCampaignReviewResult   *sqlx.Stmt `query:"update-campaign-review-result"`
	GetCampaignReviewLatest      *sqlx.Stmt `query:"get-campaign-review-latest"`
	GetCampaignReviewLatestDone  *sqlx.Stmt `query:"get-campaign-review-latest-complete"`
	GetCampaignReviewPrevious    *sqlx.Stmt `query:"get-campaign-review-previous"`
	GetCampaignReviewByJob       *sqlx.Stmt `query:"get-campaign-review-by-job"`
	ExpireRunningReviews         *sqlx.Stmt `query:"expire-running-reviews"`
	InsertReviewDisposition      *sqlx.Stmt `query:"insert-review-disposition"`
	GetReviewDispositions        *sqlx.Stmt `query:"get-review-dispositions"`
	GetReviewDispositionStats    *sqlx.Stmt `query:"get-review-disposition-stats"`
	UpsertStructureVerification  *sqlx.Stmt `query:"upsert-structure-verification"`
	GetStructureVerification     *sqlx.Stmt `query:"get-structure-verification"`
	GetStructureVerifications    *sqlx.Stmt `query:"get-structure-verifications"`
	// Fork (INSPECT-SCOPE-SPEC S13).
	InsertStructureRecord *sqlx.Stmt `query:"insert-structure-record"`
	GetStructureRecords   *sqlx.Stmt `query:"get-structure-records"`

	CreateTemplate     *sqlx.Stmt `query:"create-template"`
	GetTemplates       *sqlx.Stmt `query:"get-templates"`
	UpdateTemplate     *sqlx.Stmt `query:"update-template"`
	SetDefaultTemplate *sqlx.Stmt `query:"set-default-template"`
	DeleteTemplate     *sqlx.Stmt `query:"delete-template"`

	CreateLink        *sqlx.Stmt `query:"create-link"`
	GetLinkURL        *sqlx.Stmt `query:"get-link-url"`
	RegisterLinkClick *sqlx.Stmt `query:"register-link-click"`

	GetSettings         *sqlx.Stmt `query:"get-settings"`
	UpdateSettings      *sqlx.Stmt `query:"update-settings"`
	UpdateSettingsByKey *sqlx.Stmt `query:"update-settings-by-key"`

	// GetStats *sqlx.Stmt `query:"get-stats"`
	RecordBounce                *sqlx.Stmt `query:"record-bounce"`
	QueryBounces                string     `query:"query-bounces"`
	BlocklistBouncedSubscribers *sqlx.Stmt `query:"blocklist-bounced-subscribers"`
	DeleteBounces               *sqlx.Stmt `query:"delete-bounces"`
	DeleteBouncesBySubscriber   *sqlx.Stmt `query:"delete-bounces-by-subscriber"`
	GetDBInfo                   string     `query:"get-db-info"`

	CreateUser         *sqlx.Stmt `query:"create-user"`
	UpdateUser         *sqlx.Stmt `query:"update-user"`
	UpdateUserProfile  *sqlx.Stmt `query:"update-user-profile"`
	UpdateUserLogin    *sqlx.Stmt `query:"update-user-login"`
	SetUserTwoFA       *sqlx.Stmt `query:"set-user-twofa"`
	DeleteUsers        *sqlx.Stmt `query:"delete-users"`
	GetUsers           *sqlx.Stmt `query:"get-users"`
	GetUser            *sqlx.Stmt `query:"get-user"`
	GetAPITokens       *sqlx.Stmt `query:"get-api-tokens"`
	LoginUser          *sqlx.Stmt `query:"login-user"`
	DeleteUserSessions *sqlx.Stmt `query:"delete-user-sessions"`
	// Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D5).
	DeleteUserConnectorSessions *sqlx.Stmt `query:"delete-user-connector-sessions"`

	// Fork (two-factor, integrations PASSKEY-2FA-SPEC).
	LockUserFactors        *sqlx.Stmt `query:"lock-user-factors"`
	GetUserFactors         *sqlx.Stmt `query:"get-user-factors"`
	GetUserPasskeys        *sqlx.Stmt `query:"get-user-passkeys"`
	InsertUserPasskey      *sqlx.Stmt `query:"insert-user-passkey"`
	UpdateUserPasskeyLogin *sqlx.Stmt `query:"update-user-passkey-login"`
	DeleteUserPasskey      *sqlx.Stmt `query:"delete-user-passkey"`
	DeleteUserPasskeys     *sqlx.Stmt `query:"delete-user-passkeys"`
	VerifyUserPassword     *sqlx.Stmt `query:"verify-user-password"`

	CreateRole            *sqlx.Stmt `query:"create-role"`
	GetUserRoles          *sqlx.Stmt `query:"get-user-roles"`
	GetListRoles          *sqlx.Stmt `query:"get-list-roles"`
	UpdateRole            *sqlx.Stmt `query:"update-role"`
	DeleteRole            *sqlx.Stmt `query:"delete-role"`
	// Fork (brand roles, integrations listmonk/BRAND-ROLES-SPEC D5) -- list-role writes take brand
	// grants; the per-list child-row writers (upsert-list-permissions, delete-list-permission) are gone.
	UpdateListRole   *sqlx.Stmt `query:"update-list-role"`
	DeleteRoleBrands *sqlx.Stmt `query:"delete-role-brands"`
	InsertRoleBrands *sqlx.Stmt `query:"insert-role-brands"`
	GetBrandSlugsIn  *sqlx.Stmt `query:"get-brand-slugs-in"`
}

// compileSubscriberQueryTpl takes an arbitrary WHERE expressions
// to filter subscribers from the subscribers table and prepares a query
// out of it using the raw `query-subscribers-template` query template.
// While doing this, a readonly transaction is created and the query is
// dry run on it to ensure that it is indeed readonly.
func (q *Queries) compileSubscriberQueryTpl(searchStr, queryExp string, db *sqlx.DB, subStatus string) (string, error) {
	tx, err := db.BeginTxx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	// There's an arbitrary query condition.
	cond := "TRUE"
	if queryExp != "" {
		cond = queryExp
	}

	// Perform the dry run.
	stmt := strings.ReplaceAll(q.QuerySubscribersTpl, "%query%", cond)
	if _, err := tx.Exec(stmt, true, pq.Int64Array{}, subStatus, searchStr); err != nil {
		return "", err
	}

	return stmt, nil
}

// compileSubscriberQueryTpl takes an arbitrary WHERE expressions and a subscriber
// query template that depends on the filter (eg: delete by query, blocklist by query etc.)
// combines and executes them.
func (q *Queries) ExecSubQueryTpl(searchStr, queryExp, baseQueryTpl string, listIDs []int, db *sqlx.DB, subStatus string, args ...any) error {
	return q.ExecSubQueryTplWith(searchStr, queryExp, baseQueryTpl, listIDs, db, db, subStatus, args...)
}

// ExecSubQueryTplWith is ExecSubQueryTpl with the final write run on an arbitrary
// executor (a transaction). Fork (evergreen) -- lets by-query list writes carry the
// backfill session setting.
func (q *Queries) ExecSubQueryTplWith(searchStr, queryExp, baseQueryTpl string, listIDs []int, db *sqlx.DB, exec sqlx.Execer, subStatus string, args ...any) error {
	// Perform a dry run.
	filterExp, err := q.compileSubscriberQueryTpl(searchStr, queryExp, db, subStatus)
	if err != nil {
		return err
	}

	if len(listIDs) == 0 {
		listIDs = []int{}
	}

	// Insert the subscriber filter query into the target query.
	stmt := strings.ReplaceAll(baseQueryTpl, "%query%", filterExp)

	// First argument is the boolean indicating if the query is a dry run.
	a := append([]any{false, pq.Array(listIDs), subStatus, searchStr}, args...)

	// Execute the query on the DB.
	if _, err := exec.Exec(stmt, a...); err != nil {
		return err
	}
	return nil
}

// GetSubQueryTplWith is ExecSubQueryTplWith for a template whose final statement returns one row
// (fork, brand opt-out guard -- add-subscribers-to-lists-by-query returns skipped_optout), scanned
// into dest.
func (q *Queries) GetSubQueryTplWith(dest any, searchStr, queryExp, baseQueryTpl string, listIDs []int, db *sqlx.DB, run sqlx.Queryer, subStatus string, args ...any) error {
	filterExp, err := q.compileSubscriberQueryTpl(searchStr, queryExp, db, subStatus)
	if err != nil {
		return err
	}
	if len(listIDs) == 0 {
		listIDs = []int{}
	}
	stmt := strings.ReplaceAll(baseQueryTpl, "%query%", filterExp)
	a := append([]any{false, pq.Array(listIDs), subStatus, searchStr}, args...)
	return sqlx.Get(run, dest, stmt, a...)
}
