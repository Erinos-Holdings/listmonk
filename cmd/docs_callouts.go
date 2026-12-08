package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/callouts"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

// Fork (documentation call-outs, integrations listmonk/DOC-CALLOUTS-SPEC D3-D6). The Documentation
// page's Call-outs tab: every red call-out on the docs pages (internal/callouts/callouts.json), its
// state derived from the append-only doc_callout_events table at the element's CURRENT text hash,
// and the served pages rewritten by callouts.Apply for every published call-out.
//
//   GET  /api/docs/callouts          any logged-in user or API token (the docs pages' own audience;
//                                    Gate Watch reads it as listmonk_agent): the GET body below
//   POST /api/docs/callouts/publish  decideGate: publish every listed accepted call-out, all or nothing
//   POST /api/docs/callouts/:key     decideGate: accept | unaccept | modify | comment
//
// Both page readers -- AdminDoc (the iframe and the Claude connector) and docPages (Ask the docs) --
// go through applyCallouts, so every reader is served the same page. No Slack notice on any action.

// calloutStore is the table's whole surface: a read of every event, one append, and the publish
// transaction (one event per item, all or nothing).
type calloutStore interface {
	CalloutEvents() ([]callouts.Event, error)
	InsertCalloutEvent(e callouts.Event) error
	PublishCallouts(es []callouts.Event) error
}

// dbCalloutStore is the production store over queries/docs.sql.
type dbCalloutStore struct {
	db *sqlx.DB
	q  *models.Queries
}

