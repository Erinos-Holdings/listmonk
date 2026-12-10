// Fork: a scheduled send always fires on the minute -- the picker hands back the wall-clock seconds
// of the click. Every reader of a picked send date (the campaign form's save payload and draft
// dirty-check, the group Edit form -- integrations CAMPAIGN-GROUP-EDIT-SPEC D11) goes through this so
// they agree. Invalid / missing -> null. The server's twin is cmd/campaigns.go::truncateSendAt.
export const toSendAtMinute = (d) => {
  if (!(d instanceof Date) || Number.isNaN(d.getTime())) {
    return null;
  }
  const z = new Date(d.getTime());
  z.setSeconds(0, 0);
  return z;
};

export default toSendAtMinute;
