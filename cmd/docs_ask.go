package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/knadh/listmonk/internal/callouts"
	"github.com/knadh/listmonk/internal/core"
	"github.com/labstack/echo/v4"
)

// Fork (integrations DOCS-ASK-SPEC §3.1, DOCS-ASK-V2-SPEC §3.2) -- the Documentation page's "Ask the
// docs" column. Any logged-in user (the documentation pages' own audience, AdminDoc; no permission,
// D2), and every user gets the same answers (V2 D1: no runbook, no per-user flag). The browser never
// holds the HMAC secret: the fork signs `{mode: "docs", question, lang, docs, app}` -- every page of
// the embedded documentation library and the in-app corpus the frontend build wrote
// (frontend/scripts/build-docs-corpus.mjs -> /admin/docs-corpus.json) -- for the review Lambda and
// relays its 200 as {data: ...}.

// docsCorpusFile is the in-app corpus in the embedded FS (frontend/dist/docs-corpus.json). No route
// serves it: /admin/* outside /admin/static and /admin/docs is the app page.
var docsCorpusFile = path.Join(uriAdmin, "docs-corpus.json")

// MaxDocsQuestionChars caps the question (UTF-16 code units -- what the page's textarea and the
// Lambda count).
const MaxDocsQuestionChars = 1000

var reDocsLang = regexp.MustCompile(`^[a-z]{2}(-[A-Za-z]{2})?$`)

// DocsAsk (POST /api/docs/ask) answers one how-to question: 400 for an empty or over-long question
// or a bad lang, 503 while app.review_url is empty, 502 for any Lambda failure. Logs the question's
// LENGTH and the outcome only -- never its text (I5).
func (a *App) DocsAsk(c echo.Context) error {
	var req struct {
		Question string `json:"question"`
		Lang     string `json:"lang"`
	}
	if err := c.Bind(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("globals.messages.invalidData"))
	}
	n := len(utf16.Encode([]rune(req.Question)))
	if strings.TrimSpace(req.Question) == "" || n > MaxDocsQuestionChars {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("docs.askTooLong"))
	}
	if !reDocsLang.MatchString(req.Lang) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("globals.messages.invalidData"))
	}
	cfg := reviewConfig()
	if cfg.URL == "" {
		return echo.NewHTTPError(http.StatusServiceUnavailable, a.i18n.T("docs.askNotConfigured"))
	}
	docs, err := a.docPages()
	if err != nil {
		a.log.Printf("docs ask: question length %d: reading the documentation pages: %v", n, err)
		return echo.NewHTTPError(http.StatusBadGateway, a.i18n.T("docs.askUnavailable"))
	}
	// V2 §3.2: the built in-app corpus; missing or not JSON is a broken build -- 502, never a silent
	// documentation-only call.
	app, err := a.fs.Read(docsCorpusFile)
	if err != nil || !json.Valid(app) {
		a.log.Printf("docs ask: question length %d: reading the in-app corpus %s: invalid or missing (%v)", n, docsCorpusFile, err)
		return echo.NewHTTPError(http.StatusBadGateway, a.i18n.T("docs.askUnavailable"))
	}
	out, err := core.RequestDocsAsk(cfg, req.Question, req.Lang, visibleDocs(c, docs), json.RawMessage(app))
	if errors.Is(err, core.ErrReviewNotConfigured) {
		return echo.NewHTTPError(http.StatusServiceUnavailable, a.i18n.T("docs.askNotConfigured"))
	}
	if err != nil {
		a.log.Printf("docs ask: question length %d: failed: %v", n, err)
		return echo.NewHTTPError(http.StatusBadGateway, a.i18n.T("docs.askUnavailable"))
	}
	a.log.Printf("docs ask: question length %d: ok", n)
	return c.JSON(http.StatusOK, okResp{out})
}

// docPages reads every documentation page from the embedded FS AdminDoc serves (/admin/docs/*.html),
// sorted by file name; slug = the file name without .html, each with its published call-outs applied
// (callouts.Apply -- the only parse here; the Lambda owns the rest).
func (a *App) docPages() ([]core.DocPage, error) {
	files, err := a.fs.Glob(path.Join(uriAdmin, "/docs/*.html"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	out := make([]core.DocPage, 0, len(files))
	for _, f := range files {
		slug := strings.TrimSuffix(path.Base(f), ".html")
		if !reDocPage.MatchString(slug) {
			continue
		}
		b, err := a.fs.Read(f)
		if err != nil {
			return nil, err
		}
		out = append(out, core.DocPage{Slug: slug, HTML: string(b)})
	}
	if len(out) == 0 {
		return nil, errors.New("no documentation pages")
	}
	// integrations listmonk/DOC-CALLOUTS-SPEC D4: the same applied pages every reader is served (one
	// event read for all of them; a failed read serves every page unapplied, and logs).
	if a.calloutStore != nil && len(a.calloutReg.Entries) > 0 {
		events, err := a.calloutStore.CalloutEvents()
		if err != nil {
			a.log.Printf("docs callouts: reading the events for Ask the docs: %v (serving the pages unapplied)", err)
			return out, nil
		}
		pubs := callouts.Publications(events)
		for i := range out {
			out[i].HTML = string(a.applyCalloutsWith(out[i].Slug, []byte(out[i].HTML), pubs))
		}
	}
	return out, nil
}
