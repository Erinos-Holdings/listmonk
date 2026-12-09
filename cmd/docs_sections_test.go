package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWithDocSections(t *testing.T) {
	page := []byte("<html><body><div class=\"wrap\"><h2 id=\"a\">A</h2><p>x</p></div></body></html>")
	got := withDocSections(page)
	if !bytes.Contains(got, []byte(docSectionsKit+"</body>")) {
		t.Fatalf("kit not injected before </body>: %s", got)
	}
	if !bytes.HasPrefix(got, page[:bytes.Index(page, []byte("</body>"))]) {
		t.Fatalf("page content before </body> changed")
	}

	// No </body>: unchanged.
	if p := "<div>no body close</div>"; string(withDocSections([]byte(p))) != p {
		t.Fatalf("changed %q", p)
	}
}

// Every library page is written plainly for the kit: at least one <h2 id> at the top level of
// .wrap (the kit wraps .wrap's direct <h2> children only), and no hand-built sections or toggle.
func TestDocPagesCollapsible(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "frontend", "public", "docs", "*.html"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no doc pages: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if strings.Contains(s, `<details class="sec"`) || strings.Contains(s, `id="toggle-all"`) {
			t.Errorf("%s: hand-built sections -- the server adds them (docs_sections.go)", filepath.Base(f))
		}
		if !strings.Contains(s, `<div class="wrap">`) || !strings.Contains(s, "\n<h2 id=") {
			t.Errorf("%s: no top-level <h2 id> inside .wrap for the collapsible sections", filepath.Base(f))
		}
	}
}
