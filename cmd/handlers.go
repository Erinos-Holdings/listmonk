package main

import (
	"bytes"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

const (
	// stdInputMaxLen is the maximum allowed length for a standard input field.
	stdInputMaxLen = 2000

	// URIs.
	uriAdmin = "/admin"
)

type okResp struct {
	Data any `json:"data"`
}

var (
	reUUID = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
)

// registerHandlers registers HTTP handlers.
func initHTTPHandlers(e *echo.Echo, a *App) {
	// Default error handler.
	e.HTTPErrorHandler = func(err error, c echo.Context) {
		// Generic, non-echo error. Log it.
		if _, ok := err.(*echo.HTTPError); !ok {
			a.log.Println(err.Error())
		}
		e.DefaultHTTPErrorHandler(err, c)
	}

	// Configure CORS middleware if domains are configured.
	if corsOrigins := trustedURLsToCORSOrigins(a.cfg.Security.TrustedURLs); len(corsOrigins) > 0 {
		e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
			AllowOrigins: corsOrigins,
			AllowHeaders: []string{echo.HeaderOrigin, echo.HeaderContentType, echo.HeaderAccept},
		}))
	}

	// =================================================================
	// Authenticated non /api handlers.
	{
		// Attach a middleware to the group that checks for auth.
		g := e.Group("", a.auth.Middleware, func(next echo.HandlerFunc) echo.HandlerFunc {
			return func(c echo.Context) error {
				u := c.Get(auth.UserHTTPCtxKey)

				// On no-auth, redirect to login page
				if _, ok := u.(*echo.HTTPError); ok {
					u, _ := url.Parse(a.urlCfg.LoginURL)
					q := url.Values{}
					q.Set("next", c.Request().RequestURI)
					u.RawQuery = q.Encode()
					return c.Redirect(http.StatusTemporaryRedirect, u.String())
				}

				return next(c)
			}
		})

		// Authenticated endpoints.
		g.GET(path.Join(uriAdmin, ""), a.AdminPage)
		g.GET(path.Join(uriAdmin, "/custom.css"), serveCustomAppearance("admin.custom_css"))
		g.GET(path.Join(uriAdmin, "/custom.js"), serveCustomAppearance("admin.custom_js"))
		// Fork (2026-11-08, user): the internal documentation pages linked from Brands > Usage
		// ("Interval Evidence Brief · AI-generated Journey Campaigns · Shop Link Attribution") are served only to
		// a logged-in user. They live in frontend/public/docs (built to /admin/docs/ in the embedded
		// FS), which no public route serves -- /admin/static/* is the only unauthenticated admin path.
		g.GET(path.Join(uriAdmin, "/docs/:page"), a.AdminDoc)
		g.GET(path.Join(uriAdmin, "/*"), a.AdminPage)
	}

	// =================================================================
	// Authenticated /api/* handlers.
	{
		var (
			// Permission check middleware.
			// Fork (integrations STEPUP-ADMIN-SPEC D1) -- a handler registered under a step-up
			// permission (users, roles, settings writes) is wrapped with the stamp check, which
			// runs after the permission check. The return line below is the file's only use of the
			// auth middleware's Perm: a route registered with it directly would escape the gate
			// (TestPermWrapperIsOnlyPermUse).
			pm = func(next echo.HandlerFunc, perms ...string) echo.HandlerFunc {
				if needsStepUp(perms...) {
					next = a.stepUpGate(next)
				}
				return a.auth.Perm(next, perms...)
			}

			// Attach a middleware to the group that checks for auth.
			g = e.Group("", a.auth.Middleware, func(next echo.HandlerFunc) echo.HandlerFunc {
				return func(c echo.Context) error {
					u := c.Get(auth.UserHTTPCtxKey)

					// On no-auth, respond with a JSON error.
					if err, ok := u.(*echo.HTTPError); ok {
						return err
					}

					return next(c)
				}
			})
		)

		// API endpoints.
		g.GET("/api/health", a.HealthCheck)
		g.GET("/api/config", a.GetServerConfig)
		g.GET("/api/lang/:lang", a.GetI18nLang)
		g.GET("/api/dashboard/charts", a.GetDashboardCharts)
		g.GET("/api/dashboard/counts", a.GetDashboardCounts)
		// Fork (client stats, CLIENT-STATS-SPEC D7) -- behind the same (authenticated-only) gate as the charts.
		g.GET("/api/dashboard/clients", a.GetDashboardClients)
		// Fork (dashboard counts, integrations DASHBOARD-COUNTS-SPEC R4) -- the Location panel, same gate.
		g.GET("/api/dashboard/countries", a.GetDashboardCountries)
		// Fork (integrations DOCS-ASK-SPEC §3.1, D2) -- the Documentation page's "Ask the docs": any
		// logged-in user, the documentation pages' own audience (AdminDoc), so no permission.
		g.POST("/api/docs/ask", a.DocsAsk)
		// Fork (documentation call-outs, integrations listmonk/DOC-CALLOUTS-SPEC D5) -- the Call-outs
		// tab: the GET for any logged-in user or API token (the docs pages' own audience); the writes
		// for a decider only (brands:decide here, canDecide via decideGate in the handlers, as Usage's).
		g.GET("/api/docs/callouts", a.GetDocCallouts)
		g.POST("/api/docs/callouts/publish", pm(a.PublishDocCallouts, "brands:decide"))
		g.POST("/api/docs/callouts/:key", pm(a.PostDocCallout, "brands:decide"))
		// Fork (brand matrix, integrations BRAND-MATRIX-SPEC D7, I4) -- the Brand Matrix pane: the
		// dashboard's scoping plus brands:get, since every row carries the brand's health document.
		g.GET("/api/dashboard/brand-matrix", pm(a.GetDashboardBrandMatrix, "brands:get"))

		g.GET("/api/settings", pm(a.GetSettings, "settings:get"))
		g.PUT("/api/settings", pm(a.UpdateSettings, "settings:manage"))
		g.PUT("/api/settings/:key", pm(a.UpdateSettingsByKey, "settings:manage"))
		g.POST("/api/settings/smtp/test", pm(a.TestSMTPSettings, "settings:manage"))
		g.POST("/api/admin/reload", pm(a.ReloadApp, "settings:manage"))
		g.GET("/api/logs", pm(a.GetLogs, "settings:get"))
		g.GET("/api/events", pm(a.EventStream, "settings:get"))
		g.GET("/api/about", a.GetAboutInfo)

		g.GET("/api/subscribers", pm(a.QuerySubscribers, "subscribers:get_all", "subscribers:get"))
		g.GET("/api/subscribers/:id", pm(hasID(a.GetSubscriber), "subscribers:get_all", "subscribers:get"))
		// Fork (integrations RECONCILE-LOOKUP-SPEC D1, subscribers_lookup.go): 1-500 exact emails in one
		// indexed read. subscribers:get_all ONLY -- never widen it to the list-scoped subscribers:get.
		g.POST("/api/subscribers/lookup", pm(a.LookupSubscribers, "subscribers:get_all"))
		g.GET("/api/subscribers/:id/activity", pm(hasID(a.GetSubscriberActivity), "subscribers:get_all", "subscribers:get"))
		g.GET("/api/subscribers/:id/export", pm(hasID(a.ExportSubscriberData), "subscribers:get_all", "subscribers:get"))
		g.GET("/api/subscribers/:id/bounces", pm(hasID(a.GetSubscriberBounces), "bounces:get"))
		g.DELETE("/api/subscribers/:id/bounces", pm(hasID(a.DeleteSubscriberBounces), "bounces:manage"))
		g.POST("/api/subscribers", pm(a.CreateSubscriber, "subscribers:manage"))
		g.PUT("/api/subscribers/:id", pm(hasID(a.UpdateSubscriber), "subscribers:manage"))
		g.PATCH("/api/subscribers/:id", pm(hasID(a.PatchSubscriber), "subscribers:manage"))
		g.POST("/api/subscribers/:id/optin", pm(hasID(a.SubscriberSendOptin), "subscribers:manage"))
		g.PUT("/api/subscribers/blocklist", pm(a.BlocklistSubscribers, "subscribers:manage"))
		g.PUT("/api/subscribers/:id/blocklist", pm(hasID(a.BlocklistSubscriber), "subscribers:manage"))
		g.PUT("/api/subscribers/lists/:id", pm(a.ManageSubscriberLists, "subscribers:manage"))
		g.PUT("/api/subscribers/lists", pm(a.ManageSubscriberLists, "subscribers:manage"))
		// Fork (brand unsubscribe, BRAND-UNSUBSCRIBE-SPEC D4): unsubscribe from every marketing
		// list of ONE brand. The caller names the brand, never a list set.
		g.PUT("/api/subscribers/brand-unsubscribe", pm(a.BrandUnsubscribeSubscribers, "subscribers:manage"))
		g.DELETE("/api/subscribers/:id", pm(hasID(a.DeleteSubscriber), "subscribers:manage"))
		g.DELETE("/api/subscribers", pm(a.DeleteSubscribers, "subscribers:manage"))

		g.GET("/api/bounces", pm(a.GetBounces, "bounces:get"))
		g.PUT("/api/bounces/blocklist", pm(a.BlocklistBouncedSubscribers, "bounces:manage"))
		g.GET("/api/bounces/:id", pm(hasID(a.GetBounce), "bounces:get"))
		g.DELETE("/api/bounces", pm(a.DeleteBounces, "bounces:manage"))
		g.DELETE("/api/bounces/:id", pm(hasID(a.DeleteBounce), "bounces:manage"))

		// Subscriber operations based on arbitrary SQL queries.
		// These aren't very REST-like.
		g.POST("/api/subscribers/query/delete", pm(a.DeleteSubscribersByQuery, "subscribers:manage"))
		g.PUT("/api/subscribers/query/blocklist", pm(a.BlocklistSubscribersByQuery, "subscribers:manage"))
		g.PUT("/api/subscribers/query/lists", pm(a.ManageSubscriberListsByQuery, "subscribers:manage"))
		g.GET("/api/subscribers/export",
			pm(middleware.GzipWithConfig(middleware.GzipConfig{Level: 9})(a.ExportSubscribers), "subscribers:get_all", "subscribers:get"))

		// Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D10) -- checked in the
		// handlers (importAccess): subscribers:import, or a brand manage grant within limits.
		g.GET("/api/import/subscribers", a.GetImportSubscribers)
		g.GET("/api/import/subscribers/logs", a.GetImportSubscriberStats)
		g.POST("/api/import/subscribers", a.ImportSubscribers)
		g.DELETE("/api/import/subscribers", a.StopImportSubscribers)
		// Fork (import presets). The confirm additionally requires lists:manage_all (checked
		// in the handler) because the target list may not exist yet.
		g.POST("/api/import/subscribers/preset/:key/preview", pm(a.ImportPresetPreview, "subscribers:import"))
		g.POST("/api/import/subscribers/preset/:key", pm(a.ImportPresetStart, "subscribers:import"))
		// Fork (integrations IMPORT-SHEET-SPEC D4) -- the plain-column sheet import; checked in the
		// handlers like the stock import (importAccess, and importStartOpt on preview and confirm).
		g.GET("/api/import/subscribers/sheet/template", a.ImportSheetTemplate)
		g.POST("/api/import/subscribers/sheet/preview", a.ImportSheetPreview)
		g.POST("/api/import/subscribers/sheet", a.ImportSheet)

		// Individual list permissions are applied directly within handleGetLists.
		g.GET("/api/lists", a.GetLists)
		g.GET("/api/lists/:id", hasID(a.GetList))
		// Fork (brand opt-out guard, BRAND-OPTOUT-GUARD-SPEC D9) -- lists:manage_all, or a brand
		// manager creating a private list of their brand: checked in the handler.
		g.POST("/api/lists", a.CreateList)
		// Fork (SKU journey live count, integrations SKU-LIVE-COUNT-SPEC D5) -- the role boundary is
		// in the handler: manage on the list (list_id > 0, the list's brand), else lists:manage_all.
		g.POST("/api/lists/sku-count", a.PostListSkuCount)
		g.PUT("/api/lists/:id", hasID(a.UpdateList))
		// Fork (sunset v2, SUNSET-V2-SPEC D8) -- the queue countdown, list manage permission
		// checked in the handler (the UpdateList posture).
		g.PUT("/api/lists/:id/sunset", hasID(a.PutListSunset))
		// Fork (list join triggers, LIST-JOIN-TRIGGER-SPEC D6) -- the reconciler's write-back;
		// lists:manage_all (its own user, never a per-list role), also checked in the handler.
		g.PUT("/api/lists/:id/trigger-sync", pm(hasID(a.PutListTriggerSync), "lists:manage_all"))
		// Fork (journey lists, JOURNEY-LISTS-SPEC D2) -- the list's Active switch; the list's
		// manage permission, checked in the handler (the UpdateList posture).
		g.PUT("/api/lists/:id/active", hasID(a.PutListActive))
		// Fork (naming standard, NAMING-STANDARD-SPEC D13 §4.2) -- the name-only rename; the handler
		// adds campaigns:review_structure, the list's manage access and the journey lock.
		g.PUT("/api/lists/:id/name", pm(hasID(a.RenameList), "lists:manage_all"))
		g.DELETE("/api/lists", a.DeleteLists)
		g.DELETE("/api/lists/:id", hasID(a.DeleteList))

		g.GET("/api/campaigns", pm(a.GetCampaigns, "campaigns:get_all", "campaigns:get"))
		// Fork (integrations CAMPAIGN-STATUS-FILTER-SPEC D5) -- the Status header dropdown's counts.
		// Exactly GET /api/campaigns' permission middleware; no hasID (a static segment).
		g.GET("/api/campaigns/statuses", pm(a.GetCampaignStatuses, "campaigns:get_all", "campaigns:get"))
		// Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D3) -- the navbar Tag selector's options; the
		// handler includes each half only under that route's own permission. Static, before :id.
		g.GET("/api/campaigns/tags", pm(a.GetCampaignTags, "campaigns:get_all", "campaigns:get", "campaigns:get_analytics"))
		g.GET("/api/campaigns/running/stats", pm(a.GetRunningCampaignStats, "campaigns:get_all", "campaigns:get"))
		// Fork (campaign review, CAMPAIGN-INSPECT-SPEC §3.1). Static segments before :id.
		g.GET("/api/campaigns/reviews/stats", pm(a.GetReviewStats, "campaigns:get_all"))
		// INSPECT-SCOPE-SPEC §2.4: recording an inspection is structure-admin only.
		g.PUT("/api/campaigns/structure-verifications", pm(a.PutStructureVerification, "campaigns:review_structure"))
		g.GET("/api/campaigns/render-canary", pm(a.GetRenderCanary, "campaigns:review"))
		g.POST("/api/campaigns/actions", pm(a.PostCampaignActions, "campaigns:get_all", "campaigns:get")) // Fork (SAFE-ACTION-BODY-SPEC D2): report-only, GET /api/campaigns/:id's permissions.
		// integrations ALT-ON-INSERT-SPEC D4: the in-editor alt generation over an unsaved snapshot.
		g.POST("/api/campaigns/alts", pm(a.GenerateAltsDraft, "campaigns:manage_all", "campaigns:manage"))
		g.GET("/api/campaigns/structure-verifications/:fingerprint", pm(a.GetStructureVerification, "campaigns:get_all", "campaigns:get"))
		g.POST("/api/campaigns/:id/reviews", pm(hasID(a.StartCampaignReview), "campaigns:manage_all", "campaigns:manage"))
		// integrations ALT-AUTOGEN-SPEC D2: the alt generation Inspect runs before the inspection.
		g.POST("/api/campaigns/:id/alts", pm(hasID(a.GenerateCampaignAlts), "campaigns:manage_all", "campaigns:manage"))
		g.GET("/api/campaigns/:id/reviews/latest", pm(hasID(a.GetCampaignReviewLatest), "campaigns:get_all", "campaigns:get"))
		g.GET("/api/campaigns/:id/reviews/previous", pm(hasID(a.GetCampaignReviewPrevious), "campaigns:review"))
		g.POST("/api/campaigns/:id/reviews/dispositions", pm(hasID(a.PostReviewDispositions), "campaigns:manage_all", "campaigns:manage"))
		g.PATCH("/api/campaigns/:id/reviews/:jobId", pm(hasID(a.PatchCampaignReview), "campaigns:review"))
		// integrations LANGUAGE-CLONE-BUTTON-SPEC B2: the Clone dialog's Language clone. campaigns:lang_clone
		// only (each handler also checks manage access to the campaign); static segments (check,
		// blanks) before :jobId.
		g.GET("/api/campaigns/:id/lang-clone/check", pm(hasID(a.GetLangCloneCheck), "campaigns:lang_clone"))
		g.POST("/api/campaigns/:id/lang-clone/blanks", pm(hasID(a.UploadLangCloneBlank), "campaigns:lang_clone"))
		g.DELETE("/api/campaigns/:id/lang-clone/blanks/:fileId", pm(hasID(a.DeleteLangCloneBlank), "campaigns:lang_clone"))
		g.GET("/api/campaigns/:id/lang-clone/blanks/:fileId/thumb", pm(hasID(a.GetLangCloneBlankThumb), "campaigns:lang_clone"))
		g.POST("/api/campaigns/:id/lang-clone", pm(hasID(a.StartLangClone), "campaigns:lang_clone"))
		g.GET("/api/campaigns/:id/lang-clone", pm(hasID(a.GetLangCloneStatus), "campaigns:lang_clone"))
		g.GET("/api/campaigns/:id/lang-clone/:jobId/images/:name", pm(hasID(a.GetLangCloneJobImage), "campaigns:lang_clone"))
		g.POST("/api/campaigns/:id/lang-clone/:jobId/confirm", pm(hasID(a.ConfirmLangClone), "campaigns:lang_clone"))
		g.GET("/api/campaigns/:id", pm(hasID(a.GetCampaign), "campaigns:get_all", "campaigns:get"))
		// Fork (campaign action log, integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC D7): read-only; the
		// per-campaign rows behind exactly GET /api/campaigns/:id's permissions (+ checkCampaignPerm in
		// the handler), every row (deleted campaigns' too) behind campaigns:get_all only. No write route.
		g.GET("/api/campaigns/:id/actions", pm(hasID(a.GetCampaignActions), "campaigns:get_all", "campaigns:get"))
		g.GET("/api/campaign-actions", pm(a.GetAllCampaignActions, "campaigns:get_all"))
		// Fork (60-day opens, SIXTY-DAY-OPENS-SPEC D4): the switch's live preview, read-only, the campaign GET's permissions.
		g.GET("/api/campaigns/:id/silent-audience", pm(hasID(a.GetCampaignSilentAudience), "campaigns:get_all", "campaigns:get"))
		g.GET("/api/campaigns/analytics/:type", pm(a.GetCampaignViewAnalytics, "campaigns:get_analytics"))
		// Fork (campaign conversions, integrations CAMPAIGN-CONVERSIONS-SPEC D7, conversions.go). The
		// click export is SUBSCRIBER data: subscribers:get_all, never campaigns:get_analytics (the
		// external listmonk_bi token holds analytics reads and is denied subscriber data). A static
		// two-segment route, so it never collides with :type. The PUT is the conversions writer's
		// (brands:manage, listmonk_health); the static segment resolves before PUT /api/campaigns/:id.
		g.GET("/api/campaigns/analytics/clicks/export", pm(a.ExportConversionClicks, "subscribers:get_all"))
		g.PUT("/api/campaigns/conversions", pm(a.PutCampaignConversions, "brands:manage"))
		// integrations SYNC-ALL-SPEC D3: the stored conversions doc's meta only (no per-person
		// field) for the navbar sync indicator -- an analytics read. Static, so it resolves before
		// GET /api/campaigns/:id.
		g.GET("/api/campaigns/conversions", pm(a.GetCampaignConversionsMeta, "campaigns:get_analytics"))
		// Fork (smart sending look-ahead, integrations SMART-SENDING-LOOKAHEAD-SPEC D6, journeys_due.go)
		// -- the forecast feed. The PUT is the two Lambda users' (subscribers:manage, which both hold);
		// the GET is the switch and the per-feed counts (no subscriber ids).
		g.PUT("/api/journeys/due", pm(a.PutJourneyDue, "subscribers:manage"))
		g.GET("/api/journeys/due", pm(a.GetJourneyDue, "subscribers:get_all"))
		// Fork (promo series, integrations PROMO-SERIES-SPEC D4/D5, promo.go) -- the purchase feed (the
		// order leg's listmonk_sync writes; the GET is the freshness read, no address) and the Promo
		// series group's live preview (campaigns:manage -- it answers order counts for arbitrary tags,
		// so editors only -- plus the campaign's list permission in the handler).
		g.PUT("/api/promo/purchases", pm(a.PutPromoPurchases, "subscribers:manage"))
		g.GET("/api/promo/purchases", pm(a.GetPromoPurchases, "subscribers:get_all"))
		g.GET("/api/campaigns/:id/promo-audience", pm(hasID(a.GetCampaignPromoAudience), "campaigns:manage_all", "campaigns:manage"))
		// Fork (charity audience, integrations CHARITY-AUDIENCE-SPEC D5, charity.go) -- the charity feed
		// (the Site-Config leg's listmonk_sync writes; the GET is the summary / one creator's row / a
		// keyset page for CreatorMirrorReconcile, AUDIENCE-SELECT-SPEC D10).
		g.PUT("/api/charity/creators", pm(a.PutCharityCreators, "subscribers:manage"))
		g.GET("/api/charity/creators", pm(a.GetCharityCreators, "subscribers:get_all"))
		// Fork (audience select, integrations AUDIENCE-SELECT-SPEC D4/D9, audience.go) -- the Send
		// display's figures for the form's audience and language (read-only, the campaign GET's
		// permissions) and the curated-creator registry (the Creator leg's and the reconciler's
		// listmonk_sync writes; the GET is the summary / one row / a keyset page).
		g.GET("/api/campaigns/:id/audience-preview", pm(hasID(a.GetCampaignAudiencePreview), "campaigns:get_all", "campaigns:get"))
		g.PUT("/api/curated-creators", pm(a.PutCuratedCreators, "subscribers:manage"))
		g.GET("/api/curated-creators", pm(a.GetCuratedCreators, "subscribers:get_all"))
		// Fork (SMS Admin, integrations SMS-LINKS-ADMIN-SPEC D2/D6/D9/D10, sms.go) -- the short-link
		// proxy to the ShortlinksProd admin API and the SMS promo code report and marking. The two
		// reads accept sms:get or sms:manage; every write is sms:manage alone (integrations
		// SMS-READ-SPEC D2). Neither is campaigns:get_analytics or campaigns:manage.
		g.GET("/api/sms/links", pm(a.GetSMSLinks, "sms:get", "sms:manage"))
		g.POST("/api/sms/links", pm(a.CreateSMSLink, "sms:manage"))
		g.PUT("/api/sms/links/:slug", pm(a.UpdateSMSLink, "sms:manage"))
		g.DELETE("/api/sms/links/:slug", pm(a.DeleteSMSLink, "sms:manage"))
		g.GET("/api/sms/promo-codes", pm(a.GetSMSPromoCodes, "sms:get", "sms:manage"))
		g.POST("/api/sms/promo-codes", pm(a.CreateSMSPromoCode, "sms:manage"))
		g.DELETE("/api/sms/promo-codes/:id", pm(hasID(a.DeleteSMSPromoCode), "sms:manage"))
		// Fork (brand analytics, BRAND-ANALYTICS-SPEC D3) -- the Campaign Analytics picker, list-scoped.
		g.GET("/api/analytics/campaigns", pm(a.GetAnalyticsCampaigns, "campaigns:get_analytics"))
		// Fork (campaign matrix, integrations CAMPAIGN-MATRIX-SPEC D10) -- the Campaign Matrix pane,
		// the picker's permission and scoping; GP only for brands:get holders (in the handler).
		g.GET("/api/analytics/campaigns/matrix", pm(a.GetCampaignMatrix, "campaigns:get_analytics"))
		g.GET("/api/campaigns/:id/preview", pm(hasID(a.PreviewCampaign), "campaigns:get_all", "campaigns:get"))
		g.POST("/api/campaigns/:id/preview/archive", pm(hasID(a.PreviewCampaignArchive), "campaigns:get_all", "campaigns:get"))
		g.POST("/api/campaigns/:id/preview", pm(hasID(a.PreviewCampaign), "campaigns:get_all", "campaigns:get"))
		g.POST("/api/campaigns/:id/content", pm(hasID(a.CampaignContent), "campaigns:manage_all", "campaigns:manage"))
		g.POST("/api/campaigns/:id/text", pm(hasID(a.PreviewCampaign), "campaigns:get"))
		g.POST("/api/campaigns/:id/test", pm(hasID(a.TestCampaign), "campaigns:manage_all", "campaigns:manage"))
		g.POST("/api/campaigns", pm(a.CreateCampaign, "campaigns:manage_all", "campaigns:manage"))
		g.PUT("/api/campaigns/:id", pm(hasID(a.UpdateCampaign), "campaigns:manage_all", "campaigns:manage"))
		g.PUT("/api/campaigns/:id/status", pm(hasID(a.UpdateCampaignStatus), "campaigns:send"))
		// Fork (full-mailbox retry, integrations listmonk/MAILBOX-FULL-RETRY-SPEC D5/D9.3,
		// campaign_resend.go) -- campaigns:resend ONLY; campaigns:send / manage / manage_all never
		// stand in for it. The POST adds the status PUT's per-campaign check in the handler.
		g.POST("/api/campaigns/:id/resend", pm(hasID(a.ResendCampaign), "campaigns:resend"))
		g.GET("/api/campaigns/resends/unsent", pm(a.GetUnsentResends, "campaigns:resend"))
		// Fork (naming standard, NAMING-STANDARD-SPEC D13 §4.2) -- the name-only rename. Integrations
		// CAMPAIGN-GROUP-RENAME-SPEC D1: the route admits a campaign editor too; the handler decides --
		// the admin rename pair (manage_all + review_structure) in every status, anyone else only
		// through the per-campaign check and while draft, paused or scheduled.
		g.PUT("/api/campaigns/:id/name", pm(hasID(a.RenameCampaign), "campaigns:manage_all", "campaigns:manage"))
		// Fork (integrations CAMPAIGN-GROUP-RENAME-SPEC D12) -- the admin write of the frozen
		// utm_campaign (the backfill, a correction); the handler adds campaigns:review_structure.
		g.PUT("/api/campaigns/:id/utm-campaign", pm(hasID(a.UpdateCampaignUTM), "campaigns:manage_all"))
		// Fork (integrations CAMPAIGN-TAG-FILTER-SPEC D2) -- the tags-only write in every status,
		// UpdateCampaign's permission (the handler adds its per-campaign list check).
		g.PUT("/api/campaigns/:id/tags", pm(hasID(a.UpdateCampaignTags), "campaigns:manage_all", "campaigns:manage"))
		// Fork (integrations CAMPAIGN-GROUP-EDIT-SPEC D1) -- the group Edit: the anchor's set and its
		// all-or-nothing write, under PUT /api/campaigns/:id's permission (each member's own manage
		// check in the handler).
		g.GET("/api/campaigns/:id/set", pm(hasID(a.GetCampaignSet), "campaigns:manage_all", "campaigns:manage"))
		g.PUT("/api/campaigns/:id/set", pm(hasID(a.UpdateCampaignSet), "campaigns:manage_all", "campaigns:manage"))
		g.PUT("/api/campaigns/:id/archive", pm(hasID(a.UpdateCampaignArchive), "campaigns:manage_all", "campaigns:manage"))
		g.DELETE("/api/campaigns", pm(a.DeleteCampaigns, "campaigns:manage", "campaigns:manage_all"))
		g.DELETE("/api/campaigns/:id", pm(hasID(a.DeleteCampaign), "campaigns:manage_all", "campaigns:manage"))

		// Fork: brand theme proxy for the visual editor's brand swatch row (brand_theme.go).
		// No pm() — public catalog data, any authenticated user; same posture as GetLists.
		g.GET("/api/brands/:slug/theme", a.GetBrandTheme)
		// Fork (brand health) -- BRAND-HEALTH-SPEC D2/D10 (brands.go). The static `health`
		// segment resolves before the :slug param, so /api/brands/health/theme is a history read.
		g.GET("/api/brands/health", pm(a.GetBrandHealth, "brands:get"))
		// Fork (brand roles, integrations BRAND-ROLES-SPEC D8) -- the launch filter's one bit per
		// roster brand. No pm(): any authenticated user, session or token (the handler scopes it).
		// Static and GET-only: no GET /api/brands/:slug exists, and PUT /api/brands/:slug still reaches
		// a brand named launch, so the slug needs no reservation (unlike `health`).
		g.GET("/api/brands/launch", a.GetBrandsLaunch)
		g.GET("/api/brands/health/:brand", pm(a.GetBrandHealthHistory, "brands:get"))
		g.PUT("/api/brands/health", pm(a.PutBrandHealth, "brands:manage"))
		// Fork (brand picker) -- BRAND-PICKER-SPEC D1 (brands.go). GET has no pm(): the list form
		// of a per-list list:manage holder and the Brands page of a brands:get-only user both read
		// it (the GetLists posture). Writes need lists:manage_all, the permission that could write
		// the tags before. The static /api/brands/health routes above resolve before :slug, which
		// is why the slug `health` is reserved (models.BrandProblem). No DELETE (spec §9).
		g.GET("/api/brands", a.GetBrands)
		g.POST("/api/brands", pm(a.CreateBrand, "lists:manage_all"))
		g.PUT("/api/brands/:slug", pm(a.UpdateBrand, "lists:manage_all"))
		// Fork (persona From) -- PERSONA-FROM-SPEC D4 (brands.go). A brand's approved persona
		// display names. Both under lists:manage_all: the GET names campaigns. After the static
		// /api/brands/health routes, so /api/brands/health/personas is a history read, never a
		// brand route (the slug `health` is reserved).
		g.GET("/api/brands/:slug/personas", pm(a.GetBrandPersonas, "lists:manage_all"))
		g.PUT("/api/brands/:slug/personas", pm(a.PutBrandPersonas, "lists:manage_all"))
		// Fork (approved brand logos) -- LOGO-APPROVAL-SPEC D5 (brands.go). The ONE writer of a brand's
		// approved / rejected logo lists, under brands:logos alone (never brands:manage). After the
		// static /api/brands/health routes, so a `health` slug is never a row (404).
		g.POST("/api/brands/:slug/logos", pm(a.PostBrandLogos, "brands:logos"))
		// Fork (system health) -- SES-HEALTH-SPEC D6 (system_health.go). No new permission:
		// whoever may read Brands may read the system rows; the brand-health writer writes them.
		g.GET("/api/system/health/:kind", pm(a.GetSystemHealthHistory, "brands:get"))
		g.PUT("/api/system/health", pm(a.PutSystemHealth, "brands:manage"))
		// Fork (on-demand brand-health refresh) -- BRANDHEALTH-REFRESH-SPEC D2 (system_health.go).
		// brands:manage, not settings:manage (a refresh is not a settings write; no step-up).
		g.POST("/api/system/health/refresh", pm(a.RefreshSystemHealth, "brands:manage"))
		// Fork (usage decisions) -- USAGE-DECISIONS-SPEC D3/D4 (usage_decisions.go). The read is any
		// Brands reader's; the write is registered under brands:decide and the handler then applies
		// canDecide, which also refuses Super Admin (pm lets role 1 through) and every API token.
		g.GET("/api/usage/decisions", pm(a.GetUsageDecisions, "brands:get"))
		g.POST("/api/usage/decisions/:key", pm(a.PostUsageDecision, "brands:decide"))

		g.GET("/api/media", pm(a.GetAllMedia, "media:get"))
		// Fork (media tags) -- MEDIA-TAGS-SPEC 3.4. Registered before /api/media/:id for the
		// reader's benefit; echo resolves the static segment first regardless of order.
		g.GET("/api/media/tags", pm(a.GetMediaTags, "media:get"))
		g.GET("/api/media/:id", pm(hasID(a.GetMedia), "media:get"))
		g.PUT("/api/media/:id/tags", pm(hasID(a.UpdateMediaTags), "media:manage"))
		g.POST("/api/media", pm(a.UploadMedia, "media:manage"))
		g.DELETE("/api/media/:id", pm(hasID(a.DeleteMedia), "media:manage"))
		// Fork (dark-mode readiness) -- DARK-MODE-SPEC D5. Split by permission on purpose:
		// `media:manage` also grants DELETE on live assets, so the read-only verdict a dry
		// run needs must not require it.
		g.GET("/api/media/:id/darkmode", pm(hasID(a.GetMediaDarkmode), "media:get"))
		g.POST("/api/media/:id/reprocess", pm(hasID(a.ReprocessMedia), "media:manage"))

		g.GET("/api/templates", pm(a.GetTemplates, "templates:get"))
		g.GET("/api/templates/:id", pm(hasID(a.GetTemplate), "templates:get"))
		g.GET("/api/templates/:id/preview", pm(hasID(a.PreviewTemplate), "templates:get"))
		g.POST("/api/templates/preview", pm(a.PreviewTemplateBody, "templates:get"))
		g.POST("/api/templates", pm(a.CreateTemplate, "templates:manage"))
		g.PUT("/api/templates/:id", pm(hasID(a.UpdateTemplate), "templates:manage"))
		g.PUT("/api/templates/:id/default", pm(hasID(a.TemplateSetDefault), "templates:manage"))
		// Fork (naming standard, NAMING-STANDARD-SPEC D13 §4.2) -- the name-only rename; the handler
		// adds campaigns:review_structure.
		g.PUT("/api/templates/:id/name", pm(hasID(a.RenameTemplate), "templates:manage"))
		g.DELETE("/api/templates/:id", pm(hasID(a.DeleteTemplate), "templates:manage"))

		g.DELETE("/api/maintenance/subscribers/:type", pm(a.GCSubscribers, "settings:maintain"))
		g.DELETE("/api/maintenance/analytics/:type", pm(a.GCCampaignAnalytics, "settings:maintain"))
		g.GET("/api/maintenance/analytics/:type/export", pm(a.ExportCampaignAnalytics, "settings:maintain"))
		g.DELETE("/api/maintenance/subscriptions/unconfirmed", pm(a.GCSubscriptions, "settings:maintain"))

		g.POST("/api/tx", pm(a.SendTxMessage, "tx:send"))

		g.GET("/api/profile", a.GetUserProfile)
		g.PUT("/api/profile", a.UpdateUserProfile)
		// Fork (two-factor, integrations PASSKEY-2FA-SPEC D6). Factor changes need a step-up stamp
		// on the session (checked in the handlers); an API token never holds one.
		g.GET("/api/profile/twofa", a.GetProfileTwofa)
		g.POST("/api/profile/twofa/stepup", a.StepUp)
		g.POST("/api/profile/twofa/stepup/passkey/begin", a.StepUpPasskeyBegin)
		g.POST("/api/profile/twofa/stepup/passkey/finish", a.StepUpPasskeyFinish)
		g.POST("/api/profile/passkeys/begin", a.AddPasskeyBegin)
		g.POST("/api/profile/passkeys/finish", a.AddPasskeyFinish)
		g.DELETE("/api/profile/passkeys/:id", hasID(a.DeletePasskey))
		g.GET("/api/users", pm(a.GetUsers, "users:get"))
		g.GET("/api/users/:id", pm(hasID(a.GetUser), "users:get"))
		g.POST("/api/users", pm(a.CreateUser, "users:manage"))
		g.PUT("/api/users/:id", pm(hasID(a.UpdateUser), "users:manage"))
		g.DELETE("/api/users", pm(a.DeleteUsers, "users:manage"))
		g.DELETE("/api/users/:id", pm(hasID(a.DeleteUser), "users:manage"))
		g.POST("/api/logout", a.Logout)

		// TOTP 2FA endpoints
		g.GET("/api/users/:id/twofa/totp", hasID(a.GenerateTOTPQR))
		g.PUT("/api/users/:id/twofa", hasID(a.EnableTOTP))
		g.DELETE("/api/users/:id/twofa", hasID(a.DisableTOTP))
		// Fork (two-factor, integrations PASSKEY-2FA-SPEC D8) -- admin "Reset two-factor".
		g.DELETE("/api/users/:id/factors", pm(hasID(a.ResetUserTwofa), "users:manage"))

		g.GET("/api/roles/users", pm(a.GetUserRoles, "roles:get"))
		g.GET("/api/roles/lists", pm(a.GeListRoles, "roles:get"))
		g.POST("/api/roles/users", pm(a.CreateUserRole, "roles:manage"))
		g.POST("/api/roles/lists", pm(a.CreateListRole, "roles:manage"))
		g.PUT("/api/roles/users/:id", pm(hasID(a.UpdateUserRole), "roles:manage"))
		g.PUT("/api/roles/lists/:id", pm(hasID(a.UpdateListRole), "roles:manage"))
		g.DELETE("/api/roles/:id", pm(hasID(a.DeleteRole), "roles:manage"))

		if a.cfg.BounceWebhooksEnabled {
			// Private authenticated bounce endpoint.
			g.POST("/webhooks/bounce", pm(a.BounceWebhook, "webhooks:post_bounce"))
		}
	}

	// =================================================================
	// Public API endpoints.
	{
		// Public unauthenticated endpoints.
		g := e.Group("")

		if a.cfg.BounceWebhooksEnabled {
			// Public bounce endpoints for webservices like SES.
			g.POST("/webhooks/service/:service", a.BounceWebhook)
		}

		// Fork (integrations DISABLED-USER-SESSIONS-SPEC D6): no landing page. Its lone "Login" link
		// read as a sign-in step while a valid session passed straight through; / goes to the admin,
		// which sends anyone without a session to the real login page.
		g.GET("/", func(c echo.Context) error {
			return c.Redirect(http.StatusFound, uriAdmin)
		})

		// Public admin endpoints (login page, OIDC endpoints, password reset).
		g.GET(path.Join(uriAdmin, "/login"), a.LoginPage)
		g.POST(path.Join(uriAdmin, "/login"), a.LoginPage)
		g.GET(path.Join(uriAdmin, "/login/twofa"), a.TwofaPage)
		g.POST(path.Join(uriAdmin, "/login/twofa"), a.TwofaPage)
		// Fork (two-factor, integrations PASSKEY-2FA-SPEC D5). All under /admin/login/, so the edge
		// login rate limit covers them.
		g.POST(path.Join(uriAdmin, "/login/twofa/passkey/begin"), a.TwofaPasskeyBegin)
		g.POST(path.Join(uriAdmin, "/login/twofa/passkey/finish"), a.TwofaPasskeyFinish)
		g.GET(path.Join(uriAdmin, "/login/enroll"), a.EnrollPage)
		g.POST(path.Join(uriAdmin, "/login/enroll"), a.EnrollPage)
		g.POST(path.Join(uriAdmin, "/login/enroll/passkey/begin"), a.EnrollPasskeyBegin)
		g.POST(path.Join(uriAdmin, "/login/enroll/passkey/finish"), a.EnrollPasskeyFinish)
		// Fork (first sign-in password, integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D3) -- under
		// /admin/login/ like the pages above, so the edge login rate limit covers it.
		g.GET(path.Join(uriAdmin, "/login/password"), a.PasswordPage)
		g.POST(path.Join(uriAdmin, "/login/password"), a.PasswordPage)
		g.GET(path.Join(uriAdmin, "/forgot"), a.ForgotPage)
		g.POST(path.Join(uriAdmin, "/forgot"), a.ForgotPage)
		g.GET(path.Join(uriAdmin, "/reset"), a.ResetPage)
		g.POST(path.Join(uriAdmin, "/reset"), a.ResetPage)

		if a.cfg.Security.OIDC.Enabled {
			g.POST("/auth/oidc", a.OIDCLogin)
			g.GET("/auth/oidc", a.OIDCFinish)
		}

		// Public APIs.
		g.GET("/api/public/lists", a.GetPublicLists)
		g.POST("/api/public/subscription", a.PublicSubscription)
		g.GET("/api/public/captcha/altcha", a.AltchaChallenge)
		if a.cfg.EnablePublicArchive {
			g.GET("/api/public/archive", a.GetCampaignArchives)
		}

		// /public/static/* file server is registered in initHTTPServer().
		// Public subscriber facing views.
		g.GET("/subscription/form", a.SubscriptionFormPage)
		g.POST("/subscription/form", a.SubscriptionForm)
		g.GET("/subscription/:campUUID/:subUUID", noIndex(a.hasUUID(a.hasSub(a.SubscriptionPage), "campUUID", "subUUID")))
		g.POST("/subscription/:campUUID/:subUUID", a.hasUUID(a.hasSub(a.SubscriptionPrefs), "campUUID", "subUUID"))
		// Fork (join link, JOIN-LINK-SPEC D1) -- the {{ JoinURL }} route. The GET only renders; no
		// HEAD route is registered (405, nothing written). The static `join` segment is matched
		// ahead of the :campUUID param above.
		g.GET("/subscription/join/:campUUID/:subUUID", noIndex(a.hasUUID(a.hasSub(a.JoinPage), "campUUID", "subUUID")))
		g.POST("/subscription/join/:campUUID/:subUUID", a.hasUUID(a.hasSub(a.JoinConfirm), "campUUID", "subUUID"))
		g.GET("/subscription/optin/:subUUID", noIndex(a.hasUUID(a.hasSub(a.OptinPage), "subUUID")))
		g.POST("/subscription/optin/:subUUID", a.hasUUID(a.hasSub(a.OptinPage), "subUUID"))
		g.POST("/subscription/export/:subUUID", a.hasUUID(a.hasSub(a.SelfExportSubscriberData), "subUUID"))
		g.POST("/subscription/wipe/:subUUID", a.hasUUID(a.hasSub(a.WipeSubscriberData), "subUUID"))
		g.GET("/link/:linkUUID/:campUUID/:subUUID", noIndex(a.hasUUID(a.LinkRedirect, "linkUUID", "campUUID", "subUUID")))
		g.GET("/campaign/:campUUID/:subUUID", noIndex(a.hasUUID(a.ViewCampaignMessage, "campUUID", "subUUID")))
		g.GET("/campaign/:campUUID/:subUUID/px.png", noIndex(a.hasUUID(a.RegisterCampaignView, "campUUID", "subUUID")))

		if a.cfg.EnablePublicArchive {
			g.GET("/archive", a.CampaignArchivesPage)
			g.GET("/archive.xml", a.GetCampaignArchivesFeed)
			g.GET("/archive/:id", a.CampaignArchivePage)
			g.GET("/archive/latest", a.CampaignArchivePageLatest)
		}

		g.GET("/public/custom.css", serveCustomAppearance("public.custom_css"))
		g.GET("/public/custom.js", serveCustomAppearance("public.custom_js"))

		// Public health API endpoint.
		g.GET("/health", a.HealthCheck)
		g.GET("/robots.txt", a.RobotsTxt)

		// 404 pages.
		g.RouteNotFound("/*", func(c echo.Context) error {
			return c.Render(http.StatusNotFound, tplMessage,
				makeMsgTpl("404 - "+a.i18n.T("public.notFoundTitle"), "", ""))
		})
		g.RouteNotFound("/api/*", func(c echo.Context) error {
			return echo.NewHTTPError(http.StatusNotFound, "404 unknown endpoint")
		})
		g.RouteNotFound("/admin/*", func(c echo.Context) error {
			return echo.NewHTTPError(http.StatusNotFound, "404 page not found")
		})
	}
}

