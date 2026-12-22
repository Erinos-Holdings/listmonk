package core

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/knadh/listmonk/internal/review"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
)

// Fork (campaign review, integrations CAMPAIGN-INSPECT-SPEC D2/D5/D12). The review Lambda computes
// the report; the fork starts a job, stores what the Lambda writes back, keeps the append-only
// disposition log, and computes the verdict (internal/review). Nothing here touches the send path.

// ReviewConfig is the live gate configuration, read from koanf by the handler on every call (the
// go-live switch is a settings save + reload, D19).
type ReviewConfig struct {
	URL    string
	Secret string
	// Client posts the job; nil = an 8 s client (the brandtheme precedent).
	Client *http.Client
	// Now stamps X-Review-Timestamp; nil = time.Now.
	Now func() time.Time
}

// ReviewJob is the body the fork POSTs to the Lambda's Function URL (D2).
type ReviewJob struct {
	JobID       string `json:"jobId"`
	CampaignID  int    `json:"campaignId"`
	BundleHash  string `json:"bundleHash"`
	RequestedBy string `json:"requestedBy"`
}

// DispositionIn is one checklist decision as the window posts it.
type DispositionIn struct {
	Key      string `json:"key"`
	RubricID string `json:"rubric_id"`
	Action   string `json:"action"`
	Note     string `json:"note"`
}

// ReviewState is what GET .../reviews/latest returns: the newest row, the whole disposition log
// (newest first), the fork's verdict over that row, and the campaign's CURRENT bundle hash (the
// window and the campaign page read "edited since" from row.bundle_hash != current_hash).
type ReviewState struct {
	Review *models.CampaignReview `json:"review"`
	// Gate is the row the status gate reads -- the newest COMPLETE review of CurrentHash -- with the
	// verdict over it (Stage 4 finding 2): a newer failed/stale row never hides it, so the campaign
	// page and the window agree with the gate. nil when there is none.
	Gate         *ReviewGate                `json:"gate"`
	Dispositions []models.ReviewDisposition `json:"dispositions"`
	Verdict      review.VerdictResult       `json:"verdict"`
	CurrentHash  string                     `json:"current_hash"`
	// Current (fork, NAMING-STANDARD-SPEC §4.7) -- the newest row (Review) was taken at either of
	// the campaign's current hashes (the new formula, or the legacy one over the name at review);
	// false when there is no row. Readers use it for "edited since", never current_hash alone.
	Current bool `json:"current"`
}

// ReviewGate is the gate's row and its verdict.
type ReviewGate struct {
	Review  *models.CampaignReview `json:"review"`
	Verdict review.VerdictResult   `json:"verdict"`
}

var reviewClient = &http.Client{Timeout: 8 * time.Second}

// CampaignListIDs are a campaign's target list ids (from its {id, name} lists JSON).
func CampaignListIDs(cm models.Campaign) []int {
	var ls []struct {
		ID int `json:"id"`
	}
	if len(cm.Lists) > 0 {
		_ = json.Unmarshal(cm.Lists, &ls)
	}
	out := make([]int, 0, len(ls))
	for _, l := range ls {
		if l.ID > 0 {
			out = append(out, l.ID)
		}
	}
	return out
}

// CampaignBundleHash is review.BundleHash over a campaign row and its lists.
func CampaignBundleHash(cm models.Campaign) string {
	return review.BundleHash(cm, CampaignListIDs(cm))
}

func jsonOrNil(b json.RawMessage) any {
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	return string(b)
}

func (c *Core) reviewErr(err error, action string) error {
	c.log.Printf("error %s campaign review: %v", action, err)
	return echo.NewHTTPError(http.StatusInternalServerError,
		c.i18n.Ts("globals.messages.errorFetching", "name", "campaign review", "error", pqErrMsg(err)))
}

