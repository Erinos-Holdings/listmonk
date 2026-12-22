package main

// Fork -- integrations listmonk/LANGUAGE-CLONE-BUTTON-SPEC B2 (the eight relay routes).
//   B-I6 (Go half): a file name holding ../, / or ending .jfif, a bad slot, id, image name or
//         language is refused (400) before the Lambda is called.
//   B-I8 (stub-door half): not_configured -> 503, not_found -> 404, another refusal -> 409 with its
//         message, a non-200 -> 502; ok -> {data: the answer}; the image routes answer image/jpeg,
//         private, nosniff. The permission half is lang_clone_db_test.go.
//   B-I17 (route half): the upload's sizing step -- a wide PNG and a wide JPEG leave as 1200-wide
//         PNGs, a 1200-wide JPEG leaves byte-equal, an over-size result is refused naming its size,
//         over 40 MP is refused from the header. ResizeToMaxWidth itself: internal/media/optimizer.
// The App holds no database (a store access would panic): nothing is stored here.

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"math/rand"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/knadh/listmonk/internal/i18n"
	"github.com/knadh/listmonk/internal/review"
	"github.com/labstack/echo/v4"
)

const lcFile = "0b5c3c3e-6a4e-4f7a-9c1d-2f3e4a5b6c7d"

// The eight routes, each registered with exactly campaigns:lang_clone; static segments before :jobId.
func TestLangCloneRoutes(t *testing.T) {
	b, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := []string{
		`g\.GET\("/api/campaigns/:id/lang-clone/check", pm\(hasID\(a\.GetLangCloneCheck\), "campaigns:lang_clone"\)\)`,
		`g\.POST\("/api/campaigns/:id/lang-clone/blanks", pm\(hasID\(a\.UploadLangCloneBlank\), "campaigns:lang_clone"\)\)`,
		`g\.DELETE\("/api/campaigns/:id/lang-clone/blanks/:fileId", pm\(hasID\(a\.DeleteLangCloneBlank\), "campaigns:lang_clone"\)\)`,
		`g\.GET\("/api/campaigns/:id/lang-clone/blanks/:fileId/thumb", pm\(hasID\(a\.GetLangCloneBlankThumb\), "campaigns:lang_clone"\)\)`,
		`g\.POST\("/api/campaigns/:id/lang-clone", pm\(hasID\(a\.StartLangClone\), "campaigns:lang_clone"\)\)`,
		`g\.GET\("/api/campaigns/:id/lang-clone", pm\(hasID\(a\.GetLangCloneStatus\), "campaigns:lang_clone"\)\)`,
		`g\.GET\("/api/campaigns/:id/lang-clone/:jobId/images/:name", pm\(hasID\(a\.GetLangCloneJobImage\), "campaigns:lang_clone"\)\)`,
		`g\.POST\("/api/campaigns/:id/lang-clone/:jobId/confirm", pm\(hasID\(a\.ConfirmLangClone\), "campaigns:lang_clone"\)\)`,
	}
	at := map[int]int{}
	for i, re := range routes {
		loc := regexp.MustCompile(re).FindIndex(b)
		if loc == nil {
			t.Fatalf("handlers.go does not register %s", re)
		}
		at[i] = loc[0]
	}
	if n := len(regexp.MustCompile(`/lang-clone`).FindAll(b, -1)); n != 8 {
		t.Fatalf("handlers.go registers %d lang-clone routes, want 8", n)
	}
	for _, static := range []int{0, 1, 2, 3} {
		for _, param := range []int{6, 7} {
			if at[static] > at[param] {
				t.Errorf("route %d is registered after :jobId route %d", static, param)
			}
		}
	}
	pj, err := os.ReadFile("../permissions.json")
	if err != nil || !bytes.Contains(pj, []byte(`"campaigns:lang_clone"`)) {
		t.Fatal("permissions.json lacks campaigns:lang_clone")
	}
}

