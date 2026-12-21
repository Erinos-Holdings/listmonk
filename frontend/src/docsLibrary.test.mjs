// Fork (the documentation library; user 2026-11-29). Run: node --test src/docsLibrary.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import {
  ANALYSIS_HUB, ANALYSIS_PAGES, ANALYSIS_PREFIX, DOC_PAGES, DOC_TYPE_SCALE, EXTERNAL_DOCS, analysisGroups, analysisPage, docHref,
  docPage, docTab, guidePages, guidePagesFor, guideTarget, isDocSlug, LAST_GUIDE_PREF,
} from './docsLibrary.mjs'; // eslint-disable-line import/extensions

const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');

// The contents column's two lists in DocPage.vue (integrations DOCS-TABS-SPEC D3).
const tocOf = (page) => page.slice(page.indexOf('class="doc-toc"'), page.indexOf('</nav>'));
const guidesListOf = (toc) => toc.slice(toc.indexOf('<ul v-if="tab === \'guides\'">'), toc.indexOf('<ul v-else>'));
const analysisListOf = (toc) => toc.slice(toc.indexOf('<ul v-else>'));

// integrations DOCS-TABS-SPEC I2 (replaces DOCS-ASK-SPEC I12's "hub first" column order): Guides lists
// the roster minus the hub, alphabetical by English label, then the upstream manual; Analysis lists
// the hub then analysisGroups(); DOC_PAGES still holds the hub (one roster).
test('the tabs\' lists: Guides is the roster minus the hub, A-Z; Analysis is the hub then its analyses; one roster', () => {
  const labels = guidePages().map((d) => en[d.label]);
  assert.deepEqual(labels, [
    'AI-generated Journey Campaigns', 'AI-Inspect', 'Audience', 'Bounces, Suppression and Re-sends',
    'Brand Access and Roles', 'Brand Affiliates',
    'Building an Email', 'Campaign Mode', 'Curated Campaign Manager vs. Klaviyo',
    'Deliverability and Brand Health',
    'How do I connect my Claude Team account?', 'How Journeys and Automations Run', 'Journey Evidence Brief',
    'Language Clone', 'Matrices', 'Reading Campaign Analytics', 'Sending a Campaign', 'Shop Link Attribution',
    'Signing In and Account Security', 'SMS Admin', 'Sunset Policy', 'Translation Standard',
    'Unsubscribes and Manage Preferences',
    'UTM Tracking', 'Views, Opens and Engagement',
    "Why Didn't They Get It?",
  ]);
  assert.deepEqual(labels, [...labels].sort((a, b) => a.localeCompare(b, 'en', { sensitivity: 'base' })));
  labels.forEach((l) => assert.ok(!l.startsWith('_'), `${l}: no label sorts by a prefix`));
  assert.ok(guidePages().every((d) => d.slug !== ANALYSIS_HUB), 'the hub is not a guide');
  // One roster: DOC_PAGES is the guides plus the hub, nothing else.
  assert.ok(DOC_PAGES.some((d) => d.slug === ANALYSIS_HUB), 'DOC_PAGES still holds the hub');
  assert.deepEqual(DOC_PAGES.filter((d) => d.slug !== ANALYSIS_HUB), guidePages());
  assert.equal(en[EXTERNAL_DOCS.label], 'Listmonk docs');
  assert.equal(EXTERNAL_DOCS.href, 'https://listmonk.app/docs');
  assert.equal(en['docs.title'], 'Documentation');
  assert.equal(en['docs.guides'], 'Guides');
  assert.equal(en['docs.analysis'], 'Analysis');

  const toc = tocOf(read('./views/DocPage.vue'));
  const guides = guidesListOf(toc);
  const analysis = analysisListOf(toc);
  assert.match(guides, /v-for="d in guidePages"/, 'Guides lists guidePages()');
  assert.ok(guides.indexOf('v-for="d in guidePages"') < guides.indexOf('data-cy="docs-listmonk"'), 'the manual is last on Guides');
  assert.doesNotMatch(analysis, /docs-listmonk|externalDocs|doc-toc-rule/, 'no manual and no divider on Analysis');
  assert.ok(analysis.indexOf('params: { slug: analysisHub }') > 0, 'Analysis starts with the hub');
  assert.ok(analysis.indexOf('params: { slug: analysisHub }') < analysis.indexOf('v-for="g in analysisGroups"'), 'then its analyses');
});

