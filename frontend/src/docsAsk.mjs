// Fork (integrations DOCS-ASK-SPEC §3.4, DOCS-ASK-V2-SPEC §3.4) -- the Documentation page's "Ask the
// docs" column, its pure parts (docsAsk.test.mjs): the answer renderer, the source links, the fades'
// pixel rule, the scroll thumb's geometry and the outcome of one request. Model output reaches the
// DOM only through renderAnswer (escaped first, then only paragraphs, `- ` bullets and **bold** are
// recognised -- no HTML, no model links, I7); the only links are router links to roster slugs and
// in-app paths that pass appRoute (V7).

import { isDocSlug } from './docsLibrary.mjs'; // eslint-disable-line import/extensions
import { APP_ROUTE_RE } from './docsCorpus.mjs'; // eslint-disable-line import/extensions

export const MAX_QUESTION = 1000;

const ENTITIES = {
  '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;', '`': '&#96;', '=': '&#61;', '/': '&#47;',
};

export const escapeHTML = (s) => String(s == null ? '' : s).replace(/[&<>"'`=/]/g, (c) => ENTITIES[c]);

// **bold** on already-escaped text (escaping leaves `*` alone, so a marker can never wrap a tag).
const inline = (escaped) => escaped.replace(/\*\*(\S(?:[^*]*?\S)?)\*\*/g, '<strong>$1</strong>');

// The answer as HTML: blank lines separate blocks; a run of `- ` lines is a list; any other run of
// lines is one paragraph. Every character of model text is escaped before any markup is added.
export function renderAnswer(text) {
  const blocks = String(text == null ? '' : text).replace(/\r\n?/g, '\n').split(/\n\s*\n/);
  const out = [];
  blocks.forEach((block) => {
    const lines = block.split('\n').map((l) => l.trim()).filter(Boolean);
    let para = [];
    let items = [];
    const flushPara = () => {
      if (para.length) out.push(`<p>${inline(escapeHTML(para.join(' ')))}</p>`);
      para = [];
    };
    const flushList = () => {
      if (items.length) out.push(`<ul>${items.map((i) => `<li>${inline(escapeHTML(i))}</li>`).join('')}</ul>`);
      items = [];
    };
    lines.forEach((l) => {
      const m = l.match(/^[-*•]\s+(.*)$/);
      if (m) {
        flushPara();
        items.push(m[1]);
      } else {
        flushList();
        para.push(l);
      }
    });
    flushPara();
    flushList();
  });
  return out.join('');
}

// A doc source's router location (/documentation/<slug>#<id>, opened in the middle frame), or null
// for a slug that is not on the roster (it renders without a link).
export function sourceRoute(slug, id) {
  if (!isDocSlug(slug)) {
    return null;
  }
  const to = { name: 'doc', params: { slug } };
  if (id && /^[A-Za-z0-9_-]+$/.test(id)) {
    to.hash = `#${id}`;
  }
  return to;
}

// An in-app source's screen (V2 D6): the route as a router location when it is an in-app path
// (APP_ROUTE_RE, never `//`), else null (it renders as plain text).
export function appRoute(route) {
  if (typeof route !== 'string' || !APP_ROUTE_RE.test(route) || route.includes('//')) {
    return null;
  }
  return route;
}

// "Page › Section › Field" -- where an in-app source's text appears.
export const appWhere = (s) => [s && s.page, s && s.section, s && s.field].filter(Boolean).join(' › ');

// True when a source's location is the page already shown (same slug, same hash): the router treats
// that click as a duplicate navigation and the frame's src does not change, so the page scrolls the
// frame itself (stage-4 R9).
export function isCurrentSource(to, current) {
  if (!to || !current) {
    return false;
  }
  const slug = current.params && current.params.slug;
  return to.params.slug === slug && (to.hash || '') === (current.hash || '');
}

// The fades (D4): the top one while the pane is scrolled down, the bottom one while more is below
// -- a 1px tolerance for fractional scroll positions.
export function scrollFade({ scrollTop, scrollHeight, clientHeight }) {
  const below = scrollHeight - clientHeight - scrollTop;
  return { top: scrollTop > 1, bottom: below > 1 };
}

// The display-only scroll thumb (V2 §3.4): null without overflow (within 1px); else its height --
// the visible share of the track, at least `min` -- and its top, proportional to the scroll and
// clamped to the track.
export function scrollThumb({ scrollTop, scrollHeight, clientHeight }, min = 24) {
  const range = scrollHeight - clientHeight;
  if (!(range > 1) || !(clientHeight > 0)) {
    return null;
  }
  const height = Math.min(clientHeight, Math.max(min, (clientHeight * clientHeight) / scrollHeight));
  const travel = clientHeight - height;
  const top = Math.min(travel, Math.max(0, (scrollTop / range) * travel));
  return { top, height };
}

// One measurement → the fades and the thumb together (one handler per pane, V2 §3.4).
export function scrollState(m) {
  return { fade: scrollFade(m), thumb: scrollThumb(m) };
}

// One request's outcome as the column shows it: {kind:'ok', ...} or {kind:'message', key} (an i18n
// key). `err` is the axios error (502/503/timeout/network) when the request failed.
export function askOutcome(data, err) {
  if (err) {
    const status = err.response && err.response.status;
    if (status === 503) return { kind: 'message', key: 'docs.askNotConfigured' };
    if (status === 400) return { kind: 'message', key: 'docs.askTooLong' };
    if (err.code === 'ECONNABORTED') return { kind: 'message', key: 'docs.askTimeout' };
    return { kind: 'message', key: 'docs.askUnavailable' };
  }
  if (!data || data.status === 'unavailable') return { kind: 'message', key: 'docs.askUnavailable' };
  if (data.status === 'timeout') return { kind: 'message', key: 'docs.askTimeout' };
  if (data.status !== 'ok') return { kind: 'message', key: 'docs.askUnavailable' };
  return {
    kind: 'ok',
    html: renderAnswer(data.answer),
    sources: Array.isArray(data.sources) ? data.sources : [],
    discrepancies: Array.isArray(data.discrepancies) ? data.discrepancies : [],
  };
}

// Enter asks, Shift+Enter is a new line (and an IME composition's Enter is left alone).
export const isSubmitKey = (e) => e.key === 'Enter' && !e.shiftKey && !e.isComposing;