// AdminPage is the root handler that renders the Javascript admin frontend.
func (a *App) AdminPage(c echo.Context) error {
	b, err := a.fs.Read(path.Join(uriAdmin, "/index.html"))
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, err.Error())
	}

	b = bytes.ReplaceAll(b, []byte("asset_version"), []byte(a.cfg.AssetVersion))

	return c.HTMLBlob(http.StatusOK, b)
}

// reDocPage is the shape of an internal documentation page's name: a plain slug, so the path read
// from the embedded FS can never leave /admin/docs/.
var reDocPage = regexp.MustCompile(`^[a-z0-9-]+$`)

// AdminDoc serves one internal documentation page (frontend/public/docs/<page>.html) to an
// authenticated user; see the route's comment. An unknown or ill-formed name is a 404.
func (a *App) AdminDoc(c echo.Context) error {
	name := c.Param("page")
	if !reDocPage.MatchString(name) || !docVisible(c, name) {
		return echo.NewHTTPError(http.StatusNotFound, "404 page not found")
	}
	b, err := a.fs.Read(path.Join(uriAdmin, "/docs", name+".html"))
	if err != nil {
		return echo.NewHTTPError(http.StatusNotFound, "404 page not found")
	}
	// Fork (integrations listmonk/DOC-CALLOUTS-SPEC D4): published call-outs applied, as for every
	// reader (docPages too).
	// Fork (2026-12-09): every page gets the collapsible sections (docs_sections.go).
	return c.HTMLBlob(http.StatusOK, withDocSections(a.applyCallouts(name, b)))
}

