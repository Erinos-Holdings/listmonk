// Package callouts is the fork's home for the Documentation page's Call-outs tab (integrations
// listmonk/DOC-CALLOUTS-SPEC D1-D6). The registry -- every red call-out on the documentation pages,
// with what Accept means for it -- is the embedded callouts.json; the page element carries the key
// (`data-callout="<key>"`, `id="callout-<key>"`); each Accept, Undo, Modify, comment and Publish is a
// row of the append-only doc_callout_events table (internal/migrations/v6.2.53.go).
//
// The state of a call-out is derived (State) from the events at its element's CURRENT text hash
// (TextHash), so a text edit returns it to needs-attention; the history line that edit needs is a
// registry `history` entry carrying the new hash (the TestEditNeedsHistory rule). Apply is the ONE
// rewrite of a served page: every reader (AdminDoc, Ask the docs) calls it.
package callouts

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // the approval line's US Mountain date on a host with no zoneinfo
	"unicode/utf8"
)

//go:embed callouts.json
var registryJSON []byte

// Effects (D1/D4): what Publish does to the call-out's element on the served page.
const (
	EffectRemove = "remove"
	EffectPlain  = "plain"
)

// Actions (D2): the event table's action CHECK.
const (
	ActionAccept   = "accept"
	ActionUnaccept = "unaccept"
	ActionModify   = "modify"
	ActionComment  = "comment"
	ActionPublish  = "publish"
)

// States (D3).
const (
	StateNeedsAttention = "needs-attention"
	StateAccepted       = "accepted"
	StateModify         = "modify"
	StatePublished      = "published"
)

// Limits (D1/D5).
const (
	ContextMax = 400
	AcceptMax  = 300
	NoteMax    = 2000
)

// ReservedSlug is the Call-outs tab's address (/documentation/callouts): no docs page may take it.
const ReservedSlug = "callouts"

// publishKey is the publish route's path segment: no call-out may take it.
const publishKey = "publish"

var (
	reKey  = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	rePage = regexp.MustCompile(`^[a-z0-9-]+$`)
	reHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Group is one heading of the tab, in registry order.
type Group struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// HistoryLine is one registry changelog entry (D1): the day, one line, and -- on the addition and
// on every text edit -- the element's text hash after it.
type HistoryLine struct {
	Date string `json:"date"`
	Hash string `json:"hash,omitempty"`
	Line string `json:"line"`
}

// Entry is one call-out.
type Entry struct {
	Key     string        `json:"key"`
	Group   string        `json:"group"`
	Page    string        `json:"page"`
	Title   string        `json:"title"`
	Context string        `json:"context"`
	Accept  string        `json:"accept"`
	Effect  string        `json:"effect"`
	Gates   []string      `json:"gates"`
	History []HistoryLine `json:"history"`
}

// Registry is callouts.json.
type Registry struct {
	Groups  []Group `json:"groups"`
	Entries []Entry `json:"entries"`
}

// Load parses the embedded callouts.json and checks its shape (Parse). Called once at boot; a bad
// file fails the boot.
func Load() (Registry, error) {
	return Parse(registryJSON)
}

// Parse decodes a registry and checks everything that needs no page: unique keys of the key shape
// (never `publish`), a known group, a page slug (never `callouts`), non-empty title, the context
// and accept caps, a known effect, and a history whose first entry carries a hash, whose dates
// parse and never decrease, whose hashes are 64 lowercase hex characters, and in which no hash
// appears twice (D1). The page-side rules (the element exists, its hash is the newest history
// hash, coverage) are CheckPages.
func Parse(b []byte) (Registry, error) {
	var r Registry
	if err := json.Unmarshal(b, &r); err != nil {
		return Registry{}, fmt.Errorf("callouts: callouts.json: %w", err)
	}
	var errs []error
	groups := map[string]bool{}
	for _, g := range r.Groups {
		if !reKey.MatchString(g.Key) || groups[g.Key] || strings.TrimSpace(g.Title) == "" {
			errs = append(errs, fmt.Errorf("group %q: empty, duplicate or ill-formed key, or no title", g.Key))
		}
		groups[g.Key] = true
	}
	keys := map[string]bool{}
	for _, e := range r.Entries {
		if err := checkEntry(e, groups, keys); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Key, err))
		}
		keys[e.Key] = true
	}
	if len(errs) > 0 {
		return Registry{}, fmt.Errorf("callouts: callouts.json: %w", errors.Join(errs...))
	}
	return r, nil
}

