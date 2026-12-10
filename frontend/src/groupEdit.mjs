// Fork (campaign mode Phase 5, integrations listmonk/CAMPAIGN-GROUP-EDIT-SPEC D11) -- the pure half of
// the group Edit form (components/GroupEditModal.vue only binds): the set's value or Mixed per field,
// which fields the user changed (only those are sent), the form's own blocking checks, the request
// body, and the Review step's view model from the server's preview body. No Vue, no DOM; tested by
// groupEdit.test.mjs.
//
// The server decides (cmd/campaign_set.go): which statuses may take which field, which fields are in
// the Inspect hash (`fields[].hashed` from the GET -- never a copy here), whether a name collides,
// and every validator. This module holds none of those rules. What it does hold is D3's "Applies to"
// column FOR DISPLAY (Mixed is judged over the members a field applies to, E14); the server applies
// it again and reports `notApplicable`.
//
// The members are the GET's, camelCased as the API client delivers them (campaignCamel('.members.*')):
// sendAt, fromEmail, smartSending, silentSkip, audienceKey, promoCode, promoStep, promoTags,
// utmCampaign. The Audience is audienceSelect.mjs::audienceFormOf -- never `audience`, the live count.
import { audienceFormOf, audienceOptions, WHOLE_LIST } from './audienceSelect.mjs'; // eslint-disable-line import/extensions
import { codeProblem, parseTags, stepOf } from './promoSeries.mjs'; // eslint-disable-line import/extensions
import { isNameBlocked, nameCounter, nameWarnings } from './naming.mjs'; // eslint-disable-line import/extensions
import { senderOptions } from './personaFrom.mjs'; // eslint-disable-line import/extensions
import { toSendAtMinute } from './sendAtMinute.mjs'; // eslint-disable-line import/extensions
import { anyFrozen } from './campaignGroups.mjs'; // eslint-disable-line import/extensions

// The select value meaning "Mixed -- no change" (never sent).
export const MIXED = '__mixed__';

// Each field id's label key and the members it applies to (D3's "Applies to", display only).
const isBroadcast = (c) => !!c && !c.evergreen && c.type !== 'optin';
const notEvergreen = (c) => !!c && !c.evergreen;
const every = (c) => !!c;
const FIELD_META = Object.freeze({
  name: { label: 'globals.fields.name', applies: every },
  send_at: { label: 'campaigns.group.editSendAt', applies: notEvergreen },
  tags: { label: 'globals.terms.tags', applies: every },
  from_email: { label: 'campaigns.senderName', applies: every },
  smart_sending: { label: 'campaigns.smartSending', applies: isBroadcast },
  promo_code: { label: 'campaigns.promoCode', applies: isBroadcast },
  promo_step: { label: 'campaigns.promoStep', applies: isBroadcast },
  promo_tags: { label: 'campaigns.promoTags', applies: isBroadcast },
  audience: { label: 'campaigns.audienceSelect', applies: isBroadcast },
  silent_skip: { label: 'campaigns.silentSkip', applies: isBroadcast },
});

// A field id's label key ('' for an unknown id).
export function fieldLabelKey(id) {
  return Object.prototype.hasOwnProperty.call(FIELD_META, id) ? FIELD_META[id].label : '';
}

const list = (xs) => (Array.isArray(xs) ? xs.filter(Boolean) : []);

// The members a field applies to.
export function applicableMembers(id, members) {
  const meta = FIELD_META[id];
  return meta ? list(members).filter(meta.applies) : [];
}

const sendAtMs = (c) => {
  if (!c || !c.sendAt) return null;
  const t = Date.parse(c.sendAt);
  return Number.isNaN(t) ? null : toSendAtMinute(new Date(t)).getTime();
};

const tagsOf = (c) => (c && Array.isArray(c.tags) ? c.tags : []);