// HealthCheck is a healthcheck endpoint that returns a 200 response.
func (a *App) HealthCheck(c echo.Context) error {
	return c.JSON(http.StatusOK, okResp{true})
}

// RobotsTxt serves the robots.txt file from the static filesystem.
func (a *App) RobotsTxt(c echo.Context) error {
	b, err := a.fs.Read("/public/static/robots.txt")
	if err != nil {
		return echo.NewHTTPError(http.StatusNotFound, "robots.txt not found")
	}
	return c.Blob(http.StatusOK, "text/plain; charset=utf-8", b)
}

// serveCustomAppearance serves the given custom CSS/JS appearance blob
// meant for customizing public and admin pages from the admin settings UI.
func serveCustomAppearance(name string) echo.HandlerFunc {
	return func(c echo.Context) error {
		var (
			app = c.Get("app").(*App)

			out []byte
			hdr string
		)

		switch name {
		case "admin.custom_css":
			out = app.cfg.Appearance.AdminCSS
			hdr = "text/css; charset=utf-8"

		case "admin.custom_js":
			out = app.cfg.Appearance.AdminJS
			hdr = "application/javascript; charset=utf-8"

		case "public.custom_css":
			out = app.cfg.Appearance.PublicCSS
			hdr = "text/css; charset=utf-8"

		case "public.custom_js":
			out = app.cfg.Appearance.PublicJS
			hdr = "application/javascript; charset=utf-8"
		}

		return c.Blob(http.StatusOK, hdr, out)
	}
}

