// Fork (integrations GMAIL-GAP-SPEC D2-D5). The Gmail gap, computed from the server's counts:
// Gmail open rate (gmail_proxy / gmail -- Gmail recipients who opened through Gmail's image proxy)
// divided by Yahoo open rate (yahoo_proxy / yahoo -- the control). The server returns the four
// counts (NULL for a journey) and the stored line (`gap_thresholds`, the ses document's
// campaignThresholds.gmailGap); every rate, the gap, the pooling and the missing-value reason are
// here. The threshold and floor VALUES are never here (DASHBOARDS-POLISH D1): with no stored line
// the floor is unknown and the gap is shown uncolored whenever it is defined. Shared by the
// Campaign Matrix (campaignMatrix.mjs) and the Campaign pane's Gmail gap block. Pure: no Vue, no
// DOM; tested by gmailGap.test.mjs (yarn test).
import { gapTierOf, parseGapThresholds, tierClass } from './campaignTiers.mjs'; // eslint-disable-line import/extensions

export const GAP_DIGITS = 2;

export const COUNT_KEYS = Object.freeze(['gmail', 'gmail_proxy', 'yahoo', 'yahoo_proxy']);

// Why a gap is undefined (the hover names it), in the order they are tested.
export const REASONS = Object.freeze({
  journey: 'journey',
  floor: 'floor',
  noYahoo: 'noYahoo',
  noYahooOpens: 'noYahooOpens',
  noGmail: 'noGmail',
  // The Campaign pane only: the read failed or returned no rows (gapSummary).
  unavailable: 'unavailable',
  // Confirmed opens only (CONFIRMED-OPENS-SPEC D1): no pooled openers -- a blank, never a zero. The
  // gap never returns it.
  noOpens: 'noOpens',
});

const count = (v) => (typeof v === 'number' && Number.isFinite(v) && v >= 0 ? v : null);

// gapCounts is a row's four counts, or null when any is missing (a journey: the server's NULLs).
export function gapCounts(r) {
  if (!r || typeof r !== 'object') {
    return null;
  }
  const out = {};
  for (let i = 0; i < COUNT_KEYS.length; i += 1) {
    const v = count(r[COUNT_KEYS[i]]);
    if (v === null) {
      return null;
    }
    out[COUNT_KEYS[i]] = v;
  }
  return out;
}

// poolCounts sums the rows' counts, skipping rows without them (journeys); null when none has them
// -- several campaigns read as one audience (D3 totals, D5 selection).
export function poolCounts(rows) {
  const valued = (Array.isArray(rows) ? rows : []).map(gapCounts).filter(Boolean);
  if (!valued.length) {
    return null;
  }
  return valued.reduce((t, c) => {
    const out = {};
    COUNT_KEYS.forEach((k) => { out[k] = t[k] + c[k]; });
    return out;
  });
}

// gapOf computes { gmailRate, yahooRate, gap, reason } from counts (gapCounts' shape, or null) and
// the stored line. A rate is null when its denominator is 0. The gap is null -- with the reason --
// for a journey (no counts), a Yahoo base under the stored floor, no Yahoo recipients, no Yahoo
// opens, or no Gmail recipients (D3); otherwise reason is null.
export function gapOf(counts, thresholds) {
  if (!counts) {
    return {
      gmailRate: null, yahooRate: null, gap: null, reason: REASONS.journey,
    };
  }
  const t = parseGapThresholds(thresholds);
  const gmailRate = counts.gmail > 0 ? counts.gmail_proxy / counts.gmail : null;
  const yahooRate = counts.yahoo > 0 ? counts.yahoo_proxy / counts.yahoo : null;
  let reason = null;
  if (t && counts.yahoo < t.minControl) {
    reason = REASONS.floor;
  } else if (counts.yahoo === 0) {
    reason = REASONS.noYahoo;
  } else if (counts.yahoo_proxy === 0) {
    reason = REASONS.noYahooOpens;
  } else if (counts.gmail === 0) {
    reason = REASONS.noGmail;
  }
  return {
    gmailRate, yahooRate, gap: reason ? null : gmailRate / yahooRate, reason,
  };
}

// Fork (integrations CONFIRMED-OPENS-SPEC D1) -- Confirmed opens: the opens known to be a person,
// (gmail_proxy + yahoo_proxy) / (gmail + yahoo) over the pooled counts (journeys skipped). A rate
// over the two mail services whose opens can be confirmed -- never over Sent, never compared with
// Views. CONFIRMED_FLOOR is a DISPLAY floor (recipients, Gmail plus Yahoo/AOL together): below it
// the rate is noise and is not shown. No color, tier or alert reads it.
export const CONFIRMED_FLOOR = 100;

