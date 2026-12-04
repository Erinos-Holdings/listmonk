package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/disintegration/imaging"
	"github.com/knadh/listmonk/internal/media"
	"github.com/knadh/listmonk/internal/media/optimizer"
	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
)

const (
	thumbPrefix   = "thumb_"
	thumbnailSize = 250
)

var (
	vectorExts = []string{"svg"}
	imageExts  = []string{"gif", "png", "jpg", "jpeg"}
)

// UploadMedia handles media file uploads.
func (a *App) UploadMedia(c echo.Context) error {
	// Fork (media tags) -- MEDIA-TAGS-SPEC 3.4. The optional `tags` field (comma-separated) is
	// parsed and normalized strictly as the FIRST step, before the file is read, the filename
	// is checked, the duplicate lookup runs or anything is classified: an invalid tag is a 400
	// with no DB read and no object stored. cmd/media_tags_test.go relies on this order.
	tags, err := a.normalizeMediaTags(splitMediaTagsField(c.FormValue("tags")))
	if err != nil {
		return err
	}

	file, err := c.FormFile("file")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest,
			a.i18n.Ts("media.invalidFile", "error", err.Error()))
	}

	// Read the file from the HTTP form.
	src, err := file.Open()
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError,
			a.i18n.Ts("media.errorReadingFile", "error", err.Error()))
	}
	defer src.Close()

	// Naive check for the extension. Fork (uploads hardening) -- integrations
	// UPLOADS-HARDENING-SPEC D1: the part's client-supplied Content-Type is not read at all;
	// every stored type is derived by the server from the format it knows the bytes to be
	// (putMedia).
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(file.Filename)), ".")

	// Validate file extension.
	if !inArray("*", a.cfg.MediaUpload.Extensions) {
		if ok := inArray(ext, a.cfg.MediaUpload.Extensions); !ok {
			return echo.NewHTTPError(http.StatusBadRequest,
				a.i18n.Ts("media.unsupportedFileType", "type", ext))
		}
	}

	raw, err := io.ReadAll(src)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError,
			a.i18n.Ts("media.errorReadingFile", "error", err.Error()))
	}

	// Fork (dark-mode readiness) -- DARK-MODE-SPEC D4. Classify every raster upload and
	// repair the classes that have a safe, unambiguous fix (a ring glyph's transparent
	// interior; a dark monochrome mark on transparency). An opaque white-background image is
	// kept as uploaded (WHITE-BACKGROUND-SPEC D1). This runs on the UPLOAD ITSELF, before the
	// optimizer: the optimizer may re-encode an opaque logo as a JPEG, and the classifier
	// treats JPEG input as photographic by construction, so classifying the optimized bytes
	// would misread a white-background logo as a "photo". A repair
	// always encodes PNG (alpha), and is then optimized like any other upload. The untouched
	// upload bytes are kept under orig_<filename> whenever pixels changed.
	var (
		darkVerdict optimizer.Verdict
		darkFixed   bool
		origRaw     []byte
		origExt     string
	)
	isImage := inArray(ext, imageExts)
	if isImage {
		out, outExt, v, fixed, err := classifyAndRepair(raw, ext)
		if err != nil {
			a.log.Printf("error classifying image for dark mode: %v", err)
			return echo.NewHTTPError(http.StatusBadRequest,
				a.i18n.Ts("media.errorReadingFile", "error", err.Error()))
		}
		darkVerdict, darkFixed = v, fixed
		if fixed {
			origRaw, origExt = raw, ext
			raw, ext = out, outExt
		}
	}

	// Optimize raster images for e-mail delivery (downsize to
	// maxImageWidth, recompress, possibly convert format). The original
	// bytes are kept whenever optimization cannot produce a smaller file.
	var width, height int
	if isImage {
		opt, err := optimizer.Optimize(raw, ext)
		if errors.Is(err, optimizer.ErrAnimatedGIFTooLarge) {
			return echo.NewHTTPError(http.StatusBadRequest, a.i18n.Ts("media.animatedGIFTooLarge",
				"size", humanBytes(len(raw)),
				"limit", humanBytes(optimizer.MaxAnimatedGIFBytes)))
		}
		if err != nil {
			a.log.Printf("error optimizing image: %v", err)
			return echo.NewHTTPError(http.StatusInternalServerError,
				a.i18n.Ts("media.errorResizing", "error", err.Error()))
		}
		raw = opt.Data
		width, height = opt.Width, opt.Height
		if opt.Ext != ext {
			ext = opt.Ext
		}
	}

	// Sanitize the filename and make its extension reflect the stored
	// format (an optimized PNG may have become a JPEG).
	fName := makeFilename(file.Filename)
	if e := strings.TrimPrefix(strings.ToLower(filepath.Ext(fName)), "."); e != ext {
		fName = strings.TrimSuffix(fName, filepath.Ext(fName)) + "." + ext
	}

	// If the filename already exists in the DB, make it unique by adding a random suffix.
	if _, err := a.core.GetMedia(0, "", fName, a.media); err == nil {
		suffix, err := generateRandomString(6)
		if err != nil {
			a.log.Printf("error generating random string: %v", err)
			return echo.NewHTTPError(http.StatusInternalServerError, a.i18n.T("globals.messages.internalError"))
		}

		fName = appendSuffixToFilename(fName, suffix)
	}

	// This keeps track of whether the objects have to be deleted from the store if any of
	// the subsequent steps fail. One helper removes the whole set (file, thumb_, orig_) so the
	// cleanup path and the delete path cannot drift apart (runbook hazard 59).
	cleanUp := false
	defer func() {
		if cleanUp {
			deleteMediaObjects(a.media, fName)
		}
	}()

	// Fork (dark-mode readiness) -- keep the untouched upload BEFORE the repair is written
	// (DARK-MODE-SPEC D4), so at no point does a repaired object exist without its original.
	// A later reprocess always classifies and repairs from the original rather than from
	// repaired bytes. Never over an existing original (putOriginal enforces that).
	if darkFixed {
		if _, err := putOriginal(a.media, fName, origExt, origRaw); err != nil {
			cleanUp = true
			a.log.Printf("error storing original: %v", err)
			return echo.NewHTTPError(http.StatusInternalServerError,
				a.i18n.Ts("media.errorUploading", "error", err.Error()))
		}
	}

	// Upload the file to the media store.
	if _, err := putMedia(a.media, fName, ext, bytes.NewReader(raw)); err != nil {
		cleanUp = true
		a.log.Printf("error uploading file: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			a.i18n.Ts("media.errorUploading", "error", err.Error()))
	}

	thumbfName := ""

	// Create thumbnail from the stored (optimized) bytes for non-vector formats.
	if isImage {
		thumbFile, err := makeThumbnail(raw, ext)
		if err != nil {
			cleanUp = true
			a.log.Printf("error resizing image: %v", err)
			return echo.NewHTTPError(http.StatusInternalServerError,
				a.i18n.Ts("media.errorResizing", "error", err.Error()))
		}

		// Upload thumbnail.
		tf, err := putMedia(a.media, thumbPrefix+fName, ext, thumbFile)
		if err != nil {
			cleanUp = true
			a.log.Printf("error saving thumbnail: %v", err)
			return echo.NewHTTPError(http.StatusInternalServerError,
				a.i18n.Ts("media.errorSavingThumbnail", "error", err.Error()))
		}
		thumbfName = tf
	}
	if inArray(ext, vectorExts) {
		thumbfName = fName
	}

	// Images have metadata.
	meta := models.JSON{}
	if isImage {
		meta = models.JSON{
			"width":  width,
			"height": height,
			// Fork (dark-mode readiness) -- DARK-MODE-SPEC D4.
			darkmodeMetaKey: verdictMeta(darkVerdict, darkFixed),
		}
		if darkFixed {
			meta[originalMetaKey] = true
		}
	}

	// Insert the media into the DB.
	m, err := a.core.InsertMedia(fName, thumbfName, mediaContentType(ext), meta, tags, a.cfg.MediaUpload.Provider, a.media)
	if err != nil {
		cleanUp = true
		return err
	}

	return c.JSON(http.StatusOK, okResp{m})
}

