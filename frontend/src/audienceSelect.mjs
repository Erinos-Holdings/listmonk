// Fork (audience select, integrations listmonk/AUDIENCE-SELECT-SPEC D1/D4/D5). The pure half of the
// campaign page's List + Audience row and of the Send display's preview decision. The .vue file only
// binds. The server is the control (validateCampaignFields refuses an unknown audience; the gate
// campaign_audience_key decides where one applies); this is the mirror. Tested by
// audienceSelect.test.mjs.
//
// The audience registry reaches the page from the server config (`serverConfig.audiences`, the Go
// models.Audiences: [{key, label}] with `label` an i18n key) -- never a JS copy of the keys.

// The whole list -- the absent attrib, and the preview's '' override.
export const WHOLE_LIST = '';

// audienceOptions is the Audience dropdown: `Whole list` first, then the registry's audiences in
// registry order. Each {key, labelKey}. A malformed registry row is skipped.
export function audienceOptions(registry) {
  const rows = Array.isArray(registry) ? registry : [];
  return [{ key: WHOLE_LIST, labelKey: 'campaigns.audienceWhole' }].concat(
    rows.filter((r) => r && typeof r.key === 'string' && r.key !== '' && typeof r.label === 'string')
      .map((r) => ({ key: r.key, labelKey: r.label })),
  );
}

// audienceLabelKey is the i18n key naming `key` (the Campaigns list's hover); null for the whole list
// or a key the registry does not hold.
export function audienceLabelKey(registry, key) {
  if (!key) {
    return null;
  }
  const row = (Array.isArray(registry) ? registry : []).find((r) => r && r.key === key);
  return row ? row.label : null;
}

// audienceFormOf is the form's Audience value from a served campaign (the ONE load helper, used by
// every site that loads a campaign into the form): the served effective key (`audience_key`,
// camelCased `audienceKey`), else the whole list. Stage 4 R2 -- the one exception: on an evergreen or
// opt-in campaign (the HIDDEN case -- the gate answers null there) the stored `attribs.audience` is
// the value, so switching Automation off shows, and saves, the stored pick instead of dropping it. A
// regular broadcast never reads attribs (the served key is the gate's answer).
export const audienceFormOf = (c) => {
  if (!c) {
    return WHOLE_LIST;
  }
  if (typeof c.audienceKey === 'string' && c.audienceKey) {
    return c.audienceKey;
  }
  const hidden = c.evergreen === true || c.type === 'optin';
  const stored = c.attribs && c.attribs.audience;
  return hidden && typeof stored === 'string' && stored ? stored : WHOLE_LIST;
};

// sendDisplayState (Stage 4 R1) -- what the Send display may show: 'served' (no preview wanted -- the
// form equals the save), 'preview' (the preview for the current key has answered), else 'loading'
// (wanted, in flight) or 'failed' (wanted, absent and not loading). Only 'served' and 'preview' carry
// figures; while wanted and absent the display shows no figure (pendingMark), never the saved
// figures under the form's language or audience.
export function sendDisplayState({
  previewKey, previewFor, preview, loading,
}) {
  if (!previewKey) {
    return 'served';
  }
  if (previewFor === previewKey && preview) {
    return 'preview';
  }
  return loading ? 'loading' : 'failed';
}

// pendingMark is the mark shown instead of a figure: '…' while loading, '—' after a failure, null
// when a figure may be shown.
export function pendingMark(state) {
  if (state === 'loading') {
    return '…';
  }
  if (state === 'failed') {
    return '—';
  }
  return null;
}

// audienceSaveKey (D5) is the key the save writes: the form's pick where the Audience shows; a hidden
// Audience (Automation on, an opt-in campaign) saves the stored value unchanged.
export function audienceSaveKey({ shown, formKey, storedKey }) {
  return shown ? (formKey || WHOLE_LIST) : (storedKey || WHOLE_LIST);
}

// foldAudience is the owned-key fold for `attribs.audience`: a key writes `audience: key`, the whole
// list removes it; either way the retired `charity_audience` and every camelCased junk key are removed
// (the API refuses `charity_audience`). A new object; attribs may be null.
export function foldAudience(attribs, key) {
  const out = { ...(attribs || {}) };
  delete out.audience;
  delete out.charity_audience;
  delete out.charityAudience;
  delete out.audienceKey;
  if (key) {
    out.audience = key;
  }
  return out;
}

