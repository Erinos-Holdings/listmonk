// Fork (review navigation) -- integrations REVIEW-NAVIGATION-SPEC I6 (a message from another
// origin, a frame, this window or without the type is ignored and unanswered; no reachable opener
// or no `received` within 1,500 ms opens the new tab), I9 (a block inside an official footer is
// never a link) and I10 (a thumbnail or `where.image` renders only from this host's /uploads/).
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  ACK_TIMEOUT_MS, MSG_ACK, MSG_OPENER, MSG_RUN, MSG_SELECT, RESULT_TIMEOUT_MS, RUN_FALLBACK_MS,
  acceptRun, runBaseFromQuery, runFromQuery, runMessage, runView,
  acceptAck, acceptOpener, acceptSelect, ackMessage, afterAckWait, campaignLocation, clickDecision,
  fallbackUrl, fallbackWindowName, isFinalResult, isImageUrl, isValidBlockId, newToken, openerMessage, openerReachable,
  pushFailureResult, receiverRoute, referenceLine, resultToast, selectFromQuery, selectMessage,
  standardLinks, thumbnailUrl, TARGETS, campaignUrl, focusControl, isValidTarget, locationRef, navRef, sameRef, targetOf,
  OPENER_POST_SCHEDULE_MS, postOpenerHandshake, raiseOpener, reviewWindowName,
} from './reviewNavigate.mjs'; // eslint-disable-line import/extensions

test('raiseOpener: names an unnamed opener once (lm-admin-*), keeps an existing name, opens that name with an empty URL (no navigation)', () => {
  const opens = [];
  const open = (u, n) => opens.push([u, n]);
  const unnamed = { name: '' };
  const n1 = raiseOpener(unnamed, open, () => 0.5);
  assert.match(n1, /^lm-admin-/);
  assert.equal(unnamed.name, n1);
  assert.equal(raiseOpener(unnamed, open), n1, 'a second click reuses the name');
  const named = { name: 'lm-review-editor-7' };
  raiseOpener(named, open);
  assert.equal(named.name, 'lm-review-editor-7');
  assert.deepEqual(opens, [['', n1], ['', n1], ['', 'lm-review-editor-7']]);
});

test('the Inspect window: one name per campaign; the handshake posts the opener message on the schedule, same origin, skipping a closed window', () => {
  assert.equal(reviewWindowName(7), 'lm-review-7');
  const posts = [];
  const timers = [];
  const win = { closed: false, postMessage: (m, o) => posts.push([m, o]) };
  postOpenerHandshake(win, 7, 'https://lm.test', (fn, ms) => timers.push([fn, ms]));
  assert.deepEqual(timers.map(([, ms]) => ms), [...OPENER_POST_SCHEDULE_MS]);
  timers[0][0]();
  assert.deepEqual(posts, [[openerMessage(7), 'https://lm.test']]);
  win.closed = true;
  timers[1][0]();
  assert.equal(posts.length, 1, 'a closed window is skipped');
  const throwing = { closed: false, postMessage: () => { throw new Error('navigated'); } };
  postOpenerHandshake(throwing, 7, 'https://lm.test', (fn) => fn());
});

const ORIGIN = 'https://email.curatedfor.you';
// A script URL, built so the linter's no-script-url does not read it as code.
const SCRIPT_URL = ['java', 'script:alert(1)'].join('');
const topWin = () => { const w = { closed: false, location: { origin: ORIGIN } }; w.top = w; return w; };

test('the timeouts are the spec\'s', () => {
  assert.equal(ACK_TIMEOUT_MS, 1500);
  assert.equal(RESULT_TIMEOUT_MS, 20000);
});

test('block ids: the builder forms only', () => {
  ['block-1790113969156', 'block-1790113969156-3', 'block-official-brand', 'block-5'].forEach((id) => assert.equal(isValidBlockId(id), true, id));
  ['', 'root', 'block-', 'block-"]', 'block-a b', 'block-x"], body', 'Block-1', 'block-1/../x', null, 17, {}].forEach((id) => assert.equal(isValidBlockId(id), false, String(id)));
});

test('message shapes', () => {
  assert.deepEqual(openerMessage(7), { type: MSG_OPENER, campaignId: 7 });
  assert.deepEqual(selectMessage(7, 'block-1', 'tk'), {
    type: MSG_SELECT, campaignId: 7, blockId: 'block-1', target: null, token: 'tk',
  });
  assert.deepEqual(ackMessage('tk', 'received'), { type: MSG_ACK, token: 'tk', result: 'received' });
  assert.notEqual(newToken(), newToken());
  assert.match(newToken(() => 0.5), /^[0-9a-z]+-[0-9a-z]+$/);
});