// StartCampaignReview hashes the saved campaign, expires dead running rows, refuses a live one
// (409), inserts a running row and POSTs the signed job. A non-202 (or a transport error) marks
// the row failed and answers 502 campaigns.reviewUnavailable.
func (c *Core) StartCampaignReview(cm models.Campaign, requestedBy string, cfg ReviewConfig) (models.CampaignReview, error) {
	if cfg.URL == "" {
		return models.CampaignReview{}, echo.NewHTTPError(http.StatusServiceUnavailable, c.i18n.T("campaigns.reviewNotConfigured"))
	}

	if _, err := c.q.ExpireRunningReviews.Exec(cm.ID); err != nil {
		return models.CampaignReview{}, c.reviewErr(err, "expiring")
	}
	var latest models.CampaignReview
	if err := c.q.GetCampaignReviewLatest.Get(&latest, cm.ID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return models.CampaignReview{}, c.reviewErr(err, "fetching")
	} else if err == nil && latest.Status == models.ReviewStatusRunning {
		return models.CampaignReview{}, echo.NewHTTPError(http.StatusConflict, c.i18n.T("campaigns.reviewRunning"))
	}

	hash := CampaignBundleHash(cm)
	jobID := uuid.Must(uuid.NewV4()).String()
	var row models.CampaignReview
	if err := c.q.InsertCampaignReview.Get(&row, cm.ID, hash, jobID, requestedBy); err != nil {
		// The partial unique index (one running row per campaign) lost a race with another start.
		var pqe *pq.Error
		if errors.As(err, &pqe) && pqe.Code == "23505" {
			return models.CampaignReview{}, echo.NewHTTPError(http.StatusConflict, c.i18n.T("campaigns.reviewRunning"))
		}
		return models.CampaignReview{}, c.reviewErr(err, "inserting")
	}

	body, _ := json.Marshal(ReviewJob{JobID: jobID, CampaignID: cm.ID, BundleHash: hash, RequestedBy: requestedBy})
	if err := postReviewJob(cfg, body); err != nil {
		c.log.Printf("campaign %d: review job %s not accepted: %v", cm.ID, jobID, err)
		var failed models.CampaignReview
		if err2 := c.q.UpdateCampaignReviewResult.Get(&failed, cm.ID, jobID, models.ReviewStatusFailed, nil, "not accepted: "+err.Error()); err2 != nil {
			c.log.Printf("campaign %d: marking review %s failed: %v", cm.ID, jobID, err2)
		}
		return models.CampaignReview{}, echo.NewHTTPError(http.StatusBadGateway, c.i18n.T("campaigns.reviewUnavailable"))
	}
	return row, nil
}

