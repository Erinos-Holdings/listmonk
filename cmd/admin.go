package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"syscall"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/captcha"
	"github.com/knadh/listmonk/internal/subimporter"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	null "gopkg.in/volatiletech/null.v6"
)

type serverConfig struct {
	RootURL            string `json:"root_url"`
	FromEmail          string `json:"from_email"`
	PublicSubscription struct {
		Enabled          bool        `json:"enabled"`
		CaptchaEnabled   bool        `json:"captcha_enabled"`
		CaptchaProvider  null.String `json:"captcha_provider"`
		CaptchaKey       null.String `json:"captcha_key"`
		AltchaComplexity int         `json:"altcha_complexity"`
		RedirectURLs     []string    `json:"redirect_urls"`
	} `json:"public_subscription"`
	Privacy struct {
		DisableTracking    bool `json:"disable_tracking"`
		IndividualTracking bool `json:"individual_tracking"`
	} `json:"privacy"`
	MediaProvider string          `json:"media_provider"`
	Messengers    []string        `json:"messengers"`
	Langs         []i18nLang      `json:"langs"`
	Lang          string          `json:"lang"`
	Permissions   json.RawMessage `json:"permissions"`
	Update        *AppUpdate      `json:"update"`
	NeedsRestart  bool            `json:"needs_restart"`
	HasLegacyUser bool            `json:"has_legacy_user"`
	// Fork (evergreen) -- app.evergreen_enable, gates the campaign form checkbox.
	EvergreenEnabled bool `json:"evergreen_enabled"`
	// Fork (multi-language campaigns) -- app.lang_enable, gates the campaign form Language select.
	LangEnabled bool   `json:"lang_enabled"`
	Version     string `json:"version"`
	// Fork (click tracking) -- app.link_fallback_url / app.utm_enable, for the campaign UI's
	// personalized-link hints.
	LinkFallbackURL string `json:"link_fallback_url"`
	UTMEnabled      bool   `json:"utm_enabled"`
	// Fork (import presets) -- the {key, name} of every loaded preset; empty hides the buttons.
	ImportPresets []subimporter.PresetInfo `json:"import_presets"`
	// Fork (integrations IMPORT-SHEET-SPEC D7) -- the sheet import's accepted headers, the parser's
	// own set (subimporter.SheetHeaders), for the Import page's help text.
	ImportSheet struct {
		Headers []string `json:"headers"`
	} `json:"import_sheet"`
	// Fork (campaign review, CAMPAIGN-INSPECT-SPEC D12) -- app.review_url is set: the SPA shows
	// Inspect and the gated Start; false keeps the pre-release Start button.
	ReviewEnabled bool `json:"review_enabled"`
	// Fork (on-demand brand-health refresh, BRANDHEALTH-REFRESH-SPEC D3) -- app.health_refresh_url
	// and its secret are set: the SES pane shows "Recompute now" to brands:manage holders. Only
	// the boolean -- never the URL or the secret.
	HealthRefreshEnabled bool `json:"health_refresh_enabled"`
	// Fork (audience select, integrations AUDIENCE-SELECT-SPEC D1) -- the audience registry
	// (models.Audiences: key + i18n label key), the campaign page's Audience options. The page never
	// keeps a JS copy.
	Audiences []models.AudienceDef `json:"audiences"`
}

