// Fork (campaign action log) -- integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC I9: the pure module
// maps GET /api/campaigns/:id/actions rows to the latest-row line and the History items, with the
// user and the system wording; empty in -> nothing out; every key it names is in en.json; and the
// campaign page renders exactly this module's output.
// Run: node --test src/campaignActions.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { campaignActionView } from './campaignActions.mjs'; // eslint-disable-line import/extensions

const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
const t = (key, params = {}) => {
  assert.ok(key in en, `en.json lacks ${key}`);
  return en[key].replace(/\{(\w+)\}/g, (_, k) => params[k]);
};
const when = (iso) => `@${iso}`;
const view = (rows) => campaignActionView(rows, { t, when });

const userRow = {
  id: 3,
  campaignId: 251,
  campaignName: 'Post-purchase D14',
  action: 'pause',
  fromStatus: 'running',
  toStatus: 'paused',
  actorKind: 'user',
  userId: 7,
  userName: 'kaylinn',
  reason: null,
  createdAt: '2026-12-17T15:31:00Z',
};
const systemRow = {
  id: 4,
  campaignId: 251,
  campaignName: 'Post-purchase D14',
  action: 'auto_pause',
  fromStatus: null,
  toStatus: 'paused',
  actorKind: 'system',
  userId: null,
  userName: null,
  reason: 'too many errors',
  createdAt: '2026-12-17T16:00:00Z',
};

test('I9: empty in -> nothing out', () => {
  assert.equal(view([]), null);
  assert.equal(view(null), null);
  assert.equal(view(undefined), null);
});

test('I9: a user row -- "Paused by kaylinn · <when>" and its History item', () => {
  const v = view([userRow]);
  assert.equal(v.latest, 'Paused by kaylinn · @2026-12-17T15:31:00Z');
  assert.deepEqual(v.items, [{
    key: 3,
    action: 'Paused',
    fromTo: `${en['campaigns.status.running']} → ${en['campaigns.status.paused']}`,
    who: 'kaylinn',
    reason: '',
    when: '@2026-12-17T15:31:00Z',
    system: false,
  }]);
});

test('I9: a system row -- "Paused automatically: too many errors"; no reason -> no colon', () => {
  const v = view([systemRow, userRow]);
  assert.equal(v.latest, 'Paused automatically: too many errors');
  assert.equal(v.items.length, 2);
  assert.equal(v.items[0].who, en['campaigns.actionLog.system']);
  assert.equal(v.items[0].fromTo, `— → ${en['campaigns.status.paused']}`);
  const fin = view([{
    ...systemRow, action: 'finish', toStatus: 'finished', reason: null,
  }]);
  assert.equal(fin.latest, 'Finished automatically');
});

test('I9: a delete row reads its from status and no to status', () => {
  const v = view([{
    ...userRow, action: 'delete', fromStatus: 'draft', toStatus: null,
  }]);
  assert.equal(v.latest, 'Deleted by kaylinn · @2026-12-17T15:31:00Z');
  assert.equal(v.items[0].fromTo, `${en['campaigns.status.draft']} → —`);
});

test('stage-4 S1: a reschedule row -- "Rescheduled by kaylinn", scheduled → scheduled', () => {
  const v = view([{
    ...userRow, action: 'reschedule', fromStatus: 'scheduled', toStatus: 'scheduled',
  }]);
  assert.equal(v.latest, 'Rescheduled by kaylinn · @2026-12-17T15:31:00Z');
  assert.equal(v.items[0].fromTo, `${en['campaigns.status.scheduled']} → ${en['campaigns.status.scheduled']}`);
});

test('I9: every action of the vocabulary has a label', () => {
  ['start', 'schedule', 'reschedule', 'pause', 'resume', 'cancel', 'unschedule', 'delete', 'auto_pause', 'auto_cancel', 'finish']
    .forEach((a) => assert.ok(`campaigns.actionLog.action.${a}` in en, a));
});

test('I9: the campaign page renders this module\'s output (latest line and History items)', () => {
  const vue = readFileSync(new URL('./views/Campaign.vue', import.meta.url), 'utf8');
  assert.match(vue, /import \{ campaignActionView \} from '\.\.\/campaignActions\.mjs'/);
  assert.match(vue, /campaignActionView\(this\.campaignActions,/);
  assert.match(vue, /\{\{ actionView\.latest \}\}/);
  assert.match(vue, /v-for="item in actionView\.items"/);
  assert.match(vue, /\$api\.getCampaignActions\(/);
});
