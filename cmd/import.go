package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/subimporter"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

// ImportSubscribers handles the uploading and bulk importing of
// a ZIP file of one or more CSV files.
func (a *App) ImportSubscribers(c echo.Context) error {
	// Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D10) -- subscribers:import, or a
	// brand-scoped importer within limits.
	user := auth.GetUser(c)
	scoped, err := a.importAccess(user)
	if err != nil {
		return err
	}

	// Is an import already running?
	if a.importer.GetStats().Status == subimporter.StatusImporting {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("import.alreadyRunning"))
	}

	// Unmarshal the JSON params.
	var opt subimporter.SessionOpt
	if err := json.Unmarshal([]byte(c.FormValue("params")), &opt); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("import.invalidParams", "error", err.Error()))
	}
	opt.UserID = user.ID
	if scoped {
		if err := a.checkScopedImport(user, &opt); err != nil {
			return err
		}
	}

	// Filter list IDs against the current user's permitted lists.
	// Blocklist mode doesn't require list subscriptions.
	opt.ListIDs = user.FilterListsByPerm(auth.PermTypeManage, opt.ListIDs)

	// Fork (integrations JOURNEY-UX-SPEC A1.1) -- an import naming a step list is refused at start
	// in any mode, blocklist included.
	if err := a.refuseStepListAdd(user, nil, opt.ListIDs); err != nil {
		return err
	}
	// Fork (journey lists, JOURNEY-LISTS-SPEC D7 M6) -- a subscribe-mode import into a standard
	// journey list needs lists:journeys; blocklist mode writes no membership and stays open.
	if opt.Mode != subimporter.ModeBlocklist {
		if err := a.refuseJourneyLocked(user, opt.ListIDs...); err != nil {
			return err
		}
	}

	if len(opt.ListIDs) == 0 && opt.Mode != subimporter.ModeBlocklist {
		return echo.NewHTTPError(http.StatusForbidden,
			a.i18n.Ts("globals.messages.permissionDenied", "name", "lists"))
	}

	// Validate mode.
	if opt.Mode != subimporter.ModeSubscribe && opt.Mode != subimporter.ModeBlocklist {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("import.invalidMode"))
	}

	// If no status is specified, pick a default one.
	if opt.SubStatus == "" {
		switch opt.Mode {
		case subimporter.ModeSubscribe:
			opt.SubStatus = models.SubscriptionStatusUnconfirmed
		case subimporter.ModeBlocklist:
			opt.SubStatus = models.SubscriptionStatusUnsubscribed
		}
	}

	if opt.SubStatus != models.SubscriptionStatusUnconfirmed &&
		opt.SubStatus != models.SubscriptionStatusConfirmed &&
		opt.SubStatus != models.SubscriptionStatusUnsubscribed {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("import.invalidSubStatus"))
	}

	if len(opt.Delim) != 1 {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("import.invalidDelim"))
	}

	// Open the HTTP file.
	file, err := c.FormFile("file")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("import.invalidFile", "error", err.Error()))
	}

	src, err := file.Open()
	if err != nil {
		return err
	}
	defer src.Close()

	// Copy it to a temp location.
	out, err := os.CreateTemp("", "listmonk")
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError,
			a.i18n.Ts("import.errorCopyingFile", "error", err.Error()))
	}
	defer out.Close()

	if _, err = io.Copy(out, src); err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError,
			a.i18n.Ts("import.errorCopyingFile", "error", err.Error()))
	}

	// Start the importer session.
	opt.Filename = file.Filename
	sess, err := a.importer.NewSession(opt)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError,
			a.i18n.Ts("import.errorStarting", "error", err.Error()))
	}
	go sess.Start()

	if strings.HasSuffix(strings.ToLower(file.Filename), ".csv") {
		go sess.LoadCSV(out.Name(), rune(opt.Delim[0]))
	} else {
		// Only 1 CSV from the ZIP is considered. If multiple files have
		// to be processed, counting the net number of lines (to track progress),
		// keeping the global import state (failed / successful) etc. across
		// multiple files becomes complex. Instead, it's just easier for the
		// end user to concat multiple CSVs (if there are multiple in the first)
		// place and upload as one in the first place.
		dir, files, err := sess.ExtractZIP(out.Name(), 1)
		if err != nil {
			return echo.NewHTTPError(http.StatusInternalServerError,
				a.i18n.Ts("import.errorProcessingZIP", "error", err.Error()))
		}

		go sess.LoadCSV(dir+"/"+files[0], rune(opt.Delim[0]))
	}

	return c.JSON(http.StatusOK, okResp{a.importer.GetStats()})
}

// ownImportAccess (fork, brand opt-out guard D10) is the status/logs/stop check: subscribers:import
// as before, or a brand-scoped user reading or stopping the import they started.
func (a *App) ownImportAccess(c echo.Context) error {
	user := auth.GetUser(c)
	scoped, err := a.importAccess(user)
	if err != nil {
		return err
	}
	return a.checkOwnImport(user, scoped)
}

// GetImportSubscribers returns import statistics.
func (a *App) GetImportSubscribers(c echo.Context) error {
	if err := a.ownImportAccess(c); err != nil {
		return err
	}
	s := a.importer.GetStats()
	return c.JSON(http.StatusOK, okResp{s})
}

// GetImportSubscriberStats returns import statistics.
func (a *App) GetImportSubscriberStats(c echo.Context) error {
	if err := a.ownImportAccess(c); err != nil {
		return err
	}
	return c.JSON(http.StatusOK, okResp{string(a.importer.GetLogs())})
}