// GetAllMedia handles retrieval of uploaded media.
func (a *App) GetAllMedia(c echo.Context) error {
	var (
		query = c.FormValue("query")

		pg = a.pg.NewFromURL(c.Request().URL.Query())
	)

	// Fork (media tags) -- MEDIA-TAGS-SPEC 3.4. Repeatable `tag` (AND, D4) and `untagged=true`.
	tags, err := a.normalizeMediaTags(c.QueryParams()["tag"])
	if err != nil {
		return err
	}
	untagged, _ := strconv.ParseBool(c.QueryParam("untagged"))

	// Fetch the media items from the DB.
	res, total, err := a.core.QueryMedia(a.cfg.MediaUpload.Provider, a.media, query, tags, untagged, pg.Offset, pg.Limit)
	if err != nil {
		return err
	}

	out := models.PageResults{
		Results: res,
		Total:   total,
		Page:    pg.Page,
		PerPage: pg.PerPage,
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// GetMedia handles retrieval of a media item by ID.
func (a *App) GetMedia(c echo.Context) error {
	// Fetch the media item from the DB.
	id := getID(c)
	out, err := a.core.GetMedia(id, "", "", a.media)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, okResp{out})
}

// DeleteMedia handles deletion of uploaded media.
func (a *App) DeleteMedia(c echo.Context) error {

	// Delete the media from the DB. The query returns the filename.
	id := getID(c)
	fname, err := a.core.DeleteMedia(id)
	if err != nil {
		return err
	}

	// Delete the files from the media store. Fork (dark-mode readiness) -- the retained
	// original is derived from the filename exactly as the thumbnail is, and goes with it.
	deleteMediaObjects(a.media, fname)

	return c.JSON(http.StatusOK, okResp{true})
}

// ServeS3Media serves media files stored in S3 when the public URL is a relative path.
func (a *App) ServeS3Media(c echo.Context) error {
	key := c.Param("filepath")
	if key == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "missing media file path")
	}

	// Fork (uploads hardening) -- integrations UPLOADS-HARDENING-SPEC D3. The store resolves a key
	// as a URL and drops a query or fragment, so "x.woff2?a.svg" would fetch x.woff2 but be typed
	// by ".svg". No stored key holds either character.
	if strings.ContainsAny(key, "?#") {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid media file path")
	}

	b, err := a.media.GetBlob(key)
	if err != nil {
		a.log.Printf("error fetching media from s3 %s: %v", key, err)
		return echo.NewHTTPError(http.StatusInternalServerError, "error fetching media")
	}

	// Fork (uploads hardening) -- integrations UPLOADS-HARDENING-SPEC D3. This route is the CDN's
	// rollback path, so it answers exactly as the CDN's /uploads/* behaviour does: never a
	// sniffed text/html, never script.
	h := c.Response().Header()
	h.Set(echo.HeaderXContentTypeOptions, "nosniff")
	h.Set(echo.HeaderContentSecurityPolicy, uploadsCSP)

	return c.Stream(http.StatusOK, servedMediaType(key, b), bytes.NewReader(b))
}

