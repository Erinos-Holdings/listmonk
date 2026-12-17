package main

// Fork (campaign mode Phase 5, integrations listmonk/CAMPAIGN-GROUP-EDIT-SPEC D1-D7) -- the group Edit:
// one form of the fields every language of a send shares, written for the whole set at once.
//
//	GET /api/campaigns/:id/set   the anchor's set, for the form
//	PUT /api/campaigns/:id/set   preview or write a change, all or nothing
//
// Both under PUT /api/campaigns/:id's route permission (campaigns:manage_all, campaigns:manage). The
// endpoint gives nothing the per-campaign endpoints do not (D7): every member passes its own manage
// check, the status rules are the campaign form's (campaignSetFields), every row is judged by the
// form's own validator and guards, and the only status change is scheduled -> draft when a send time
// is cleared. The grouping rule is internal/core/campaign_groups.go's, never re-derived.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/internal/manager"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	"gopkg.in/volatiletech/null.v6"
)

// The field ids (D2) -- the API's and the code's one vocabulary.
const (
	setFieldName         = "name"
	setFieldSendAt       = "send_at"
	setFieldTags         = "tags"
	setFieldFromEmail    = "from_email"
	setFieldSmartSending = "smart_sending"
	setFieldPromoCode    = "promo_code"
	setFieldPromoStep    = "promo_step"
	setFieldPromoTags    = "promo_tags"
	setFieldAudience     = "audience"
	setFieldSilentSkip   = "silent_skip"
)

// The per-member reasons (D5).
const (
	setReasonNotApplicable    = "notApplicable"
	setReasonStarted          = "started"
	setReasonStartedAdminOnly = "startedAdminOnly"
	setReasonExempt           = "exempt"
	setReasonUnscheduleFirst  = "unscheduleFirst"
	setReasonInvalid          = "invalid"
)

// setApplies is D3's "Applies to" column.
type setApplies int

const (
	setAppliesEvery        setApplies = iota // every member
	setAppliesNotEvergreen                   // not an evergreen
	setAppliesBroadcast                      // not evergreen and not type optin
)

// setWritable is D3's "Writable when" column.
type setWritable int

const (
	setWritableName        setWritable = iota // the name grant (admin renamer: any status; else editable), never an exempt name
	setWritableAny                            // any status
	setWritableEditable                       // draft, paused, scheduled (canEditCampaign)
	setWritableDraftPaused                    // draft or paused -- a hashed field (the campaign form's promoEditable / audienceEditable / silentSkipEditable)
)

// campaignSetField is one row of the field table (D3).
type campaignSetField struct {
	ID       string `json:"id"`
	Hashed   bool   `json:"hashed"`
	applies  setApplies
	writable setWritable
}

// campaignSetFields is THE field table (D3, one home): which members a field applies to, when it is
// writable and whether it is in the Inspect bundle hash. The page reads `fields` (id, hashed) from
// the GET and never holds a copy; the E7 test pins `hashed` against review.BundleHash.
var campaignSetFields = []campaignSetField{
	{ID: setFieldName, applies: setAppliesEvery, writable: setWritableName},
	{ID: setFieldSendAt, applies: setAppliesNotEvergreen, writable: setWritableEditable},
	{ID: setFieldTags, applies: setAppliesEvery, writable: setWritableAny},
	{ID: setFieldFromEmail, applies: setAppliesEvery, writable: setWritableEditable},
	{ID: setFieldSmartSending, applies: setAppliesBroadcast, writable: setWritableEditable},
	{ID: setFieldPromoCode, applies: setAppliesBroadcast, writable: setWritableDraftPaused, Hashed: true},
	{ID: setFieldPromoStep, applies: setAppliesBroadcast, writable: setWritableDraftPaused, Hashed: true},
	{ID: setFieldPromoTags, applies: setAppliesBroadcast, writable: setWritableDraftPaused, Hashed: true},
	{ID: setFieldAudience, applies: setAppliesBroadcast, writable: setWritableDraftPaused, Hashed: true},
	{ID: setFieldSilentSkip, applies: setAppliesBroadcast, writable: setWritableDraftPaused, Hashed: true},
}

func setFieldByID(id string) (campaignSetField, bool) {
	for _, f := range campaignSetFields {
		if f.ID == id {
			return f, true
		}
	}
	return campaignSetField{}, false
}

// campaignSetBeforeLock is the E11 test hook: run just before the write's row lock. nil in production.
var campaignSetBeforeLock func()