func (s dbCalloutStore) CalloutEvents() ([]callouts.Event, error) {
	var out []callouts.Event
	if err := s.q.GetDocCalloutEvents.Select(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s dbCalloutStore) InsertCalloutEvent(e callouts.Event) error {
	var id int64
	return s.q.InsertDocCalloutEvent.Get(&id, e.Key, e.TextHash, e.Action, e.Note, e.UserID, e.UserName)
}

// PublishCallouts writes every event in one transaction: a failed insert writes none of them (I7).
func (s dbCalloutStore) PublishCallouts(es []callouts.Event) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt := tx.Stmtx(s.q.InsertDocCalloutEvent)
	for _, e := range es {
		var id int64
		if err := stmt.Get(&id, e.Key, e.TextHash, e.Action, e.Note, e.UserID, e.UserName); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// calloutPages parses every docs page carrying a call-out (from the embedded FS AdminDoc serves).
func (a *App) calloutPages() (map[string]callouts.Page, error) {
	out := map[string]callouts.Page{}
	for slug := range a.calloutReg.Pages() {
		b, err := a.fs.Read(path.Join(uriAdmin, "/docs", slug+".html"))
		if err != nil {
			return nil, fmt.Errorf("page %s: %w", slug, err)
		}
		p, err := callouts.ParsePage(b)
		if err != nil {
			return nil, fmt.Errorf("page %s: %w", slug, err)
		}
		out[slug] = p
	}
	return out, nil
}

// calloutElement is the entry's element on its page; a registry key with no element is an error
// naming the key (D5's 500; TestRegistryMatchesPages makes it unreachable).
func calloutElement(pages map[string]callouts.Page, e callouts.Entry) (callouts.Page, callouts.Element, error) {
	p, ok := pages[e.Page]
	if !ok {
		return callouts.Page{}, callouts.Element{}, fmt.Errorf("call-out %s: page %s is missing", e.Key, e.Page)
	}
	el, ok := p.Element(e.Key)
	if !ok {
		return callouts.Page{}, callouts.Element{}, fmt.Errorf("call-out %s: no element on page %s", e.Key, e.Page)
	}
	return p, el, nil
}

// applyCallouts is D4 for one served page: the page with every call-out published at its current
// hash applied (callouts.Apply). A page with no call-out is never read against the table; a failed
// event read or a parse failure serves the original bytes and logs.
func (a *App) applyCallouts(slug string, b []byte) []byte {
	if a.calloutStore == nil || len(a.calloutReg.OnPage(slug)) == 0 {
		return b
	}
	events, err := a.calloutStore.CalloutEvents()
	if err != nil {
		a.log.Printf("docs callouts: reading the events for %s: %v (serving the page unapplied)", slug, err)
		return b
	}
	return a.applyCalloutsWith(slug, b, callouts.Publications(events))
}

func (a *App) applyCalloutsWith(slug string, b []byte, pubs map[string]map[string]callouts.Publication) []byte {
	out, err := a.calloutReg.Apply(slug, b, pubs)
	if err != nil {
		a.log.Printf("docs callouts: applying %s: %v (serving the page unapplied)", slug, err)
		return b
	}
	return out
}

// calloutHistoryItem is one line of an entry's history (D6): a stored event (kind "event": action,
// user, note, at; earlier when made against an older wording) or a registry line (kind "registry":
// the day and the line).
type calloutHistoryItem struct {
	Kind     string     `json:"kind"`
	Action   string     `json:"action,omitempty"`
	UserName string     `json:"user_name,omitempty"`
	Note     *string    `json:"note,omitempty"`
	At       *time.Time `json:"at,omitempty"`
	Date     string     `json:"date,omitempty"`
	Line     string     `json:"line,omitempty"`
	Earlier  bool       `json:"earlier"`
}

// calloutEntryView is one entry not published at its current hash (D5). StateBy / StateAt name the
// event that set the state (empty for needs-attention); Red is whether the element is red on its
// page (the quote's colour, D8).
type calloutEntryView struct {
	Key      string               `json:"key"`
	Group    string               `json:"group"`
	Page     string               `json:"page"`
	PageName string               `json:"page_name"`
	Section  string               `json:"section"`
	Title    string               `json:"title"`
	Context  string               `json:"context"`
	Quote    string               `json:"quote"`
	Red      bool                 `json:"red"`
	Accept   string               `json:"accept"`
	Effect   string               `json:"effect"`
	Gates    []string             `json:"gates"`
	Hash     string               `json:"hash"`
	State    string               `json:"state"`
	StateBy  string               `json:"state_by,omitempty"`
	StateAt  *time.Time           `json:"state_at,omitempty"`
	History  []calloutHistoryItem `json:"history"`
}

// calloutPublishedView is one entry published at its current hash (D5, D12): key, hash, at and by
// (the Gate Watch check reads key only) plus the entry view fields, built exactly as for entries --
// the element is still in the embedded source; only the served page is rewritten.
type calloutPublishedView struct {
	Key      string               `json:"key"`
	Hash     string               `json:"hash"`
	At       time.Time            `json:"at"`
	By       string               `json:"by"`
	Group    string               `json:"group"`
	Page     string               `json:"page"`
	PageName string               `json:"page_name"`
	Section  string               `json:"section"`
	Title    string               `json:"title"`
	Context  string               `json:"context"`
	Quote    string               `json:"quote"`
	Red      bool                 `json:"red"`
	Accept   string               `json:"accept"`
	Effect   string               `json:"effect"`
	Gates    []string             `json:"gates"`
	History  []calloutHistoryItem `json:"history"`
}

type calloutCounts struct {
	Total          int `json:"total"`
	NeedsAttention int `json:"needs_attention"`
	Accepted       int `json:"accepted"`
	Modify         int `json:"modify"`
	Published      int `json:"published"`
}

// calloutsView is the GET body (D5).
type calloutsView struct {
	Groups    []callouts.Group       `json:"groups"`
	Entries   []calloutEntryView     `json:"entries"`
	Published []calloutPublishedView `json:"published"`
	Counts    calloutCounts          `json:"counts"`
	CanDecide bool                   `json:"can_decide"`
}

// mountainLoc dates a registry history line (its day starts at US Mountain midnight).
var mountainLoc = func() *time.Location {
	l, err := time.LoadLocation("America/Denver")
	if err != nil {
		return time.UTC
	}
	return l
}()

// calloutHistory is D6: the entry's events (every hash) and its registry lines, newest first. A
// registry line sorts at the start of its day (US Mountain); events at a hash other than the
// current one are marked earlier.
func calloutHistory(e callouts.Entry, hash string, events []callouts.Event) []calloutHistoryItem {
	type item struct {
		at time.Time
		h  calloutHistoryItem
	}
	var items []item
	for _, l := range e.History {
		d, _ := time.ParseInLocation("2006-01-02", l.Date, mountainLoc)
		items = append(items, item{at: d, h: calloutHistoryItem{Kind: "registry", Date: l.Date, Line: l.Line}})
	}
	for _, ev := range events {
		if ev.Key != e.Key {
			continue
		}
		at := ev.CreatedAt
		items = append(items, item{at: at, h: calloutHistoryItem{Kind: "event", Action: ev.Action, UserName: ev.UserName, Note: ev.Note, At: &at, Earlier: ev.TextHash != hash}})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].at.After(items[j].at) })
	out := make([]calloutHistoryItem, 0, len(items))
	for _, it := range items {
		out = append(out, it.h)
	}
	return out
}