test('I6: the receiver accepts only our origin, a top-level other window, the type, valid ids', () => {
  const source = topWin();
  const self = topWin();
  const data = selectMessage(7, 'block-1', 'tk');
  const ok = {
    origin: ORIGIN, ourOrigin: ORIGIN, source, self, data, routeName: 'campaigns',
  };
  assert.deepEqual(acceptSelect(ok), {
    campaignId: 7, blockId: 'block-1', target: null, token: 'tk',
  });
  assert.equal(acceptSelect({ ...ok, origin: 'https://evil.example' }), null, 'another origin');
  assert.equal(acceptSelect({ ...ok, origin: 'null' }), null, 'an opaque origin');
  assert.equal(acceptSelect({ ...ok, data: { ...data, type: undefined } }), null, 'no type');
  assert.equal(acceptSelect({ ...ok, data: { ...data, type: 'lm-review:selectx' } }), null, 'another type');
  assert.equal(acceptSelect({ ...ok, data: 'lm-review:select' }), null, 'not an object');
  assert.equal(acceptSelect({ ...ok, source: self }), null, 'this window');
  assert.equal(acceptSelect({ ...ok, source: null }), null, 'no source');
  const frame = { top: source };
  assert.equal(acceptSelect({ ...ok, source: frame }), null, 'a frame (the builder iframe)');
  const crossTop = { get top() { throw new Error('cross-origin'); } };
  assert.equal(acceptSelect({ ...ok, source: crossTop }), null, 'an unreadable source');
  assert.equal(acceptSelect({ ...ok, routeName: 'campaignReview' }), null, 'the Inspect window itself');
  assert.equal(acceptSelect({ ...ok, data: { ...data, campaignId: '7' } }), null, 'a string id');
  assert.equal(acceptSelect({ ...ok, data: { ...data, campaignId: 0 } }), null, 'id 0');
  assert.equal(acceptSelect({ ...ok, data: { ...data, blockId: 'block-"]' } }), null, 'an invalid block id');
  assert.equal(acceptSelect({ ...ok, data: { ...data, token: '' } }), null, 'no token');
});

test('the receiver selects in place on the same campaign page, navigates otherwise', () => {
  assert.equal(receiverRoute({ routeName: 'campaign', routeId: '7', campaignId: 7 }), 'emit');
  assert.equal(receiverRoute({ routeName: 'campaign', routeId: '8', campaignId: 7 }), 'push');
  assert.equal(receiverRoute({ routeName: 'campaigns', routeId: undefined, campaignId: 7 }), 'push');
  assert.deepEqual(campaignLocation(7, 'block-1'), {
    name: 'campaign', params: { id: '7' }, query: { select: 'block-1' }, hash: '#content',
  });
  assert.equal(pushFailureResult({ type: 4 }, (e) => e.type === 4), 'declined');
  assert.equal(pushFailureResult({ type: 2 }, (e) => e.type === 4), 'unknown');
});

test('I6: no reachable opener or no `received` in time -> the new tab', () => {
  const opener = topWin();
  const base = {
    opener, ourOrigin: ORIGIN, campaignId: 7, blockId: 'block-1',
  };
  assert.equal(clickDecision(base), 'post');
  assert.equal(clickDecision({ ...base, opener: null }), 'newTab', 'no opener');
  assert.equal(clickDecision({ ...base, opener: { ...opener, closed: true } }), 'newTab', 'closed');
  assert.equal(clickDecision({ ...base, opener: { closed: false, location: { origin: 'https://other.example' } } }), 'newTab', 'elsewhere');
  const crossOrigin = { closed: false, get location() { throw new Error('SecurityError'); } };
  assert.equal(clickDecision({ ...base, opener: crossOrigin }), 'newTab', 'unreadable origin');
  assert.equal(clickDecision({ ...base, blockId: 'nope' }), 'ignore', 'invalid block id: nothing happens');
  assert.equal(clickDecision({ ...base, campaignId: NaN }), 'ignore');
  assert.equal(openerReachable(opener, ORIGIN), true);
  assert.equal(afterAckWait('received'), 'wait');
  assert.equal(afterAckWait(null), 'newTab', 'nothing within 1,500 ms');
  assert.equal(afterAckWait('selected'), 'newTab', 'a result without received is not a receipt');
});

test('I6: the window adopts an opener and reads an ack only from our origin, its opener and its token', () => {
  const opener = topWin();
  const self = topWin();
  assert.equal(acceptOpener({
    origin: ORIGIN, ourOrigin: ORIGIN, source: opener, self, data: openerMessage(7), campaignId: 7,
  }), true);
  assert.equal(acceptOpener({
    origin: ORIGIN, ourOrigin: ORIGIN, source: { top: opener }, self, data: openerMessage(7), campaignId: 7,
  }), false, 'a frame source');
  assert.equal(acceptOpener({
    origin: ORIGIN, ourOrigin: ORIGIN, source: self, self, data: openerMessage(7), campaignId: 7,
  }), false, 'this window');
  assert.equal(acceptOpener({
    origin: ORIGIN, ourOrigin: ORIGIN, source: { get top() { throw new Error('cross-origin'); } }, self, data: openerMessage(7), campaignId: 7,
  }), false, 'an unreadable source');
  assert.equal(acceptOpener({
    origin: 'https://evil.example', ourOrigin: ORIGIN, source: opener, data: openerMessage(7), campaignId: 7,
  }), false);
  assert.equal(acceptOpener({
    origin: ORIGIN, ourOrigin: ORIGIN, source: opener, data: openerMessage(8), campaignId: 7,
  }), false, 'another campaign');
  assert.equal(acceptOpener({
    origin: ORIGIN, ourOrigin: ORIGIN, source: opener, data: { campaignId: 7 }, campaignId: 7,
  }), false, 'no type');
  const ack = {
    origin: ORIGIN, ourOrigin: ORIGIN, source: opener, expectedSource: opener, data: ackMessage('tk', 'received'), token: 'tk',
  };
  assert.equal(acceptAck(ack), 'received');
  assert.equal(acceptAck({ ...ack, data: ackMessage('tk', 'selected') }), 'selected');
  assert.equal(acceptAck({ ...ack, origin: 'https://evil.example' }), null);
  assert.equal(acceptAck({ ...ack, source: topWin() }), null, 'another window');
  assert.equal(acceptAck({ ...ack, token: 'other' }), null, 'another click');
  assert.equal(acceptAck({ ...ack, data: { token: 'tk', result: 'selected' } }), null, 'no type');
  assert.equal(acceptAck({ ...ack, data: ackMessage('tk', 'pwned') }), null, 'an unknown result');
  assert.equal(isFinalResult('received'), false);
  assert.equal(isFinalResult('declined'), true);
});

