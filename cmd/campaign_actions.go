package main

// Fork (campaign action log, integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC) -- the actor of a
// user-initiated campaign_actions row (D4) and the two read endpoints (D7). There is no write
// endpoint: rows are written only by the status writers themselves (internal/core).

import (
	"net/http"
	"strconv"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

// campaignActor is D4: the actor comes ONLY from the authenticated request's user -- its type
// (api or user), id and username. No request field is read.
func campaignActor(c echo.Context) models.CampaignActor {
	u := auth.GetUser(c)
	kind := models.CampaignActorUser
	if u.Type == auth.UserTypeAPI {
		kind = models.CampaignActorAPI
	}
	return models.CampaignActor{Kind: kind, UserID: u.ID, UserName: u.Username}
}

// GetCampaignActions handles GET /api/campaigns/:id/actions: the campaign's rows, newest first,
// behind exactly GET /api/campaigns/:id's permissions (route pm + checkCampaignPerm(get)). It
// answers by campaign id whether or not the campaign still exists (200 [] for none) -- a
// list-scoped user is refused for a deleted campaign (its lists cascaded away).
func (a *App) GetCampaignActions(c echo.Context) error {
	id := getID(c)

	if err := a.checkCampaignPerm(auth.PermTypeGet, id, c); err != nil {
		return err
	}

	out, err := a.core.GetCampaignActions(id)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// GetAllCampaignActions handles GET /api/campaign-actions?campaign_id=&page=&per_page=: every row
// including deleted campaigns', newest first. campaigns:get_all only (route).
func (a *App) GetAllCampaignActions(c echo.Context) error {
	campID := 0
	if v := c.QueryParam("campaign_id"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "campaign_id"))
		}
		campID = n
	}

	pg := a.pg.NewFromURL(c.Request().URL.Query())
	res, total, err := a.core.QueryCampaignActions(campID, pg.Offset, pg.Limit)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{models.PageResults{
		Results: res,
		Total:   total,
		Page:    pg.Page,
		PerPage: pg.PerPage,
	}})
}
