package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/internal/review"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

// Fork (campaign review, integrations CAMPAIGN-INSPECT-SPEC D2/D6/D7/D12). The Inspect button,
// the review Lambda's write-back, the checklist window's reads and decisions, and the status gate.
// The gate is ON only while app.review_url is non-empty (read live from koanf -- the go-live switch
// is a settings save + app reload, D19); off, every path here but the reads is inert and the Start
// path is exactly the pre-release one.

var reReviewJobID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var reFingerprint = regexp.MustCompile(`^[0-9a-f]{64}$`)

// reviewConfig is the live gate configuration.
func reviewConfig() core.ReviewConfig {
	return core.ReviewConfig{URL: ko.String("app.review_url"), Secret: ko.String("app.review_hmac_secret")}
}

// reviewEnabled reports whether the gate is on.
func reviewEnabled() bool {
	return ko.String("app.review_url") != ""
}

// StartCampaignReview (POST /api/campaigns/:id/reviews) inspects the SAVED campaign: the SPA saves
// first, exactly as Start does (D12).
func (a *App) StartCampaignReview(c echo.Context) error {
	id := getID(c)
	if err := a.checkCampaignPerm(auth.PermTypeManage, id, c); err != nil {
		return err
	}
	cfg := reviewConfig()
	if cfg.URL == "" {
		return echo.NewHTTPError(http.StatusServiceUnavailable, a.i18n.T("campaigns.reviewNotConfigured"))
	}
	cm, err := a.core.GetCampaign(id, "", "")
	if err != nil {
		return err
	}
	user := auth.GetUser(c)
	row, err := a.core.StartCampaignReview(cm, user.Username, cfg)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{row})
}

// GenerateCampaignAlts (POST /api/campaigns/:id/alts) -- integrations ALT-AUTOGEN-SPEC D2: the
// campaign page's alt generation before an inspection. The browser never holds the HMAC secret, so
// the fork signs `{mode: "alts", campaignId}` for the review Lambda and relays its 200 as
// {data: <the Lambda's JSON>}. Same permission as starting a review. 503 while the gate is off;
// anything else from the Lambda is a 502. Nothing is stored here: the page applies and saves.
func (a *App) GenerateCampaignAlts(c echo.Context) error {
	id := getID(c)
	if err := a.checkCampaignPerm(auth.PermTypeManage, id, c); err != nil {
		return err
	}
	out, err := core.RequestAlts(reviewConfig(), id)
	if errors.Is(err, core.ErrReviewNotConfigured) {
		return echo.NewHTTPError(http.StatusServiceUnavailable, a.i18n.T("campaigns.reviewNotConfigured"))
	}
	if err != nil {
		a.log.Printf("campaign %d: alt generation failed: %v", id, err)
		return echo.NewHTTPError(http.StatusBadGateway, a.i18n.T("campaigns.altsUnavailable"))
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// GenerateAltsDraft (POST /api/campaigns/alts) -- integrations ALT-ON-INSERT-SPEC D4: the campaign
// page's in-editor alt generation over its UNSAVED visual campaign. Body `{snapshot: {...}}`; the
// fork checks only that `snapshot` is a JSON object and that the request is at most 2 MiB (413
// over) -- the review Lambda owns every other validation. No campaign is read, so there is no
// per-campaign check (the route's permission is the whole check). Signed by the same helper as
// GenerateCampaignAlts and relayed as {data: <the Lambda's JSON>}; 503 while the gate is off, any
// other failure a 502. Nothing is stored and nothing of the body is logged.
func (a *App) GenerateAltsDraft(c echo.Context) error {
	cfg := reviewConfig()
	if cfg.URL == "" {
		return echo.NewHTTPError(http.StatusServiceUnavailable, a.i18n.T("campaigns.reviewNotConfigured"))
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request().Body, core.MaxAltsSnapshotBytes+1))
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("globals.messages.invalidData"))
	}
	if len(raw) > core.MaxAltsSnapshotBytes {
		return echo.NewHTTPError(http.StatusRequestEntityTooLarge, a.i18n.T("campaigns.altsTooLarge"))
	}
	var req struct {
		Snapshot json.RawMessage `json:"snapshot"`
	}
	if err := json.Unmarshal(raw, &req); err != nil || !isJSONObject(req.Snapshot) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("globals.messages.invalidData"))
	}
	out, err := core.RequestAltsSnapshot(cfg, req.Snapshot)
	if errors.Is(err, core.ErrReviewNotConfigured) {
		return echo.NewHTTPError(http.StatusServiceUnavailable, a.i18n.T("campaigns.reviewNotConfigured"))
	}
	if err != nil {
		// The error only: never the snapshot.
		a.log.Printf("draft alt generation failed: %v", err)
		return echo.NewHTTPError(http.StatusBadGateway, a.i18n.T("campaigns.altsUnavailable"))
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// isJSONObject reports whether raw is a JSON object (not null, an array or a scalar).
func isJSONObject(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && t[0] == '{' && json.Valid(t)
}

// GetCampaignReviewLatest (GET /api/campaigns/:id/reviews/latest) -- the window's and the campaign
// page's one read: the newest row, the disposition log, the fork's verdict, the current hash.
func (a *App) GetCampaignReviewLatest(c echo.Context) error {
	id := getID(c)
	if err := a.checkCampaignPerm(auth.PermTypeGet, id, c); err != nil {
		return err
	}
	cm, err := a.core.GetCampaign(id, "", "")
	if err != nil {
		return err
	}
	out, err := a.core.GetLatestReview(cm)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// GetCampaignReviewPrevious (GET /api/campaigns/:id/reviews/previous?before=<jobId>) -- the review
// Lambda's A-tier cache source (D14). null when there is none.
func (a *App) GetCampaignReviewPrevious(c echo.Context) error {
	id := getID(c)
	before := c.QueryParam("before")
	if !reReviewJobID.MatchString(before) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "before"))
	}
	row, err := a.core.GetPreviousReview(id, before)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{row})
}

