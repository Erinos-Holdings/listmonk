// Fork (integrations DOCS-ASK-SPEC). Run: node --test src/docsAsk.test.mjs
// I7: model output reaches the DOM only escaped; the only links are router links to roster slugs.
// I11: the fade rule.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  askOutcome, escapeHTML, isCurrentSource, isSubmitKey, renderAnswer, scrollFade, sourceRoute,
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
  ['{{ s.quote }}', '{{ d.doc.quote }}', '{{ d.runbook.quote }}', '{{ d.note }}', '{{ d.runbook.breadcrumb }}']
    .forEach((x) => assert.ok(page.includes(x), x));
  // Every link in the column is a router-link from route() (sourceRoute) -- no href, no model URL.
  const ask = page.slice(page.indexOf('class="doc-ask"'), page.indexOf('</aside>'));
  assert.doesNotMatch(ask, /<a\b|:href=|href=/);
  [...ask.matchAll(/<router-link\b[^>]*>/g)].forEach((m) => assert.match(m[0], /:to="route\((s|d\.doc)\)"/));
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

test('the outcome: ok / timeout / unavailable / 502 / 503 / a client timeout, each one line', () => {
  const corpus = { runbookAsOf: '2026-12-04T17:00:00Z' };
  const ok = askOutcome({
    status: 'ok', answer: 'Hi', sources: [], discrepancies: [], corpus,
  });
  assert.equal(ok.kind, 'ok');
  assert.equal(ok.html, '<p>Hi</p>');
  assert.deepEqual(ok.sources, []);
  assert.equal(ok.runbookAsOf, '2026-12-04T17:00:00Z');
  // I15 (D10): a documentation-only answer carries no corpus -- the Sources foot omits "Runbook as of".
  const docsOnly = askOutcome({
    status: 'ok', answer: 'Hi', sources: [], discrepancies: [],
  });
  assert.equal(docsOnly.runbookAsOf, '');
  assert.match(read('./views/DocPage.vue'), /<p v-if="result\.runbookAsOf" class="doc-ask-asof">/);
  assert.deepEqual(askOutcome({ status: 'timeout' }), { kind: 'message', key: 'docs.askTimeout' });
  assert.deepEqual(askOutcome({ status: 'unavailable' }), { kind: 'message', key: 'docs.askUnavailable' });
  assert.deepEqual(askOutcome(null, { response: { status: 502 } }), { kind: 'message', key: 'docs.askUnavailable' });
  assert.deepEqual(askOutcome(null, { response: { status: 503 } }), { kind: 'message', key: 'docs.askNotConfigured' });
  assert.deepEqual(askOutcome(null, { code: 'ECONNABORTED' }), { kind: 'message', key: 'docs.askTimeout' });
  const en = JSON.parse(read('../../i18n/en.json'));
  ['docs.askTimeout', 'docs.askUnavailable', 'docs.askNotConfigured', 'docs.askTooLong', 'docs.askNoSource', 'docs.askDisagree']
    .forEach((k) => assert.ok(en[k], k));
  assert.equal(en['docs.askNoSource'], 'No source could be verified for this answer.');
  assert.equal(en['docs.askDisagree'], 'The documentation and the runbook disagree');
});

test('Enter asks, Shift+Enter is a new line', () => {
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: false }), true);
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: true }), false);
  assert.equal(isSubmitKey({ key: 'Enter', shiftKey: false, isComposing: true }), false);
  assert.equal(isSubmitKey({ key: 'a', shiftKey: false }), false);
});
