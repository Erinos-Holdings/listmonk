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

	"github.com/knadh/listmonk/internal/core"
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
		// AUDIENCE-SELECT A14 -- the preview with the campaign GET's permissions; the registry routes.
		`g\.GET\("/api/campaigns/:id/audience-preview", pm\(hasID\(a\.GetCampaignAudiencePreview\), "campaigns:get_all", "campaigns:get"\)\)`,
		`g\.PUT\("/api/curated-creators", pm\(a\.PutCuratedCreators, "subscribers:manage"\)\)`,
		`g\.GET\("/api/curated-creators", pm\(a\.GetCuratedCreators, "subscribers:get_all"\)\)`,
	} {
		if !regexp.MustCompile(re).Match(b) {
			t.Fatalf("handlers.go does not register %s", re)
		}
	}
	// AUDIENCE-SELECT A14 -- the charity-audience route is gone.
	if strings.Contains(string(b), "charity-audience") || strings.Contains(string(b), "GetCampaignCharityAudience") {
		t.Fatal("handlers.go still registers /api/campaigns/:id/charity-audience")
	}
	// The campaign GET's permissions, exactly (the preview must not be wider or narrower).
	get := regexp.MustCompile(`g\.GET\("/api/campaigns/:id", pm\(hasID\(a\.GetCampaign\), ("[^)]*")\)\)`).FindSubmatch(b)
	prev := regexp.MustCompile(`g\.GET\("/api/campaigns/:id/audience-preview", pm\(hasID\(a\.GetCampaignAudiencePreview\), ("[^)]*")\)\)`).FindSubmatch(b)
	if get == nil || prev == nil || string(get[1]) != string(prev[1]) {
		t.Fatalf("audience-preview permissions %q differ from the campaign GET's %q", prev, get)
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

// AUDIENCE-SELECT A7 -- attribs.audience is absent or a registry key; any other value is refused; the
// retired charity_audience is refused whatever its value.
func TestValidAudience(t *testing.T) {
	for _, c := range []struct {
		attribs models.JSON
		ok      bool
		key     string
	}{
		{models.JSON{}, true, ""},
		{models.JSON{"audience": "charity"}, true, "charity"},
		{models.JSON{"audience": ""}, false, ""},
		{models.JSON{"audience": "Charity"}, false, "Charity"},
		{models.JSON{"audience": "nope"}, false, "nope"},
		{models.JSON{"audience": true}, false, ""},
		{models.JSON{"audience": 1.0}, false, ""},
		{models.JSON{"audience": nil}, false, ""},
		{models.JSON{"audience": []any{"charity"}}, false, ""},
	} {
		if got := models.ValidAudience(c.attribs); got != c.ok {
			t.Errorf("%v: valid %v, want %v", c.attribs, got, c.ok)
		}
		cm := models.Campaign{Attribs: c.attribs}
		if got := cm.AudienceKey(); got != c.key {
			t.Errorf("%v: key %q, want %q", c.attribs, got, c.key)
		}
	}
	for _, v := range []any{true, false, "true", nil} {
		if !models.HasLegacyCharityAudience(models.JSON{"charity_audience": v}) {
			t.Errorf("charity_audience %v not detected as the retired key", v)
		}
	}
	if models.HasLegacyCharityAudience(models.JSON{"audience": "charity"}) {
		t.Error("audience flagged as the retired key")
	}
	// Every registry row has a non-empty key and an i18n label key under campaigns.audience.
	for _, a := range models.Audiences {
		if a.Key == "" || !strings.HasPrefix(a.Label, "campaigns.audience.") {
			t.Errorf("registry row %+v", a)
		}
	}
}

// A7 -- the preview's overrides: audience absent / '' / a registry key; lang absent / a CampaignLangs
// code; anything else refused.
func TestAudiencePreviewParams(t *testing.T) {
	str := func(p *string) string {
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	for _, c := range []struct {
		q         map[string][]string
		aud, lang string
		bad       bool
	}{
		{map[string][]string{}, "<nil>", "<nil>", false},
		{map[string][]string{"audience": {""}}, "", "<nil>", false},
		{map[string][]string{"audience": {"charity"}, "lang": {"fr"}}, "charity", "fr", false},
		{map[string][]string{"lang": {"en"}}, "<nil>", "en", false},
		{map[string][]string{"audience": {"nope"}}, "", "", true},
		{map[string][]string{"audience": {"Charity"}}, "", "", true},
		{map[string][]string{"lang": {""}}, "", "", true},
		{map[string][]string{"lang": {"pt"}}, "", "", true},
		{map[string][]string{"lang": {"EN"}}, "", "", true},
	} {
		aud, lang, err := audiencePreviewParams(c.q)
		if (err != nil) != c.bad {
			t.Errorf("%v: err %v, want bad=%v", c.q, err, c.bad)
			continue
		}
		if !c.bad && (str(aud) != c.aud || str(lang) != c.lang) {
			t.Errorf("%v: %s/%s, want %s/%s", c.q, str(aud), str(lang), c.aud, c.lang)
		}
	}
}

// A13 -- the Start toast fires when To send is 0 BECAUSE of the audience: some of the list's audience
// excluded and nobody left; never for a whole-list campaign or one with recipients left.
func TestAudienceEmptyWarning(t *testing.T) {
	for _, c := range []struct {
		a    core.LangAudience
		want bool
	}{
		{core.LangAudience{Total: 5, AudienceExcluded: 5}, true},
		{core.LangAudience{Total: 5, AudienceExcluded: 3, Skipped: 2}, true},
		{core.LangAudience{Total: 5, AudienceExcluded: 3}, false},
		{core.LangAudience{Total: 0}, false},
		{core.LangAudience{Total: 5, Skipped: 5}, false},
	} {
		if got := audienceEmptyWarning(c.a); got != c.want {
			t.Errorf("%+v: %v, want %v", c.a, got, c.want)
		}
	}
	// The status handler emits it under the renamed key, and the old key is gone.
	b, err := os.ReadFile("campaigns.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `audienceEmptyWarning(aud)`) || !strings.Contains(string(b), `"campaigns.warnAudienceEmpty"`) ||
		strings.Contains(string(b), "warnCharityAudienceEmpty") {
		t.Fatal("UpdateCampaignStatus does not emit campaigns.warnAudienceEmpty through audienceEmptyWarning")
	}
}