// User 2026-12-10: a page marked `only` is listed for that username alone, hard-coded (no permission);
// the server holds the same pair and refuses the page to everyone else.
test('an `only` page is listed for its username alone, and the server names the same pair', () => {
  const only = DOC_PAGES.filter((d) => d.only);
  assert.deepEqual(only.map((d) => [d.slug, d.only]), [['klaviyo-comparison', 'rjackson']]);
  assert.ok(guidePagesFor('rjackson').some((d) => d.slug === 'klaviyo-comparison'));
  [undefined, '', 'someone'].forEach((u) => {
    assert.deepEqual(guidePagesFor(u), guidePages().filter((d) => !d.only), String(u));
  });
  const go = read('../../cmd/docs_private.go');
  only.forEach((d) => assert.ok(go.includes(`"${d.slug}": "${d.only}",`), d.slug));
  assert.match(read('./views/DocPage.vue'), /return guidePagesFor\(\(this\.\$store\.state\.profile \|\| \{\}\)\.username\);/);
});

// integrations DOCS-TABS-SPEC I1: every roster page and every analysis maps to exactly one tab.
test('docTab: the hub and every analysis are on Analysis, every other roster page on Guides, an unknown slug nowhere', () => {
  assert.equal(docTab(ANALYSIS_HUB), 'analysis');
  ANALYSIS_PAGES.forEach((a) => assert.equal(docTab(a.slug), 'analysis', a.slug));
  DOC_PAGES.filter((d) => d.slug !== ANALYSIS_HUB).forEach((d) => assert.equal(docTab(d.slug), 'guides', d.slug));
  guidePages().forEach((d) => assert.equal(docTab(d.slug), 'guides', d.slug));
  ['nope', '', undefined, null, 'analysis-nope', `${ANALYSIS_PREFIX}`].forEach((s) => assert.equal(docTab(s), null, String(s)));
  // Every page the library can show at its own address has a tab.
  [...DOC_PAGES.map((d) => d.slug), ...ANALYSIS_PAGES.map((a) => a.slug)].forEach((s) => {
    assert.ok(isDocSlug(s) && ['guides', 'analysis'].includes(docTab(s)), s);
  });
});

// integrations DOCS-TABS-SPEC I3, as amended by DOCS-PAGE-STATE-SPEC D3/I1: the first guide is the
// Guides tab's default target and the /documentation fallback; the redirect returns to the session's
// last Documentation location (page.docs, docState.mjs::entrySlug -- which falls back to guidePages()[0]).
test('the first guide is the Guides tab\'s target; /documentation returns to the last location, else the first guide', () => {
  assert.equal(docTab(guidePages()[0].slug), 'guides');
  const router = read('./router/index.js');
  assert.match(router, /path: '\/documentation',\s*redirect: \(\) => \(\{ name: 'doc', params: \{ slug: entrySlug\(loadPageState\(sessionStore\(window\), DOCS_STATE\)\) \} \}\)/);
  assert.match(router, /import \{ DOCS_STATE, entrySlug \} from '\.\.\/docState\.mjs'/);
  assert.match(router, /import \{ loadPageState, sessionStore \} from '\.\.\/pageState\.mjs'/);
  // The stored last guide (docs.lastGuide) steers the Guides tab click only, never the redirect.
  assert.doesNotMatch(router, /lastGuide|LAST_GUIDE_PREF|guideTarget/);
  assert.equal(guideTarget(null), guidePages()[0].slug);
});