test('the toasts: one per final result', () => {
  assert.equal(resultToast('selected'), 'campaigns.review.nav.selected');
  assert.equal(resultToast('declined'), 'campaigns.review.nav.declined');
  assert.equal(resultToast('unknown'), 'campaigns.review.nav.unknown');
  assert.equal(resultToast('received'), null);
  assert.equal(resultToast(undefined), null);
});

test('the new-tab URL: the content page selecting on load; nothing for an invalid id', () => {
  assert.equal(fallbackUrl('/admin', 7, 'block-1790113969156'), '/admin/campaigns/7?select=block-1790113969156#content');
  assert.equal(fallbackUrl('/admin/', 7, 'block-1'), '/admin/campaigns/7?select=block-1#content');
  assert.equal(fallbackUrl('/admin', 7, SCRIPT_URL), null);
  assert.equal(fallbackUrl('/admin', -1, 'block-1'), null);
  assert.equal(fallbackWindowName(7), 'lm-review-editor-7');
  assert.deepEqual(selectFromQuery({ select: 'block-1' }), { blockId: 'block-1', target: null });
  assert.equal(selectFromQuery({ select: 'block-"]' }), null);
  assert.equal(selectFromQuery({ select: ['block-1', 'block-2'] }), null);
  assert.equal(selectFromQuery({}), null);
});

test('the reference: badge -- a linkable block with no image', () => {
  const where = {
    block: 'block-17', n: 7, label: 'button "MEET RUZE"', type: 'Button',
  };
  assert.deepEqual(referenceLine({ where, locationPlain: 'x', location: 'block block-17' }, ORIGIN), {
    kind: 'badge', text: 'the button "MEET RUZE"', n: 7, blockId: 'block-17',
  });
  assert.equal(referenceLine({ where, evidence: 'MEET RUZE' }, ORIGIN).kind, 'badge', 'text evidence is no image');
});

test('the reference: image -- where.image first, else an image evidence; this host only', () => {
  const up = `${ORIGIN}/uploads/hero.jpg`;
  const ev = `${ORIGIN}/uploads/pocket.png`;
  const where = {
    block: 'block-1', n: 3, label: 'image "RUZE Header"', type: 'Image', image: up,
  };
  assert.deepEqual(referenceLine({ where, evidence: ev }, ORIGIN), {
    kind: 'image', text: 'the image "RUZE Header"', n: 3, blockId: 'block-1', image: up,
  });
  const noImage = { ...where, image: undefined };
  assert.equal(referenceLine({ where: noImage, evidence: ev }, ORIGIN).image, ev, 'the evidence when where.image is absent');
  const offHost = { ...where, image: 'https://cdn.example/hero.jpg' };
  assert.equal(referenceLine({ where: offHost, evidence: ev }, ORIGIN).image, ev, 'an off-host where.image falls back to the evidence');
  assert.equal(referenceLine({ where: offHost, evidence: 'https://cdn.example/x.png' }, ORIGIN).kind, 'badge', 'no same-origin image -> badge (I10)');
  assert.equal(referenceLine({ where, evidence: ev }, '').kind, 'badge', 'no origin -> no image');
});

// integrations REVIEW-ADJACENT-LABELS-SPEC D6.2 (amended from "plain and none"): what was `plain` is
// the Content link with the plain words after it; what was `none` is the Content link with no words;
// `none` remains only for a missing finding.
const CONTENT_LINK = (text) => ({
  kind: 'field', target: 'content', labels: ['campaigns.content'], text,
});
test('the reference: the Content fallback (was plain and none)', () => {
  // A location that maps to no target (REVIEW-LOCATIONS-SPEC D3: `template:<id>` maps to nothing).
  assert.deepEqual(referenceLine({ locationPlain: 'Template 12', location: 'template:12' }, ORIGIN), CONTENT_LINK('Template 12'));
  assert.deepEqual(referenceLine({ location: 'template:12' }, ORIGIN), CONTENT_LINK('template:12'), 'an older report');
  assert.deepEqual(referenceLine({}, ORIGIN), CONTENT_LINK(''));
  assert.deepEqual(referenceLine(null, ORIGIN), { kind: 'none', text: '' });
  assert.deepEqual(referenceLine(undefined, ORIGIN), { kind: 'none', text: '' });
  const bad = referenceLine({
    where: {
      block: 'block-"]', n: 2, label: 'text "x"', type: 'Text', image: `${ORIGIN}/uploads/a.png`,
    },
  }, ORIGIN);
  assert.deepEqual(bad, CONTENT_LINK('the text "x" (block 2)'), 'an invalid id is never a block link');
  assert.equal(bad.blockId, undefined);
});