// Fork (uploads hardening) -- integrations UPLOADS-HARDENING-SPEC D1-D3. The admin host also
// serves user-supplied objects, so a stored object's type comes from the server, never from the
// client or the media row, and a served object never runs script.

// uploadsCSP is the Content-Security-Policy on every served media object, here and on the CDN's
// /uploads/* behaviour (cdk/listmonk_cdn_stack.ts, Listmonk-Uploads) -- keep the two equal. It
// applies only when the object is itself opened as a document; pages embedding it are unaffected.
const uploadsCSP = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

// mediaContentType maps a lowercased file extension to the type stored and served for it.
// Anything not listed is application/octet-stream, which a browser downloads and never renders.
func mediaContentType(ext string) string {
	switch ext {
	case "jpg", "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "svg":
		return "image/svg+xml"
	case "woff2":
		return "font/woff2"
	}
	return "application/octet-stream"
}

// putMedia is the only place an object is written to the media store (cmd/media_content_type_test.go
// asserts it). ext is the format the SERVER knows the bytes to be -- the encoder's output for
// anything optimized or repaired, else the validated upload extension -- not the key's extension:
// a repaired still GIF keeps its GIF bytes under orig_x.png, and a reprocess repair writes PNG
// bytes under a .gif key, and each is typed by what it holds.
func putMedia(s media.Store, key, ext string, body io.ReadSeeker) (string, error) {
	return s.Put(key, mediaContentType(ext), body)
}

// servedMediaType is the type ServeS3Media answers with: the sniffed type when the bytes are one
// of the raster formats (so PNG bytes under a .gif key stay truthful), otherwise the type of the
// key's extension -- never a sniffed text/html.
func servedMediaType(key string, b []byte) string {
	switch t := http.DetectContentType(b); t {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return t
	}
	return mediaContentType(strings.TrimPrefix(strings.ToLower(path.Ext(key)), "."))
}

// makeThumbnail renders a thumbnail from the stored image bytes, encoded
// in the stored image's own format so the thumbnail's bytes match its
// filename extension and content type.
func makeThumbnail(raw []byte, ext string) (*bytes.Reader, error) {
	img, err := imaging.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}

	var (
		thumb  = imaging.Resize(img, thumbnailSize, 0, imaging.Lanczos)
		format = imaging.PNG
		out    bytes.Buffer
	)
	switch ext {
	case "jpg", "jpeg":
		format = imaging.JPEG
	case "gif":
		format = imaging.GIF
	}
	if err := imaging.Encode(&out, thumb, format); err != nil {
		return nil, err
	}
	return bytes.NewReader(out.Bytes()), nil
}

// humanBytes renders a byte count for an upload message: whole KB under
// 1 MB, otherwise MB to two decimals (trailing zeros trimmed).
func humanBytes(n int) string {
	if n < 1024*1024 {
		return fmt.Sprintf("%d KB", n/1024)
	}
	s := strings.TrimRight(fmt.Sprintf("%.2f", float64(n)/(1024*1024)), "0")
	return strings.TrimSuffix(s, ".") + " MB"
}
