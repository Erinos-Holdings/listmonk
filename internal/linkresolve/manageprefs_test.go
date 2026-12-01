package linkresolve

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Fork (campaign unsubscribes) -- integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC D5a.

// I8c -- the Go constant agrees with the frontend's MANAGE_PREFS_URL host (agreement, not literals:
// both sides are read, neither is restated here).
func TestManagePrefsHostAgreesWithFrontend(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "constants.js"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`export const MANAGE_PREFS_URL\s*=\s*'([^']+)'`).FindSubmatch(b)
	if m == nil {
		t.Fatal("MANAGE_PREFS_URL not found in frontend/src/constants.js")
	}
	u, err := url.Parse(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	if u.Hostname() != ManagePrefsHost {
		t.Fatalf("frontend MANAGE_PREFS_URL host %q != Go ManagePrefsHost %q", u.Hostname(), ManagePrefsHost)
	}
}

func TestWithManagePrefsCampaign(t *testing.T) {
	const camp = "6f1c2a9e-0b7d-4c3e-9a51-2d8e4f7b1c00"
	mp := "https://" + ManagePrefsHost
	cases := []struct{ in, want string }{
		{mp + "/", mp + "/?c=" + camp},
		{mp + "/?email=a%40b.c&uuid=u", mp + "/?email=a%40b.c&uuid=u&c=" + camp},
		{mp + "/?c=old&uuid=u", mp + "/?uuid=u&c=" + camp},
		{mp + "/?c=old&c=older", mp + "/?c=" + camp},
		{mp + "/?email=x&amp;uuid=u", mp + "/?email=x&uuid=u&c=" + camp},
		{mp + "/?uuid=u#top", mp + "/?uuid=u&c=" + camp + "#top"},
		{"http://" + ManagePrefsHost + "/?u=1", "http://" + ManagePrefsHost + "/?u=1&c=" + camp},
		{"https://MANAGE-PREFERENCES.curatedfor.you/?u=1", "https://MANAGE-PREFERENCES.curatedfor.you/?u=1&c=" + camp},
		// Untouched: other hosts, a lookalike, the host in a path or query, a non-http scheme.
		{"https://curatedfor.you/", "https://curatedfor.you/"},
		{"https://shop.test/?next=https://" + ManagePrefsHost, "https://shop.test/?next=https://" + ManagePrefsHost},
		{"https://" + ManagePrefsHost + ".evil.test/", "https://" + ManagePrefsHost + ".evil.test/"},
		{"https://evil.test/" + ManagePrefsHost, "https://evil.test/" + ManagePrefsHost},
		{"mailto:x@" + ManagePrefsHost, "mailto:x@" + ManagePrefsHost},
	}
	for _, tc := range cases {
		if got := WithManagePrefsCampaign(tc.in, camp); got != tc.want {
			t.Errorf("WithManagePrefsCampaign(%q)\n got  %q\n want %q", tc.in, got, tc.want)
		}
	}
	if got := WithManagePrefsCampaign(mp+"/?u=1", ""); got != mp+"/?u=1" {
		t.Errorf("empty campaign changed the URL: %q", got)
	}
	// Stage 4 R3: the dummy UUID (previews, archive pages) never rides on a link.
	if got := WithManagePrefsCampaign(mp+"/?u=1", "00000000-0000-0000-0000-000000000000"); got != mp+"/?u=1" {
		t.Errorf("the dummy campaign changed the URL: %q", got)
	}
}
