// Integrations EXCLUSION-TAGS-SPEC D5 -- the Campaigns list's exclusion tags: which exclusions a
// not-started broadcast applies at send time and how many each removes, as one pure rule so the page
// only binds (node --test src/exclusionTags.test.mjs). Every count is audience-box.mjs's arithmetic
// (skipSplitOf, audienceExcludedOf) over the fields the list already serves -- never a second copy --
// so the counts add up to audience - To send (I1). No request, no write (I4).

import {
  audienceExcludedOf, silentSkipOf, skipSplitOf, smartSendingOf,
} from './audience-box.mjs'; // eslint-disable-line import/extensions
import { audienceLabelKey } from './audienceSelect.mjs'; // eslint-disable-line import/extensions
import { audienceState } from './audienceFill.mjs'; // eslint-disable-line import/extensions
import { promoFormOf, promoSkipApplies } from './promoSeries.mjs'; // eslint-disable-line import/extensions

const hasAudience = (c) => c.audience !== null && c.audience !== undefined;

// D2 -- a line exists exactly for a not-started broadcast carrying, or awaiting, the audience count.
export const hasExclusionLine = (c) => !!c && !c.evergreen && c.type !== 'optin'
  && (c.status === 'draft' || c.status === 'scheduled')
  && (hasAudience(c) || audienceState(c) !== null);

// D3 (3) -- the stored-field analogue of promoSeries.mjs::promoSkipApplies: a Code, step 2 or 3 and at
// least one Purchase tag, read from the served fields through promoFormOf.
export const purchasedApplies = (c) => promoSkipApplies(promoFormOf(c));

// D3/D4 -- the ordered tags, or null for no line. Each { key, state, count, labelKey, helpKey } with
// state 'on' | 'off' | 'pending' | 'unknown'; count is a number only when 'on' (I2). The Audience tag
// also carries `text`, the raw key, for a key the registry does not hold (labelKey null then).
// `registry` is serverConfig.audiences.
export const exclusionTagsOf = (c, registry) => {
  if (!hasExclusionLine(c)) {
    return null;
  }
  // D4 -- on/off and the Audience label come from the first response; a count waits for the row's
  // audience ('…' pending, '—' unknown), never 0.
  const wait = hasAudience(c) ? null : (audienceState(c) || 'unknown');
  const split = wait ? null : skipSplitOf(c);
  const counted = (key, labelKey, helpKey, n) => ({
    key, state: wait || 'on', count: wait ? null : n, labelKey, helpKey,
  });
  const off = (key, labelKey, helpKey) => ({
    key, state: 'off', count: null, labelKey, helpKey,
  });
  const tags = [];
  if (c.audienceKey) {
    const labelKey = audienceLabelKey(registry, c.audienceKey);
    const tag = counted('audience', labelKey, 'campaigns.audienceHelp', wait ? null : audienceExcludedOf(c));
    tag.text = c.audienceKey;
    tags.push(tag);
  }
  tags.push(smartSendingOf(c)
    ? counted('smart', 'campaigns.smartSendingRow', 'campaigns.smartSendingRowHelp', split && split.smart)
    : off('smart', 'campaigns.smartSendingRow', 'campaigns.smartSendingRowHelp'));
  if (purchasedApplies(c)) {
    tags.push(counted('purchased', 'campaigns.purchasedSkip', 'campaigns.purchasedSkipHelp', split && split.purchased));
  }
  tags.push(silentSkipOf(c)
    ? counted('silent', 'campaigns.silentSkip', 'campaigns.silentSkipHelp', split && split.silent)
    : off('silent', 'campaigns.silentSkip', 'campaigns.silentSkipHelp'));
  return tags;
};

// D3/D4 (Stage 4 R3) -- the tag's figure, so no state can fall through to a number: '…' pending, '—'
// unknown, the `off` text for an off switch, else the formatted count (the Audience's as excluded,
// '−n'). `format` is the page's number formatter, `offText` its translated "off".
export const exclusionValue = (t, format, offText) => {
  if (!t || t.state === 'pending') {
    return '…';
  }
  if (t.state === 'unknown') {
    return '—';
  }
  if (t.state === 'off') {
    return offText;
  }
  const n = format(t.count);
  return t.key === 'audience' ? `−${n}` : n;
};
