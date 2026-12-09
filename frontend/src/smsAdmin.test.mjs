// Fork (SMS Admin, integrations listmonk/SMS-LINKS-ADMIN-SPEC I10). Run: npm test (node --test
// src/*.test.mjs). No dependency: Node's built-in runner.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  createBody, filterLinks, followUtmCampaign, formFromLink, isLinkTarget, linkErrorMessage, newLinkForm, shortUrl,
  smsTime, updateBody, utmCampaignFor, DEFAULT_LINK_FILTER, UTM_DEFAULTS,
} from './smsAdmin.mjs'; // eslint-disable-line import/extensions

const en = JSON.parse(readFileSync(new URL('../../i18n/en.json', import.meta.url), 'utf8'));
const t = (k) => en[k] || k;

test('I10 — times are US Mountain, 12-hour, both sides of DST', () => {
  assert.equal(smsTime('2026-07-01T18:05:00Z'), 'Jul 1, 2026, 12:05 PM'); // MDT, UTC-6
  assert.equal(smsTime('2026-11-24T02:05:00Z'), 'Nov 23, 2026, 7:05 PM'); // MST, UTC-7
  assert.equal(smsTime('2026-01-01T06:30:00.123Z'), 'Dec 31, 2025, 11:30 PM');
  assert.equal(smsTime(null), '—');
  assert.equal(smsTime(''), '—');
  assert.equal(smsTime('not a time'), '—');
});

test('I10 — a target is a link only when it starts with https://', () => {
  assert.equal(isLinkTarget('https://curatedfor.you/'), true);
  const scriptUrl = ['java', 'script:alert(1)'].join('');
  ['http://curatedfor.you/', scriptUrl, ' https://x.test/', 'HTTPS://x.test/', 'https:/x', '', null, undefined, 7]
    .forEach((v) => assert.equal(isLinkTarget(v), false, String(v)));
});

test('I10 — the short URL is https://yq.link/<slug>', () => {
  assert.equal(shortUrl('tg-nov'), 'https://yq.link/tg-nov');
  assert.equal(shortUrl('abc234'), 'https://yq.link/abc234');
});

test('the filter defaults to Active and an absent active reads as active', () => {
  const links = [{ slug: 'a', active: true }, { slug: 'zz-smoke-test', active: false }, { slug: 'c' }];
  assert.equal(DEFAULT_LINK_FILTER, 'active');
  assert.deepEqual(filterLinks(links, 'active').map((l) => l.slug), ['a', 'c']);
  assert.deepEqual(filterLinks(links, 'inactive').map((l) => l.slug), ['zz-smoke-test']);
  assert.deepEqual(filterLinks(links, 'all').map((l) => l.slug), ['a', 'zz-smoke-test', 'c']);
  assert.deepEqual(filterLinks(null, 'all'), []);
});

test('the bodies: create carries the slug, update the whole record and active; the bodies add no UTM value', () => {
  const stored = {
    slug: 'tg-nov',
    target: 'https://x.test/',
    utm_source: 'sms',
    active: false,
    clicks: 9,
  };
  const empty = {
    utm_medium: '',
    utm_campaign: '',
    utm_term: '',
    utm_content: '',
    brand: '',
    campaign: '',
    notes: '',
  };
  const form = formFromLink(stored);
  assert.deepEqual(form, {
    slug: 'tg-nov',
    target: 'https://x.test/',
    active: false,
    utm_source: 'sms',
    ...empty,
  });
  assert.deepEqual(updateBody(form), {
    target: 'https://x.test/',
    utm_source: 'sms',
    ...empty,
    active: false,
  });
  const created = createBody({ ...formFromLink(null), target: ' https://x.test/ ', slug: ' ' });
  assert.equal(created.slug, '');
  assert.equal(created.target, 'https://x.test/');
  assert.equal(created.utm_source, '');
  assert.equal('active' in created, false);
  assert.equal('clicks' in updateBody(form), false);
});

test('a 409 is the slug-taken message; anything else is the server text', () => {
  assert.equal(linkErrorMessage(409, 'slug exists', t), 'That slug is taken — pick another or edit the existing link');
  assert.equal(linkErrorMessage(400, 'target must be https', t), 'target must be https');
  assert.equal(linkErrorMessage(502, '', t), en['sms.adminUnavailable']);
});

test('convention — a new link starts with the SMS counterparts of the email tags; an edit does not', () => {
  assert.deepEqual(UTM_DEFAULTS, { utm_source: 'clerk', utm_medium: 'sms' });
  const form = newLinkForm();
  assert.equal(form.utm_source, 'clerk');
  assert.equal(form.utm_medium, 'sms');
  assert.equal(form.utm_campaign, '');
  assert.equal(form.slug, '');
  assert.equal(form.active, true);
  // The defaults reach the body because they are in the form.
  assert.equal(createBody({ ...form, target: 'https://x.test/' }).utm_medium, 'sms');
  // A cleared default is sent empty, not put back.
  assert.equal(createBody({ ...form, utm_source: '', target: 'https://x.test/' }).utm_source, '');
  // A stored link with no tags stays untagged in the edit form.
  assert.equal(formFromLink({ slug: 'a', target: 'https://x.test/' }).utm_source, '');
});

test('convention — utm_campaign is brand_Campaign-Name, as the email value without its language', () => {
  assert.equal(utmCampaignFor('ruze', 'No Nicotine'), 'ruze_No-Nicotine');
  assert.equal(utmCampaignFor('thirstygirl', '  Holiday   Last  Call '), 'thirstygirl_Holiday-Last-Call');
  assert.equal(utmCampaignFor('', 'Restock'), 'Restock');
  assert.equal(utmCampaignFor('bnkd', ''), 'bnkd');
  assert.equal(utmCampaignFor('', ''), '');
  assert.equal(utmCampaignFor(null, undefined), '');
});

test('convention — utm_campaign follows brand and campaign until it is typed over', () => {
  assert.equal(followUtmCampaign('', '', 'ruze'), 'ruze');
  assert.equal(followUtmCampaign('ruze', 'ruze', 'ruze_Restock'), 'ruze_Restock');
  assert.equal(followUtmCampaign('my-own', 'ruze', 'ruze_Restock'), 'my-own');
  // Cleared by hand while a value was derived: stays cleared.
  assert.equal(followUtmCampaign('', 'ruze', 'ruze_Restock'), '');
  // Typed back to the derived value: follows again.
  assert.equal(followUtmCampaign('ruze_Restock', 'ruze_Restock', 'ruze_Restock-2'), 'ruze_Restock-2');
});
