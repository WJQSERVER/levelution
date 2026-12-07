package media

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// EQ is one equalizer band.
type EQ struct {
	Frequency float64 // Hz
	Width     float64 // octaves
	GainDB    float64
}

// AudioFilters is an audio processing chain; zero values are off. The chain
// runs in a fixed, documented order: silence trim, high pass, denoise, EQ,
// compressor, limiter, loudness normalisation, volume, fades.
type AudioFilters struct {
	TrimSilence bool
	HighPassHz  float64
	Denoise     bool
	EQ          *EQ
	Compressor  bool
	Limiter     bool
	Loudnorm    bool
	VolumeDB    float64
	FadeIn      time.Duration
	FadeOut     time.Duration
}

// Empty reports whether the chain does nothing.
func (f AudioFilters) Empty() bool {
	return !f.TrimSilence && f.HighPassHz <= 0 && !f.Denoise && f.EQ == nil &&
		!f.Compressor && !f.Limiter && !f.Loudnorm && f.VolumeDB == 0 &&
		f.FadeIn <= 0 && f.FadeOut <= 0
}

// filter is the ffmpeg -af chain, without the fade-out (which needs the
// stream's duration).
func (f AudioFilters) filter() string {
	var parts []string
	if f.TrimSilence {
		parts = append(parts, "silenceremove=start_periods=1:start_silence=0.10:start_threshold=-50dB:stop_periods=-1:stop_silence=0.10:stop_threshold=-50dB")
	}
	if f.HighPassHz > 0 {
		parts = append(parts, fmt.Sprintf("highpass=f=%.0f", f.HighPassHz))
	}
	if f.Denoise {
		parts = append(parts, "afftdn=nr=12:nf=-40")
	}
	if f.EQ != nil {
		parts = append(parts, fmt.Sprintf("equalizer=f=%.0f:width_type=o:width=%.1f:g=%.1f",
			f.EQ.Frequency, f.EQ.Width, f.EQ.GainDB))
	}
	if f.Compressor {
		parts = append(parts, "acompressor=threshold=-18dB:ratio=3:attack=20:release=250")
	}
	if f.Limiter {
		parts = append(parts, "alimiter=limit=0.95")
	}
	if f.Loudnorm {
		// loudnorm works at 192 kHz internally; bring the rate back down.
		parts = append(parts, "loudnorm=I=-16:TP=-1.5:LRA=11", "aresample=48000")
	}
	if f.VolumeDB != 0 {
		parts = append(parts, fmt.Sprintf("volume=%.2fdB", f.VolumeDB))
	}
	if f.FadeIn > 0 {
		parts = append(parts, fmt.Sprintf("afade=t=in:st=0:d=%.3f", f.FadeIn.Seconds()))
	}
	return strings.Join(parts, ",")
}

// ApplyAudio runs the filter chain over in, writing out (the codec follows
// the output extension; WAV stays lossless).
func (t Tool) ApplyAudio(ctx context.Context, in, out string, filters AudioFilters, progress ProgressFunc) error {
	if !t.Available() {
		return fmt.Errorf("ffmpeg not found")
	}
	if filters.Empty() {
		return fmt.Errorf("no audio filters")
	}
	chain := filters.filter()
	if filters.FadeOut > 0 {
		var dur time.Duration
		if t.ProbeAvailable() {
			if info, err := t.Probe(ctx, in); err == nil {
				dur = info.Duration
			}
		}
		if dur <= 0 {
			return fmt.Errorf("fade out needs the stream's duration")
		}
		st := dur.Seconds() - filters.FadeOut.Seconds()
		if st < 0 {
			st = 0
		}
		if chain != "" {
			chain += ","
		}
		chain += fmt.Sprintf("afade=t=out:st=%.3f:d=%.3f", st, filters.FadeOut.Seconds())
	}

	args := []string{"-hide_banner", "-nostdin", "-y", "-i", in, "-af", chain}
	if strings.EqualFold(fileExt(out), ".wav") {
		args = append(args, "-c:a", "pcm_s16le")
	}
	args = append(args, "-progress", "pipe:1", "-nostats", out)
	var total time.Duration
	if t.ProbeAvailable() {
		if info, err := t.Probe(ctx, in); err == nil {
			total = info.Duration
		}
	}
	return runProgress(ctx, exec.CommandContext(ctx, t.FFmpeg, args...), total, progress)
}

func fileExt(p string) string {
	if i := strings.LastIndexByte(p, '.'); i >= 0 {
		return p[i:]
	}
	return ""
}
