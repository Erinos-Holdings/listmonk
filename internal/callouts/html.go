package callouts

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The attributes a docs page carries (D1).
const (
	AttrKey    = "data-callout"
	AttrLegend = "data-callout-legend"
	IDPrefix   = "callout-"
	classRed   = "pushback"
	classLabel = "lead"
)

// boundary is the set of elements whose start and end are a word boundary in an element's text
// (D1: "a space joined at every block and table-cell boundary").
var boundary = map[atom.Atom]bool{
	atom.Address: true, atom.Article: true, atom.Aside: true, atom.Blockquote: true, atom.Br: true,
	atom.Caption: true, atom.Dd: true, atom.Details: true, atom.Div: true, atom.Dl: true, atom.Dt: true,
	atom.Fieldset: true, atom.Figcaption: true, atom.Figure: true, atom.Footer: true, atom.Form: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true,
	atom.Header: true, atom.Hr: true, atom.Li: true, atom.Main: true, atom.Nav: true, atom.Ol: true,
	atom.P: true, atom.Pre: true, atom.Section: true, atom.Summary: true, atom.Table: true,
	atom.Tbody: true, atom.Td: true, atom.Tfoot: true, atom.Th: true, atom.Thead: true, atom.Tr: true,
	atom.Ul: true,
}

// text is an element's text content: entities decoded (the parser's job), tags dropped, a space at
// every block and table-cell boundary, whitespace collapsed and trimmed. With labels set a `.lead`
// label is a boundary too (the tab's quote, so "Note to Kaylinn" never runs into the next word);
// the hash never sets it.
func text(n *html.Node, labels bool) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)
			return
		case html.CommentNode:
			return
		case html.ElementNode:
			if n.DataAtom == atom.Script || n.DataAtom == atom.Style {
				return
			}
		}
		sep := n.Type == html.ElementNode && (boundary[n.DataAtom] || (labels && hasClass(n, classLabel)))
		if sep {
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if sep {
			b.WriteByte(' ')
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// Text is an element's normalized text (TextHash's input).
func Text(n *html.Node) string {
	return text(n, false)
}

// TextHash is D1's text hash: the SHA-256 hex of Text. The ONE function for the registry test, the
// API and the served-page rewrite.
func TextHash(n *html.Node) string {
	return Hash(Text(n))
}

func attr(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val, true
		}
	}
	return "", false
}

func hasClass(n *html.Node, class string) bool {
	v, ok := attr(n, "class")
	return ok && slices.Contains(strings.Fields(v), class)
}

// isRed is an element that is, or holds, a .pushback.
func isRed(n *html.Node) bool {
	if n.Type == html.ElementNode && hasClass(n, classRed) {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if isRed(c) {
			return true
		}
	}
	return false
}

// Element is one keyed element as a page carries it.
type Element struct {
	Key     string
	Hash    string
	Quote   string
	Section string
	Red     bool
	node    *html.Node
}

// Page is one parsed docs page: its name (the <title>), its keyed elements in document order (a key
// on several elements is listed once per element -- CheckPages refuses it), and its legends.
type Page struct {
	Name     string
	Elements []Element
	legends  []*html.Node
	doc      *html.Node
	// uncovered is every .pushback element that is not keyed, a legend, or inside one (I1).
	uncovered []string
}

// Element returns the first element carrying the key.
func (p Page) Element(key string) (Element, bool) {
	for _, e := range p.Elements {
		if e.Key == key {
			return e, true
		}
	}
	return Element{}, false
}

// ParsePage parses a docs page and reads its keyed elements (with their hash, quote, section -- the
// nearest preceding h2/h3 -- and whether they are red), its legends and its coverage.
func ParsePage(b []byte) (Page, error) {
	doc, err := html.Parse(bytes.NewReader(b))
	if err != nil {
		return Page{}, err
	}
	p := Page{doc: doc}
	section := ""
	var walk func(n *html.Node, covered bool)
	walk = func(n *html.Node, covered bool) {
		if n.Type == html.ElementNode {
			switch n.DataAtom {
			case atom.Title:
				if p.Name == "" {
					p.Name = text(n, false)
				}
			case atom.H2, atom.H3:
				section = text(n, false)
			}
			key, keyed := attr(n, AttrKey)
			_, legend := attr(n, AttrLegend)
			if keyed {
				p.Elements = append(p.Elements, Element{Key: key, Hash: TextHash(n), Quote: text(n, true), Section: section, Red: isRed(n), node: n})
			}
			if legend {
				p.legends = append(p.legends, n)
			}
			if hasClass(n, classRed) && !covered && !keyed && !legend {
				p.uncovered = append(p.uncovered, text(n, false))
			}
			covered = covered || keyed || legend
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, covered)
		}
	}
	walk(doc, false)
	return p, nil
}