// GetServerConfig returns general server config.
func (a *App) GetServerConfig(c echo.Context) error {
	out := serverConfig{
		RootURL:          a.urlCfg.RootURL,
		FromEmail:        a.cfg.FromEmail,
		Lang:             a.cfg.Lang,
		Permissions:      a.cfg.PermissionsRaw,
		HasLegacyUser:    a.cfg.HasLegacyUser,
		EvergreenEnabled: a.cfg.EvergreenEnabled,
		LangEnabled:      a.cfg.LangEnabled,
		LinkFallbackURL:  a.cfg.LinkFallbackURL,
		UTMEnabled:       a.cfg.UTMEnable,
		ImportPresets:    make([]subimporter.PresetInfo, 0, len(a.importPresets)),
		ReviewEnabled:    reviewEnabled(),
		Audiences:        models.Audiences,
		Privacy: struct {
			DisableTracking    bool `json:"disable_tracking"`
			IndividualTracking bool `json:"individual_tracking"`
		}{
			DisableTracking:    a.cfg.Privacy.DisableTracking,
			IndividualTracking: a.cfg.Privacy.IndividualTracking,
		},
	}
	out.PublicSubscription.Enabled = a.cfg.EnablePublicSubPage
	out.ImportSheet.Headers = subimporter.SheetHeaders()
	out.HealthRefreshEnabled = healthRefreshEnabled()
	for i := range a.importPresets {
		out.ImportPresets = append(out.ImportPresets, a.importPresets[i].Info())
	}
	for _, d := range a.cfg.Security.TrustedURLs {
		if d == "*" {
			continue
		}
		out.PublicSubscription.RedirectURLs = append(out.PublicSubscription.RedirectURLs, d)
	}

	// CAPTCHA.
	if a.cfg.Security.Captcha.Altcha.Enabled {
		out.PublicSubscription.CaptchaEnabled = true
		out.PublicSubscription.CaptchaProvider = null.StringFrom(captcha.ProviderAltcha)
		out.PublicSubscription.AltchaComplexity = a.cfg.Security.Captcha.Altcha.Complexity
	} else if a.cfg.Security.Captcha.HCaptcha.Enabled {
		out.PublicSubscription.CaptchaEnabled = true
		out.PublicSubscription.CaptchaProvider = null.StringFrom(captcha.ProviderHCaptcha)
		out.PublicSubscription.CaptchaKey = null.StringFrom(a.cfg.Security.Captcha.HCaptcha.Key)
	}

	out.MediaProvider = a.cfg.MediaUpload.Provider

	// Language list.
	langList, err := getI18nLangList(a.fs)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError,
			fmt.Sprintf("Error loading language list: %v", err))
	}
	out.Langs = langList

	out.Messengers = make([]string, 0, len(a.messengers))
	for _, m := range a.messengers {
		out.Messengers = append(out.Messengers, m.Name())
	}

	a.Lock()
	out.NeedsRestart = a.needsRestart
	out.Update = a.update
	a.Unlock()
	out.Version = versionString

	return c.JSON(http.StatusOK, okResp{out})
}

// dashboardScope (fork, global brand, integrations GLOBAL-BRAND-SPEC D5) is the Dashboard's read
// decision: scoped=false is the unscoped read (blanket list access, no list_id -- the counts and
// charts are live statements run unscoped, the client and Location panels their unscoped queries); scoped=true
// is the live scoped queries over listIDs, with allCampaigns their campaigns get_all argument.
type dashboardScope struct {
	scoped       bool
	listIDs      []int
	allCampaigns bool
}

// dashboardListScope (fork, global brand, GLOBAL-BRAND-SPEC D5, I1, I7) is the ONE rule the three
// Dashboard reads share. No list_id is today's behaviour exactly -- blanket list access reads the
// materialized views; a list-scoped user reads the scoped queries over their permitted lists with
// allCampaigns = campaigns:get_all (BRAND-ANALYTICS-SPEC D7). A list_id (the global brand
// selector's effective list set, repeatable) reads the scoped queries over permitted ∩ list_id
// (FilterListsByPerm; the ids unchanged under blanket access), and allCampaigns is FALSE whatever
// the user's grants: a brand's campaigns are those with ANY campaign_lists row on the scope --
// get_all widens which campaigns a user may read, not which are the brand's. The selector itself
// never reaches the server (S1); this is permission ∩ request, as every other list filter.
//
// Fork (brand roles, integrations listmonk/BRAND-ROLES-SPEC D3) -- the Dashboard is an analytics
// site: its scope is the AnalyticsScope (get|manage lists plus the analytics-level ones), and a
// list_id is intersected with it (FilterAnalyticsLists), never with FilterListsByPerm, so an
// analytics brand selected in the navbar reads its own lists (S2).
func dashboardListScope(user auth.User, qp url.Values) (dashboardScope, error) {
	hasAll, permitted := user.AnalyticsScope()

	raw, ok := qp["list_id"]
	if !ok || len(raw) == 0 {
		if hasAll {
			return dashboardScope{}, nil
		}
		return dashboardScope{scoped: true, listIDs: permitted, allCampaigns: user.HasPerm(auth.PermCampaignsGetAll)}, nil
	}

	ids, err := parseStringIDs(raw)
	if err != nil {
		return dashboardScope{}, err
	}
	if hasAll {
		return dashboardScope{scoped: true, listIDs: ids, allCampaigns: false}, nil
	}
	out := user.FilterAnalyticsLists(ids)
	return dashboardScope{scoped: true, listIDs: out, allCampaigns: false}, nil
}