// integrations REVIEW-LOCATIONS-SPEC I1 (D1, superseding REVIEW-NAVIGATION-SPEC I9): every block
// `where` is linkable, the official footer included -- a badge (no thumbnail), its label kept.
test('REVIEW-LOCATIONS-SPEC I1: an official footer block is a badge link', () => {
  const r = referenceLine({
    where: {
      block: 'block-official-brand', n: 13, label: 'official footer', type: 'OfficialFooter', image: `${ORIGIN}/uploads/logo.png`,
    },
    evidence: `${ORIGIN}/uploads/logo.png`,
  }, ORIGIN);
  assert.deepEqual(r, {
    kind: 'badge', text: 'the official footer', n: 13, blockId: 'block-official-brand',
  });
  ['Image', 'Text', 'Button', 'Html', 'OfficialFooter'].forEach((type) => {
    const k = referenceLine({
      where: {
        block: 'block-1', n: 1, label: 'x', type,
      },
    }, ORIGIN).kind;
    assert.ok(k === 'image' || k === 'badge', type);
  });
});

// integrations REVIEW-LOCATIONS-SPEC I2 (D2/D3): every token and pattern maps to its target; the A
// free-text rule; malformed patterns, unknown words and empty locations stay plain; campaign:<id>.
test('REVIEW-LOCATIONS-SPEC I2: a location maps to its target, the campaign link, or plain', () => {
  const cases = [
    ['subject', 'subject'], ['preheader', 'preheader'], ['attribs.preheader', 'preheader'],
    ['lists', 'lists'], ['list:12', 'lists'], ['from', 'from'], ['attribs.lang', 'lang'], ['<html lang>', 'lang'],
    ['send_at', 'send_at'], ['send_delay_secs', 'send_delay'], ['status', 'campaign'], ['header:List-Unsubscribe', 'headers'],
    ['archive_meta', 'archive_meta'], ['archive_slug', 'archive_slug'],
    // A findings: free text, a leading input label dropped, the first vocabulary word.
    ['I2b subject', 'subject'], ['subject line', 'subject'], [' Subject ', 'subject'],
    ['the preheader text', 'preheader'],
  ];
  cases.forEach(([loc, target]) => {
    assert.deepEqual(locationRef(loc), { target }, loc);
    const r = referenceLine({ location: loc, locationPlain: 'plain words' }, ORIGIN);
    assert.equal(r.kind, 'field', loc);
    assert.equal(r.target, target, loc);
    assert.deepEqual(r.labels, TARGETS[target].labels, loc);
  });
  // Plain: malformed patterns, an unknown word, template:<id>, empty.
  // Stage 4 F3: only unambiguous nouns match as a free-text word; `from`, `status`, `button`, `data`,
  // `preview` match only as exact tokens (exact `from` -> Campaign › Sender, in the cases above).
  assert.deepEqual(locationRef('from'), { target: 'from' });
  assert.deepEqual(TARGETS.from.labels, ['globals.terms.campaign', 'campaigns.review.field.sender']);
  ['list:abc', 'campaign:0', 'campaign:x', 'template:12', 'nothing here', '', '   ', 'I4',
    'text copied from the hero', 'the status page', 'the CTA button', 'data attributes', 'preview text'].forEach((loc) => {
    assert.equal(locationRef(loc), null, loc);
  });
  // integrations REVIEW-ADJACENT-LABELS-SPEC D6.2 (amended): no longer plain -- the Content link, then the words.
  assert.deepEqual(referenceLine({ location: 'list:abc', locationPlain: 'The list' }, ORIGIN), CONTENT_LINK('The list'));
  assert.deepEqual(referenceLine({ location: 'unknown thing' }, ORIGIN), CONTENT_LINK('unknown thing'));
  assert.equal(locationRef(null), null);
  // campaign:<digits> -> the other campaign, a new-tab link built like fallbackUrl.
  assert.deepEqual(locationRef('campaign:463'), { campaignId: 463 });
  assert.deepEqual(referenceLine({ location: 'campaign:463' }, ORIGIN), { kind: 'campaign', campaignId: 463 });
  assert.equal(campaignUrl('/admin/', 463), '/admin/campaigns/463');
  assert.equal(campaignUrl('/admin', 0), null);
  // A block `where` wins over the location.
  assert.equal(referenceLine({
    where: {
      block: 'block-1', n: 1, label: 'x', type: 'Text',
    },
    location: 'subject',
  }, ORIGIN).kind, 'badge');
  // The window renders it as "Location: <Tab> › <Field>" as the link, and the campaign link in a new tab.
  const win = readFileSync(new URL('./views/CampaignReview.vue', import.meta.url), 'utf8');
  assert.match(win, /data-cy="btn-goto-field"[\s\S]*?@click\.prevent="goto\(null, reference\(e\.finding\)\.target\)"/);
  assert.match(win, /:href="campaignHref\(reference\(e\.finding\)\.campaignId\)" target="_blank" rel="noopener"/);
  assert.match(win, /\.map\(\(k\) => this\.\$tc\(k, 1\)\)\.join\(' › '\)/);
});

