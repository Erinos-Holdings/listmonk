package linkresolve

import (
	"net/url"
	"strings"
)

// ManagePrefsHost (fork, integrations listmonk/MATRIX-EXPORT-UNSUB-SPEC D5a) is the host of our
// customer-facing Manage Preferences page. It is the ONE Go copy of it and must agree with the
// frontend's MANAGE_PREFS_URL (frontend/src/constants.js) -- manageprefs_test.go reads that file and
// asserts the hosts are equal. A host change here and in constants.js goes together, or Preferences
// unsubscribes stop counting.
const ManagePrefsHost = "manage-preferences.curatedfor.you"

// ManagePrefsCampaignParam is the query parameter that carries the campaign UUID to the page.
const ManagePrefsCampaignParam = "c"

// WithManagePrefsCampaign (fork, MATRIX-EXPORT-UNSUB-SPEC D5a) returns dest with c=<campUUID> set when
// dest's host is exactly ManagePrefsHost (http or https); every other destination -- a brand-site
// fallback included -- is returned unchanged. The rest of the query is kept byte for byte (an existing
// c is replaced, never duplicated); `&amp;` is read as `&`, as trackLink does. An empty campUUID
// returns dest unchanged.
func WithManagePrefsCampaign(dest, campUUID string) string {
	if campUUID == "" || !strings.Contains(strings.ToLower(dest), ManagePrefsHost) {
		return dest
	}
	clean := strings.ReplaceAll(dest, "&amp;", "&")
	u, err := url.Parse(clean)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.EqualFold(u.Hostname(), ManagePrefsHost) {
		return dest
	}

	parts := []string{}
	if u.RawQuery != "" {
		for _, p := range strings.Split(u.RawQuery, "&") {
			if p == "" {
				continue
			}
			k := p
			if i := strings.IndexByte(p, '='); i >= 0 {
				k = p[:i]
			}
			if uk, err := url.QueryUnescape(k); err == nil && uk == ManagePrefsCampaignParam {
				continue
			}
			parts = append(parts, p)
		}
	}
	parts = append(parts, ManagePrefsCampaignParam+"="+url.QueryEscape(campUUID))
	u.RawQuery = strings.Join(parts, "&")
	u.ForceQuery = false
	return u.String()
}