// hasUUID middleware validates the UUID string format for a given set of params.
func (a *App) hasUUID(next echo.HandlerFunc, params ...string) echo.HandlerFunc {
	return func(c echo.Context) error {
		for _, p := range params {
			if !reUUID.MatchString(c.Param(p)) {
				return c.Render(http.StatusBadRequest, tplMessage, makeMsgTpl(a.i18n.T("public.errorTitle"), "",
					a.i18n.T("globals.messages.invalidUUID")))
			}
		}
		return next(c)
	}
}

// hasID middleware validates the :id param in the URL and sets its int value in the context.
func hasID(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, _ := strconv.Atoi(c.Param("id"))
		if id < 1 {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid ID")
		}

		c.Set("id", id)
		return next(c)
	}
}

// hasSub middleware checks if a subscriber exists given the UUID
// param in a request.
func (a *App) hasSub(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		subUUID := c.Param("subUUID")

		if _, err := a.core.GetSubscriber(0, subUUID, ""); err != nil {
			if er, ok := err.(*echo.HTTPError); ok && er.Code == http.StatusBadRequest {
				return c.Render(http.StatusNotFound, tplMessage,
					makeMsgTpl(a.i18n.T("public.notFoundTitle"), "", er.Message.(string)))
			}

			a.log.Printf("error checking subscriber existence: %v", err)
			return c.Render(http.StatusInternalServerError, tplMessage,
				makeMsgTpl(a.i18n.T("public.errorTitle"), "", a.i18n.T("public.errorProcessingRequest")))
		}

		return next(c)
	}
}

// noIndex adds the HTTP header requesting robots to not crawl the page.
func noIndex(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		c.Response().Header().Set("X-Robots-Tag", "noindex")
		return next(c)
	}
}

// getID returns the :id param from the URL parsed and stored as an int by the hasID middleware.
func getID(c echo.Context) int {
	return c.Get("id").(int)
}

// trustedURLsToCORSOrigins takes a list of trusted URLs and returns a list of
// unique origin domains to be used in CORS middleware configuration, including '*' if it exists.
func trustedURLsToCORSOrigins(urls []string) []string {
	mp := map[string]struct{}{}

	for _, s := range urls {
		if s == "*" {
			mp[s] = struct{}{}
		}

		u, err := url.ParseRequestURI(s)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		s = u.Scheme + "://" + u.Host
		mp[s] = struct{}{}
	}

	out := make([]string, 0, len(mp))
	for u := range mp {
		out = append(out, u)
	}

	return out
}
