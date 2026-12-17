package models

import (
	"fmt"
	"time"

	null "gopkg.in/volatiletech/null.v6"
)

// Fork (campaign action log, integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC) -- the rows of the
// insert-only campaign_actions table: who started, scheduled, paused, resumed, cancelled,
// unscheduled or deleted each campaign, plus the sender's best-effort system rows.

// The fixed action vocabulary (D2). The first eight are user actions; auto_pause and auto_cancel are
// system-only; finish is the sender's (or a `finished` status request).
const (
	CampaignActionStart      = "start"
	CampaignActionSchedule   = "schedule"
	CampaignActionReschedule = "reschedule"
	CampaignActionPause      = "pause"
	CampaignActionResume     = "resume"
	CampaignActionCancel     = "cancel"
	CampaignActionUnschedule = "unschedule"
	CampaignActionDelete     = "delete"
	CampaignActionAutoPause  = "auto_pause"
	CampaignActionAutoCancel = "auto_cancel"
	CampaignActionFinish     = "finish"

	CampaignActorUser   = "user"
	CampaignActorAPI    = "api"
	CampaignActorSystem = "system"

	// CampaignActionReasonTooManyErrors is the auto_pause row's reason (D5).
	CampaignActionReasonTooManyErrors = "too many errors"

	// CampaignActionReasonUnknownMessenger is the auto_cancel row's reason.
	CampaignActionReasonUnknownMessenger = "unknown messenger"
)

// CampaignActor is who a user-initiated row names (D4). It is built only from the authenticated
// request's user (cmd/campaign_actions.go::campaignActor) -- never from a request field.
type CampaignActor struct {
	Kind     string // CampaignActorUser or CampaignActorAPI
	UserID   int
	UserName string
}

// CampaignAction is one campaign_actions row.
type CampaignAction struct {
	ID           int64       `db:"id" json:"id"`
	CampaignID   int         `db:"campaign_id" json:"campaign_id"`
	CampaignName string      `db:"campaign_name" json:"campaign_name"`
	Action       string      `db:"action" json:"action"`
	FromStatus   null.String `db:"from_status" json:"from_status"`
	ToStatus     null.String `db:"to_status" json:"to_status"`
	ActorKind    string      `db:"actor_kind" json:"actor_kind"`
	UserID       null.Int    `db:"user_id" json:"user_id"`
	UserName     null.String `db:"user_name" json:"user_name"`
	Reason       null.String `db:"reason" json:"reason"`
	CreatedAt    time.Time   `db:"created_at" json:"created_at"`

	// Total is the paginated query's COUNT(*) OVER ().
	Total int `db:"total" json:"-"`
}

// CampaignActionFor is D2's total rule on the STORED status: the action a user change from `from`
// (the status locked before the write) to `to` (the status the write stored) records. "" = record
// nothing (the stored status equals the previous one). Deletion is not a status change and is
// recorded by the delete statements themselves (CampaignActionDelete).
func CampaignActionFor(from, to string) string {
	if from == to {
		return ""
	}
	switch to {
	case CampaignStatusDraft:
		return CampaignActionUnschedule
	case CampaignStatusScheduled:
		if from == CampaignStatusPaused {
			return CampaignActionResume
		}
		return CampaignActionSchedule
	case CampaignStatusRunning:
		if from == CampaignStatusPaused {
			return CampaignActionResume
		}
		return CampaignActionStart
	case CampaignStatusPaused:
		return CampaignActionPause
	case CampaignStatusCancelled:
		return CampaignActionCancel
	case CampaignStatusFinished:
		// The status route accepts a `finished` request from any status (upstream); actor_kind tells
		// a person from the sender.
		return CampaignActionFinish
	}
	// Every campaign_status value is named above; total all the same.
	return to
}

// CampaignActionForSave is the rule for a write that can also move the send time (the update route
// and the group Edit, stage-4 S1): a campaign that was and stays `scheduled` with a different
// send_at is a `reschedule`; anything else is CampaignActionFor.
func CampaignActionForSave(from, to string, sendAtChanged bool) string {
	if from == CampaignStatusScheduled && to == CampaignStatusScheduled && sendAtChanged {
		return CampaignActionReschedule
	}
	return CampaignActionFor(from, to)
}

// LogLine is D6's one line per recorded row:
// campaign <id> "<name>": <action> <from> → <to> by <user_name> (<actor_kind> <user_id>)
// or, for a system row, ... by system: <reason>. A NULL status prints as "-".
func (a CampaignAction) LogLine() string {
	st := func(s null.String) string {
		if !s.Valid || s.String == "" {
			return "-"
		}
		return s.String
	}
	head := fmt.Sprintf("campaign %d \"%s\": %s %s → %s by ", a.CampaignID, a.CampaignName, a.Action, st(a.FromStatus), st(a.ToStatus))
	if a.ActorKind == CampaignActorSystem {
		return head + "system: " + st(a.Reason)
	}
	return head + fmt.Sprintf("%s (%s %d)", a.UserName.String, a.ActorKind, a.UserID.Int)
}
