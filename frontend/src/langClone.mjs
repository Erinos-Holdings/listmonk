// Fork (integrations listmonk/LANGUAGE-CLONE-BUTTON-SPEC B8) -- the pure helpers of the Clone
// dialog's Language clone choice. The row glyph asks cloneEntry; the dialog lays out what
// trackerView, dialogState and tickableLangs decide. Every rule the engine enforces is enforced
// again by the review Lambda (checkPairing refuses a blocking slot before any model call): the
// dialog's blocking rule is a convenience only (B5). Tested by langClone.test.mjs.

export const CLONE_PERMISSION = 'campaigns:lang_clone';

// The four languages a language clone builds (models.CampaignLangs minus en), in dialog order.
export const CLONE_LANGS = Object.freeze(['es', 'fr', 'de', 'it']);

// The tracker's slot states (the pairing check's own words, B5), each with its i18n key.
export const SLOT_STATES = Object.freeze({
  matched: 'campaigns.langClone.state.matched',
  wrong_size: 'campaigns.langClone.state.wrongSize',
  different_picture: 'campaigns.langClone.state.differentPicture',
  two_files: 'campaigns.langClone.state.twoFiles',
  outside_envelope: 'campaigns.langClone.state.outsideEnvelope',
  empty: 'campaigns.langClone.state.empty',
});

// States that block Run trial whatever placed the file. A wrong size blocks only when the file was
// assigned to the slot (a file placed by its number at the wrong size is shown and ignored).
export const BLOCKING_STATES = Object.freeze(['different_picture', 'two_files', 'outside_envelope']);

const LIVE_KINDS = ['Text', 'Heading', 'Button'];

const langOf = (row) => {
  const a = row && row.attribs;
  const l = a && typeof a.lang === 'string' ? a.lang.trim() : '';
  return l;
};

// A campaign row (never a group row) that is a visual campaign in English or with no language. A
// member row of a set qualifies: an English campaign with one version already is a member.
export function langCloneable(row) {
  if (!row || typeof row !== 'object' || row.group === true) {
    return false;
  }
  const type = row.contentType !== undefined ? row.contentType : row.content_type;
  if (type !== 'visual') {
    return false;
  }
  const l = langOf(row);
  return l === '' || l === 'en';
}

// What the row's Clone glyph opens: 'dialog' (Standard clone / Language clone) only for a person
// holding campaigns:lang_clone on a cloneable row; 'prompt' (today's name prompt) otherwise.
export function cloneEntry(row, can) {
  const allowed = typeof can === 'function' && !!can(CLONE_PERMISSION);
  return allowed && langCloneable(row) ? 'dialog' : 'prompt';
}

// Whether one Image row blocks the trial.
export function rowBlocks(row) {
  if (!row || row.kind !== 'Image') {
    return false;
  }
  if (BLOCKING_STATES.includes(row.state)) {
    return true;
  }
  return row.state === 'wrong_size' && !!(row.file && row.file.assigned);
}

// The tracker's view of a check answer: every row in the email's order (Image rows numbered as the
// check numbered them, Text / Heading / Button rows as thin rows), the matched count, the stored
// files, the unmatched files, and whether anything blocks (with the reasons, as text).
export function trackerView(check) {
  const c = check && typeof check === 'object' ? check : {};
  const rows = (Array.isArray(c.rows) ? c.rows : []).filter((r) => r && (r.kind === 'Image' || LIVE_KINDS.includes(r.kind)));
  const images = rows.filter((r) => r.kind === 'Image');
  const problems = (Array.isArray(c.problems) ? c.problems : []).map(String);
  const blockedRows = images.filter(rowBlocks);
  const matched = typeof c.matched === 'number' ? c.matched : images.filter((r) => r.state === 'matched').length;
  return {
    rows: rows.map((r) => (r.kind === 'Image'
      ? {
        ...r, live: false, blocks: rowBlocks(r), stateKey: SLOT_STATES[r.state] || SLOT_STATES.empty,
      }
      : { ...r, live: true, blocks: false })),
    matched,
    images: typeof c.images === 'number' ? c.images : images.length,
    files: Array.isArray(c.files) ? c.files : [],
    unmatched: Array.isArray(c.unmatched) ? c.unmatched : [],
    problems,
    blocks: problems.length > 0 || blockedRows.length > 0,
    blockedSlots: blockedRows.map((r) => r.n),
  };
}

// Run trial waits for every Image row to be matched or ticked "no text on this image" (noText: the
// ticked block ids). Returns the open slots' numbers: empty = ready. A tick counts only on a row
// that is neither matched nor blocking; a blocking row is trackerView's `blocks`, not this list.
// A convenience only: an image ticked in error is still refused by the trial ("needs a blank").
export function openSlots(view, noText) {
  const ticked = new Set((Array.isArray(noText) ? noText : []).map(String));
  return ((view && view.rows) || [])
    .filter((r) => !r.live && r.state !== 'matched' && !r.blocks && !ticked.has(String(r.blockId)))
    .map((r) => r.n);
}

// Whether a row offers the "no text" tick: an Image row with nothing usable on it.
export function noTextTickable(row) {
  return !!row && !row.live && row.state !== 'matched' && !row.blocks;
}

// A running trial's completion, from the function's progress line and the languages asked for.
// Each step has a weight for how long it usually takes (the image read and the per-language work
// are most of a run); pct is the weight of the steps already finished, so it is 0 while the first
// step runs and never 100 while anything runs. null when the line or the languages are unknown.
const TRIAL_STEPS = Object.freeze([
  ['starting', 2], ['reading the campaign', 3], ['reading the images', 15], ['matching the type', 10], ['reading the glossary', 2],
]);
const TRANSLATE_WEIGHT = 7;
const FIT_WEIGHT = 10;