func postReviewJob(cfg ReviewConfig, body []byte) error {
	now := time.Now
	if cfg.Now != nil {
		now = cfg.Now
	}
	client := reviewClient
	if cfg.Client != nil {
		client = cfg.Client
	}
	ts := now().Unix()
	req, err := http.NewRequest(http.MethodPost, cfg.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Review-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("X-Review-Signature", review.Sign(cfg.Secret, ts, body))
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusAccepted {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// AltsTimeout is the alt generation's client timeout (integrations ALT-AUTOGEN-SPEC D2): under
// CloudFront's default 30 s origin timeout in front of the admin UI; the Lambda budgets 18 s from
// its own handler entry, leaving the rest for a cold start.
const AltsTimeout = 28 * time.Second

// maxAltsResponseBytes caps the Lambda's answer read (a real one is a few KB of fixes and a map).
const maxAltsResponseBytes = 1 << 20

var altsClient = &http.Client{Timeout: AltsTimeout}

// ErrReviewNotConfigured is RequestAlts' answer while app.review_url is empty.
var ErrReviewNotConfigured = errors.New("campaign review is not configured")

// RequestAlts POSTs the signed `{mode: "alts", campaignId}` to the review Lambda (review.Sign, exactly
// as postReviewJob signs a job) and returns its JSON verbatim on a 200. Anything else -- a non-200,
// a transport error or a timeout, a body that is not JSON -- is an error. Nothing is stored (D2).
// cfg.Client overrides the 28 s client (tests).
func RequestAlts(cfg ReviewConfig, campaignID int) (json.RawMessage, error) {
	body, _ := json.Marshal(struct {
		Mode       string `json:"mode"`
		CampaignID int    `json:"campaignId"`
	}{"alts", campaignID})
	return postAlts(cfg, body)
}

// MaxAltsSnapshotBytes caps the request body of POST /api/campaigns/alts (integrations
// ALT-ON-INSERT-SPEC D4): 2 MiB; over it the handler answers 413.
const MaxAltsSnapshotBytes = 2 << 20

// RequestAltsSnapshot POSTs the signed `{mode: "alts", snapshot}` (integrations ALT-ON-INSERT-SPEC
// D3/D4): the campaign page's unsaved visual campaign, relayed verbatim -- the Lambda owns every
// validation of its shape. Signed and relayed exactly as RequestAlts (postAlts, the one helper).
// Nothing is stored and nothing of the body is logged.
func RequestAltsSnapshot(cfg ReviewConfig, snapshot json.RawMessage) (json.RawMessage, error) {
	if !json.Valid(snapshot) {
		return nil, errors.New("the snapshot is not JSON")
	}
	// Spliced, not json.Marshal'd: Marshal would HTML-escape the RawMessage (`<` -> <) --
	// equal JSON, but the snapshot is forwarded byte for byte.
	body := make([]byte, 0, len(snapshot)+32)
	body = append(body, `{"mode":"alts","snapshot":`...)
	body = append(body, bytes.TrimSpace(snapshot)...)
	body = append(body, '}')
	return postAlts(cfg, body)
}

// postAlts is the one signing and relay helper for both alt bodies (ALT-ON-INSERT-SPEC D4): the
// review.Sign headers over the body, a 200 relayed verbatim, anything else an error.
func postAlts(cfg ReviewConfig, body []byte) (json.RawMessage, error) {
	return postSigned(cfg, body, altsClient, maxAltsResponseBytes)
}

// DocsAskTimeout is the Docs Ask client timeout (integrations DOCS-ASK-SPEC §3.1, S1): above the
// Lambda's 20 s model budget (measured from its handler entry) and under CloudFront's 30 s origin
// timeout in front of the admin UI; the page's own request waits 30 s.
const DocsAskTimeout = 28 * time.Second

var docsAskClient = &http.Client{Timeout: DocsAskTimeout}

// DocPage is one documentation page sent to the review Lambda: slug = the file name without .html.
type DocPage struct {
	Slug string `json:"slug"`
	HTML string `json:"html"`
}

// RequestDocsAsk POSTs the signed `{mode: "docs", question, lang, docs, app}` (integrations
// DOCS-ASK-SPEC §3.1, DOCS-ASK-V2-SPEC §3.2) through its own 28 s client, signed and relayed exactly
// as the alt bodies (postSigned): a 200's JSON verbatim, anything else an error. Nothing is stored
// and nothing of the question is logged here. cfg.Client overrides the client (tests). app is the
// built in-app corpus (frontend dist/docs-corpus.json), sent as is; there is no runbook key (V2 D1).
func RequestDocsAsk(cfg ReviewConfig, question, lang string, docs []DocPage, app json.RawMessage) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	// The pages are HTML: no < escaping (equal JSON, a smaller body).
	enc.SetEscapeHTML(false)
	if err := enc.Encode(struct {
		Mode     string          `json:"mode"`
		Question string          `json:"question"`
		Lang     string          `json:"lang"`
		Docs     []DocPage       `json:"docs"`
		App      json.RawMessage `json:"app"`
	}{"docs", question, lang, docs, app}); err != nil {
		return nil, err
	}
	return postSigned(cfg, bytes.TrimSpace(buf.Bytes()), docsAskClient, maxAltsResponseBytes)
}

// postSigned signs body (review.Sign headers), POSTs it to the review Lambda through client (or
// cfg.Client) and returns a 200's JSON verbatim; anything else is an error. limit caps the answer
// read (integrations LANGUAGE-CLONE-BUTTON-SPEC B1: the alt and docs callers pass 1 MiB, the
// Language clone's job image route 6 MiB); an answer cut at the limit is not JSON, so an error.
func postSigned(cfg ReviewConfig, body []byte, client *http.Client, limit int64) (json.RawMessage, error) {
	if cfg.URL == "" {
		return nil, ErrReviewNotConfigured
	}
	now := time.Now
	if cfg.Now != nil {
		now = cfg.Now
	}
	if cfg.Client != nil {
		client = cfg.Client
	}
	ts := now().Unix()
	req, err := http.NewRequest(http.MethodPost, cfg.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Review-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("X-Review-Signature", review.Sign(cfg.Secret, ts, body))
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if !json.Valid(out) {
		return nil, errors.New("the review service answered no JSON")
	}
	return json.RawMessage(out), nil
}

// GetLatestReview returns the newest row (nil when none) with the 6-minute expiry applied on read,
// the disposition log, and the fork's verdict over that row.
func (c *Core) GetLatestReview(cm models.Campaign) (ReviewState, error) {
	out := ReviewState{Dispositions: []models.ReviewDisposition{}, CurrentHash: CampaignBundleHash(cm)}
	if _, err := c.q.ExpireRunningReviews.Exec(cm.ID); err != nil {
		return out, c.reviewErr(err, "expiring")
	}
	var row models.CampaignReview
	if err := c.q.GetCampaignReviewLatest.Get(&row, cm.ID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, c.reviewErr(err, "fetching")
	} else if err == nil {
		out.Review = &row
	}
	ds, err := c.GetReviewDispositions(cm.ID)
	if err != nil {
		return out, err
	}
	out.Dispositions = ds
	if out.Review != nil {
		out.Verdict = review.Verdict(json.RawMessage(out.Review.Report), ds)
	} else {
		out.Verdict = review.VerdictResult{Verdict: review.VerdictNone, Blockers: []review.Blocker{}}
	}
	// Fork (naming standard, NAMING-STANDARD-SPEC §4.7) -- the gate row is core.CurrentReview's (either
	// hash), and Current says whether the NEWEST row is a current review of this campaign -- the
	// one flag the campaign page, the window and scripts/inspect-campaign.ts read ("edited since"
	// was row.bundle_hash != current_hash, which a pre-release review fails after the release).
	gate, err := c.CurrentReview(cm)
	if err != nil {
		return out, err
	}
	if gate != nil {
		out.Gate = &ReviewGate{Review: gate, Verdict: review.Verdict(json.RawMessage(gate.Report), ds)}
	}
	if out.Review != nil {
		h, legacy, err := c.ReviewHashes(cm)
		if err != nil {
			return out, err
		}
		out.Current = out.Review.BundleHash == h || out.Review.BundleHash == legacy
	}
	return out, nil
}

// GetReviewDispositions returns a campaign's whole disposition log, newest first.
func (c *Core) GetReviewDispositions(campID int) ([]models.ReviewDisposition, error) {
	ds := []models.ReviewDisposition{}
	if err := c.q.GetReviewDispositions.Select(&ds, campID); err != nil {
		return nil, c.reviewErr(err, "fetching dispositions for")
	}
	return ds, nil
}

// ReviewHashes are the two hashes a CURRENT review of the campaign may carry (fork, integrations
// NAMING-STANDARD-SPEC D12 §4.7): the new formula (review.BundleHash, no name) and the legacy one
// over the name at review -- the campaign's former_names row when one exists (repeated renames
// keep the ORIGINAL name there), else its current name. Legacy acceptance is permanent: a new
// review always stores the new hash, so the legacy hash only ever matches a review written before
// the release, and only while content and lists are unchanged.
func (c *Core) ReviewHashes(cm models.Campaign) (string, string, error) {
	nameAtReview := cm.Name
	var former string
	if err := c.q.GetFormerName.Get(&former, models.NameKindCampaign, cm.ID); err == nil {
		nameAtReview = former
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", "", c.reviewErr(err, "fetching the former name for")
	}
	ids := CampaignListIDs(cm)
	return review.BundleHash(cm, ids), review.LegacyBundleHash(cm, ids, nameAtReview), nil
}

// CurrentReview is the ONE "is this review current" lookup (NAMING-STANDARD-SPEC §4.7): the newest
// COMPLETE review whose bundle_hash is either ReviewHashes value, or nil. Its readers are the Start
// gate (reviewGateReason), GetLatestReview (gate, current) and AddDispositionsAt (today's row).
func (c *Core) CurrentReview(cm models.Campaign) (*models.CampaignReview, error) {
	h, legacy, err := c.ReviewHashes(cm)
	if err != nil {
		return nil, err
	}
	var row models.CampaignReview
	if err := c.q.GetCampaignReviewCurrent.Get(&row, cm.ID, h, legacy); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, c.reviewErr(err, "fetching")
	}
	return &row, nil
}

// GetPreviousReview returns the newest complete row requested before jobID (D14's cache), or nil.
func (c *Core) GetPreviousReview(campID int, jobID string) (*models.CampaignReview, error) {
	var row models.CampaignReview
	if err := c.q.GetCampaignReviewPrevious.Get(&row, campID, jobID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, c.reviewErr(err, "fetching")
	}
	return &row, nil
}

// GetReviewByJob returns one row, or nil.
func (c *Core) GetReviewByJob(campID int, jobID string) (*models.CampaignReview, error) {
	var row models.CampaignReview
	if err := c.q.GetCampaignReviewByJob.Get(&row, campID, jobID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, c.reviewErr(err, "fetching")
	}
	return &row, nil
}

// UpdateReviewProgress stores a running row's progress. A row that is not running is a 409.
func (c *Core) UpdateReviewProgress(campID int, jobID string, progress json.RawMessage) (models.CampaignReview, error) {
	var row models.CampaignReview
	if len(bytes.TrimSpace(progress)) == 0 {
		progress = json.RawMessage(`{}`)
	}
	if err := c.q.UpdateCampaignReviewProgress.Get(&row, campID, jobID, string(progress)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return row, echo.NewHTTPError(http.StatusConflict, c.i18n.T("campaigns.reviewNotRunning"))
		}
		return row, c.reviewErr(err, "updating")
	}
	return row, nil
}

// CompleteReview ends a running row: complete (report), failed (error) or stale. Not running = 409.
func (c *Core) CompleteReview(campID int, jobID, status string, report json.RawMessage, errMsg string) (models.CampaignReview, error) {
	var row models.CampaignReview
	if err := c.q.UpdateCampaignReviewResult.Get(&row, campID, jobID, status, jsonOrNil(report), errMsg); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return row, echo.NewHTTPError(http.StatusConflict, c.i18n.T("campaigns.reviewNotRunning"))
		}
		return row, c.reviewErr(err, "updating")
	}
	return row, nil
}