// confirmedOpens returns { rate, openers, recipients, reason }: rate null with reason 'journey' when
// no row carries counts (only journeys, or nothing selected), 'floor' when recipients are below
// CONFIRMED_FLOOR and 'noOpens' when no one opened; otherwise reason is null. "recipients" is the
// read's base: the campaign's Gmail and Yahoo/AOL recipients -- the members the send was addressed
// to, skipped and held members left out (integrations GMAIL-GAP-BASE-SPEC D1).
export function confirmedOpens(rows) {
  const c = poolCounts(rows);
  if (!c) {
    return {
      rate: null, openers: 0, recipients: 0, reason: REASONS.journey,
    };
  }
  const openers = c.gmail_proxy + c.yahoo_proxy;
  const recipients = c.gmail + c.yahoo;
  if (recipients < CONFIRMED_FLOOR) {
    return {
      rate: null, openers, recipients, reason: REASONS.floor,
    };
  }
  // D1 (Stage 4 F1) -- at or over the floor, no openers cannot be told from "not measured".
  if (openers === 0) {
    return {
      rate: null, openers, recipients, reason: REASONS.noOpens,
    };
  }
  return {
    rate: openers / recipients, openers, recipients, reason: null,
  };
}

// D1 (Stage 4 F1) -- the first full day the gmail-proxy / yahoo client labels were recorded (the
// client-stats release, 2026-10-07). The read's recipients are not date-bounded, so a campaign
// started earlier would read as zero confirmed opens: it contributes to no Confirmed opens figure.
export const CONFIRMED_FROM = '2026-10-08';

const CONFIRMED_FROM_MS = Date.parse(`${CONFIRMED_FROM}T00:00:00Z`);

// confirmedMeasured is true only for a start (an ISO string or a Date) on or after CONFIRMED_FROM
// (00:00 UTC); false for an earlier, missing or unparseable start.
export function confirmedMeasured(startedAt) {
  let ms = NaN;
  if (startedAt instanceof Date) {
    ms = startedAt.getTime();
  } else if (typeof startedAt === 'string' && startedAt !== '') {
    ms = Date.parse(startedAt);
  }
  return Number.isFinite(ms) && ms >= CONFIRMED_FROM_MS;
}

// gapText is the gap to GAP_DIGITS decimals, or the missing mark.
export function gapText(gap, missing = '—') {
  return Number.isFinite(gap) ? gap.toFixed(GAP_DIGITS) : missing;
}

// ratePct is an open rate as a percentage to `digits` decimals (the Campaign pane's block uses 1, as
// scripts/gmail-gap.ts prints), or the missing mark when the rate is undefined.
export function ratePct(rate, digits = 1, missing = '—') {
  return Number.isFinite(rate) ? `${(rate * 100).toFixed(digits)}%` : missing;
}

// gapClass is the Gap cell's CSS class: the D4 tier of the DISPLAYED gap against the stored line
// ('' with no line, no gap, or above warn).
export function gapClass(gap, thresholds) {
  return tierClass(gapTierOf(gap, thresholds, GAP_DIGITS));
}

// gapReasonTip is the i18n { key, params } naming why the gap is '—', or the rule when it is shown.
// fmt formats the {floor} number (the caller passes its number formatter; default String).
export function gapReasonTip(reason, thresholds, fmt = String) {
  const t = parseGapThresholds(thresholds);
  switch (reason) {
    case REASONS.journey:
      return { key: 'analytics.matrix.gapJourney', params: {} };
    case REASONS.floor:
      return { key: 'analytics.matrix.gapFloor', params: { floor: t ? fmt(t.minControl) : '' } };
    case REASONS.noYahoo:
      return { key: 'analytics.matrix.gapNoYahoo', params: {} };
    case REASONS.noYahooOpens:
      return { key: 'analytics.matrix.gapNoYahooOpens', params: {} };
    case REASONS.noGmail:
      return { key: 'analytics.matrix.gapNoGmail', params: {} };
    default:
      return { key: 'analytics.matrix.gapHelp', params: {} };
  }
}

// gapHint is the Campaign pane's reading line as i18n { key, params }: the stored red line
// interpolated (`below {red} is bulking`), or -- with no stored line -- the wording without a number.
// The fork holds no threshold value.
export function gapHint(thresholds) {
  const t = parseGapThresholds(thresholds);
  return t
    ? { key: 'analytics.gmailGapHint', params: { red: t.red } }
    : { key: 'analytics.gmailGapHintNoLine', params: {} };
}

// gapSummary is the Campaign pane's block (D5): the selection's pooled counts, rates and gap, the
// gap's text and class and its hover. An all-journey selection is '—' with the journey reason. A
// read that failed (`failed`) or came back with no rows is '—' with the NEUTRAL unavailable hover,
// never the journey wording (reason 'unavailable'). fmt formats the hover's {floor}.
export function gapSummary(rows, thresholds, { failed = false, fmt = String } = {}) {
  if (failed || !Array.isArray(rows) || rows.length === 0) {
    return {
      counts: null,
      gmailRate: null,
      yahooRate: null,
      gap: null,
      reason: REASONS.unavailable,
      text: gapText(null),
      cls: '',
      tip: { key: 'analytics.gmailGapUnavailable', params: {} },
    };
  }
  const counts = poolCounts(rows);
  const g = gapOf(counts, thresholds);
  return {
    counts,
    ...g,
    text: gapText(g.gap),
    cls: gapClass(g.gap, thresholds),
    tip: gapReasonTip(g.reason, thresholds, fmt),
  };
}
