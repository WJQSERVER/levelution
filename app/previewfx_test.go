package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"levelution/locales"
)

func TestPreviewEffectShader(t *testing.T) {
	a := New()
	a.ensurePreviewShader()
	if a.previewShader == nil || a.previewValues == nil {
		t.Fatal("shader not compiled")
	}
	a.setPreviewFX(previewFXState{contrast: 1, saturation: 1, brightness: 0.25})
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(40), s.Height(20), s.Background(s.RGB(0, 100, 0))).
			Effect(a.previewShader.Effect(shader.Options{Values: a.previewValues}))
	}, 40, 20)
	img := tt.Image()
	r, g, b, _ := img.At(20, 10).RGBA()
	if g>>8 <= 100 || r>>8 == 0 || b>>8 == 0 {
		t.Errorf("brightened green = %d %d %d", r>>8, g>>8, b>>8)
	}
}

func TestPreviewFade(t *testing.T) {
	a := New()
	a.editClips.Set([]EditClip{{ID: 1, Start: 0, Duration: 10, Track: trackVideo}})
	a.veFadeIn.Set(2)
	a.veFadeOut.Set(2)
	cases := map[float64]float64{0: 0, 1: 0.5, 5: 1, 9: 0.5, 9.5: 0.25}
	for at, want := range cases {
		a.playhead.Set(at)
		if got := a.previewFade(); got != want {
			t.Errorf("fade at %v = %v, want %v", at, got, want)
		}
	}
	// Past the clip nothing shows, so the fade does not matter.
	a.playhead.Set(10)
	if got := a.previewFade(); got != 1 {
		t.Errorf("fade past the end = %v", got)
	}
}

func TestWatermarkPreviewImage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wm.png")
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	a := New()
	a.wmOn.Set(true)
	a.wmPath.Set(path)
	tt := ui.NewTester(a.View, 1100, 720)
	if err := tt.Click(locales.NavEdit()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.wmImage.Peek() == nil {
		t.Fatal("the watermark picture was not decoded")
	}

	// The place codes map to the monitor's corners.
	bottomRight := wmPositionChoices()[0].Label
	if watermarkJustify(bottomRight) != s.End || watermarkAlign(bottomRight) != s.End {
		t.Errorf("bottom right aligns %v %v", watermarkJustify(bottomRight), watermarkAlign(bottomRight))
	}
	topLeft := wmPositionChoices()[3].Label
	if watermarkJustify(topLeft) != s.Start || watermarkAlign(topLeft) != s.Start {
		t.Errorf("top left aligns %v %v", watermarkJustify(topLeft), watermarkAlign(topLeft))
	}
}

func TestPreviewEffectRotates(t *testing.T) {
	a := New()
	a.ensurePreviewShader()
	halves := func() {
		ui.Box().Style(s.Width(40), s.Height(20)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(ui.Rect{X: 0, Y: 0, W: 20, H: 20}, s.RGB(255, 0, 0), 0)
				p.Fill(ui.Rect{X: 20, Y: 0, W: 20, H: 20}, s.RGB(0, 255, 0), 0)
			}).Effect(a.previewShader.Effect(shader.Options{Values: a.previewValues}))
	}
	colorAt := func(tt *ui.Tester, x, y int) (r, g uint32) {
		rr, gg, _, _ := tt.Image().At(x, y).RGBA()
		return rr >> 8, gg >> 8
	}

	a.setPreviewFX(previewFXState{rotate: 180, contrast: 1, saturation: 1})
	tt := ui.NewTester(halves, 40, 20)
	if r, g := colorAt(tt, 10, 10); r != 0 || g != 255 {
		t.Errorf("turned left pixel = %d %d, want green", r, g)
	}
	if r, g := colorAt(tt, 30, 10); r != 255 || g != 0 {
		t.Errorf("turned right pixel = %d %d, want red", r, g)
	}

	a.setPreviewFX(previewFXState{flipH: true, contrast: 1, saturation: 1})
	tt = ui.NewTester(halves, 40, 20)
	if r, g := colorAt(tt, 10, 10); r != 0 || g != 255 {
		t.Errorf("flipped left pixel = %d %d, want green", r, g)
	}
}

func TestPreviewEffectNeighbours(t *testing.T) {
	a := New()
	a.ensurePreviewShader()
	a.setPreviewFX(previewFXState{contrast: 1, saturation: 1, blur: 3, sharpen: 1, denoise: true})
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(30), s.Height(20), s.Background(s.RGB(10, 200, 30))).
			Effect(a.previewShader.Effect(shader.Options{Values: a.previewValues}))
	}, 30, 20)
	img := tt.Image()
	r, g, b, _ := img.At(15, 10).RGBA()
	if g>>8 == 0 || r>>8 == 0 || b>>8 == 0 {
		t.Errorf("blurred green = %d %d %d", r>>8, g>>8, b>>8)
	}
}
