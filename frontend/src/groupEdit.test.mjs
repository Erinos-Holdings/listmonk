// Integrations CAMPAIGN-GROUP-EDIT-SPEC E14, E16, E18 -- groupEdit.mjs: the set's value or Mixed per
// field (over the members it applies to), the changes object, the form's own checks, the Review
// step's view model and the request body; and every i18n key the form names exists in en.json.
//
// The fixture is a GET /api/campaigns/:id/set body in the SERVED shape (snake_case), camelCased
// through the REAL utils.camelKeys with the api client's own campaignCamel('.members.*') -- the resolve
// hook below is campaignKeys.test.mjs's (utils.js imports dayjs plugins extensionless).
// Run: node --test src/groupEdit.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { register } from 'node:module';

import { campaignCamel } from './campaignKeys.mjs'; // eslint-disable-line import/extensions
import {
  MIXED, anyScheduled, audienceSelect, canReview, changesOf, commonTags, editReasonKey, fieldLabelKey, formProblems,
  hashedIds, initialForm, mixedFlags, previewSet, problemsBlock, promoFollowersEnabled, refusalOf, requestBody,
  reviewModel, saveSet, senderSelect, setValueOf, shownFields, utmKept,
} from './groupEdit.mjs'; // eslint-disable-line import/extensions

const hook = `export async function resolve(s, c, next) {
  return next(/^dayjs\\/plugin\\/[^.]+$/.test(s) ? s + '.js' : s, c);
}`;
register(`data:text/javascript,${encodeURIComponent(hook)}`, import.meta.url);
const { default: Utils } = await import('./utils.js'); // eslint-disable-line import/extensions
const utils = new Utils(null);

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');
const enJson = () => JSON.parse(read('../../i18n/en.json'));

// A served campaign row (cmd/campaign_set.go::GetCampaignSet -> models.Campaign JSON).
const served = (id, extra = {}) => ({
  id,
  name: 'Winter Sale',
  status: 'draft',
  type: 'regular',
  evergreen: false,
  send_at: '2026-12-20T15:00:00Z',
  tags: ['promo'],
  from_email: 'Ruze <hello@ruze.example>',
  smart_sending: true,
  silent_skip: false,
  audience_key: '',
  audience: 500,
  promo_code: 'WS',
  promo_step: 1,
  promo_tags: ['winter', 'sale*'],
  utm_campaign: null,
  attribs: { lang: 'en', alt_generated: { 'img-1': { alt_text: 'a' } } },
  ...extra,
});

const getBody = (members) => utils.camelKeys({
  members,
  fields: [
    { id: 'name', hashed: false }, { id: 'send_at', hashed: false }, { id: 'tags', hashed: false },
    { id: 'from_email', hashed: false }, { id: 'smart_sending', hashed: false },
    { id: 'promo_code', hashed: true }, { id: 'promo_step', hashed: true }, { id: 'promo_tags', hashed: true },
    { id: 'audience', hashed: true }, { id: 'silent_skip', hashed: true },
  ],
  review_enabled: true,
}, campaignCamel('.members.*'));

// Two broadcasts (EN, ES) and an automation of the same set.
const fixture = () => getBody([
  served(12, {
    attribs: { lang: 'es' }, tags: ['promo', 'winter'], audience_key: 'engaged', audience: 500,
  }),
  served(11),
  served(13, {
    evergreen: true,
    send_at: null,
    smart_sending: false,
    silent_skip: true,
    promo_code: '',
    promo_step: null,
    promo_tags: [],
    attribs: { lang: 'fr' },
  }),
]);

test('E14: the served GET camelCases as the api client delivers it (attribs kept)', () => {
  const b = fixture();
  assert.equal(b.reviewEnabled, true);
  const m = b.members[0];
  assert.equal(m.sendAt, '2026-12-20T15:00:00Z');
  assert.equal(m.fromEmail, 'Ruze <hello@ruze.example>');
  assert.equal(m.audienceKey, 'engaged');
  assert.deepEqual(m.promoTags, ['winter', 'sale*']);
  assert.equal(b.members[1].attribs.alt_generated['img-1'].alt_text, 'a');
});

