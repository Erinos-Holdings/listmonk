// Fork (campaign-page audience box). The one rule for the Campaign page's audience box --
// which tone it takes, which number it shows and which hover text explains the number --
// kept as a pure function so it is testable (npm run test:audience) and so the page and
// the Campaigns list read the same states:
//   audience  a draft / scheduled broadcast: the LIVE count it would send to now
//             (server field `audience`, filled by core.wantsAudience); green when there is
//             somebody, red when there is nobody (the list page's red 0).
//   sending   a broadcast in progress (running / paused) or an evergreen of any not-done
//             status: sent so far, blue.
//   sent      finished / cancelled: the sent count, grey.
// null means "no box" -- a new campaign, or an estimate the server could not make.

export const SEND_LANG_EN = 'en';

const isDone = (c) => c.status === 'finished' || c.status === 'cancelled';
const isNotStarted = (c) => c.status === 'draft' || c.status === 'scheduled';

// Fork (smart sending, integrations SMART-SENDING-SPEC D3) -- the not-started broadcast's To send:
// `audience` minus `audience_skipped` (the recipients Smart Sending would skip if it went out now),
// the number it would send to now; `total` is the raw audience (the hover's "{n} of {total}", and
// what the EN+ split partitions). null when the server sent no audience. Shared by the Campaign
// page box and the Campaigns list's To send stat.
// `on` (user 2026-11-07) is the Smart Sending switch AS THE FORM SHOWS IT, so the box previews a
// toggle live before the save: off = nothing skipped, the count is the whole audience. The
// server's `audienceSkipped` is computed from the STORED switch, so after a save the two agree.
// Fork (60-day opens, integrations SIXTY-DAY-OPENS-SPEC D4) -- `silent` is the 60-day opens switch AS
// THE FORM SHOWS IT, { on, count }: off = no silent skips; on = `count` (the live preview's number,
// GET /api/campaigns/:id/silent-audience, which excludes Smart Sending skips) or, when count is null,
// the server's stored share (`audienceSilentSkipped`). Omitted (null) = the stored toggle applies (the
// Campaigns list). The server's `audienceSkipped` is the TOTAL (Smart Sending + silent), so its Smart
// Sending share is audienceSkipped - audienceSilentSkipped. With the form's Smart Sending off but
// unsaved, the preview's silent count still excludes the stored Smart Sending skips -- a lower bound on
// skips until saved (the overlap is unknown to the page).
// Fork (promo series, integrations PROMO-SERIES-SPEC D5, Stage 2 S8) -- THREE shares: the server's
// `audienceSkipped` is the TOTAL (Smart Sending + purchased + silent), so Smart Sending's share is
// audienceSkipped - audiencePurchasedSkipped - audienceSilentSkipped (zero when the form's Smart
// Sending is off) -- a purchaser is never labelled a Smart Sending skip and does not vanish when Smart
// Sending is switched off. `purchased` is null (the served `audiencePurchasedSkipped` -- the form's
// promo fields equal the stored ones) or the live preview's `skipped` (an unsaved promo edit;
// promoSeries.mjs::purchasedArg decides which).
export const skipSplitOf = (c, on = true, silent = null, purchased = null) => {
  const storedSilent = Math.max(0, Number(c && c.audienceSilentSkipped) || 0);
  const storedPurchased = Math.max(0, Number(c && c.audiencePurchasedSkipped) || 0);
  const storedTotal = Math.max(0, Number(c && c.audienceSkipped) || 0);
  const smart = on ? Math.max(0, storedTotal - storedPurchased - storedSilent) : 0;
  let quiet = storedSilent;
  if (silent) {
    const n = silent.count === null || silent.count === undefined ? storedSilent : Math.max(0, Number(silent.count) || 0);
    quiet = silent.on ? n : 0;
  }
  const bought = purchased === null || purchased === undefined ? storedPurchased : Math.max(0, Number(purchased) || 0);
  return { smart, purchased: bought, silent: quiet };
};

