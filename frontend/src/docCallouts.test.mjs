// Fork (integrations listmonk/DOC-CALLOUTS-SPEC I9). Run: node --test src/docCallouts.test.mjs
// The Call-outs tab's helpers: the tab shows iff something is unpublished; the View filter's counts
// and membership; the Publish button disabled at 0; the controls only with can_decide; the history
// newest first; the contents' per-group counts; the reserved slug.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  CALLOUTS_SLUG, DEFAULT_VIEW, VIEWS, currentGroup, filterEntries, groupContents, historyLines, initialView, noteReady, publishDisabled,
  publishItems, queued, showControls, tabShown, viewCounts,
} from './docCallouts.mjs'; // eslint-disable-line import/extensions
import { DOC_PAGES, ANALYSIS_PAGES } from './docsLibrary.mjs'; // eslint-disable-line import/extensions

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');

const counts = (o) => ({
  total: 29, needs_attention: 0, accepted: 0, modify: 0, published: 0, ...o,
});
const entry = (key, group, state) => ({
  key, group, state, hash: `h-${key}`,
});
const entries = [
  entry('a', 'g1', 'needs-attention'),
  entry('b', 'g1', 'accepted'),
  entry('c', 'g2', 'modify'),
  entry('d', 'g2', 'needs-attention'),
];

test('the tab shows iff something is left unpublished', () => {
  assert.equal(tabShown(counts({ needs_attention: 29 })), true);
  assert.equal(tabShown(counts({ published: 28 })), true);
  assert.equal(tabShown(counts({ published: 29 })), false);
  assert.equal(tabShown({ total: 0, published: 0 }), false);
  assert.equal(tabShown(null), false);
});

test('the View filter: order, default, counts and membership', () => {
  assert.deepEqual(VIEWS, ['needs', 'accepted', 'modify', 'all']);
  assert.equal(DEFAULT_VIEW, 'needs');
  assert.equal(initialView('accepted'), 'accepted');
  assert.equal(initialView('bogus'), 'needs');
  assert.equal(initialView(null), 'needs');
  assert.deepEqual(viewCounts(counts({
    needs_attention: 20, accepted: 4, modify: 5, published: 0,
  })), {
    needs: 20, accepted: 4, modify: 5, all: 29,
  });
  assert.deepEqual(viewCounts(counts({ needs_attention: 1, published: 28 })), {
    needs: 1, accepted: 0, modify: 0, all: 1,
  });
  assert.deepEqual(filterEntries(entries, 'needs').map((e) => e.key), ['a', 'd']);
  assert.deepEqual(filterEntries(entries, 'accepted').map((e) => e.key), ['b']);
  assert.deepEqual(filterEntries(entries, 'modify').map((e) => e.key), ['c']);
  assert.deepEqual(filterEntries(entries, 'all').map((e) => e.key), ['a', 'b', 'c', 'd']);
});

test('the contents: every group listed in registry order, needing attention of in group, greyed when empty in the view', () => {
  const groups = [{ key: 'g1', title: 'One' }, { key: 'g2', title: 'Two' }, { key: 'g3', title: 'Three' }];
  const rows = groupContents(groups, entries, 'accepted');
  assert.deepEqual(rows.map((r) => [r.key, r.needs, r.total, r.shown, r.anchor]), [
    ['g1', 1, 2, true, 'group-g1'],
    ['g2', 1, 2, false, 'group-g2'],
    ['g3', 0, 0, false, 'group-g3'],
  ]);
});

test('D11: the current group is the last whose top has passed the pane top, else the first', () => {
  const tops = [0, 400, 900];
  assert.equal(currentGroup(tops, 0), 0);
  assert.equal(currentGroup(tops, 399), 0);
  assert.equal(currentGroup(tops, 400), 1);
  assert.equal(currentGroup(tops, 899), 1);
  assert.equal(currentGroup(tops, 5000), 2);
  // The first group below the pane's top padding: still the first at the top.
  assert.equal(currentGroup([120, 500], 0), 0);
  assert.equal(currentGroup([], 0), -1);
  assert.equal(currentGroup(null, 0), -1);
});

