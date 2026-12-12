// Fork (integrations listmonk/IMPORT-SHEET-SPEC D11) -- the Import page's sheet-import decisions,
// pure so node --test can pin them: the form's defaults (Confirmed is the page's status default;
// the server's stays unconfirmed), the request params (no overwrite and no merge field exist on
// the sheet routes), when a shown preview is stale, and the preview's summary rows and warnings.
// Run: node --test src/importSheet.test.mjs.

export const MODE_SUBSCRIBE = 'subscribe';
export const MODE_BLOCKLIST = 'blocklist';

// The status a mode starts with: Confirmed in subscribe mode (on load, after a reset and whenever
// the mode returns to Subscribe); blocklist mode has one value.
export function defaultStatus(mode) {
  return mode === MODE_BLOCKLIST ? 'unsubscribed' : 'confirmed';
}

// A fresh form: on load and after a reset.
export function freshForm() {
  return {
    mode: MODE_SUBSCRIBE,
    subStatus: defaultStatus(MODE_SUBSCRIBE),
    lists: [],
    // Fork (evergreen) -- imported people are not new; default ON.
    backfill: true,
    file: null,
  };
}

function fileKey(file) {
  if (!file) {
    return '';
  }
  return [file.name, file.size, file.lastModified].join(':');
}

// The identity of what a preview was made for. A preview whose key differs from the form's
// current key is stale and is discarded (mode, status, lists, the not-new switch, the file).
export function previewKey(form) {
  const ids = (form.lists || []).map((l) => (typeof l === 'object' ? l.id : l)).sort((a, b) => a - b);
  return JSON.stringify([form.mode, form.subStatus, form.mode === MODE_SUBSCRIBE ? ids : [], !!form.backfill, fileKey(form.file)]);
}

export function isPreviewStale(shown, form) {
  return !shown || !shown.preview || shown.key !== previewKey(form);
}

// The sheet routes' params: mode, subscription_status, lists, backfill -- nothing else.
export function sheetParams(form) {
  const subscribe = form.mode === MODE_SUBSCRIBE;
  return {
    mode: form.mode,
    subscription_status: subscribe ? form.subStatus : defaultStatus(MODE_BLOCKLIST),
    lists: subscribe ? (form.lists || []).map((l) => (typeof l === 'object' ? l.id : l)) : [],
    backfill: subscribe ? !!form.backfill : false,
  };
}

// Preview is possible once there is a file and, in subscribe mode, at least one list.
export function canPreview(form) {
  return !!form.file && (form.mode !== MODE_SUBSCRIBE || (form.lists || []).length > 0);
}

// Confirm is possible for a current preview with at least one subscriber.
export function canConfirm(shown, form) {
  return !isPreviewStale(shown, form) && shown.preview.subscribers > 0;
}

function languagesText(langs) {
  const keys = Object.keys(langs || {}).filter((k) => k !== 'none').sort();
  const parts = keys.map((k) => `${k.toUpperCase()} ${langs[k]}`);
  if (langs && langs.none) {
    parts.push(`none ${langs.none}`);
  }
  return parts.join(', ');
}

// The summary table's rows, in order: { key (i18n label), value, warn }. A count the server
// omitted (a brand-scoped preview carries no new / existing / blocklisted) gets no row.
export function summaryRows(p) {
  const rows = [];
  const add = (key, value, warn = false) => {
    if (value !== undefined && value !== null) {
      rows.push({ key, value, warn });
    }
  };
  add('import.sheet.rows', p.rows);
  add('import.sheet.subscribers', p.subscribers);
  if (p.mode === MODE_BLOCKLIST) {
    add('import.sheet.willBlocklist', p.will_blocklist);
    add('import.sheet.alreadyBlocklisted', p.already_blocklisted);
  } else {
    add('import.sheet.new', p.new);
    add('import.sheet.existing', p.existing);
    add('import.sheet.blocklisted', p.blocklisted, p.blocklisted > 0);
    add('import.sheet.blankNames', p.blank_names);
    add('import.sheet.willFillName', p.will_fill_name);
    add('import.sheet.willFillLang', p.will_fill_lang);
    add('import.sheet.languages', languagesText(p.languages));
  }
  add('import.sheet.encoding', p.encoding, p.encoding !== 'utf-8');
  add('import.sheet.delimiter', p.delimiter);
  return rows;
}

// One row per selected list (subscribe mode): its name and the three counts.
export function listRows(p) {
  if (p.mode === MODE_BLOCKLIST) {
    return [];
  }
  return (p.lists || []).map((l) => ({
    id: l.id, name: l.name, already: l.already, willAdd: l.will_add, skippedOptout: l.skipped_optout,
  }));
}

// The warnings shown above Confirm, never buried in a log: { key, params, items }.
export function warnings(p) {
  const out = [];
  const unrec = p.unrecognised_langs || [];
  if (unrec.length) {
    out.push({
      key: 'import.sheet.warnUnrecognised',
      params: { num: unrec.reduce((n, u) => n + u.count, 0) },
      items: unrec.map((u) => `"${u.value}" × ${u.count}`),
    });
  }
  if (p.skipped_total > 0) {
    out.push({
      key: 'import.sheet.warnSkipped',
      params: { num: p.skipped_total },
      items: (p.skipped || []).map((s) => `${s.row}: ${s.email || '—'} (${s.reason})`),
    });
  }
  if (p.duplicate_rows > 0) {
    out.push({
      key: 'import.sheet.warnDuplicates',
      params: { num: p.duplicate_rows },
      items: (p.duplicates || []).map((d) => `${d.email}: ${d.rows.join(', ')}`),
    });
  }
  listRows(p).filter((l) => l.skippedOptout > 0).forEach((l) => {
    out.push({ key: 'import.sheet.warnOptout', params: { num: l.skippedOptout, list: l.name }, items: [] });
  });
  if (p.mode !== MODE_BLOCKLIST && p.blocklisted > 0) {
    out.push({ key: 'import.sheet.warnBlocklisted', params: { num: p.blocklisted }, items: [] });
  }
  return out;
}
