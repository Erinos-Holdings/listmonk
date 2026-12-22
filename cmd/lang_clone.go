package main

// Fork (integrations listmonk/LANGUAGE-CLONE-BUTTON-SPEC B2) -- the Clone dialog's Language clone.
// Eight relay routes to the review Lambda's signed clone modes. Each needs campaigns:lang_clone (the
// route) AND manage access to the campaign (langClonePerm, first in every handler). The fork
// validates shape only and stores nothing; the Lambda repeats every check and owns the rest. The
// campaign id in the path is the boundary: the Lambda builds every bucket key from it.
//
// One answer shape from the Lambda: HTTP 200 with {ok: true, ...} or {ok: false, error, message, ...}.
// The fork relays ok as {data: <the answer>}; not_configured -> 503, not_found -> 404, any other
// refusal -> 409 with the answer itself (its message is shown as text), a transport failure or a
// non-200 -> 502. Nothing of a body is logged.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/core"
	"github.com/knadh/listmonk/internal/media/optimizer"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

const (
	// langCloneMaxUpload is the largest multipart file the upload route reads (B2 step 1).
	langCloneMaxUpload = 25 << 20
	// langCloneMaxPixels refuses a decoded size above 40 megapixels from the header, before decoding.
	langCloneMaxPixels = 40_000_000
	// langCloneMaxBlank is the largest text-free image sent on (after sizing): the signed request must
	// fit a Lambda payload. The Lambda's MAX_BLANK_BYTES is the same.
	langCloneMaxBlank = 4 << 20
)

var (
	reLangCloneID   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	reLangCloneSlot = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)
	reLangCloneImg  = regexp.MustCompile(`^[a-z0-9-]{1,80}\.jpg$`)
	reLangCloneExt  = regexp.MustCompile(`(?i)\.(jpe?g|png)$`)
)