// dashboardScopeFor is dashboardListScope on a request, with a malformed list_id as a 400.
func (a *App) dashboardScopeFor(c echo.Context) (dashboardScope, error) {
	sc, err := dashboardListScope(auth.GetUser(c), c.QueryParams())
	if err != nil {
		return sc, echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("globals.messages.errorInvalidIDs", "error", err.Error()))
	}
	return sc, nil
}

// dashboardLang (fork, integrations GLOBAL-LANG-SPEC D5/D6/D9, I7) is the Dashboard and Brand
// Matrix reads' optional language: absent or '' is All, otherwise exactly one of
// models.CampaignLangs; anything else is an error (a 400). It narrows rows the scope already
// permits and is bound as a SQL parameter -- never a permission input, never interpolated.
func dashboardLang(qp url.Values) (string, error) {
	l := qp.Get("lang")
	if l == "" || models.IsCampaignLang(l) {
		return l, nil
	}
	return "", fmt.Errorf("invalid lang %q", l)
}

// dashboardLangFor is dashboardLang on a request, with an invalid lang as a 400.
func (a *App) dashboardLangFor(c echo.Context) (string, error) {
	l, err := dashboardLang(c.QueryParams())
	if err != nil {
		return "", echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "lang"))
	}
	return l, nil
}

// GetDashboardCharts returns chart data points to render ont he dashboard.
func (a *App) GetDashboardCharts(c echo.Context) error {
	// Fork (brand analytics, BRAND-ANALYTICS-SPEC D6/D7; global brand, GLOBAL-BRAND-SPEC D5) -- a
	// list-scoped user, or any list_id, reads live, scoped charts; blanket list access with no
	// list_id reads the same live statement unscoped (integrations DASHBOARD-SENDS-SPEC D2 -- no
	// longer mat_dashboard_charts). GLOBAL-LANG-SPEC D5 -- an optional lang narrows the campaigns
	// and makes the sends listmonk's own (sends_source). CAMPAIGN-TAG-FILTER-SPEC D6/D7 -- an
	// optional tag, the same.
	lang, err := a.dashboardLangFor(c)
	if err != nil {
		return err
	}
	tag, err := a.tagFor(c.QueryParams())
	if err != nil {
		return err
	}
	sc, err := a.dashboardScopeFor(c)
	if err != nil {
		return err
	}
	if sc.scoped {
		out, err := a.core.GetDashboardChartsScoped(sc.listIDs, sc.allCampaigns, lang, tag)
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, okResp{out})
	}

	// Get the chart data from the DB.
	out, err := a.core.GetDashboardCharts(lang, tag)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// GetDashboardCounts returns stats counts to show on the dashboard.
func (a *App) GetDashboardCounts(c echo.Context) error {
	// Fork (brand analytics, BRAND-ANALYTICS-SPEC D6/D7; global brand, GLOBAL-BRAND-SPEC D5) -- as
	// GetDashboardCharts: list-scoped users and any list_id get live counts over the scope
	// (scoped: true), never the global numbers. GLOBAL-LANG-SPEC D5 -- an optional lang.
	// CAMPAIGN-TAG-FILTER-SPEC D7 -- an optional tag.
	lang, err := a.dashboardLangFor(c)
	if err != nil {
		return err
	}
	tag, err := a.tagFor(c.QueryParams())
	if err != nil {
		return err
	}
	sc, err := a.dashboardScopeFor(c)
	if err != nil {
		return err
	}
	if sc.scoped {
		out, err := a.core.GetDashboardCountsScoped(sc.listIDs, sc.allCampaigns, lang, tag)
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, okResp{out})
	}

	// Fork (dashboard counts, integrations DASHBOARD-COUNTS-SPEC D5) -- the unscoped read is the
	// same live query over every list and campaign (scoped: false), no longer mat_dashboard_counts.
	out, err := a.core.GetDashboardCounts(lang, tag)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// GetDashboardBrandMatrix returns the Dashboard's Brand Matrix rows (fork, brand matrix,
