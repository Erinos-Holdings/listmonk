package callouts

// Fork (documentation call-outs) -- integrations listmonk/DOC-CALLOUTS-SPEC I1-I4: the registry
// matches the real docs pages (every key on exactly one element of its page, every red element
// covered, the shape rules); a text edit needs a history line carrying the new hash, and no hash
// repeats; State per D3; Apply per D4; TextHash's boundaries.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

// docsDir is the real documentation pages (embedded at /admin/docs by the build).
var docsDir = filepath.Join("..", "..", "frontend", "public", "docs")

func realPages(t *testing.T) map[string][]byte {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(docsDir, "*.html"))
	if err != nil || len(files) == 0 {
		t.Fatalf("docs pages: %v (%d)", err, len(files))
	}
	out := map[string][]byte{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSuffix(filepath.Base(f), ".html")] = b
	}
	return out
}

func mustLoad(t *testing.T) Registry {
	t.Helper()
	r, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// I1 (and I2's page half): the embedded registry against frontend/public/docs.
func TestRegistryMatchesPages(t *testing.T) {
	r := mustLoad(t)
	if err := CheckPages(r, realPages(t)); err != nil {
		t.Fatal(err)
	}
	if len(r.Entries) == 0 {
		t.Fatal("no entries")
	}
	// Every entry's group is a registry group (Parse), and every group has an entry.
	used := map[string]bool{}
	for _, e := range r.Entries {
		used[e.Group] = true
	}
	for _, g := range r.Groups {
		if !used[g.Key] {
			t.Errorf("group %q has no entry", g.Key)
		}
	}
}

// I1's shape rules, each refused by Parse or CheckPages.
func TestRegistryRules(t *testing.T) {
	r := mustLoad(t)
	pages := realPages(t)
	mut := func(f func(*Registry)) error {
		b, _ := json.Marshal(r)
		var c Registry
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		f(&c)
		b, _ = json.Marshal(c)
		p, err := Parse(b)
		if err != nil {
			return err
		}
		return CheckPages(p, pages)
	}
	cases := map[string]func(*Registry){
		"duplicate key":     func(c *Registry) { c.Entries = append(c.Entries, c.Entries[0]) },
		"publish key":       func(c *Registry) { c.Entries[0].Key = "publish" },
		"ill-formed key":    func(c *Registry) { c.Entries[0].Key = "Bad Key" },
		"unknown group":     func(c *Registry) { c.Entries[0].Group = "nope" },
		"reserved page":     func(c *Registry) { c.Entries[0].Page = ReservedSlug },
		"missing page":      func(c *Registry) { c.Entries[0].Page = "no-such-page" },
		"long context":      func(c *Registry) { c.Entries[0].Context = strings.Repeat("é", ContextMax+1) },
		"long accept":       func(c *Registry) { c.Entries[0].Accept = strings.Repeat("é", AcceptMax+1) },
		"empty accept":      func(c *Registry) { c.Entries[0].Accept = " " },
		"bad effect":        func(c *Registry) { c.Entries[0].Effect = "hide" },
		"key on no element": func(c *Registry) { c.Entries = append(c.Entries, withKey(c.Entries[0], "not-on-the-page")) },
		"no history":        func(c *Registry) { c.Entries[0].History = nil },
		"history date order": func(c *Registry) {
			c.Entries[0].History = append(c.Entries[0].History, HistoryLine{Date: "2026-01-01", Line: "x"})
		},
	}
	for name, f := range cases {
		if err := mut(f); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := mut(func(*Registry) {}); err != nil {
		t.Fatalf("the unchanged registry is refused: %v", err)
	}

	// A docs page named `callouts`, a stray data-callout, an uncovered red element, a key on two
	// elements -- each refused.
	page := func(slug, body string) map[string][]byte {
		out := map[string][]byte{}
		for k, v := range pages {
			out[k] = v
		}
		out[slug] = []byte(body)
		return out
	}
	for name, ps := range map[string]map[string][]byte{
		"page named callouts": page(ReservedSlug, "<p>x</p>"),
		"stray key":           page("extra", `<p data-callout="no-such-key" id="callout-no-such-key">x</p>`),
		"uncovered red":       page("extra", `<p class="pushback">x</p>`),
		"key on two elements": page(r.Entries[0].Page, string(pages[r.Entries[0].Page])+`<p data-callout="`+r.Entries[0].Key+`">x</p>`),
	} {
		if err := CheckPages(r, ps); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// Red nested inside a keyed element or a legend is covered.
	if err := CheckPages(r, page("extra", `<div data-callout-legend><span class="pushback">x</span></div>`)); err != nil {
		t.Errorf("red inside a legend refused: %v", err)
	}
}

func withKey(e Entry, key string) Entry {
	e.Key = key
	return e
}

// I2: a text edit with no history line fails naming the key; with a matching line it passes; a
// hash repeated in one entry's history is refused.
func TestEditNeedsHistory(t *testing.T) {
	r := mustLoad(t)
	pages := realPages(t)
	e := r.Entries[0]
	el := mustElement(t, pages[e.Page], e.Key)

	// Alter the element's text in memory: one word added inside the keyed element.
	edited := insertText(t, pages[e.Page], e.Key, " Reworded.")
	altered := map[string][]byte{}
	for k, v := range pages {
		altered[k] = v
	}
	altered[e.Page] = edited
	err := CheckPages(r, altered)
	if err == nil || !strings.Contains(err.Error(), e.Key) {
		t.Fatalf("an edit with no history line: err %v, want one naming %s", err, e.Key)
	}

	newHash := mustElement(t, edited, e.Key).Hash
	if newHash == el.Hash {
		t.Fatal("the edit did not change the hash")
	}
	r2 := clone(t, r)
	r2.Entries[0].History = append(r2.Entries[0].History, HistoryLine{Date: "2026-12-08", Hash: newHash, Line: "Reworded after Kaylinn's comment."})
	if err := CheckPages(mustParse(t, r2), altered); err != nil {
		t.Fatalf("an edit with its history line: %v", err)
	}

	// A hash may appear only once: rewording back to the first text with a line carrying it again.
	r3 := clone(t, r2)
	r3.Entries[0].History = append(r3.Entries[0].History, HistoryLine{Date: "2026-12-09", Hash: el.Hash, Line: "Reverted."})
	b, _ := json.Marshal(r3)
	if _, err := Parse(b); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("a repeated hash: err %v", err)
	}
	// A hash-less line after the newest hash does not change the newest hash.
	r4 := clone(t, r)
	r4.Entries[0].History = append(r4.Entries[0].History, HistoryLine{Date: "2026-12-08", Line: "A note with no text change."})
	if err := CheckPages(mustParse(t, r4), pages); err != nil {
		t.Fatalf("a hash-less line: %v", err)
	}
}

func clone(t *testing.T, r Registry) Registry {
	t.Helper()
	b, _ := json.Marshal(r)
	var c Registry
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func mustParse(t *testing.T, r Registry) Registry {
	t.Helper()
	b, _ := json.Marshal(r)
	p, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func mustElement(t *testing.T, page []byte, key string) Element {
	t.Helper()
	p, err := ParsePage(page)
	if err != nil {
		t.Fatal(err)
	}
	el, ok := p.Element(key)
	if !ok {
		t.Fatalf("no element %s", key)
	}
	return el
}

// insertText appends a text node inside the keyed element and re-renders the page.
func insertText(t *testing.T, page []byte, key, s string) []byte {
	t.Helper()
	p, err := ParsePage(page)
	if err != nil {
		t.Fatal(err)
	}
	el, _ := p.Element(key)
	el.node.AppendChild(&html.Node{Type: html.TextNode, Data: s})
	var buf bytes.Buffer
	if err := html.Render(&buf, p.doc); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// I3: State per D3.
func TestState(t *testing.T) {
	at := time.Date(2026, 12, 8, 17, 0, 0, 0, time.UTC)
	n := int64(0)
	ev := func(key, hash, action string) Event {
		n++
		return Event{ID: n, Key: key, TextHash: hash, Action: action, UserName: "Kaylinn", CreatedAt: at.Add(time.Duration(n) * time.Minute)}
	}
	const k, h, old = "ajc-order-confirmation", "h1", "h0"
	cases := []struct {
		name   string
		events []Event
		want   string
	}{
		{"no events", nil, StateNeedsAttention},
		{"accept", []Event{ev(k, h, ActionAccept)}, StateAccepted},
		{"modify", []Event{ev(k, h, ActionModify)}, StateModify},
		{"comment is inert", []Event{ev(k, h, ActionComment)}, StateNeedsAttention},
		{"comment after accept is inert", []Event{ev(k, h, ActionAccept), ev(k, h, ActionComment)}, StateAccepted},
		{"accept then unaccept", []Event{ev(k, h, ActionAccept), ev(k, h, ActionUnaccept)}, StateNeedsAttention},
		{"modify, accept, unaccept", []Event{ev(k, h, ActionModify), ev(k, h, ActionAccept), ev(k, h, ActionUnaccept)}, StateModify},
		{"accept, modify", []Event{ev(k, h, ActionAccept), ev(k, h, ActionModify)}, StateModify},
		{"modify, accept", []Event{ev(k, h, ActionModify), ev(k, h, ActionAccept)}, StateAccepted},
		{"accept, publish", []Event{ev(k, h, ActionAccept), ev(k, h, ActionPublish)}, StatePublished},
		{"older-hash events ignored", []Event{ev(k, old, ActionAccept), ev(k, old, ActionModify)}, StateNeedsAttention},
		{"published at an old hash", []Event{ev(k, old, ActionAccept), ev(k, old, ActionPublish)}, StateNeedsAttention},
		{"other keys ignored", []Event{ev("other", h, ActionAccept)}, StateNeedsAttention},
		{"accept twice, unaccept once", []Event{ev(k, h, ActionAccept), ev(k, h, ActionAccept), ev(k, h, ActionUnaccept)}, StateAccepted},
	}
	for _, c := range cases {
		if got := State(k, h, c.events); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	// Unordered input is ordered by id.
	es := []Event{ev(k, h, ActionModify), ev(k, h, ActionAccept)}
	es[0], es[1] = es[1], es[0]
	if got := State(k, h, es); got != StateAccepted {
		t.Errorf("unordered: %s", got)
	}
	// Resolve names the event that set the state.
	if s, by := Resolve(k, h, []Event{ev(k, h, ActionAccept)}); s != StateAccepted || by == nil || by.UserName != "Kaylinn" {
		t.Errorf("resolve: %s %v", s, by)
	}
}

// I4's TextHash: tags dropped, entities decoded, a space at block and cell boundaries, whitespace
// collapsed; inline tags join with no space.
func TestTextHash(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<table><tr id="r"><td>Preheader length</td><td>Warns over  100
		characters</td><td>Don&#x27;t &amp; <b>bold</b>, ok</td></tr></table><p id="p"><span class="lead">Note</span>Text<br>after</p>`))
	if err != nil {
		t.Fatal(err)
	}
	byID := func(id string) *html.Node {
		var found *html.Node
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if v, _ := attr(n, "id"); v == id && n.Type == html.ElementNode {
				found = n
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(doc)
		return found
	}
	if got, want := Text(byID("r")), "Preheader length Warns over 100 characters Don't & bold, ok"; got != want {
		t.Fatalf("row text %q, want %q", got, want)
	}
	if got := TextHash(byID("r")); got != Hash("Preheader length Warns over 100 characters Don't & bold, ok") {
		t.Fatalf("row hash %s", got)
	}
	if got, want := Text(byID("p")), "NoteText after"; got != want {
		t.Fatalf("paragraph text %q, want %q (an inline label joins; <br> is a boundary)", got, want)
	}
	if got, want := text(byID("p"), true), "Note Text after"; got != want {
		t.Fatalf("quote %q, want %q", got, want)
	}
}

// I4: Apply.
func TestApply(t *testing.T) {
	reg := Registry{
		Groups: []Group{{Key: "g", Title: "G"}},
		Entries: []Entry{
			{Key: "rm", Group: "g", Page: "p", Effect: EffectRemove},
			{Key: "pl", Group: "g", Page: "p", Effect: EffectPlain},
			{Key: "row", Group: "g", Page: "p", Effect: EffectPlain},
			{Key: "box", Group: "g", Page: "p", Effect: EffectPlain},
		},
	}
	page := []byte(`<!doctype html><html><head><title>P</title></head><body>
<p>Intro <span class="pushback" data-callout-legend>Red marks a departure.</span></p>
<p>Keep <span class="pushback" data-callout="rm" id="callout-rm">remove me</span> end.</p>
<p class="pushback x" data-callout="pl" id="callout-pl"><span class="lead">Changed</span>Plain <b class="pushback">bold</b> text.</p>
<table><tr data-callout="row" id="callout-row"><td>Topic</td><td>Suggested</td></tr></table>
<div class="warn" data-callout="box" id="callout-box"><b><span class="pushback">1. Item.</span></b><p>Body.</p></div>
</body></html>`)
	p, err := ParsePage(page)
	if err != nil {
		t.Fatal(err)
	}
	hash := map[string]string{}
	for _, el := range p.Elements {
		hash[el.Key] = el.Hash
	}
	at := time.Date(2026, 12, 9, 3, 30, 0, 0, time.UTC) // Dec 8 in US Mountain
	pub := func(keys ...string) map[string]map[string]Publication {
		out := map[string]map[string]Publication{}
		for _, k := range keys {
			out[k] = map[string]Publication{hash[k]: {Hash: hash[k], By: "Kaylinn Brophy", At: at}}
		}
		return out
	}

	// Nothing published: byte-identical, and so is a publish at an older hash.
	if out, err := reg.Apply("p", page, nil); err != nil || !bytes.Equal(out, page) {
		t.Fatalf("nothing published: changed (%v)", err)
	}
	stale := map[string]map[string]Publication{"rm": {"oldhash": {Hash: "oldhash", By: "K", At: at}}}
	if out, _ := reg.Apply("p", page, stale); !bytes.Equal(out, page) {
		t.Fatal("a publish at an older hash changed the page")
	}
	// Another page's publications never touch this page.
	if out, _ := reg.Apply("other", page, pub("rm")); !bytes.Equal(out, page) {
		t.Fatal("another page's publish changed this page")
	}

	// Remove: the element is gone, the rest stays, the legend stays (others unpublished).
	out, err := reg.Apply("p", page, pub("rm"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if strings.Contains(s, "remove me") || !strings.Contains(s, "Keep") || !strings.Contains(s, "Red marks a departure.") {
		t.Fatalf("remove: %s", s)
	}

	// Plain on a paragraph: the class gone from it and its descendants, the label gone, the line
	// appended; other classes kept.
	out, _ = reg.Apply("p", page, pub("pl"))
	s = string(out)
	el := section(t, s, `<p class="x" data-callout="pl"`, "</p>")
	if strings.Contains(el, "pushback") || strings.Contains(el, "Changed") ||
		!strings.Contains(el, "Plain <b>bold</b> text.<br/>Approved by Kaylinn Brophy, Dec 8, 2026.") {
		t.Fatalf("plain paragraph: %s", el)
	}

	// Plain on a row: only the approval line, inside the last cell.
	out, _ = reg.Apply("p", page, pub("row"))
	if el := section(t, string(out), `id="callout-row"`, "</tr>"); !strings.Contains(el, "<td>Suggested<br/>Approved by Kaylinn Brophy, Dec 8, 2026.</td>") {
		t.Fatalf("plain row: %s", el)
	}

	// Plain on a block: the red dropped inside, the line as its own paragraph.
	out, _ = reg.Apply("p", page, pub("box"))
	if el := section(t, string(out), `id="callout-box"`, "</div>"); strings.Contains(el, "pushback") || !strings.Contains(el, "<p>Body.</p><p>Approved by Kaylinn Brophy, Dec 8, 2026.</p>") {
		t.Fatalf("plain block: %s", el)
	}

	// Every keyed element published: the legend is dropped too.
	out, _ = reg.Apply("p", page, pub("rm", "pl", "row", "box"))
	if strings.Contains(string(out), "Red marks a departure.") || strings.Contains(string(out), "pushback") {
		t.Fatalf("all published: the legend or a red element stayed: %s", out)
	}
	// One left unpublished: the legend stays.
	out, _ = reg.Apply("p", page, pub("rm", "pl", "row"))
	if !strings.Contains(string(out), "Red marks a departure.") {
		t.Fatal("a legend dropped while a call-out is unpublished")
	}
}

// section is the substring of s from the element's attribute to the first `end` after it.
func section(t *testing.T, s, from, end string) string {
	t.Helper()
	i := strings.Index(s, from)
	if i < 0 {
		t.Fatalf("%s not in %s", from, s)
	}
	j := strings.Index(s[i:], end)
	if j < 0 {
		t.Fatalf("%s not after %s", end, from)
	}
	return s[i : i+j+len(end)]
}
