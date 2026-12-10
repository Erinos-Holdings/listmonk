// Fork (campaign list rates, integrations CAMPAIGN-RATES-SPEC D5/D7/D8). Pure shaping for the
// campaigns list's Views / Clicks / Bounces cells: the rate over Sent is the value and the count
// rides in grey; with nothing sent the count stands alone. Tested by campaignRates.test.mjs
// (npm run test:rates).
import { confirmedOpens, ratePct } from './gmailGap.mjs'; // eslint-disable-line import/extensions

const defaultFormat = new Intl.NumberFormat('en-US').format;

// rateCell returns { pct, count }: pct is count / sent as a percentage with `digits` decimals
// (not capped at 100%), or null when sent is not a finite number above 0; count is the formatted
// count. The Vue passes $utils.formatNumber as `fmt`; the en-US default keeps the output
// independent of the runtime's locale.
export function rateCell(count, sent, digits, fmt = defaultFormat) {
  const n = Number.isFinite(count) ? count : 0;
  const pct = Number.isFinite(sent) && sent > 0
    ? `${((n / sent) * 100).toFixed(digits)}%`
    : null;
  return { pct, count: fmt(n) };
}

// rateTipKey returns the i18n key for a rate cell's hover (the denominator and the counting mode),
// or null when there is no rate to explain (sent is 0 or not a finite number).
export function rateTipKey(unique, sent) {
  if (!(Number.isFinite(sent) && sent > 0)) {
    return null;
  }
  return unique ? 'campaigns.rateHelpUnique' : 'campaigns.rateHelpTotal';
}

// Fork (integrations CONFIRMED-OPENS-SPEC D3) -- the ids the Campaigns page's one quiet gmail_gap
// read asks for: the page's (member) rows that are not automations and have been sent to (a draft
// or scheduled row has nothing to read).
export function confirmedRequestIds(rows) {
  return (Array.isArray(rows) ? rows : [])
    .filter((c) => c && typeof c.id === 'number' && c.evergreen !== true && Number.isFinite(c.sent) && c.sent > 0)
    .map((c) => c.id);
}

// D3 -- the gmail_gap response as campaign id -> confirmedOpens result (one campaign each); {} for
// a missing or malformed response.
export function confirmedByCampaign(resp) {
  const out = {};
  (resp && Array.isArray(resp.rows) ? resp.rows : []).forEach((g) => {
    if (g && typeof g.campaign_id === 'number') {
      out[g.campaign_id] = confirmedOpens([g]);
    }
  });
  return out;
}

// D3/D4 -- a row's Views rate hover: the base sentence (rateTipKey's, already translated), then the
// Confirmed opens sentence only when that row has a rate, then the ceiling note. null with no base
// (nothing sent: no rate, no hover). t is the translator (key, params); fmt formats the counts. The
// Clicks and bounce hovers never come through here.
export function viewsTip(base, confirmed, t, fmt = defaultFormat) {
  if (!base) {
    return null;
  }
  const parts = [base];
  if (confirmed && Number.isFinite(confirmed.rate)) {
    parts.push(t('campaigns.confirmedOpensHelp', {
      rate: ratePct(confirmed.rate),
      openers: fmt(confirmed.openers),
      recipients: fmt(confirmed.recipients),
    }));
  }
  parts.push(t('analytics.viewsCeiling'));
  return parts.join(' ');
}