func checkEntry(e Entry, groups, seen map[string]bool) error {
	switch {
	case !reKey.MatchString(e.Key):
		return fmt.Errorf("key is not [a-z0-9-]{1,64}")
	case e.Key == publishKey:
		return fmt.Errorf("key %q is the publish route", publishKey)
	case seen[e.Key]:
		return fmt.Errorf("duplicate key")
	case !groups[e.Group]:
		return fmt.Errorf("unknown group %q", e.Group)
	case !rePage.MatchString(e.Page) || e.Page == ReservedSlug:
		return fmt.Errorf("page %q is not a docs page slug", e.Page)
	case strings.TrimSpace(e.Title) == "":
		return fmt.Errorf("empty title")
	case strings.TrimSpace(e.Context) == "" || utf8.RuneCountInString(e.Context) > ContextMax:
		return fmt.Errorf("context is empty or over %d characters (%d)", ContextMax, utf8.RuneCountInString(e.Context))
	case strings.TrimSpace(e.Accept) == "" || utf8.RuneCountInString(e.Accept) > AcceptMax:
		return fmt.Errorf("accept is empty or over %d characters (%d)", AcceptMax, utf8.RuneCountInString(e.Accept))
	case e.Effect != EffectRemove && e.Effect != EffectPlain:
		return fmt.Errorf("effect %q is not remove or plain", e.Effect)
	}
	for _, g := range e.Gates {
		if strings.TrimSpace(g) == "" {
			return fmt.Errorf("an empty gate id")
		}
	}
	return checkHistory(e.History)
}

// checkHistory is the history's file-only half of D1 / I2.
func checkHistory(h []HistoryLine) error {
	if len(h) == 0 || h[0].Hash == "" {
		return fmt.Errorf("no history (the first entry is the addition, with the text hash)")
	}
	var prev time.Time
	hashes := map[string]bool{}
	for i, l := range h {
		d, err := time.Parse("2006-01-02", l.Date)
		if err != nil {
			return fmt.Errorf("history entry %d: date %q is not a date", i, l.Date)
		}
		if i > 0 && d.Before(prev) {
			return fmt.Errorf("history entry %d: date %s is before the previous entry's", i, l.Date)
		}
		prev = d
		if strings.TrimSpace(l.Line) == "" {
			return fmt.Errorf("history entry %d: empty line", i)
		}
		if l.Hash == "" {
			continue
		}
		if !reHash.MatchString(l.Hash) {
			return fmt.Errorf("history entry %d: hash %q is not 64 lowercase hex characters", i, l.Hash)
		}
		if hashes[l.Hash] {
			return fmt.Errorf("history entry %d: hash %s appears twice (rewording back to an earlier text would revive its old Accept or Publish -- reword differently)", i, l.Hash)
		}
		hashes[l.Hash] = true
	}
	return nil
}

// NewestHash is the hash of the entry's newest hash-bearing history line.
func (e Entry) NewestHash() string {
	for i := len(e.History) - 1; i >= 0; i-- {
		if e.History[i].Hash != "" {
			return e.History[i].Hash
		}
	}
	return ""
}

// Find returns the entry with the key.
func (r Registry) Find(key string) (Entry, bool) {
	for _, e := range r.Entries {
		if e.Key == key {
			return e, true
		}
	}
	return Entry{}, false
}

// OnPage is the registry's entries for one page, in registry order.
func (r Registry) OnPage(slug string) []Entry {
	var out []Entry
	for _, e := range r.Entries {
		if e.Page == slug {
			out = append(out, e)
		}
	}
	return out
}