test('E14: the set value or Mixed per field, over the members it applies to only', () => {
  const { members } = fixture();
  // Every member: the same name.
  assert.deepEqual(setValueOf('name', members), { applies: true, mixed: false, value: 'Winter Sale' });
  // The automation has no send time and Smart Sending off; neither field applies to it -> not mixed.
  assert.equal(setValueOf('send_at', members).mixed, false);
  assert.deepEqual(setValueOf('smart_sending', members), { applies: true, mixed: false, value: true });
  assert.deepEqual(setValueOf('silent_skip', members), { applies: true, mixed: false, value: false });
  assert.deepEqual(setValueOf('promo_code', members), { applies: true, mixed: false, value: 'WS' });
  assert.deepEqual(setValueOf('promo_step', members), { applies: true, mixed: false, value: 1 });
  // The Audience is audienceKey: '' vs 'engaged' differ (the `audience` counts are equal) -> Mixed.
  assert.equal(setValueOf('audience', members).mixed, true);
  // Equal keys with different live counts are NOT mixed (the count is never read).
  const sameKey = getBody([served(1, { audience: 10 }), served(2, { audience: 9999 })]).members;
  assert.deepEqual(setValueOf('audience', sameKey), { applies: true, mixed: false, value: '' });
  // A field no member takes is not shown.
  const autos = getBody([served(1, { evergreen: true })]).members;
  assert.equal(setValueOf('smart_sending', autos).applies, false);
  assert.equal(shownFields(autos).smart_sending, false);
  assert.equal(shownFields(autos).send_at, false);
  assert.equal(shownFields(members).promo_code, true);
  // Differing from_email -> Mixed; the flags omit tags (tags are commonTags').
  const flags = mixedFlags(getBody([served(1), served(2, { from_email: 'Other <o@x.example>' })]).members);
  assert.equal(flags.from_email, true);
  assert.equal(flags.name, false);
  assert.equal('tags' in flags, false);
  assert.equal(fieldLabelKey('promo_code'), 'campaigns.promoCode');
  assert.equal(fieldLabelKey('nope'), '');
});

test('E14: commonTags and the opening form', () => {
  const { members } = fixture();
  assert.deepEqual(commonTags(members), { common: ['promo'], some: ['winter'] });
  const f = initialForm(members);
  assert.equal(f.name, 'Winter Sale');
  assert.equal(f.sendAt.toISOString(), '2026-12-20T15:00:00.000Z');
  assert.equal(f.noSendTime, false);
  assert.deepEqual(f.tags, ['promo']);
  assert.equal(f.fromEmail, 'Ruze <hello@ruze.example>');
  assert.deepEqual([f.smartSending, f.silentSkip], ['on', 'off']);
  assert.deepEqual([f.promoCode, f.promoStep, f.promoTagsText], ['WS', 1, 'winter, sale*']);
  assert.equal(f.audience, MIXED);
  // A set with no send time opens on "No send time"; mixed selects open on MIXED, mixed text empty.
  const g = initialForm(getBody([
    served(1, { send_at: null, smart_sending: false, name: 'A' }), served(2, { send_at: null, name: 'B' }),
  ]).members);
  assert.deepEqual([g.noSendTime, g.sendAt, g.smartSending, g.name], [true, null, MIXED, '']);
  assert.equal(anyScheduled(members), false);
  assert.equal(anyScheduled([{ status: 'scheduled' }]), true);
  assert.equal(utmKept(members), false);
  assert.equal(utmKept(getBody([served(1, { utm_campaign: 'ruze-winter-en' })]).members), true);
});

