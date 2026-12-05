package main

import (
	"errors"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/labstack/echo/v4"
)

// Fork (integrations DOCS-ASK-SPEC §3.1) -- the Documentation page's "Ask the docs" column. Any
// logged-in user (the documentation pages' own audience, AdminDoc; no permission, D2). The browser
// never holds the HMAC secret: the fork signs `{mode: "docs", question, lang, runbook, docs}` -- every
// page of the embedded documentation library, and the per-user runbook decision (D10) -- for the
// review Lambda and relays its 200 as {data: ...}.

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
	out, err := core.RequestDocsAsk(cfg, req.Question, req.Lang, docs, docsRunbookAllowed(auth.GetUser(c)))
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

// docsRunbookAllowed is the role boundary of the runbook (DOCS-ASK-SPEC D10, I15): a PERSON (a
// user-type account, never an API token -- the external BI token holds lists:get_all, §8 G1) whose
// role holds lists:get_all gets runbook-backed answers; a brand-scoped user (no lists:get_all) gets
// answers from the documentation pages only. Super Admin by role id: a loaded user carries it in
// UserRole.ID with UserRoleID zeroed (setupUserFields), so HasPerm's short-circuit never fires --
// the canDecide precedent (usage_decisions.go) checks both.
func docsRunbookAllowed(u auth.User) bool {
	if u.Type != auth.UserTypeUser {
		return false
	}
	if u.UserRole.ID == auth.SuperAdminRoleID || u.UserRoleID == auth.SuperAdminRoleID {
		return true
	}
	_, ok := u.PermissionsMap[auth.PermListGetAll]
	return ok
}

// docPages reads every documentation page from the embedded FS AdminDoc serves (/admin/docs/*.html),
// sorted by file name; slug = the file name without .html. No HTML parsing here (the Lambda owns it).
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
	return out, nil
}
