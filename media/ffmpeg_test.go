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