test('D11: the contents live in the page\'s contents column, not inside the pane', () => {
  const comp = read('./components/DocCallouts.vue');
  assert.doesNotMatch(comp, /callouts-contents|groupContents/);
  const page = read('./views/DocPage.vue');
  assert.match(page, /groupContents\(/);
  assert.match(page, /currentGroup\(/);
});

test('Publish: disabled at 0; sends the accepted entries with their hashes', () => {
  assert.equal(publishDisabled(counts({ accepted: 0 })), true);
  assert.equal(publishDisabled(counts({ accepted: 1 })), false);
  assert.deepEqual(queued(entries).map((e) => e.key), ['b']);
  assert.deepEqual(publishItems(entries), [{ key: 'b', hash: 'h-b' }]);
});

test('controls only with can_decide', () => {
  assert.equal(showControls({ can_decide: true }), true);
  assert.equal(showControls({ can_decide: false }), false);
  assert.equal(showControls({}), false);
  assert.equal(showControls(null), false);
});

test('a note is required and at most 2,000 characters', () => {
  assert.equal(noteReady(''), false);
  assert.equal(noteReady('   '), false);
  assert.equal(noteReady('Reword it.'), true);
  assert.equal(noteReady('é'.repeat(2000)), true);
  assert.equal(noteReady('é'.repeat(2001)), false);
});

test('history: the server\'s order kept, event lines by action, earlier wording marked, registry lines verbatim', () => {
  // As the server sends it (D6: the server builds the order, newest first).
  const h = [
    {
      kind: 'event', action: 'publish', user_name: 'Kaylinn', at: '2026-12-12T17:00:00Z',
    },
    {
      kind: 'event', action: 'comment', user_name: 'Kaylinn', note: 'Thanks', at: '2026-12-11T17:00:00Z',
    },
    { kind: 'registry', date: '2026-12-10', line: 'Reworded after Kaylinn\'s comment.' },
    {
      kind: 'event', action: 'modify', user_name: 'Kaylinn', note: 'Reword.', at: '2026-12-09T17:00:00Z', earlier: false,
    },
    {
      kind: 'event', action: 'unaccept', user_name: 'Robbie', at: '2026-12-08T18:00:00Z',
    },
    {
      kind: 'event', action: 'accept', user_name: 'Kaylinn', at: '2026-12-08T17:00:00Z', earlier: true,
    },
    { kind: 'registry', date: '2026-12-07', line: 'Added to Call-outs.' },
  ];
  const lines = historyLines(h);
  assert.deepEqual(lines.map((l) => l.key || l.line), [
    'callouts.logPublish', 'callouts.logComment', 'Reworded after Kaylinn\'s comment.', 'callouts.logModify',
    'callouts.logUnaccept', 'callouts.logAccept', 'Added to Call-outs.',
  ]);
  assert.equal(lines[3].params.note, 'Reword.');
  assert.equal(lines[3].params.name, 'Kaylinn');
  assert.equal(lines[5].earlier, true);
  assert.equal(lines[0].earlier, false);
  assert.equal(lines[0].date, 'Dec 12, 2026, 10:00 AM');
  assert.equal(lines[6].date, '2026-12-07');
  // Pass-through: the client never re-sorts (any order in is the order out).
  assert.deepEqual(historyLines([...h].reverse()).map((l) => l.key || l.line), [...lines].reverse().map((l) => l.key || l.line));
  assert.deepEqual(historyLines(null), []);
});

test('the reserved slug: no docs page or analysis is named callouts; the page wires the tab', () => {
  assert.equal(CALLOUTS_SLUG, 'callouts');
  assert.ok(!DOC_PAGES.some((d) => d.slug === CALLOUTS_SLUG));
  assert.ok(!ANALYSIS_PAGES.some((d) => d.slug === CALLOUTS_SLUG));
  const page = read('./views/DocPage.vue');
  assert.match(page, /cy: 'docs-tab-callouts'/);
  assert.match(page, /if \(this\.calloutsShown\)/);
  // Every string the component uses is in en.json.
  const en = JSON.parse(read('../../i18n/en.json'));
  const comp = read('./components/DocCallouts.vue') + read('./docCallouts.mjs');
  const keys = new Set([...comp.matchAll(/'(callouts\.[A-Za-z]+)'/g)].map((m) => m[1]));
  assert.ok(keys.size > 10);
  keys.forEach((k) => assert.ok(en[k], `${k} is not in en.json`));
  assert.ok(en['docs.callouts']);
});