// integrations DOCS-TABS-SPEC I7: the Guides tab's target is the stored slug only when it is a guide,
// else the first guide.
test('guideTarget: a stored guide opens itself; the hub, an analysis, an unknown value or nothing opens the first guide', () => {
  assert.equal(LAST_GUIDE_PREF, 'docs.lastGuide');
  guidePages().forEach((d) => assert.equal(guideTarget(d.slug), d.slug, d.slug));
  const first = guidePages()[0].slug;
  [ANALYSIS_HUB, ...ANALYSIS_PAGES.map((a) => a.slug), 'nope', '', null, undefined]
    .forEach((s) => assert.equal(guideTarget(s), first, String(s)));
  const page = read('./views/DocPage.vue');
  const click = /const slug = t === 'analysis' \? ANALYSIS_HUB : guideTarget\(readPane\(sessionStore\(window\), LAST_GUIDE_PREF\)\);/;
  assert.match(page, click, 'Guides opens the stored guide through guideTarget, Analysis the hub');
  const store = /else if \(docTab\(p\.slug\) === 'guides'\) \{[^}]*writePane\(sessionStore\(window\), LAST_GUIDE_PREF, p\.slug\);/;
  assert.match(page, store, 'each guide shown is stored');
});

// integrations DOCS-TABS-SPEC D1/D2 (I4 is the G3 headless pass; these pin the wiring a reviewer reads):
// the shared header with the two tabs, the tab from the address, and the tab itself is never stored.
test('the library page uses the shared page header; the tab comes from the address only', () => {
  const page = read('./views/DocPage.vue');
  assert.match(page, /<page-head :title="\$t\('docs\.title'\)" :value="tab" :tabs="tabs" data-cy="docs-head" @input="selectTab" \/>/);
  assert.match(page, /value: 'guides', label: this\.\$t\('docs\.guides'\), icon: 'book-open-outline', cy: 'docs-tab-guides'/);
  assert.match(page, /value: 'analysis', label: this\.\$t\('docs\.analysis'\), icon: 'chart-line', cy: 'docs-tab-analysis'/);
  assert.match(page, /return this\.page \? docTab\(this\.page\.slug\) : null;/);
  assert.doesNotMatch(page, /sessionStorage|localStorage|setItem|getItem/, 'storage only through the paneState helpers');
  const keys = [...page.matchAll(/(?:readPane|writePane)\(sessionStore\(window\), ([A-Za-z_]+)/g)].map((m) => m[1]);
  assert.ok(keys.length >= 2);
  // DOC-CALLOUTS-SPEC D8/D11: the Call-outs View choice (docs.calloutsView) is the other stored value --
  // owned here since its contents column greys by it; never the tab.
  // DOCS-PAGE-STATE-SPEC D1: the page's location state (page.docs) goes through pageState.mjs, never
  // readPane/writePane (docState.test.mjs pins it).
  assert.deepEqual([...new Set(keys)].sort(), ['LAST_GUIDE_PREF', 'VIEW_PREF'], 'docs.lastGuide and docs.calloutsView are the only pane prefs');
  assert.doesNotMatch(tocOf(page), /doc-toc-title/, 'the contents column has no title of its own');
  assert.match(page, /<p class="doc-toc-title">\{\{ \$t\('docs\.askTitle'\) \}\}<\/p>/, 'the Ask column keeps its title');
});

test('every roster page exists, every page file is on the roster, and the slug fits the route', () => {
  const dir = new URL('../public/docs/', import.meta.url);
  DOC_PAGES.forEach((d) => {
    assert.match(d.slug, /^[a-z0-9-]+$/, 'cmd/handlers.go reDocPage');
    assert.ok(existsSync(new URL(`${d.slug}.html`, dir)), `${d.slug}.html`);
    assert.equal(docHref(d.slug), `/admin/docs/${d.slug}`);
  });
  const files = readdirSync(dir).filter((f) => f.endsWith('.html')).map((f) => f.replace(/\.html$/, '')).sort();
  assert.deepEqual(files.filter((f) => !f.startsWith(ANALYSIS_PREFIX)), DOC_PAGES.map((d) => d.slug).sort());
  assert.ok(DOC_PAGES.every((d) => !d.slug.startsWith(ANALYSIS_PREFIX)), 'an analysis is listed in the hub, not the navigation');
  assert.equal(docPage('sunset-policy').label, 'docs.sunsetPolicy');
  assert.equal(docPage('nope'), null);
});

// User 2026-12-01: each analysis is its own page, listed only in the Analysis hub's table of contents.
test('every analysis page is linked from the Analysis hub, and every hub link has its page', () => {
  const dir = new URL('../public/docs/', import.meta.url);
  const files = readdirSync(dir).filter((f) => f.startsWith(ANALYSIS_PREFIX) && f.endsWith('.html'))
    .map((f) => f.replace(/\.html$/, '')).sort();
  const hub = read('../public/docs/analysis.html');
  const linked = [...hub.matchAll(/href="\/admin\/docs\/(analysis-[a-z0-9-]+)"/g)].map((m) => m[1]);
  assert.ok(files.length > 0);
  assert.deepEqual([...new Set(linked)].sort(), files);
  // User 2026-12-04: the contents column lists the same analyses, in the hub's order, by brand.
  assert.deepEqual(ANALYSIS_PAGES.map((p) => p.slug), [...new Set(linked)], 'ANALYSIS_PAGES matches the hub, in its order');
  ANALYSIS_PAGES.forEach((p) => {
    assert.ok(p.brand && p.title, p.slug);
    assert.ok(isDocSlug(p.slug) && analysisPage(p.slug) === p && docPage(p.slug) === null);
    assert.match(hub, new RegExp(`<h3>${p.brand}</h3>`), `${p.brand} is a brand heading on the hub`);
  });
  assert.equal(docPage(ANALYSIS_HUB).label, 'docs.analysis');
  assert.equal(isDocSlug('nope'), false);
  assert.deepEqual(analysisGroups().map((g) => [g.brand, g.pages.length]), [['JoyBelle', 1]]);
  // DOCS-TABS-SPEC D3: on the Analysis tab the analyses are always expanded (the tab is the section).
  const page = read('./views/DocPage.vue');
  assert.match(analysisListOf(tocOf(page)), /<ul class="doc-toc-sub" data-cy="doc-toc-analyses">/, 'always expanded');
  assert.doesNotMatch(page, /inAnalysis/);
  files.forEach((f) => {
    assert.match(f, /^[a-z0-9-]+$/, 'cmd/handlers.go reDocPage');
    assert.match(read(`../public/docs/${f}.html`), /href="\/admin\/docs\/analysis"/, `${f} links back to the hub`);
  });
});

// User 2026-12-04: the pages are no longer listed in the left navigation (names wrap, the list
// grows) -- one Documentation item opens the library, whose contents column lists them.
test('the navigation carries one Documentation item; the library page lists the roster then the manual', () => {
  const nav = read('./components/Navigation.vue');
  const at = nav.indexOf('data-cy="docs"');
  assert.ok(at > 0);
  const item = nav.slice(nav.lastIndexOf('<b-menu-item', at), nav.indexOf('<!-- docs -->', at));
  assert.match(item, /v-if="!analyticsOnly"/, 'hidden from an analytics-only user');
  assert.match(item, /to="\/documentation" tag="router-link" :active="!!activeItem\.doc"/);
  assert.match(item, /\/>$/, 'a single item, no children');
  assert.doesNotMatch(nav, /docPages|docsLibrary|docs-listmonk/, 'no page is listed in the navigation');
  const page = read('./views/DocPage.vue');
  const toc = tocOf(page);
  assert.ok(toc.indexOf('v-for="d in guidePages"') > 0);
  assert.ok(toc.indexOf('v-for="d in guidePages"') < toc.indexOf('data-cy="docs-listmonk"'), 'the manual is last');
  assert.match(toc, /'is-current': page && page\.slug === d\.slug/, 'the selected page is marked');
});

test('doc links are placed sparingly, each a page on the roster', () => {
  // User 2026-11-30: the campaign page's skip rows lost their Sunset Policy link.
  assert.doesNotMatch(read('./views/Campaign.vue'), /<doc-link /);
  // Page model 2 (the user 2026-12-02): the matrices' notes moved to the Matrices page, linked from
  // both matrix panes' page headers.
  const uses = {
    './views/CampaignReview.vue': 'ai-inspect',
    './views/SmsAdmin.vue': 'sms-admin',
    './views/CampaignAnalytics.vue': 'matrices',
    './views/Brands.vue': 'matrices',
  };
  Object.entries(uses).forEach(([file, slug]) => {
    const m = read(file).match(/<doc-link (?:v-if="[^"]*" )?slug="([a-z0-9-]+)"/g) || [];
    assert.deepEqual(m.map((x) => x.replace(/v-if="[^"]*" /, '')), [`<doc-link slug="${slug}"`], file);
    assert.ok(docPage(slug));
  });
  // The Usage guide keeps its three links and adds the Sunset Policy.
  const usage = read('./components/BrandUsage.vue');
  ['lifecycle-sources', 'ai-journey-campaigns', 'shop-link-attribution', 'sunset-policy']
    .forEach((s) => assert.match(usage, new RegExp(`href="/admin/docs/${s}"`)));
  assert.equal(en['dashboard.usage.guideSources'], 'Journey Evidence Brief');
  assert.match(read('./main.js'), /Vue\.component\('DocLink', DocLink\)/);
});

// User 2026-11-30: a roster page opened from the left navigation shows inside the app.
test('the contents column opens a roster page in the app (route doc), the manual in a new tab', () => {
  const page = read('./views/DocPage.vue');
  const at = page.indexOf('v-for="d in guidePages"');
  const item = page.slice(at, page.indexOf('</router-link>', at));
  assert.match(item, /<router-link :to="\{ name: 'doc', params: \{ slug: d\.slug \} \}"/);
  assert.doesNotMatch(item, /target="_blank"/);
  const manual = page.slice(page.indexOf('doc-toc-external'), page.indexOf('data-cy="docs-listmonk"'));
  assert.match(manual, /target="_blank"/);
  const router = read('./router/index.js');
  assert.match(router, /path: '\/documentation\/:slug',\s*name: 'doc',\s*meta: \{ title: 'docs\.title' \}/);
  // The navigation's item returns to the last location, else the first guide (DOCS-PAGE-STATE-SPEC D3);
  // the redirect has no name of its own.
  assert.match(router, /path: '\/documentation',\s*redirect: \(\) => \(\{ name: 'doc', params: \{ slug: entrySlug\(/);
  assert.doesNotMatch(router, /path: '\/docs\//, '/admin/docs/:page is the server route for the bare page');
  // A <doc-link> elsewhere still opens the bare page in a new tab.
  assert.match(read('./components/DocLink.vue'), /target="_blank"/);
});

// integrations DOCS-TABS-SPEC D3 (supersedes DOCS-ASK-SPEC §3.6's Analysis divider -- the tabs separate
// them): one divider, on Guides, above the manual -- one class (.doc-toc-rule), its own list item, so
// the entries' link rules (the current-page marker) are untouched.
test('one divider, on Guides above the manual; no Analysis divider; no copy of its border', () => {
  const page = read('./views/DocPage.vue');
  const toc = tocOf(page);
  const rules = [...toc.matchAll(/<li [^>]*class="doc-toc-rule"[^>]*\/>/g)].map((m) => m[0]);
  assert.equal(rules.length, 1);
  const guides = guidesListOf(toc);
  assert.ok(guides.indexOf(rules[0]) > guides.indexOf('v-for="d in guidePages"'), 'below the guides');
  assert.ok(guides.indexOf(rules[0]) < guides.indexOf('class="doc-toc-external"'), 'above the manual');
  assert.doesNotMatch(page, /doc-toc-analysis-rule/);
  const scss = read('./assets/style.scss');
  const block = scss.slice(scss.indexOf('.doc-toc {'), scss.indexOf('.doc-ask {'));
  assert.equal((block.match(/border-top: 1px solid var\(--doc-line\)/g) || []).length, 1, 'the divider is declared once');
  assert.match(block, /\.doc-toc-rule \{\s*margin: [^;]+;\s*border-top: 1px solid var\(--doc-line\);/);
  assert.match(page, /'is-current': page && page\.slug === d\.slug/, 'the current-page marker stays');
});

// integrations DOCS-ASK-SPEC I8 (§3.5): every documentation page's sizes agree with DOC_TYPE_SCALE;
// headings in the body sans; nothing larger than h1 and every other heading-like size at most 18px;
// the article at the left; every h2 has an id, unique within its page.
const STAT_SELECTORS = ['.stat', '.ask .tile .big', '.verdict .big', '.num']; // big figures: at most h1
const pxOf = (v) => {
  const m = String(v).trim().match(/^([\d.]+)(px|rem)$/);
  if (!m) return null;
  return m[2] === 'rem' ? Number(m[1]) * 16 : Number(m[1]);
};

test('I8: every page agrees with DOC_TYPE_SCALE, and every h2 has a unique id', () => {
  const dir = new URL('../public/docs/', import.meta.url);
  const files = readdirSync(dir).filter((f) => f.endsWith('.html'));
  assert.ok(files.length >= 10);
  const h1Px = pxOf(DOC_TYPE_SCALE.h1);
  files.forEach((f) => {
    const html = read(`../public/docs/${f}`);
    const style = (html.match(/<style>([\s\S]*?)<\/style>/) || [])[1] || '';
    const rules = [...style.matchAll(/([^{}]+)\{([^{}]*)\}/g)].map((m) => ({ sel: m[1].trim(), decl: m[2] }));
    const decl = (sel) => (rules.find((r) => r.sel === sel) || { decl: '' }).decl;
    const size = (sel) => (decl(sel).match(/font-size:\s*([^;]+)/) || [])[1];
    assert.equal(size('body'), DOC_TYPE_SCALE.body, `${f} body`);
    assert.match(decl('body'), new RegExp(`line-height:${DOC_TYPE_SCALE.bodyLineHeight.replace('.', '\\.')}`), `${f} body line-height`);
    assert.equal(size('h1'), DOC_TYPE_SCALE.h1, `${f} h1`);
    assert.equal(size('h2'), DOC_TYPE_SCALE.h2, `${f} h2`);
    assert.equal(size('h3'), DOC_TYPE_SCALE.h3, `${f} h3`);
    assert.match(decl('h3'), new RegExp(`font-weight:${DOC_TYPE_SCALE.h3Weight}`), `${f} h3 weight`);
    assert.equal(size('.lede'), DOC_TYPE_SCALE.lede, `${f} .lede`);
    const headings = rules.find((r) => /^h1,h2,h3/.test(r.sel));
    assert.ok(headings && /font-family:var\(--body\)/.test(headings.decl), `${f}: headings in the body sans`);
    assert.match(decl('.wrap'), /max-width:980px;margin:0(?:;|$)/, `${f}: the article sits at the left`);
    // Every other size: no clamp/vw; at most 18px for heading-like rules, at most h1 for the big figures.
    rules.forEach((r) => {
      [...r.decl.matchAll(/font-size:\s*([^;]+)/g)].forEach((m) => {
        assert.doesNotMatch(m[1], /clamp|vw|vh/, `${f} ${r.sel}: a fluid size`);
        const px = pxOf(m[1]);
        if (px === null || r.sel === 'h1') return;
        const max = STAT_SELECTORS.includes(r.sel) ? h1Px : DOC_TYPE_SCALE.maxHeadingLikePx;
        assert.ok(px <= max, `${f} ${r.sel}: ${m[1]} is over ${max}px`);
      });
    });
    const h2s = [...html.matchAll(/<h2\b([^>]*)>/g)].map((m) => (m[1].match(/\bid="([^"]+)"/) || [])[1]);
    assert.ok(h2s.length > 0, f);
    h2s.forEach((id) => assert.ok(id, `${f}: an h2 without an id`));
    assert.equal(new Set(h2s).size, h2s.length, `${f}: h2 ids are unique`);
    h2s.forEach((id) => assert.match(id, /^[a-z0-9][a-z0-9-]*$/, `${f}: ${id}`));
  });
});

// DOCS-ASK-SPEC §3.4: the page has three columns; the frame takes the route's hash (deep links).
test('the page: contents | frame | ask column; the frame carries the route hash', () => {
  const page = read('./views/DocPage.vue');
  const t = page.slice(0, page.indexOf('</template>\n\n<script>'));
  assert.ok(t.indexOf('class="doc-toc"') < t.indexOf('class="doc-frame"'));
  assert.ok(t.indexOf('class="doc-frame"') < t.indexOf('class="doc-ask"'));
  assert.match(page, /docHref\(this\.page\.slug\) \+ \(/, 'src = docHref(slug) + hash');
  const scss = read('./assets/style.scss');
  // The user 2026-12-06: the Ask column is half the article's width (flex 1 against the frame's 2),
  // and its question box reads at the answer's size (one variable for both);
  // the article's paper starts at the column top (no offset) and DocPage aligns its eyebrow with the
  // side columns' titles; the side columns' text shares one offset (level with the nav's "Dashboards"
  // item); the contents use the nav's text size and size to the longest entry with equal side padding.
  assert.match(scss, /\.doc-ask \{\s*--doc-fade: [^;]+;\s*display: flex;\s*flex: 1 1 0;/);
  assert.match(scss, /\.doc-frame-wrap \{[^}]*flex: 2 1 0;[^}]*background: var\(--doc-bg\);/);
  assert.match(scss, /\.doc-ask-text \{\s*font-size: \$doc-answer-font;/);
  assert.match(scss, /#app \.doc-ask \.doc-ask-prompt \.textarea \{\s*font-size: \$doc-answer-font;/);
  assert.match(page, /alignHeader\(doc\)/);
  assert.match(scss, /\.doc-toc \{[^}]*width: max-content;/);
  assert.match(scss, /\.doc-toc \{[^]*?\n {2}a \{[^}]*padding: 0\.5rem 1\.5rem 0\.5rem calc\(1\.5rem - 3px\);/);
  assert.match(page, /:data-label="\$t\(d\.label\)"/);
  assert.doesNotMatch(scss, /\.doc-frame-wrap \{[^}]*margin-top/);
  assert.match(scss, /\$doc-column-top: 1\.5rem \+ 0\.4 \* \$control-font;/);
  assert.match(scss, /\.doc-toc \{[^}]*padding: \$doc-column-top 0 2rem;\s*font-size: \$control-font;/);
  assert.match(scss, /\.b-sidebar \{[^]*?\.menu \{\s*font-size: \$control-font;/);
  assert.match(scss, /\.doc-ask-prompt \{\s*flex: 0 0 auto;\s*padding: \$doc-column-top /);
  assert.doesNotMatch(scss, /22rem/);
  assert.match(scss, /@media screen and \(max-width: 1279px\) \{\s*\.doc-ask \{\s*display: none;/);
  assert.match(read('./api/index.js'), /'\/api\/docs\/ask',\s*\{ question, lang \},\s*\{ camelCase: false, disableToast: true, timeout: 30000 \}/);
});
