package main

import (
	"database/sql"
	"log"
	"runtime/debug"
	"sync"

	"github.com/gofrs/uuid/v5"
	"github.com/jmoiron/sqlx"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/internal/linkresolve"
	"github.com/knadh/listmonk/internal/manager"
	"github.com/knadh/listmonk/internal/media"
	"github.com/knadh/listmonk/models"
	"github.com/lib/pq"
)

// store implements DataSource over the primary
// database.
type store struct {
	queries *models.Queries
	core    *core.Core
	media   media.Store
	// Fork (shop-link rate, integrations SHOP-LINK-RATE-SPEC D4) -- where a swallowed audience
	// snapshot error is logged.
	log *log.Logger
	// Fork (shop-link frozen, integrations SHOP-LINK-FROZEN-SPEC D3) -- the snapshot runs in its own
	// transaction on db, in a goroutine tracked by snapshots (the tests Wait on it).
	db        *sqlx.DB
	snapshots sync.WaitGroup
	// Fork (utm_campaign frozen at first send, integrations CAMPAIGN-GROUP-RENAME-SPEC D10) -- the
	// freeze's owner (the slug resolver's); nil = no claim hook (the tests that build a bare store).
	utm *linkFallbacks
}

type runningCamp struct {
	CampaignID       int    `db:"campaign_id"`
	CampaignType     string `db:"campaign_type"`
	LastSubscriberID int    `db:"last_subscriber_id"`
	MaxSubscriberID  int    `db:"max_subscriber_id"`
	ListID           int    `db:"list_id"`
	// Fork (multi-language campaigns) -- attribs.lang, NULL = everyone.
	Lang sql.NullString `db:"lang"`
}

func newManagerStore(q *models.Queries, c *core.Core, m media.Store, db *sqlx.DB, lo *log.Logger, lf *linkFallbacks) *store {
	return &store{
		queries: q,
		core:    c,
		media:   m,
		db:      db,
		log:     lo,
		utm:     lf,
	}
}

// NextCampaigns retrieves active campaigns ready to be processed excluding
// campaigns that are also being processed. Additionally, it takes a map of campaignID:sentCount
// of campaigns that are being processed and updates them in the DB.
func (s *store) NextCampaigns(currentIDs []int64, sentCounts []int64) ([]*models.Campaign, error) {
	var out []*models.Campaign
	err := s.queries.NextCampaigns.Select(&out, pq.Int64Array(currentIDs), pq.Int64Array(sentCounts))
	if err != nil {
		return out, err
	}

	// Fork (shop-link rate, integrations SHOP-LINK-RATE-SPEC D4) -- after the claim, snapshot each
	// broadcast's audience by shop-link kind per brand its body names. The query inserts only when
	// the campaign has no snapshot yet, so a re-claim (pause/resume, restart, full pipe) is a no-op.
	// Evergreens are never snapshotted (their audience is the campaign_sends trickle, and an idle
	// one is returned every tick). A failure is logged and swallowed -- it never blocks the send.
	// Fork (shop-link frozen, integrations SHOP-LINK-FROZEN-SPEC D3) -- each snapshot runs in its
	// own goroutine so the scan loop never waits on it, tracked by s.snapshots, and a panic inside
	// it is recovered and logged (the sender's hot path shares this process). The brands are read
	// from the body HERE, synchronously (Stage 4 F1): the manager goes on to newPipe(c) ->
	// LoadInlineImages, which assigns c.Body, so the goroutine holds no pointer into the campaign --
	// only its id, name and brands. No shop-link expression in the body = no goroutine, no query.
	for _, c := range out {
		if c.Evergreen {
			continue
		}
		brands := linkresolve.ShopLinkBrands(linkresolve.Expressions(models.TransformTrackLinks(c.Body, c.ContentType)))
		if len(brands) == 0 {
			continue
		}
		s.snapshots.Add(1)
		go func(id int, name string, brands []string) {
			defer s.snapshots.Done()
			defer func() {
				if r := recover(); r != nil {
					s.logf("panic snapshotting shop-link audience for campaign %d (%s): %v\n%s", id, name, r, debug.Stack())
				}
			}()
			s.snapshotShopLinkAudience(id, name, brands)
		}(c.ID, c.Name, brands)
	}

	// Fork (utm_campaign frozen at first send, integrations CAMPAIGN-GROUP-RENAME-SPEC D10) -- every
	// start (direct, scheduled, an automation) is returned here; freeze each returned campaign that
	// has no campaign_utm row yet. Inert to the send: out is never changed or reordered, and every
	// error or panic is logged and swallowed.
	s.freezeClaimed(out)
	return out, nil
}

