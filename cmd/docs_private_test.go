package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/labstack/echo/v4"
)

// Fork (user 2026-12-10): a private documentation page is read by its one username; everyone else,
// and a request with no user, is refused. Every other page is open to all.
func TestDocVisible(t *testing.T) {
	ctx := func(username string) echo.Context {
		c := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/", nil), httptest.NewRecorder())
		if username != "" {
			c.Set(auth.UserHTTPCtxKey, auth.User{Username: username})
		}
		return c
	}
	if len(privateDocs) != 1 || privateDocs["klaviyo-comparison"] != "rjackson" {
		t.Fatalf("privateDocs = %v", privateDocs)
	}
	for user, want := range map[string]bool{"rjackson": true, "someone": false, "": false, "Rjackson": false} {
		if got := docVisible(ctx(user), "klaviyo-comparison"); got != want {
			t.Errorf("docVisible(%q, klaviyo-comparison) = %v, want %v", user, got, want)
		}
		if !docVisible(ctx(user), "matrices") {
			t.Errorf("docVisible(%q, matrices) = false", user)
		}
	}
	docs := []core.DocPage{{Slug: "matrices"}, {Slug: "klaviyo-comparison"}}
	if got := visibleDocs(ctx("someone"), docs); len(got) != 1 || got[0].Slug != "matrices" {
		t.Errorf("visibleDocs(someone) = %v", got)
	}
	if got := visibleDocs(ctx("rjackson"), docs); len(got) != 2 {
		t.Errorf("visibleDocs(rjackson) = %v", got)
	}
}
