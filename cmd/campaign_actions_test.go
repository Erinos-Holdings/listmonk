package main

// Fork (campaign action log) -- integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC, the tests that need no
// database: D4/I4 (the actor is the authenticated user, whatever the body says), I7 (no application
// query updates or deletes campaign_actions -- a grep pin over every query file and every non-test
// Go source) and the D7 route registrations as handlers.go declares them. The database half is
// campaign_actions_db_test.go.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

// testActor is the actor the core-level tests pass (a user named in no fixture).
var testActor = models.CampaignActor{Kind: models.CampaignActorUser, UserID: 4242, UserName: "core-test"}

// D4 / I4 -- the actor is read from the session's user only: its type picks user or api, and a body
// naming another actor changes nothing.
func TestCampaignActorFromSession(t *testing.T) {
	for _, c := range []struct {
		typ, want string
	}{{auth.UserTypeUser, models.CampaignActorUser}, {auth.UserTypeAPI, models.CampaignActorAPI}} {
		e := echo.New()
		req := httptest.NewRequest(http.MethodPut, "/api/campaigns/1/status",
			strings.NewReader(`{"status":"paused","user_name":"mallory","user_id":999,"actor_kind":"system","actor":{"kind":"system"}}`))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		ctx := e.NewContext(req, httptest.NewRecorder())
		u := auth.User{Username: "kaylinn", Type: c.typ}
		u.ID = 7
		ctx.Set(auth.UserHTTPCtxKey, u)
		got := campaignActor(ctx)
		if got != (models.CampaignActor{Kind: c.want, UserID: 7, UserName: "kaylinn"}) {
			t.Fatalf("type %s: actor %+v", c.typ, got)
		}
	}
}

// I7 -- campaign_actions is insert-only: no query file and no non-test Go source carries an UPDATE
// of it or a DELETE from it (whitespace and case normalised).
func TestCampaignActionsInsertOnly(t *testing.T) {
	bad := regexp.MustCompile(`(?i)\b(update\s+campaign_actions\b|delete\s+from\s+campaign_actions\b|truncate\s+(table\s+)?campaign_actions\b)`)
	var files []string
	q, _ := filepath.Glob(filepath.Join("..", "queries", "*.sql"))
	files = append(files, q...)
	for _, dir := range []string{".", filepath.Join("..", "internal"), filepath.Join("..", "models")} {
		filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
				files = append(files, p)
			}
			return nil
		})
	}
	if len(q) < 10 || len(files) < 50 {
		t.Fatalf("the scan found too little: %d query files, %d files", len(q), len(files))
	}
	sawInsert := false
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := bad.Find(b); m != nil {
			t.Errorf("%s writes campaign_actions other than by INSERT: %q", f, m)
		}
		if strings.Contains(string(b), "INSERT INTO campaign_actions") {
			sawInsert = true
		}
	}
	if !sawInsert {
		t.Fatal("the scan is not live: no INSERT INTO campaign_actions found")
	}
	// The pattern is live.
	for _, s := range []string{"UPDATE campaign_actions SET", "delete  from\n campaign_actions", "TRUNCATE campaign_actions"} {
		if !bad.MatchString(s) {
			t.Fatalf("pattern misses %q", s)
		}
	}
}

// D7 -- the two read routes, as registered, with exactly these permissions; no other route names
// campaign actions (no write endpoint).
func TestCampaignActionsRoutes(t *testing.T) {
	b, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, want := range []string{
		`g.GET("/api/campaigns/:id/actions", pm(hasID(a.GetCampaignActions), "campaigns:get_all", "campaigns:get"))`,
		`g.GET("/api/campaign-actions", pm(a.GetAllCampaignActions, "campaigns:get_all"))`,
		// The per-campaign route's permissions are GET /api/campaigns/:id's.
		`g.GET("/api/campaigns/:id", pm(hasID(a.GetCampaign), "campaigns:get_all", "campaigns:get"))`,
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("handlers.go lacks %s", want)
		}
	}
	if w := regexp.MustCompile(`g\.(POST|PUT|PATCH|DELETE)\("/api/(campaign-actions|campaigns/:id/actions)`).FindString(src); w != "" {
		t.Fatalf("a write route on the action log: %s", w)
	}
}
