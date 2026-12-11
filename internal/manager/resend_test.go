package manager

// Fork (full-mailbox retry) -- integrations listmonk/MAILBOX-FULL-RETRY-SPEC I5 and I6, driven
// through the worker's per-message step (sendCampaignMessage) with the send-retry harness.
//   I5  a live re-send (a marked message, no pipe) leaves the campaign's sent / to_send unchanged,
//       writes no campaign_send_failures row and does not count toward the error threshold -- on
//       success and on a send error;
//   I6  the worker hook stamps sent_at (errMsg "") on success and error on failure for a marked
//       message, and does nothing for an unmarked one (broadcast, evergreen, test send).

import (
	"strings"
	"sync"
	"testing"

	"github.com/knadh/listmonk/models"
)

type resendStamp struct {
	camp, sub int
	errMsg    string
}

// resendStore is the send harness's store plus the re-send stamp.
type resendStore struct {
	sendStore
	smu    sync.Mutex
	stamps []resendStamp
	counts int
}

func (s *resendStore) MarkResendAttempted(campID, subID int, errMsg string) error {
	s.smu.Lock()
	defer s.smu.Unlock()
	s.stamps = append(s.stamps, resendStamp{campID, subID, errMsg})
	return nil
}

func (s *resendStore) UpdateCampaignCounts(campID, toSend, sent, lastSubID int) error {
	s.smu.Lock()
	s.counts++
	s.smu.Unlock()
	return s.sendStore.UpdateCampaignCounts(campID, toSend, sent, lastSubID)
}

func newResendHarness(t *testing.T, msgr Messenger) (*sendHarness, *resendStore) {
	t.Helper()
	h := newSendHarness(t, msgr)
	rs := &resendStore{}
	h.m.store = rs
	h.fs = &rs.sendStore
	return h, rs
}

// resendMsg is what NewCampaignResendMessage builds, minus the render: no pipe, the marker set.
func resendMsg(c *models.Campaign, subID int) CampaignMessage {
	s := models.Subscriber{Email: "r@example.com"}
	s.ID = subID
	s.UUID = "00000000-0000-0000-0000-000000000009"
	return CampaignMessage{Campaign: c, Subscriber: s, from: "s@example.com", to: s.Email, subject: "hi", body: []byte("body"), resend: true}
}

func TestResendAttempted(t *testing.T) {
	msgr := &scriptedMessenger{fail: map[int]bool{1: true}}
	h, rs := newResendHarness(t, msgr)
	c := regularCamp(598)

	// Marked, success: sent_at (errMsg "").
	h.m.sendCampaignMessage(resendMsg(c, 152741))
	// Marked, failure: error.
	h.m.sendCampaignMessage(resendMsg(c, 152742))
	if len(rs.stamps) != 2 {
		t.Fatalf("stamps %+v, want 2", rs.stamps)
	}
	if s := rs.stamps[0]; s != (resendStamp{598, 152741, ""}) {
		t.Fatalf("success stamp %+v", s)
	}
	if s := rs.stamps[1]; s.camp != 598 || s.sub != 152742 || !strings.Contains(s.errMsg, "4.4.2") {
		t.Fatalf("failure stamp %+v", s)
	}

	// Unmarked: a broadcast message (pipe), an evergreen message, a test send (no pipe) -- on
	// success and on failure -- stamp nothing.
	rs.stamps = nil
	msgr2 := &scriptedMessenger{fail: map[int]bool{1: true, 3: true, 5: true}}
	h2, rs2 := newResendHarness(t, msgr2)
	p := h2.pipeFor(regularCamp(1))
	h2.send(p, 7) // broadcast ok
	h2.send(p, 8) // broadcast failed
	ev := evergreenCamp(2)
	ev.Messenger = "email"
	for _, id := range []int{9, 10} {
		h2.m.sendCampaignMessage(CampaignMessage{Campaign: ev, Subscriber: models.Subscriber{Base: models.Base{ID: id}}, to: "e@x"})
	}
	for _, id := range []int{11, 12} {
		test := resendMsg(regularCamp(3), id)
		test.resend = false
		h2.m.sendCampaignMessage(test)
	}
	if msgr2.calls != 6 {
		t.Fatalf("messenger saw %d pushes, want 6", msgr2.calls)
	}
	if len(rs2.stamps) != 0 {
		t.Fatalf("an unmarked message stamped a re-send: %+v", rs2.stamps)
	}
}

func TestResendDoesNotCount(t *testing.T) {
	for _, fail := range []bool{false, true} {
		msgr := &scriptedMessenger{fail: map[int]bool{0: fail}}
		h, rs := newResendHarness(t, msgr)
		c := regularCamp(598)
		c.ToSend, c.Sent = 34, 34

		h.m.sendCampaignMessage(resendMsg(c, 152741))

		if c.ToSend != 34 || c.Sent != 34 {
			t.Fatalf("fail=%v: campaign counts changed to %d/%d", fail, c.Sent, c.ToSend)
		}
		if rs.counts != 0 || h.fs.sent != 0 || h.fs.toSend != 0 {
			t.Fatalf("fail=%v: UpdateCampaignCounts called %d time(s) (sent %d)", fail, rs.counts, h.fs.sent)
		}
		if len(h.fs.failures) != 0 {
			t.Fatalf("fail=%v: a campaign_send_failures row was written: %+v", fail, h.fs.failures)
		}
		if len(h.fs.statuses) != 0 {
			t.Fatalf("fail=%v: the campaign status changed: %v", fail, h.fs.statuses)
		}
		if n := h.m.evergreenErrors[c.ID]; n != 0 {
			t.Fatalf("fail=%v: the error streak moved to %d", fail, n)
		}
		if len(rs.stamps) != 1 || (rs.stamps[0].errMsg != "") == !fail {
			t.Fatalf("fail=%v: stamps %+v", fail, rs.stamps)
		}
	}
}

// The marker is set only by NewCampaignResendMessage; NewCampaignMessage (broadcast and test sends)
// never sets it, and a re-send has no pipe.
func TestResendMarkerConstructor(t *testing.T) {
	m := newJoinManager(false)
	camp := footerCampaign(`<p>Hi {{ UnsubscribeURL }}</p>`, models.CampaignContentTypeRichtext)
	if err := camp.CompileTemplate(m.TemplateFuncs(&camp)); err != nil {
		t.Fatal(err)
	}
	sub := models.Subscriber{UUID: "sub-uuid", Email: "a@b.c"}
	plain, err := m.NewCampaignMessage(&camp, sub)
	if err != nil || plain.resend {
		t.Fatalf("NewCampaignMessage: resend=%v err=%v", plain.resend, err)
	}
	re, err := m.NewCampaignResendMessage(&camp, sub)
	if err != nil || !re.resend || re.pipe != nil {
		t.Fatalf("NewCampaignResendMessage: resend=%v pipe=%v err=%v", re.resend, re.pipe, err)
	}
	if string(re.Body()) != string(plain.Body()) || re.Subject() != plain.Subject() {
		t.Fatal("a re-send renders differently from the campaign message (no prefix, no wording)")
	}
}