// A member's comparable value of one field (the effective, served value).
function memberValue(id, c) {
  switch (id) {
    case 'name': return String(c.name || '').trim();
    case 'send_at': return sendAtMs(c);
    case 'from_email': return String(c.fromEmail || '').trim();
    case 'smart_sending': return c.smartSending !== false;
    case 'silent_skip': return c.silentSkip === true;
    case 'audience': return audienceFormOf(c);
    case 'promo_code': return typeof c.promoCode === 'string' ? c.promoCode : '';
    case 'promo_step': return stepOf(c.promoStep);
    case 'promo_tags': return (Array.isArray(c.promoTags) ? c.promoTags : []).join('\n');
    default: return null;
  }
}

// E14 -- the set's value of one field over the members it applies to: { applies, mixed, value }.
// applies false when no member takes it (the control is not shown); value null when mixed.
export function setValueOf(id, members) {
  const m = applicableMembers(id, members);
  if (m.length === 0) return { applies: false, mixed: false, value: null };
  const vals = m.map((c) => memberValue(id, c));
  const mixed = vals.some((v) => v !== vals[0]);
  return { applies: true, mixed, value: mixed ? null : vals[0] };
}

// Tags (every member): the tags every member has (the input), and those only some have (the grey
// line, left as they are). Each in first-seen order.
export function commonTags(members) {
  const m = list(members);
  if (m.length === 0) return { common: [], some: [] };
  const seen = [];
  m.forEach((c) => tagsOf(c).forEach((t) => {
    if (!seen.includes(t)) seen.push(t);
  }));
  const common = seen.filter((t) => m.every((c) => tagsOf(c).includes(t)));
  return { common, some: seen.filter((t) => !common.includes(t)) };
}

const onOff = (v) => {
  if (v.mixed) return MIXED;
  return v.value ? 'on' : 'off';
};

// The form as it opens: each control's starting value. Text inputs start empty when mixed (the
// control shows Mixed); selects start on MIXED.
export function initialForm(members) {
  const name = setValueOf('name', members);
  const sendAt = setValueOf('send_at', members);
  const from = setValueOf('from_email', members);
  const code = setValueOf('promo_code', members);
  const step = setValueOf('promo_step', members);
  const ptags = setValueOf('promo_tags', members);
  const aud = setValueOf('audience', members);
  const tags = commonTags(members);
  let stepVal = '';
  if (step.mixed) stepVal = MIXED;
  else if (step.value) stepVal = step.value;
  return {
    name: name.mixed ? '' : (name.value || ''),
    sendAt: !sendAt.mixed && sendAt.value !== null ? new Date(sendAt.value) : null,
    noSendTime: sendAt.applies && !sendAt.mixed && sendAt.value === null,
    tags: [...tags.common],
    fromEmail: from.mixed ? MIXED : (from.value || ''),
    smartSending: onOff(setValueOf('smart_sending', members)),
    silentSkip: onOff(setValueOf('silent_skip', members)),
    promoCode: code.mixed ? '' : (code.value || ''),
    promoStep: stepVal,
    promoTagsText: ptags.mixed ? '' : String(ptags.value || '').split('\n').filter(Boolean).join(', '),
    audience: aud.mixed ? MIXED : (aud.value || WHOLE_LIST),
  };
}

// The Mixed flags the template shows beside each control (applicable members only).
export function mixedFlags(members) {
  const out = {};
  Object.keys(FIELD_META).filter((id) => id !== 'tags').forEach((id) => {
    out[id] = setValueOf(id, members).mixed;
  });
  return out;
}

// Which controls are shown: a field that applies to no member is not shown.
export function shownFields(members) {
  const out = {};
  Object.keys(FIELD_META).forEach((id) => {
    out[id] = applicableMembers(id, members).length > 0;
  });
  return out;
}

const minuteMs = (d) => {
  const z = toSendAtMinute(d);
  return z ? z.getTime() : null;
};