// previewQueryOf (D4, A11) decides whether the Send display needs the audience preview: null when the
// form's audience and language equal the saved ones (the served fields are current), else the
// override query {audience, lang?}. `lang` is sent only when it is a campaign language (`langs`, the
// page's langs.js CAMPAIGN_LANGS codes -- the server refuses '': an opt-in campaign's "All" over a
// stored language keeps the served figures, a stated limit of D4); the audience always ('' = the
// whole list).
export function previewQueryOf({ form, saved, langs }) {
  const LANG_CODES = Array.isArray(langs) ? langs : [];
  const f = form || {};
  const s = saved || {};
  const fAud = f.audience || WHOLE_LIST;
  const sAud = s.audience || WHOLE_LIST;
  const fLang = f.lang || '';
  const sLang = s.lang || '';
  const langDiffers = fLang !== sLang && LANG_CODES.includes(fLang);
  if (fAud === sAud && !langDiffers) {
    return null;
  }
  const q = { audience: fAud };
  if (LANG_CODES.includes(fLang)) {
    q.lang = fLang;
  }
  return q;
}

// previewKeyOf is a stable string for a preview query over a saved campaign (the watcher's key): the
// campaign id, its stored update time and the query; null = no preview.
export function previewKeyOf(c, q) {
  if (!q || !c || !c.id) {
    return null;
  }
  return `${c.id}:${c.updatedAt || ''}:${q.audience}:${q.lang || ''}`;
}

// withPreview (D4) is the campaign as the Send display reads it: the served object, or -- with an
// audience-preview response -- the same object with the preview's figures in the served fields'
// places, so audience-box.mjs reads one shape either way.
export function withPreview(c, pv) {
  if (!c || !pv) {
    return c;
  }
  const n = (v) => Math.max(0, Number(v) || 0);
  return {
    ...c,
    audience: n(pv.total),
    audienceNoLang: n(pv.no_lang),
    audienceKey: typeof pv.audience_key === 'string' ? pv.audience_key : null,
    audienceExcluded: n(pv.audience_excluded),
    audienceSkipped: n(pv.skipped),
    audiencePurchasedSkipped: n(pv.purchased_skipped),
    audienceSilentSkipped: n(pv.silent_skipped),
  };
}

// audienceHelperOf (D5) is the line under the Audience: {saveFirst: true} on a new, unsaved campaign
// ("Save to see the count"), null for the whole list or no count, else {members, total} -- the list's
// audience members in the Audience ("N of M on this list"). `c` is the campaign as the Send display
// reads it (withPreview).
export function audienceHelperOf({ isNew, formKey, c }) {
  if (!formKey) {
    return null;
  }
  if (isNew) {
    return { saveFirst: true };
  }
  if (!c || c.audience === null || c.audience === undefined) {
    return null;
  }
  const total = Math.max(0, Number(c.audience) || 0);
  const out = Math.min(total, Math.max(0, Number(c.audienceExcluded) || 0));
  return { members: total - out, total };
}

// listSelectOptions is the List dropdown's options: the choices (system lists already filtered,
// campaignListUx.mjs campaignListChoices) plus any selected list they lack -- a saved or prefilled
// hidden list stays shown and selected (CAMPAIGN-LISTS-SPEC D3), first.
export function listSelectOptions(choices, selected) {
  const ch = Array.isArray(choices) ? choices : [];
  const sel = (Array.isArray(selected) ? selected : []).filter((l) => l && !ch.some((c) => c.id === l.id));
  return sel.concat(ch);
}

// listPick turns the dropdown's picked id into the selection (one list; none for an unknown id).
export function listPick(options, id) {
  const row = (Array.isArray(options) ? options : []).find((o) => o && o.id === Number(id));
  return row ? [row] : [];
}

// latest (A11) -- the last request wins: each start() returns a token; only the newest token is
// current, so a slower earlier answer never overwrites a later one.
export function latest() {
  let n = 0;
  return {
    start() {
      n += 1;
      return n;
    },
    isCurrent(token) {
      return token === n;
    },
  };
}
