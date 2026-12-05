// Fork (the documentation library; user 2026-11-29). Run: node --test src/docsLibrary.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import {
  ANALYSIS_HUB, ANALYSIS_PAGES, ANALYSIS_PREFIX, DOC_PAGES, EXTERNAL_DOCS, analysisGroups, analysisPage, docHref, docPage,
  isDocSlug,
} from './docsLibrary.mjs'; // eslint-disable-line import/extensions

const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');

test('the roster: the names the user gave, alphabetical (user 2026-12-01), the upstream manual last', () => {
  const labels = DOC_PAGES.map((d) => en[d.label]);
  assert.deepEqual(labels, [
    '_Analysis', 'AI-generated Journey Campaigns', 'AI-Inspect', 'Audience', 'Brand Affiliates', 'Journey Evidence Brief',
    'Matrices', 'Shop Link Attribution', 'SMS Admin', 'Sunset Policy',
  ]);
  assert.deepEqual(labels, [...labels].sort((a, b) => a.localeCompare(b, 'en', { sensitivity: 'base' })));
  assert.equal(en[EXTERNAL_DOCS.label], 'Listmonk docs');
  assert.equal(EXTERNAL_DOCS.href, 'https://listmonk.app/docs');
  assert.equal(en['docs.title'], 'Documentation');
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

// User 2026-12-01: each analysis is its own page, listed only in the _Analysis hub's table of contents.
test('every analysis page is linked from the _Analysis hub, and every hub link has its page', () => {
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
  const page = read('./views/DocPage.vue');
  assert.match(page, /v-if="d\.slug === analysisHub && inAnalysis" class="doc-toc-sub"/, 'open only in the analysis section');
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
  const toc = page.slice(page.indexOf('class="doc-toc"'), page.indexOf('</nav>'));
  assert.ok(toc.indexOf('v-for="d in docPages"') > 0);
  assert.ok(toc.indexOf('v-for="d in docPages"') < toc.indexOf('data-cy="docs-listmonk"'), 'the manual is last');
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
  const at = page.indexOf('v-for="d in docPages"');
  const item = page.slice(at, page.indexOf('</router-link>', at));
  assert.match(item, /<router-link :to="\{ name: 'doc', params: \{ slug: d\.slug \} \}"/);
  assert.doesNotMatch(item, /target="_blank"/);
  const manual = page.slice(page.indexOf('doc-toc-external'), page.indexOf('data-cy="docs-listmonk"'));
  assert.match(manual, /target="_blank"/);
  const router = read('./router/index.js');
  assert.match(router, /path: '\/documentation\/:slug',\s*name: 'doc',\s*meta: \{ title: 'docs\.title' \}/);
  // The navigation's item lands on the first roster page; the redirect has no name of its own.
  assert.match(router, /path: '\/documentation',\s*redirect: \{ name: 'doc', params: \{ slug: DOC_PAGES\[0\]\.slug \} \}/);
  assert.doesNotMatch(router, /path: '\/docs\//, '/admin/docs/:page is the server route for the bare page');
  // A <doc-link> elsewhere still opens the bare page in a new tab.
  assert.match(read('./components/DocLink.vue'), /target="_blank"/);
});
