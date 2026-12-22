package optimizer

// Fork -- integrations listmonk/LANGUAGE-CLONE-BUTTON-SPEC B-I17: ResizeToMaxWidth is the one resize
// of a still image (Optimize and the Language clone upload route both call it): wider than
// MaxImageWidth -> exactly MaxImageWidth wide, aspect kept; not wider -> the same image, untouched.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"regexp"
	"testing"
)

func TestResizeToMaxWidth(t *testing.T) {
	wide := image.NewNRGBA(image.Rect(0, 0, 2400, 600))
	for x := 0; x < 2400; x++ {
		wide.SetNRGBA(x, 0, color.NRGBA{uint8(x), 0, 0, 255})
	}
	got := ResizeToMaxWidth(wide)
	if b := got.Bounds(); b.Dx() != MaxImageWidth || b.Dy() != 300 {
		t.Fatalf("wide: %v, want %d×300", b, MaxImageWidth)
	}
	for _, w := range []int{MaxImageWidth, 640} {
		img := image.NewNRGBA(image.Rect(0, 0, w, 10))
		if ResizeToMaxWidth(img) != image.Image(img) {
			t.Fatalf("%d wide: not the same image", w)
		}
	}
}

// Optimize resizes through ResizeToMaxWidth (one call site of the Lanczos resize for stills), and
// its still-image output for a wide upload is MaxImageWidth wide.
func TestOptimizeResizesThroughResizeToMaxWidth(t *testing.T) {
	src, err := os.ReadFile("optimizer.go")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`img = ResizeToMaxWidth\(img\)`).Match(src) {
		t.Fatal("Optimize does not call ResizeToMaxWidth")
	}
	if n := len(regexp.MustCompile(`imaging\.Resize\(img, MaxImageWidth, 0, imaging\.Lanczos\)`).FindAll(src, -1)); n != 1 {
		t.Fatalf("%d still-image resize calls, want 1 (inside ResizeToMaxWidth)", n)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 1800, 90))); err != nil {
		t.Fatal(err)
	}
	out, err := Optimize(b.Bytes(), "png")
	if err != nil || out.Width != MaxImageWidth {
		t.Fatalf("Optimize: %d px (%v), want %d", out.Width, err, MaxImageWidth)
	}
}
