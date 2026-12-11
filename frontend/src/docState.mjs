// Fork (the Documentation page's state, integrations listmonk/DOCS-PAGE-STATE-SPEC D1-D8). The pure
// rules for where the Documentation page was this browser session: the last location (the
// /documentation entry, D3), each framed article's open sections and scroll position (D4), and the
// Call-outs pane's scroll position (D5). One sessionStorage key, `page.docs`, read and written only
// through pageState.mjs (D1); views/DocPage.vue and router/index.js only call these. No Vue, no DOM;
// tested by docState.test.mjs. The sections kit (cmd/docs_sections.go) is untouched: it builds the
// sections and handles a #id (D2, D6).
//
// Stored shape: { last: <slug>, articles: { <slug>: { open: [<id>...], top: <n> } }, callouts: { top: <n> } }.
import { guidePages, isDocSlug } from './docsLibrary.mjs'; // eslint-disable-line import/extensions
import { CALLOUTS_SLUG } from './docCallouts.mjs'; // eslint-disable-line import/extensions

// D1 -- the page-state name: sessionStorage key `page.docs` (pageState.mjs's PAGE_STATE_PREFIX).
export const DOCS_STATE = 'docs';

const isObject = (v) => v !== null && typeof v === 'object' && !Array.isArray(v);
const own = (o, k) => Object.prototype.hasOwnProperty.call(o, k);

// D7 -- the stored object, or {} for anything that is not an object.
const docsOf = (stored) => (isObject(stored) ? stored : {});
const articlesOf = (stored) => {
  const a = docsOf(stored).articles;
  return isObject(a) ? a : {};
};

// D7 -- a restored scroll position: a finite number >= 0, else 0 (the browser clamps one past the end).
export const topOf = (v) => (typeof v === 'number' && Number.isFinite(v) && v >= 0 ? v : 0);

// D3/I1 -- a location /documentation may return to: a page the library shows at its own address
// (a guide, the hub, an analysis) or the Call-outs tab.
export const isDocLocation = (slug) => typeof slug === 'string' && (isDocSlug(slug) || slug === CALLOUTS_SLUG);

// D3/I1 -- where /documentation lands: the stored `last` when it is still a valid location, else the
// first guide (a stale, unknown or non-string `last`, a bad shape, or nothing stored). The Call-outs
// address with nothing left to adjudicate falls back to Guides in the page itself (leaveEmptyCallouts).
export function entrySlug(stored) {
  const { last } = docsOf(stored);
  return isDocLocation(last) ? last : guidePages()[0].slug;
}

// D6/I2 -- whether the address carries a section link (#id): the same test that puts the hash into the
// frame's src, so a hash the frame never sees is not a link.
export const isSectionHash = (hash) => typeof hash === 'string' && /^#[A-Za-z0-9_-]+$/.test(hash);

// D4/D6/D7 (I2, I3) -- what to apply to an article as loaded: { open, top }, or null when nothing is
// applied (a #id link wins, or nothing is stored for the slug). `open` keeps only strings that are
// section ids of the page as loaded (`ids`), once each, in stored order; `top` is validated (topOf).
export function articleRestore(stored, slug, ids, hash) {
  if (isSectionHash(hash)) {
    return null;
  }
  const articles = articlesOf(stored);
  if (typeof slug !== 'string' || !own(articles, slug) || !isObject(articles[slug])) {
    return null;
  }
  const a = articles[slug];
  const known = Array.isArray(ids) ? ids : [];
  const open = Array.isArray(a.open)
    ? a.open.filter((id, i) => typeof id === 'string' && known.includes(id) && a.open.indexOf(id) === i)
    : [];
  return { open, top: topOf(a.top) };
}

// D5/D7 -- the Call-outs pane's stored scroll position (topOf; 0 when nothing is stored).
export function calloutsTop(stored) {
  const c = docsOf(stored).callouts;
  return isObject(c) ? topOf(c.top) : 0;
}

// D4/I4 -- a new state with one article recorded as the page shows it (its open section ids and its
// scroll position); every other article, `last` and the Call-outs position are kept. Never mutates.
export function withArticle(stored, slug, { open, top } = {}) {
  const base = docsOf(stored);
  return {
    ...base,
    articles: {
      ...articlesOf(stored),
      [slug]: { open: Array.isArray(open) ? open.filter((id) => typeof id === 'string') : [], top: topOf(top) },
    },
  };
}

// D3/I4 -- a new state with `last` set to the location shown; everything else kept. Never mutates.
export function withLast(stored, slug) {
  return { ...docsOf(stored), last: slug };
}

// D5/I4 -- a new state with the Call-outs pane's scroll position; everything else kept. Never mutates.
export function withCalloutsTop(stored, top) {
  return { ...docsOf(stored), callouts: { top: topOf(top) } };
}