// setChanges is a decoded `changes` object (D4): has names the fields present (absent = not changed).
type setChanges struct {
	has map[string]bool

	name         string
	sendAt       null.Time
	tagsAdd      []string
	tagsRemove   []string
	fromEmail    string
	smartSending bool
	promoCode    string
	promoStep    int // 0 = clear
	promoTags    []string
	audience     string
	silentSkip   bool
}

type campaignSetReq struct {
	Expect  []int                      `json:"expect"`
	Preview bool                       `json:"preview"`
	Changes map[string]json.RawMessage `json:"changes"`
}

type setSkip struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

type setBlock struct {
	Field   string `json:"field"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type setMemberOut struct {
	ID          int        `json:"id"`
	Name        string     `json:"name"`
	Lang        string     `json:"lang"`
	Status      string     `json:"status"`
	Will        []string   `json:"will"`
	Skipped     []setSkip  `json:"skipped"`
	Blocked     []setBlock `json:"blocked"`
	Unschedules bool       `json:"unschedules"`
}

type campaignSetResp struct {
	Members   []setMemberOut `json:"members"`
	Collision bool           `json:"collision"`
	OK        bool           `json:"ok"`
}

type campaignSetGetResp struct {
	Members       models.Campaigns   `json:"members"`
	Fields        []campaignSetField `json:"fields"`
	ReviewEnabled bool               `json:"review_enabled"`
}

// campaignSetMembers is D1's common start: (1) the anchor's own manage check, FIRST, so an anchor
// outside the caller's lists answers the same 403 whether or not it exists; (2) the resolver (404,
// 400 notASet); (3) every member's manage check -- one failure is a 403 for the whole request,
// naming no member.
func (a *App) campaignSetMembers(c echo.Context) ([]int, error) {
	anchor := getID(c)
	if err := a.checkCampaignPerm(auth.PermTypeManage, anchor, c); err != nil {
		return nil, err
	}
	ids, err := a.core.ResolveCampaignSet(anchor)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err := a.checkCampaignPerm(auth.PermTypeManage, id, c); err != nil {
			if he, ok := err.(*echo.HTTPError); ok && he.Code == http.StatusForbidden {
				return nil, echo.NewHTTPError(http.StatusForbidden, a.i18n.T("campaigns.group.noPermission"))
			}
			return nil, err
		}
	}
	return ids, nil
}

// GetCampaignSet handles GET /api/campaigns/:id/set (D2): the members as the list serves them (the
// effective fields filled, no body), newest first; the field table's ids and hashed flags; the gate.
func (a *App) GetCampaignSet(c echo.Context) error {
	ids, err := a.campaignSetMembers(c)
	if err != nil {
		return err
	}
	members, _, err := a.core.QueryCampaigns("", nil, nil, "created_at", core.SortDesc, true, nil, nil, nil, ids, "", 0, 0, false)
	if err != nil {
		return err
	}
	if err := a.finishCampaignRows(members, true, false); err != nil {
		return err
	}
	if members == nil {
		members = models.Campaigns{}
	}
	return c.JSON(http.StatusOK, okResp{campaignSetGetResp{Members: members, Fields: campaignSetFields, ReviewEnabled: reviewEnabled()}})
}

// UpdateCampaignSet handles PUT /api/campaigns/:id/set (D4-D6): the preview, or the all-or-nothing
// write in one transaction.
func (a *App) UpdateCampaignSet(c echo.Context) error {
	ids, err := a.campaignSetMembers(c)
	if err != nil {
		return err
	}

	var req campaignSetReq
	dec := json.NewDecoder(c.Request().Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("globals.messages.invalidData")+": "+err.Error())
	}
	if len(req.Changes) == 0 {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.group.nothingToDo"))
	}
	ch, err := a.parseSetChanges(req.Changes)
	if err != nil {
		return err
	}

	// expect is the form's member ids; anything but exactly the resolved set (order ignored) is 409.
	if !sameIDs(req.Expect, ids) {
		return echo.NewHTTPError(http.StatusConflict, a.i18n.T("campaigns.group.changed"))
	}

	out, camps, err := a.evaluateCampaignSet(c, ids, ch)
	if err != nil {
		return err
	}
	if req.Preview {
		return c.JSON(http.StatusOK, okResp{out})
	}

	if !out.OK {
		for _, m := range out.Members {
			if len(m.Blocked) > 0 {
				return c.JSON(http.StatusConflict, okResp{out})
			}
		}
		if out.Collision {
			return c.JSON(http.StatusConflict, okResp{out})
		}
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.group.nothingToDo"))
	}

	status := map[int]string{}
	writes := []core.CampaignSetWrite{}
	for i, m := range out.Members {
		status[m.ID] = m.Status
		if len(m.Will) > 0 {
			writes = append(writes, setWriteOf(camps[i], m.Will, ch))
		}
	}
	// Fork (campaign action log, CAMPAIGN-ACTION-LOG-SPEC D3 (c)) -- a member unscheduled by a cleared
	// send time is recorded by the session's user in the same transaction.
	if err := a.core.WriteCampaignSet(ids, status, writes, campaignSetBeforeLock, campaignActor(c)); err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{out})
}

// parseSetChanges decodes `changes` strictly (D4): an unknown key, a wrong JSON type, an invalid name,
// a past send time, an invalid tags change, an empty From or a Step / tags beside a cleared Code is a
// 400. Fields are read in the table's order, so the first error is deterministic.
func (a *App) parseSetChanges(raw map[string]json.RawMessage) (setChanges, error) {
	ch := setChanges{has: map[string]bool{}}
	bad := func(k string) error {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("globals.messages.invalidFields", "name", k))
	}
	for k := range raw {
		if _, ok := setFieldByID(k); !ok {
			return ch, bad(k)
		}
	}
	for _, f := range campaignSetFields {
		r, ok := raw[f.ID]
		if !ok {
			continue
		}
		var v any
		if err := json.Unmarshal(r, &v); err != nil {
			return ch, bad(f.ID)
		}
		ch.has[f.ID] = true
		switch f.ID {
		case setFieldName:
			s, ok := v.(string)
			if !ok {
				return ch, bad(f.ID)
			}
			n := strings.TrimSpace(s)
			if err := a.renameRefusal(models.NameKindCampaign, "", n); err != nil {
				return ch, err
			}
			if err := a.nameRuleErr(models.NameKindCampaign, n, "", ""); err != nil {
				return ch, err
			}
			ch.name = n
		case setFieldSendAt:
			if v == nil {
				ch.sendAt = null.Time{}
				break
			}
			s, ok := v.(string)
			if !ok {
				return ch, bad(f.ID)
			}
			t, err := time.Parse(time.RFC3339, s)
			if err != nil {
				return ch, bad(f.ID)
			}
			t = truncateSendAt(t)
			if !t.After(time.Now()) {
				return ch, echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.fieldInvalidSendAt"))
			}
			ch.sendAt = null.TimeFrom(t)
		case setFieldTags:
			var tr struct {
				Add    []string `json:"add"`
				Remove []string `json:"remove"`
			}
			if _, ok := v.(map[string]any); !ok {
				return ch, bad(f.ID)
			}
			d := json.NewDecoder(bytes.NewReader(r))
			d.DisallowUnknownFields()
			if err := d.Decode(&tr); err != nil {
				return ch, bad(f.ID)
			}
			add, remove, err := a.core.CampaignSetTags(tr.Add, tr.Remove)
			if err != nil {
				return ch, err
			}
			ch.tagsAdd, ch.tagsRemove = add, remove
		case setFieldFromEmail:
			s, ok := v.(string)
			if !ok {
				return ch, bad(f.ID)
			}
			s = strings.TrimSpace(s)
			if s == "" {
				return ch, echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.fieldInvalidFromEmail"))
			}
			ch.fromEmail = s
		case setFieldSmartSending, setFieldSilentSkip:
			b, ok := v.(bool)
			if !ok {
				return ch, bad(f.ID)
			}
			if f.ID == setFieldSmartSending {
				ch.smartSending = b
			} else {
				ch.silentSkip = b
			}
		case setFieldPromoCode:
			s, ok := v.(string)
			if !ok {
				return ch, bad(f.ID)
			}
			ch.promoCode = strings.TrimSpace(s)
		case setFieldPromoStep:
			if v == nil {
				ch.promoStep = 0
				break
			}
			n, ok := v.(float64)
			if !ok || (n != 1 && n != 2 && n != 3) {
				return ch, bad(f.ID)
			}
			ch.promoStep = int(n)
		case setFieldPromoTags:
			arr, ok := v.([]any)
			if !ok {
				return ch, bad(f.ID)
			}
			tags := []string{}
			for _, x := range arr {
				s, ok := x.(string)
				if !ok {
					return ch, bad(f.ID)
				}
				tags = append(tags, s)
			}
			ch.promoTags = tags
		case setFieldAudience:
			s, ok := v.(string)
			if !ok {
				return ch, bad(f.ID)
			}
			ch.audience = s
		}
	}
	// A Step or tags never outlive their Code.
	if ch.has[setFieldPromoCode] && ch.promoCode == "" &&
		((ch.has[setFieldPromoStep] && ch.promoStep != 0) || (ch.has[setFieldPromoTags] && len(ch.promoTags) > 0)) {
		return ch, echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("campaigns.promoNeedsCode"))
	}
	return ch, nil
}

// sameIDs reports whether two id lists hold exactly the same ids (order ignored).
func sameIDs(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := append([]int(nil), a...), append([]int(nil), b...)
	sort.Ints(x)
	sort.Ints(y)
	return slices.Equal(x, y)
}

func isBroadcast(cm models.Campaign) bool {
	return !cm.Evergreen && cm.Type != models.CampaignTypeOptin
}

// setFieldApplies is D5 step 1 (D3's "Applies to").
func setFieldApplies(f campaignSetField, cm models.Campaign) bool {
	switch f.applies {
	case setAppliesNotEvergreen:
		return !cm.Evergreen
	case setAppliesBroadcast:
		return isBroadcast(cm)
	}
	return true
}

// setFieldUnchanged is D5 step 2: the member's EFFECTIVE value already equals the target.
func setFieldUnchanged(id string, cm models.Campaign, ch setChanges) bool {
	switch id {
	case setFieldName:
		return strings.TrimSpace(cm.Name) == ch.name
	case setFieldSendAt:
		if !ch.sendAt.Valid || !cm.SendAt.Valid {
			return ch.sendAt.Valid == cm.SendAt.Valid
		}
		return cm.SendAt.Time.Equal(ch.sendAt.Time)
	case setFieldTags:
		for _, t := range ch.tagsAdd {
			if !slices.Contains([]string(cm.Tags), t) {
				return false
			}
		}
		for _, t := range ch.tagsRemove {
			if slices.Contains([]string(cm.Tags), t) {
				return false
			}
		}
		return true
	case setFieldFromEmail:
		return strings.TrimSpace(cm.FromEmail) == ch.fromEmail
	case setFieldSmartSending:
		return cm.SmartSending() == ch.smartSending
	case setFieldSilentSkip:
		return cm.SilentSkip() == ch.silentSkip
	case setFieldAudience:
		return cm.AudienceKey() == ch.audience
	case setFieldPromoCode:
		return cm.PromoCode() == ch.promoCode
	case setFieldPromoStep:
		return cm.PromoStep() == ch.promoStep
	case setFieldPromoTags:
		return slices.Equal(cm.PromoTags(), ch.promoTags)
	}
	return false
}

// setFieldBlock is D5 step 3: the reason a field is not writable in the member's status, or "".
// admin is the name grant's permission half (campaignRenamePerm), read only for `name`.
func setFieldBlock(f campaignSetField, cm models.Campaign, admin bool) string {
	switch f.writable {
	case setWritableName:
		// RenameCampaign's order: the grant (status), then the code-named refusal.
		if !campaignRenameStatusOK(admin, cm.Status) {
			return setReasonStartedAdminOnly
		}
		if models.IsExemptName(models.NameKindCampaign, cm.Name) {
			return setReasonExempt
		}
	case setWritableEditable:
		if !canEditCampaign(cm.Status) {
			return setReasonStarted
		}
	case setWritableDraftPaused:
		if cm.Status == models.CampaignStatusScheduled {
			return setReasonUnscheduleFirst
		}
		if cm.Status != models.CampaignStatusDraft && cm.Status != models.CampaignStatusPaused {
			return setReasonStarted
		}
	}
	return ""
}

// setAttribsOf is the attribs half of a member's will (D4/D6): the keys to set and the keys to
// remove. The ONE transform -- the validator's copy and the write both read it.
func setAttribsOf(will []string, ch setChanges) (map[string]any, []string) {
	set := map[string]any{}
	remove := []string{}
	for _, id := range will {
		switch id {
		case setFieldSmartSending:
			if ch.smartSending {
				remove = append(remove, models.SmartSendingAttrib)
			} else {
				set[models.SmartSendingAttrib] = false
			}
		case setFieldSilentSkip:
			if ch.silentSkip {
				set[models.SilentSkipAttrib] = true
			} else {
				remove = append(remove, models.SilentSkipAttrib)
			}
		case setFieldAudience:
			if ch.audience == "" {
				remove = append(remove, models.AudienceAttrib)
			} else {
				set[models.AudienceAttrib] = ch.audience
			}
		case setFieldPromoCode:
			if ch.promoCode == "" {
				// A Step or tags never outlive their Code.
				remove = append(remove, models.PromoCodeAttrib, models.PromoStepAttrib, models.PromoTagsAttrib)
			} else {
				set[models.PromoCodeAttrib] = ch.promoCode
			}
		case setFieldPromoStep:
			if ch.promoStep == 0 {
				remove = append(remove, models.PromoStepAttrib)
			} else {
				set[models.PromoStepAttrib] = ch.promoStep
			}
		case setFieldPromoTags:
			if len(ch.promoTags) == 0 {
				remove = append(remove, models.PromoTagsAttrib)
			} else {
				arr := make([]any, len(ch.promoTags))
				for i, t := range ch.promoTags {
					arr[i] = t
				}
				set[models.PromoTagsAttrib] = arr
			}
		}
	}
	// A key removed with a cleared Code is never re-set beside it (refused at parse; belt and braces).
	for _, k := range remove {
		delete(set, k)
	}
	return set, remove
}

// overlayAttribs is attribs with remove deleted and set laid over -- a new map (the stored one is
// never mutated). JSON numbers are float64, as a scanned row's are.
func overlayAttribs(attribs models.JSON, set map[string]any, remove []string) models.JSON {
	out := models.JSON{}
	for k, v := range attribs {
		out[k] = v
	}
	for _, k := range remove {
		delete(out, k)
	}
	for k, v := range set {
		if n, ok := v.(int); ok {
			v = float64(n)
		}
		out[k] = v
	}
	return out
}

func isRowField(id string) bool {
	return id != setFieldName && id != setFieldTags
}

// setErrMessage is a refusal's text: an echo error's message, else the error's own.
func setErrMessage(err error) string {
	if he, ok := err.(*echo.HTTPError); ok {
		return fmt.Sprint(he.Message)
	}
	return err.Error()
}

// isServerErr reports whether err is a 5xx (a read failure is never a member's refusal).
func isServerErr(err error) bool {
	he, ok := err.(*echo.HTTPError)
	return ok && he.Code >= http.StatusInternalServerError
}

// evaluateCampaignSet is D5 -- preview and write run this same code. It returns the response body and
// the members' stored rows, both newest first.
func (a *App) evaluateCampaignSet(c echo.Context, ids []int, ch setChanges) (campaignSetResp, []models.Campaign, error) {
	camps := make([]models.Campaign, 0, len(ids))
	for _, id := range ids {
		cm, err := a.core.GetCampaign(id, "", "")
		if err != nil {
			return campaignSetResp{}, nil, err
		}
		camps = append(camps, cm)
	}
	sort.SliceStable(camps, func(i, j int) bool {
		ti, tj := camps[i].CreatedAt.Time, camps[j].CreatedAt.Time
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return camps[i].ID > camps[j].ID
	})

	out := campaignSetResp{Members: make([]setMemberOut, 0, len(camps))}
	for _, cm := range camps {
		m := setMemberOut{ID: cm.ID, Name: cm.Name, Lang: cm.Lang(), Status: cm.Status,
			Will: []string{}, Skipped: []setSkip{}, Blocked: []setBlock{}}

		admin := false
		if ch.has[setFieldName] {
			var err error
			if admin, err = a.campaignRenamePerm(c, cm.ID); err != nil {
				return campaignSetResp{}, nil, err
			}
		}
		for _, f := range campaignSetFields {
			if !ch.has[f.ID] {
				continue
			}
			if !setFieldApplies(f, cm) {
				m.Skipped = append(m.Skipped, setSkip{Field: f.ID, Reason: setReasonNotApplicable})
				continue
			}
			if setFieldUnchanged(f.ID, cm, ch) {
				continue
			}
			if r := setFieldBlock(f, cm, admin); r != "" {
				m.Blocked = append(m.Blocked, setBlock{Field: f.ID, Reason: r})
				continue
			}
			m.Will = append(m.Will, f.ID)
		}
		m.Unschedules = cm.Status == models.CampaignStatusScheduled && slices.Contains(m.Will, setFieldSendAt) && !ch.sendAt.Valid
		out.Members = append(out.Members, m)
	}

	// Collision: only when a name or a Code will change for some member.
	anyKey := false
	pairs := make([]core.CampaignSetPair, 0, len(out.Members))
	for _, m := range out.Members {
		p := core.CampaignSetPair{ID: m.ID, NewName: slices.Contains(m.Will, setFieldName), NewCode: slices.Contains(m.Will, setFieldPromoCode)}
		anyKey = anyKey || p.NewName || p.NewCode
		pairs = append(pairs, p)
	}
	if anyKey {
		hit, err := a.core.CampaignSetCollides(getID(c), pairs, ch.name, ch.promoCode)
		if err != nil {
			return campaignSetResp{}, nil, err
		}
		out.Collision = hit
	}

	// The row rules: each member with a field to change other than name and tags is judged by the
	// campaign form's validator (unmodified), then the final-queue guard and -- paused / scheduled --
	// the footer guard, as UpdateCampaign runs them. A refusal blocks the member as `invalid`.
	for i := range out.Members {
		m := &out.Members[i]
		row := []string{}
		for _, id := range m.Will {
			if isRowField(id) {
				row = append(row, id)
			}
		}
		if len(row) == 0 {
			continue
		}
		msg, err := a.setRowRefusal(camps[i], m.Will, ch)
		if err != nil {
			return campaignSetResp{}, nil, err
		}
		if msg == "" {
			continue
		}
		keep := []string{}
		for _, id := range m.Will {
			if isRowField(id) {
				m.Blocked = append(m.Blocked, setBlock{Field: id, Reason: setReasonInvalid, Message: msg})
			} else {
				keep = append(keep, id)
			}
		}
		m.Will = keep
		m.Unschedules = false
	}

	ok := !out.Collision
	changes := false
	for _, m := range out.Members {
		if len(m.Blocked) > 0 {
			ok = false
		}
		if len(m.Will) > 0 {
			changes = true
		}
	}
	out.OK = ok && changes
	return out, camps, nil
}

// setRowRefusal builds the member's row as it will be stored -- the stored campaign, its stored lists,
// the changed fields laid over it; with no send time when send_at is not being changed (an unchanged
// stored time, even a past one, is not re-judged) -- and returns the first refusal's message of the
// validator, the final-queue guard and (paused / scheduled) the footer guard; "" when none. A 5xx is
// returned as an error. The validator's own rewrites are discarded (only the named columns are written).
func (a *App) setRowRefusal(cm models.Campaign, will []string, ch setChanges) (string, error) {
	o := campReq{Campaign: cm, ListIDs: core.CampaignListIDs(cm)}
	set, remove := setAttribsOf(will, ch)
	o.Attribs = overlayAttribs(cm.Attribs, set, remove)
	if slices.Contains(will, setFieldName) {
		o.Name = ch.name
	}
	if slices.Contains(will, setFieldFromEmail) {
		o.FromEmail = ch.fromEmail
	}
	switch {
	case !ch.has[setFieldSendAt]:
		o.SendAt = null.Time{}
	case slices.Contains(will, setFieldSendAt):
		o.SendAt = ch.sendAt
	}

	v, err := a.validateCampaignFields(o)
	if err != nil {
		if isServerErr(err) {
			return "", err
		}
		return setErrMessage(err), nil
	}
	if err := a.refuseFinalQueue(v.Evergreen, v.ListIDs); err != nil {
		if isServerErr(err) {
			return "", err
		}
		return setErrMessage(err), nil
	}
	if manager.FooterGuardOnUpdate(cm.Status) {
		if err := a.footerGuardOnEdit(cm.ID, v); err != nil {
			if isServerErr(err) {
				return "", err
			}
			return setErrMessage(err), nil
		}
	}
	return "", nil
}

// setWriteOf is a member's write (D6) from its will.
func setWriteOf(cm models.Campaign, will []string, ch setChanges) core.CampaignSetWrite {
	w := core.CampaignSetWrite{ID: cm.ID, Status: cm.Status}
	for _, id := range will {
		switch id {
		case setFieldName:
			n := ch.name
			w.Name = &n
		case setFieldTags:
			w.Tags, w.TagsAdd, w.TagsRemove = true, ch.tagsAdd, ch.tagsRemove
		case setFieldSendAt:
			w.Fields, w.SetSendAt, w.SendAt = true, true, ch.sendAt
		case setFieldFromEmail:
			w.Fields, w.SetFromEmail, w.FromEmail = true, true, ch.fromEmail
		default:
			w.Fields = true
		}
	}
	w.AttribsSet, w.AttribsRemove = setAttribsOf(will, ch)
	return w
}
