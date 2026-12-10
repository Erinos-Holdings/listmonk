// Fork (SMS Admin, integrations listmonk/SMS-LINKS-ADMIN-SPEC D7/D9/D10). The SMS Admin page's pure
// helpers: the short URL, when a target is a link, US Mountain 12-hour times, the link filter, the
// New link form's defaults and derived utm_campaign, the bodies the page sends (the whole record --
// an omitted optional field is CLEARED by the admin API) and the error messages keyed on the HTTP
// status alone. The page reads counts, never computes them.
// No Vue, no DOM; tested by smsAdmin.test.mjs (npm test).
import { formatMountain } from './mountainTime.mjs'; // eslint-disable-line import/extensions

export const SHORT_DOMAIN = 'yq.link';

// The optional link fields, in the admin API's names (D6).
export const UTM_KEYS = ['utm_source', 'utm_medium', 'utm_campaign', 'utm_term', 'utm_content'];
const OPTIONAL_KEYS = [...UTM_KEYS, 'brand', 'campaign', 'notes'];

// Fork (SMS link convention, Daryl Olson 2026-12-09). A NEW link's form starts with the SMS
// counterparts of the email click tags (the live app.utm_params: utm_source=listmonk,
// utm_medium=email, utm_campaign={{ .Campaign.UTMCampaign }}) so a text and an email of one
// campaign read the same in a report apart from the medium. The source is the sending tool, the
// medium the channel. Shown in the form and editable; an edit of a stored link never applies them.
export const UTM_DEFAULTS = Object.freeze({ utm_source: 'clerk', utm_medium: 'sms' });

// The page model (2026-12-02): All first on every page filter; Active stays the default.
export const LINK_FILTERS = ['all', 'active', 'inactive'];
export const DEFAULT_LINK_FILTER = 'active';

// shortUrl('tg-nov') -> 'https://yq.link/tg-nov'.
export function shortUrl(slug) {
  return `https://${SHORT_DOMAIN}/${slug}`;
}

// A target renders as a link only when it starts with https:// (otherwise plain text).
export function isLinkTarget(target) {
  return typeof target === 'string' && target.startsWith('https://');
}

// smsTime(iso) -> 'Nov 23, 2026, 7:05 PM' (US Mountain, 12-hour); '—' when absent or unparsable.
export function smsTime(iso) {
  return formatMountain(iso) || '—';
}

// The table's Active / Inactive / All filter (an absent `active` reads as active -- the admin
// API's default).
export function filterLinks(links, filter) {
  const rows = Array.isArray(links) ? links : [];
  if (filter === 'all') {
    return rows;
  }
  const want = filter !== 'inactive';
  return rows.filter((l) => (l && l.active !== false) === want);
}

// The modal's form from a stored record (empty strings for absent fields).
export function formFromLink(link) {
  const l = link || {};
  const form = { slug: l.slug || '', target: l.target || '', active: l.active !== false };
  OPTIONAL_KEYS.forEach((k) => { form[k] = typeof l[k] === 'string' ? l[k] : ''; });
  return form;
}

// The New link form: the empty form plus UTM_DEFAULTS.
export function newLinkForm() {
  return { ...formFromLink(null), ...UTM_DEFAULTS };
}

// The utm_campaign the convention gives a link: the non-empty parts of [brand slug, campaign name
// with each whitespace run replaced by "-"] joined by "_" -- ('ruze', 'No Nicotine') ->
// 'ruze_No-Nicotine'. The same rule as the email value (internal/linkresolve UTMCampaign) without
// its language part: a short link has no language.
export function utmCampaignFor(brand, campaign) {
  const clean = (v) => (typeof v === 'string' ? v.trim() : '');
  return [clean(brand), clean(campaign).replace(/\s+/g, '-')].filter((p) => p !== '').join('_');
}

// utm_campaign follows the brand and campaign fields until someone types their own: it moves to
// `next` only while it still holds the value last derived (`prev`).
export function followUtmCampaign(current, prev, next) {
  return (current || '') === (prev || '') ? next : current;
}

function optionalFields(form) {
  const out = {};
  OPTIONAL_KEYS.forEach((k) => { out[k] = typeof form[k] === 'string' ? form[k].trim() : ''; });
  return out;
}

// POST /api/sms/links -- slug empty = a generated code. The body adds no UTM value of its own: the
// defaults live in the form (newLinkForm), so a field someone clears is sent empty.
export function createBody(form) {
  return {
    slug: (form.slug || '').trim(),
    target: (form.target || '').trim(),
    ...optionalFields(form),
  };
}

// PUT /api/sms/links/:slug -- always the whole record, plus active.
export function updateBody(form) {
  return {
    target: (form.target || '').trim(),
    ...optionalFields(form),
    active: form.active !== false,
  };
}

// The message for a failed link write, keyed on the HTTP status alone: a 409 is the slug-taken
// message; anything else shows the server's text (the not-configured and unavailable notices
// included).
export function linkErrorMessage(status, serverMessage, t) {
  if (status === 409) {
    return t('sms.slugTaken');
  }
  return serverMessage || t('sms.adminUnavailable');
}
