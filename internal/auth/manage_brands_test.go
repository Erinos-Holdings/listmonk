package auth

// Fork (brand opt-out guard) -- integrations listmonk/BRAND-OPTOUT-GUARD-SPEC I12 (ManageBrands half):
// only a per-brand manage grant counts; the All-brands grant (analytics-only, BRAND-ROLES D1) and an
// analytics grant on a brand never do; no list role is no brand.

import (
	"reflect"
	"testing"
)

func TestManageBrands(t *testing.T) {
	str := func(s string) *string { return &s }
	cases := []struct {
		name   string
		role   *ListRolePermissions
		want   []string
		manage map[string]bool
	}{
		{"no list role", nil, nil, map[string]bool{"acme": false, "": false}},
		{"manage grants, deduped, in order", &ListRolePermissions{Brands: []BrandGrant{
			{Brand: str("acme"), Level: BrandLevelManage},
			{Brand: str("zeta"), Level: BrandLevelManage},
			{Brand: str("acme"), Level: BrandLevelManage},
		}}, []string{"acme", "zeta"}, map[string]bool{"acme": true, "zeta": true, "beta": false}},
		{"All-brands grant never counts", &ListRolePermissions{Brands: []BrandGrant{
			{Brand: nil, Level: BrandLevelAnalytics},
			{Brand: nil, Level: BrandLevelManage},
		}}, nil, map[string]bool{"acme": false, "": false}},
		{"analytics grant on a brand never counts", &ListRolePermissions{Brands: []BrandGrant{
			{Brand: str("acme"), Level: BrandLevelAnalytics},
			{Brand: str("zeta"), Level: BrandLevelManage},
		}}, []string{"zeta"}, map[string]bool{"acme": false, "zeta": true}},
		{"empty slug never counts", &ListRolePermissions{Brands: []BrandGrant{
			{Brand: str(""), Level: BrandLevelManage},
		}}, nil, map[string]bool{"": false}},
	}
	for _, c := range cases {
		u := User{ListRole: c.role}
		if got := u.ManageBrands(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: ManageBrands %v want %v", c.name, got, c.want)
		}
		for b, want := range c.manage {
			if got := u.ManagesBrand(b); got != want {
				t.Errorf("%s: ManagesBrand(%q) %v want %v", c.name, b, got, want)
			}
		}
	}
}
