package main

// Fork (integrations UTM-SETTINGS-GUARD-SPEC) -- the click UTM values utm_source, utm_medium and
// utm_content, and app.utm_enable, are an external contract: the BI email dashboard and the
// conversion API key on them. A settings save that changes, removes or switches one off is refused
// before anything is written. utm_campaign and every other parameter stay editable. A direct SQL
// write is not guarded.

import "encoding/json"

// utmPinned is the only home of the pinned values (D1). Comparison is exact string equality.
// Changing a pinned value on purpose is a fork release that edits this table.
var utmPinned = []struct {
	key   string // the setting as named in the spec and the refusal message
	param string // the app.utm_params key; "" for app.utm_enable
	want  string
}{
	{"app.utm_enable", "", "true"},
	{"app.utm_params.utm_source", "utm_source", "listmonk"},
	{"app.utm_params.utm_medium", "utm_medium", "email"},
	{"app.utm_params.utm_content", "utm_content", "{{ .Campaign.ID }}"},
}

const (
	settingUTMEnable = "app.utm_enable"
	settingUTMParams = "app.utm_params"
)

// utmGuardViolation reports the first pinned row, in table order, that the incoming save does not
// carry: its key, its pinned value and violated = true. A missing parameter, a nil params map and
// a changed value are the same refusal (D2).
func utmGuardViolation(enable bool, params map[string]string) (key, want string, violated bool) {
	for _, p := range utmPinned {
		if p.param == "" {
			if !enable {
				return p.key, p.want, true
			}
			continue
		}
		if v, ok := params[p.param]; !ok || v != p.want {
			return p.key, p.want, true
		}
	}
	return "", "", false
}

// utmGuardByKey is the per-key route's check (D3): app.utm_enable must parse as true, and
// app.utm_params must parse as an object of strings carrying the pinned parameters. A body that
// does not parse is refused the same way. Every other key passes.
func utmGuardByKey(settingKey string, body []byte) (key, want string, violated bool) {
	switch settingKey {
	case settingUTMEnable:
		var v bool
		if err := json.Unmarshal(body, &v); err != nil {
			v = false
		}
		// Only the enable row applies here: this route saves no parameters.
		for _, p := range utmPinned {
			if p.param == "" && !v {
				return p.key, p.want, true
			}
		}
		return "", "", false
	case settingUTMParams:
		var m map[string]string
		if err := json.Unmarshal(body, &m); err != nil {
			m = nil
		}
		return utmGuardViolation(true, m)
	}
	return "", "", false
}
