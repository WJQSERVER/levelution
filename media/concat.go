package media

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ClipSpec is one piece of a concatenation: a file, trimmed to [In, Out).
// Out 0 means to the end.
type ClipSpec struct {
	Path string
	In   time.Duration
	Out  time.Duration
}

// WatermarkSpec overlays an image on every rendered frame, as an MLT
// watermark filter does: it is burned in while the clips are encoded.
type WatermarkSpec struct {
	ImagePath string
	Position  string  // top-left, top-right, bottom-left, bottom-right (default) or center
	Margin    int     // DIPs from the edges
	Opacity   float64 // 0 or 1 is opaque
}

// overlayPosition is the overlay filter's x:y expression.
func overlayPosition(pos string, margin int) string {
	if margin < 0 {
		margin = 0
	}
	switch pos {
	case "top-left":
		return fmt.Sprintf("%d:%d", margin, margin)
	case "top-right":
		return fmt.Sprintf("W-w-%d:%d", margin, margin)
	case "bottom-left":
		return fmt.Sprintf("%d:H-h-%d", margin, margin)
	case "center":
		return "(W-w)/2:(H-h)/2"
	default:
		return fmt.Sprintf("W-w-%d:H-h-%d", margin, margin)
	}
}

// DecodeOptions configures the video decoder independently of the encoder,
// so one can be on the GPU while the other is on the CPU.
type DecodeOptions struct {
	HWAccel string // "" = software; "cuda", "qsv", "vaapi", "d3d11va", "vulkan", ...
	Decoder string // optional explicit decoder, e.g. "h264_qsv"
}

// args are the options passed before the input.
func (o DecodeOptions) args() []string {
	var args []string
	if o.HWAccel != "" {
		args = append(args, "-hwaccel", o.HWAccel)
	}
	if o.Decoder != "" {
		args = append(args, "-c:v", o.Decoder)
	}
	return args
}

// EncodeOptions configures the encoders. Zero values pick the defaults:
// H.264, CRF 20, the veryfast preset, AAC 192k at 48 kHz stereo, the first
// clip's size and 30 fps.
type EncodeOptions struct {
	VideoCodec    string // "h264" or "h265"
	CRF           int
	Preset        string
	Width, Height int
	FPS           int
	AudioCodec    string // "aac", "libmp3lame", ...
	AudioBitrate  string // e.g. "192k"
	AudioRate     int
	AudioChannels int
}

func (o EncodeOptions) videoCodec() string {
	if o.VideoCodec == "h265" {
		return "libx265"
	}
	return "libx264"
}

func (o EncodeOptions) crf() int {
	if o.CRF > 0 {
		return o.CRF
	}
	return 20
}

func (o EncodeOptions) preset() string {
	if o.Preset != "" {
		return o.Preset
	}
	return "veryfast"
}

func (o EncodeOptions) audioCodec() string {
	if o.AudioCodec != "" {
		return o.AudioCodec
	}
	return "aac"
}

func (o EncodeOptions) audioBitrate() string {
	if o.AudioBitrate != "" {
		return o.AudioBitrate
	}
	return "192k"
}

func (o EncodeOptions) audioRate() int {
	if o.AudioRate > 0 {
		return o.AudioRate
	}
	return 48000
}

func (o EncodeOptions) audioChannels() int {
	if o.AudioChannels > 0 {
		return o.AudioChannels
	}
	return 2
}

// ConcatOptions configures a concatenation.
type ConcatOptions struct {
	Decode    DecodeOptions
	Encode    EncodeOptions
	Watermark *WatermarkSpec
	Video     *VideoFilters // applied to each clip before scaling
	Progress  ProgressFunc
}

