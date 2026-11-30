package main

// Fork (charity audience) -- integrations listmonk/CHARITY-AUDIENCE-SPEC (the handler-permission and
// body-shape unit, no database): the three routes are registered with their permissions; the charity
// feed body's validation (validateCharityCreators: limits, NULLs, the newest-as_of de-duplication --
// I21); the promo feed's optional creators (I14/I15 server half); the attrib's validation (I19). The
// stored behaviour is charity_db_test.go.

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/knadh/listmonk/models"
)

func TestCharityRoutes(t *testing.T) {
	b, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, re := range []string{
		`g\.PUT\("/api/charity/creators", pm\(a\.PutCharityCreators, "subscribers:manage"\)\)`,
		`g\.GET\("/api/charity/creators", pm\(a\.GetCharityCreators, "subscribers:get_all"\)\)`,
		`g\.GET\("/api/campaigns/:id/charity-audience", pm\(hasID\(a\.GetCampaignCharityAudience\), "campaigns:get_all", "campaigns:get"\)\)`,
	} {
		if !regexp.MustCompile(re).Match(b) {
			t.Fatalf("handlers.go does not register %s", re)
		}
	}
}

func TestValidateCharityCreators(t *testing.T) {
	now := time.Date(2026, 11, 30, 21, 0, 0, 0, time.UTC)
	s := func(v string) *string { return &v }
	req := func(r ...charityCreatorReq) charityCreatorsReq { return charityCreatorsReq{Creators: &r} }

	rows, err := validateCharityCreators(req(
		charityCreatorReq{CreatorID: "B", Slug: s(" bob "), CharityID: s(" "), Tier: s("lite"), AsOf: "2026-11-30T20:14:52Z"},
		charityCreatorReq{CreatorID: "A", CharityID: s("auto"), DonationType: s("roundUp"), AsOf: "2026-11-30T13:00:00-07:00"},
		charityCreatorReq{CreatorID: "A", CharityID: s("old"), AsOf: "2026-11-30T19:00:00Z"},      // older: dropped
		charityCreatorReq{CreatorID: "B", Slug: s("newer"), AsOf: "2026-11-30T20:14:53Z"},         // newer: kept
		charityCreatorReq{CreatorID: "Case", BrandingName: s("Né"), AsOf: "2026-12-01T20:00:00Z"}, // < 1 day ahead
	), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].CreatorID != "A" || rows[1].CreatorID != "B" || rows[2].CreatorID != "Case" {
		t.Fatalf("rows %+v", rows)
	}
	if rows[0].CharityID == nil || *rows[0].CharityID != "auto" || !rows[0].AsOf.Equal(time.Date(2026, 11, 30, 20, 0, 0, 0, time.UTC)) {
		t.Fatalf("A %+v (the newest, UTC)", rows[0])
	}
	if rows[1].Slug == nil || *rows[1].Slug != "newer" || rows[1].CharityID != nil || rows[1].Tier != nil {
		t.Fatalf("B %+v (the newest row whole, blanks NULL)", rows[1])
	}
	if _, err := validateCharityCreators(charityCreatorsReq{}, now); err == nil {
		t.Fatal("absent creators must refuse")
	}
	many := make([]charityCreatorReq, 1001)
	for i := range many {
		many[i] = charityCreatorReq{CreatorID: "c", AsOf: "2026-11-30T20:00:00Z"}
	}
	if _, err := validateCharityCreators(req(many...), now); err == nil {
		t.Fatal("1,001 rows must refuse")
	}
	for name, r := range map[string]charityCreatorReq{
		"empty id":      {CreatorID: "", AsOf: "2026-11-30T20:00:00Z"},
		"id over 128":   {CreatorID: strings.Repeat("x", 129), AsOf: "2026-11-30T20:00:00Z"},
		"id control":    {CreatorID: "a\nb", AsOf: "2026-11-30T20:00:00Z"},
		"no as_of":      {CreatorID: "a"},
		"as_of 2 days":  {CreatorID: "a", AsOf: "2026-12-02T22:00:00Z"},
		"slug over 256": {CreatorID: "a", Slug: s(strings.Repeat("é", 257)), AsOf: "2026-11-30T20:00:00Z"},
		"tier control":  {CreatorID: "a", Tier: s("li\u0007te"), AsOf: "2026-11-30T20:00:00Z"},
	} {
		if _, err := validateCharityCreators(req(r), now); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := validateCharityCreators(req(charityCreatorReq{CreatorID: strings.Repeat("é", 128), Slug: s(strings.Repeat("é", 256)), AsOf: "2026-11-30T20:00:00Z"}), now); err != nil {
		t.Fatalf("the limits themselves: %v", err)
	}
}

func TestValidatePromoPurchasesCreators(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	hash := strings.Repeat("0f", 32)
	req := func(o ...promoOrderReq) promoPurchasesReq { return promoPurchasesReq{Orders: &o} }
	rows, err := validatePromoPurchases(req(promoOrderReq{OrderID: "A", EmailHash: hash, OrderedAt: "2026-11-29T00:00:00Z",
		Promotions: []string{"X"}, Creators: []string{" Cr1 ", "Cr1"}}), now)
	if err != nil || len(rows) != 2 || rows[1].Kind != "creator" || rows[1].Value != "Cr1" {
		t.Fatalf("rows %+v %v", rows, err)
	}
	// An older writer (no creators key) still validates (I15).
	if _, err := validatePromoPurchases(req(promoOrderReq{OrderID: "B", EmailHash: hash, OrderedAt: "2026-11-29T00:00:00Z"}), now); err != nil {
		t.Fatal(err)
	}
	// Creators count toward the 200-value cap.
	many := make([]string, 200)
	for i := range many {
		many[i] = "v" + strings.Repeat("x", i%5) + string(rune('a'+i%26))
	}
	if _, err := validatePromoPurchases(req(promoOrderReq{OrderID: "C", EmailHash: hash, OrderedAt: "2026-11-29T00:00:00Z",
		SKUs: many, Creators: []string{"Cr1"}}), now); err == nil {
		t.Fatal("201 values (with the creator) must refuse")
	}
	if _, err := validatePromoPurchases(req(promoOrderReq{OrderID: "D", EmailHash: hash, OrderedAt: "2026-11-29T00:00:00Z",
		Creators: []string{"a\u0001"}}), now); err == nil {
		t.Fatal("a creator with a control character must refuse")
	}
}

func TestValidCharityAudience(t *testing.T) {
	for _, c := range []struct {
		attribs models.JSON
		ok, on  bool
	}{
		{models.JSON{}, true, false},
		{models.JSON{"charity_audience": true}, true, true},
		{models.JSON{"charity_audience": false}, true, false},
		{models.JSON{"charity_audience": "true"}, false, false},
		{models.JSON{"charity_audience": 1.0}, false, false},
		{models.JSON{"charity_audience": nil}, false, false},
	} {
		if got := models.ValidCharityAudience(c.attribs); got != c.ok {
			t.Errorf("%v: valid %v, want %v", c.attribs, got, c.ok)
		}
		cm := models.Campaign{Attribs: c.attribs}
		if got := cm.CharityAudience(); got != c.on {
			t.Errorf("%v: on %v, want %v", c.attribs, got, c.on)
		}
	}
}