// Pages is every page carrying at least one call-out.
func (r Registry) Pages() map[string]bool {
	out := map[string]bool{}
	for _, e := range r.Entries {
		out[e.Page] = true
	}
	return out
}

// Hash is the lowercase hex SHA-256 of a normalized text (TextHash's last step).
func Hash(text string) string {
	s := sha256.Sum256([]byte(text))
	return hex.EncodeToString(s[:])
}

// Event is one doc_callout_events row.
type Event struct {
	ID        int64     `db:"id" json:"-"`
	Key       string    `db:"callout_key" json:"-"`
	TextHash  string    `db:"text_hash" json:"-"`
	Action    string    `db:"action" json:"-"`
	Note      *string   `db:"note" json:"-"`
	UserID    int       `db:"user_id" json:"-"`
	UserName  string    `db:"user_name" json:"-"`
	CreatedAt time.Time `db:"created_at" json:"-"`
}

// Resolve is D3's state rule over one call-out's events (other keys' events are ignored), at its
// current hash: only events whose text_hash equals `hash` count. A publish → published; otherwise
// the latest of accept / modify decides (accept → accepted, modify → modify, none →
// needs-attention), where an unaccept cancels the latest uncancelled accept before it; comment never
// changes state. The event that set the state is returned with it (nil for needs-attention).
func Resolve(key, hash string, events []Event) (string, *Event) {
	cur := make([]Event, 0, len(events))
	for _, e := range events {
		if e.Key == key && e.TextHash == hash {
			cur = append(cur, e)
		}
	}
	sortByID(cur)
	for i := range cur {
		if cur[i].Action == ActionPublish {
			p := cur[i]
			return StatePublished, &p
		}
	}
	var seq []Event
	for _, e := range cur {
		switch e.Action {
		case ActionAccept, ActionModify:
			seq = append(seq, e)
		case ActionUnaccept:
			for j := len(seq) - 1; j >= 0; j-- {
				if seq[j].Action == ActionAccept {
					seq = append(seq[:j], seq[j+1:]...)
					break
				}
			}
		}
	}
	if len(seq) == 0 {
		return StateNeedsAttention, nil
	}
	last := seq[len(seq)-1]
	if last.Action == ActionAccept {
		return StateAccepted, &last
	}
	return StateModify, &last
}

// State is Resolve without the event.
func State(key, hash string, events []Event) string {
	s, _ := Resolve(key, hash, events)
	return s
}

func sortByID(es []Event) {
	for i := 1; i < len(es); i++ {
		for j := i; j > 0 && es[j].ID < es[j-1].ID; j-- {
			es[j], es[j-1] = es[j-1], es[j]
		}
	}
}

// Publication is one call-out's publish at one hash: who and when (the approval line, D4).
type Publication struct {
	Hash string
	By   string
	At   time.Time
}

// Publications indexes every publish event: key → hash → the first publish at that hash. Apply
// reads it at the element's current hash, so a publish of an earlier wording applies nothing.
func Publications(events []Event) map[string]map[string]Publication {
	out := map[string]map[string]Publication{}
	sorted := append([]Event(nil), events...)
	sortByID(sorted)
	for _, e := range sorted {
		if e.Action != ActionPublish {
			continue
		}
		m := out[e.Key]
		if m == nil {
			m = map[string]Publication{}
			out[e.Key] = m
		}
		if _, ok := m[e.TextHash]; !ok {
			m[e.TextHash] = Publication{Hash: e.TextHash, By: e.UserName, At: e.CreatedAt}
		}
	}
	return out
}

// mountain is US Mountain time (the approval line's date, D4).
var mountain = func() *time.Location {
	l, err := time.LoadLocation("America/Denver")
	if err != nil {
		return time.UTC
	}
	return l
}()

// ApprovalLine is D4's `Approved by <user_name>, <Mon D, YYYY>.` (the date in US Mountain).
func ApprovalLine(p Publication) string {
	return fmt.Sprintf("Approved by %s, %s.", p.By, p.At.In(mountain).Format("Jan 2, 2006"))
}