test('E14: changesOf -- only changed fields; tags add/remove; a cleared Code alone; send_at minute or null', () => {
  const { members } = fixture();
  const i = initialForm(members);
  const f = () => ({ ...i, tags: [...i.tags] });
  assert.deepEqual(changesOf(f(), i), {});
  // Name: trimmed; an empty or unchanged name sends nothing.
  assert.deepEqual(changesOf({ ...f(), name: '  Spring Sale ' }, i), { name: 'Spring Sale' });
  assert.deepEqual(changesOf({ ...f(), name: '   ' }, i), {});
  assert.deepEqual(changesOf({ ...f(), name: ' Winter Sale' }, i), {});
  // Tags.
  assert.deepEqual(changesOf({ ...f(), tags: ['fresh'] }, i), { tags: { add: ['fresh'], remove: ['promo'] } });
  // Mixed left alone is never sent; a pick is.
  assert.deepEqual(changesOf({ ...f(), audience: MIXED }, i), {});
  assert.deepEqual(changesOf({ ...f(), audience: '' }, i), { audience: '' });
  assert.deepEqual(changesOf({ ...f(), smartSending: 'off' }, i), { smart_sending: false });
  assert.deepEqual(changesOf({ ...f(), silentSkip: 'on' }, i), { silent_skip: true });
  assert.deepEqual(changesOf({ ...f(), fromEmail: 'Ana <ana@ruze.example>' }, i), { from_email: 'Ana <ana@ruze.example>' });
  // Promo: a cleared Code is promo_code "" alone, whatever the step or tags say.
  assert.deepEqual(changesOf({
    ...f(), promoCode: '  ', promoStep: 3, promoTagsText: 'x',
  }, i), { promo_code: '' });
  assert.deepEqual(changesOf({ ...f(), promoStep: 2 }, i), { promo_step: 2 });
  assert.deepEqual(changesOf({ ...f(), promoStep: '' }, i), { promo_step: null });
  assert.deepEqual(changesOf({ ...f(), promoTagsText: 'winter, gift*' }, i), { promo_tags: ['winter', 'gift*'] });
  assert.deepEqual(changesOf({ ...f(), promoTagsText: 'winter,sale*' }, i), {});
  assert.deepEqual(changesOf({ ...f(), promoCode: 'WS2' }, i), { promo_code: 'WS2' });
  // send_at: minute-truncated ISO, or null for "No send time"; the same minute sends nothing.
  assert.deepEqual(changesOf({ ...f(), sendAt: new Date('2026-12-21T10:30:45.123Z') }, i), { send_at: '2026-12-21T10:30:00.000Z' });
  assert.deepEqual(changesOf({ ...f(), sendAt: new Date('2026-12-20T15:00:59Z') }, i), {});
  assert.deepEqual(changesOf({ ...f(), noSendTime: true }, i), { send_at: null });
});

test('E14: the form blocking checks -- name, code, tags, past time; Review needs a change and no block', () => {
  const { members } = fixture();
  const i = initialForm(members);
  const now = Date.parse('2026-12-10T12:00:00Z');
  const ctx = { now, brands: [] };
  const f = () => ({ ...i, tags: [...i.tags] });
  assert.equal(canReview(f(), i, ctx), false); // nothing changed
  assert.equal(canReview({ ...f(), name: 'Spring Sale' }, i, ctx), true);
  const bad = formProblems({ ...f(), name: 'Spring_Sale' }, i, ctx);
  assert.equal(bad.nameBlocked, true);
  assert.equal(problemsBlock(bad), true);
  assert.equal(canReview({ ...f(), name: 'Spring_Sale' }, i, ctx), false);
  assert.equal(formProblems({ ...f(), name: 'S'.repeat(40) }, i, ctx).nameOver, true);
  // The name is checked only when changed.
  assert.deepEqual(formProblems(f(), i, ctx).name, []);
  // Code and promo tags (promoSeries.mjs).
  assert.equal(formProblems({ ...f(), promoCode: 'C'.repeat(31) }, i, ctx).code, 'naming.nameTooLong');
  assert.equal(formProblems({ ...f(), promoTagsText: 'ab*' }, i, ctx).tags, 'prefix');
  assert.equal(formProblems({ ...f(), promoCode: '', promoTagsText: 'ab*' }, i, ctx).tags, '');
  // A past or present send time blocks; a future one does not.
  assert.equal(formProblems({ ...f(), sendAt: new Date('2026-12-01T00:00:00Z') }, i, ctx).sendAtPast, true);
  assert.equal(canReview({ ...f(), sendAt: new Date('2026-12-01T00:00:00Z') }, i, ctx), false);
  assert.equal(formProblems({ ...f(), sendAt: new Date('2026-12-21T00:00:00Z') }, i, ctx).sendAtPast, false);
  // Step and promo tags follow the Code.
  assert.equal(promoFollowersEnabled({ promoCode: ' WS ' }), true);
  assert.equal(promoFollowersEnabled({ promoCode: '  ' }), false);
});

