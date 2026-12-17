// Fork (campaign review, integrations LIST-START-GLYPH-SPEC I3; CAMPAIGN-INSPECT-ROW-SPEC F1, F4, F6,
// F7) -- the Campaigns list's start-side glyph rule, the inspection states table, the click decision
// and its links. Run: node --test src/campaignGlyph.test.mjs. No dependency: Node's built-in runner.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  INSPECT_ACTION_LABELS, INSPECT_STATES, inspectClick, inspectLinkAttrs, inspectStateOf, isInspectableRow, listGlyph,
} from './campaignGlyph.mjs'; // eslint-disable-line import/extensions
import { newToken, runBaseFromQuery, runFromQuery } from './reviewNavigate.mjs'; // eslint-disable-line import/extensions

const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));

const row = (status, extra = {}) => ({
  status, type: 'regular', send_at: null, ...extra,
});
const ROWS = [
  ['draft', row('draft'), 'start'],
  ['scheduled draft', row('draft', { send_at: '2026-10-20T00:00:00Z' }), 'schedule'],
  ['paused', row('paused'), 'resume'],
];
const STATUSES = ['draft', 'paused', 'running', 'scheduled', 'finished', 'cancelled'];

// --- F6: listGlyph never returns 'inspect'; its start-side result is otherwise unchanged ---------

test('F6: listGlyph never returns inspect, over every status, type, flag and permission', () => {
  STATUSES.forEach((status) => {
    ['regular', 'optin'].forEach((type) => {
      [undefined, true, false, 'true', 1].forEach((rp) => {
        [true, false].forEach((enabled) => {
          [true, false].forEach((canSend) => {
            [null, '2026-10-20T00:00:00Z'].forEach((sendAt) => {
              const g = listGlyph(row(status, { type, review_passed: rp, send_at: sendAt }), enabled, canSend);
              assert.ok(['start', 'resume', 'schedule', 'none'].includes(g), `${status} ${type} ${rp} ${enabled} ${canSend}: ${g}`);
            });
          });
        });
      });
    });
  });
});

test('gated row that has not passed has no start-side glyph (absent or false), with or without send', () => {
  ROWS.forEach(([name, r]) => {
    [true, false].forEach((canSend) => {
      assert.equal(listGlyph(r, true, canSend), 'none', `${name} absent canSend=${canSend}`);
      assert.equal(listGlyph({ ...r, review_passed: false }, true, canSend), 'none', `${name} false canSend=${canSend}`);
    });
  });
});

test('passed gated row shows its start/resume/schedule glyph when the user can send', () => {
  ROWS.forEach(([name, r, want]) => {
    assert.equal(listGlyph({ ...r, review_passed: true }, true, true), want, name);
  });
});

test('passed gated row without campaigns:send has no start-side glyph', () => {
  ROWS.forEach(([name, r]) => {
    assert.equal(listGlyph({ ...r, review_passed: true }, true, false), 'none', name);
  });
});

test('only a strict true counts as passed', () => {
  assert.equal(listGlyph(row('paused', { review_passed: 'true' }), true, true), 'none');
  assert.equal(listGlyph(row('paused', { review_passed: 1 }), true, true), 'none');
});

test('gate off: the ungated glyphs, whatever review_passed says', () => {
  ROWS.forEach(([name, r, want]) => {
    assert.equal(listGlyph(r, false, true), want, name);
    assert.equal(listGlyph({ ...r, review_passed: false }, false, true), want, `${name} false`);
  });
});

test('optin is never gated', () => {
  ROWS.forEach(([name, r, want]) => {
    const o = { ...r, type: 'optin' };
    assert.equal(listGlyph(o, true, true), want, name);
    assert.equal(listGlyph({ ...o, review_passed: false }, true, true), want, `${name} false`);
  });
});

test('other statuses show no start-side glyph', () => {
  ['running', 'scheduled', 'finished', 'cancelled'].forEach((st) => {
    [true, false].forEach((enabled) => {
      assert.equal(listGlyph(row(st, { review_passed: true }), enabled, true), 'none', `${st} ${enabled}`);
    });
  });
});

test('no campaigns:send: no start-side glyph on an ungated row', () => {
  assert.equal(listGlyph(row('draft'), false, false), 'none');
  assert.equal(listGlyph(row('paused', { type: 'optin' }), true, false), 'none');
});

// --- F1: the D2 table -------------------------------------------------------------------------------

const STATES = ['none', 'running', 'edited', 'blocked', 'failed', 'passed'];

