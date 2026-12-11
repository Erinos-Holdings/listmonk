package main

import (
	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/labstack/echo/v4"
)

// Fork (user 2026-12-10): documentation pages only one person may read, by username. Hard-coded by
// decision -- not a permission, not a setting. Everyone else gets the 404 of a page that does not
// exist, from both page readers: AdminDoc (the library's frame and the Claude connector) and Ask the
// docs. The library's contents column hides the same pages (frontend docsLibrary.mjs `only`).
var privateDocs = map[string]string{
	"klaviyo-comparison": "rjackson",
}

// docVisible reports whether the request's user may read the documentation page.
func docVisible(c echo.Context, slug string) bool {
	owner, ok := privateDocs[slug]
	if !ok {
		return true
	}
	u, _ := c.Get(auth.UserHTTPCtxKey).(auth.User)
	return u.Username == owner
}

// visibleDocs drops the pages the request's user may not read.
func visibleDocs(c echo.Context, docs []core.DocPage) []core.DocPage {
	out := make([]core.DocPage, 0, len(docs))
	for _, d := range docs {
		if docVisible(c, d.Slug) {
			out = append(out, d)
		}
	}
	return out
}
