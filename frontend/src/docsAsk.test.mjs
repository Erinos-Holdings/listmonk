// Fork (integrations DOCS-ASK-SPEC, DOCS-ASK-V2-SPEC). Run: node --test src/docsAsk.test.mjs
// V7 (I7): model output reaches the DOM only escaped; links only to roster slugs and appRoute paths.
// V8 (I11): the thumb and fade rules.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  appRoute, appWhere, askOutcome, escapeHTML, isCurrentSource, isSubmitKey, renderAnswer, scrollFade, scrollState,
  scrollThumb, sourceRoute,
} from './docsAsk.mjs'; // eslint-disable-line import/extensions

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');

test('I7: the answer renderer escapes everything and knows only paragraphs, - bullets and **bold**', () => {
  assert.equal(renderAnswer('One line\nsame paragraph\n\nSecond **bold** para'), '<p>One line same paragraph</p><p>Second <strong>bold</strong> para</p>');
  assert.equal(renderAnswer('Steps:\n- open **Lists**\n- click New'), '<p>Steps:</p><ul><li>open <strong>Lists</strong></li><li>click New</li></ul>');
  const evil = renderAnswer('<script>alert(1)</script>\n\n- <img src=x onerror=alert(1)>\n\n**<b onclick=x>hi</b>** [link](javascript:alert(1)) <a href="https://evil.test">x</a>');
  assert.doesNotMatch(evil, /<script|<img|<a |<b |onerror=|onclick=/);
  assert.match(evil, /&lt;script&gt;alert\(1\)&lt;&#47;script&gt;/);
  assert.match(evil, /&lt;img src&#61;x onerror&#61;alert\(1\)&gt;/);
  assert.match(evil, /\[link\]\(javascript:alert\(1\)\)/, 'a markdown link stays text');
  // The only tags in any output are the renderer's own.
  const tags = [...evil.matchAll(/<\/?([a-z]+)/g)].map((m) => m[1]);
  tags.forEach((t) => assert.ok(['p', 'ul', 'li', 'strong'].includes(t), t));
  assert.equal(renderAnswer(null), '');
  assert.equal(escapeHTML('"\'`=/&'), '&quot;&#39;&#96;&#61;&#47;&amp;');
});

test('I7: quotes and notes render as text (interpolation, never v-html); the answer is the only v-html', () => {
  const page = read('./views/DocPage.vue');
  const htmls = [...page.matchAll(/v-html="([^"]+)"/g)].map((m) => m[1]);
  assert.deepEqual(htmls, ['result.html']);
  assert.match(read('./docsAsk.mjs'), /html: renderAnswer\(data\.answer\)/, 'result.html is renderAnswer output');
  ['{{ s.quote }}', '{{ d.doc.quote }}', '{{ d.app.quote }}', '{{ d.note }}']
    .forEach((x) => assert.ok(page.includes(x), x));
  // Every link in the column is a router-link from route() (sourceRoute) or appRoute() -- no href,
  // no model URL; an app link renders only under its own v-if on the same appRoute().
  const ask = page.slice(page.indexOf('class="doc-ask"'), page.indexOf('</aside>'));
  assert.doesNotMatch(ask, /<a\b|:href=|href=/);
  const links = [...ask.matchAll(/<router-link\b[^>]*>/g)].map((m) => m[0]);
  assert.equal(links.length, 4, 'doc source, doc side, app source, app side');
  links.forEach((l) => assert.match(l, /v-if="(route\((s|d\.doc)\)" :to="route\(\2\)|appRoute\((s\.route|d\.app\.route)\)" :to="appRoute\(\3\))"/, l));
  // The runbook is gone from the column (V2 D1).
  assert.doesNotMatch(page, /runbook/i);
});

test('V7: an in-app source links only to an in-app path; anything else is plain text', () => {
  ['/brands', '/settings', '/', '/lists/forms', '/brands?pane=usage', '/user/profile'].forEach((r) => assert.equal(appRoute(r), r, r));
  [
    '//evil.test', '//evil.test/x', '/a//b', ['java', 'script:alert(1)'].join(''), ['JAVA', 'SCRIPT:x'].join(''), 'https://evil.test/',
    'http://localhost/admin', 'brands', '', null, undefined, 42, '/brands#x', '/brands?x=<y>', ' /brands', '/brands/../x',
    '/\\evil.test',
  ].forEach((r) => assert.equal(appRoute(r), null, String(r)));
  assert.equal(appWhere({ page: 'Brands', section: 'Usage', field: 'Sunset' }), 'Brands › Usage › Sunset');
  const en = JSON.parse(read('../../i18n/en.json'));
  assert.equal(en['docs.askAppSource'], 'In the app: {where}');
  Object.keys(en).filter((k) => k.startsWith('docs.askRunbook')).forEach((k) => assert.fail(`${k} must be deleted`));
});

test('I7: a source links only to a roster or analysis slug, with its section id as the hash', () => {
  assert.deepEqual(sourceRoute('sunset-policy', 'pending'), { name: 'doc', params: { slug: 'sunset-policy' }, hash: '#pending' });
  assert.deepEqual(sourceRoute('matrices', ''), { name: 'doc', params: { slug: 'matrices' } });
  assert.deepEqual(sourceRoute('analysis-joybelle-glue-replenish', 'sources').hash, '#sources');
  assert.equal(sourceRoute('not-a-page', 'x'), null);
  assert.equal(sourceRoute(['java', 'script:alert(1)'].join(''), ''), null);
  assert.equal(sourceRoute('../admin', ''), null);
  assert.deepEqual(sourceRoute('matrices', 'x" onload="y'), { name: 'doc', params: { slug: 'matrices' } }, 'an odd id adds no hash');
});

test('R9: a source click on the page already shown scrolls the frame in place', () => {
  const here = { name: 'doc', params: { slug: 'sunset-policy' }, hash: '#pending' };
  assert.equal(isCurrentSource(sourceRoute('sunset-policy', 'pending'), here), true);
  assert.equal(isCurrentSource(sourceRoute('sunset-policy', 'other'), here), false, 'another section navigates');
  assert.equal(isCurrentSource(sourceRoute('matrices', 'pending'), here), false, 'another page navigates');
  assert.equal(isCurrentSource(sourceRoute('sunset-policy', ''), { params: { slug: 'sunset-policy' }, hash: '' }), true);
  assert.equal(isCurrentSource(null, here), false);
  const page = read('./views/DocPage.vue');
  assert.equal((page.match(/@click\.native="openSource\((s|d\.doc)\)"/g) || []).length, 2, 'both source links scroll in place');
  assert.match(page, /isCurrentSource\(to, this\.\$route\)[\s\S]*?scrollIntoView\(\)/);
});

test('I11: the fades -- top while scrolled down, bottom while more is below, 1px tolerance', () => {
  assert.deepEqual(scrollFade({ scrollTop: 0, scrollHeight: 500, clientHeight: 500 }), { top: false, bottom: false });
  assert.deepEqual(scrollFade({ scrollTop: 0, scrollHeight: 800, clientHeight: 500 }), { top: false, bottom: true });
  assert.deepEqual(scrollFade({ scrollTop: 150, scrollHeight: 800, clientHeight: 500 }), { top: true, bottom: true });
  assert.deepEqual(scrollFade({ scrollTop: 300, scrollHeight: 800, clientHeight: 500 }), { top: true, bottom: false });
  // Within 1px of either edge counts as at the edge (fractional scroll positions).
  assert.deepEqual(scrollFade({ scrollTop: 1, scrollHeight: 800, clientHeight: 500 }), { top: false, bottom: true });
  assert.deepEqual(scrollFade({ scrollTop: 299.5, scrollHeight: 800, clientHeight: 500 }), { top: true, bottom: false });
  assert.deepEqual(scrollFade({ scrollTop: 1.5, scrollHeight: 800, clientHeight: 500 }), { top: true, bottom: true });
});

test('V8: the scroll thumb -- none without overflow, a minimum height, proportional, clamped at both ends', () => {
  // No overflow (or within 1px): no thumb.
  assert.equal(scrollThumb({ scrollTop: 0, scrollHeight: 500, clientHeight: 500 }), null);
  assert.equal(scrollThumb({ scrollTop: 0, scrollHeight: 501, clientHeight: 500 }), null);
  assert.equal(scrollThumb({ scrollTop: 0, scrollHeight: 0, clientHeight: 0 }), null);
  // Height = clientHeight² / scrollHeight: 500² / 1000 = 250; the top travels clientHeight − height.
  assert.deepEqual(scrollThumb({ scrollTop: 0, scrollHeight: 1000, clientHeight: 500 }), { top: 0, height: 250 });
  assert.deepEqual(scrollThumb({ scrollTop: 500, scrollHeight: 1000, clientHeight: 500 }), { top: 250, height: 250 });
  // Proportional mid-scroll: halfway down the range → halfway down the travel.
  assert.deepEqual(scrollThumb({ scrollTop: 250, scrollHeight: 1000, clientHeight: 500 }), { top: 125, height: 250 });
  // The minimum height (default 24; a long page): 500² / 100000 = 2.5 → 24.
  assert.deepEqual(scrollThumb({ scrollTop: 0, scrollHeight: 100000, clientHeight: 500 }), { top: 0, height: 24 });
  assert.equal(scrollThumb({ scrollTop: 0, scrollHeight: 100000, clientHeight: 500 }, 40).height, 40);
  assert.deepEqual(scrollThumb({ scrollTop: 99500, scrollHeight: 100000, clientHeight: 500 }), { top: 476, height: 24 });
  // Clamped at both ends (an elastic overscroll past either edge).
  assert.equal(scrollThumb({ scrollTop: -40, scrollHeight: 1000, clientHeight: 500 }).top, 0);
  assert.equal(scrollThumb({ scrollTop: 900, scrollHeight: 1000, clientHeight: 500 }).top, 250);
  // One measurement → fades and thumb together.
  const m = { scrollTop: 250, scrollHeight: 1000, clientHeight: 500 };
  assert.deepEqual(scrollState(m), { fade: scrollFade(m), thumb: scrollThumb(m) });
  // The page: the thumbs are display-only and the fades are the V2 classes (the v1 3rem ones are gone).
  const page = read('./views/DocPage.vue');
  const thumbs = [...page.matchAll(/<span v-if="scroll\.(\w+)\.thumb" class="doc-thumb" aria-hidden="true"/g)].map((x) => x[1]);
  // The Sources scroll with the answer (the user 2026-12-06): two scrolling panes, two thumbs.
  assert.deepEqual(thumbs, ['article', 'answer']);
  assert.doesNotMatch(page, /doc-ask-fade/);
  const scss = read('./assets/style.scss');
  assert.match(scss, /\.doc-fade-top,\s*\.doc-fade-bottom \{\s*left: 0;\s*right: 0;\s*height: 70px;/);
  assert.match(scss, /\.doc-thumb \{[^}]*width: 2px;[^}]*pointer-events: none;/);
  assert.match(scss, /\.doc-ask-scroll \{[^}]*scrollbar-width: none;[\s\S]*?&::-webkit-scrollbar \{\s*display: none;/);
});

test('the outcome: ok / timeout / unavailable / 502 / 503 / a client timeout, each one line', () => {
  const ok = askOutcome({
    status: 'ok', answer: 'Hi', sources: [], discrepancies: [],
  });
  assert.deepEqual(Object.keys(ok).sort(), ['discrepancies', 'html', 'kind', 'sources']);
  assert.equal(ok.kind, 'ok');
  assert.equal(ok.html, '<p>Hi</p>');
  assert.deepEqual(ok.sources, []);
  assert.deepEqual(askOutcome({ status: 'timeout' }), { kind: 'message', key: 'docs.askTimeout' });
  assert.deepEqual(askOutcome({ status: 'unavailable' }), { kind: 'message', key: 'docs.askUnavailable' });
  assert.deepEqual(askOutcome(null, { response: { status: 502 } }), { kind: 'message', key: 'docs.askUnavailable' });
  assert.deepEqual(askOutcome(null, { response: { status: 503 } }), { kind: 'message', key: 'docs.askNotConfigured' });
  assert.deepEqual(askOutcome(null, { code: 'ECONNABORTED' }), { kind: 'message', key: 'docs.askTimeout' });
  const en = JSON.parse(read('../../i18n/en.json'));
  ['docs.askTimeout', 'docs.askUnavailable', 'docs.askNotConfigured', 'docs.askTooLong', 'docs.askNoSource', 'docs.askDisagree']
    .forEach((k) => assert.ok(en[k], k));
  assert.equal(en['docs.askNoSource'], 'No source could be verified for this answer.');
  assert.equal(en['docs.askDisagree'], 'The documentation and the in-app text disagree');
});

test('Enter asks, Shift+Enter is a new line', () => {
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: false }), true);
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: true }), false);
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: false, isComposing: true }), false);
  assert.equal(isSubmitKey({ key: 'a', shiftKey: false }), false);
});