test('F1: every state has its own colour rule in style.scss and an en.json label (no marks)', () => {
  assert.deepEqual(Object.keys(INSPECT_STATES).sort(), [...STATES].sort());
  const scss = readFileSync(new URL('./assets/style.scss', import.meta.url), 'utf8');
  const fills = new Set();
  STATES.forEach((s) => {
    const e = INSPECT_STATES[s];
    assert.equal(e.mark, undefined, `${s}: no mark (D2 amended 2026-12-09)`);
    assert.ok(en[e.label], `${s}: ${e.label} in en.json`);
    const m = scss.match(new RegExp(`&\\.is-${s}\\s*\\{\\s*background:\\s*([^;]+);\\s*color:\\s*([^;]+);([^}]*)\\}`));
    assert.ok(m, `${s}: a .inspect-btn.is-${s} rule with background and color`);
    // A state's look: its fill, its ink and its frame (edited = the not-inspected look in a dotted
    // square, the user 2026-12-09).
    fills.add(`${m[1].trim()}|${m[2].trim()}|${m[3].trim()}`);
  });
  assert.equal(fills.size, STATES.length, 'looks are distinct');
  assert.match(scss, /&\.is-edited\s*\{[^}]*border:\s*1px dotted/, 'edited carries the dotted square');
  assert.match(en[INSPECT_STATES.blocked.label], /\{n\}/, 'the blocked label carries the count');
  assert.deepEqual(
    [en['campaigns.inspect.state.passed'], en['campaigns.inspect.state.running'], en['campaigns.inspect.state.failed'],
      en['campaigns.inspect.state.edited'], en['campaigns.inspect.state.none']],
    ['Accepted', 'Inspecting…', 'Could not inspect', 'Edited since inspection', 'Not inspected'],
  );
  Object.values(INSPECT_ACTION_LABELS).forEach((k) => assert.ok(en[k], k));
  assert.equal(en[INSPECT_ACTION_LABELS.open], '— open checklist');
  assert.equal(en[INSPECT_ACTION_LABELS.start], '— inspect');
  assert.equal(en[INSPECT_ACTION_LABELS.disabled], 'No inspection yet');
  // Unknown / absent reads none.
  assert.equal(inspectStateOf(undefined), 'none');
  assert.equal(inspectStateOf('toString'), 'none');
  assert.equal(inspectStateOf('blocked'), 'blocked');
});

// --- F4: the D5 decision table ------------------------------------------------------------------------

// A camelCased Campaigns-page row.
const crow = (status, over = {}) => ({
  id: 7, status, type: 'regular', sendAt: null, ...over,
});

test('F4: inspectClick -- every server state x overlay running x inspectable x canManage', () => {
  const inspectable = crow('draft');
  const notInspectable = crow('finished');
  assert.equal(isInspectableRow(inspectable, true), true);
  assert.equal(isInspectableRow(notInspectable, true), false);
  [...STATES, undefined].forEach((server) => {
    [true, false].forEach((overlay) => {
      [[true, inspectable], [false, notInspectable]].forEach(([canInspect, r]) => {
        [true, false].forEach((canManage) => {
          const got = inspectClick(r, server, overlay, { reviewEnabled: true, canManage });
          // INSPECT-EDITED-START E1: `edited` starts like `none`; when it cannot start it opens.
          const startable = !server || server === 'none' || server === 'edited';
          let want;
          if (overlay) want = 'open';
          else if (!startable) want = 'open';
          else if (canInspect && canManage) want = 'start';
          else want = server === 'edited' ? 'open' : 'disabled';
          assert.equal(got, want, `server=${server} overlay=${overlay} inspectable=${canInspect} manage=${canManage}`);
        });
      });
    });
  });
});

test('F4: a start refused on a none row is a start again; never a second start while running', () => {
  const r = crow('paused');
  const ctx = { reviewEnabled: true, canManage: true };
  // The refusal leaves the overlay failed, not running: the server's none decides -> start (a retry).
  assert.equal(inspectClick(r, 'none', false, ctx), 'start');
  // While the page's own start is pending/running -> open.
  assert.equal(inspectClick(r, 'none', true, ctx), 'open');
  // Gate off, optin, accepted rows and other statuses cannot start.
  assert.equal(inspectClick(r, 'none', false, { ...ctx, reviewEnabled: false }), 'disabled');
  assert.equal(inspectClick(crow('draft', { type: 'optin' }), 'none', false, ctx), 'disabled');
  assert.equal(inspectClick(crow('draft', { reviewPassed: true }), 'none', false, ctx), 'disabled');
  ['running', 'scheduled', 'finished', 'cancelled'].forEach((st) => {
    assert.equal(inspectClick(crow(st), 'none', false, ctx), 'disabled', st);
    assert.equal(inspectClick(crow(st), 'passed', false, { reviewEnabled: true, canManage: false }), 'open', st);
  });
});