// buildCalloutsView is the whole GET body for a user.
func (a *App) buildCalloutsView(u auth.User) (calloutsView, error) {
	events, err := a.calloutStore.CalloutEvents()
	if err != nil {
		return calloutsView{}, err
	}
	pages, err := a.calloutPages()
	if err != nil {
		return calloutsView{}, err
	}
	sorted := append([]callouts.Event(nil), events...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })

	v := calloutsView{Groups: a.calloutReg.Groups, Entries: []calloutEntryView{}, Published: []calloutPublishedView{}, CanDecide: decideGate(u)}
	if v.Groups == nil {
		v.Groups = []callouts.Group{}
	}
	for _, e := range a.calloutReg.Entries {
		p, el, err := calloutElement(pages, e)
		if err != nil {
			return calloutsView{}, err
		}
		v.Counts.Total++
		gates := e.Gates
		if gates == nil {
			gates = []string{}
		}
		state, by := callouts.Resolve(e.Key, el.Hash, sorted)
		if state == callouts.StatePublished {
			v.Counts.Published++
			v.Published = append(v.Published, calloutPublishedView{
				Key: e.Key, Hash: el.Hash, At: by.CreatedAt, By: by.UserName,
				Group: e.Group, Page: e.Page, PageName: p.Name, Section: el.Section,
				Title: e.Title, Context: e.Context, Quote: el.Quote, Red: el.Red, Accept: e.Accept,
				Effect: e.Effect, Gates: gates, History: calloutHistory(e, el.Hash, sorted),
			})
			continue
		}
		switch state {
		case callouts.StateAccepted:
			v.Counts.Accepted++
		case callouts.StateModify:
			v.Counts.Modify++
		default:
			v.Counts.NeedsAttention++
		}
		ev := calloutEntryView{
			Key: e.Key, Group: e.Group, Page: e.Page, PageName: p.Name, Section: el.Section,
			Title: e.Title, Context: e.Context, Quote: el.Quote, Red: el.Red, Accept: e.Accept,
			Effect: e.Effect, Gates: gates, Hash: el.Hash, State: state,
			History: calloutHistory(e, el.Hash, sorted),
		}
		if by != nil {
			at := by.CreatedAt
			ev.StateBy, ev.StateAt = by.UserName, &at
		}
		v.Entries = append(v.Entries, ev)
	}
	return v, nil
}

// GetDocCallouts (GET /api/docs/callouts) returns D5's body; a registry key with no element on its
// page is a 500 naming the key.
func (a *App) GetDocCallouts(c echo.Context) error {
	v, err := a.buildCalloutsView(auth.GetUser(c))
	if err != nil {
		a.log.Printf("docs callouts: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.Ts("globals.messages.errorFetching", "name", "call-outs", "error", err.Error()))
	}
	return c.JSON(http.StatusOK, okResp{v})
}

// calloutRefusal is the shared 403 (not a decider): an API token gets its own message.
func (a *App) calloutRefusal(u auth.User) error {
	if u.Type != auth.UserTypeUser {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("callouts.apiRefused"))
	}
	return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("callouts.forbidden"))
}

// calloutUserName is the name an event records: the user's name, else the username.
func calloutUserName(u auth.User) string {
	if strings.TrimSpace(u.Name) != "" {
		return u.Name
	}
	return u.Username
}

