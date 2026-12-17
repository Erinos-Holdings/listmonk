package manager

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/knadh/listmonk/models"
	"github.com/paulbellamy/ratecounter"
)

type pipe struct {
	camp       *models.Campaign
	rate       *ratecounter.RateCounter
	wg         *sync.WaitGroup
	sent       atomic.Int64
	lastID     atomic.Uint64
	errors     atomic.Uint64
	failed     atomic.Int64 // Fork (send retry) -- recipients recorded in campaign_send_failures
	stopped    atomic.Bool
	withErrors atomic.Bool

	m *Manager
}

// newPipe adds a campaign to the process queue.
func (m *Manager) newPipe(c *models.Campaign) (*pipe, error) {
	// Validate messenger.
	if _, ok := m.messengers[c.Messenger]; !ok {
		// Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D5) -- the system row only after the
		// status write returned no error; best-effort.
		if err := m.store.UpdateCampaignStatus(c.ID, models.CampaignStatusCancelled); err == nil {
			m.recordSystemAction(c, models.CampaignActionAutoCancel, models.CampaignStatusCancelled, models.CampaignActionReasonUnknownMessenger)
		}
		return nil, fmt.Errorf("unknown messenger %s on campaign %s", c.Messenger, c.Name)
	}

	// Fork (evergreen) -- a re-piped evergreen whose content is unchanged is already
	// prepared (see reuseEvergreen); skip the image resolve / compile / attach.
	if !c.Prepared {
		// Resolve any inline images before compiling the template.
		if err := m.LoadInlineImages(c); err != nil {
			return nil, err
		}

		// Load the template.
		if err := c.CompileTemplate(m.TemplateFuncs(c)); err != nil {
			return nil, err
		}

		// Load any media/attachments.
		if err := m.attachMedia(c); err != nil {
			return nil, err
		}
		c.Prepared = true
	}

	// Add the campaign to the active map.
	p := &pipe{
		camp: c,
		rate: ratecounter.NewRateCounter(time.Minute),
		wg:   &sync.WaitGroup{},
		m:    m,
	}

	// Increment the waitgroup so that Wait() blocks immediately. This is necessary
	// as a campaign pipe is created first and subscribers/messages under it are
	// fetched asynchronolusly later. The messages each add to the wg and that
	// count is used to determine the exhaustion/completion of all messages.
	p.wg.Add(1)

	go func() {
		// Wait for all the messages in the campaign to be processed
		// (successfully or skipped after errors or cancellation).
		p.wg.Wait()

		p.cleanup()
	}()

	m.pipesMut.Lock()
	m.pipes[c.ID] = p
	m.pipesMut.Unlock()
	return p, nil
}

// NextSubscribers processes the next batch of subscribers in a given campaign.
// It returns a bool indicating whether any subscribers were processed
// in the current batch or not. A false indicates that all subscribers
// have been processed, or that a campaign has been paused or cancelled.
func (p *pipe) NextSubscribers() (bool, error) {
	// Fetch the next batch of subscribers from a 'running' campaign.
	var (
		subs []models.Subscriber
		err  error
	)
	if p.camp.Evergreen {
		// Fork (evergreen) -- join-time eligibility instead of the id checkpoint.
		subs, err = p.nextEvergreenSubscribers()
	} else {
		subs, err = p.m.store.NextSubscribers(p.camp.ID, p.m.cfg.BatchSize)
	}
	if err != nil {
		return false, fmt.Errorf("error fetching campaign subscribers (%s): %v", p.camp.Name, err)
	}

	// There are no subscribers from the query. Either all subscribers on the campaign
	// have been processed, or the campaign has changed from 'running' to 'paused' or 'cancelled'.
	if len(subs) == 0 {
		return false, nil
	}

	// Is there a sliding window limit configured?
	hasSliding := p.m.cfg.SlidingWindow &&
		p.m.cfg.SlidingWindowRate > 0 &&
		p.m.cfg.SlidingWindowDuration.Seconds() > 1

	// Push messages.
	for _, s := range subs {
		msg, err := p.newMessage(s)
		if err != nil {
			p.m.log.Printf("error rendering message (%s) (%s): %v", p.camp.Name, s.Email, err)
			// Fork (send retry, SEND-RETRY-SPEC D5) -- a recipient lost to a render
			// failure is recorded like one lost to an exhausted send. Not counted toward
			// MaxSendErrors (D4 counts exhausted sends); the shortfall alert covers it.
			p.recordFailure(s, models.SendFailureStageRender, err)
			continue
		}

		// Push the message to the queue while blocking and waiting until
		// the queue is drained.
		p.m.campMsgQ <- msg

		// Check if the sliding window is active.
		if hasSliding {
			diff := time.Since(p.m.slidingStart)

			// Window has expired. Reset the clock.
			if diff >= p.m.cfg.SlidingWindowDuration {
				p.m.slidingStart = time.Now()
				p.m.slidingCount = 0
			}

			// Have the messages exceeded the limit?
			p.m.slidingCount++
			if p.m.slidingCount >= p.m.cfg.SlidingWindowRate {
				wait := p.m.cfg.SlidingWindowDuration - diff

				p.m.log.Printf("messages exceeded (%d) for the window (%v since %s). Sleeping for %s.",
					p.m.slidingCount,
					p.m.cfg.SlidingWindowDuration,
					p.m.slidingStart.Format(time.RFC822Z),
					wait.Round(time.Second)*1)

				p.m.slidingCount = 0
				time.Sleep(wait)
			}
		}
	}

	return true, nil
}