// integrations BRAND-MATRIX-SPEC D3/D7): one row per brand of the scope's lists, scoped exactly as
// the counts and charts (dashboardScopeFor -- permitted ∩ list_id; blanket access with no list_id
// is every list). Registered behind brands:get (handlers.go) on top of the authenticated dashboard
// gate, because each row carries the brand's health document. The campaigns get_all argument does
// not apply: a brand's campaigns are those on its lists.
func (a *App) GetDashboardBrandMatrix(c echo.Context) error {
	// GLOBAL-LANG-SPEC D6 -- an optional lang. CAMPAIGN-TAG-FILTER-SPEC D6/D7 -- an optional tag.
	lang, err := a.dashboardLangFor(c)
	if err != nil {
		return err
	}
	tag, err := a.tagFor(c.QueryParams())
	if err != nil {
		return err
	}
	sc, err := a.dashboardScopeFor(c)
	if err != nil {
		return err
	}

	out, err := a.core.GetDashboardBrandMatrix(sc.listIDs, !sc.scoped, lang, tag)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// GetDashboardClients returns the Dashboard's per-email-client views and clicks (fork, client
// stats, integrations CLIENT-STATS-SPEC D6). The scoped variant is selected exactly as in
// GetDashboardCharts (dashboardListScope, GLOBAL-BRAND-SPEC D5): a list-scoped user, or any
// list_id, gets the rollup over the scope; blanket list access with no list_id is every campaign.
// The panel's own ?brand= picker is gone (GLOBAL-BRAND-SPEC D5, superseding CLIENT-STATS-SPEC D7):
// the global brand selector's list_id is the one filter.
func (a *App) GetDashboardClients(c echo.Context) error {
	// GLOBAL-LANG-SPEC D5 -- an optional lang (both statements). CAMPAIGN-TAG-FILTER-SPEC D7 -- and tag.
	lang, err := a.dashboardLangFor(c)
	if err != nil {
		return err
	}
	tag, err := a.tagFor(c.QueryParams())
	if err != nil {
		return err
	}
	sc, err := a.dashboardScopeFor(c)
	if err != nil {
		return err
	}
	if sc.scoped {
		rows, err := a.core.GetDashboardClientsScoped(sc.listIDs, sc.allCampaigns, lang, tag)
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, okResp{models.DashboardClients{Scoped: true, Clients: rows}})
	}

	rows, err := a.core.GetDashboardClients(lang, tag)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{models.DashboardClients{Clients: rows}})
}

// GetDashboardCountries returns the Dashboard's per-country views and clicks (fork, dashboard
// counts, integrations DASHBOARD-COUNTS-SPEC R4): GetDashboardClients keyed by country, with the
// same dashboardScopeFor branching, window and raw count.
func (a *App) GetDashboardCountries(c echo.Context) error {
	// GLOBAL-LANG-SPEC D5 -- an optional lang (both statements). CAMPAIGN-TAG-FILTER-SPEC D7 -- and tag.
	lang, err := a.dashboardLangFor(c)
	if err != nil {
		return err
	}
	tag, err := a.tagFor(c.QueryParams())
	if err != nil {
		return err
	}
	sc, err := a.dashboardScopeFor(c)
	if err != nil {
		return err
	}
	if sc.scoped {
		rows, err := a.core.GetDashboardCountriesScoped(sc.listIDs, sc.allCampaigns, lang, tag)
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, okResp{models.DashboardCountries{Scoped: true, Countries: rows}})
	}

	rows, err := a.core.GetDashboardCountries(lang, tag)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{models.DashboardCountries{Countries: rows}})
}

// ReloadApp sends a reload signal to the app, causing a full restart.
func (a *App) ReloadApp(c echo.Context) error {
	go func() {
		<-time.After(time.Millisecond * 500)

		// Send the reload signal to trigger the wait loop in main.
		a.chReload <- syscall.SIGHUP
	}()

	return c.JSON(http.StatusOK, okResp{true})
}
