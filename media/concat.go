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
	Subtitles []Subtitle    // burned in at their timeline times
	Progress  ProgressFunc
}

// Subtitle is one cue burned into the output, timed on the timeline.
type Subtitle struct {
	Start, End time.Duration
	Text       string
}

// SourceSpec is one stream of a part: a file and a trimmed range.
type SourceSpec struct {
	Path string
	In   time.Duration
	Out  time.Duration // 0 = to the end
}

// Part is one piece of the output: a video source, an audio source or both.
// A nil side is black or silence.
type Part struct {
	Video *SourceSpec
	Audio *SourceSpec
	// Duration is the part's length when neither side gives one (a gap).
	Duration time.Duration
}

// sourceDur is a source's trimmed length, given its probed info.
func sourceDur(src *SourceSpec, info Info) time.Duration {
	if src == nil {
		return 0
	}
	d := src.Out - src.In
	if d <= 0 && info.Duration > 0 {
		d = info.Duration - src.In
	}
	if d < 0 {
		return 0
	}
	return d
}

// Concat joins clips that carry both streams.
func (t Tool) Concat(ctx context.Context, clips []ClipSpec, out string, opts ConcatOptions) error {
	parts := make([]Part, len(clips))
	for i, c := range clips {
		src := SourceSpec{Path: c.Path, In: c.In, Out: c.Out}
		parts[i] = Part{Video: &src, Audio: &src}
	}
	return t.ConcatParts(ctx, parts, out, opts)
}

// ConcatParts joins parts into one MP4: each is trimmed, scaled and
// letterboxed to a common size, given silent audio or a black picture when it
// lacks one, and then the encoded parts are joined without re-encoding again.
func (t Tool) ConcatParts(ctx context.Context, parts []Part, out string, opts ConcatOptions) error {
	if !t.Available() {
		return fmt.Errorf("ffmpeg not found")
	}
	if len(parts) == 0 {
		return fmt.Errorf("no clips")
	}
	fps := opts.Encode.FPS
	if fps <= 0 {
		fps = 30
	}
	width, height := opts.Encode.Width, opts.Encode.Height
	if width <= 0 || height <= 0 {
		width, height = 1280, 720
		if t.ProbeAvailable() {
			for _, p := range parts {
				if p.Video == nil {
					continue
				}
				if info, err := t.Probe(ctx, p.Video.Path); err == nil && info.HasVideo && info.Width > 0 {
					width, height = info.Width, info.Height
					break
				}
			}
		}
	}
	// H.264 needs even dimensions.
	width &^= 1
	height &^= 1

	infos := map[string]Info{}
	probed := map[string]bool{}
	probe := func(path string) (Info, bool) {
		if info, ok := infos[path]; ok {
			return info, probed[path]
		}
		var info Info
		ok := false
		if t.ProbeAvailable() {
			var err error
			info, err = t.Probe(ctx, path)
			ok = err == nil
		}
		infos[path] = info
		probed[path] = ok
		return info, ok
	}

	durs := make([]time.Duration, len(parts))
	var total time.Duration
	for i := range parts {
		p := &parts[i]
		var vi, ai Info
		var vok, aok bool
		if p.Video != nil {
			vi, vok = probe(p.Video.Path)
		}
		if p.Audio != nil {
			ai, aok = probe(p.Audio.Path)
		}
		// A source that was asked for but has no such stream is replaced
		// by the synthetic one.
		if p.Video != nil && vok && !vi.HasVideo {
			p.Video = nil
		}
		if p.Audio != nil && aok && !ai.HasAudio {
			p.Audio = nil
		}
		vd, ad := sourceDur(p.Video, vi), sourceDur(p.Audio, ai)
		if ad > vd {
			durs[i] = ad
		} else {
			durs[i] = vd
		}
		if durs[i] <= 0 {
			durs[i] = p.Duration
		}
		total += durs[i]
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
		partOut := filepath.Join(dir, fmt.Sprintf("part%03d.mp4", i))
		base := done
		subFile := ""
		if len(opts.Subtitles) > 0 {
			if srt := partSubtitles(opts.Subtitles, base, durs[i]); srt != "" {
				subFile = fmt.Sprintf("subs%03d.srt", i)
				if err := os.WriteFile(filepath.Join(dir, subFile), []byte(srt), 0o644); err != nil {
					return err
				}
			}
		}
		err := t.normalizePart(ctx, p, durs[i], partOut, width, height, fps, opts.Decode, opts.Encode,
			opts.Watermark, opts.Video, subFile, func(d, tot time.Duration) {
				report(opts.Progress, base+d, total)
			})
		if err != nil {
			return fmt.Errorf("clip %d: %w", i+1, err)
		}
		done += durs[i]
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

// subClock formats a duration as SRT's HH:MM:SS,mmm.
func subClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, (ms%3600000)/60000, (ms%60000)/1000, ms%1000)
}

