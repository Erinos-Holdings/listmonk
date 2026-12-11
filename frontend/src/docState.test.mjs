// Fork (the Documentation page's state) -- integrations listmonk/DOCS-PAGE-STATE-SPEC I1-I5 (I6, the DOM
// wiring, is the human gate G3). Run: node --test src/docState.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  DOCS_STATE, articleRestore, calloutsTop, entrySlug, isDocLocation, isSectionHash, topOf, withArticle, withCalloutsTop,
  withLast,
} from './docState.mjs'; // eslint-disable-line import/extensions
import {
  ANALYSIS_HUB, ANALYSIS_PAGES, guidePages, LAST_GUIDE_PREF,
} from './docsLibrary.mjs'; // eslint-disable-line import/extensions
import { CALLOUTS_SLUG, VIEW_PREF } from './docCallouts.mjs'; // eslint-disable-line import/extensions
import { PAGE_STATE_PREFIX, loadPageState, savePageState } from './pageState.mjs'; // eslint-disable-line import/extensions

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');
const first = guidePages()[0].slug;
const guide = guidePages()[3].slug;
const analysis = ANALYSIS_PAGES[0].slug;

const memStore = (init = {}) => {
  const m = { ...init };
  return {
    m,
    getItem: (k) => (Object.prototype.hasOwnProperty.call(m, k) ? m[k] : null),
    setItem: (k, v) => { m[k] = String(v); },
  };
};

test('D1: one sessionStorage key, page.docs, apart from docs.lastGuide and the Call-outs View pref', () => {
  assert.equal(PAGE_STATE_PREFIX + DOCS_STATE, 'page.docs');
  assert.notEqual(PAGE_STATE_PREFIX + DOCS_STATE, LAST_GUIDE_PREF);
  assert.notEqual(PAGE_STATE_PREFIX + DOCS_STATE, VIEW_PREF);
  const s = memStore();
  savePageState(s, DOCS_STATE, withLast(null, guide));
  assert.deepEqual(Object.keys(s.m), ['page.docs']);
  assert.equal(entrySlug(loadPageState(s, DOCS_STATE)), guide);
});

test('I1 entrySlug: a valid last location opens; anything else opens the first guide', () => {
  [guide, first, ANALYSIS_HUB, analysis, CALLOUTS_SLUG].forEach((slug) => {
    assert.ok(isDocLocation(slug), slug);
    assert.equal(entrySlug({ last: slug }), slug, slug);
  });
  // Stale, unknown or non-string last; bad shapes; nothing stored.
  ['nope', 'analysis-nope', '', 7, null, true, [guide], { slug: guide }].forEach((last) => {
    assert.equal(entrySlug({ last }), first, JSON.stringify(last));
  });
  [null, undefined, 'text', 7, [], [{ last: guide }], {}].forEach((stored) => {
    assert.equal(entrySlug(stored), first, JSON.stringify(stored));
  });
});

test('I2 articleRestore: a #id link wins -- nothing stored is applied', () => {
  const stored = { articles: { [guide]: { open: ['a', 'b'], top: 400 } } };
  assert.deepEqual(articleRestore(stored, guide, ['a', 'b'], ''), { open: ['a', 'b'], top: 400 });
  ['#a', '#some-section', '#x_1'].forEach((hash) => {
    assert.ok(isSectionHash(hash), hash);
    assert.equal(articleRestore(stored, guide, ['a', 'b'], hash), null, hash);
  });
  // A hash the frame never receives (DocPage's src drops it) is not a link: the stored state applies.
  ['', '#', '#bad id', undefined, null].forEach((hash) => {
    assert.equal(isSectionHash(hash), false, String(hash));
    assert.deepEqual(articleRestore(stored, guide, ['a', 'b'], hash), { open: ['a', 'b'], top: 400 }, String(hash));
  });
});

test('I3 articleRestore: open keeps only section ids of the page as loaded; top finite >= 0 else 0; bad shapes read as empty', () => {
  const ids = ['intro', 'steps', 'faq'];
  const r = articleRestore({ articles: { [guide]: { open: ['steps', 'gone', 7, null, 'intro', 'steps'], top: 120.5 } } }, guide, ids, '');
  assert.deepEqual(r, { open: ['steps', 'intro'], top: 120.5 }, 'a renamed or removed section drops out; once each');
  [-1, NaN, Infinity, -Infinity, '200', null, undefined, {}, [3]].forEach((top) => {
    assert.equal(articleRestore({ articles: { [guide]: { open: [], top } } }, guide, ids, '').top, 0, String(top));
    assert.equal(topOf(top), 0, String(top));
  });
  assert.equal(topOf(0), 0);
  assert.equal(topOf(99999), 99999, 'a value past the end is left to the browser to clamp');
  [{ open: 'intro' }, { open: { 0: 'intro' } }, {}].forEach((a) => {
    assert.deepEqual(articleRestore({ articles: { [guide]: a } }, guide, ids, ''), { open: [], top: 0 }, JSON.stringify(a));
  });
  assert.deepEqual(articleRestore({ articles: { [guide]: { open: ['intro'] } } }, guide, null, ''), { open: [], top: 0 }, 'no ids loaded');
  // Nothing stored for the slug, or a bad shape anywhere above it: nothing to apply.
  [null, undefined, 'x', [], {}, { articles: [] }, { articles: 'x' }, { articles: { [guide]: 'x' } },
    { articles: { [guide]: [1] } }, { articles: { [first]: { open: ['intro'] } } }].forEach((stored) => {
    assert.equal(articleRestore(stored, guide, ids, ''), null, JSON.stringify(stored));
  });
  assert.equal(articleRestore({ articles: {} }, 'toString', ids, ''), null, 'never an inherited property');
  assert.equal(articleRestore({ articles: { [guide]: { open: [] } } }, null, ids, ''), null);
});

