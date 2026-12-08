// Fork (documentation call-outs, integrations listmonk/DOC-CALLOUTS-SPEC D8, D11, D12). The Call-outs tab's
// pure rules: whether the tab shows, the scope line, the View filter (incl. Published) and its counts, the contents' per-group counts
// and current group, the Publish button, who sees the controls, and the history lines. No Vue, no DOM; tested by
// docCallouts.test.mjs. The server (cmd/docs_callouts.go) decides every state; this file only reads
// GET /api/docs/callouts.
import { formatMountain } from './mountainTime.mjs'; // eslint-disable-line import/extensions

// The tab's address: /documentation/callouts (a reserved slug -- no docs page may take it).
export const CALLOUTS_SLUG = 'callouts';

// The View filter, in button order; Needs attention is the default (D8). D12: Published after All --
// All is every ACTIVE call-out; Published lists the GET's `published`, read-only for everyone.
export const VIEWS = Object.freeze(['needs', 'accepted', 'modify', 'all', 'published']);
export const PUBLISHED_VIEW = 'published';
export const DEFAULT_VIEW = 'needs';
// The choice stays in the browser tab (sessionStorage), like the docs page state.
export const VIEW_PREF = 'docs.calloutsView';

const STATE_OF_VIEW = Object.freeze({ needs: 'needs-attention', accepted: 'accepted', modify: 'modify' });

// D8: the tab shows only while something is left to adjudicate (counts.total − counts.published > 0).
export function tabShown(counts) {
  if (!counts) {
    return false;
  }
  return (Number(counts.total) || 0) - (Number(counts.published) || 0) > 0;
}

// A stored view, or the default for anything else.
export function initialView(stored) {
  return VIEWS.includes(stored) ? stored : DEFAULT_VIEW;
}

// Each view's count, from the GET's counts: All is every call-out not yet published (active);
// Published is the published count (D12).
export function viewCounts(counts) {
  const c = counts || {};
  const n = (k) => Number(c[k]) || 0;
  return {
    needs: n('needs_attention'),
    accepted: n('accepted'),
    modify: n('modify'),
    all: n('total') - n('published'),
    published: n('published'),
  };
}

// D12: the scope line's numbers -- active (total − published) call-outs, then needs attention,
// accepted and awaiting us; "published" is not on the line.
export function scopeCounts(counts) {
  const v = viewCounts(counts);
  return {
    total: v.all, needs: v.needs, accepted: v.accepted, modify: v.modify,
  };
}

// Whether an ACTIVE entry is in a view (no active entry is in the Published view).
export function inView(entry, view) {
  if (view === PUBLISHED_VIEW) {
    return false;
  }
  return view === 'all' || entry.state === STATE_OF_VIEW[view];
}

// The entries of a view, in registry (GET) order: the active entries the view admits, or for the
// Published view the GET's `published` items.
export function filterEntries(entries, view, published) {
  if (view === PUBLISHED_VIEW) {
    return [...(published || [])];
  }
  return (entries || []).filter((e) => inView(e, view));
}

// The contents: one row per group in registry order, with the group's needs-attention count and its
// total (every ACTIVE entry of the group -- D12: the counts stay active-only) and whether the
// current view shows any of its entries (a group with none still lists, greyed; in the Published
// view, a group with no published entry).
export function groupContents(groups, entries, view, published) {
  const shownEntries = filterEntries(entries, view, published);
  return (groups || []).map((g) => {
    const own = (entries || []).filter((e) => e.group === g.key);
    return {
      key: g.key,
      title: g.title,
      anchor: `group-${g.key}`,
      needs: own.filter((e) => e.state === 'needs-attention').length,
      total: own.length,
      shown: shownEntries.some((e) => e.group === g.key),
    };
  });
}

// D11: the contents column's current group -- the last group whose heading has scrolled past the
// pane's top (top ≤ paneTop), else the first. `tops` are the shown groups' heading offsets inside the
// pane's scroll, in order; the answer is an index into them (-1 when there is none).
export function currentGroup(tops, paneTop) {
  const list = tops || [];
  if (!list.length) {
    return -1;
  }
  let at = 0;
  list.forEach((t, i) => {
    if (t <= paneTop) {
      at = i;
    }
  });
  return at;
}

// The queued (accepted, not yet published) entries: what Publish sends, and what its confirmation
// lists.
export function queued(entries) {
  return (entries || []).filter((e) => e.state === 'accepted');
}

// The publish body: what the confirmation showed.
export function publishItems(entries) {
  return queued(entries).map((e) => ({ key: e.key, hash: e.hash }));
}

// D8: the Publish button is disabled at 0.
export function publishDisabled(counts) {
  return viewCounts(counts).accepted === 0;
}

// D8: controls (and the Publish button) only for a decider -- the server's can_decide.
export function showControls(view) {
  return !!(view && view.can_decide === true);
}

// D12: an entry's controls (toggle, Undo, comment box) -- a decider's, and never in the Published
// view (read-only for everyone).
export function entryControls(data, view) {
  return showControls(data) && view !== PUBLISHED_VIEW;
}

// The note a Modify or a comment carries: non-empty after trimming, at most 2,000 characters.
export const NOTE_MAX = 2000;
export function noteReady(note) {
  const n = (note || '').trim();
  return n.length > 0 && [...n].length <= NOTE_MAX;
}

// D6: the history lines in the server's order (newest first; the server builds it, the client never
// re-sorts), each { key, params, date, earlier, line }: an i18n key with its params for an event,
// the registry's own line for a registry entry. Dates are US Mountain.
export function historyLines(history) {
  return (history || []).map((h) => {
    if (h.kind !== 'event') {
      return {
        key: null, params: {}, line: h.line, date: h.date, earlier: false,
      };
    }
    const params = { name: h.user_name || '', note: h.note || '' };
    const key = {
      accept: 'callouts.logAccept',
      unaccept: 'callouts.logUnaccept',
      modify: 'callouts.logModify',
      comment: 'callouts.logComment',
      publish: 'callouts.logPublish',
    }[h.action] || null;
    return {
      key, params, line: null, date: formatMountain(h.at), earlier: !!h.earlier,
    };
  });
}

// A page's name: the roster label when the page is on it (the caller passes the translated label),
// else the page's own title from the server.
export function pageName(entry, label) {
  return label || entry.page_name || entry.page;
}
