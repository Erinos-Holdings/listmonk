// Fork (SMS Admin, integrations listmonk/SMS-LINKS-ADMIN-SPEC I10). Run: npm test (node --test
// src/*.test.mjs). No dependency: Node's built-in runner.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  createBody, filterLinks, formFromLink, isLinkTarget, linkErrorMessage, newLinkForm, shortUrl, smsTime,
  updateBody, utmCampaignFor, DEFAULT_LINK_FILTER, UTM_DEFAULTS,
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

// SMS-LINK-CONVENTION-SPEC (Daryl Olson's proposal, fork PR #1).
test('I1 — a new form has the two defaults and nothing else; a cleared default is sent empty', () => {
  assert.deepEqual(UTM_DEFAULTS, { utm_source: 'clerk', utm_medium: 'sms' });
  assert.equal(Object.isFrozen(UTM_DEFAULTS), true);
  assert.deepEqual(newLinkForm(), { ...formFromLink(null), utm_source: 'clerk', utm_medium: 'sms' });
  const form = newLinkForm();
  assert.equal(createBody({ ...form, target: 'https://x.test/' }).utm_medium, 'sms');
  const cleared = createBody({ ...form, utm_source: '', target: 'https://x.test/' });
  assert.equal(cleared.utm_source, '');
  assert.equal(cleared.utm_medium, 'sms');
  // Each call is a fresh form: editing one never leaks into the next.
  form.utm_source = 'x';
  assert.equal(newLinkForm().utm_source, 'clerk');
});

test('I1 — a stored untagged link stays untagged through the edit form and the update body', () => {
  const stored = {
    slug: 'old', target: 'https://x.test/', brand: 'ruze', campaign: 'No Nicotine',
  };
  const form = formFromLink(stored);
  const body = updateBody(form);
  ['utm_source', 'utm_medium', 'utm_campaign', 'utm_term', 'utm_content'].forEach((k) => {
    assert.equal(form[k], '', k);
    assert.equal(body[k], '', k);
  });
  assert.equal(updateBody({ ...formFromLink(stored), active: true }).utm_source, '');
});

test('I2 — utmCampaignFor equals Go UTMCampaign(brand, campaign, "") on the shared cases', () => {
  const { cases } = JSON.parse(readFileSync(new URL('./utmCampaignCases.json', import.meta.url), 'utf8'));
  assert.ok(cases.length >= 8);
  cases.forEach((c) => assert.equal(utmCampaignFor(c.brand, c.campaign), c.want, c.name));
  assert.equal(utmCampaignFor(null, undefined), '');
});

test('I3 — New uses newLinkForm, Edit formFromLink; the watcher writes only on an unedited new link', () => {
  const vue = readFileSync(new URL('./views/SmsAdmin.vue', import.meta.url), 'utf8');
  const method = (name) => {
    const m = vue.match(new RegExp(`\\n    ${name}\\([^)]*\\) \\{\\n([\\s\\S]*?)\\n    \\},`));
    assert.ok(m, name);
    return m[1];
  };
  assert.match(method('showNewLink'), /this\.linkForm = newLinkForm\(\);/);
  assert.match(method('showNewLink'), /this\.utmCampaignEdited = false;/);
  assert.match(method('showEditLink'), /this\.linkForm = formFromLink\(link\);/);
  assert.match(method('reactivate'), /formFromLink\(link\)/);
  const watch = vue.match(/\n {2}watch: \{\n([\s\S]*?)\n {2}\},/);
  assert.ok(watch, 'watch block');
  const watcher = watch[1].match(/derivedUtmCampaign\(next\) \{\n([\s\S]*?)\n {4}\},/);
  assert.ok(watcher, 'derivedUtmCampaign watcher');
  assert.match(watcher[1], /if \(!this\.editingSlug && !this\.utmCampaignEdited\) \{\n\s+this\.linkForm\.utm_campaign = next;/);
  assert.equal((vue.match(/linkForm\.utm_campaign =/g) || []).length, 1);
  assert.match(method('onUtmInput'), /if \(key === 'utm_campaign'\) \{\n\s+this\.utmCampaignEdited = true;/);
  assert.match(vue, /<b-input v-model="linkForm\[k\]"[^>]*@input="onUtmInput\(k\)"/);
  assert.doesNotMatch(vue, /followUtmCampaign/);
});

// Fork (integrations listmonk/SMS-READ-SPEC I6, the source half; behaviour is G2) -- every write
// control is under canManage (sms:manage), checked control by control so one left out fails; the
// sidebar item and the page guard accept sms:get or sms:manage.
test('SMS-READ I6 — every write control is under canManage; the sidebar and the guard accept either permission', () => {
  const vue = readFileSync(new URL('./views/SmsAdmin.vue', import.meta.url), 'utf8');
  const tpl = vue.slice(0, vue.indexOf('<script>'));
  // The start tag of the nearest <tag …> opened before anchor, checked to still be open at the anchor.
  const enclosing = (tag, anchor) => {
    const at = tpl.indexOf(anchor);
    assert.ok(at >= 0, `anchor ${anchor}`);
    const start = tpl.lastIndexOf(`<${tag} `, at);
    assert.ok(start >= 0, `<${tag}> before ${anchor}`);
    const close = tpl.indexOf(`</${tag}>`, start);
    assert.ok(close < 0 || close > at, `${anchor} is not inside the nearest <${tag}>`);
    return tpl.slice(start, tpl.indexOf('>', start) + 1);
  };
  const guarded = (name, startTag) => assert.match(startTag, /\sv-if="canManage(\s&&\s[^"]*)?"/, `${name} is not under canManage: ${startTag}`);

  guarded('New link', enclosing('b-button', 'data-cy="btn-new-link"'));
  ['btn-edit-link', 'btn-deactivate-link', 'btn-reactivate-link'].forEach((cy) => {
    guarded(`the links actions column (${cy})`, enclosing('b-table-column', `data-cy="${cy}"`));
  });
  guarded('Add SMS code', enclosing('form', 'data-cy="add-code"'));
  guarded('the promo actions column (Unmark)', enclosing('b-table-column', 'data-cy="btn-unmark"'));
  guarded('the link modal', enclosing('b-modal', 'data-cy="btn-save-link"'));

  assert.match(vue, /\n {4}canManage\(\) \{\n {6}return this\.\$can\('sms:manage'\);\n {4}\},/);
  assert.match(vue, /mounted\(\) \{\n {4}if \(!this\.\$can\('sms:get', 'sms:manage'\)\) \{/);

  const nav = readFileSync(new URL('./components/Navigation.vue', import.meta.url), 'utf8');
  assert.match(nav, /<b-menu-item v-if="\$can\('sms:get', 'sms:manage'\)" :to="\{ name: 'smsAdmin' \}"/);
});