// integrations REVIEW-STANCE-SPEC I2 (D2), amended by REVIEW-ADJACENT-LABELS-SPEC I9 (D6, superseding
// D2's "no Location line"): every former Content token, pattern, host and free-text content word is
// CONTENT -- the Content link, no words after it; an unmapped A free-text location is the Content link
// too; a D one carries its plain words after it; field targets and campaign:<id> are unchanged;
// `content` is a valid target.
test('REVIEW-ADJACENT-LABELS-SPEC I9: content with no section links to the Content tab', () => {
  const content = ['body', 'body_source', 'content', 'preview', 'structure', 'images', 'audience', 'pixel', 'logo',
    'clip', 'data', 'cid', 'embed', 'unsized', 'button', 'footer', 'footer:brand', 'Footer:Brand', 'a[3]', 'img[0]',
    'preview img[2]', 'https://example.com/x?y=1', 'email.curatedfor.you', 'I4 body text', 'the footer links', 'hero images'];
  content.forEach((loc) => {
    assert.deepEqual(locationRef(loc), { content: true }, loc);
    ['D2.1', 'A2.1'].forEach((id) => {
      assert.deepEqual(referenceLine({ id, location: loc, locationPlain: 'the email\'s text' }, ORIGIN), CONTENT_LINK(''), `${id} ${loc}`);
    });
  });
  // An A free-text location that maps to nothing: the Content link alone; a D one adds its plain words.
  assert.deepEqual(referenceLine({ id: 'A2.1', location: 'hero headline', locationPlain: 'hero headline' }, ORIGIN), CONTENT_LINK(''));
  assert.deepEqual(referenceLine({ id: 'A5.2', location: 'template:12' }, ORIGIN), CONTENT_LINK(''));
  assert.deepEqual(referenceLine({ id: 'D2.6c', location: 'template:12', locationPlain: 'template:12' }, ORIGIN), CONTENT_LINK('template:12'));
  // The no-link findings of the spec's census (D3.5 logo, D3.4 images, D6.1 audience, D7.1 brand health, c651's A2.2).
  [['D3.5', 'logo'], ['D3.4', 'images'], ['D6.1', 'audience'], ['A2.2', 'I4 body text']].forEach(([id, loc]) => {
    assert.deepEqual(referenceLine({ id, location: loc }, ORIGIN), CONTENT_LINK(''), id);
  });
  assert.deepEqual(referenceLine({ id: 'D7.1', location: 'brand health', locationPlain: 'Brand health' }, ORIGIN), CONTENT_LINK('Brand health'));
  // Never `none` / `plain` for a finding object, whatever it carries.
  [{}, { id: 'A1.1' }, { id: 'D2.3', location: '' }, { location: 'x y z' }, { where: { block: 'bad id', n: 1, label: 'x' } }, { where: 'junk' }].forEach((f) => {
    const k = referenceLine(f, ORIGIN).kind;
    assert.ok(['image', 'badge', 'field', 'campaign'].includes(k), JSON.stringify(f));
  });
  // Field targets and campaign links are unchanged, A and D alike.
  ['A1.2', 'D1.4b'].forEach((id) => {
    assert.equal(referenceLine({ id, location: 'subject' }, ORIGIN).kind, 'field', id);
    assert.equal(referenceLine({ id, location: 'I2b subject' }, ORIGIN).target, 'subject', id);
    assert.deepEqual(referenceLine({ id, location: 'campaign:463' }, ORIGIN), { kind: 'campaign', campaignId: 463 }, id);
  });
  // A block `where` still wins.
  assert.equal(referenceLine({
    id: 'A2.1',
    where: {
      block: 'block-1795684800233', n: 12, label: 'text "x"', type: 'Text',
    },
    location: 'I4 body text',
  }, ORIGIN).kind, 'badge');
  // REVIEW-ADJACENT-LABELS-SPEC D6.1 (amended from "no `content` target"): `content` is a valid target --
  // the Content tab, no control selected -- through every target step.
  assert.equal(isValidTarget('content'), true);
  assert.deepEqual(TARGETS.content, { tab: 'content', selector: null, labels: ['campaigns.content'] });
  assert.deepEqual(navRef(null, 'content'), { blockId: null, target: 'content' });
  assert.deepEqual(acceptSelect({
    origin: ORIGIN, ourOrigin: ORIGIN, source: topWin(), self: topWin(), data: selectMessage(7, null, 'tk', 'content'), routeName: 'campaigns',
  }), {
    campaignId: 7, blockId: null, target: 'content', token: 'tk',
  });
  assert.equal(fallbackUrl('/admin', 7, null, 'content'), '/admin/campaigns/7?target=content#content');
  assert.deepEqual(campaignLocation(7, null, 'content'), {
    name: 'campaign', params: { id: '7' }, query: { target: 'content' }, hash: '#content',
  });
  assert.deepEqual(selectFromQuery({ target: 'content' }), { blockId: null, target: 'content' });
  // D6.3: the window shows the words after the link, unlinked, only when there are any.
  const win = readFileSync(new URL('./views/CampaignReview.vue', import.meta.url), 'utf8');
  assert.match(win, /<\/a><span\s+v-if="reference\(e\.finding\)\.text" data-cy="review-where-text"> · \{\{ reference\(e\.finding\)\.text \}\}<\/span>/);
  assert.doesNotMatch(win, /reference\(e\.finding\)\.kind === 'plain'/);
});