// AddDispositions appends checklist decisions against the report the gate reads -- the newest
// COMPLETE review of the campaign's CURRENT bundle hash -- or, when there is none (a fix was just
// saved), the newest complete review; a newer failed/stale row never refuses them (Stage 4
// finding 3). It refuses (400) an `accept` of an item the report marks acceptable:false, and any key
// the report does not carry except the pseudo-keys A (the AI-unavailable override) and R (the
// declined rendering-matrix offer). Rows are only ever inserted -- the log is append-only (I4).
//
// Integrations REVIEW-TRIM-SPEC D7: an `accept` of a key whose item names an `override` permission
// (D2.15: campaigns:review_structure) is refused with 403 unless `hasPerm` grants it -- and one
// such key refuses the whole batch (nothing is written). `hasPerm` is the user's permission check
// (the handler passes auth.User.HasPerm); nil grants nothing.
func (c *Core) AddDispositions(cm models.Campaign, userID int, username string, items []DispositionIn, hasPerm func(perm string) bool) ([]models.ReviewDisposition, error) {
	return c.AddDispositionsAt(cm, "", userID, username, items, hasPerm)
}

// AddDispositionsAt is AddDispositions against an explicit review: when `jobID` is set (the window
// posts the job id of the report it SHOWS), the keys are validated against that row -- the
// campaign's own, complete -- and a job of another campaign, or one not complete, is a 400. Without
// it (an older window) the gate/latest rule above applies. A fix that restores a body inspected
// earlier makes the gate row an OLDER report that never carried the key, which refused the fix's
// `fixed` disposition (campaign 258, 2026-11-05). The verdict still reads the gate row.
func (c *Core) AddDispositionsAt(cm models.Campaign, jobID string, userID int, username string, items []DispositionIn, hasPerm func(perm string) bool) ([]models.ReviewDisposition, error) {
	campID := cm.ID
	if len(items) == 0 {
		return nil, echo.NewHTTPError(http.StatusBadRequest, c.i18n.Ts("globals.messages.invalidFields", "name", "items"))
	}
	// Today's row: the gate (core.CurrentReview -- newest complete at either current hash), else the
	// newest complete row.
	current, err := c.CurrentReview(cm)
	if err != nil {
		return nil, err
	}
	if current == nil {
		var latest models.CampaignReview
		if err := c.q.GetCampaignReviewLatestDone.Get(&latest, campID); err == nil {
			current = &latest
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, c.reviewErr(err, "fetching")
		}
	}

	var row models.CampaignReview
	// Re-review F1 (2026-11-05): with a job id, the keys must be items of the NAMED report, and an
	// `accept` must also pass the acceptable/override checks of TODAY's report for a key it carries
	// too -- the stricter wins, so naming an older report can never skip a check the gate imposes
	// (the verdict folds the log by key and does not re-check `override`).
	var strict map[string]review.ItemKey
	if jobID != "" {
		r, err := c.GetReviewByJob(campID, jobID)
		if err != nil {
			return nil, err
		}
		if r == nil || r.Status != models.ReviewStatusComplete {
			return nil, echo.NewHTTPError(http.StatusBadRequest, c.i18n.T("campaigns.reviewUnknownJob"))
		}
		row = *r
		if current != nil && current.JobID != r.JobID {
			if k, err := review.ItemKeys(json.RawMessage(current.Report)); err == nil {
				strict = k
			}
		}
	} else if current != nil {
		row = *current
	} else {
		return nil, echo.NewHTTPError(http.StatusBadRequest, c.i18n.T("campaigns.reviewNoReport"))
	}
	keys, err := review.ItemKeys(json.RawMessage(row.Report))
	if err != nil {
		return nil, echo.NewHTTPError(http.StatusBadRequest, c.i18n.T("campaigns.reviewNoReport"))
	}

	for _, it := range items {
		switch it.Action {
		case models.DispositionAccept, models.DispositionFixme, models.DispositionFixed:
		default:
			return nil, echo.NewHTTPError(http.StatusBadRequest, c.i18n.Ts("globals.messages.invalidFields", "name", "action"))
		}
		if it.Key == review.KeyAI || it.Key == review.KeyR {
			continue
		}
		k, ok := keys[it.Key]
		if !ok {
			return nil, echo.NewHTTPError(http.StatusBadRequest, c.i18n.Ts("campaigns.reviewUnknownKey", "key", it.Key))
		}
		if it.Action == models.DispositionAccept && !k.Acceptable {
			return nil, echo.NewHTTPError(http.StatusBadRequest, c.i18n.Ts("campaigns.reviewNotAcceptable", "id", k.ID))
		}
		if it.Action == models.DispositionAccept && k.Override != "" && (hasPerm == nil || !hasPerm(k.Override)) {
			return nil, echo.NewHTTPError(http.StatusForbidden, c.i18n.Ts("campaigns.reviewOverrideOnly", "id", k.ID, "perm", k.Override))
		}
		if s, ok := strict[it.Key]; ok && it.Action == models.DispositionAccept {
			if !s.Acceptable {
				return nil, echo.NewHTTPError(http.StatusBadRequest, c.i18n.Ts("campaigns.reviewNotAcceptable", "id", s.ID))
			}
			if s.Override != "" && (hasPerm == nil || !hasPerm(s.Override)) {
				return nil, echo.NewHTTPError(http.StatusForbidden, c.i18n.Ts("campaigns.reviewOverrideOnly", "id", s.ID, "perm", s.Override))
			}
		}
	}

	tx, err := c.db.Beginx()
	if err != nil {
		return nil, c.reviewErr(err, "starting")
	}
	defer tx.Rollback()
	var uid any
	if userID > 0 {
		uid = userID
	}
	out := make([]models.ReviewDisposition, 0, len(items))
	for _, it := range items {
		rubricID := it.RubricID
		if k, ok := keys[it.Key]; ok {
			rubricID = k.ID
		} else if rubricID == "" {
			rubricID = it.Key
		}
		var d models.ReviewDisposition
		if err := tx.Stmtx(c.q.InsertReviewDisposition).Get(&d, campID, row.BundleHash, it.Key, rubricID, it.Action, it.Note, uid, username); err != nil {
			return nil, c.reviewErr(err, "recording a disposition for")
		}
		out = append(out, d)
	}
	if err := tx.Commit(); err != nil {
		return nil, c.reviewErr(err, "committing")
	}
	return out, nil
}

