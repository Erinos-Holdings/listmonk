package main

// Fork (integrations listmonk/CAMPAIGN-TAG-FILTER-SPEC D2/D3/D7) -- the tags-only campaign write, the
// tag options and the optional `tag` parameter of the reporting reads.

import (
	"net/http"
	"net/url"
	"unicode/utf8"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/labstack/echo/v4"
)

type campaignTagsReq struct {
	Add    []string `json:"add"`
	Remove []string `json:"remove"`
}

// UpdateCampaignTags handles PUT /api/campaigns/:id/tags (D2): any status, behind exactly
// UpdateCampaign's campaign-manage check (the route permission plus the per-campaign list check),
// never an analytics-level grant. Responds with the campaign's new tags.
func (a *App) UpdateCampaignTags(c echo.Context) error {
	id := getID(c)
	if err := a.checkCampaignPerm(auth.PermTypeManage, id, c); err != nil {
		return err
	}

	var r campaignTagsReq
	if err := c.Bind(&r); err != nil {
		return err
	}

	out, err := a.core.UpdateCampaignTags(id, r.Add, r.Remove)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// GetCampaignTags handles GET /api/campaigns/tags (D3): each half of the caller's campaigns only
// when they hold that route's own permission.
func (a *App) GetCampaignTags(c echo.Context) error {
	user := auth.GetUser(c)

	var list *core.CampaignListScope
	if user.HasPerm(auth.PermCampaignsGet) || user.HasPerm(auth.PermCampaignsGetAll) {
		all, lists := campaignListScope(user)
		list = &core.CampaignListScope{All: all, Lists: lists}
	}

	var analytics *core.AnalyticsCampaignScope
	if user.HasPerm(auth.PermCampaignsGetAnalytics) {
		all, lists, full := analyticsCampaignScope(user)
		analytics = &core.AnalyticsCampaignScope{All: all, Lists: lists, StartedOnly: isAnalyticsOnly(user), Full: full}
	}

	out, err := a.core.GetCampaignTags(list, analytics)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// tagFor (D7) is the reporting reads' optional campaign tag: absent or empty is All; over
// core.MaxTagLen characters is a 400. It narrows rows the scope already permits and is bound as a
// SQL parameter -- never a permission input, never interpolated. An unknown tag matches nothing.
func (a *App) tagFor(qp url.Values) (string, error) {
	t := qp.Get("tag")
	if utf8.RuneCountInString(t) > core.MaxTagLen {
		return "", echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "tag"))
	}
	return t, nil
}