test('E14: hashed lines, the Sender and Audience selects, the request body', () => {
  const b = fixture();
  assert.deepEqual(hashedIds(b.fields, b.reviewEnabled), ['promo_code', 'promo_step', 'promo_tags', 'audience', 'silent_skip']);
  assert.deepEqual(hashedIds(b.fields, false), []);
  assert.deepEqual(senderSelect(null, false), { readOnly: true, options: [] });
  const brand = { slug: 'ruze', from_email: 'Ruze <hello@ruze.example>', personas: [] };
  const s = senderSelect(brand, true);
  assert.equal(s.readOnly, false);
  assert.deepEqual(s.options[0], { value: MIXED, label: null });
  assert.equal(s.options[1].value, 'Ruze <hello@ruze.example>');
  const reg = [{ key: 'engaged', label: 'campaigns.audienceEngaged' }];
  assert.deepEqual(audienceSelect(reg, false).map((o) => o.value), ['', 'engaged']);
  assert.deepEqual(audienceSelect(reg, true).map((o) => o.value), [MIXED, '', 'engaged']);
  assert.deepEqual(requestBody(b.members, { name: 'X' }, true), { expect: [12, 11, 13], preview: true, changes: { name: 'X' } });
  assert.deepEqual(requestBody(b.members, { name: 'X' }, false).preview, false);
});

// A PUT preview body (one-word keys; the server's, cmd/campaign_set.go::campaignSetResp).
const preview = (ok, collision = false) => ({
  members: [
    {
      id: 12, name: 'Winter Sale', lang: 'es', status: 'scheduled', will: ['send_at', 'promo_code'], skipped: [], blocked: [], unschedules: true,
    },
    {
      id: 11,
      name: 'Winter Sale',
      lang: 'en',
      status: 'running',
      will: [],
      skipped: [],
      blocked: [{ field: 'promo_code', reason: 'started' }],
    },
    {
      id: 13,
      name: 'Winter Sale',
      lang: 'fr',
      status: 'draft',
      will: [],
      skipped: [{ field: 'promo_code', reason: 'notApplicable' }, { field: 'send_at', reason: 'notApplicable' }],
      blocked: [{ field: 'name', reason: 'invalid', message: 'Name is too long' }],
    },
  ],
  collision,
  ok,
});

test('E16: the Review view model -- will / skipped / blocked, unschedules, collision, primary iff ok', () => {
  const v = reviewModel(preview(false, true));
  assert.deepEqual(v.will, [{
    id: 12, name: 'Winter Sale', lang: 'es', status: 'scheduled', fields: ['send_at', 'promo_code'], unschedules: true,
  }]);
  assert.equal(v.count, 1);
  assert.equal(v.collision, true);
  assert.equal(v.canSave, false);
  assert.deepEqual(v.skipped.map((s) => [s.id, s.field, s.reasonKey]), [
    [13, 'promo_code', 'campaigns.group.editReasonCodeSplit'],
    [13, 'send_at', 'campaigns.group.editReasonNotApplicable'],
  ]);
  assert.deepEqual(v.blocked.map((s) => [s.id, s.field, s.reasonKey, s.message]), [
    [11, 'promo_code', 'campaigns.group.editReasonStarted', ''],
    [13, 'name', 'campaigns.group.editReasonInvalid', 'Name is too long'],
  ]);
  // The primary is exactly `ok` -- the client adds no rule of its own.
  assert.equal(reviewModel(preview(true)).canSave, true);
  assert.equal(reviewModel({ members: [], ok: true }).canSave, true);
  assert.equal(reviewModel(null).canSave, false);
  assert.deepEqual(reviewModel(null).will, []);
  assert.equal(editReasonKey('startedAdminOnly', 'name'), 'campaigns.group.editReasonStartedAdminOnly');
  assert.equal(editReasonKey('exempt', 'name'), 'campaigns.group.editReasonExempt');
  assert.equal(editReasonKey('unscheduleFirst', 'promo_code'), 'campaigns.group.unscheduleFirst');
});