// langCloneFileNameProblem is the engine's file-name rule (clone-shape.ts::fileNameProblem): a base
// name of at most 200 characters, no control character, separator or leading dot, .jpg/.jpeg/.png.
func langCloneFileNameProblem(name string) string {
	switch {
	case name == "":
		return "the file has no name"
	case len([]rune(name)) > 200:
		return "the file name is longer than 200 characters"
	case strings.IndexFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0:
		return "the file name holds a control character"
	case strings.ContainsAny(name, `/\`):
		return "the file name holds a path separator"
	case strings.HasPrefix(name, "."):
		return "the file name starts with a dot"
	case !reLangCloneExt.MatchString(name):
		return "a text-free image must be a .jpg, .jpeg or .png file"
	}
	return ""
}

// langCloneLangs validates a {langs: [...]} body: one or more distinct CampaignLangs, never en.
func langCloneLangs(c echo.Context) ([]string, error) {
	var req struct {
		Langs []string `json:"langs"`
	}
	if err := json.NewDecoder(io.LimitReader(c.Request().Body, 4096)).Decode(&req); err != nil || len(req.Langs) == 0 {
		return nil, errors.New("langs must name one or more of es, fr, de, it")
	}
	seen := map[string]bool{}
	for _, l := range req.Langs {
		if l == "en" || !models.IsCampaignLang(l) || seen[l] {
			return nil, fmt.Errorf("langs: %q is not one of es, fr, de, it (each once)", l)
		}
		seen[l] = true
	}
	return req.Langs, nil
}

// langCloneAnswer is the part of every clone answer the fork reads.
type langCloneAnswer struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error"`
	Message string `json:"message"`
	Type    string `json:"type"`
	Data    string `json:"data"`
}

// relayLangClone signs and sends one clone mode, and maps the answer (B1's one answer shape). It
// returns the ok answer, or the HTTP error the route returns.
func (a *App) relayLangClone(c echo.Context, req any, limit int64) (json.RawMessage, *langCloneAnswer, error) {
	cfg := reviewConfig()
	if cfg.URL == "" {
		return nil, nil, echo.NewHTTPError(http.StatusServiceUnavailable, a.i18n.T("campaigns.reviewNotConfigured"))
	}
	raw, err := core.RequestLangClone(cfg, req, limit)
	if err != nil {
		a.log.Printf("language clone: the review service did not answer: %v", err)
		return nil, nil, echo.NewHTTPError(http.StatusBadGateway, a.i18n.T("campaigns.langClone.unavailable"))
	}
	var ans langCloneAnswer
	if err := json.Unmarshal(raw, &ans); err != nil {
		return nil, nil, echo.NewHTTPError(http.StatusBadGateway, a.i18n.T("campaigns.langClone.unavailable"))
	}
	if ans.OK {
		return raw, &ans, nil
	}
	msg := ans.Message
	if msg == "" {
		msg = ans.Error
	}
	switch ans.Error {
	case "not_configured":
		return nil, nil, echo.NewHTTPError(http.StatusServiceUnavailable, msg)
	case "not_found":
		return nil, nil, echo.NewHTTPError(http.StatusNotFound, msg)
	}
	// Any other refusal: 409 with the answer itself (its message, its code, a running job's id).
	return nil, nil, c.JSONBlob(http.StatusConflict, raw)
}

// langCloneRelayJSON is the common tail of the JSON routes.
func (a *App) langCloneRelayJSON(c echo.Context, req any) error {
	raw, _, err := a.relayLangClone(c, req, core.MaxLangCloneResponseBytes)
	if err != nil || raw == nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{raw})
}

// langCloneRelayImage answers an image mode's bytes as image/jpeg, private, nosniff.
func (a *App) langCloneRelayImage(c echo.Context, req any, limit int64) error {
	raw, ans, err := a.relayLangClone(c, req, limit)
	if err != nil || raw == nil {
		return err
	}
	b, derr := base64.StdEncoding.DecodeString(ans.Data)
	if derr != nil || ans.Type != "image/jpeg" || len(b) == 0 {
		return echo.NewHTTPError(http.StatusBadGateway, a.i18n.T("campaigns.langClone.unavailable"))
	}
	h := c.Response().Header()
	h.Set("Cache-Control", "private")
	h.Set("X-Content-Type-Options", "nosniff")
	return c.Blob(http.StatusOK, "image/jpeg", b)
}

func badLangClone(msg string) error { return echo.NewHTTPError(http.StatusBadRequest, msg) }

// langClonePerm is every route's first check (B2): campaigns:manage_all or campaigns:manage, then
// manage access to the campaign. checkCampaignPerm alone is not enough: past manage_all it checks
// only the campaign's lists against the user's get-or-manage lists, and these routes' pm() names
// campaigns:lang_clone only (integrations stage-4 review S4-1).
func (a *App) langClonePerm(id int, c echo.Context) error {
	u := auth.GetUser(c)
	if !u.HasPerm(auth.PermCampaignsManageAll) && !u.HasPerm(auth.PermCampaignsManage) {
		return echo.NewHTTPError(http.StatusForbidden, a.i18n.Ts("globals.messages.permissionDenied", "name", auth.PermCampaignsManage))
	}
	return a.checkCampaignPerm(auth.PermTypeManage, id, c)
}

// langCloneBy is the signed-in username the Lambda records on an upload, a trial and a confirm.
func langCloneBy(c echo.Context) string { return auth.GetUser(c).Username }

// GetLangCloneCheck (GET /api/campaigns/:id/lang-clone/check) relays clone-check.
func (a *App) GetLangCloneCheck(c echo.Context) error {
	id := getID(c)
	if err := a.langClonePerm(id, c); err != nil {
		return err
	}
	return a.langCloneRelayJSON(c, map[string]any{"mode": "clone-check", "campaignId": id})
}

// langCloneSize is B2's sizing step: decode is the type check (JPEG or PNG, the extension is not
// trusted); over 40 MP from the header is refused before the pixels are decoded; not wider than
// 1200 px -> the designer's bytes unchanged; wider -> optimizer.ResizeToMaxWidth and PNG (never a
// JPEG encoder); a result over 4 MB is refused naming its size.
func langCloneSize(raw []byte) ([]byte, string) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") {
		return nil, "the file is not a JPEG or PNG image"
	}
	if cfg.Width*cfg.Height > langCloneMaxPixels {
		return nil, fmt.Sprintf("this image is %d×%d px; the limit is %d megapixels", cfg.Width, cfg.Height, langCloneMaxPixels/1_000_000)
	}
	out := raw
	if cfg.Width > optimizer.MaxImageWidth {
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, "the file is not a JPEG or PNG image"
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, optimizer.ResizeToMaxWidth(img)); err != nil {
			return nil, "the image could not be sized"
		}
		out = buf.Bytes()
	}
	if len(out) > langCloneMaxBlank {
		return nil, fmt.Sprintf("this image is %.1f MB after sizing; the limit is 4 MB", float64(len(out))/1024/1024)
	}
	return out, ""
}