// integrations REVIEW-LOCATIONS-SPEC I3 (D6): a target round-trips through every block-keyed step;
// exactly one of block id / target; a target outside the list is rejected.
test('REVIEW-LOCATIONS-SPEC I3: a target through clickDecision, selectMessage, acceptSelect, campaignLocation, fallbackUrl, selectFromQuery', () => {
  const opener = topWin();
  assert.equal(clickDecision({
    opener, ourOrigin: ORIGIN, campaignId: 7, target: 'subject',
  }), 'post');
  // integrations REVIEW-ADJACENT-LABELS-SPEC D6.1 (amended from REVIEW-STANCE-SPEC D2): `content` is a target again.
  assert.equal(clickDecision({
    opener, ourOrigin: ORIGIN, campaignId: 7, blockId: null, target: 'content',
  }), 'post');
  assert.equal(clickDecision({
    opener, ourOrigin: ORIGIN, campaignId: 7, target: 'nope',
  }), 'ignore', 'a target outside the list');
  assert.equal(clickDecision({
    opener, ourOrigin: ORIGIN, campaignId: 7, blockId: 'block-1', target: 'subject',
  }), 'ignore', 'both');
  assert.equal(clickDecision({ opener, ourOrigin: ORIGIN, campaignId: 7 }), 'ignore', 'neither');
  const msg = selectMessage(7, null, 'tk', 'preheader');
  assert.deepEqual(msg, {
    type: MSG_SELECT, campaignId: 7, blockId: null, target: 'preheader', token: 'tk',
  });
  const ok = {
    origin: ORIGIN, ourOrigin: ORIGIN, source: topWin(), self: topWin(), data: msg, routeName: 'campaigns',
  };
  assert.deepEqual(acceptSelect(ok), {
    campaignId: 7, blockId: null, target: 'preheader', token: 'tk',
  });
  assert.equal(acceptSelect({ ...ok, data: { ...msg, target: 'toString' } }), null, 'an inherited name is no target');
  assert.equal(acceptSelect({ ...ok, data: { ...msg, blockId: 'block-1' } }), null, 'both');
  assert.equal(acceptSelect({ ...ok, data: { ...msg, target: null } }), null, 'neither');
  assert.deepEqual(campaignLocation(7, null, 'subject'), {
    name: 'campaign', params: { id: '7' }, query: { target: 'subject' }, hash: '#campaign',
  });
  assert.deepEqual(campaignLocation(7, null, 'archive_slug').hash, '#archive');
  assert.equal(fallbackUrl('/admin', 7, null, 'archive_meta'), '/admin/campaigns/7?target=archive_meta#archive');
  assert.equal(fallbackUrl('/admin', 7, null, 'nope'), null);
  assert.equal(fallbackUrl('/admin', 7, 'block-1', 'subject'), null, 'both');
  assert.deepEqual(selectFromQuery({ target: 'lists' }), { blockId: null, target: 'lists' });
  assert.equal(selectFromQuery({ target: 'nope' }), null);
  assert.equal(selectFromQuery({ target: 'lists', select: 'block-1' }), null, 'both');
  // The result correlation (App.vue onReviewSelectResult).
  assert.equal(sameRef({ blockId: null, target: 'subject' }, { blockId: null, target: 'subject' }), true);
  assert.equal(sameRef({ target: 'subject' }, { blockId: null, target: 'preheader' }), false);
  assert.equal(sameRef({ blockId: 'block-1' }, { blockId: 'block-1', target: null }), true);
  assert.equal(sameRef({ blockId: 'block-1' }, { blockId: null, target: 'subject' }), false);
  // The field toasts.
  assert.equal(resultToast('selected', true), 'campaigns.review.nav.field.selected');
  assert.equal(resultToast('unknown', true), 'campaigns.review.nav.field.unknown');
  assert.equal(resultToast('received', true), null);
  const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
  ['selected', 'declined', 'unknown'].forEach((r) => assert.ok(en[`campaigns.review.nav.field.${r}`], r));
  assert.match(en['campaigns.review.gotoField'], /\{field\}/);
  // Every target's labels exist.
  Object.values(TARGETS).forEach((t) => t.labels.forEach((k) => assert.ok(en[k], k)));
  // The receiver and the page carry the target (App.vue, Campaign.vue).
  const app = readFileSync(new URL('./App.vue', import.meta.url), 'utf8');
  assert.match(app, /campaignLocation\(req\.campaignId, req\.blockId, req\.target\)/);
  assert.match(app, /blockId: req\.blockId, target: req\.target \}\)/);
  assert.match(app, /!sameRef\(r, p\)/);
  const page = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  assert.match(page, /const tab = ref\.target \? targetOf\(ref\.target\)\.tab : 'content';/);
  assert.match(page, /'review\.select-result', \{ campaignId: this\.data\.id, \.\.\.ref, result \}/);
  // The fallback tab adopts itself for a target as for a block (selectOnLoad holds either).
  assert.match(page, /if \(this\.selectOnLoad && openerReachable\(window\.opener/);
});