// E14 -- the changes object: only the fields the user changed from what the form opened with.
// Mixed values left as they are are never sent. A cleared Code is `promo_code: ""` alone (a Step or
// tags never outlive their Code; the server removes them with it).
export function changesOf(form, initial) {
  const f = form || {};
  const i = initial || {};
  const out = {};

  const name = String(f.name || '').trim();
  if (name !== '' && name !== String(i.name || '').trim()) out.name = name;

  if (f.noSendTime && !i.noSendTime) {
    out.send_at = null;
  } else if (!f.noSendTime && f.sendAt instanceof Date) {
    const t = minuteMs(f.sendAt);
    const was = i.noSendTime ? null : minuteMs(i.sendAt);
    if (t !== null && t !== was) out.send_at = toSendAtMinute(f.sendAt).toISOString();
  }

  const before = Array.isArray(i.tags) ? i.tags : [];
  const now = Array.isArray(f.tags) ? f.tags.map((t) => String(t).trim()).filter(Boolean) : [];
  const add = now.filter((t) => !before.includes(t));
  const remove = before.filter((t) => !now.includes(t));
  if (add.length || remove.length) out.tags = { add, remove };

  if (f.fromEmail && f.fromEmail !== MIXED && f.fromEmail !== i.fromEmail) out.from_email = f.fromEmail;

  if (f.smartSending !== MIXED && f.smartSending !== i.smartSending) out.smart_sending = f.smartSending === 'on';

  const code = String(f.promoCode || '').trim();
  const codeWas = String(i.promoCode || '').trim();
  if (code !== codeWas && !(code === '' && codeWas === '')) out.promo_code = code;
  if (code !== '') {
    if (f.promoStep !== MIXED && String(f.promoStep) !== String(i.promoStep)) out.promo_step = stepOf(f.promoStep);
    const tagsNow = parseTags(f.promoTagsText).tags;
    if (tagsNow.join('\n') !== parseTags(i.promoTagsText).tags.join('\n')) out.promo_tags = tagsNow;
  }

  if (f.audience !== MIXED && f.audience !== i.audience) out.audience = f.audience || WHOLE_LIST;

  if (f.silentSkip !== MIXED && f.silentSkip !== i.silentSkip) out.silent_skip = f.silentSkip === 'on';

  return out;
}

// E14 -- the form's own blocking checks (the campaign form's helpers): the name (when changed),
// the Code, the Purchase tags and a past send time. Returns { name: [codes], nameOver, code, tags,
// sendAtPast } -- blocked() says whether any blocks.
export function formProblems(form, initial, ctx = {}) {
  const f = form || {};
  const ch = changesOf(form, initial);
  const now = Number.isFinite(ctx.now) ? ctx.now : Date.now();
  const nameCodes = ch.name !== undefined ? nameWarnings('campaign', ch.name, { brands: ctx.brands || [] }) : [];
  const code = String(f.promoCode || '').trim();
  return {
    name: nameCodes,
    nameBlocked: isNameBlocked(nameCodes),
    nameOver: ch.name !== undefined && nameCounter('campaign', ch.name).over,
    code: codeProblem(code),
    tags: code !== '' ? parseTags(f.promoTagsText).problem : '',
    sendAtPast: typeof ch.send_at === 'string' && !(Date.parse(ch.send_at) > now),
  };
}

export function problemsBlock(p) {
  return !!p && (p.nameBlocked || p.nameOver || p.code !== '' || p.tags !== '' || p.sendAtPast);
}

// "Review changes" acts only with at least one changed field and no blocking problem.
export function canReview(form, initial, ctx = {}) {
  return Object.keys(changesOf(form, initial)).length > 0 && !problemsBlock(formProblems(form, initial, ctx));
}

// Step and Purchase tags are disabled without a Code.
export function promoFollowersEnabled(form) {
  return String((form && form.promoCode) || '').trim() !== '';
}

// The hashed fields' inspection line: the ids the server marks hashed, only while the gate is on.
export function hashedIds(fields, reviewEnabled) {
  if (!reviewEnabled) return [];
  return (Array.isArray(fields) ? fields : []).filter((f) => f && f.hashed).map((f) => f.id);
}

// The link-tag line under Name: a member carries a frozen utm_campaign.
export function utmKept(members) {
  return anyFrozen(list(members));
}

// A scheduled member exists (the send time's second line).
export function anyScheduled(members) {
  return list(members).some((c) => c.status === 'scheduled');
}