// freezeClaimed is D10's hook: one read of which claimed ids have no campaign_utm row, then
// linkFallbacks.freezeUTM for each over its full row (the claim's row carries no lists). A campaign
// whose cached brand-mapping entry is fresh and unmapped is skipped (an idle automation comes back
// every scan), so an unresolved one is retried at most once per linkCacheTTL. A broadcast it could
// not freeze is tried again at its next claim. Written whatever app.utm_enable / app.utm_params say.
func (s *store) freezeClaimed(out []*models.Campaign) {
	if s.utm == nil || len(out) == 0 {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			s.logf("panic freezing utm_campaign at the claim: %v\n%s", r, debug.Stack())
		}
	}()

	ids := make([]int, 0, len(out))
	for _, c := range out {
		if c != nil {
			ids = append(ids, c.ID)
		}
	}
	missing, err := s.core.UnfrozenCampaignIDs(ids)
	if err != nil {
		s.logf("error reading frozen utm_campaign rows at the claim: %v", err)
		return
	}
	for _, id := range missing {
		if s.utm.knownUnmapped(id) {
			continue
		}
		full, err := s.core.GetCampaign(id, "", "")
		if err != nil {
			s.logf("error loading campaign %d to freeze its utm_campaign: %v", id, err)
			continue
		}
		if _, _, err := s.utm.freezeUTM(full); err != nil {
			s.logf("error freezing utm_campaign for campaign %d: %v", id, err)
		}
	}
}

// snapshotShopLinkAudience runs the D2 snapshot for one claimed broadcast (fork, shop-link rate,
// integrations SHOP-LINK-RATE-SPEC D2/D3) over the brands its body names.
// Fork (shop-link frozen, integrations SHOP-LINK-FROZEN-SPEC D2/D3) -- the one statement writes the
// recipient rows and the summary; it runs in an explicit transaction under SET LOCAL
// statement_timeout = '60s' (a SET LOCAL outside a transaction is a no-op), so any error, a timeout
// included, rolls back and nothing partial exists. The error is logged and dropped.
func (s *store) snapshotShopLinkAudience(id int, name string, brands []string) {
	if err := s.runShopLinkSnapshot(id, brands); err != nil {
		s.logf("error snapshotting shop-link audience for campaign %d (%s): %v", id, name, err)
	}
}

