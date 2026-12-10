package main

// Fork (integrations UTM-SETTINGS-GUARD-SPEC I1) -- the pure decision, no database.

import "testing"

func pinnedUTM() map[string]string {
	return map[string]string{
		"utm_source":   "listmonk",
		"utm_medium":   "email",
		"utm_campaign": "{{ .Campaign.Name }}",
		"utm_content":  "{{ .Campaign.ID }}",
	}
}

func withUTM(mut func(m map[string]string)) map[string]string {
	m := pinnedUTM()
	mut(m)
	return m
}

func TestUTMGuardViolation(t *testing.T) {
	cases := []struct {
		name    string
		enable  bool
		params  map[string]string
		wantKey string // "" = accepted
		wantVal string
	}{
		{"pinned set", true, pinnedUTM(), "", ""},
		{"utm_campaign changed", true, withUTM(func(m map[string]string) { m["utm_campaign"] = "spring" }), "", ""},
		{"utm_campaign removed", true, withUTM(func(m map[string]string) { delete(m, "utm_campaign") }), "", ""},
		{"extra parameter", true, withUTM(func(m map[string]string) { m["utm_term"] = "x" }), "", ""},

		{"utm_enable false", false, pinnedUTM(), "app.utm_enable", "true"},
		{"utm_source changed", true, withUTM(func(m map[string]string) { m["utm_source"] = "newsletter" }), "app.utm_params.utm_source", "listmonk"},
		{"utm_medium changed", true, withUTM(func(m map[string]string) { m["utm_medium"] = "e-mail" }), "app.utm_params.utm_medium", "email"},
		{"utm_content changed", true, withUTM(func(m map[string]string) { m["utm_content"] = "{{ .Campaign.Name }}" }), "app.utm_params.utm_content", "{{ .Campaign.ID }}"},
		{"utm_source removed", true, withUTM(func(m map[string]string) { delete(m, "utm_source") }), "app.utm_params.utm_source", "listmonk"},
		{"utm_medium removed", true, withUTM(func(m map[string]string) { delete(m, "utm_medium") }), "app.utm_params.utm_medium", "email"},
		{"utm_content removed", true, withUTM(func(m map[string]string) { delete(m, "utm_content") }), "app.utm_params.utm_content", "{{ .Campaign.ID }}"},
		{"utm_params nil", true, nil, "app.utm_params.utm_source", "listmonk"},
		{"utm_params empty", true, map[string]string{}, "app.utm_params.utm_source", "listmonk"},
		{"content no-space variant", true, withUTM(func(m map[string]string) { m["utm_content"] = "{{.Campaign.ID}}" }), "app.utm_params.utm_content", "{{ .Campaign.ID }}"},
		{"content extra whitespace", true, withUTM(func(m map[string]string) { m["utm_content"] = "{{  .Campaign.ID }}" }), "app.utm_params.utm_content", "{{ .Campaign.ID }}"},
		{"content trailing space", true, withUTM(func(m map[string]string) { m["utm_content"] = "{{ .Campaign.ID }} " }), "app.utm_params.utm_content", "{{ .Campaign.ID }}"},
		{"source trailing space", true, withUTM(func(m map[string]string) { m["utm_source"] = "listmonk " }), "app.utm_params.utm_source", "listmonk"},
		// The first failing row in D1 order is reported.
		{"enable off and params nil", false, nil, "app.utm_enable", "true"},
		{"medium and content changed", true, withUTM(func(m map[string]string) { m["utm_medium"] = "x"; m["utm_content"] = "y" }), "app.utm_params.utm_medium", "email"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			key, want, bad := utmGuardViolation(c.enable, c.params)
			if c.wantKey == "" {
				if bad {
					t.Fatalf("refused (%s = %q), want accepted", key, want)
				}
				return
			}
			if !bad || key != c.wantKey || want != c.wantVal {
				t.Fatalf("got (%q, %q, %v), want (%q, %q, true)", key, want, bad, c.wantKey, c.wantVal)
			}
		})
	}
}

// The per-key decision (the DB test I4 exercises it through the router).
func TestUTMGuardByKeyDecision(t *testing.T) {
	cases := []struct {
		key, body string
		bad       bool
	}{
		{"app.utm_enable", `true`, false},
		{"app.utm_enable", `false`, true},
		{"app.utm_enable", `"true"`, true},
		{"app.utm_enable", `null`, true},
		{"app.utm_enable", `{`, true},
		{"app.utm_params", `{"utm_source":"listmonk","utm_medium":"email","utm_content":"{{ .Campaign.ID }}","utm_campaign":"x"}`, false},
		{"app.utm_params", `{"utm_source":"listmonk","utm_medium":"email"}`, true},
		{"app.utm_params", `{"utm_source":"listmonk","utm_medium":"email","utm_content":7}`, true},
		{"app.utm_params", `[]`, true},
		{"app.utm_params", `null`, true},
		{"app.check_updates", `false`, false},
		{"app.utm_hosts", `["shop.example.test"]`, false},
	}
	for _, c := range cases {
		if _, _, bad := utmGuardByKey(c.key, []byte(c.body)); bad != c.bad {
			t.Errorf("%s = %s: violated %v, want %v", c.key, c.body, bad, c.bad)
		}
	}
}