test('I3 calloutsTop: the stored Call-outs position, validated, else 0', () => {
  assert.equal(calloutsTop({ callouts: { top: 640 } }), 640);
  [null, undefined, [], 'x', {}, { callouts: null }, { callouts: [5] }, { callouts: { top: -4 } },
    { callouts: { top: 'x' } }, { callouts: { top: NaN } }].forEach((stored) => {
    assert.equal(calloutsTop(stored), 0, JSON.stringify(stored));
  });
});

test('I4 withArticle / withLast / withCalloutsTop: new objects; nothing else is dropped', () => {
  const stored = {
    last: analysis,
    articles: { [first]: { open: ['a'], top: 10 }, [analysis]: { open: [], top: 5 } },
    callouts: { top: 30 },
  };
  const snap = JSON.parse(JSON.stringify(stored));

  const a = withArticle(stored, guide, { open: ['x', 7, 'y'], top: 250 });
  assert.notEqual(a, stored);
  assert.notEqual(a.articles, stored.articles);
  assert.deepEqual(a, { ...snap, articles: { ...snap.articles, [guide]: { open: ['x', 'y'], top: 250 } } });
  const again = withArticle(a, first, { open: [], top: -3 });
  assert.deepEqual(again.articles[first], { open: [], top: 0 }, 'recorded over its own entry, validated');
  assert.deepEqual(again.articles[guide], a.articles[guide]);
  assert.equal(again.last, analysis);
  assert.deepEqual(again.callouts, { top: 30 });
  assert.deepEqual(withArticle(stored, guide).articles[guide], { open: [], top: 0 });

  const l = withLast(stored, CALLOUTS_SLUG);
  assert.notEqual(l, stored);
  assert.deepEqual(l, { ...snap, last: CALLOUTS_SLUG });

  const c = withCalloutsTop(stored, 90);
  assert.notEqual(c, stored);
  assert.deepEqual(c, { ...snap, callouts: { top: 90 } });
  assert.deepEqual(withCalloutsTop(stored, Infinity).callouts, { top: 0 });

  assert.deepEqual(stored, snap, 'the input is never mutated');
  // From nothing (or a bad shape), each starts a fresh object.
  [null, undefined, 'x', [1]].forEach((s) => {
    assert.deepEqual(withLast(s, guide), { last: guide });
    assert.deepEqual(withCalloutsTop(s, 4), { callouts: { top: 4 } });
    assert.deepEqual(withArticle(s, guide, { open: ['a'], top: 1 }), { articles: { [guide]: { open: ['a'], top: 1 } } });
  });
  const replaced = withArticle({ articles: 'x', last: guide }, guide, { open: [], top: 0 });
  assert.deepEqual(replaced, { last: guide, articles: { [guide]: { open: [], top: 0 } } }, 'a bad articles value is replaced, last kept');
});

test('I5: DocPage.vue reaches page.docs only through pageState.mjs + docState.mjs; the sections kit holds no storage', () => {
  const page = read('./views/DocPage.vue');
  assert.match(page, /import \{ loadPageState, savePageState \} from '\.\.\/pageState\.mjs'/);
  assert.match(page, /from '\.\.\/docState\.mjs'/);
  assert.doesNotMatch(page, /sessionStorage|localStorage|setItem|getItem/);
  assert.match(page, /loadPageState\(sessionStore\(window\), DOCS_STATE\)/);
  assert.match(page, /savePageState\(sessionStore\(window\), DOCS_STATE, state\)/);
  assert.equal((page.match(/(?:load|save)PageState\(/g) || []).length, 2, 'one reader and one writer (loadDocs / saveDocs)');
  // I2's wiring (stage 4 R3): the frame's src and the restore decide "is this a link" by the same test.
  assert.match(page, /docHref\(this\.page\.slug\) \+ \(isSectionHash\(hash\) \? hash : ''\)/);
  assert.match(page, /articleRestore\(this\.loadDocs\(\), slug, sections\.map\(\(s\) => s\.id\), this\.\$route\.hash\)/);
  const kit = read('../../cmd/docs_sections.go');
  assert.doesNotMatch(kit, /Storage/, 'the kit stays the builder of the sections and the handler of a #id only');
  const router = read('./router/index.js');
  assert.doesNotMatch(router, /sessionStorage|localStorage|setItem|getItem/);
  assert.match(router, /entrySlug\(loadPageState\(sessionStore\(window\), DOCS_STATE\)\)/);
  // The module stays pure: no Vue, no DOM.
  const mod = read('./docState.mjs').replace(/\/\/.*$/gm, '');
  assert.doesNotMatch(mod, /from 'vue'|\bwindow\b|\bdocument\b|sessionStorage/);
});