// CheckPages is the page-side half of I1 and I2 over every docs page (slug → bytes): no page is
// named `callouts`; every registry key is on exactly one element of its own page and on no other
// page; every data-callout on a page is a registry key; every .pushback element is keyed, a legend,
// or inside one; and each entry's newest hash-bearing history hash is its element's text hash (a
// text edit with no history line fails, naming the key and the new hash). Every problem is
// reported, not just the first.
func CheckPages(r Registry, pages map[string][]byte) error {
	var errs []error
	if _, ok := pages[ReservedSlug]; ok {
		errs = append(errs, fmt.Errorf("a docs page is named %q (the Call-outs tab's address)", ReservedSlug))
	}
	parsed := map[string]Page{}
	slugs := make([]string, 0, len(pages))
	for s := range pages {
		slugs = append(slugs, s)
	}
	slices.Sort(slugs)
	for _, s := range slugs {
		p, err := ParsePage(pages[s])
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %v", s, err))
			continue
		}
		parsed[s] = p
		for _, u := range p.uncovered {
			errs = append(errs, fmt.Errorf("%s: a red (.pushback) element is not a keyed call-out, a legend, or inside one: %q", s, cut(u, 80)))
		}
		for _, el := range p.Elements {
			e, ok := r.Find(el.Key)
			if !ok {
				errs = append(errs, fmt.Errorf("%s: data-callout %q is not in callouts.json", s, el.Key))
				continue
			}
			if e.Page != s {
				errs = append(errs, fmt.Errorf("%s: data-callout %q belongs to page %q", s, el.Key, e.Page))
			}
		}
	}
	for _, e := range r.Entries {
		p, ok := parsed[e.Page]
		if !ok {
			errs = append(errs, fmt.Errorf("%s: page %q does not exist", e.Key, e.Page))
			continue
		}
		var els []Element
		for _, el := range p.Elements {
			if el.Key == e.Key {
				els = append(els, el)
			}
		}
		if len(els) != 1 {
			errs = append(errs, fmt.Errorf("%s: on %d elements of %s, want exactly one", e.Key, len(els), e.Page))
			continue
		}
		if id, _ := attr(els[0].node, "id"); id != IDPrefix+e.Key {
			errs = append(errs, fmt.Errorf("%s: the element's id is %q, want %q", e.Key, id, IDPrefix+e.Key))
		}
		if h := els[0].Hash; h != e.NewestHash() {
			errs = append(errs, fmt.Errorf("%s: text hash %s is not the newest history hash %s -- a text edit appends a history line carrying the new hash", e.Key, h, e.NewestHash()))
		}
	}
	return errors.Join(errs...)
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// Apply is D4: the served page with every published call-out applied. For each keyed element of
// the page whose call-out is published at the element's CURRENT text hash: `remove` drops it;
// `plain` drops the .pushback class from it and its descendants, drops any `.lead` label inside, and
// appends the approval line (a table row: inside its last cell). The page's legends are dropped
// when no registry call-out of the page is left unpublished. A page with nothing to apply is
// returned byte-identical (no parse when no call-out of the page has a publish event at all). A
// parse failure returns the original bytes with the error (the caller logs and serves them).
func (r Registry) Apply(slug string, page []byte, pubs map[string]map[string]Publication) ([]byte, error) {
	entries := r.OnPage(slug)
	some := false
	for _, e := range entries {
		if len(pubs[e.Key]) > 0 {
			some = true
			break
		}
	}
	if !some {
		return page, nil
	}
	p, err := ParsePage(page)
	if err != nil {
		return page, err
	}
	changed := false
	unpublished := 0
	for _, e := range entries {
		el, ok := p.Element(e.Key)
		if !ok {
			unpublished++
			continue
		}
		pub, ok := pubs[e.Key][el.Hash]
		if !ok {
			unpublished++
			continue
		}
		changed = true
		switch e.Effect {
		case EffectRemove:
			detach(el.node)
		case EffectPlain:
			plain(el.node, pub)
		}
	}
	if !changed {
		return page, nil
	}
	if unpublished == 0 {
		for _, l := range p.legends {
			detach(l)
		}
	}
	var buf bytes.Buffer
	if err := html.Render(&buf, p.doc); err != nil {
		return page, err
	}
	return buf.Bytes(), nil
}

func detach(n *html.Node) {
	if n.Parent != nil {
		n.Parent.RemoveChild(n)
	}
}

// plain is D4's `plain` effect on one element.
func plain(n *html.Node, pub Publication) {
	var labels []*html.Node
	var walk func(*html.Node)
	walk = func(c *html.Node) {
		if c.Type != html.ElementNode {
			return
		}
		if hasClass(c, classLabel) {
			labels = append(labels, c)
			return
		}
		dropClass(c, classRed)
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			walk(k)
		}
	}
	walk(n)
	for _, l := range labels {
		detach(l)
	}

	target := n
	if n.DataAtom == atom.Tr {
		for c := n.LastChild; c != nil; c = c.PrevSibling {
			if c.Type == html.ElementNode && (c.DataAtom == atom.Td || c.DataAtom == atom.Th) {
				target = c
				break
			}
		}
	}
	line := &html.Node{Type: html.TextNode, Data: ApprovalLine(pub)}
	// A block container gets its own paragraph; anything else a line break and the text.
	if target.DataAtom == atom.Div || target.DataAtom == atom.Section || target.DataAtom == atom.Blockquote {
		para := &html.Node{Type: html.ElementNode, Data: "p", DataAtom: atom.P}
		para.AppendChild(line)
		target.AppendChild(para)
		return
	}
	target.AppendChild(&html.Node{Type: html.ElementNode, Data: "br", DataAtom: atom.Br})
	target.AppendChild(line)
}

func dropClass(n *html.Node, class string) {
	for i, a := range n.Attr {
		if a.Key != "class" {
			continue
		}
		var keep []string
		for _, c := range strings.Fields(a.Val) {
			if c != class {
				keep = append(keep, c)
			}
		}
		if len(keep) == 0 {
			n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
		} else {
			n.Attr[i].Val = strings.Join(keep, " ")
		}
		return
	}
}