// OnError keeps track of the number of errors that occur while sending messages
// and pauses the campaign if the error threshold is met.
func (p *pipe) OnError() {
	if p.m.cfg.MaxSendErrors < 1 {
		return
	}

	// If the error threshold is met, pause the campaign.
	// Fork (evergreen) -- an evergreen gets a fresh pipe every tick, so its streak is
	// counted on the manager, not the pipe.
	var count uint64
	if p.camp.Evergreen {
		count = p.m.evergreenErrorInc(p.camp.ID)
	} else {
		count = p.errors.Add(1)
	}
	if int(count) < p.m.cfg.MaxSendErrors {
		return
	}

	p.Stop(true)
	p.m.log.Printf("error count exceeded %d. pausing campaign %s", p.m.cfg.MaxSendErrors, p.camp.Name)
}

// recordFailure (fork, SEND-RETRY-SPEC D5) writes the recipient-level failure record and
// counts it for the completion shortfall message. A store error is logged, never fatal --
// the message's own error line has already been logged, and losing the record must not
// lose the campaign.
func (p *pipe) recordFailure(s models.Subscriber, stage string, cause error) {
	p.failed.Add(1)
	f := models.SendFailure{
		CampaignID:   p.camp.ID,
		SubscriberID: s.ID,
		Email:        s.Email,
		Stage:        stage,
		Error:        cause.Error(),
	}
	if err := p.m.store.RecordSendFailure(f); err != nil {
		p.m.log.Printf("error recording send failure (%s, subscriber %d): %v", p.camp.Name, s.ID, err)
	}
}

// shortfall (fork, SEND-RETRY-SPEC D6) describes a finished campaign that did not reach
// every intended recipient. Empty when there is nothing to say. `to_send` is recomputed
// from live list membership on every scan tick, so a mid-send list edit can raise it
// legitimately -- which is why the text points at the recorded failures: none recorded
// means a list change, not a loss.
func (p *pipe) shortfall(c *models.Campaign) string {
	if c.Evergreen || c.Sent >= c.ToSend {
		return ""
	}
	// The campaign's total, not this pipe's: a resumed campaign's pipe started at zero.
	failed := int64(-1)
	if n, err := p.m.store.CountSendFailures(c.ID); err == nil {
		failed = int64(n)
	} else {
		p.m.log.Printf("error counting send failures (%s): %v", p.camp.Name, err)
		failed = p.failed.Load()
	}
	msg := fmt.Sprintf("sent %d of %d recipients; %d recorded in campaign_send_failures", c.Sent, c.ToSend, failed)
	if failed == 0 {
		msg += " (none recorded: the target lists changed while sending, or the count predates this pipe)"
	}
	return msg
}

// Stop "marks" a campaign as stopped. It doesn't actually stop the processing
// of messages. That happens when every queued message in the campaign is processed,
// marking .wg, the waitgroup counter as done. That triggers cleanup().
func (p *pipe) Stop(withErrors bool) {
	// Already stopped.
	if p.stopped.Load() {
		return
	}

	if withErrors {
		p.withErrors.Store(true)
	}

	p.stopped.Store(true)
}

