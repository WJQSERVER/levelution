package media

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func requireFFmpeg(t *testing.T) Tool {
	t.Helper()
	tool := Find("", "")
	if !tool.Available() || !tool.ProbeAvailable() {
		t.Skip("ffmpeg/ffprobe not installed")
	}
	return tool
}

// makeVideo makes a 2 second test video with a sine audio track.
func makeVideo(t *testing.T, tool Tool, dir string) string {
	t.Helper()
	out := filepath.Join(dir, "in.mp4")
	cmd := exec.Command(tool.FFmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=size=320x240:rate=10:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("making the test video: %v: %s", err, msg)
	}
	return out
}

func TestProbeExtractBurn(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	video := makeVideo(t, tool, dir)
	ctx := context.Background()

	if v, err := tool.Version(ctx); err != nil || v == "" {
		t.Fatalf("Version = %q, %v", v, err)
	}

	info, err := tool.Probe(ctx, video)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasAudio || !info.HasVideo || info.Width != 320 || info.Height != 240 {
		t.Fatalf("probe = %+v", info)
	}
	if info.Duration < 1900*time.Millisecond || info.Duration > 2100*time.Millisecond {
		t.Errorf("duration = %v", info.Duration)
	}

	wav := filepath.Join(dir, "audio.wav")
	var extractDone time.Duration
	err = tool.ExtractAudio(ctx, video, wav, ExtractOptions{
		Start: 500 * time.Millisecond, End: 1500 * time.Millisecond,
		Progress: func(done, total time.Duration) { extractDone = done },
	})
	if err != nil {
		t.Fatal(err)
	}
	if extractDone == 0 {
		t.Error("extract reported no progress")
	}
	audioInfo, err := tool.Probe(ctx, wav)
	if err != nil {
		t.Fatal(err)
	}
	if audioInfo.HasVideo || !audioInfo.HasAudio {
		t.Errorf("extracted streams = %+v", audioInfo)
	}
	if d := audioInfo.Duration; d < 900*time.Millisecond || d > 1100*time.Millisecond {
		t.Errorf("extracted duration = %v, want about 1s", d)
	}

	sub := filepath.Join(dir, "subs.srt")
	if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:01,500\nhello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	var burned time.Duration
	if err := tool.BurnSubtitles(ctx, video, sub, out, BurnOptions{
		CRF: 28, Preset: "ultrafast",
		Progress: func(done, total time.Duration) { burned = done },
	}); err != nil {
		t.Fatal(err)
	}
	if burned == 0 {
		t.Error("burn reported no progress")
	}
	outInfo, err := tool.Probe(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	if !outInfo.HasVideo || !outInfo.HasAudio {
		t.Errorf("burned output = %+v", outInfo)
	}
}

func TestEncodeOptionDefaults(t *testing.T) {
	var o EncodeOptions
	if o.videoCodec() != "libx264" || o.crf() != 20 || o.preset() != "veryfast" ||
		o.audioCodec() != "aac" || o.audioBitrate() != "192k" ||
		o.audioRate() != 48000 || o.audioChannels() != 2 {
		t.Errorf("defaults: %+v", o)
	}
	o = EncodeOptions{VideoCodec: "h265", CRF: 28, Preset: "medium",
		AudioCodec: "libmp3lame", AudioBitrate: "320k", AudioRate: 44100, AudioChannels: 1}
	if o.videoCodec() != "libx265" || o.crf() != 28 || o.preset() != "medium" ||
		o.audioCodec() != "libmp3lame" || o.audioBitrate() != "320k" ||
		o.audioRate() != 44100 || o.audioChannels() != 1 {
		t.Errorf("custom: %+v", o)
	}
}

func TestDecodeOptionsArgs(t *testing.T) {
	if got := (DecodeOptions{}).args(); len(got) != 0 {
		t.Errorf("software decode args = %q", got)
	}
	got := DecodeOptions{HWAccel: "qsv", Decoder: "h264_qsv"}.args()
	want := []string{"-hwaccel", "qsv", "-c:v", "h264_qsv"}
	if len(got) != len(want) {
		t.Fatalf("args = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("arg %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestConcatUnknownHWAccel(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	video := makeVideo(t, tool, dir)
	err := tool.Concat(context.Background(), []ClipSpec{{Path: video}},
		filepath.Join(dir, "x.mp4"), ConcatOptions{Decode: DecodeOptions{HWAccel: "definitely-not-real"}})
	if err == nil {
		t.Error("an unknown hwaccel did not fail")
	}
}

func TestCancel(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	video := makeVideo(t, tool, dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := tool.ExtractAudio(ctx, video, filepath.Join(dir, "x.wav"), ExtractOptions{})
	if err == nil {
		t.Error("extracting with a cancelled context did not fail")
	}
}

func TestFindExplicitPath(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if tool := Find(exe, ""); tool.FFmpeg != exe {
		t.Errorf("explicit path = %q, want %q", tool.FFmpeg, exe)
	}
	// A path that does not exist falls back to the PATH.
	if tool := Find("/nonexistent/ffmpeg", ""); tool.FFmpeg == "/nonexistent/ffmpeg" {
		t.Errorf("invalid explicit path was kept: %q", tool.FFmpeg)
	}
}

func TestSplitPathList(t *testing.T) {
	// An unbalanced quote: filepath.SplitList would merge the last two.
	got := splitPathList(`C:\a;"C:\b;C:\c`, ';')
	want := []string{`C:\a`, `C:\b`, `C:\c`}
	if len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestLookPathFallback(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	// A stray quote before the real directory: exec.LookPath may still find
	// it on Unix, but the fallback must work from the raw PATH too.
	t.Setenv("PATH", `"`+"nowhere"+string(os.PathListSeparator)+dir)
	if got := splitPathList(os.Getenv("PATH"), os.PathListSeparator); len(got) == 0 || got[len(got)-1] != dir {
		t.Fatalf("split = %q", got)
	}
}

func TestConcat(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	ctx := context.Background()

	// Two videos of different sizes, and an audio-only clip.
	a := makeVideo(t, tool, dir)
	b := filepath.Join(dir, "second.mp4")
	cmd := exec.Command(tool.FFmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=size=640x360:rate=15:duration=1",
		"-f", "lavfi", "-i", "sine=frequency=880:duration=1",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", b)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("making the second video: %v: %s", err, msg)
	}
	wav := filepath.Join(dir, "voice.wav")
	if err := tool.ExtractAudio(ctx, a, wav, ExtractOptions{Start: 0, End: time.Second}); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "joined.mp4")
	var last, total time.Duration
	err := tool.Concat(ctx, []ClipSpec{
		{Path: a},
		{Path: b, In: 200 * time.Millisecond},
		{Path: wav},
	}, out, ConcatOptions{
		Progress: func(done, tot time.Duration) { last, total = done, tot },
	})
	if err != nil {
		t.Fatal(err)
	}
	if last == 0 || total == 0 {
		t.Errorf("no progress: done %v total %v", last, total)
	}
	info, err := tool.Probe(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasVideo || !info.HasAudio {
		t.Errorf("joined output = %+v", info)
	}
	// 2s + 0.8s trimmed + 1s audio.
	if d := info.Duration; d < 3500*time.Millisecond || d > 4000*time.Millisecond {
		t.Errorf("joined duration = %v, want about 3.8s", d)
	}
	if info.Width != 320 || info.Height != 240 {
		t.Errorf("joined size = %dx%d, want the first clip's 320x240", info.Width, info.Height)
	}
}

func TestConcatCancel(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	video := makeVideo(t, tool, dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := tool.Concat(ctx, []ClipSpec{{Path: video}}, filepath.Join(dir, "x.mp4"), ConcatOptions{})
	if err == nil {
		t.Error("concatenating with a cancelled context did not fail")
	}
}

func TestConcatWatermark(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	ctx := context.Background()

	// A blue clip with sound.
	video := filepath.Join(dir, "blue.mp4")
	cmd := exec.Command(tool.FFmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=blue:s=320x240:r=10:d=2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", video)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("making the video: %v: %s", err, msg)
	}

	// A red 32x32 logo.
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
		t.Fatal(err)
	}
	f.Close()

	out := filepath.Join(dir, "watermarked.mp4")
	err = tool.Concat(ctx, []ClipSpec{{Path: video}}, out, ConcatOptions{
		Watermark: &WatermarkSpec{ImagePath: logo, Position: "bottom-right", Margin: 0, Opacity: 1},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Look at one frame: the corner is red, the rest stays blue.
	frame := filepath.Join(dir, "frame.png")
	cmd = exec.Command(tool.FFmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-ss", "1", "-i", out, "-frames:v", "1", frame)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("extracting a frame: %v: %s", err, msg)
	}
	f, err = os.Open(frame)
	if err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	b := im.Bounds()
	r, g, bl, _ := im.At(b.Dx()-16, b.Dy()-16).RGBA()
	if r>>8 < 150 || g>>8 > 100 || bl>>8 > 100 {
		t.Errorf("corner pixel = %d,%d,%d, want red", r>>8, g>>8, bl>>8)
	}
	r, g, bl, _ = im.At(8, 8).RGBA()
	if bl>>8 < 150 || r>>8 > 100 {
		t.Errorf("top-left pixel = %d,%d,%d, want blue", r>>8, g>>8, bl>>8)
	}
}

func TestPartSubtitles(t *testing.T) {
	subs := []Subtitle{
		{Start: 0, End: time.Second, Text: "a"},
		{Start: 1500 * time.Millisecond, End: 3 * time.Second, Text: "b"},
		{Start: 5 * time.Second, End: 6 * time.Second, Text: "c"},
	}
	// The part covers [2s, 4s): only b, clamped to the part.
	got := partSubtitles(subs, 2*time.Second, 2*time.Second)
	want := "1\n00:00:00,000 --> 00:00:01,000\nb\n\n"
	if got != want {
		t.Errorf("srt = %q, want %q", got, want)
	}
	if got := partSubtitles(subs, 10*time.Second, time.Second); got != "" {
		t.Errorf("no cue expected, got %q", got)
	}
	if got := partSubtitles(subs, 0, 0); got != "" {
		t.Errorf("zero duration = %q", got)
	}
}

func TestConcatWithSubtitles(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	video := makeVideo(t, tool, dir)
	out := filepath.Join(dir, "subbed.mp4")
	err := tool.Concat(context.Background(), []ClipSpec{{Path: video}}, out, ConcatOptions{
		Subtitles: []Subtitle{{Start: 100 * time.Millisecond, End: 800 * time.Millisecond, Text: "hello"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(out); err != nil || fi.Size() == 0 {
		t.Fatalf("output: %v %v", fi, err)
	}
}