// Fork (audience select, integrations AUDIENCE-SELECT-SPEC D1/D4; was the charity share,
// CHARITY-AUDIENCE-SPEC D2) -- the list's audience members OUTSIDE the campaign's Audience (the served
// `audience_excluded`, camelCased `audienceExcluded`; 0 for the whole list): never a skip (no red badge,
// no skip row), but the To send subtracts them. The page passes the campaign with the served fields, or
// -- while the form's audience or language differs from the saved one -- with the audience-preview's
// figures in their place (audienceSelect.mjs withPreview), so this reads ONE field either way.
export const audienceExcludedOf = (c) => Math.max(0, Number(c && c.audienceExcluded) || 0);

export const toSendOf = (c, on = true, silent = null, purchased = null) => {
  if (!c || c.audience === null || c.audience === undefined) {
    return null;
  }
  const total = Number(c.audience) || 0;
  const members = total - Math.min(total, audienceExcludedOf(c));
  const split = skipSplitOf(c, on, silent, purchased);
  const skipped = Math.min(members, split.smart + split.purchased + split.silent);
  return { count: members - skipped, skipped, total };
};

// The Audience's "N of M" (D5): N = its members of the list's audience, M = the list's audience. null
// when the server sent no audience.
export const audienceMembersOf = (c) => {
  if (!c || c.audience === null || c.audience === undefined) {
    return null;
  }
  const total = Number(c.audience) || 0;
  return { members: total - Math.min(total, audienceExcludedOf(c)), total };
};

// User 2026-11-29 -- the per-row counts under the box, one per skip reason, in the page's row order
// (Smart Sending, Unengaged 60d, Purchased) and right-aligned under the red badge. Each is the row's
// share of skipSplitOf, which follows the send-time precedence (Smart Sending, then purchased, then
// silent) -- every skipped person is in exactly one row, so the shown numbers add up to the badge.
// A number, or null (the page shows '—'): a switch off, or switched on over a stored off and not
// yet saved (Smart Sending: the server has not counted it; Unengaged 60d: while its live preview is
// in flight). `purchased` is null when the row does not apply (a promo step 2 or 3 with a Code and
// Purchase tags) -- the page hides that row. Counts only for a not-started broadcast (the badge's
// own states); `null` for every other campaign (no count column).
// `p` = { smartOn, silent, silentLoading, purchased, purchasedApplies } -- the page's arguments to
// audienceBox (`silent` is silentArg's { on, count }, `purchased` promoPurchased).
export const skipRowsOf = (c, p = {}) => {
  if (!c || !c.id || c.evergreen || !isNotStarted(c) || c.audience === null || c.audience === undefined) {
    return null;
  }
  const smartOn = p.smartOn !== false;
  const silent = p.silent || { on: c.silentSkip === true, count: null };
  const split = skipSplitOf(c, smartOn, silent, p.purchased);
  const smartCounted = smartOn && c.smartSending !== false;
  return {
    smart: smartCounted ? split.smart : null,
    silent: silent.on && !p.silentLoading ? split.silent : null,
    purchased: p.purchasedApplies ? split.purchased : null,
  };
};

// Fork (60-day opens, D4) -- whether the toggle is on as the page reads it: the server's effective
// top-level field (`silent_skip`, camelCased to `silentSkip`), off when absent. Never read from attribs.
export const silentSkipOf = (c) => !!(c && c.silentSkip === true);

// The owned-key fold for `attribs.silent_skip`: on writes `silent_skip: true`, off removes the key;
// either way the camelCased `silentSkip` junk key is removed. Returns a new object; attribs may be null.
export const foldSilentSkip = (attribs, on) => {
  const out = { ...(attribs || {}) };
  delete out.silent_skip;
  delete out.silentSkip;
  if (on) {
    out.silent_skip = true;
  }
  return out;
};