// newMessage returns a campaign message while internally incrementing the
// number of messages in the pipe wait group so that the status of every
// message can be atomically tracked.
func (p *pipe) newMessage(s models.Subscriber) (CampaignMessage, error) {
	msg, err := p.m.NewCampaignMessage(p.camp, s)
	if err != nil {
		return msg, err
	}

	msg.pipe = p
	p.wg.Add(1)

	return msg, nil
}

// cleanup finishes the campaign and updates the campaign status in the DB
// and also triggers a notification to the admin. This only triggers once
// a pipe's wg counter is fully exhausted, draining all messages in its queue.
func (p *pipe) cleanup() {
	defer func() {
		p.m.pipesMut.Lock()
		delete(p.m.pipes, p.camp.ID)
		p.m.pipesMut.Unlock()
	}()

	// Update campaign's 'sent count.
	// Fork (evergreen) -- last_subscriber_id is the checkpoint of the regular send loop
	// and means nothing for an evergreen; never write it (a later evergreen->regular
	// flip would otherwise resume from a bogus checkpoint).
	lastID := int(p.lastID.Load())
	if p.camp.Evergreen {
		lastID = 0
	}
	if err := p.m.store.UpdateCampaignCounts(p.camp.ID, 0, int(p.sent.Load()), lastID); err != nil {
		p.m.log.Printf("error updating campaign counts (%s): %v", p.camp.Name, err)
	}

	// The campaign was auto-paused due to errors.
	if p.withErrors.Load() {
		if err := p.m.store.UpdateCampaignStatus(p.camp.ID, models.CampaignStatusPaused); err != nil {
			p.m.log.Printf("error updating campaign (%s) status to %s: %v", p.camp.Name, models.CampaignStatusPaused, err)
		} else {
			p.m.log.Printf("set campaign (%s) to %s", p.camp.Name, models.CampaignStatusPaused)
			p.m.recordSystemAction(p.camp, models.CampaignActionAutoPause, models.CampaignStatusPaused, models.CampaignActionReasonTooManyErrors)
		}

		_ = p.m.sendNotif(p.camp, models.CampaignStatusPaused, "Too many errors")
		p.evergreenStopped()
		return
	}

	// The campaign was manually stopped (pause, cancel).
	if p.stopped.Load() {
		p.m.log.Printf("stop processing campaign (%s)", p.camp.Name)
		p.evergreenStopped()
		return
	}

	// Fork (evergreen) -- an empty batch is "nothing to send right now", not the end.
	// The campaign stays 'running' and is re-piped after the idle interval.
	if p.evergreenCleanup() {
		return
	}

	// Campaign wasn't manually stopped and subscribers were naturally exhausted.
	// Fetch the up-to-date campaign status from the DB.
	c, err := p.m.store.GetCampaign(p.camp.ID)
	if err != nil {
		p.m.log.Printf("error fetching campaign (%s) for ending: %v", p.camp.Name, err)
		return
	}

	// If a running campaign has exhausted subscribers, it's finished.
	reason := ""
	if c.Status == models.CampaignStatusRunning || c.Status == models.CampaignStatusScheduled {
		c.Status = models.CampaignStatusFinished
		if err := p.m.store.UpdateCampaignStatus(p.camp.ID, models.CampaignStatusFinished); err != nil {
			p.m.log.Printf("error finishing campaign (%s): %v", p.camp.Name, err)
		} else {
			p.m.log.Printf("campaign (%s) finished", p.camp.Name)
			p.m.recordSystemAction(p.camp, models.CampaignActionFinish, models.CampaignStatusFinished, "")
		}

		// Fork (send retry, SEND-RETRY-SPEC D6) -- a finish that did not reach every
		// recipient is loud: one log line (the CloudWatch alarm's pattern, "campaign
		// shortfall") and the same text in the admin notification. Once per pipe, and a
		// pipe finishes once.
		if reason = p.shortfall(c); reason != "" {
			p.m.log.Printf("campaign shortfall (%s): %s", p.camp.Name, reason)
		}
	} else {
		p.m.log.Printf("finish processing campaign (%s)", p.camp.Name)
	}

	// Notify admin.
	_ = p.m.sendNotif(c, c.Status, reason)
}
