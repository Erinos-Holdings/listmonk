// Fork (integrations DOCS-ASK-SPEC §3.4, DOCS-ASK-V2-SPEC §3.4) -- the Documentation page's "Ask the
// docs" column, its pure parts (docsAsk.test.mjs): the answer renderer, the source links, the fades'
// pixel rule, the scrollbar gutter and the outcome of one request. Model output reaches the
// DOM only through renderAnswer (escaped first, then only paragraphs, `- ` bullets, numbered steps
// and **bold** are recognised -- no HTML, no model links, I7); the only links are router links to
// roster slugs and in-app paths that pass appRoute (V7).

import { isDocSlug } from './docsLibrary.mjs'; // eslint-disable-line import/extensions
import { APP_ROUTE_RE } from './docsCorpus.mjs'; // eslint-disable-line import/extensions

export const MAX_QUESTION = 1000;

const ENTITIES = {
  '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;', '`': '&#96;', '=': '&#61;', '/': '&#47;',
};

export const escapeHTML = (s) => String(s == null ? '' : s).replace(/[&<>"'`=/]/g, (c) => ENTITIES[c]);

// **bold** on already-escaped text (escaping leaves `*` alone, so a marker can never wrap a tag).
const inline = (escaped) => escaped.replace(/\*\*(\S(?:[^*]*?\S)?)\*\*/g, '<strong>$1</strong>');

// A short paragraph in which a partly-covered answer names what the documentation does not cover
// ("The documentation does not cover SPF setup for the sending domain.") -- shown in red like the
// not-covered message (the user 2026-12-07). The model writes that sentence in its own words, so
// this is a wording match on English: a miss is shown as ordinary text, never hidden. The class is
// a fixed string; the text is escaped as everywhere else.
const GAP_RE = /\b(documentation|docs|help text)\b[^.]{0,40}\b(does not|do not|doesn't|don't)\b[^.]{0,20}\b(cover|answer|address|describe|explain|include|mention|say|state)/i;
export const isGap = (text) => text.split(/\s+/).length <= 40 && GAP_RE.test(text);

// The answer as HTML: blank lines separate blocks; a run of `- ` lines is a list; a run of `1. `
// lines is a numbered list; any other run of lines is one paragraph. Every character of model text is escaped before any markup is added.
export function renderAnswer(text) {
  const blocks = String(text == null ? '' : text).replace(/\r\n?/g, '\n').split(/\n\s*\n/);
  const out = [];
  blocks.forEach((block) => {
    const lines = block.split('\n').map((l) => l.trim()).filter(Boolean);
    let para = [];
    let items = [];
    const flushPara = () => {
      if (para.length) {
        const joined = para.join(' ');
        out.push(`<p${isGap(joined) ? ' class="is-alert"' : ''}>${inline(escapeHTML(joined))}</p>`);
      }
      para = [];
    };
    const flushList = () => {
      if (items.length) out.push(`<ul>${items.map((i) => `<li>${inline(escapeHTML(i))}</li>`).join('')}</ul>`);
      items = [];
    };
    // Numbered steps (integrations DOCS-ASK-GROUNDING-SPEC D7): each <li> carries the model's own
    // number, so steps the model separates with blank lines (one <ol> each) still count 1, 2, 3.
    // The number is digits only (the regex), never model text.
    let steps = [];
    const flushSteps = () => {
      if (steps.length) out.push(`<ol>${steps.map((s) => `<li value="${s.n}">${inline(escapeHTML(s.text))}</li>`).join('')}</ol>`);
      steps = [];
    };
    lines.forEach((l) => {
      const m = l.match(/^[-*•]\s+(.*)$/);
      const n = l.match(/^(\d{1,2})[.)]\s+(.*)$/);
      if (m) {
        flushPara();
        flushSteps();
        items.push(m[1]);
      } else if (n) {
        flushPara();
        flushList();
        steps.push({ n: Number(n[1]), text: n[2] });
      } else {
        flushList();
        flushSteps();
        para.push(l);
      }
    });
    flushPara();
    flushList();
    flushSteps();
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

// The native scrollbar's width (the user 2026-12-06: the browser's own bar, shown only when the pane
// overflows): the box's outer width less its content width, so the fades stop short of the bar.
export const scrollGutter = (outer, inner) => Math.max(0, Math.round((outer || 0) - (inner || 0)));

// One request's outcome as the column shows it: {kind:'ok', ...} or {kind:'message', key} (an i18n
// key). `err` is the axios error (502/503/timeout/network) when the request failed.
// DOCS-ASK-GROUNDING-SPEC D1: no verified source, no answer -- `uncovered`, and an `ok` without at
// least one source (a rolled-back Lambda), both show the fixed not-covered message.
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
  if (data.status === 'uncovered') return { kind: 'message', key: 'docs.askNotCovered' };
  if (data.status !== 'ok') return { kind: 'message', key: 'docs.askUnavailable' };
  if (!Array.isArray(data.sources) || !data.sources.length) return { kind: 'message', key: 'docs.askNotCovered' };
  return {
    kind: 'ok',
    html: renderAnswer(data.answer),
    sources: data.sources,
    discrepancies: Array.isArray(data.discrepancies) ? data.discrepancies : [],
  };
}

// The last question and its answer, kept in this browser tab until the next question replaces them
// (the user 2026-12-07): the page is rebuilt on every source link (App.vue keys the view by the
// address), which used to drop the answer. What is stored is the SERVER's response, never rendered
// HTML -- a restore goes through askOutcome and renderAnswer like a fresh answer (I7). A failed
// request is not stored. `store` is window.sessionStorage (brandMatrix.mjs::sessionStore) or null.
export const ASK_STATE_KEY = 'docs.ask';

export function saveAsk(store, question, data) {
  try {
    if (store) store.setItem(ASK_STATE_KEY, JSON.stringify({ question, data }));
  } catch (e) {
    // A refused or full store simply does not remember.
  }
}

export function clearAsk(store) {
  try {
    if (store) store.removeItem(ASK_STATE_KEY);
  } catch (e) {
    // Nothing to clear.
  }
}

// { question, data } or null (nothing stored, a refused store, bad JSON or the wrong shape).
export function loadAsk(store) {
  try {
    const v = JSON.parse(store ? store.getItem(ASK_STATE_KEY) : null);
    const ok = v && typeof v.question === 'string' && v.question.trim() && v.question.length <= MAX_QUESTION
      && v.data && typeof v.data === 'object';
    return ok ? { question: v.question, data: v.data } : null;
  } catch (e) {
    return null;
  }
}

// Enter asks, Shift+Enter is a new line (and an IME composition's Enter is left alone).
export const isSubmitKey = (e) => e.key === 'Enter' && !e.shiftKey && !e.isComposing;