// partSubtitles is the SRT of the cues inside [from, from+dur), shifted to
// the part's own time.
func partSubtitles(subs []Subtitle, from, dur time.Duration) string {
	if dur <= 0 {
		return ""
	}
	to := from + dur
	var b strings.Builder
	n := 0
	for _, c := range subs {
		start, end := c.Start, c.End
		if end <= from || start >= to {
			continue
		}
		if start < from {
			start = from
		}
		if end > to {
			end = to
		}
		if end <= start || strings.TrimSpace(c.Text) == "" {
			continue
		}
		n++
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", n, subClock(start-from), subClock(end-from), c.Text)
	}
	return b.String()
}

// normalizePart re-encodes one part to the common format of the concat, with
// the watermark burned in when one is set and the part's subtitles file, if
// any, drawn over it. The video and audio may come from different files.
func (t Tool) normalizePart(ctx context.Context, part Part, dur time.Duration,
	out string, width, height, fps int, dec DecodeOptions, enc EncodeOptions, wm *WatermarkSpec, video *VideoFilters,
	sub string, progress ProgressFunc) error {
	args := []string{"-hide_banner", "-nostdin", "-y"}

	nextInput := 0
	videoIdx, audioIdx := -1, -1
	if part.Video != nil {
		if part.Video.In > 0 {
			args = append(args, "-ss", formatSeconds(part.Video.In))
		}
		args = append(args, dec.args()...)
		args = append(args, "-i", part.Video.Path)
		videoIdx = nextInput
		nextInput++
	}
	if part.Audio != nil {
		if part.Audio.In > 0 {
			args = append(args, "-ss", formatSeconds(part.Audio.In))
		}
		args = append(args, dec.args()...)
		args = append(args, "-i", part.Audio.Path)
		audioIdx = nextInput
		nextInput++
	}
	// A part without a picture gets a black one, and one without sound gets
	// silence, so every part has both streams.
	if videoIdx < 0 {
		args = append(args, "-f", "lavfi", "-i",
			fmt.Sprintf("color=c=black:s=%dx%d:r=%d", width, height, fps))
		videoIdx = nextInput
		nextInput++
	}
	if audioIdx < 0 {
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

	scale := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=%d,format=yuv420p",
		width, height, width, height, fps)
	vf := ""
	if video != nil {
		vf = video.Filter(dur)
	}
	if vf != "" {
		vf += ","
	}
	vf += scale
	if sub != "" {
		// The file is in the scratch directory, the command's working
		// directory, so a plain name needs no filter escaping.
		vf += ",subtitles=" + sub
	}
	if wmIdx >= 0 {
		opacity := wm.Opacity
		if opacity <= 0 {
			opacity = 1
		}
		var fc strings.Builder
		fmt.Fprintf(&fc, "[%d:v]%s[base];", videoIdx, vf)
		fmt.Fprintf(&fc, "[%d:v]format=rgba,colorchannelmixer=aa=%.3f[wm];", wmIdx, opacity)
		fmt.Fprintf(&fc, "[base][wm]overlay=%s[vout]", overlayPosition(wm.Position, wm.Margin))
		args = append(args, "-filter_complex", fc.String(), "-map", "[vout]")
	} else {
		args = append(args, "-vf", vf)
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
	cmd := exec.CommandContext(ctx, t.FFmpeg, args...)
	// The subtitle file is named relative to the output's directory, so
	// no filter escaping of paths is needed.
	cmd.Dir = filepath.Dir(out)
	return runProgress(ctx, cmd, dur, progress)
}
