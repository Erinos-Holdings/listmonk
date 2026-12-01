// Fork (the documentation library; user 2026-11-29). Run: node --test src/docsLibrary.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import {
  DOC_PAGES, EXTERNAL_DOCS, docHref, docPage,
} from './docsLibrary.mjs'; // eslint-disable-line import/extensions

const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');

test('the roster: the names the user gave, alphabetical (user 2026-12-01), the upstream manual last', () => {
  const labels = DOC_PAGES.map((d) => en[d.label]);
  assert.deepEqual(labels, [
    'AI-generated Journey Campaigns', 'AI-Inspect', 'Audience', 'Brand Affiliates', 'Journey Evidence Brief',
    'Shop Link Attribution', 'SMS Admin', 'Sunset Policy',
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
  assert.deepEqual(files, DOC_PAGES.map((d) => d.slug).sort());
  assert.equal(docPage('sunset-policy').label, 'docs.sunsetPolicy');
  assert.equal(docPage('nope'), null);
});

test('the navigation group lists the roster then the manual, and never routes through the first-child click', () => {
  const nav = read('./components/Navigation.vue');
  const at = nav.indexOf('data-cy="docs"');
  assert.ok(at > 0);
  const group = nav.slice(nav.lastIndexOf('<b-menu-item', at), nav.indexOf('<!-- docs -->', at));
  assert.match(group, /v-if="!analyticsOnly"/, 'hidden from an analytics-only user');
  assert.match(group, /@update:active="\(state\) => \$emit\('toggleGroup', 'docs', state\)"/);
  assert.doesNotMatch(group, /toggleGroup\('docs'/, 'not the method that clicks the first child');
  assert.ok(group.indexOf('v-for="d in docPages"') < group.indexOf('data-cy="docs-listmonk"'), 'the manual is last');
});

test('doc links are placed sparingly: three pages, each a page on the roster', () => {
  // User 2026-11-30: the campaign page's skip rows lost their Sunset Policy link.
  assert.doesNotMatch(read('./views/Campaign.vue'), /<doc-link /);
  const uses = {
    './views/CampaignReview.vue': 'ai-inspect',
    './views/SmsAdmin.vue': 'sms-admin',
  };
  Object.entries(uses).forEach(([file, slug]) => {
    const m = read(file).match(/<doc-link slug="([a-z0-9-]+)"/g) || [];
    assert.deepEqual(m, [`<doc-link slug="${slug}"`], file);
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
test('the navigation opens a roster page in the app (route doc), the manual in a new tab', () => {
  const nav = read('./components/Navigation.vue');
  const at = nav.indexOf('v-for="d in docPages"');
  const item = nav.slice(at, nav.indexOf('/>', at));
  assert.match(item, /tag="router-link" :to="\{ name: 'doc', params: \{ slug: d\.slug \} \}"/);
  assert.doesNotMatch(item, /target="_blank"/);
  const manual = nav.slice(nav.indexOf('data-cy="docs-listmonk"') - 200, nav.indexOf('data-cy="docs-listmonk"'));
  assert.match(manual, /target="_blank"/);
  const router = read('./router/index.js');
  assert.match(router, /path: '\/documentation\/:slug',\s*name: 'doc',\s*meta: \{ title: 'docs\.title', group: 'docs' \}/);
  assert.doesNotMatch(router, /path: '\/docs\//, '/admin/docs/:page is the server route for the bare page');
  // A <doc-link> elsewhere still opens the bare page in a new tab.
  assert.match(read('./components/DocLink.vue'), /target="_blank"/);
});