// runShopLinkSnapshot is the D3 transaction (the internal/core/brand_rows.go tx.Stmtx shape).
func (s *store) runShopLinkSnapshot(campID int, brands []string) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL statement_timeout = '60s'`); err != nil {
		return err
	}
	if _, err := tx.Stmtx(s.queries.SnapshotCampaignShopLinkAudience).Exec(campID, pq.StringArray(brands)); err != nil {
		return err
	}
	return tx.Commit()
}

// logf writes to the store's logger when it has one.
func (s *store) logf(format string, args ...any) {
	if s.log != nil {
		s.log.Printf(format, args...)
	}
}

// NextSubscribers retrieves a subset of subscribers of a given campaign.
// Since batches are processed sequentially, the retrieval is ordered by ID,
// and every batch takes the last ID of the last batch and fetches the next
// batch above that.
func (s *store) NextSubscribers(campID, limit int) ([]models.Subscriber, error) {
	var camps []runningCamp
	if err := s.queries.GetRunningCampaign.Select(&camps, campID); err != nil {
		return nil, err
	}

	var listIDs []int
	for _, c := range camps {
		listIDs = append(listIDs, c.ListID)
	}

	if len(listIDs) == 0 {
		return nil, nil
	}

	var out []models.Subscriber
	err := s.queries.NextCampaignSubscribers.Select(&out, camps[0].CampaignID, camps[0].CampaignType, camps[0].LastSubscriberID, camps[0].MaxSubscriberID, pq.Array(listIDs), limit, camps[0].Lang)
	return out, err
}

// NextEvergreenSubscribers retrieves the next batch of eligible subscribers for an
// evergreen campaign, recording the batch in campaign_sends in the same statement.
// Fork (evergreen) -- see queries/evergreen.sql.
func (s *store) NextEvergreenSubscribers(campID, limit int) ([]models.Subscriber, error) {
	var out []models.Subscriber
	err := s.queries.NextEvergreenSubscribers.Select(&out, campID, limit)
	return out, err
}

// MarkEvergreenSent records a delivery attempt on a claimed evergreen send.
func (s *store) MarkEvergreenSent(campID, subID int) error {
	_, err := s.queries.MarkEvergreenSent.Exec(campID, subID)
	return err
}

// ReleaseEvergreenClaim gives back a claim whose message was dropped unattempted.
func (s *store) ReleaseEvergreenClaim(campID, subID int) error {
	_, err := s.queries.ReleaseEvergreenClaim.Exec(campID, subID)
	return err
}

// RecordSendFailure appends a recipient the campaign could not reach.
// Fork (send retry, SEND-RETRY-SPEC D5).
func (s *store) RecordSendFailure(f models.SendFailure) error {
	_, err := s.queries.RecordSendFailure.Exec(f.CampaignID, f.SubscriberID, f.Email, f.Stage, f.Error)
	return err
}

// MarkResendAttempted stamps a claimed re-send: sent_at when errMsg is "", else error. Fork
// (full-mailbox retry, integrations MAILBOX-FULL-RETRY-SPEC D6) -- queries/resends.sql.
func (s *store) MarkResendAttempted(campID, subID int, errMsg string) error {
	var e any
	if errMsg != "" {
		e = errMsg
	}
	_, err := s.queries.MarkResendAttempted.Exec(campID, subID, e)
	return err
}

// CountSendFailures returns the number of recipients recorded as not reached for a campaign.
func (s *store) CountSendFailures(campID int) (int, error) {
	var n int
	err := s.queries.CountSendFailures.Get(&n, campID)
	return n, err
}

// GetCampaign fetches a campaign from the database.
func (s *store) GetCampaign(campID int) (*models.Campaign, error) {
	var out = &models.Campaign{}
	err := s.queries.GetCampaign.Get(out, campID, nil, nil, "default")
	return out, err
}

// UpdateCampaignStatus updates a campaign's status.
func (s *store) UpdateCampaignStatus(campID int, status string) error {
	_, err := s.queries.UpdateCampaignStatus.Exec(campID, status)
	return err
}

// RecordCampaignAction (fork, campaign action log, integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC D5)
// writes the sender's best-effort system row after its own status write succeeded. Never touches
// the claim (next-campaigns) or update-campaign-status (hazard 1).
func (s *store) RecordCampaignAction(campID int, action, status, reason string) error {
	return s.core.RecordSystemCampaignAction(campID, action, status, reason)
}

// UpdateCampaignCounts updates a campaign's status.
func (s *store) UpdateCampaignCounts(campID int, toSend int, sent int, lastSubID int) error {
	_, err := s.queries.UpdateCampaignCounts.Exec(campID, toSend, sent, lastSubID)
	return err
}

// GetAttachment fetches a media attachment blob.
func (s *store) GetAttachment(mediaID int) (models.Attachment, error) {
	m, err := s.core.GetMedia(mediaID, "", "", s.media)
	if err != nil {
		return models.Attachment{}, err
	}

	b, err := s.media.GetBlob(m.URL)
	if err != nil {
		return models.Attachment{}, err
	}

	return models.Attachment{
		Name:    m.Filename,
		Content: b,
		Header:  manager.MakeAttachmentHeader(m.Filename, "base64", m.ContentType),
	}, nil
}

// GetInlineAttachmentByFilename fetches a media item by filename and returns
// it as an inline attachment along with the Content-ID value. The lookup is
// uniform across filesystem and S3 providers because both use the same media
// store interface; the first match for a given filename is returned.
func (s *store) GetInlineAttachmentByFilename(filename string) (models.Attachment, string, error) {
	m, err := s.core.GetMedia(0, "", filename, s.media)
	if err != nil {
		return models.Attachment{}, "", err
	}

	b, err := s.media.GetBlob(m.URL)
	if err != nil {
		return models.Attachment{}, "", err
	}

	cid := manager.MakeContentID(m.Filename)
	return models.Attachment{
		Name:     m.Filename,
		Content:  b,
		Header:   manager.MakeInlineAttachmentHeader(m.Filename, "", m.ContentType, cid),
		IsInline: true,
	}, cid, nil
}

// CreateLink registers a URL with a UUID for tracking clicks and returns the UUID.
func (s *store) CreateLink(url string) (string, error) {
	// Create a new UUID for the URL. If the URL already exists in the DB
	// the UUID in the database is returned.
	uu, err := uuid.NewV4()
	if err != nil {
		return "", err
	}

	var out string
	if err := s.queries.CreateLink.Get(&out, uu, url); err != nil {
		return "", err
	}

	return out, nil
}

// RecordBounce records a bounce event and returns the bounce count.
func (s *store) RecordBounce(b models.Bounce) (int64, int, error) {
	var res = struct {
		SubscriberID int64 `db:"subscriber_id"`
		Num          int   `db:"num"`
	}{}

	err := s.queries.UpdateCampaignStatus.Select(&res,
		b.SubscriberUUID,
		b.Email,
		b.CampaignUUID,
		b.Type,
		b.Source,
		b.Meta)

	return res.SubscriberID, res.Num, err
}

// BlocklistSubscriber blocklists a subscriber permanently.
func (s *store) BlocklistSubscriber(id int64) error {
	_, err := s.queries.BlocklistSubscribers.Exec(pq.Int64Array{id})
	return err
}

// DeleteSubscriber deletes a subscriber from the DB.
func (s *store) DeleteSubscriber(id int64) error {
	_, err := s.queries.DeleteSubscribers.Exec(pq.Int64Array{id})
	return err
}
