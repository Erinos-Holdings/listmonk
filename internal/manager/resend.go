package manager

// Fork (full-mailbox retry, integrations listmonk/MAILBOX-FULL-RETRY-SPEC D6/D7). A re-send is a
// campaign message built for ONE subscriber outside any broadcast (the test-send shape): it has no
// pipe, so the worker never touches the campaign's sent counter, campaign_send_failures or the
// error threshold (D7). The only difference from a test message is the resend marker, which makes
// the worker stamp the subscriber's campaign_resends row after the attempt (resendAttempted).

import "github.com/knadh/listmonk/models"

// NewCampaignResendMessage is NewCampaignMessage with the resend marker set. The ONLY constructor
// of a marked message (POST /api/campaigns/:id/resend is its only caller).
func (m *Manager) NewCampaignResendMessage(c *models.Campaign, s models.Subscriber) (CampaignMessage, error) {
	msg, err := m.NewCampaignMessage(c, s)
	if err != nil {
		return msg, err
	}
	msg.resend = true
	return msg, nil
}

// PrepareResendCampaign readies a campaign loaded for a re-send exactly as newPipe readies a
// claimed one: inline images, the template compile, then the campaign_media attachments. Done
// once per call, before any message is built, so every re-sent message carries every attachment
// (a partial attach can never leave a later message without one).
func (m *Manager) PrepareResendCampaign(c *models.Campaign) error {
	if err := m.LoadInlineImages(c); err != nil {
		return err
	}
	if err := c.CompileTemplate(m.TemplateFuncs(c)); err != nil {
		return err
	}
	return m.attachMedia(c)
}

// resendAttempted runs from the worker after a delivery attempt. For a message not marked as a
// re-send (broadcast, evergreen, test send) it does nothing. For a marked one it stamps the claimed
// campaign_resends row: sent_at on success, error on failure (an error after the data was handed
// over included -- it is reported, never repeated). A failed stamp is logged; the row then stays
// unstamped and GET /api/campaigns/resends/unsent reports it after an hour.
func (m *Manager) resendAttempted(msg CampaignMessage, sendErr error) {
	if !msg.resend || msg.Campaign == nil {
		return
	}
	errMsg := ""
	if sendErr != nil {
		errMsg = sendErr.Error()
		if errMsg == "" {
			errMsg = "send failed"
		}
	}
	if err := m.store.MarkResendAttempted(msg.Campaign.ID, msg.Subscriber.ID, errMsg); err != nil {
		m.log.Printf("error stamping re-send (%s, subscriber %d): %v", msg.Campaign.Name, msg.Subscriber.ID, err)
	}
}