// integrations REVIEW-LOCATIONS-SPEC I4: each target resolves to {tab, selector}, the selector one
// the campaign page already has (name= / data-cy / class); focusControl scrolls and focuses, and never
// fails on an absent or disabled control.
test('REVIEW-LOCATIONS-SPEC I4: targets resolve to an existing tab and selector; focusControl', () => {
  const page = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  const tpl = /<template>([\s\S]*)<\/template>\s*<script>/.exec(page)[1];
  const listSel = readFileSync(new URL('./components/ListSelector.vue', import.meta.url), 'utf8');
  Object.keys(TARGETS).forEach((id) => {
    const t = targetOf(id);
    assert.ok(isValidTarget(id), id);
    assert.ok(['campaign', 'content', 'archive'].includes(t.tab), id);
    assert.match(tpl, new RegExp(`value="${t.tab}"`), `${id}: the tab exists`);
    if (t.selector === null) return;
    const attr = /^\[(name|data-cy)="([^"]+)"\]$/.exec(t.selector);
    if (attr) {
      assert.ok(tpl.includes(`${attr[1]}="${attr[2]}"`), `${id}: ${t.selector} exists on the page`);
    } else {
      assert.equal(t.selector, '.list-selector');
      assert.match(listSel, /class="field list-selector"/);
    }
  });
  assert.deepEqual(targetOf('subject'), { tab: 'campaign', selector: '[name="subject"]' });
  assert.deepEqual(targetOf('content'), { tab: 'content', selector: null }); // integrations REVIEW-ADJACENT-LABELS-SPEC D6.1 (was null, REVIEW-STANCE-SPEC D2)
  assert.equal(targetOf('nope'), null);
  assert.equal(isValidTarget('hasOwnProperty'), false);
  // focusControl: a fake DOM.
  const calls = [];
  const input = (disabled = false) => ({
    disabled, matches: (s) => s === 'input, select, textarea', focus: () => calls.push('focus'),
  });
  const wrap = (ctl) => ({
    scrollIntoView: () => calls.push('scroll'), matches: () => false, querySelector: () => ctl,
  });
  const root = (el) => ({ querySelector: () => el });
  assert.equal(focusControl(root(wrap(input())), '[name="x"]'), true);
  assert.deepEqual(calls.splice(0), ['scroll', 'focus']);
  assert.equal(focusControl(root(wrap(input(true))), '[name="x"]'), false, 'disabled: scrolled, not focused');
  assert.deepEqual(calls.splice(0), ['scroll']);
  assert.equal(focusControl(root(null), '[name="x"]'), false, 'absent: nothing');
  assert.equal(focusControl(root(wrap(input())), null), false, 'a tab-only target');
  assert.deepEqual(calls, []);
  // The page: the tab through onTab, never a router push; `selected` either way.
  assert.match(page, /selectReviewTarget\(target\) \{[\s\S]*?this\.onTab\(t\.tab\);[\s\S]*?focusControl\(this\.\$el, t\.selector\);\s*resolve\('selected'\);/);
  const fn = /selectReviewTarget\(target\) \{[\s\S]*?\n {4}\},/.exec(page)[0];
  assert.doesNotMatch(fn, /\$router\.(push|replace)/);
});

test('I10: thumbnails only from this host\'s /uploads/, a raster extension, never repeated', () => {
  const up = `${ORIGIN}/uploads/hero.jpg`;
  assert.equal(isImageUrl(ORIGIN, up), true);
  assert.equal(isImageUrl(ORIGIN, ` ${up}?v=2 `), true);
  ['https://evil.example/uploads/hero.jpg', `${ORIGIN}/other/hero.jpg`, `${ORIGIN}/uploads/x.svg`, `${ORIGIN}.evil.example/uploads/x.png`,
    `${ORIGIN}/uploads/a b.png`, SCRIPT_URL, '', null].forEach((bad) => {
    assert.equal(isImageUrl(ORIGIN, bad), false, String(bad));
  });
  assert.equal(isImageUrl('', up), false);
  const where = (image) => ({
    block: 'block-1', n: 1, label: 'image', type: 'Image', image,
  });
  assert.equal(thumbnailUrl(ORIGIN, { where: where(up), evidence: 'POCKET SIZE' }), up);
  assert.equal(thumbnailUrl(ORIGIN, { where: where(up), evidence: up }), null, 'the evidence thumbnail shows it already');
  assert.equal(thumbnailUrl(ORIGIN, { where: where('https://cdn.example/hero.jpg'), evidence: 'x' }), null);
  assert.equal(thumbnailUrl(ORIGIN, { where: { ...where(undefined) }, evidence: 'x' }), null);
  assert.equal(thumbnailUrl(ORIGIN, { evidence: up }), null, 'no where');
});

test('§4.3: standards links, https only', () => {
  const item = {
    references: [
      { label: 'WCAG 1.4.3', url: 'https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum.html' },
      { label: 'bad', url: SCRIPT_URL },
      { label: 'plain http', url: 'http://example.com/' },
      { label: '', url: 'https://x.example/' },
      null,
    ],
  };
  assert.deepEqual(standardLinks(item), [{ label: 'WCAG 1.4.3', url: 'https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum.html' }]);
  assert.deepEqual(standardLinks({}), []);
  assert.deepEqual(standardLinks(null), []);
});