export function trialProgress(progress, langs) {
  const ls = Array.isArray(langs) ? langs : [];
  if (typeof progress !== 'string' || !ls.length) {
    return null;
  }
  const steps = TRIAL_STEPS.map((s) => s.slice());
  ls.forEach((l) => steps.push([`translating ${l}`, TRANSLATE_WEIGHT], [`fitting ${l}`, FIT_WEIGHT]));
  const i = steps.findIndex((s) => s[0] === progress.trim());
  if (i < 0) {
    return null;
  }
  const total = steps.reduce((a, s) => a + s[1], 0);
  const done = steps.slice(0, i).reduce((a, s) => a + s[1], 0);
  return { pct: Math.round((done / total) * 100) };
}

// Create drafts' completion, from the function's "created N of M" line. null when it is not that.
export function createProgress(progress) {
  const m = typeof progress === 'string' ? progress.match(/^created (\d+) of (\d+)$/) : null;
  if (!m || Number(m[2]) < 1) {
    return null;
  }
  const n = Math.min(Number(m[1]), Number(m[2]));
  return { n, total: Number(m[2]) };
}

// Whether a drag carries files (a link dragged from a web page, such as the Box website, does not).
export function dragHasFiles(ev) {
  const t = ev && ev.dataTransfer && ev.dataTransfer.types;
  return !!t && Array.from(t).includes('Files');
}

// The languages the trial may be asked for: the four, minus those that already have a version.
export function tickableLangs(check, langs = CLONE_LANGS) {
  const existing = new Set(((check && check.langs && check.langs.existing) || []).map(String));
  return langs.map((lang) => ({ lang, exists: existing.has(lang), tickable: !existing.has(lang) }));
}

// The dialog's step from a status answer (null = no job): 'choose' (step 1), 'trial' (running),
// 'report' (ready: steps 2 and 3), 'failed'.
export function dialogState(status) {
  if (!status || typeof status !== 'object' || !status.jobId) {
    return { step: 'choose', polling: false };
  }
  const s = status.state;
  if (s === 'running') {
    return { step: 'trial', polling: true };
  }
  if (s === 'creating') {
    return { step: 'report', polling: true };
  }
  if (s === 'failed') {
    return { step: 'failed', polling: false };
  }
  return { step: 'report', polling: false };
}

// A job's languages for step 3: each built language not yet created by this job can be ticked; a
// created language carries its draft id; a create failure its message. Refused / skipped languages
// carry their reason and cannot be confirmed.
export function confirmLangs(status) {
  const report = (status && status.report) || {};
  const created = Array.isArray(status && status.created) ? status.created : [];
  const seen = new Set();
  return (Array.isArray(report.languages) ? report.languages : []).filter((l) => {
    if (!l || seen.has(l.lang)) {
      return false;
    }
    seen.add(l.lang);
    return true;
  }).map((l) => {
    const done = created.filter((c) => c && c.lang === l.lang);
    const ok = done.find((c) => typeof c.campaignId === 'number');
    const failed = done.find((c) => c.error);
    return {
      lang: l.lang,
      status: l.status,
      reason: l.reason || '',
      campaignId: ok ? ok.campaignId : null,
      error: !ok && failed ? String(failed.error) : '',
      confirmable: l.status === 'built' && !ok && !failed,
    };
  });
}

// Integrations LANGUAGE-CLONE-CLEANUP-SPEC D6 -- the drafts "Close & Inspect drafts" offers: exactly
// this trial's created drafts (confirmLangs rows carrying a campaignId), never the English source;
// none for a failed or uncreated language. `seen` (stage 4 S4-1) is the ids that already existed when
// this opening of the dialog first read the job: they are left out, so the button offers only drafts
// created in THIS opening -- an id the page does not show is then really new (never an inspected
// draft filtered off the page, never a draft deleted since).
export function createdDraftIds(rows, seen = []) {
  const old = new Set(Array.isArray(seen) ? seen : []);
  return (Array.isArray(rows) ? rows : []).filter((r) => r && Number.isInteger(r.campaignId) && r.campaignId > 0)
    .map((r) => r.campaignId).filter((id) => !old.has(id));
}

// D6 -- the button shows when the trial result step is showing, AI-Inspect is on, the job is not
// creating, and at least one draft of this trial exists.
export function showCloseInspect({
  step, reviewEnabled, creating, draftIds,
} = {}) {
  return step === 'report' && !!reviewEnabled && !creating && Array.isArray(draftIds) && draftIds.length > 0;
}

// The job image a language's preview is (B6: one stacked full-campaign image per language).
export function previewOf(status, lang) {
  const imgs = Array.isArray(status && status.images) ? status.images : [];
  const p = imgs.find((i) => i && i.kind === 'preview' && i.lang === lang);
  return p ? p.name : null;
}

// The fork's two image routes (B2): bytes, behind the person's access to the campaign.
export function thumbUrl(root, campaignId, fileId) {
  return `${String(root || '').replace(/\/+$/, '')}/api/campaigns/${campaignId}/lang-clone/blanks/${encodeURIComponent(fileId)}/thumb`;
}

export function jobImageUrl(root, campaignId, jobId, name) {
  return `${String(root || '').replace(/\/+$/, '')}/api/campaigns/${campaignId}/lang-clone/${encodeURIComponent(jobId)}/images/${encodeURIComponent(name)}`;
}

// An error's text for the dialog: the fork's message (a refusal carries the engine's words), else
// the HTTP status.
export function errorText(e) {
  const r = e && e.response;
  if (r && r.data && typeof r.data.message === 'string' && r.data.message) {
    return r.data.message;
  }
  if (r && r.status) {
    return `HTTP ${r.status}`;
  }
  return e && e.message ? String(e.message) : 'error';
}