// D4 -- a clone never carries the toggle: the copied attribs without `silent_skip` / `silentSkip`, so
// every new campaign, cloned or not, starts off. A new object; null stays null.
// Fork (audience select, integrations AUDIENCE-SELECT-SPEC D5; CHARITY-AUDIENCE-SPEC D2's rule) -- a
// clone DOES carry `audience` (the per-language campaigns are clones; a carried audience errs toward
// sending to fewer), so it is deliberately not dropped here.
// Fork (promo series, integrations PROMO-SERIES-SPEC D1) -- nor the promo Step: Code and Purchase
// tags carry over, the Step is blank on every clone (`promo_step` / `promoStep` dropped).
export const cloneAttribs = (attribs) => {
  if (!attribs) {
    return attribs;
  }
  const out = { ...attribs };
  delete out.silent_skip;
  delete out.silentSkip;
  delete out.promo_step;
  delete out.promoStep;
  // Fork (integrations LANGUAGE-CLONE-CLEANUP-SPEC D2) -- `lang_clone.media` lists the images Create
  // drafts made for THAT draft, which its delete may remove; a copy keeps the rest of the record but
  // never the list, so a never-sent copy cannot delete images its sent original put in inboxes.
  if (out.lang_clone && typeof out.lang_clone === 'object' && 'media' in out.lang_clone) {
    const rest = { ...out.lang_clone };
    delete rest.media;
    out.lang_clone = rest;
  }
  return out;
};

// Fork (smart sending, SMART-SENDING-SPEC D4/D5; Stage 4 R1) -- whether Smart Sending is on for a
// campaign as the page reads it: the server's effective top-level field (`smart_sending`, which the
// API client camelCases to `smartSending`), true when absent. NEVER read from `attribs`: it holds
// only an explicit `false`, never the effective value. (Since ATTRIBS-CASE-SPEC the campaign reads
// keep nested attribs keys verbatim; a `smartSending` key is only legacy junk on an older row.)
export const smartSendingOf = (c) => !(c && c.smartSending === false);

// The owned-key fold for `attribs.smart_sending` (Stage 4 R1): `off` writes `smart_sending: false`,
// otherwise the key is omitted (on). Either way BOTH the stored key and the camelCased `smartSending`
// a round-tripped attribs JSON may carry are removed first, so the junk key can never be posted.
// Returns a new object; `attribs` may be null.
export const foldSmartSending = (attribs, off) => {
  const out = { ...(attribs || {}) };
  delete out.smart_sending;
  delete out.smartSending;
  if (off) {
    out.smart_sending = false;
  }
  return out;
};

export const audienceBox = (c, on = true, silent = null, purchased = null) => {
  if (!c || !c.id) {
    return null;
  }
  if (!c.evergreen && isNotStarted(c)) {
    const ts = toSendOf(c, on, silent, purchased);
    if (!ts) {
      return null;
    }
    return {
      kind: 'audience',
      tone: ts.count > 0 ? 'success' : 'danger',
      count: ts.count,
      noLang: Number(c.audienceNoLang) || 0,
      skipped: ts.skipped,
      total: ts.total,
    };
  }
  const count = Number(c.sent) || 0;
  if (isDone(c)) {
    return {
      kind: 'sent', tone: 'grey', count, noLang: 0,
    };
  }
  // An evergreen keeps a per-recipient send record, so its sent count splits too (server
  // fields `sent_en` / `sent_no_lang`, English evergreens only, both counted from the same
  // rows); a broadcast's does not. `en` is carried rather than derived because
  // campaigns.sent is a separate counter that need not equal the recorded rows.
  const evergreen = !!c.evergreen;
  return {
    kind: 'sending',
    tone: 'info',
    count,
    noLang: evergreen ? (Number(c.sentNoLang) || 0) : 0,
    en: evergreen ? (Number(c.sentEn) || 0) : null,
  };
};

// Whether the count's hover text carries the EN+ split ("n en + m no language") -- an
// English audience (or an English evergreen's sends) with at least one no-language row,
// exactly the Lists grid's rule. Used by the Campaign page box and the Campaigns list's
// To send stat.
export const hasEnSplit = (lang, kind, noLang) => (kind === 'audience' || kind === 'sending')
  && (lang || '').toLowerCase() === SEND_LANG_EN && (Number(noLang) || 0) > 0;

// The two numbers of that split. An audience splits its own count (en = count - noLang, the
// Lists grid's arithmetic; the query guarantees noLang <= count); an evergreen's sends carry
// their English share explicitly. Never negative.
export const enSplit = (count, noLang, en) => {
  const none = Math.max(0, Number(noLang) || 0);
  const e = en === null || en === undefined ? (Number(count) || 0) - none : Number(en) || 0;
  return { en: Math.max(0, e), none };
};
