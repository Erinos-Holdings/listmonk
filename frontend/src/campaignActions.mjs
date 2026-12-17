// Fork (campaign action log, integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC D8/I9) -- the campaign
// page's "who did this" view, from GET /api/campaigns/:id/actions (camelCased rows, newest first).
// Pure: t(key, params) translates, when(iso) formats a timestamp in the viewer's local time.
//   latest -- the newest row as one line: "Paused by kaylinn · <when>", or for a system row
//             "Paused automatically: too many errors" ("Finished automatically" with no reason).
//   items  -- every row for the History list: action, from → to, who, when. A `reschedule` (a moved
//             send time, stage-4 S1) reads "scheduled → scheduled" under its own label.
// No rows (or not an array) -> null: the page shows nothing.

const statusLabel = (t, s) => (s ? t(`campaigns.status.${s}`) : '—');

export const campaignActionView = (rows, { t, when }) => {
  if (!Array.isArray(rows) || rows.length === 0) {
    return null;
  }
  const items = rows.map((r) => {
    const system = r.actorKind === 'system';
    return {
      key: r.id,
      action: t(`campaigns.actionLog.action.${r.action}`),
      fromTo: `${statusLabel(t, r.fromStatus)} → ${statusLabel(t, r.toStatus)}`,
      who: system ? t('campaigns.actionLog.system') : (r.userName || ''),
      reason: r.reason || '',
      when: when(r.createdAt),
      system,
    };
  });
  const top = items[0];
  let latest;
  if (top.system) {
    latest = top.reason
      ? t('campaigns.actionLog.latestSystemReason', { action: top.action, reason: top.reason })
      : t('campaigns.actionLog.latestSystem', { action: top.action });
  } else {
    latest = t('campaigns.actionLog.latestUser', { action: top.action, name: top.who, when: top.when });
  }
  return { latest, items };
};

export default campaignActionView;