// The Sender select: the brand row's options (plus MIXED when the members differ); readOnly when
// the brand row cannot be read.
export function senderSelect(brandRow, mixed) {
  if (!brandRow) return { readOnly: true, options: [] };
  const opts = senderOptions(brandRow).map((o) => ({ value: o.value, label: o.label }));
  return { readOnly: false, options: mixed ? [{ value: MIXED, label: null }, ...opts] : opts };
}

// The Audience select: the registry's options (plus MIXED when the members differ).
export function audienceSelect(registry, mixed) {
  const opts = audienceOptions(registry).map((o) => ({ value: o.key, labelKey: o.labelKey }));
  return mixed ? [{ value: MIXED, labelKey: 'campaigns.group.editMixedNoChange' }, ...opts] : opts;
}

// The PUT body: the member ids the form was built from, preview or write, the changes.
export function requestBody(members, changes, preview) {
  return { expect: list(members).map((c) => c.id), preview: !!preview, changes: { ...(changes || {}) } };
}

// A Review row's reason key (D11/D12).
export function editReasonKey(reason, field) {
  if (reason === 'notApplicable') return field === 'promo_code' ? 'campaigns.group.editReasonCodeSplit' : 'campaigns.group.editReasonNotApplicable';
  if (reason === 'started') return 'campaigns.group.editReasonStarted';
  if (reason === 'startedAdminOnly') return 'campaigns.group.editReasonStartedAdminOnly';
  if (reason === 'exempt') return 'campaigns.group.editReasonExempt';
  if (reason === 'unscheduleFirst') return 'campaigns.group.unscheduleFirst';
  return 'campaigns.group.editReasonInvalid';
}

// E16 -- the Review step's view model, from the server's body alone: Will change (member, lang,
// status, the fields, unschedules), Skipped and Blocked (one row per member and field, with its
// reason key and, for invalid, the server's message), the collision line, the count and the
// primary's enablement (exactly `ok`).
export function reviewModel(body) {
  const b = body || {};
  const members = list(b.members);
  const row = (m) => ({
    id: m.id, name: m.name, lang: m.lang || '', status: m.status,
  });
  const will = members.filter((m) => Array.isArray(m.will) && m.will.length > 0).map((m) => ({
    ...row(m), fields: [...m.will], unschedules: m.unschedules === true,
  }));
  const skipped = [];
  const blocked = [];
  members.forEach((m) => {
    list(m.skipped).forEach((s) => skipped.push({ ...row(m), field: s.field, reasonKey: editReasonKey(s.reason, s.field) }));
    list(m.blocked).forEach((s) => blocked.push({
      ...row(m), field: s.field, reason: s.reason, reasonKey: editReasonKey(s.reason, s.field), message: s.reason === 'invalid' ? String(s.message || '') : '',
    }));
  });
  return {
    will, skipped, blocked, collision: b.collision === true, count: will.length, canSave: b.ok === true,
  };
}

// The write's outcome from a refused PUT: a 409 carrying the review body (blocked / collision --
// shown as step 2), or a message (`changed`, 400s); never throws. Axios leaves an error body
// un-camelCased; every key of this body is one word.
export function refusalOf(e) {
  const r = e && e.response;
  const data = r && r.data;
  if (r && r.status === 409 && data && data.data && Array.isArray(data.data.members)) {
    return { review: data.data, message: '' };
  }
  const message = data && typeof data.message === 'string' ? data.message : String((e && e.message) || e || '');
  return { review: null, message, changed: !!r && r.status === 409 };
}

// D11 steps 2 and 3 -- the preview and the write through the api (putCampaignSet). Each resolves to
// { review, message, saved, changed }; never rejects.
export async function previewSet(api, anchor, members, changes) {
  try {
    const review = await api.putCampaignSet(anchor, requestBody(members, changes, true));
    return { review, message: '', saved: false };
  } catch (e) {
    return { ...refusalOf(e), saved: false };
  }
}

export async function saveSet(api, anchor, members, changes) {
  try {
    const review = await api.putCampaignSet(anchor, requestBody(members, changes, false));
    return { review, message: '', saved: true };
  } catch (e) {
    return { ...refusalOf(e), saved: false };
  }
}
