package main

// Fork (integrations lambda/clerk-sms/RECONCILE-LOOKUP-SPEC) -- I1 (the route's permission) and I4
// (the body bounds) with no database. The stored behaviour (I2, I3, I5) is subscribers_lookup_db_test.go.

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

// I1 -- registered with subscribers:get_all and no other permission.
func TestLookupRoute(t *testing.T) {
	b, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`g\.POST\("/api/subscribers/lookup", pm\(a\.LookupSubscribers, "subscribers:get_all"\)\)`)
	if n := len(re.FindAll(b, -1)); n != 1 {
		t.Fatalf("handlers.go registers the lookup route with subscribers:get_all alone %d times, want 1", n)
	}
	if n := strings.Count(string(b), `"/api/subscribers/lookup"`); n != 1 {
		t.Fatalf("handlers.go names /api/subscribers/lookup %d times, want exactly the one registration", n)
	}
}

// I4 -- missing/non-array emails, 0 or 501 entries, a non-string entry, an entry over 1,000
// characters after trimming -> refused; an empty-after-trim entry is ignored.
func TestLookupBounds(t *testing.T) {
	arr := func(n int) string {
		s := make([]string, n)
		for i := range s {
			s[i] = fmt.Sprintf(`"u%d@x.test"`, i)
		}
		return `{"emails": [` + strings.Join(s, ",") + `]}`
	}
	long := strings.Repeat("é", 1001)
	for name, body := range map[string]string{
		"not JSON":         `emails`,
		"missing":          `{}`,
		"null":             `{"emails": null}`,
		"a string":         `{"emails": "a@x.test"}`,
		"an object":        `{"emails": {"a": "a@x.test"}}`,
		"empty array":      `{"emails": []}`,
		"501 entries":      arr(501),
		"a number":         `{"emails": ["a@x.test", 7]}`,
		"a null entry":     `{"emails": ["a@x.test", null]}`,
		"a nested array":   `{"emails": [["a@x.test"]]}`,
		"1,001 characters": `{"emails": ["` + long + `"]}`,
		"1,001 after trim": `{"emails": ["  ` + long + `  "]}`,
		"a bool entry":     `{"emails": [true]}`,
		"an object entry":  `{"emails": [{"email": "a@x.test"}]}`,
	} {
		if got, err := validateLookupEmails([]byte(body)); err == nil {
			t.Errorf("%s: accepted (%v), want a refusal", name, got)
		}
	}

	if got, err := validateLookupEmails([]byte(arr(500))); err != nil || len(got) != 500 {
		t.Fatalf("500 entries: %d %v", len(got), err)
	}
	exact := strings.Repeat("é", 1000)
	if got, err := validateLookupEmails([]byte(`{"emails": ["  ` + exact + `  "]}`)); err != nil || len(got) != 1 {
		t.Fatalf("1,000 characters after trim: %v %v", got, err)
	}
	got, err := validateLookupEmails([]byte(`{"emails": [" A+B@X.test ", "", "   ", "a+b@x.test", "C@x.test"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "a+b@x.test c@x.test" {
		t.Fatalf("normalized %q, want trimmed, lowercased, empties ignored, duplicates collapsed", got)
	}
	if got, err := validateLookupEmails([]byte(`{"emails": [" "]}`)); err != nil || len(got) != 0 {
		t.Fatalf("only an empty-after-trim entry: %v %v (want accepted, nothing to read)", got, err)
	}
}
