package media

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// renderFilters runs a VideoFilters chain over in with plain ffmpeg.
func renderFilters(t *testing.T, tool Tool, in, out string, f VideoFilters, dur time.Duration) {
	t.Helper()
	chain := f.Filter(dur)
	if chain == "" {
		t.Fatal("empty filter chain")
	}
	cmd := exec.Command(tool.FFmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-i", in, "-vf", chain, "-an",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("rendering %q: %v: %s", chain, err, msg)
	}
}

// frameAt extracts one frame of video at the given time as a decoded PNG.
func frameAt(t *testing.T, tool Tool, video string, at time.Duration) image.Image {
	t.Helper()
	path := filepath.Join(t.TempDir(), "frame.png")
	cmd := exec.Command(tool.FFmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-ss", formatSeconds(at), "-i", video, "-frames:v", "1", path)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("extracting a frame at %v: %v: %s", at, err, msg)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	im, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return im
}

func pixelLuma(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	return 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(b>>8)
}

func lumaAt(im image.Image, x, y int) float64 { return pixelLuma(im.At(x, y)) }

func meanLuma(im image.Image) float64 {
	b := im.Bounds()
	var sum float64
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			sum += lumaAt(im, x, y)
		}
	}
	return sum / float64(b.Dx()*b.Dy())
}

func lumaVariance(im image.Image) float64 {
	b := im.Bounds()
	m := meanLuma(im)
	var sum float64
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			d := lumaAt(im, x, y) - m
			sum += d * d
		}
	}
	return sum / float64(b.Dx()*b.Dy())
}

// makeChecker makes a short fine checkerboard, whose high frequency detail a
// blur removes almost completely.
func makeChecker(t *testing.T, tool Tool, dir string) string {
	t.Helper()
	out := filepath.Join(dir, "checker.mp4")
	cmd := exec.Command(tool.FFmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i",
		"nullsrc=s=320x240:r=10:d=2,geq=lum='if(mod(floor(X/4)+floor(Y/4),2),235,16)':cb=128:cr=128",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("making a checkerboard: %v: %s", err, msg)
	}
	return out
}

// makeSolid makes a short single-colour clip, so a brightness change has a
// known starting point and a fade is the only thing that varies over time.
func makeSolid(t *testing.T, tool Tool, dir, c string) string {
	t.Helper()
	out := filepath.Join(dir, c+".mp4")
	cmd := exec.Command(tool.FFmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", fmt.Sprintf("color=c=%s:s=160x120:r=10:d=2", c),
		"-c:v", "libx264", "-pix_fmt", "yuv420p", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("making a solid clip: %v: %s", err, msg)
	}
	return out
}

