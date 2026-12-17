package manager

import "github.com/knadh/listmonk/models"

// recordSystemAction (fork, campaign action log, integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC D5)
// writes the sender's best-effort campaign_actions row (auto_pause, auto_cancel, finish). Called
// only after the manager's own status write returned no error. An insert failure is logged and
// nothing else happens: never a stop, a retry or a wait in the sender's flow.
func (m *Manager) recordSystemAction(c *models.Campaign, action, status, reason string) {
	if err := m.store.RecordCampaignAction(c.ID, action, status, reason); err != nil {
		m.log.Printf("error recording campaign action %s for campaign (%s): %v", action, c.Name, err)
	}
}
