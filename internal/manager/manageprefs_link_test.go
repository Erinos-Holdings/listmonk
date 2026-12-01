package manager

import (
	"net/url"
	"strings"
	"testing"

	"github.com/knadh/listmonk/internal/linkresolve"
	"github.com/knadh/listmonk/models"
)

// Fork (campaign unsubscribes) -- integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC I8b: the untracked
// send-time path (sendTimeLink -- tracking disabled, or a failed registration) sets c=<campaign uuid>
// on a Manage Preferences destination, static and dynamic alike, keeps its query, replaces an existing
// c, and leaves every other destination -- the brand fallback included -- untouched.
func TestSendTimeLinkManagePrefsCampaign(t *testing.T) {
	const camp = "6f1c2a9e-0b7d-4c3e-9a51-2d8e4f7b1c00"
	m := newTrackingManager(&fakeLinkStore{})
	m.cfg.DisableTracking = true
	m.cfg.LinkFallback = func(c *models.Campaign) string { return "https://brand.test/" }

	c := &models.Campaign{}
	c.UUID = camp
	withMP := models.Subscriber{UUID: "sub-uuid", Email: "a@b.c", Attribs: models.JSON{
		"mp": "https://" + linkresolve.ManagePrefsHost + "/?email=a%40b.c&uuid=sub-uuid",
	}}
	without := models.Subscriber{UUID: "sub-uuid", Email: "a@b.c", Attribs: models.JSON{}}

	mpQuery := func(t *testing.T, got string) url.Values {
		t.Helper()
		u, err := url.Parse(got)
		if err != nil || u.Hostname() != linkresolve.ManagePrefsHost {
			t.Fatalf("not a Manage Preferences URL: %q", got)
		}
		return u.Query()
	}

	cases := []struct {
		name string
		link string
		sub  models.Subscriber
		mp   bool
		want string // the exact output for a non-MP destination
	}{
		{"static, query kept", "https://" + linkresolve.ManagePrefsHost + "/?email=a%40b.c&uuid=sub-uuid", without, true, ""},
		{"static, existing c replaced", "https://" + linkresolve.ManagePrefsHost + "/?c=stale&uuid=u", without, true, ""},
		{"static, no query", "https://" + linkresolve.ManagePrefsHost + "/", without, true, ""},
		{"dynamic, resolved", "{{ .Subscriber.Attribs.mp }}", withMP, true, ""},
		{"dynamic, brand fallback untouched", "{{ .Subscriber.Attribs.mp }}", without, false, "https://brand.test/"},
		{"static other host untouched", "https://shop.test/p?x=1", without, false, "https://shop.test/p?x=1"},
		{"lookalike host untouched", "https://" + linkresolve.ManagePrefsHost + ".evil.test/?x=1", without, false, "https://" + linkresolve.ManagePrefsHost + ".evil.test/?x=1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := m.sendTimeLink(tc.link, &CampaignMessage{Campaign: c, Subscriber: tc.sub})
			if !tc.mp {
				if got != tc.want {
					t.Fatalf("got %q, want %q (untouched)", got, tc.want)
				}
				return
			}
			q := mpQuery(t, got)
			if cs := q[linkresolve.ManagePrefsCampaignParam]; len(cs) != 1 || cs[0] != camp {
				t.Fatalf("c = %v in %q, want exactly [%s]", cs, got, camp)
			}
			if tc.name == "static, query kept" || tc.name == "dynamic, resolved" {
				if q.Get("email") != "a@b.c" || q.Get("uuid") != "sub-uuid" {
					t.Fatalf("existing query lost: %q", got)
				}
			}
		})
	}

	// The same path through the rendered body (tracking disabled): the href carries c.
	out := renderCampaign(t, m, func() *models.Campaign {
		vc := visualCampaign(`<html><body><a href="https://` + linkresolve.ManagePrefsHost + `/?uuid=u">p</a><a href="https://shop.test/">s</a></body></html>`)
		vc.UUID = camp
		return vc
	}(), without)
	if want := `href="https://` + linkresolve.ManagePrefsHost + `/?uuid=u&amp;c=` + camp + `"`; !strings.Contains(out, want) {
		t.Fatalf("rendered body lacks %s:\n%s", want, out)
	}
	if !strings.Contains(out, `href="https://shop.test/"`) {
		t.Fatalf("other host changed:\n%s", out)
	}
}

// Stage 4 R3 -- a template preview renders with the dummy campaign UUID; on the send-time path a
// Manage Preferences URL stays exactly as it was (static and dynamic).
func TestSendTimeLinkDummyCampaignUntouched(t *testing.T) {
	m := newTrackingManager(&fakeLinkStore{})
	m.cfg.DisableTracking = true
	c := &models.Campaign{}
	c.UUID = dummyUUID
	mp := "https://" + linkresolve.ManagePrefsHost + "/?email=a%40b.c&uuid=sub-uuid"
	sub := models.Subscriber{UUID: "sub-uuid", Email: "a@b.c", Attribs: models.JSON{"mp": mp}}
	for _, link := range []string{mp, "{{ .Subscriber.Attribs.mp }}"} {
		if got := m.sendTimeLink(link, &CampaignMessage{Campaign: c, Subscriber: sub}); got != mp {
			t.Fatalf("dummy campaign: %q -> %q, want unchanged %q", link, got, mp)
		}
	}
}