// PostDocCallout (POST /api/docs/callouts/:key) appends one accept / unaccept / modify / comment.
// Body {hash, action, note}. Every refusal writes nothing (D5): not a decider (403), an unknown key
// (404), an unknown action or a malformed body (400), a modify or comment with an empty note or one
// over 2,000 characters (400), a hash other than the element's current one (409, reload), an entry
// already published (409), an unaccept when not accepted (409), an accept when already accepted
// (409). An accept or unaccept stores no note. Returns the GET body.
func (a *App) PostDocCallout(c echo.Context) error {
	u := auth.GetUser(c)
	if !decideGate(u) {
		return a.calloutRefusal(u)
	}
	e, ok := a.calloutReg.Find(c.Param("key"))
	if !ok {
		return echo.NewHTTPError(http.StatusNotFound, a.i18n.T("callouts.unknown"))
	}
	var req struct {
		Hash   string  `json:"hash"`
		Action string  `json:"action"`
		Note   *string `json:"note"`
	}
	if err := json.NewDecoder(c.Request().Body).Decode(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "body"))
	}
	var note *string
	switch req.Action {
	case callouts.ActionAccept, callouts.ActionUnaccept:
	case callouts.ActionModify, callouts.ActionComment:
		n := ""
		if req.Note != nil {
			n = strings.TrimSpace(*req.Note)
		}
		if n == "" {
			return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("callouts.noteRequired"))
		}
		if utf8.RuneCountInString(n) > callouts.NoteMax {
			return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("callouts.noteTooLong"))
		}
		note = &n
	default:
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("callouts.badAction"))
	}

	pages, err := a.calloutPages()
	if err != nil {
		a.log.Printf("docs callouts: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.Ts("globals.messages.errorFetching", "name", "call-outs", "error", err.Error()))
	}
	_, el, err := calloutElement(pages, e)
	if err != nil {
		a.log.Printf("docs callouts: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.Ts("globals.messages.errorFetching", "name", "call-outs", "error", err.Error()))
	}
	if req.Hash != el.Hash {
		return echo.NewHTTPError(http.StatusConflict, a.i18n.T("callouts.stale"))
	}
	events, err := a.calloutStore.CalloutEvents()
	if err != nil {
		a.log.Printf("docs callouts: read failed: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.Ts("globals.messages.errorFetching", "name", "call-outs", "error", err.Error()))
	}
	switch state := callouts.State(e.Key, el.Hash, events); {
	case state == callouts.StatePublished:
		return echo.NewHTTPError(http.StatusConflict, a.i18n.T("callouts.alreadyPublished"))
	case req.Action == callouts.ActionUnaccept && state != callouts.StateAccepted:
		return echo.NewHTTPError(http.StatusConflict, a.i18n.T("callouts.notAccepted"))
	case req.Action == callouts.ActionAccept && state == callouts.StateAccepted:
		return echo.NewHTTPError(http.StatusConflict, a.i18n.T("callouts.alreadyAccepted"))
	}

	ev := callouts.Event{Key: e.Key, TextHash: el.Hash, Action: req.Action, Note: note, UserID: u.ID, UserName: calloutUserName(u)}
	if err := a.calloutStore.InsertCalloutEvent(ev); err != nil {
		a.log.Printf("docs callouts: insert failed: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.Ts("globals.messages.errorCreating", "name", "call-out", "error", err.Error()))
	}
	return a.GetDocCallouts(c)
}

// PublishDocCallouts (POST /api/docs/callouts/publish) publishes what the confirmation showed. Body
// {items: [{key, hash}]}. All or nothing (D5): an empty list is 400; every item must be a known
// call-out, listed once, in state accepted at that hash (its element's current one), else 409 naming
// the first offender and nothing is written. Writes one publish event per item in one transaction
// and returns the GET body.
func (a *App) PublishDocCallouts(c echo.Context) error {
	u := auth.GetUser(c)
	if !decideGate(u) {
		return a.calloutRefusal(u)
	}
	var req struct {
		Items []struct {
			Key  string `json:"key"`
			Hash string `json:"hash"`
		} `json:"items"`
	}
	if err := json.NewDecoder(c.Request().Body).Decode(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "body"))
	}
	if len(req.Items) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("callouts.publishEmpty"))
	}
	pages, err := a.calloutPages()
	if err != nil {
		a.log.Printf("docs callouts: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.Ts("globals.messages.errorFetching", "name", "call-outs", "error", err.Error()))
	}
	events, err := a.calloutStore.CalloutEvents()
	if err != nil {
		a.log.Printf("docs callouts: read failed: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.Ts("globals.messages.errorFetching", "name", "call-outs", "error", err.Error()))
	}
	name := calloutUserName(u)
	seen := map[string]bool{}
	out := make([]callouts.Event, 0, len(req.Items))
	for _, it := range req.Items {
		refuse := echo.NewHTTPError(http.StatusConflict, a.i18n.Ts("callouts.publishRefused", "key", it.Key))
		e, ok := a.calloutReg.Find(it.Key)
		if !ok || seen[it.Key] {
			return refuse
		}
		seen[it.Key] = true
		_, el, err := calloutElement(pages, e)
		if err != nil {
			a.log.Printf("docs callouts: %v", err)
			return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.Ts("globals.messages.errorFetching", "name", "call-outs", "error", err.Error()))
		}
		if it.Hash != el.Hash || callouts.State(e.Key, el.Hash, events) != callouts.StateAccepted {
			return refuse
		}
		out = append(out, callouts.Event{Key: e.Key, TextHash: el.Hash, Action: callouts.ActionPublish, UserID: u.ID, UserName: name})
	}
	if err := a.calloutStore.PublishCallouts(out); err != nil {
		a.log.Printf("docs callouts: publish failed: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.Ts("globals.messages.errorCreating", "name", "publish", "error", err.Error()))
	}
	return a.GetDocCallouts(c)
}