// UploadLangCloneBlank (POST /api/campaigns/:id/lang-clone/blanks, multipart: file, optional slot)
// sizes the file and signs clone-upload with its bytes, its name, the slot and the username.
func (a *App) UploadLangCloneBlank(c echo.Context) error {
	id := getID(c)
	if err := a.langClonePerm(id, c); err != nil {
		return err
	}
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, langCloneMaxUpload+(1<<20))
	fh, err := c.FormFile("file")
	if err != nil {
		return badLangClone("one image file is required")
	}
	if p := langCloneFileNameProblem(fh.Filename); p != "" {
		return badLangClone(p)
	}
	slot := c.FormValue("slot")
	if slot != "" && !reLangCloneSlot.MatchString(slot) {
		return badLangClone("slot must be an Image block's id")
	}
	if fh.Size > langCloneMaxUpload {
		return echo.NewHTTPError(http.StatusRequestEntityTooLarge, "the file is over 25 MB")
	}
	f, err := fh.Open()
	if err != nil {
		return badLangClone("the file could not be read")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, langCloneMaxUpload+1))
	if err != nil || len(raw) > langCloneMaxUpload {
		return echo.NewHTTPError(http.StatusRequestEntityTooLarge, "the file is over 25 MB")
	}
	sized, problem := langCloneSize(raw)
	if problem != "" {
		return echo.NewHTTPError(http.StatusRequestEntityTooLarge, problem)
	}
	req := map[string]any{"mode": "clone-upload", "campaignId": id, "name": fh.Filename, "by": langCloneBy(c), "data": base64.StdEncoding.EncodeToString(sized)}
	if slot != "" {
		req["slot"] = slot
	}
	return a.langCloneRelayJSON(c, req)
}

// DeleteLangCloneBlank (DELETE /api/campaigns/:id/lang-clone/blanks/:fileId) signs clone-remove.
func (a *App) DeleteLangCloneBlank(c echo.Context) error {
	id := getID(c)
	if err := a.langClonePerm(id, c); err != nil {
		return err
	}
	fileID := c.Param("fileId")
	if !reLangCloneID.MatchString(fileID) {
		return badLangClone("not a text-free image id")
	}
	return a.langCloneRelayJSON(c, map[string]any{"mode": "clone-remove", "campaignId": id, "fileId": fileID})
}

// GetLangCloneBlankThumb (GET /api/campaigns/:id/lang-clone/blanks/:fileId/thumb) relays clone-image
// (kind blank): a JPEG at most 400 px wide, made by the clone function.
func (a *App) GetLangCloneBlankThumb(c echo.Context) error {
	id := getID(c)
	if err := a.langClonePerm(id, c); err != nil {
		return err
	}
	fileID := c.Param("fileId")
	if !reLangCloneID.MatchString(fileID) {
		return badLangClone("not a text-free image id")
	}
	return a.langCloneRelayImage(c, map[string]any{"mode": "clone-image", "campaignId": id, "kind": "blank", "fileId": fileID}, core.MaxLangCloneResponseBytes)
}

// StartLangClone (POST /api/campaigns/:id/lang-clone {langs}) signs clone-start with the username.
func (a *App) StartLangClone(c echo.Context) error {
	id := getID(c)
	if err := a.langClonePerm(id, c); err != nil {
		return err
	}
	langs, err := langCloneLangs(c)
	if err != nil {
		return badLangClone(err.Error())
	}
	return a.langCloneRelayJSON(c, map[string]any{"mode": "clone-start", "campaignId": id, "langs": langs, "by": langCloneBy(c)})
}

// GetLangCloneStatus (GET /api/campaigns/:id/lang-clone, optional ?job=) relays clone-status.
func (a *App) GetLangCloneStatus(c echo.Context) error {
	id := getID(c)
	if err := a.langClonePerm(id, c); err != nil {
		return err
	}
	req := map[string]any{"mode": "clone-status", "campaignId": id}
	if job := c.QueryParam("job"); job != "" {
		if !reLangCloneID.MatchString(job) {
			return badLangClone("not a job id")
		}
		req["jobId"] = job
	}
	return a.langCloneRelayJSON(c, req)
}

// GetLangCloneJobImage (GET /api/campaigns/:id/lang-clone/:jobId/images/:name) relays clone-image
// (kind job); the response limit is 6 MiB (a preview is at most 3 MB, base64 in JSON).
func (a *App) GetLangCloneJobImage(c echo.Context) error {
	id := getID(c)
	if err := a.langClonePerm(id, c); err != nil {
		return err
	}
	jobID, name := c.Param("jobId"), c.Param("name")
	if !reLangCloneID.MatchString(jobID) || !reLangCloneImg.MatchString(name) {
		return badLangClone("not a job image")
	}
	return a.langCloneRelayImage(c, map[string]any{"mode": "clone-image", "campaignId": id, "kind": "job", "jobId": jobID, "name": name}, core.MaxLangCloneImageResponseBytes)
}

// ConfirmLangClone (POST /api/campaigns/:id/lang-clone/:jobId/confirm {langs}) signs clone-confirm.
func (a *App) ConfirmLangClone(c echo.Context) error {
	id := getID(c)
	if err := a.langClonePerm(id, c); err != nil {
		return err
	}
	jobID := c.Param("jobId")
	if !reLangCloneID.MatchString(jobID) {
		return badLangClone("not a job id")
	}
	langs, err := langCloneLangs(c)
	if err != nil {
		return badLangClone(err.Error())
	}
	return a.langCloneRelayJSON(c, map[string]any{"mode": "clone-confirm", "campaignId": id, "jobId": jobID, "langs": langs, "by": langCloneBy(c)})
}
