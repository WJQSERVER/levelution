package media

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"levelution/audio"
)

func makeSine(t *testing.T, tool Tool, dir string, freq int, dur time.Duration) string {
	t.Helper()
	out := filepath.Join(dir, fmt.Sprintf("sine-%d.wav", freq))
	cmd := exec.Command(tool.FFmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:duration=%.2f", freq, dur.Seconds()),
		"-ar", "16000", "-ac", "1", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("making a sine: %v: %s", err, msg)
	}
	return out
}

func decodeMono(t *testing.T, path string) []float32 {
	t.Helper()
	clip, err := audio.DecodeFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return clip.Mono()
}

func rms(s []float32) float64 {
	if len(s) == 0 {
		return 0
	}
	var sum float64
	for _, v := range s {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(s)))
}

func TestApplyAudioVolume(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	ctx := context.Background()
	in := makeSine(t, tool, dir, 440, 2*time.Second)
	out := filepath.Join(dir, "vol.wav")
	if err := tool.ApplyAudio(ctx, in, out, AudioFilters{VolumeDB: -6}, nil); err != nil {
		t.Fatal(err)
	}
	ratio := rms(decodeMono(t, out)) / rms(decodeMono(t, in))
	// -6 dB is a gain of about 0.5.
	if ratio < 0.45 || ratio > 0.55 {
		t.Errorf("gain ratio = %v, want about 0.5", ratio)
	}
}

func TestApplyAudioHighPass(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	ctx := context.Background()
	ratio := func(freq int) float64 {
		in := makeSine(t, tool, dir, freq, time.Second)
		out := filepath.Join(dir, fmt.Sprintf("hp-%d.wav", freq))
		if err := tool.ApplyAudio(ctx, in, out, AudioFilters{HighPassHz: 1000}, nil); err != nil {
			t.Fatal(err)
		}
		return rms(decodeMono(t, out)) / rms(decodeMono(t, in))
	}
	if r := ratio(60); r > 0.15 {
		t.Errorf("60 Hz kept ratio %v, want it removed", r)
	}
	if r := ratio(5000); r < 0.8 {
		t.Errorf("5 kHz kept ratio %v, want it kept", r)
	}
}

func TestApplyAudioFades(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	ctx := context.Background()
	in := makeSine(t, tool, dir, 440, 2*time.Second)

	out := filepath.Join(dir, "fadein.wav")
	if err := tool.ApplyAudio(ctx, in, out, AudioFilters{FadeIn: time.Second}, nil); err != nil {
		t.Fatal(err)
	}
	s := decodeMono(t, out)
	head, tail := rms(s[:1600]), rms(s[len(s)-1600:])
	if head > 0.3*tail {
		t.Errorf("fade in: head %v, tail %v", head, tail)
	}

	out = filepath.Join(dir, "fadeout.wav")
	if err := tool.ApplyAudio(ctx, in, out, AudioFilters{FadeOut: 500 * time.Millisecond}, nil); err != nil {
		t.Fatal(err)
	}
	s = decodeMono(t, out)
	last, mid := rms(s[len(s)-800:]), rms(s[8000:8800])
	if last > 0.3*mid {
		t.Errorf("fade out: last %v, mid %v", last, mid)
	}
}

func TestApplyAudioTrimSilence(t *testing.T) {
	tool := requireFFmpeg(t)
	dir := t.TempDir()
	ctx := context.Background()
	in := filepath.Join(dir, "padded.wav")
	cmd := exec.Command(tool.FFmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-af", "adelay=300,apad=pad_dur=0.3", "-ar", "16000", "-ac", "1", in)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("making padded audio: %v: %s", err, msg)
	}
	out := filepath.Join(dir, "trimmed.wav")
	if err := tool.ApplyAudio(ctx, in, out, AudioFilters{TrimSilence: true}, nil); err != nil {
		t.Fatal(err)
	}
	info, err := tool.Probe(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	if d := info.Duration; d < 800*time.Millisecond || d > 1400*time.Millisecond {
		t.Errorf("trimmed duration = %v, want about 1s", d)
	}
}

func TestAudioFiltersEmpty(t *testing.T) {
	if !(AudioFilters{}).Empty() {
		t.Error("zero chain is not empty")
	}
	if (AudioFilters{Denoise: true}).Empty() {
		t.Error("denoise chain is empty")
	}
	if got := (AudioFilters{HighPassHz: 80, VolumeDB: -3}).filter(); got != "highpass=f=80,volume=-3.00dB" {
		t.Errorf("filter = %q", got)
	}
}
