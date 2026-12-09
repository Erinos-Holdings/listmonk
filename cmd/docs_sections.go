package main

import "bytes"

// Fork (the user, 2026-12-09) -- THE documentation page layout: every page's sections collapse,
// all closed by default, with an "Expand all" / "Collapse all" button above the first one. The
// treatment first built by hand on claude-team-account.html, now served to every page from ONE
// place: AdminDoc injects docSectionsKit before </body>, so a page added to frontend/public/docs
// inherits it with no markup of its own. A page is written plainly (each section an <h2 id> that
// is a direct child of .wrap); the kit wraps each <h2> and what follows it, up to the next, in a
// <details class="sec">; a page never builds its own (TestDocPagesCollapsible). Ask the docs reads the files themselves (docPages) and the Claude connector
// strips <script>/<style> (html-text.ts), so neither sees the kit.
const docSectionsKit = `<style>
.secbar{display:flex;justify-content:flex-end;margin-top:24px}
.secbar button{font:inherit;font-size:.88rem;color:var(--accent);background:none;border:1px solid var(--line);padding:4px 12px;cursor:pointer}
details.sec{border-bottom:1px solid var(--line)}
details.sec.sec-first{border-top:1px solid var(--line)}
details.sec>summary{cursor:pointer;display:list-item;font-size:.8rem;padding:14px 0}
details.sec>summary::marker{color:var(--ink-3)}
details.sec>summary h2{display:inline;margin:0 0 0 4px}
details.sec>summary:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
details.sec>.secbody{padding-bottom:20px}
</style>
<script>
(function () {
  var wrap = document.querySelector('.wrap');
  if (!wrap) return;
  var heads = Array.prototype.filter.call(wrap.children, function (el) { return el.tagName === 'H2'; });
  if (!heads.length) return;
  var all = heads.map(function (h2, i) {
    var d = document.createElement('details');
    d.className = 'sec' + (i === 0 ? ' sec-first' : '');
    var s = document.createElement('summary');
    var body = document.createElement('div');
    body.className = 'secbody';
    wrap.insertBefore(d, h2);
    for (var n = h2.nextSibling; n && n !== heads[i + 1];) {
      var next = n.nextSibling;
      body.appendChild(n);
      n = next;
    }
    s.appendChild(h2);
    d.appendChild(s);
    d.appendChild(body);
    return d;
  });
  var bar = document.createElement('div');
  bar.className = 'secbar';
  var btn = document.createElement('button');
  btn.type = 'button';
  btn.id = 'toggle-all';
  bar.appendChild(btn);
  wrap.insertBefore(bar, all[0]);
  function sync() { btn.textContent = all.every(function (d) { return d.open; }) ? 'Collapse all' : 'Expand all'; }
  btn.addEventListener('click', function () {
    var open = btn.textContent === 'Expand all';
    all.forEach(function (d) { d.open = open; });
    sync();
  });
  all.forEach(function (d) { d.addEventListener('toggle', sync); });
  // A link to an id inside a closed section (a deep link, a call-out link, a heading) opens it.
  function reveal() {
    var id = decodeURIComponent(location.hash.slice(1));
    var t = id && document.getElementById(id);
    var d = t && t.closest('details.sec');
    if (d) { d.open = true; t.scrollIntoView(); }
  }
  window.addEventListener('hashchange', reveal);
  reveal();
  sync();
})();
</script>
`

var docBodyClose = []byte("</body>")

// withDocSections returns the page with docSectionsKit before its last </body>; a page with no
// </body> is returned unchanged.
func withDocSections(b []byte) []byte {
	i := bytes.LastIndex(b, docBodyClose)
	if i < 0 {
		return b
	}
	out := make([]byte, 0, len(b)+len(docSectionsKit))
	out = append(out, b[:i]...)
	out = append(out, docSectionsKit...)
	return append(out, b[i:]...)
}