// validateCompleteReport checks the SHAPE of a complete report (the rubric's id list is the
// Lambda's, D17): v == 1, the bundle hash is the row's, items non-empty, each with id/tier/verdict.
func validateCompleteReport(report json.RawMessage, rowHash string) error {
	var r struct {
		V          *int   `json:"v"`
		BundleHash string `json:"bundleHash"`
		Items      []struct {
			ID      string `json:"id"`
			Tier    string `json:"tier"`
			Verdict string `json:"verdict"`
		} `json:"items"`
	}
	if err := json.Unmarshal(report, &r); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "report is not a JSON object")
	}
	if r.V == nil || *r.V != 1 {
		return echo.NewHTTPError(http.StatusBadRequest, "report.v must be 1")
	}
	if r.BundleHash != rowHash {
		return echo.NewHTTPError(http.StatusBadRequest, "report.bundleHash does not match the review")
	}
	if len(r.Items) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "report.items is empty")
	}
	for i, it := range r.Items {
		if it.ID == "" || it.Tier == "" || it.Verdict == "" {
			return echo.NewHTTPError(http.StatusBadRequest, "report.items["+itoaInt(i)+"] needs id, tier and verdict")
		}
	}
	return nil
}

func itoaInt(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// PatchCampaignReview (PATCH /api/campaigns/:id/reviews/:jobId) -- the review Lambda's write-back:
// {status:"running", progress} | {status:"complete", report} | {status:"failed", error} |
// {status:"stale"}. Only a running row moves; anything else is a 409 (a replayed job, or a job
// the 6-minute expiry already failed).
func (a *App) PatchCampaignReview(c echo.Context) error {
	id := getID(c)
	jobID := c.Param("jobId")
	if !reReviewJobID.MatchString(jobID) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "jobId"))
	}
	var req struct {
		Status   string          `json:"status"`
		Progress json.RawMessage `json:"progress"`
		Report   json.RawMessage `json:"report"`
		Error    string          `json:"error"`
	}
	if err := json.NewDecoder(c.Request().Body).Decode(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "body"))
	}
	row, err := a.core.GetReviewByJob(id, jobID)
	if err != nil {
		return err
	}
	if row == nil {
		return echo.NewHTTPError(http.StatusNotFound, a.i18n.Ts("globals.messages.notFound", "name", "review"))
	}

	var out models.CampaignReview
	switch req.Status {
	case models.ReviewStatusRunning:
		out, err = a.core.UpdateReviewProgress(id, jobID, req.Progress)
	case models.ReviewStatusComplete:
		if row.Status != models.ReviewStatusRunning {
			return echo.NewHTTPError(http.StatusConflict, a.i18n.T("campaigns.reviewNotRunning"))
		}
		if err := validateCompleteReport(req.Report, row.BundleHash); err != nil {
			return err
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, req.Report); err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "report is not valid JSON")
		}
		out, err = a.core.CompleteReview(id, jobID, models.ReviewStatusComplete, compact.Bytes(), "")
	case models.ReviewStatusFailed:
		msg := req.Error
		if msg == "" {
			msg = "failed"
		}
		if len(msg) > 2000 {
			msg = msg[:2000]
		}
		out, err = a.core.CompleteReview(id, jobID, models.ReviewStatusFailed, nil, msg)
	case models.ReviewStatusStale:
		out, err = a.core.CompleteReview(id, jobID, models.ReviewStatusStale, nil, "edited since the inspection started")
	default:
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "status"))
	}
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// PostReviewDispositions (POST /api/campaigns/:id/reviews/dispositions) appends checklist decisions.
func (a *App) PostReviewDispositions(c echo.Context) error {
	id := getID(c)
	if err := a.checkCampaignPerm(auth.PermTypeManage, id, c); err != nil {
		return err
	}
	// Integrations REVIEW-TRIM-2 (post-release, 2026-11-05): an optional `job_id` -- the job of the
	// report the window shows -- names the review the keys are validated against (core
	// AddDispositionsAt); absent (an older window), the gate/latest rule applies.
	var req struct {
		Items []core.DispositionIn `json:"items"`
		JobID string               `json:"job_id"`
	}
	if err := json.NewDecoder(c.Request().Body).Decode(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "items"))
	}
	if req.JobID != "" && !reReviewJobID.MatchString(req.JobID) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "job_id"))
	}
	cm, err := a.core.GetCampaign(id, "", "")
	if err != nil {
		return err
	}
	user := auth.GetUser(c)
	// INSPECT-SCOPE-SPEC S7/§2.4: accepting an unverified rendering structure (R#<fp>, or the
	// legacy R) is structure-admin only; one such row refuses the whole batch (the window never
	// stages one for a user without the permission, so no decisions are lost).
	if !user.HasPerm(auth.PermCampaignsReviewStructure) {
		for _, it := range req.Items {
			if it.Action == models.DispositionAccept && isStructureKey(it.Key) {
				return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("campaigns.review.structureAdminOnly"))
			}
		}
	}
	// REVIEW-TRIM-SPEC D7: the item-level override (D2.15's campaigns:review_structure) is enforced
	// in core, where the report is at hand; the user's permission check goes in with the batch.
	out, err := a.core.AddDispositionsAt(cm, req.JobID, user.ID, user.Username, req.Items, user.HasPerm)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// maxStructureRecordBytes caps a structure record PUT (a real one is a few KB: components, the
