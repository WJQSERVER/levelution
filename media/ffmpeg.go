// Package media drives the user's ffmpeg/ffprobe: extracting audio from
// video, probing media, and burning subtitles into a video.
package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Tool holds the ffmpeg and ffprobe executables in use.
type Tool struct {
	FFmpeg  string
	FFprobe string
}

// Find resolves the tools: an explicit path that exists wins, otherwise the
// PATH.
func Find(ffmpegPath, ffprobePath string) Tool {
	var t Tool
	if ffmpegPath != "" {
		if _, err := os.Stat(ffmpegPath); err == nil {
			t.FFmpeg = ffmpegPath
		}
	}
	if t.FFmpeg == "" {
		t.FFmpeg = lookPath("ffmpeg")
	}
	if ffprobePath != "" {
		if _, err := os.Stat(ffprobePath); err == nil {
			t.FFprobe = ffprobePath
		}
	}
	if t.FFprobe == "" {
		t.FFprobe = lookPath("ffprobe")
	}
	return t
}

// lookPath finds a command like exec.LookPath, but also tolerates a malformed
// PATH: on Windows an unbalanced quote makes filepath.SplitList merge every
// later directory into one entry, hiding working directories such as the
// WinGet links.
func lookPath(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{""}
		for _, e := range strings.Split(os.Getenv("PATHEXT"), ";") {
			if e != "" {
				exts = append(exts, e)
			}
		}
		if len(exts) == 1 {
			exts = append(exts, ".COM", ".EXE", ".BAT", ".CMD")
		}
	}
	for _, dir := range splitPathList(os.Getenv("PATH"), os.PathListSeparator) {
		for _, ext := range exts {
			p := filepath.Join(dir, name+ext)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	return ""
}

// splitPathList splits a PATH the way the OS reads it - on every separator,
// with surrounding quotes and spaces trimmed - rather than quote-aware as
// filepath.SplitList is on Windows.
func splitPathList(pathList string, sep rune) []string {
	var out []string
	for _, e := range strings.Split(pathList, string(sep)) {
		e = strings.Trim(strings.TrimSpace(e), `"`)
		if e != "" {
			out = append(out, e)
		}
	}
	return out
}

// Available reports whether ffmpeg was found.
func (t Tool) Available() bool { return t.FFmpeg != "" }

// ProbeAvailable reports whether ffprobe was found.
func (t Tool) ProbeAvailable() bool { return t.FFprobe != "" }

// Version returns ffmpeg's first version line.
func (t Tool) Version(ctx context.Context) (string, error) {
	if !t.Available() {
		return "", fmt.Errorf("ffmpeg not found")
	}
	out, err := exec.CommandContext(ctx, t.FFmpeg, "-version").Output()
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(line), nil
}

// Info describes a media file.
type Info struct {
	Duration time.Duration
	Width    int
	Height   int
	HasAudio bool
	HasVideo bool
}

// Probe reads a file's streams and duration with ffprobe.
func (t Tool) Probe(ctx context.Context, path string) (Info, error) {
	if !t.ProbeAvailable() {
		return Info{}, fmt.Errorf("ffprobe not found")
	}
	cmd := exec.CommandContext(ctx, t.FFprobe,
		"-v", "error",
		"-show_entries", "format=duration:stream=codec_type,width,height",
		"-of", "json", path)
	out, err := cmd.Output()
	if err != nil {
		return Info{}, fmt.Errorf("ffprobe %s: %w", filepath.Base(path), err)
	}
	var raw struct {
		Streams []struct {
			CodecType string `json:"codec_type"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return Info{}, err
	}
	var info Info
	if secs, err := strconv.ParseFloat(raw.Format.Duration, 64); err == nil {
		info.Duration = time.Duration(secs * float64(time.Second))
	}
	for _, s := range raw.Streams {
		switch s.CodecType {
		case "audio":
			info.HasAudio = true
		case "video":
			info.HasVideo = true
			info.Width, info.Height = s.Width, s.Height
		}
	}
	return info, nil
}

// ProgressFunc reports how much of a job is done.
type ProgressFunc func(done, total time.Duration)

// ExtractOptions selects the part to extract.
type ExtractOptions struct {
	Start    time.Duration
	End      time.Duration // 0 = to the end
	Progress ProgressFunc
}

// ExtractAudio writes the file's audio as mono 16 kHz PCM WAV, from Start to
// End.
func (t Tool) ExtractAudio(ctx context.Context, in, out string, opts ExtractOptions) error {
	if !t.Available() {
		return fmt.Errorf("ffmpeg not found")
	}
	args := []string{"-hide_banner", "-nostdin", "-y"}
	if opts.Start > 0 {
		args = append(args, "-ss", formatSeconds(opts.Start))
	}
	args = append(args, "-i", in)
	if opts.End > opts.Start {
		args = append(args, "-t", formatSeconds(opts.End-opts.Start))
	}
	args = append(args,
		"-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le",
		"-progress", "pipe:1", "-nostats", out)
	total := opts.End - opts.Start
	if total <= 0 {
		total = 0
	}
	return runProgress(ctx, exec.CommandContext(ctx, t.FFmpeg, args...), total, opts.Progress)
}

// BurnOptions configures subtitle burn-in.
type BurnOptions struct {
	Decode   DecodeOptions
	CRF      int           // 0 uses 20
	Preset   string        // "" uses "medium"
	Duration time.Duration // the video's length, for progress (0 = unknown)
	Progress ProgressFunc
}

// BurnSubtitles renders subtitleFile into videoFrame by frame, re-encoding
// the video and writing out. The subtitle path is handed to ffmpeg relative
// to a temporary directory, so no filter escaping is needed.
func (t Tool) BurnSubtitles(ctx context.Context, video, subtitle, out string, opts BurnOptions) error {
	if !t.Available() {
		return fmt.Errorf("ffmpeg not found")
	}
	crf := opts.CRF
	if crf <= 0 {
		crf = 20
	}
	preset := opts.Preset
	if preset == "" {
		preset = "medium"
	}
	// ffmpeg's subtitles filter is picky about paths; copy both inputs into
	// a scratch directory and refer to them by plain names.
	dir, err := scratchDir()
	if err != nil {
		return err
	}
	defer removeDir(dir)
	vid := filepath.Join(dir, "input"+filepath.Ext(video))
	sub := filepath.Join(dir, "subs"+filepath.Ext(subtitle))
	if err := copyFile(video, vid); err != nil {
		return err
	}
	if err := copyFile(subtitle, sub); err != nil {
		return err
	}
	args := []string{"-hide_banner", "-nostdin", "-y"}
	args = append(args, opts.Decode.args()...)
	args = append(args,
		"-i", filepath.Base(vid),
		"-vf", "subtitles="+filepath.Base(sub),
		"-c:v", "libx264", "-crf", strconv.Itoa(crf), "-preset", preset,
	)
	if strings.EqualFold(filepath.Ext(out), ".mp4") {
		args = append(args, "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart")
	} else {
		args = append(args, "-c:a", "copy")
	}
	args = append(args, "-progress", "pipe:1", "-nostats", out)

	cmd := exec.CommandContext(ctx, t.FFmpeg, args...)
	cmd.Dir = dir
	return runProgress(ctx, cmd, opts.Duration, opts.Progress)
}

// runProgress runs cmd and turns ffmpeg's -progress output into calls of fn.
func runProgress(ctx context.Context, cmd *exec.Cmd, total time.Duration, fn ProgressFunc) error {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := scanner.Text()
		v, ok := strings.CutPrefix(line, "out_time_us=")
		if !ok {
			continue
		}
		us, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			continue
		}
		report(fn, time.Duration(us)*time.Microsecond, total)
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg: %w: %s", err, tail(stderr.String(), 800))
	}
	if total > 0 {
		report(fn, total, total)
	}
	return nil
}

func report(fn ProgressFunc, done, total time.Duration) {
	if fn == nil {
		return
	}
	if total > 0 && done > total {
		done = total
	}
	fn(done, total)
}

// formatSeconds writes a duration as decimal seconds for ffmpeg.
func formatSeconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
}

// tail keeps the end of a long log.
func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

func scratchDir() (string, error) { return os.MkdirTemp("", "levelution-media-*") }

func removeDir(dir string) { os.RemoveAll(dir) }

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
