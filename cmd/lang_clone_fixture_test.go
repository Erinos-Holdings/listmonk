package main

// Fork -- integrations listmonk/LANGUAGE-CLONE-BUTTON-SPEC B-I18: the generator of the integrations
// fixture tests/fixtures/language-clone/wide/. Runs ONLY with LANG_CLONE_FIXTURE_OUT set to that
// folder (its parent holds c216's slice 03): slice 03's English and blank, enlarged ×2 as a
// designer's wide originals; the English passed through optimizer.Optimize (Media's path), the blank
// through the upload route's sizing step (ResizeToMaxWidth, then PNG). A generator, not a pin: the
// committed copies are asserted by the integrations detect.test.ts (same pixel size, 18 lines), and
// B-I17's tests prove the route's output.

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/disintegration/imaging"
	"github.com/knadh/listmonk/internal/media/optimizer"
)

const (
	lcFixEnglish = "UPDATED_20261013-ThirstyGirl-first-purchase-thank-you-Email-EN_03.jpg"
	lcFixBlank   = "20261218-ThirstyGirl-first-purchase-thank-you-Email-03.jpg"
)

func TestGenerateLangCloneWideFixture(t *testing.T) {
	out := os.Getenv("LANG_CLONE_FIXTURE_OUT")
	if out == "" {
		t.Skip("LANG_CLONE_FIXTURE_OUT not set (a generator, run by hand)")
	}
	src := filepath.Dir(filepath.Clean(out))
	enlarge := func(name string) image.Image {
		b, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return imaging.Resize(img, img.Bounds().Dx()*2, 0, imaging.Lanczos)
	}

	// The designer's wide English original (a high-quality JPEG, as exported), through Media's path.
	var en bytes.Buffer
	if err := jpeg.Encode(&en, enlarge(lcFixEnglish), &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	media, err := optimizer.Optimize(en.Bytes(), "jpg")
	if err != nil {
		t.Fatal(err)
	}

	// The designer's wide text-free original (PNG), through the upload route's sizing step.
	var bl bytes.Buffer
	if err := png.Encode(&bl, enlarge(lcFixBlank)); err != nil {
		t.Fatal(err)
	}
	sized, problem := langCloneSize(bl.Bytes())
	if problem != "" {
		t.Fatalf("the blank's sizing: %s", problem)
	}

	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	enName := "wide-EN_03." + media.Ext
	if err := os.WriteFile(filepath.Join(out, enName), media.Data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "wide-03.png"), sized, 0o644); err != nil {
		t.Fatal(err)
	}
	ec, _, _ := image.DecodeConfig(bytes.NewReader(media.Data))
	bc, _, _ := image.DecodeConfig(bytes.NewReader(sized))
	t.Logf("wrote %s (%d×%d, %d bytes) and wide-03.png (%d×%d, %d bytes)", enName, ec.Width, ec.Height, len(media.Data), bc.Width, bc.Height, len(sized))
	if ec.Width != bc.Width || ec.Height != bc.Height {
		t.Fatalf("the pair differs in size: %d×%d vs %d×%d", ec.Width, ec.Height, bc.Width, bc.Height)
	}
}