// StopImportSubscribers sends a stop signal to the importer.
// If there's an ongoing import, it'll be stopped, and if an import
// is finished, it's state is cleared.
func (a *App) StopImportSubscribers(c echo.Context) error {
	if err := a.ownImportAccess(c); err != nil {
		return err
	}
	a.importer.Stop()
	return c.JSON(http.StatusOK, okResp{a.importer.GetStats()})
}

// Fork (import presets). Two endpoints over the generic preset machinery in
// internal/subimporter/preset.go. Preview parses server-side and writes nothing; the
// confirm re-uploads, checks the content hash against the previewed bytes, creates the
// target list when absent and starts a normal importer session with the preset's fixed
// options. Everything the stock form lets a user choose is fixed by the preset here.

// maxPresetUpload caps a preset upload; the transform holds the file in memory.
const maxPresetUpload = 32 << 20

// presetByKey returns the loaded preset for the route's :key.
func (a *App) presetByKey(c echo.Context) (*subimporter.Preset, error) {
	key := c.Param("key")
	for i := range a.importPresets {
		if a.importPresets[i].Key == key {
			return &a.importPresets[i], nil
		}
	}
	return nil, echo.NewHTTPError(http.StatusNotFound, a.i18n.Ts("import.preset.notFound", "key", key))
}

// readPresetUpload reads the multipart `file` into memory.
func (a *App) readPresetUpload(c echo.Context) (string, []byte, error) {
	file, err := c.FormFile("file")
	if err != nil {
		return "", nil, echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("import.invalidFile", "error", err.Error()))
	}
	src, err := file.Open()
	if err != nil {
		return "", nil, err
	}
	defer src.Close()

	b, err := io.ReadAll(io.LimitReader(src, maxPresetUpload+1))
	if err != nil {
		return "", nil, echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("import.invalidFile", "error", err.Error()))
	}
	if len(b) > maxPresetUpload {
		return "", nil, echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("import.invalidFile", "error", "file too large"))
	}
	return filepath.Base(file.Filename), b, nil
}

// presetError maps the preset package's errors to HTTP responses.
func (a *App) presetError(err error) error {
	var (
		fe *subimporter.FilenameError
		bc *subimporter.ListBrandConflictError
	)
	switch {
	case errors.As(err, &bc):
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("import.preset.listBrandConflict", "list", bc.List, "have", bc.Have, "want", bc.Want))
	case errors.As(err, &fe):
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("import.preset.badFilename", "name", fe.Filename, "pattern", fe.Pattern))
	case errors.Is(err, subimporter.ErrHashMismatch):
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("import.preset.hashMismatch"))
	case errors.Is(err, subimporter.ErrNoValidRows):
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("import.preset.noRows"))
	case errors.Is(err, subimporter.ErrListAmbiguous):
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("import.preset.listAmbiguous", "error", err.Error()))
	case errors.Is(err, subimporter.ErrEmailColumnMissing):
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("import.preset.badFile", "error", err.Error()))
	}
	var he *echo.HTTPError
	if errors.As(err, &he) {
		return err
	}
	return echo.NewHTTPError(http.StatusBadRequest,
		a.i18n.Ts("import.preset.badFile", "error", err.Error()))
}

// ImportPresetPreview parses an upload against a preset and reports what an import would
// do. No writes, no importer session.
func (a *App) ImportPresetPreview(c echo.Context) error {
	p, err := a.presetByKey(c)
	if err != nil {
		return err
	}
	name, data, err := a.readPresetUpload(c)
	if err != nil {
		return err
	}

	res, err := subimporter.Preview(c.Request().Context(), a.db.DB, a.importer, p, name, data)
	if err != nil {
		return a.presetError(err)
	}
	return c.JSON(http.StatusOK, okResp{res})
}

// ImportPresetStart confirms a previewed preset import. The only accepted inputs are the
// file and the content_hash of the preview; every import option comes from the preset.
func (a *App) ImportPresetStart(c echo.Context) error {
	if a.importer.GetStats().Status == subimporter.StatusImporting {
		return echo.NewHTTPError(http.StatusBadRequest, a.i18n.T("import.alreadyRunning"))
	}

	// The target list may not exist yet, so a per-list manage grant cannot cover it.
	user := auth.GetUser(c)
	if !user.HasPerm(auth.PermListManageAll) {
		return echo.NewHTTPError(http.StatusForbidden,
			a.i18n.Ts("globals.messages.permissionDenied", "name", auth.PermListManageAll))
	}

	p, err := a.presetByKey(c)
	if err != nil {
		return err
	}
	name, data, err := a.readPresetUpload(c)
	if err != nil {
		return err
	}

	prep, err := subimporter.PrepareImport(c.Request().Context(), a.db.DB, a.importer, p, name, data, c.FormValue("content_hash"))
	if err != nil {
		return a.presetError(err)
	}
	// Fork (integrations JOURNEY-UX-SPEC A1.1) -- a resolved step-list target is refused before
	// the session starts. A list PrepareImport created or tagged just now carries no trigger.
	if err := a.refuseStepListAdd(user, nil, []int{prep.List.ID}); err != nil {
		return err
	}
	// Fork (journey lists, JOURNEY-LISTS-SPEC D7 M7) -- the M6 rule on the preset's target list.
	if err := a.refuseJourneyLocked(user, prep.List.ID); err != nil {
		return err
	}
	if err := a.importer.RunPreset(p, name, prep.List.ID, prep.Parsed.Subs); err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError,
			a.i18n.Ts("import.errorStarting", "error", err.Error()))
	}

	return c.JSON(http.StatusOK, okResp{a.importer.GetStats()})
}