// canary map, ~106 client ids twice).
const maxStructureRecordBytes = 1 << 20

// isStructureKey: the D4.2 structure finding key (R#<hash>) or the legacy pseudo-key R.
func isStructureKey(k string) bool {
	return k == review.KeyR || strings.HasPrefix(k, review.KeyR+"#")
}

// GetReviewStats (GET /api/campaigns/reviews/stats) -- the Accept-risk rate per rubric id.
func (a *App) GetReviewStats(c echo.Context) error {
	out, err := a.core.ReviewStats()
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// PutStructureVerification (PUT /api/campaigns/structure-verifications) APPENDS a clean rendering-
// matrix record (INSPECT-SCOPE-SPEC §2.2, S13) -- structure-admin only (§2.4; the route also
// requires it).
func (a *App) PutStructureVerification(c echo.Context) error {
	user := auth.GetUser(c)
	if !user.HasPerm(auth.PermCampaignsReviewStructure) {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.T("campaigns.review.structureAdminOnly"))
	}
	var req core.StructureRecordIn
	body := http.MaxBytesReader(c.Response(), c.Request().Body, maxStructureRecordBytes)
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "body"))
	}
	// The canary is the record's whole vouching basis: a non-empty map of key -> hash strings.
	var canary map[string]string
	if err := json.Unmarshal(req.Canary, &canary); err != nil || len(canary) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "canary"))
	}
	for k, v := range canary {
		if k == "" || v == "" {
			return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "canary"))
		}
	}
	if !reFingerprint.MatchString(req.Fingerprint) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "fingerprint"))
	}
	if req.TestID == "" || len(req.TestID) > 200 {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "test_id"))
	}
	switch req.Stage {
	case "1", "2", "all":
	default:
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "stage"))
	}
	if len(req.Clients) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "clients"))
	}
	for _, m := range req.Modes {
		if m != "light" && m != "dark" {
			return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "modes"))
		}
	}
	out, err := a.core.PutStructureRecord(req, user.Username)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// GetStructureVerification (GET /api/campaigns/structure-verifications/:fingerprint) --
