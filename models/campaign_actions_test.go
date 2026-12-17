package models

// Fork (campaign action log) -- integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC D2 (the total rule on
// the stored status, from = paused the only split) and D6 (the log line).

import (
	"testing"

	null "gopkg.in/volatiletech/null.v6"
)

func TestCampaignActionFor(t *testing.T) {
	for _, c := range []struct{ from, to, want string }{
		{CampaignStatusScheduled, CampaignStatusDraft, CampaignActionUnschedule},
		{CampaignStatusDraft, CampaignStatusScheduled, CampaignActionSchedule},
		{CampaignStatusPaused, CampaignStatusScheduled, CampaignActionResume},
		{CampaignStatusDraft, CampaignStatusRunning, CampaignActionStart},
		{CampaignStatusPaused, CampaignStatusRunning, CampaignActionResume},
		{CampaignStatusRunning, CampaignStatusPaused, CampaignActionPause},
		{CampaignStatusRunning, CampaignStatusCancelled, CampaignActionCancel},
		{CampaignStatusPaused, CampaignStatusCancelled, CampaignActionCancel},
		// Same stored status: nothing recorded.
		{CampaignStatusPaused, CampaignStatusPaused, ""},
		{CampaignStatusDraft, CampaignStatusDraft, ""},
		{CampaignStatusScheduled, CampaignStatusScheduled, ""},
	} {
		if got := CampaignActionFor(c.from, c.to); got != c.want {
			t.Errorf("CampaignActionFor(%s, %s) = %q, want %q", c.from, c.to, got, c.want)
		}
	}
}

func TestCampaignActionLogLine(t *testing.T) {
	user := CampaignAction{CampaignID: 251, CampaignName: "Post-purchase D14", Action: CampaignActionPause,
		FromStatus: null.StringFrom("running"), ToStatus: null.StringFrom("paused"),
		ActorKind: CampaignActorUser, UserID: null.IntFrom(7), UserName: null.StringFrom("kaylinn")}
	if got, want := user.LogLine(), `campaign 251 "Post-purchase D14": pause running → paused by kaylinn (user 7)`; got != want {
		t.Fatalf("user line\n got  %s\n want %s", got, want)
	}
	del := CampaignAction{CampaignID: 9, CampaignName: "x", Action: CampaignActionDelete,
		FromStatus: null.StringFrom("draft"), ActorKind: CampaignActorAPI, UserID: null.IntFrom(3), UserName: null.StringFrom("bot")}
	if got, want := del.LogLine(), `campaign 9 "x": delete draft → - by bot (api 3)`; got != want {
		t.Fatalf("delete line\n got  %s\n want %s", got, want)
	}
	sys := CampaignAction{CampaignID: 250, CampaignName: "D5", Action: CampaignActionAutoPause,
		ToStatus: null.StringFrom("paused"), ActorKind: CampaignActorSystem, Reason: null.StringFrom(CampaignActionReasonTooManyErrors)}
	if got, want := sys.LogLine(), `campaign 250 "D5": auto_pause - → paused by system: too many errors`; got != want {
		t.Fatalf("system line\n got  %s\n want %s", got, want)
	}
}
