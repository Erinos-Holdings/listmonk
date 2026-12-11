package models

import (
	"time"

	null "gopkg.in/volatiletech/null.v6"
)

// Fork (full-mailbox retry, integrations listmonk/MAILBOX-FULL-RETRY-SPEC D5/D9) -- the rows of
// queries/resends.sql.

// Resend refusal reasons. Campaign-level ones are a 400's `reason`; per-id ones are a 200's
// refused[].reason, in D5's rule order.
const (
	ResendCampaignNotFound      = "not_found"
	ResendNotEligible           = "not_eligible"
	ResendNotTransactional      = "not_transactional"
	ResendBadRequest            = "bad_request"
	ResendNoSoftBounce          = "no_soft_bounce"
	ResendAlreadyResent         = "already_resent"
	ResendBlocklisted           = "blocklisted"
	ResendNotSubscribed         = "not_subscribed"
	ResendUnsubscribedSince     = "unsubscribed_since"
	ResendEngaged               = "engaged"
	ResendSubscriberNotFound    = "not_found"
	ResendMaxSubscribersPerCall = 100
)

// ResendCampaign is get-resend-campaign's campaign-level facts.
type ResendCampaign struct {
	ID            int       `db:"id"`
	Type          string    `db:"type"`
	Evergreen     bool      `db:"evergreen"`
	Status        string    `db:"status"`
	Messenger     string    `db:"messenger"`
	Lists         int       `db:"lists"`
	LiveLists     int       `db:"live_lists"`
	Transactional null.Bool `db:"transactional"`
}

// ResendDecision is one id's outcome from resend-decide: Reason "" = accepted.
type ResendDecision struct {
	ID     int    `db:"id" json:"id"`
	Reason string `db:"reason" json:"reason"`
}

// UnsentResend is a get-unsent-resends row (D9.3).
type UnsentResend struct {
	CampaignID   int         `db:"campaign_id" json:"campaign_id"`
	SubscriberID int         `db:"subscriber_id" json:"subscriber_id"`
	ClaimedAt    time.Time   `db:"claimed_at" json:"claimed_at"`
	Error        null.String `db:"error" json:"error"`
}