// {match, records, legacy_records}: records = every append-only record (INSPECT-SCOPE-SPEC §2.2);
// match and legacy_records = the v6.2.14 table as before (the Lambda's legacy D4 path).
func (a *App) GetStructureVerification(c echo.Context) error {
	fp := c.Param("fingerprint")
	if !reFingerprint.MatchString(fp) {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", "fingerprint"))
	}
	out, err := a.core.GetStructureVerification(fp)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// reviewGate (D6) refuses a transition INTO running or scheduled (Start, Schedule, Resume) unless
// the newest COMPLETE review for the campaign's CURRENT bundle hash has verdict pass. A no-op while
// app.review_url is empty (the dark deploy) and for type=optin (D1.7b). HTTP-handler-only like the
// footer guard: evergreen ticking, internal restarts and test sends never reach it. Runs after the
// footer guard and before the DB write.
func (a *App) reviewGate(id int, next string) error {
	if next != models.CampaignStatusRunning && next != models.CampaignStatusScheduled {
		return nil
	}
	if !reviewEnabled() {
		return nil
	}
	cm, err := a.core.GetCampaign(id, "", "")
	if err != nil {
		return err
	}
	_, reason, _, err := a.reviewGateReason(cm)
	if err != nil {
		return err
	}
	if reason != "" {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("campaigns.reviewRequired", "reason", reason))
	}
	return nil
}

// reviewGateReason is the gate's one verdict computation (integrations LIST-START-GLYPH-SPEC D2),
// shared by reviewGate and the campaigns list's review_passed: "" = pass (or type=optin, never
// gated), otherwise the i18n refusal reason. cm is the campaign row (c.* + lists), which is all
// CampaignBundleHash reads.
//
// Fork (integrations CAMPAIGN-INSPECT-ROW-SPEC D1) -- it also returns the branch's state code
// (reviewState*; "" for optin) and, for blocked only, the blocker count, read by the campaigns
// list's review_state / review_blockers. Each branch maps to exactly one code; the reason text and
// the gate's refuse-iff-reason rule are unchanged (failed keeps "not inspected").
func (a *App) reviewGateReason(cm models.Campaign) (code, reason string, blockers int, err error) {
	if cm.Type == models.CampaignTypeOptin {
		return "", "", 0, nil
	}

	id := cm.ID
	// Fork (naming standard, NAMING-STANDARD-SPEC §4.7) -- core.CurrentReview, the one lookup: a
	// review at the new hash or at the legacy hash over the name at review (a renamed, unedited
	// campaign's pre-release Inspect stays current).
	row, err := a.core.CurrentReview(cm)
	if err != nil {
		return "", "", 0, err
	}
	if row == nil {
		state, err := a.core.GetLatestReview(cm)
		if err != nil {
			return "", "", 0, err
		}
		switch {
		case state.Review == nil:
			return reviewStateNone, a.i18n.T("campaigns.reviewReasonNotInspected"), 0, nil
		case state.Review.Status == models.ReviewStatusRunning:
			return reviewStateRunning, a.i18n.T("campaigns.reviewReasonRunning"), 0, nil
		case !state.Current:
			return reviewStateEdited, a.i18n.T("campaigns.reviewReasonEdited"), 0, nil
		default:
			return reviewStateFailed, a.i18n.T("campaigns.reviewReasonNotInspected"), 0, nil
		}
	}

	ds, err := a.core.GetReviewDispositions(id)
	if err != nil {
		return "", "", 0, err
	}
	v := review.Verdict(json.RawMessage(row.Report), ds)
	if v.Verdict != review.VerdictPass {
		return reviewStateBlocked, a.i18n.Ts("campaigns.reviewReasonBlocked", "n", itoaInt(len(v.Blockers))), len(v.Blockers), nil
	}
	return reviewStatePassed, "", 0, nil
}

// The list rows' review_state codes (integrations CAMPAIGN-INSPECT-ROW-SPEC D1).
const (
	reviewStatePassed  = "passed"
	reviewStateBlocked = "blocked"
	reviewStateNone    = "none"
	reviewStateRunning = "running"
	reviewStateEdited  = "edited"
	reviewStateFailed  = "failed"
)

// reviewGuardOnEdit (D6's save-path rule, the footer guard's own hole): a SCHEDULED campaign is
// claimed by the scheduler by SQL with no further transition, so while the gate is on a save that
// changes its bundle hash is refused -- Unschedule -> edit -> Inspect -> Schedule is the path. An
// unchanged-hash save passes. `paused` needs no rule: Resume is a status PUT.
func (a *App) reviewGuardOnEdit(stored models.Campaign, storedHash string, incoming campReq) error {
	if !reviewEnabled() || stored.Status != models.CampaignStatusScheduled || stored.Type == models.CampaignTypeOptin {
		return nil
	}
	next := incoming.Campaign
	if next.Attribs == nil {
		// update-campaign COALESCEs a NULL attribs bind: the stored map is what would be kept.
		next.Attribs = stored.Attribs
	}
	if review.BundleHash(next, incoming.ListIDs) != storedHash {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.reviewUnscheduleFirst"))
	}
	return nil
}