test('E1 (INSPECT-EDITED-START D1): an edited row starts when inspectable + manage, else opens its last checklist', () => {
  const ctx = { reviewEnabled: true, canManage: true };
  assert.equal(inspectClick(crow('draft'), 'edited', false, ctx), 'start');
  assert.equal(inspectClick(crow('paused'), 'edited', false, ctx), 'start');
  // Overlay running -> open (never a second start).
  assert.equal(inspectClick(crow('draft'), 'edited', true, ctx), 'open');
  // Cannot manage -> open (history), never disabled.
  assert.equal(inspectClick(crow('draft'), 'edited', false, { ...ctx, canManage: false }), 'open');
  // Not inspectable: sent/running/scheduled/cancelled, accepted, optin, gate off -> open.
  ['running', 'scheduled', 'finished', 'cancelled'].forEach((st) => {
    assert.equal(inspectClick(crow(st), 'edited', false, ctx), 'open', st);
  });
  assert.equal(inspectClick(crow('draft', { reviewPassed: true }), 'edited', false, ctx), 'open');
  assert.equal(inspectClick(crow('draft', { type: 'optin' }), 'edited', false, ctx), 'open');
  assert.equal(inspectClick(crow('draft'), 'edited', false, { ...ctx, reviewEnabled: false }), 'open');
  // Every other state is unchanged: a draft that can manage still opens.
  ['running', 'blocked', 'failed', 'passed'].forEach((s) => {
    assert.equal(inspectClick(crow('draft'), s, false, ctx), 'open', s);
  });
});

// --- F7: the start and open links ------------------------------------------------------------------

test('F7 / E2: start carries a valid run token and base=<reviewJob> or none; open carries neither; disabled has no link', () => {
  const seen = [];
  const router = {
    resolve: (loc) => {
      seen.push(loc);
      const q = loc.query ? `?${new URLSearchParams(loc.query).toString()}` : '';
      return { href: `/admin/campaigns/${loc.params.id}/review${q}` };
    },
  };
  const token = newToken();
  const start = inspectLinkAttrs({ id: 42 }, 'start', router, token);
  // The campaign's named Inspect window WITH an opener -- a finding click returns to this tab.
  assert.equal(start.target, 'lm-review-42');
  assert.equal(start.rel, undefined);
  assert.equal(seen[0].name, 'campaignReview');
  assert.equal(seen[0].params.id, '42');
  const q = Object.fromEntries(new URL(start.href, 'https://lm.test').searchParams);
  assert.equal(runFromQuery(q), token, 'a valid run token');
  assert.equal(runBaseFromQuery(q), null, 'base=none');

  const job = '3f2a9c1e-7b4d-4e8a-9c21-5d6e7f8a9b0c';
  const open = inspectLinkAttrs({ id: 42, reviewJob: job }, 'open', router, token);
  assert.deepEqual(open, { href: '/admin/campaigns/42/review', target: 'lm-review-42' });
  assert.equal(seen[1].query, undefined);
  assert.ok(!/[?&](run|base)=/.test(open.href));

  assert.equal(inspectLinkAttrs({ id: 42, reviewJob: job }, 'disabled', router, token), null);

  // E2 -- an edited row's start carries its latest job id as the base, so the window waits for the
  // NEW report; an empty or non-string reviewJob is base=none.
  const edited = inspectLinkAttrs({ id: 42, reviewJob: job }, 'start', router, token);
  const eq = Object.fromEntries(new URL(edited.href, 'https://lm.test').searchParams);
  assert.equal(runFromQuery(eq), token, 'a valid run token');
  assert.equal(eq.base, job);
  assert.equal(runBaseFromQuery(eq), job);
  [undefined, '', null, 7].forEach((rj) => {
    const s = inspectLinkAttrs({ id: 42, reviewJob: rj }, 'start', router, token);
    const sq = Object.fromEntries(new URL(s.href, 'https://lm.test').searchParams);
    assert.equal(sq.base, 'none', String(rj));
  });
});