func TestVideoFiltersFilter(t *testing.T) {
	cases := []struct {
		name string
		f    VideoFilters
		dur  time.Duration
		want string
	}{
		{"empty", VideoFilters{}, time.Second, ""},
		{"crop", VideoFilters{CropW: 160, CropH: 120, CropX: 10, CropY: 20}, 0,
			"crop=160:120:10:20"},
		{"rotate", VideoFilters{RotateDegrees: 90}, 0, "rotate=1.570796"},
		{"flips", VideoFilters{FlipH: true, FlipV: true}, 0, "hflip,vflip"},
		{"brightness", VideoFilters{Brightness: 0.2}, 0,
			"eq=brightness=0.200:contrast=1.000:saturation=1.000"},
		{"zero contrast and saturation are neutral",
			VideoFilters{Brightness: 0.1, Contrast: 0, Saturation: 0}, 0,
			"eq=brightness=0.100:contrast=1.000:saturation=1.000"},
		{"blur", VideoFilters{Blur: 4}, 0, "gblur=sigma=4.00"},
		{"sharpen", VideoFilters{Sharpen: 1.5}, 0, "unsharp=5:5:1.50"},
		{"denoise", VideoFilters{Denoise: true}, 0, "hqdn3d"},
		{"fades", VideoFilters{FadeIn: time.Second, FadeOut: 500 * time.Millisecond},
			2 * time.Second, "fade=t=in:st=0:d=1.000,fade=t=out:st=1.500:d=0.500"},
		{"fade out without a duration", VideoFilters{FadeOut: time.Second}, 0, ""},
		{"fixed order", VideoFilters{
			CropW: 100, CropH: 50, CropX: 1, CropY: 2,
			RotateDegrees: 90, FlipH: true, FlipV: true,
			Brightness: 0.1, Contrast: 1.2, Saturation: 0.8,
			Blur: 2, Sharpen: 1, Denoise: true,
			FadeIn: time.Second, FadeOut: time.Second,
		}, 2 * time.Second,
			"crop=100:50:1:2,rotate=1.570796,hflip,vflip," +
				"eq=brightness=0.100:contrast=1.200:saturation=0.800," +
				"gblur=sigma=2.00,unsharp=5:5:1.00,hqdn3d," +
				"fade=t=in:st=0:d=1.000,fade=t=out:st=1.000:d=1.000"},
	}
	for _, c := range cases {
		if got := c.f.Filter(c.dur); got != c.want {
			t.Errorf("%s: Filter = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestVideoFiltersEmpty(t *testing.T) {
	if !(VideoFilters{}).Empty() {
		t.Error("zero chain is not empty")
	}
	for _, f := range []VideoFilters{
		{Brightness: 0.2},
		{Contrast: 2},
		{Saturation: 0.5},
		{Blur: 1},
		{Sharpen: 1},
		{Denoise: true},
		{FlipH: true},
		{RotateDegrees: 45},
		{CropW: 10, CropH: 10},
		{FadeIn: time.Second},
		{FadeOut: time.Second},
	} {
		if f.Empty() {
			t.Errorf("%+v is empty", f)
		}
	}
	if !(VideoFilters{Contrast: 0, Saturation: 0}).Empty() {
		t.Error("zero contrast and saturation should be neutral")
	}
}

func TestVideoFiltersBrightness(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	in := makeSolid(t, tool, dir, "gray")
	out := filepath.Join(dir, "bright.mp4")
	renderFilters(t, tool, in, out, VideoFilters{Brightness: 0.2}, 2*time.Second)

	before := meanLuma(frameAt(t, tool, in, time.Second))
	after := meanLuma(frameAt(t, tool, out, time.Second))
	if after <= before {
		t.Errorf("mean luma %v did not rise from %v", after, before)
	}
	if after < before+10 {
		t.Errorf("mean luma rose only from %v to %v, want a clear increase", before, after)
	}
}

func TestVideoFiltersBlur(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	in := makeChecker(t, tool, dir)
	out := filepath.Join(dir, "blurred.mp4")
	renderFilters(t, tool, in, out, VideoFilters{Blur: 4}, 2*time.Second)

	before := lumaVariance(frameAt(t, tool, in, time.Second))
	after := lumaVariance(frameAt(t, tool, out, time.Second))
	if after >= 0.6*before {
		t.Errorf("variance %v did not drop significantly from %v", after, before)
	}
}

func TestVideoFiltersCrop(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	in := makeVideo(t, tool, dir)
	out := filepath.Join(dir, "cropped.mp4")
	renderFilters(t, tool, in, out, VideoFilters{CropW: 160, CropH: 120}, 2*time.Second)

	info, err := tool.Probe(context.Background(), out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 160 || info.Height != 120 {
		t.Errorf("cropped size = %dx%d, want 160x120", info.Width, info.Height)
	}
}

func TestVideoFiltersFlipH(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	in := makeVideo(t, tool, dir)
	out := filepath.Join(dir, "flipped.mp4")
	renderFilters(t, tool, in, out, VideoFilters{FlipH: true}, 2*time.Second)

	orig := frameAt(t, tool, in, time.Second)
	flipped := frameAt(t, tool, out, time.Second)
	if orig.Bounds() != flipped.Bounds() {
		t.Fatalf("bounds = %v, flipped %v", orig.Bounds(), flipped.Bounds())
	}
	b := orig.Bounds()
	var mirrored, plain float64
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			f := lumaAt(flipped, x, y)
			mirrored += math.Abs(f - lumaAt(orig, b.Min.X+b.Max.X-1-x, y))
			plain += math.Abs(f - lumaAt(orig, x, y))
			n++
		}
	}
	mirrored /= float64(n)
	plain /= float64(n)
	if mirrored > 6 {
		t.Errorf("flipped frame differs from the mirror by %.2f on average", mirrored)
	}
	if plain < 20 {
		t.Errorf("source is too symmetric to tell the flip apart: %.2f", plain)
	}
}

func TestVideoFiltersFadeIn(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	in := makeSolid(t, tool, dir, "white")
	out := filepath.Join(dir, "faded.mp4")
	renderFilters(t, tool, in, out, VideoFilters{FadeIn: time.Second}, 2*time.Second)

	early := meanLuma(frameAt(t, tool, out, 100*time.Millisecond))
	late := meanLuma(frameAt(t, tool, out, 1500*time.Millisecond))
	if early >= late/2 {
		t.Errorf("first frame luma %v is not clearly darker than %v", early, late)
	}
}

// TestConcatVideoFilters checks the chain is wired into both the plain -vf
// path and the watermark's -filter_complex path.
func TestConcatVideoFilters(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	ctx := context.Background()
	in := makeVideo(t, tool, dir)
	before := meanLuma(frameAt(t, tool, in, time.Second))

	t.Run("vf", func(t *testing.T) {
		out := filepath.Join(dir, "plain.mp4")
		if err := tool.Concat(ctx, []ClipSpec{{Path: in}}, out, ConcatOptions{
			Video: &VideoFilters{Brightness: 0.2},
		}); err != nil {
			t.Fatal(err)
		}
		if after := meanLuma(frameAt(t, tool, out, time.Second)); after <= before {
			t.Errorf("mean luma %v did not rise from %v", after, before)
		}
	})

	t.Run("watermark", func(t *testing.T) {
		logo := filepath.Join(dir, "logo.png")
		img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
			}
		}
		f, err := os.Create(logo)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()

		out := filepath.Join(dir, "watermarked.mp4")
		if err := tool.Concat(ctx, []ClipSpec{{Path: in}}, out, ConcatOptions{
			Watermark: &WatermarkSpec{ImagePath: logo, Position: "bottom-right", Opacity: 1},
			Video:     &VideoFilters{Brightness: 0.2},
		}); err != nil {
			t.Fatal(err)
		}
		if after := meanLuma(frameAt(t, tool, out, time.Second)); after <= before {
			t.Errorf("mean luma %v did not rise from %v", after, before)
		}
	})
}
