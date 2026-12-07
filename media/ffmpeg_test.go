package media

import (
	"context"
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
	tool := Find("/nonexistent/ffmpeg", "")
	if tool.FFmpeg != "/nonexistent/ffmpeg" {
		t.Errorf("explicit path = %q", tool.FFmpeg)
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