// Concat joins clips into one MP4: each is trimmed, scaled and letterboxed to
// a common size, given silent audio or a black picture when it lacks one, and
// then the parts are joined without re-encoding again.
func (t Tool) Concat(ctx context.Context, clips []ClipSpec, out string, opts ConcatOptions) error {
	if !t.Available() {
		return fmt.Errorf("ffmpeg not found")
	}
	if len(clips) == 0 {
		return fmt.Errorf("no clips")
	}
	enc := opts.Encode
	fps := enc.FPS
	if fps <= 0 {
		fps = 30
	}
	width, height := enc.Width, enc.Height
	if width <= 0 || height <= 0 {
		width, height = 1280, 720
		if t.ProbeAvailable() {
			if info, err := t.Probe(ctx, clips[0].Path); err == nil && info.HasVideo && info.Width > 0 {
				width, height = info.Width, info.Height
			}
		}
	}
	// H.264 needs even dimensions.
	width &^= 1
	height &^= 1

	type part struct {
		spec ClipSpec
		info Info
		dur  time.Duration
	}
	parts := make([]part, len(clips))
	var total time.Duration
	for i, c := range clips {
		var info Info
		if t.ProbeAvailable() {
			info, _ = t.Probe(ctx, c.Path)
		}
		dur := c.Out - c.In
		if dur <= 0 && info.Duration > 0 {
			dur = info.Duration - c.In
		}
		if dur > 0 {
			total += dur
		}
		parts[i] = part{spec: c, info: info, dur: dur}
	}

	dir, err := scratchDir()
	if err != nil {
		return err
	}
	defer removeDir(dir)

	var done time.Duration
	for i, p := range parts {
		if err := ctx.Err(); err != nil {
			return err
		}
		out := filepath.Join(dir, fmt.Sprintf("part%03d.mp4", i))
		base := done
		err := t.normalizePart(ctx, p.spec, p.info, p.dur, out, width, height, fps, opts.Decode, enc, opts.Watermark, opts.Video,
			func(d, tot time.Duration) {
				report(opts.Progress, base+d, total)
			})
		if err != nil {
			return fmt.Errorf("clip %d: %w", i+1, err)
		}
		done += p.dur
		report(opts.Progress, done, total)
	}

	var list strings.Builder
	for i := range parts {
		fmt.Fprintf(&list, "file 'part%03d.mp4'\n", i)
	}
	if err := os.WriteFile(filepath.Join(dir, "list.txt"), []byte(list.String()), 0o644); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, t.FFmpeg, "-hide_banner", "-nostdin", "-y",
		"-f", "concat", "-safe", "0", "-i", "list.txt",
		"-c", "copy", "-movflags", "+faststart", out)
	cmd.Dir = dir
	if msg, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("joining clips: %w: %s", err, tail(string(msg), 600))
	}
	report(opts.Progress, total, total)
	return nil
}

// normalizePart re-encodes one clip to the common format of the concat, with
// the watermark burned in when one is set.
func (t Tool) normalizePart(ctx context.Context, c ClipSpec, info Info, dur time.Duration,
	out string, width, height, fps int, dec DecodeOptions, enc EncodeOptions, wm *WatermarkSpec, video *VideoFilters,
	progress ProgressFunc) error {
	args := []string{"-hide_banner", "-nostdin", "-y"}
	if c.In > 0 {
		args = append(args, "-ss", formatSeconds(c.In))
	}
	args = append(args, dec.args()...)
	args = append(args, "-i", c.Path)

	// A clip without a picture gets a black one, and one without sound gets
	// silence, so every part has both streams.
	nextInput := 1
	videoIdx, audioIdx := 0, 0
	if !info.HasVideo {
		args = append(args, "-f", "lavfi", "-i",
			fmt.Sprintf("color=c=black:s=%dx%d:r=%d", width, height, fps))
		videoIdx = nextInput
		nextInput++
	}
	if !info.HasAudio {
		args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo")
		audioIdx = nextInput
		nextInput++
	}
	wmIdx := -1
	if wm != nil && wm.ImagePath != "" {
		// -loop 1 repeats the still image over the whole clip.
		args = append(args, "-loop", "1", "-i", wm.ImagePath)
		wmIdx = nextInput
		nextInput++
	}
	if dur > 0 {
		args = append(args, "-t", formatSeconds(dur))
	}

	// The effect chain runs first: geometry filters such as crop must see
	// the clip's own size, before the common scaling below.
	scale := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=%d,format=yuv420p",
		width, height, width, height, fps)
	if video != nil {
		if fx := video.Filter(dur); fx != "" {
			scale = fx + "," + scale
		}
	}
	if wmIdx >= 0 {
		opacity := wm.Opacity
		if opacity <= 0 {
			opacity = 1
		}
		var fc strings.Builder
		fmt.Fprintf(&fc, "[%d:v]%s[base];", videoIdx, scale)
		fmt.Fprintf(&fc, "[%d:v]format=rgba,colorchannelmixer=aa=%.3f[wm];", wmIdx, opacity)
		fmt.Fprintf(&fc, "[base][wm]overlay=%s[vout]", overlayPosition(wm.Position, wm.Margin))
		args = append(args, "-filter_complex", fc.String(), "-map", "[vout]")
	} else {
		if info.HasVideo {
			args = append(args, "-vf", scale)
		} else {
			args = append(args, "-pix_fmt", "yuv420p")
		}
		args = append(args, "-map", fmt.Sprintf("%d:v", videoIdx))
	}
	args = append(args, "-map", fmt.Sprintf("%d:a", audioIdx))
	if dur <= 0 {
		// An infinite synthetic stream needs a bound when the length is
		// unknown.
		args = append(args, "-shortest")
	}
	args = append(args,
		"-c:v", enc.videoCodec(), "-crf", strconv.Itoa(enc.crf()), "-preset", enc.preset(),
		"-c:a", enc.audioCodec(), "-b:a", enc.audioBitrate(),
		"-ar", strconv.Itoa(enc.audioRate()), "-ac", strconv.Itoa(enc.audioChannels()),
		"-progress", "pipe:1", "-nostats", out)
	return runProgress(ctx, exec.CommandContext(ctx, t.FFmpeg, args...), dur, progress)
}
