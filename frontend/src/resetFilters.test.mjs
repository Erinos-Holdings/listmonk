// Fork (page model, 2026-12-02) -- the Reset filters rule (resetFilters.mjs).
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  FILTER_PREFS, PAGE_SAVERS, RESET_PANES, SESSION_STATES, changedFilters, resetFilterStorage,
} from './resetFilters.mjs'; // eslint-disable-line import/extensions

const here = dirname(fileURLToPath(import.meta.url));

const memStore = (init = {}) => {
  const m = new Map(Object.entries(init));
  return {
    get length() { return m.size; },
    key: (i) => [...m.keys()][i],
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => m.set(k, String(v)),
    removeItem: (k) => m.delete(k),
    keys: () => [...m.keys()],
  };
};
const prefsOf = (p) => ({
  get: (k) => (k in p ? p[k] : null),
  // eslint-disable-next-line no-param-reassign
  set: (k, v) => { if (v === undefined) { delete p[k]; } else { p[k] = v; } },
});

test('a fresh session has nothing to reset', () => {
  assert.deepEqual(changedFilters(prefsOf({}).get, memStore(), {}), []);
});

test('defaults written back after a toggle do not light the button', () => {
  const p = prefsOf({
    'brand.global': { kind: 'all' },
    'brand.launch': 'launched',
    'brand.lang': 'all',
    'brand.tag': '',
    'campaigns.mode': 'off',
    'campaigns.scopeKind': 'broadcasts',
    'templates.kind': 'footer',
    'lists.showSystem': false,
    'analytics.shopLinksView': 'counts',
    'analytics.shopLinksHideNone': 'false',
  });
  const s = memStore({
    'page.lists': JSON.stringify({
      query: '', orderBy: 'created_at', order: 'desc', page: 4, ctx: { brandKey: 'x' },
    }),
    'page.users': JSON.stringify({ query: '', orderBy: 'id', order: 'asc' }),
    'dashboard.overview': JSON.stringify({ mode: 'pct' }),
  });
  assert.deepEqual(changedFilters(p.get, s, {}), []);
});

test('global selections, page searches, sorts, modes and link scopes are each changes', () => {
  const p = prefsOf({ 'brand.lang': 'es', 'campaigns.scopeKind': 'all', 'campaigns.mode': 'groups' });
  const s = memStore({
    'page.subscribers': JSON.stringify({ search: 'amy', page: 1 }),
    'page.users': JSON.stringify({ query: '', orderBy: 'name', order: 'asc' }),
    'dashboard.overview': JSON.stringify({ mode: 'num' }),
    'brands.pane': 'usage', // a pane is not a filter
  });
  assert.deepEqual(
    changedFilters(p.get, s, { list_id: '3' }).sort(),
    ['brand.lang', 'campaigns.mode', 'campaigns.scopeKind', 'dashboard.overview', 'page.subscribers', 'page.users', 'route'].sort(),
  );
});

// Page model 2 (the user 2026-12-02): Reset also puts the Brands and Analytics tabs back to Matrix
// (RESET_PANES); the Dashboard pane and layout prefs are kept.
test('reset clears every filter and the Brands/Analytics tabs, and keeps layout prefs', () => {
  const raw = {
    'brand.lang': 'es', 'brand.tag': 'BFCM-2026', 'dashboard.pane': 'ses', 'settings.tab': 2,
  };
  const p = prefsOf(raw);
  const s = memStore({
    'page.campaigns': '{"query":"x"}', 'analytics.matrix': '{"kind":"all"}', 'brands.pane': 'usage', 'analytics.pane': 'campaign',
  });
  resetFilterStorage(p.set, s);
  assert.deepEqual(raw, { 'dashboard.pane': 'ses', 'settings.tab': 2 });
  assert.deepEqual(s.keys(), []);
  assert.deepEqual(RESET_PANES, ['brands.pane', 'analytics.pane']);
  assert.deepEqual(changedFilters(p.get, s, {}), []);
});

test('a throwing store never throws', () => {
  const bad = { get length() { throw new Error('x'); }, getItem() { throw new Error('x'); } };
  assert.deepEqual(changedFilters(() => { throw new Error('x'); }, bad, null), []);
  resetFilterStorage(() => { throw new Error('x'); }, bad);
});

// Drift guard: every sessionStorage writer's key and every pref read by a page filter is known
// here -- a new kept filter must be added to resetFilters.mjs (or to KEPT, if it is not a filter).
const KEPT_PREFS = new Set(['media.upload', 'previewScheme', 'dashboard.pane', 'dashboard.sesPane', 'dashboard.subsExpanded',
  'settings.privacyDomainTab', 'settings.tab', 'settings.apperanceTab', 'campaign.archiveMetaStr']);

test('every pref a page reads is a filter or explicitly kept', () => {
  const files = [];
  const walk = (d) => readdirSync(d, { withFileTypes: true }).forEach((e) => {
    const f = join(d, e.name);
    if (e.isDirectory()) { walk(f); } else if (/\.vue$/.test(e.name)) { files.push(f); }
  });
  walk(join(here, 'views'));
  walk(join(here, 'components'));
  const literal = /getPref\('([^']+)'\)/g;
  files.forEach((f) => {
    const src = readFileSync(f, 'utf8');
    [...src.matchAll(literal)].forEach(([, k]) => {
      assert.ok(k in FILTER_PREFS || KEPT_PREFS.has(k), `${f}: pref ${k} is neither a filter nor kept`);
    });
  });
});

test('every page-state name and session-state key is covered', () => {
  const vueSrc = readFileSync(join(here, 'views/Campaigns.vue'), 'utf8');
  assert.ok(vueSrc.includes('savePageState'));
  ['campaigns', 'subscribers', 'lists', 'media', 'bounces', 'users', 'analytics'].forEach((n) => assert.ok(n in PAGE_SAVERS, n));
  ['dashboard.matrix', 'analytics.matrix', 'dashboard.usage', 'dashboard.overview', 'dashboard.conversionsChart']
    .forEach((k) => assert.ok(k in SESSION_STATES, k));
});