// ------------------------------------------------------------------ integrations REVIEW-TRIM-2-SPEC I12
// D4: a window URL carrying `run` renders the starting state and no report whose job id equals
// `baseJob`; a `failed` message or the 90 s bound ends it on the latest report with the stated line;
// a URL without `run` renders the latest report.
test('REVIEW-TRIM-2-SPEC I12: the run param, the run message and its acceptance', () => {
  assert.equal(RUN_FALLBACK_MS, 90000);
  const run = newToken();
  assert.equal(runFromQuery({ run }), run);
  [undefined, '', 'a b', '<x>', 'x'.repeat(65), 7].forEach((bad) => assert.equal(runFromQuery({ run: bad }), null, String(bad)));
  assert.equal(runFromQuery(null), null);
  // Post-release fix (2026-11-05): the base job id rides in the URL -- a job id, `none` (null), or
  // undefined when the page sent nothing (the window then captures it at first load).
  assert.equal(runBaseFromQuery({ base: 'fd2b4f4c-f9ed-4170-b3eb-4395adcc99dc' }), 'fd2b4f4c-f9ed-4170-b3eb-4395adcc99dc');
  assert.equal(runBaseFromQuery({ base: 'none' }), null);
  [undefined, '', 'a b', '<x>', 7].forEach((bad) => assert.equal(runBaseFromQuery({ base: bad }), undefined, String(bad)));
  assert.equal(runBaseFromQuery(null), undefined);
  // The race the fix closes: a window that learns the base from the URL renders the new job at once.
  assert.equal(runView({ run, baseJob: 'old-job', row: { job_id: 'new-job', status: 'complete' } }).mode, 'latest');
  assert.equal(runView({ run, baseJob: null, row: { job_id: 'new-job', status: 'complete' } }).mode, 'latest');
  assert.deepEqual(runMessage(7, run), {
    type: MSG_RUN, campaignId: 7, run, phase: 'failed',
  });
  const opener = topWin();
  const ok = {
    origin: ORIGIN, ourOrigin: ORIGIN, source: opener, opener, data: runMessage(7, run), campaignId: 7, run,
  };
  assert.equal(acceptRun(ok), true);
  assert.equal(acceptRun({ ...ok, origin: 'https://evil.example' }), false);
  assert.equal(acceptRun({ ...ok, source: topWin() }), false);
  assert.equal(acceptRun({ ...ok, data: runMessage(8, run) }), false);
  assert.equal(acceptRun({ ...ok, data: runMessage(7, 'another-run') }), false);
  assert.equal(acceptRun({ ...ok, run: null }), false);
  assert.equal(acceptRun({ ...ok, data: { ...runMessage(7, run), phase: 'done' } }), false);
});

test('REVIEW-TRIM-2-SPEC I12: runView -- starting until the run\'s job, never the baseJob report; failed and the 90 s bound end on the latest', () => {
  const run = 'r-1';
  const old = { job_id: 'job-old', status: 'complete' };
  // No run: the latest, whatever the rows.
  assert.deepEqual(runView({ run: null, baseJob: undefined, row: old }), { mode: 'latest' });
  // With a run: starting before the first load, and while the latest row is the baseJob's.
  assert.equal(runView({ run, baseJob: undefined, row: null }).mode, 'starting');
  assert.equal(runView({ run, baseJob: undefined, row: old }).mode, 'starting');
  assert.equal(runView({ run, baseJob: 'job-old', row: old }).mode, 'starting');
  assert.equal(runView({ run, baseJob: 'job-old', row: { job_id: 'job-old', status: 'failed' } }).mode, 'starting');
  // The run's job appears (a new id, or running): the latest renders.
  assert.equal(runView({ run, baseJob: 'job-old', row: { job_id: 'job-new', status: 'running' } }).mode, 'latest');
  assert.equal(runView({ run, baseJob: 'job-old', row: { job_id: 'job-new', status: 'complete' } }).mode, 'latest');
  assert.equal(runView({ run, baseJob: null, row: { job_id: 'job-1', status: 'running' } }).mode, 'latest');
  assert.equal(runView({ run, baseJob: null, row: null }).mode, 'starting');
  // No job follows: the failed message, else the 90 s bound -- each with its line, on the latest report.
  assert.deepEqual(runView({
    run, baseJob: 'job-old', row: old, failed: true,
  }), { mode: 'failed', line: 'campaigns.review.run.failed' });
  assert.deepEqual(runView({
    run, baseJob: 'job-old', row: old, elapsedMs: RUN_FALLBACK_MS - 1,
  }), { mode: 'starting' });
  assert.deepEqual(runView({
    run, baseJob: 'job-old', row: old, elapsedMs: RUN_FALLBACK_MS,
  }), { mode: 'timeout', line: 'campaigns.review.run.timeout' });
  // A job that follows even after the failure line still replaces it.
  assert.equal(runView({
    run, baseJob: 'job-old', row: { job_id: 'job-new', status: 'running' }, failed: true, elapsedMs: RUN_FALLBACK_MS,
  }).mode, 'latest');
});

test('REVIEW-TRIM-2-SPEC I12: Campaign.vue opens the window with ?run= and posts the failed message on a start failure', () => {
  const src = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  // Post-release fix (2026-11-05): the base job id travels with the run token.
  assert.match(src, /query: \{ run, base \}/);
  assert.match(src, /reviewState\.review\.job_id\) \|\| 'none'/);
  assert.match(src, /runMessage\(id, run, 'failed'\)/);
  const win = readFileSync(new URL('./views/CampaignReview.vue', import.meta.url), 'utf8');
  assert.match(win, /runFromQuery\(/);
  assert.match(win, /runView\(/);
  assert.match(win, /acceptRun\(/);
});