// ReviewStats is the Accept-risk log aggregated per rubric id.
func (c *Core) ReviewStats() ([]models.ReviewStat, error) {
	out := []models.ReviewStat{}
	if err := c.q.GetReviewDispositionStats.Select(&out); err != nil {
		return nil, c.reviewErr(err, "aggregating")
	}
	return out, nil
}

// StructureRecordIn is one Inspect run to record (INSPECT-SCOPE-SPEC §2.2). VerifiedAt is
// optional (the one-off backfill preserves the original inspection's date); empty means NOW().
type StructureRecordIn struct {
	Fingerprint string          `json:"fingerprint"`
	CampaignID  *int            `json:"campaign_id"`
	VerifiedAt  *time.Time      `json:"verified_at"`
	TestID      string          `json:"test_id"`
	Components  json.RawMessage `json:"components"`
	Canary      json.RawMessage `json:"canary"`
	Clients     []string        `json:"clients"`
	Roster      []string        `json:"roster"`
	Stage       string          `json:"stage"`
	Modes       []string        `json:"modes"`
}

// PutStructureRecord APPENDS a clean rendering-matrix record (S13) -- never an upsert: a stage-2
// record for a fingerprint never overwrites its stage-1 record.
func (c *Core) PutStructureRecord(in StructureRecordIn, by string) (models.StructureRecord, error) {
	var out models.StructureRecord
	orEmpty := func(b json.RawMessage) string {
		if len(bytes.TrimSpace(b)) == 0 {
			return `{}`
		}
		return string(b)
	}
	strs := func(v []string) pq.StringArray {
		if v == nil {
			return pq.StringArray{}
		}
		return pq.StringArray(v)
	}
	var campID, at any
	if in.CampaignID != nil {
		campID = *in.CampaignID
	}
	if in.VerifiedAt != nil {
		at = *in.VerifiedAt
	}
	if err := c.q.InsertStructureRecord.Get(&out, in.Fingerprint, campID, at, by, in.TestID,
		orEmpty(in.Components), orEmpty(in.Canary), strs(in.Clients), strs(in.Roster), in.Stage, strs(in.Modes)); err != nil {
		return out, c.reviewErr(err, "recording structure for")
	}
	return out, nil
}

