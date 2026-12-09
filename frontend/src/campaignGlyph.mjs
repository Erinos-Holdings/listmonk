// Fork (campaign review, integrations LIST-START-GLYPH-SPEC D3) -- which start-side glyph a
// Campaigns list row shows. With the review gate on, a draft/paused non-optin row shows its
// ordinary Start/Resume/Schedule glyph only when the server marked it review_passed === true AND the
// user may send; otherwise no start-side glyph (the page shows the disabled placeholder). The
// server gate stays the control (D4): a true here is a courtesy, the status PUT re-evaluates.
// Integrations CAMPAIGN-INSPECT-ROW-SPEC D6: the Inspect glyph is no longer a start-side glyph --
// every non-optin row shows it beside this slot while the gate is on (inspectClick, below).
//
// row: { status, type, send_at, review_passed } -- snake_case; the view maps its camelCased row.
// Returns 'start' | 'resume' | 'schedule' | 'none'.

function ungated(row, canSend) {
  if (!canSend) return 'none';
  if (row.status === 'draft') return row.send_at ? 'schedule' : 'start';
  if (row.status === 'paused') return 'resume';
  return 'none';
}

// The review gate applies to the row: gate on, not opt-in, draft or paused. Shared with the
// Campaigns page's group actions (integrations CAMPAIGN-GROUP-ACTIONS-SPEC §1 "Gated").
export function isGated(row, reviewEnabled) {
  return !!reviewEnabled && row.type !== 'optin'
    && (row.status === 'draft' || row.status === 'paused');
}

export function listGlyph(row, reviewEnabled, canSend) {
  const gated = isGated(row, reviewEnabled);
  if (!gated) return ungated(row, canSend);
  if (row.review_passed === true && canSend) return ungated(row, canSend);
  return 'none';
}

// --- Integrations CAMPAIGN-INSPECT-ROW-SPEC ---------------------------------------------------------

// D2 -- the displayed inspection states, one table: each state's Buefy type (colour), its
// non-colour mark (`spinner: true` draws the spinner in place of a text mark) and its i18n label,
// used as both the hover and the aria-label. The blocked label takes {n}, the blocker count.
export const INSPECT_STATES = Object.freeze({
  passed: Object.freeze({ type: 'is-success', mark: '✓', label: 'campaigns.inspect.state.passed' }),
  blocked: Object.freeze({ type: 'is-warning', mark: '!', label: 'campaigns.inspect.state.blocked' }),
  running: Object.freeze({
    type: 'is-info', mark: '', spinner: true, label: 'campaigns.inspect.state.running',
  }),
  failed: Object.freeze({ type: 'is-danger', mark: '✕', label: 'campaigns.inspect.state.failed' }),
  edited: Object.freeze({ type: 'is-warning is-light', mark: '↻', label: 'campaigns.inspect.state.edited' }),
  none: Object.freeze({ type: 'is-light', mark: '–', label: 'campaigns.inspect.state.none' }),
});

// A state name, unknown / absent read as `none`.
export function inspectStateOf(s) {
  return Object.prototype.hasOwnProperty.call(INSPECT_STATES, s) ? s : 'none';
}

// D2 -- the label's action words, per D5 decision: "— open checklist", "— inspect"; a disabled
// control's label says why (it replaces the state label).
export const INSPECT_ACTION_LABELS = Object.freeze({
  open: 'campaigns.inspect.action.open',
  start: 'campaigns.inspect.action.start',
  disabled: 'campaigns.inspect.action.disabled',
});

// The Inspectable rule (CAMPAIGN-GROUP-ACTIONS-SPEC §1): gate on, non-optin, draft/paused, not
// accepted. c is a camelCased Campaigns-page row. campaignGroups.mjs::isInspectable is this.
export function isInspectableRow(c, reviewEnabled) {
  return !!c && isGated({ status: c.status, type: c.type }, reviewEnabled) && c.reviewPassed !== true;
}

// D5 -- the click, one pure decision shared by the Campaign mode language buttons and the row
// Inspect glyph. It decides on the SERVER's review_state (absent = none), never the displayed state,
// with one overlay rule: the page's own overlay running -> open (never a second start). A start
// refused on this page therefore leaves a `none` row a retry.
// ctx = { reviewEnabled, canManage }. Returns 'open' | 'start' | 'disabled'.
export function inspectClick(row, serverState, overlayRunning, ctx = {}) {
  if (overlayRunning) return 'open';
  const s = inspectStateOf(serverState);
  if (s !== 'none') return 'open';
  if (ctx.canManage && isInspectableRow(row, ctx.reviewEnabled)) return 'start';
  return 'disabled';
}

// D5 -- the control's link: `start` opens the checklist window on the REVIEW-TRIM-2 run protocol
// (`?run=<token>&base=none`: no review exists, so the base is none), `open` the checklist with no
// run (the latest report), both in a new window with no opener; `disabled` has no link (null).
// token is the click's fresh reviewNavigate.mjs::newToken().
export function inspectLinkAttrs(id, decision, router, token) {
  if (decision !== 'open' && decision !== 'start') return null;
  const loc = { name: 'campaignReview', params: { id: String(id) } };
  if (decision === 'start') loc.query = { run: token, base: 'none' };
  const { href } = router.resolve(loc);
  return { href, target: '_blank', rel: 'noopener' };
}
