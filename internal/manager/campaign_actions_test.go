package manager

// Fork (campaign action log) -- integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC I5 (and the manager
// half of I5b): the sender's auto_pause, auto_cancel and finish ask for a system row only after its
// own status write succeeded; a failing RecordCampaignAction is logged and the status write, the
// notification and the pipe's release are exactly as without it. Driven through pipe.cleanup()
// and newPipe on the send harness (send_test.go).

import (
	"errors"
	"strings"
	"testing"

	"github.com/knadh/listmonk/models"
)

func TestSystemCampaignActions(t *testing.T) {
	for _, failing := range []bool{false, true} {
		name := "ok"
		if failing {
			name = "insert fails"
		}
		t.Run(name, func(t *testing.T) {
			// finish -- subscribers exhausted.
			h := newSendHarness(t, &scriptedMessenger{})
			if failing {
				h.fs.actionErr = errors.New("insert refused")
			}
			h.fs.toSend = 1
			p := h.pipeFor(regularCamp(11))
			h.m.pipes[11] = p
			h.send(p, 1)
			p.cleanup()

			// auto_pause -- too many errors.
			p2 := h.pipeFor(regularCamp(12))
			h.m.pipes[12] = p2
			p2.withErrors.Store(true)
			p2.cleanup()

			// auto_cancel -- an unknown messenger.
			bad := regularCamp(13)
			bad.Messenger = "pigeon"
			if _, err := h.m.newPipe(bad); err == nil || !strings.Contains(err.Error(), "unknown messenger") {
				t.Fatalf("newPipe on an unknown messenger: %v", err)
			}

			// The manager's own status writes and flow are unchanged by the insert's outcome.
			if got := strings.Join(h.fs.statuses, ","); got != "finished,paused,cancelled" {
				t.Fatalf("status writes = %s", got)
			}
			if len(h.notif) != 2 || h.notif[0]["Status"] != models.CampaignStatusFinished || h.notif[1]["Status"] != models.CampaignStatusPaused {
				t.Fatalf("notifications = %+v", h.notif)
			}
			if _, still := h.m.pipes[11]; still {
				t.Fatal("cleanup must release the finished pipe")
			}
			if _, still := h.m.pipes[12]; still {
				t.Fatal("cleanup must release the auto-paused pipe")
			}

			// One system row asked for per write, with D5's reason on auto_pause only.
			want := "finish finished |auto_pause paused too many errors|auto_cancel cancelled unknown messenger"
			if got := strings.Join(h.fs.actions, "|"); got != want {
				t.Fatalf("system rows asked for:\n got  %q\n want %q", got, want)
			}

			logs := h.logs.String()
			n := strings.Count(logs, "error recording campaign action")
			if failing && n != 3 {
				t.Fatalf("a failing insert must be logged once per row (3), got %d:\n%s", n, logs)
			}
			if !failing && n != 0 {
				t.Fatalf("no insert error expected:\n%s", logs)
			}
		})
	}
}

// I5b (manager half) -- a failed status write asks for no system row.
func TestSystemCampaignActionOnlyAfterStatusWrite(t *testing.T) {
	h := newSendHarness(t, &scriptedMessenger{})
	h.fs.statusErr = errors.New("db down")
	h.fs.toSend = 1
	p := h.pipeFor(regularCamp(21))
	h.m.pipes[21] = p
	h.send(p, 1)
	p.cleanup()

	p2 := h.pipeFor(regularCamp(22))
	h.m.pipes[22] = p2
	p2.withErrors.Store(true)
	p2.cleanup()

	bad := regularCamp(23)
	bad.Messenger = "pigeon"
	h.m.newPipe(bad)

	if len(h.fs.statuses) != 3 {
		t.Fatalf("status writes attempted = %v", h.fs.statuses)
	}
	if len(h.fs.actions) != 0 {
		t.Fatalf("a failed status write must ask for no system row, got %v", h.fs.actions)
	}
}