// StructureLookup is GET /api/campaigns/structure-verifications/:fingerprint (§2.2): Records is
// EVERY row of the append-only table (the new coverage path); Match and LegacyRecords are the
// v6.2.14 table exactly as the older endpoint served them (the review Lambda's legacy D4 path,
// STRUCTURE_GATE off, reads them).
type StructureLookup struct {
	Match         *models.StructureVerification  `json:"match"`
	Records       []models.StructureRecord       `json:"records"`
	LegacyRecords []models.StructureVerification `json:"legacy_records"`
}

// GetStructureVerification returns the legacy record for fp (nil when none), every legacy record
// newest first, and every append-only record.
func (c *Core) GetStructureVerification(fp string) (StructureLookup, error) {
	out := StructureLookup{Records: []models.StructureRecord{}, LegacyRecords: []models.StructureVerification{}}
	if err := c.q.GetStructureVerifications.Select(&out.LegacyRecords); err != nil {
		return out, c.reviewErr(err, "fetching structure records for")
	}
	if err := c.q.GetStructureRecords.Select(&out.Records); err != nil {
		return out, c.reviewErr(err, "fetching structure records for")
	}
	var match models.StructureVerification
	if err := c.q.GetStructureVerification.Get(&match, fp); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, nil
		}
		return out, c.reviewErr(err, "fetching structure for")
	}
	out.Match = &match
	return out, nil
}
