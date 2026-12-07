package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"levelution/audio"
	"levelution/locales"
	"levelution/media"
)

// videoExts are container extensions handed to ffmpeg.
var videoExts = []string{"mp4", "m4v", "mkv", "webm", "mov", "avi", "wmv", "flv", "ts"}

func isVideoFile(path string) bool {
	if audio.SupportedExt(path) {
		return false
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	for _, e := range videoExts {
		if e == ext {
			return true
		}
	}
	return false
}

func (a *App) mediaTool() media.Tool {
	return media.Find(a.ffmpegPath.Peek(), a.ffprobePath.Peek())
}

// refreshMediaTools updates the ffmpeg status line.
func (a *App) refreshMediaTools() {
	tool := a.mediaTool()
	if !tool.Available() {
		a.mediaToolsStatus.Set(locales.MediaToolsMissing())
		return
	}
	a.mediaToolsStatus.Set(locales.MediaToolsOK(tool.FFmpeg))
}

// pickMediaTool asks for an ffmpeg/ffprobe executable and stores its path.
func (a *App) pickMediaTool(target *ui.Signal[string], title string) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:   title,
			Filters: []mygo.FileFilter{{Name: "Executable", Extensions: []string{"exe", "*"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		target.Set(paths[0])
		a.refreshMediaTools()
	}()
}

// checkMediaTools runs the tools and writes a detailed report of how each
// one resolved.
func (a *App) checkMediaTools() {
	ffmpeg, ffprobe := a.ffmpegPath.Peek(), a.ffprobePath.Peek()
	a.mediaToolsStatus.Set(locales.CheckingMediaTools())
	go func() {
		tool := media.Find(ffmpeg, ffprobe)
		report := diagnoseMediaTools(ffmpeg, ffprobe)
		if tool.Available() {
			if v, err := tool.Version(context.Background()); err == nil {
				report += "\n版本: " + v
			} else {
				report += "\n版本: 执行失败: " + err.Error()
			}
			a.mediaToolsStatus.Set(locales.MediaToolsOK(tool.FFmpeg))
		} else {
			a.mediaToolsStatus.Set(locales.MediaToolsMissing())
		}
		a.mediaReport.Set(report)
	}()
}

// diagnoseMediaTools explains how ffmpeg and ffprobe resolve: the configured
// value, what it means, what the PATH holds, and every matching file.
func diagnoseMediaTools(ffmpegSetting, ffprobeSetting string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "系统: %s/%s, %s\n", runtime.GOOS, runtime.GOARCH, runtime.Version())
	b.WriteString(diagnoseTool("ffmpeg", ffmpegSetting))
	b.WriteString(diagnoseTool("ffprobe", ffprobeSetting))
	if unbalancedQuotes(runtime.GOOS, os.Getenv("PATH")) {
		b.WriteString("\nPATH 中有奇数个双引号：未闭合的引号会让它之后的所有目录被当成一项。\n")
	}
	if bad := pathAnomalies(); len(bad) > 0 {
		b.WriteString("\nPATH 异常项（含多余的冒号，整项都会被系统忽略）:\n")
		for _, e := range bad {
			fmt.Fprintf(&b, "  %q\n", e)
		}
	}
	return b.String()
}

// pathAnomalies lists Windows PATH entries with a colon beyond the drive
// letter, which a program that joins paths with ':' leaves behind: the whole
// entry then names no directory.
// unbalancedQuotes reports a Windows PATH with an unmatched double quote,
// which makes Go's filepath.SplitList merge every later entry into one.
func unbalancedQuotes(goos, pathList string) bool {
	return goos == "windows" && strings.Count(pathList, `"`)%2 == 1
}

func pathAnomalies() []string {
	return pathAnomaliesFor(runtime.GOOS, os.Getenv("PATH"))
}

func pathAnomaliesFor(goos, pathList string) []string {
	if goos != "windows" {
		return nil
	}
	var bad []string
	for _, e := range strings.Split(pathList, ";") {
		rest := e
		if len(rest) >= 2 && rest[1] == ':' {
			rest = rest[2:]
		}
		if strings.Contains(rest, ":") {
			bad = append(bad, e)
		}
	}
	return bad
}

func diagnoseTool(name, setting string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s\n", name)
	fmt.Fprintf(&b, "  设置值: %q\n", setting)
	switch {
	case setting == "":
		b.WriteString("  来源: 未设置，按命令名在 PATH 中查找\n")
	case strings.ContainsAny(setting, `/\\`):
		if fi, err := os.Stat(setting); err != nil {
			fmt.Fprintf(&b, "  显式路径: 不存在 (%v)\n", err)
		} else if fi.IsDir() {
			b.WriteString("  显式路径: 是一个目录，不是可执行文件\n")
		} else {
			fmt.Fprintf(&b, "  显式路径: 存在，%d 字节\n", fi.Size())
		}
	default:
		b.WriteString("  设置值不是路径，按命令名处理\n")
	}
	if p, err := exec.LookPath(name); err == nil {
		fmt.Fprintf(&b, "  PATH 解析: %s\n", p)
	} else {
		fmt.Fprintf(&b, "  PATH 解析: 未找到 (%v)\n", err)
	}
	dirs := filepath.SplitList(os.Getenv("PATH"))
	var found, missing, unreadable []string
	for _, d := range dirs {
		if d == "" {
			continue
		}
		entries, err := os.ReadDir(d)
		if err != nil {
			if os.IsNotExist(err) {
				missing = append(missing, d)
			} else {
				unreadable = append(unreadable, fmt.Sprintf("%s (%v)", d, err))
			}
			continue
		}
		for _, e := range entries {
			base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			if strings.EqualFold(base, name) {
				found = append(found, filepath.Join(d, e.Name()))
			}
		}
	}
	fmt.Fprintf(&b, "  PATH 共 %d 个目录（%d 个不存在，%d 个无法读取），其中含有 %s* 的文件 %d 个:\n",
		len(dirs), len(missing), len(unreadable), name, len(found))
	for _, f := range found {
		if fi, err := os.Stat(f); err != nil {
			fmt.Fprintf(&b, "    %s（无法解析：%v）\n", f, err)
		} else {
			fmt.Fprintf(&b, "    %s（%d 字节）\n", f, fi.Size())
		}
	}
	for _, u := range unreadable {
		fmt.Fprintf(&b, "    无法读取的目录: %s\n", u)
	}
	return b.String()
}

// clipOffsetCS is where the transcribed clip starts in the source video.
func (a *App) clipOffsetCS() int64 {
	return int64(math.Round(a.clipStart.Peek() * 100))
}

// loadVideo extracts the chosen part of a video's audio and loads it.
func (a *App) loadVideo(src string) {
	tool := a.mediaTool()
	if !tool.Available() {
		a.status.Set(locales.ErrorPrefix(locales.MediaToolsMissing()))
		return
	}
	a.videoPath.Set(src)
	a.status.Set(locales.ExtractingAudio())
	a.videoRunning.Set(true)
	a.videoProgress.Set(0)
	start := time.Duration(a.clipStart.Peek() * float64(time.Second))
	end := time.Duration(a.clipEnd.Peek() * float64(time.Second))
	go func() {
		defer a.videoRunning.Set(false)
		if info, err := tool.Probe(context.Background(), src); err == nil {
			a.mediaDuration.Set(info.Duration.Seconds())
		}
		tmp, err := os.CreateTemp("", "levelution-*.wav")
		if err != nil {
			a.status.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		tmp.Close()
		defer os.Remove(tmp.Name())
		err = tool.ExtractAudio(context.Background(), src, tmp.Name(), media.ExtractOptions{
			Start: start,
			End:   end,
			Progress: func(done, total time.Duration) {
				if total > 0 {
					a.videoProgress.Set(float64(done) / float64(total))
				}
			},
		})
		if err != nil {
			a.status.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		a.videoProgress.Set(1)
		a.loadDecodedMedia(tmp.Name(), src)
	}()
}

// loadDecodedMedia decodes a PCM/audio file into the session input, showing
// display as its name.
func (a *App) loadDecodedMedia(path, display string) {
	clip, err := audio.DecodeFile(path)
	if err != nil {
		a.status.Set(locales.ErrorPrefix(err.Error()))
		return
	}
	samples := a.maybeDenoise(audio.Resample(clip.Mono(), clip.SourceRate, audio.TargetRate))
	samples = a.applyAudioFilters(samples)
	if len(samples) == 0 {
		a.status.Set(locales.ErrorPrefix("empty audio"))
		return
	}
	a.setPCM(samples)
	a.mediaInfo.Set(fmt.Sprintf("%s · %.1f s", filepath.Base(display),
		float64(len(samples))/audio.TargetRate))
	a.resetResults()
}

// maybeDenoise filters the samples with RNNoise when the setting is on and the
// library offers it.
func (a *App) maybeDenoise(samples []float32) []float32 {
	if !a.denoise.Peek() || a.engine == nil {
		return samples
	}
	if filtered, err := a.engine.Enhance(samples); err == nil {
		return filtered
	}
	return samples
}

// resetResults clears the transcript after new media is loaded.
func (a *App) resetResults() {
	a.segments.Set(nil)
	a.aligned.Set(nil)
	a.transcript.Set("")
	a.progress.Set(0)
	a.status.Set(locales.StatusReady())
}

// burnSubtitles renders the current transcript into the selected video.
func (a *App) burnSubtitles() {
	if a.videoRunning.Peek() {
		return
	}
	src := a.videoPath.Peek()
	if src == "" {
		a.status.Set(locales.ErrorPrefix(locales.SelectVideoFirst()))
		return
	}
	segs := a.segments.Peek()
	if len(segs) == 0 {
		a.status.Set(locales.ErrorPrefix(locales.NoResults()))
		return
	}
	tool := a.mediaTool()
	if !tool.Available() {
		a.status.Set(locales.ErrorPrefix(locales.MediaToolsMissing()))
		return
	}
	words := a.aligned.Peek()

	go func() {
		out, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title: locales.BurnSubtitles(),
			Filters: []mygo.FileFilter{
				{Name: "MP4", Extensions: []string{"mp4"}},
				{Name: "MKV", Extensions: []string{"mkv"}},
			},
		})
		if err != nil || out == "" {
			return
		}
		dir, err := os.MkdirTemp("", "levelution-subs-")
		if err != nil {
			a.status.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		defer os.RemoveAll(dir)
		sub := filepath.Join(dir, "subs.srt")
		if err := os.WriteFile(sub, []byte(toSRT(segs, words)), 0o644); err != nil {
			a.status.Set(locales.ErrorPrefix(err.Error()))
			return
		}

		ctx, cancel := context.WithCancel(context.Background())
		a.burnCancelMu.Lock()
		a.burnCancel = cancel
		a.burnCancelMu.Unlock()
		defer func() {
			a.burnCancelMu.Lock()
			a.burnCancel = nil
			a.burnCancelMu.Unlock()
			cancel()
		}()

		a.videoRunning.Set(true)
		defer a.videoRunning.Set(false)
		a.videoProgress.Set(0)
		a.status.Set(locales.BurningSubtitles())

		var duration time.Duration
		if tool.ProbeAvailable() {
			if info, err := tool.Probe(ctx, src); err == nil {
				duration = info.Duration
			}
		}
		err = tool.BurnSubtitles(ctx, src, sub, out, media.BurnOptions{
			Duration: duration,
			Progress: func(done, total time.Duration) {
				if total > 0 {
					a.videoProgress.Set(float64(done) / float64(total))
				}
			},
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				a.videoProgress.Set(0)
				a.status.Set(locales.Canceled())
				return
			}
			a.status.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		a.videoProgress.Set(1)
		a.status.Set(locales.BurnDone(out))
	}()
}

func (a *App) cancelBurn() {
	a.burnCancelMu.Lock()
	cancel := a.burnCancel
	a.burnCancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}