test('E16: previewSet / saveSet -- the body, a 409 review shown as step 2, a changed 409, a 400 message', async () => {
  const { members } = fixture();
  const calls = [];
  const ok = { putCampaignSet: async (id, body) => { calls.push([id, body]); return preview(true); } };
  const p = await previewSet(ok, 12, members, { name: 'Spring Sale' });
  assert.deepEqual(calls[0], [12, { expect: [12, 11, 13], preview: true, changes: { name: 'Spring Sale' } }]);
  assert.deepEqual([p.saved, p.message, p.review.ok], [false, '', true]);
  const s = await saveSet(ok, 12, members, { name: 'Spring Sale' });
  assert.equal(calls[1][1].preview, false);
  assert.equal(s.saved, true);
  const err = (status, data) => Object.assign(new Error('x'), { response: { status, data } });
  const blocked = { putCampaignSet: async () => { throw err(409, { data: preview(false) }); } };
  const b = await saveSet(blocked, 12, members, { name: 'Spring Sale' });
  assert.deepEqual([b.saved, b.review.ok, b.message], [false, false, '']);
  const changed = { putCampaignSet: async () => { throw err(409, { message: 'The group changed' }); } };
  const c = await saveSet(changed, 12, members, { name: 'Spring Sale' });
  assert.deepEqual([c.saved, c.review, c.message, c.changed], [false, null, 'The group changed', true]);
  const bad = refusalOf(err(400, { message: 'Nothing to do' }));
  assert.deepEqual([bad.review, bad.message, bad.changed], [null, 'Nothing to do', false]);
});

test('E18: every i18n key groupEdit.mjs and GroupEditModal.vue name exists; no rename key is left', () => {
  const en = enJson();
  const keysIn = (src) => [...src.matchAll(/'((?:campaigns|naming|globals)\.[A-Za-z0-9.]+)'/g)].map((x) => x[1]);
  const mod = keysIn(read('./groupEdit.mjs'));
  const view = keysIn(read('./components/GroupEditModal.vue'));
  assert.ok(mod.length > 10 && view.length > 10);
  [...mod, ...view].forEach((k) => assert.ok(en[k], k));
  // The spec's named keys (D12), and the server's.
  [
    'campaigns.group.edit', 'campaigns.group.editTitle', 'campaigns.group.editUtmKept',
    'campaigns.group.editSendAtNoSchedule', 'campaigns.group.editSendAtScheduled', 'campaigns.group.editStepNoSilent',
    'campaigns.group.editHashed', 'campaigns.group.editMixed', 'campaigns.group.editMixedNoChange',
    'campaigns.group.editOnSomeMembers', 'campaigns.group.editWillChange', 'campaigns.group.editUnschedules',
    'campaigns.group.editSaveN', 'campaigns.group.editSaved', 'campaigns.group.editCollision',
    'campaigns.group.editReasonStarted', 'campaigns.group.editReasonStartedAdminOnly',
    'campaigns.group.editReasonExempt', 'campaigns.group.editReasonInvalid', 'campaigns.group.editReasonNotApplicable',
    'campaigns.group.editReasonCodeSplit', 'campaigns.group.unscheduleFirst', 'campaigns.group.notASet',
    'campaigns.group.changed', 'campaigns.group.nothingToDo', 'campaigns.group.noPermission',
  ].forEach((k) => assert.ok(en[k], k));
  assert.match(en['campaigns.group.editOnSomeMembers'], /\{tags\}/);
  assert.match(en['campaigns.group.editSaveN'], /\|/);
  assert.match(en['campaigns.group.editSaved'], /\|/);
  assert.deepEqual(Object.keys(en).filter((k) => /^campaigns\.group\.(rename|willRename|result\.renamed)/.test(k)), []);
});