func TestLangCloneFileName(t *testing.T) {
	for name, want := range map[string]string{
		"hero-03.jpg": "", "Untitled---December-14,-2026-at-10.31.png": "", "A.JPEG": "",
		"../x.png": "the file name holds a path separator", "a/b.png": "the file name holds a path separator",
		`a\b.png`: "the file name holds a path separator", ".hidden.png": "the file name starts with a dot",
		"photo.jfif": "a text-free image must be a .jpg, .jpeg or .png file", "x.png\x00": "the file name holds a control character",
		"": "the file has no name", strings.Repeat("a", 197) + ".png": "the file name is longer than 200 characters",
	} {
		if got := langCloneFileNameProblem(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func lcImage(w, h int, noise bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewSource(1))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{uint8(x), uint8(y), 120, 255}
			if noise {
				c = color.NRGBA{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256)), 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func lcPNG(t *testing.T, img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func lcJPEG(t *testing.T, img image.Image) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// lcHugeHeader is a PNG signature and IHDR claiming w×h: DecodeConfig reads only the header.
func lcHugeHeader(w, h uint32) []byte {
	var b bytes.Buffer
	b.Write([]byte("\x89PNG\r\n\x1a\n"))
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 2
	chunk := append([]byte("IHDR"), ihdr...)
	_ = binary.Write(&b, binary.BigEndian, uint32(13))
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

func TestLangCloneSize(t *testing.T) {
	check := func(name string, raw []byte, wantW int, wantFormat string) []byte {
		t.Helper()
		out, problem := langCloneSize(raw)
		if problem != "" {
			t.Fatalf("%s: refused: %s", name, problem)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
		if err != nil || cfg.Width != wantW || format != wantFormat {
			t.Fatalf("%s: %d px %s (%v), want %d px %s", name, cfg.Width, format, err, wantW, wantFormat)
		}
		return out
	}
	// A wide PNG and a wide JPEG leave as 1200-wide PNGs (never a JPEG encoder), aspect kept.
	out := check("wide PNG", lcPNG(t, lcImage(2400, 400, false)), 1200, "png")
	if cfg, _, _ := image.DecodeConfig(bytes.NewReader(out)); cfg.Height != 200 {
		t.Fatalf("wide PNG: height %d, want 200", cfg.Height)
	}
	check("wide JPEG", lcJPEG(t, lcImage(1800, 300, false)), 1200, "png")
	// Not wider than 1200: the designer's bytes, unchanged.
	for _, raw := range [][]byte{lcJPEG(t, lcImage(1200, 500, false)), lcPNG(t, lcImage(800, 100, false))} {
		got, problem := langCloneSize(raw)
		if problem != "" || !bytes.Equal(got, raw) {
			t.Fatalf("not wider than 1200: changed (%s)", problem)
		}
	}
	// An over-size result is refused, naming its size.
	if _, problem := langCloneSize(lcPNG(t, lcImage(1600, 2000, true))); !regexp.MustCompile(`^this image is \d+\.\d MB after sizing; the limit is 4 MB$`).MatchString(problem) {
		t.Fatalf("over-size: %q", problem)
	}
	// Not an image (whatever its name), and over 40 MP from the header alone.
	if _, problem := langCloneSize([]byte("GIF89a not really")); problem != "the file is not a JPEG or PNG image" {
		t.Fatalf("not an image: %q", problem)
	}
	if _, problem := langCloneSize(lcHugeHeader(8000, 6000)); problem != "this image is 8000×6000 px; the limit is 40 megapixels" {
		t.Fatalf("over 40 MP: %q", problem)
	}
}

// ---------------------------------------------------------------------------------------------
// The stub door
// ---------------------------------------------------------------------------------------------

type lcDoor struct {
	srv    *httptest.Server
	bodies []map[string]any
	answer func(mode string) (int, string)
}

func newLCDoor(t *testing.T, secret string) *lcDoor {
	d := &lcDoor{}
	d.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		ts, _ := strconv.ParseInt(r.Header.Get("X-Review-Timestamp"), 10, 64)
		if r.Header.Get("X-Review-Signature") != review.Sign(secret, ts, raw) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		d.bodies = append(d.bodies, m)
		code, body := d.answer(m["mode"].(string))
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(func() {
		d.srv.Close()
		ko.Set("app.review_url", "")
		ko.Set("app.review_hmac_secret", "")
	})
	ko.Set("app.review_url", d.srv.URL)
	ko.Set("app.review_hmac_secret", secret)
	return d
}

func lcApp(t *testing.T) *App {
	t.Helper()
	i, err := i18n.New([]byte(`{"_.code":"en","_.name":"English","campaigns.reviewNotConfigured":"off","campaigns.langClone.unavailable":"unavailable"}`))
	if err != nil {
		t.Fatal(err)
	}
	return &App{i18n: i, log: log.New(io.Discard, "", 0)}
}

type lcReq struct {
	method, path, ctype string
	body                []byte
	params              []string // name, value, name, value…
	handler             func(*App) echo.HandlerFunc
}

func lcCall(t *testing.T, a *App, u auth.User, r lcReq) (*httptest.ResponseRecorder, error) {
	t.Helper()
	e := echo.New()
	req := httptest.NewRequest(r.method, r.path, bytes.NewReader(r.body))
	if r.ctype != "" {
		req.Header.Set(echo.HeaderContentType, r.ctype)
	}
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	var names, values []string
	for i := 0; i+1 < len(r.params); i += 2 {
		names, values = append(names, r.params[i]), append(values, r.params[i+1])
	}
	c.SetParamNames(names...)
	c.SetParamValues(values...)
	c.Set(auth.UserHTTPCtxKey, u)
	return rec, r.handler(a)(c)
}

func lcMultipart(t *testing.T, name string, data []byte, slot string) ([]byte, string) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	fw, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(data)
	if slot != "" {
		_ = w.WriteField("slot", slot)
	}
	_ = w.Close()
	return b.Bytes(), w.FormDataContentType()
}

// lcRoutes is one valid request per route (the campaign id 216).
func lcRoutes(t *testing.T) []lcReq {
	up, ct := lcMultipart(t, "hero-03.png", lcPNG(t, lcImage(40, 10, false)), "block-03")
	js := echo.MIMEApplicationJSON
	return []lcReq{
		{http.MethodGet, "/x", "", nil, []string{"id", "216"}, func(a *App) echo.HandlerFunc { return hasID(a.GetLangCloneCheck) }},
		{http.MethodPost, "/x", ct, up, []string{"id", "216"}, func(a *App) echo.HandlerFunc { return hasID(a.UploadLangCloneBlank) }},
		{http.MethodDelete, "/x", "", nil, []string{"id", "216", "fileId", lcFile}, func(a *App) echo.HandlerFunc { return hasID(a.DeleteLangCloneBlank) }},
		{http.MethodGet, "/x", "", nil, []string{"id", "216", "fileId", lcFile}, func(a *App) echo.HandlerFunc { return hasID(a.GetLangCloneBlankThumb) }},
		{http.MethodPost, "/x", js, []byte(`{"langs":["es","de"]}`), []string{"id", "216"}, func(a *App) echo.HandlerFunc { return hasID(a.StartLangClone) }},
		{http.MethodGet, "/x?job=" + lcFile, "", nil, []string{"id", "216"}, func(a *App) echo.HandlerFunc { return hasID(a.GetLangCloneStatus) }},
		{http.MethodGet, "/x", "", nil, []string{"id", "216", "jobId", lcFile, "name", "preview-es.jpg"}, func(a *App) echo.HandlerFunc { return hasID(a.GetLangCloneJobImage) }},
		{http.MethodPost, "/x", js, []byte(`{"langs":["es"]}`), []string{"id", "216", "jobId", lcFile}, func(a *App) echo.HandlerFunc { return hasID(a.ConfirmLangClone) }},
	}
}

func TestLangCloneDoor(t *testing.T) {
	a := lcApp(t)
	u := baUser([]string{"campaigns:lang_clone", "campaigns:manage_all"})
	u.Username = "alice"
	jpegB64 := base64.StdEncoding.EncodeToString(lcJPEG(t, lcImage(10, 10, false)))

	// The review URL empty: 503, nothing sent.
	ko.Set("app.review_url", "")
	for i, r := range lcRoutes(t) {
		if _, err := lcCall(t, a, u, r); httpCode(err) != http.StatusServiceUnavailable {
			t.Fatalf("route %d with no review URL: %v, want 503", i, err)
		}
	}

	d := newLCDoor(t, "door-secret")
	ok := func(mode string) (int, string) {
		if mode == "clone-image" {
			return 200, `{"ok":true,"type":"image/jpeg","data":"` + jpegB64 + `"}`
		}
		return 200, `{"ok":true,"mode":"` + mode + `"}`
	}
	d.answer = ok
	wantModes := []string{"clone-check", "clone-upload", "clone-remove", "clone-image", "clone-start", "clone-status", "clone-image", "clone-confirm"}
	for i, r := range lcRoutes(t) {
		rec, err := lcCall(t, a, u, r)
		if err != nil || rec.Code != http.StatusOK {
			t.Fatalf("route %d: %v %d %s", i, err, rec.Code, rec.Body.String())
		}
		if wantModes[i] == "clone-image" {
			h := rec.Header()
			if h.Get("Content-Type") != "image/jpeg" || h.Get("Cache-Control") != "private" || h.Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("route %d image headers: %v", i, h)
			}
			if b64 := base64.StdEncoding.EncodeToString(rec.Body.Bytes()); b64 != jpegB64 {
				t.Fatalf("route %d: the image bytes were not relayed", i)
			}
		} else if strings.TrimSpace(rec.Body.String()) != `{"data":{"ok":true,"mode":"`+wantModes[i]+`"}}` {
			t.Fatalf("route %d relayed %s", i, rec.Body.String())
		}
	}
	if len(d.bodies) != 8 {
		t.Fatalf("%d bodies sent, want 8", len(d.bodies))
	}
	for i, b := range d.bodies {
		if b["mode"] != wantModes[i] || b["campaignId"] != float64(216) {
			t.Fatalf("body %d: %v", i, b)
		}
	}
	upload := d.bodies[1]
	if upload["name"] != "hero-03.png" || upload["slot"] != "block-03" || upload["by"] != "alice" {
		t.Fatalf("upload body: %v", upload)
	}
	if d.bodies[4]["by"] != "alice" || d.bodies[7]["by"] != "alice" || d.bodies[5]["jobId"] != lcFile {
		t.Fatalf("start/status/confirm bodies: %v %v %v", d.bodies[4], d.bodies[5], d.bodies[7])
	}

	// The status mapping, on every route.
	for _, c := range []struct {
		code int
		body string
		want int
	}{
		{200, `{"ok":false,"error":"not_configured","message":"Language clone is not configured yet."}`, http.StatusServiceUnavailable},
		{200, `{"ok":false,"error":"not_found","message":"the image was not found"}`, http.StatusNotFound},
		{200, `{"ok":false,"error":"running","message":"a language clone of this campaign is already running","jobId":"` + lcFile + `"}`, http.StatusConflict},
		{500, `{"error":"boom"}`, http.StatusBadGateway},
		{200, `not json`, http.StatusBadGateway},
	} {
		d.answer = func(string) (int, string) { return c.code, c.body }
		for i, r := range lcRoutes(t) {
			rec, err := lcCall(t, a, u, r)
			got := rec.Code
			if err != nil {
				got = httpCode(err)
			}
			if got != c.want {
				t.Fatalf("answer %s on route %d: %d, want %d", c.body, i, got, c.want)
			}
			if c.want == http.StatusConflict && (err != nil || rec.Body.String() != c.body) {
				t.Fatalf("409 on route %d: %v %s, want the answer with its message", i, err, rec.Body.String())
			}
		}
	}

	// B-I6: shape refused before the Lambda is called.
	d.answer = ok
	d.bodies = nil
	bad := func(name string, data []byte, slot string) lcReq {
		b, ct := lcMultipart(t, name, data, slot)
		return lcReq{http.MethodPost, "/x", ct, b, []string{"id", "216"}, func(a *App) echo.HandlerFunc { return hasID(a.UploadLangCloneBlank) }}
	}
	png40 := lcPNG(t, lcImage(40, 10, false))
	js := echo.MIMEApplicationJSON
	// (mime/multipart already base-names a part's file name, so "../x.png" arrives as "x.png"; the
	// separator rule itself is TestLangCloneFileName.)
	for i, r := range []lcReq{
		bad("photo.jfif", png40, ""),
		bad(".x.png", png40, ""),
		bad("ok.png", png40, "../x"),
		bad("ok.png", []byte("not an image"), ""),
		bad("ok.png", lcHugeHeader(8000, 6000), ""),
		{http.MethodDelete, "/x", "", nil, []string{"id", "216", "fileId", "../../fonts"}, func(a *App) echo.HandlerFunc { return hasID(a.DeleteLangCloneBlank) }},
		{http.MethodGet, "/x", "", nil, []string{"id", "216", "fileId", "ABC"}, func(a *App) echo.HandlerFunc { return hasID(a.GetLangCloneBlankThumb) }},
		{http.MethodGet, "/x", "", nil, []string{"id", "216", "jobId", lcFile, "name", "../status.json"}, func(a *App) echo.HandlerFunc { return hasID(a.GetLangCloneJobImage) }},
		{http.MethodGet, "/x?job=nope", "", nil, []string{"id", "216"}, func(a *App) echo.HandlerFunc { return hasID(a.GetLangCloneStatus) }},
		{http.MethodPost, "/x", js, []byte(`{"langs":["en"]}`), []string{"id", "216"}, func(a *App) echo.HandlerFunc { return hasID(a.StartLangClone) }},
		{http.MethodPost, "/x", js, []byte(`{"langs":["es","es"]}`), []string{"id", "216"}, func(a *App) echo.HandlerFunc { return hasID(a.StartLangClone) }},
		{http.MethodPost, "/x", js, []byte(`{"langs":[]}`), []string{"id", "216", "jobId", lcFile}, func(a *App) echo.HandlerFunc { return hasID(a.ConfirmLangClone) }},
		{http.MethodGet, "/x", "", nil, []string{"id", "0"}, func(a *App) echo.HandlerFunc { return hasID(a.GetLangCloneCheck) }},
	} {
		_, err := lcCall(t, a, u, r)
		if c := httpCode(err); c != http.StatusBadRequest && c != http.StatusRequestEntityTooLarge {
			t.Fatalf("bad request %d: %v, want 400/413", i, err)
		}
	}
	if len(d.bodies) != 0 {
		t.Fatalf("a bad request reached the Lambda: %v", d.bodies)
	}

	// The upload's sizing step on the route: a wide PNG leaves as a 1200-wide PNG.
	if _, err := lcCall(t, a, u, bad("wide.png", lcPNG(t, lcImage(2400, 100, false)), "")); err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(d.bodies[0]["data"].(string))
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(raw)); err != nil || cfg.Width != 1200 || format != "png" {
		t.Fatalf("sized upload: %d %s %v", cfg.Width, format, err)
	}
}
