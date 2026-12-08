package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/audio"
	"levelution/crispasr"
	"levelution/locales"
	"levelution/models"
)

type languageChoice struct{ Code, Label string }

var languageChoices = []languageChoice{
	{"", "自动"},
	{"zh", "中文"},
	{"en", "English"},
	{"ja", "日本語"},
	{"ko", "한국어"},
	{"de", "Deutsch"},
	{"fr", "Français"},
	{"es", "Español"},
	{"ru", "Русский"},
}

func (a *App) languageOptions() []string {
	out := make([]string, len(languageChoices))
	for i, c := range languageChoices {
		out[i] = c.Label
	}
	return out
}

func (a *App) languageCode() string {
	label := a.language.Peek()
	for _, c := range languageChoices {
		if c.Label == label {
			return c.Code
		}
	}
	return label
}

func (a *App) transcribePage() {
	scrollPage(func() {
		ui.Text(locales.TranscribeHeading()).Style(headingStyle)
		if a.libErr != nil {
			ui.Text(locales.LibraryMissing(a.libErr.Error())).Style(s.TextColor(s.Palette.Danger))
		} else {
			ui.Text(locales.LibraryLoaded()).Style(mutedStyle)
		}

		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.AudioFile())
			ui.TextInput(a.mediaPath).Placeholder(locales.NoFileChosen()).Style(s.Grow(1))
			ui.Button(locales.ChooseFile()).OnClick(a.pickMedia)
		})
		ui.Text(a.mediaInfo).Style(mutedStyle)
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.ClipStart())
			ui.NumberInput(a.clipStart, 0, 36000, 1).Style(s.Width(110))
			ui.Text(locales.ClipEnd())
			ui.NumberInput(a.clipEnd, 0, 36000, 1).Style(s.Width(110))
			ui.Textf("时长 %.1f s", a.mediaDuration)
		})

		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.Model())
			ui.Select(a.modelName, a.modelOptions).Style(s.Width(320))
			ui.Button(locales.ChooseFile()).OnClick(a.pickModel)
			ui.Text(locales.Aligner())
			ui.Select(a.alignerName, a.alignerOptions).Style(s.Width(320))
			ui.Button(locales.ChooseFile()).OnClick(a.pickAligner)
		})

		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.Language())
			ui.Select(a.language, a.languageOptions()).Style(s.Width(120))
			ui.Text(locales.Threads())
			ui.Slider(a.threads, 1, 32).Style(s.Width(160))
			ui.Textf("%.0f", a.threads).Style(s.Width(28))
		})

		ui.Row().Style(rowStyle).Children(func() {
			ui.Switch(a.vadOn, locales.Vad())
			ui.Select(a.vadModel, a.vadModelOptions()).Style(s.Width(150)).Disabled(func() bool { return !a.vadOn.Get() })
			ui.Text(locales.VadThreshold())
			ui.Slider(a.vadThreshold, 0.1, 0.9).Style(s.Width(140))
			ui.Textf("%.2f", a.vadThreshold).Style(s.Width(36))
		})

		ui.Collapsible(locales.Advanced(), a.advancedOpen, func() {
			ui.Row().Style(rowStyle).Children(func() {
				ui.Text(locales.Hotwords())
				ui.TextInput(a.hotwords).Placeholder(locales.HotwordsHint()).Style(s.Grow(1))
			})
			ui.Row().Style(rowStyle).Children(func() {
				ui.Switch(a.autoChunk, locales.AutoChunk())
				ui.Text(locales.AlignOffset())
				ui.Slider(a.alignOffset, 0, 60).Style(s.Width(140))
				ui.Textf("%.1f s", a.alignOffset)
			})
			a.audioEffectsSection()
			ui.Row().Style(rowStyle).Children(func() {
				ui.Text(locales.UltraHead())
				ui.TextInput(a.ultraHead).Style(s.Grow(1))
				ui.Button(locales.ChooseFile()).OnClick(a.pickUltraHead)
				ui.Button("下载").OnClick(a.downloadUltraHead).Disabled(a.downloading)
			})
			ui.Row().Style(rowStyle).Children(func() {
				ui.Text(locales.MinSpeech())
				ui.Slider(a.vadMinSpeech, 50, 1000).Style(s.Width(110))
				ui.Textf("%.0f", a.vadMinSpeech)
				ui.Text(locales.MinSilence())
				ui.Slider(a.vadMinSilence, 50, 1000).Style(s.Width(110))
				ui.Textf("%.0f", a.vadMinSilence)
				ui.Text(locales.SpeechPad())
				ui.Slider(a.vadPad, 0, 200).Style(s.Width(110))
				ui.Textf("%.0f", a.vadPad)
			})
		})

		ui.Row().Style(rowStyle).Children(func() {
			ui.PrimaryButton(locales.StartTranscribe()).OnClick(a.startTranscribe).Disabled(a.running)
			ui.Button(locales.Align()).OnClick(a.startAlign).Disabled(a.running)
			ui.Button(locales.Export()).OnClick(a.exportResults)
			ui.ProgressBar(func() float64 { return a.progress.Get() }).Style(s.Grow(1))
		})
		ui.Text(a.status).Style(mutedStyle)
		ui.Row().Style(rowStyle).Children(func() {
			ui.Button(locales.BurnSubtitles()).OnClick(a.burnSubtitles).Disabled(a.videoRunning)
			ui.Show(func() bool { return a.videoRunning.Get() }, func() {
				ui.Button(locales.Cancel()).OnClick(a.cancelBurn)
			})
			ui.ProgressBar(func() float64 { return a.videoProgress.Get() }).Style(s.Grow(1))
		})

		ui.Tabs(a.resultTab, locales.Segments(), locales.Words(), locales.TranscriptText())
		ui.TabPanels(a.resultTab, a.segmentsPane, a.wordsPane, a.transcriptPane)
	})
}

func (a *App) segmentsPane() {
	ui.Show(func() bool { return len(a.segments.Get()) == 0 },
		func() { ui.Text(locales.NoResults()).Style(mutedStyle) },
		func() {
			ui.List(a.segments, func(seg crispasr.Segment) string {
				return fmt.Sprintf("%d:%s", seg.T0, seg.Text)
			}, func(seg crispasr.Segment, _ ui.ListRow) {
				ui.Row().Style(s.Gap(10), s.Padding(4, 8), s.Align(s.Start)).Children(func() {
					ui.Text(formatTime(seg.T0)).Style(monoStyle)
					ui.Text(seg.Text).Style(s.Grow(1))
				})
			}).Style(s.Height(320))
		})
}

func (a *App) wordsPane() {
	ui.Show(func() bool { return len(a.aligned.Get()) == 0 },
		func() { ui.Text(locales.NoResults()).Style(mutedStyle) },
		func() {
			cols := []ui.TableColumn{
				{Title: "词", ID: "word", MinWidth: 120},
				{Title: "开始", ID: "t0", Width: 110},
				{Title: "结束", ID: "t1", Width: 110},
			}
			ui.Table(a.aligned, func(w crispasr.AlignedWord) string {
				return fmt.Sprintf("%d:%s", w.T0, w.Text)
			}, cols, func(w crispasr.AlignedWord, col int) {
				switch col {
				case 0:
					ui.Text(w.Text)
				case 1:
					ui.Text(formatTime(w.T0))
				case 2:
					ui.Text(formatTime(w.T1))
				}
			}).Style(s.Height(320))
		})
}

func (a *App) transcriptPane() {
	ui.TextArea(a.transcript).Style(s.MinHeight(320))
}

// --- actions --------------------------------------------------------------

func (a *App) pickMedia() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: locales.AudioFile(),
			Filters: []mygo.FileFilter{
				{Name: "Audio", Extensions: []string{"wav", "wave", "mp3", "flac", "ogg", "oga"}},
				{Name: "Video", Extensions: videoExts},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.mediaPath.Set(paths[0])
		if isVideoFile(paths[0]) {
			a.loadVideo(paths[0])
		} else {
			a.loadMedia(paths[0])
		}
	}()
}

func (a *App) loadMedia(path string) {
	a.videoPath.Set("")
	a.status.Set(locales.LoadingAudio())
	go func() {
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
		a.mediaInfo.Set(fmt.Sprintf("%s · %d Hz · %d ch · %.1f s",
			filepath.Base(path), clip.SourceRate, clip.Channels, clip.Duration().Seconds()))
		a.resetResults()
	}()
}

func (a *App) pickModel() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:   locales.Model(),
			Filters: []mygo.FileFilter{{Name: "GGUF", Extensions: []string{"gguf"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.ensureModelEntry(paths[0])
		a.modelName.Set(filepath.Base(paths[0]))
	}()
}

func (a *App) pickAligner() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:   locales.Aligner(),
			Filters: []mygo.FileFilter{{Name: "GGUF", Extensions: []string{"gguf"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.ensureModelEntry(paths[0])
		a.alignerName.Set(filepath.Base(paths[0]))
	}()
}

func (a *App) startTranscribe() {
	if a.running.Peek() {
		return
	}
	if a.engine == nil {
		a.status.Set(locales.LibraryMissing(""))
		return
	}
	pcm := a.pcmSnapshot()
	if len(pcm) == 0 {
		a.status.Set(locales.ErrorPrefix("请先选择音频文件"))
		return
	}
	m, ok := a.modelByName(a.modelName.Peek())
	if !ok {
		a.status.Set(locales.ErrorPrefix("请先选择模型"))
		return
	}

	a.running.Set(true)
	a.progress.Set(0)
	a.status.Set(locales.Running())
	a.engine.ResetProgress()

	stopPoll := make(chan struct{})
	go a.pollProgress(stopPoll)

	go func() {
		defer close(stopPoll)
		defer a.running.Set(false)
		start := time.Now()

		opts := crispasr.OpenOptions{
			Backend:        m.Backend,
			Threads:        a.threadsValue(),
			UseGPU:         a.useGPU.Peek(),
			FlashAttention: a.flashAttn.Peek(),
			GPULayers:      int(a.gpuLayers.Peek()),
		}
		if !opts.UseGPU {
			opts.GPULayers = 0
		}
		if err := a.engine.Open(m.Path, opts); err != nil {
			a.status.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		if hw := strings.TrimSpace(a.hotwords.Peek()); hw != "" {
			if err := a.engine.SetHotwords(hw, 1.5); err != nil {
				a.status.Set(locales.ErrorPrefix(err.Error()))
			}
		}
		// Decode tuning is best-effort: an older library keeps its defaults.
		_ = a.engine.SetAutochunk(a.autoChunk.Peek(), 30)
		var res *crispasr.Transcript
		var err error
		if a.vadOn.Peek() {
			vadPath, verr := a.ensureVADModel(a.vadModel.Peek())
			if verr != nil {
				a.status.Set(locales.ErrorPrefix(verr.Error()))
				return
			}
			res, err = a.engine.TranscribeVAD(pcm, audio.TargetRate, vadPath, a.vadOptions(), a.languageCode())
		} else {
			res, err = a.engine.Transcribe(pcm, a.languageCode())
		}
		if err != nil {
			a.status.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		segs := res.Segments
		if off := a.clipOffsetCS(); off != 0 {
			segs = offsetSegments(segs, off)
		}
		a.segments.Set(segs)
		a.transcript.Set(res.Text())
		a.aligned.Set(nil)
		a.resultTab.Set(0)
		a.progress.Set(1)
		a.status.Set(locales.TranscribeDone(fmt.Sprintf("%.1f", time.Since(start).Seconds())))
	}()
}

func (a *App) pollProgress(stop <-chan struct{}) {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if p := a.engine.Progress(); p >= 0 {
				a.progress.Set(float64(p) / 100)
			}
		}
	}
}

// isUltraAligner reports whether a file is the Ultra aligner base, which can
// take a separate local-head GGUF.
func isUltraAligner(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "ultra") && strings.Contains(n, "align")
}

// isUltraHeadFile reports whether a file name is the Ultra local head, a
// sidecar rather than a model.
func isUltraHeadFile(name string) bool {
	return strings.Contains(strings.ToLower(name), "local-head")
}

// ultraHeadURL is where the converted local head is published.
func ultraHeadURL() string {
	return "https://huggingface.co/" + ultraRepo + "/resolve/main/head/ultra-local-head-f32.gguf"
}

// downloadUltraHead fetches the local head next to the models and selects it.
func (a *App) downloadUltraHead() {
	if a.downloading.Peek() {
		return
	}
	url := ultraHeadURL()
	dest := filepath.Join(a.modelDir.Peek(), "ultra-local-head-f32.gguf")
	a.downloading.Set(true)
	a.downloadProgress.Set(0)
	a.downloadStatus.Set(locales.Downloading())
	go func() {
		defer a.downloading.Set(false)
		if _, err := os.Stat(dest); err == nil {
			a.ultraHead.Set(dest)
			a.downloadProgress.Set(1)
			a.downloadStatus.Set(locales.DownloadDone())
			return
		}
		_, err := models.DownloadTo(context.Background(), url, dest, models.DownloadOptions{
			SHA256: a.hfSHA256(url),
			Progress: func(done, total int64) {
				if total > 0 {
					a.downloadProgress.Set(float64(done) / float64(total))
				}
			},
		})
		if err != nil {
			a.downloadStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		a.ultraHead.Set(dest)
		a.downloadProgress.Set(1)
		a.downloadStatus.Set(locales.DownloadDone())
		a.scanModels()
	}()
}

func (a *App) pickUltraHead() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:   locales.UltraHead(),
			Filters: []mygo.FileFilter{{Name: "GGUF", Extensions: []string{"gguf"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.ultraHead.Set(paths[0])
	}()
}

func (a *App) startAlign() {
	if a.running.Peek() {
		return
	}
	if a.engine == nil {
		a.status.Set(locales.LibraryMissing(""))
		return
	}
	pcm := a.pcmSnapshot()
	if len(pcm) == 0 {
		a.status.Set(locales.ErrorPrefix("请先选择音频文件"))
		return
	}
	text := a.transcript.Peek()
	if strings.TrimSpace(text) == "" {
		a.status.Set(locales.ErrorPrefix("没有可对齐的文本"))
		return
	}
	al, ok := a.modelByName(a.alignerName.Peek())
	if !ok {
		a.status.Set(locales.ErrorPrefix("请先选择对齐器"))
		return
	}

	a.running.Set(true)
	a.progress.Set(-1)
	a.status.Set(locales.Running())
	go func() {
		defer a.running.Set(false)
		offset := a.clipOffsetCS() + int64(math.Round(a.alignOffset.Peek()*100))
		var words []crispasr.AlignedWord
		var err error
		if isUltraAligner(al.Name) && a.ultraHead.Peek() != "" {
			words, err = a.engine.AlignUltra(al.Path, a.ultraHead.Peek(), text, pcm, a.threadsValue())
			// Ultra has no offset parameter: shift its times ourselves.
			for i := range words {
				words[i].T0 += offset
				words[i].T1 += offset
			}
		} else {
			words, err = a.engine.Align(al.Path, text, pcm, offset, a.threadsValue())
		}
		if err != nil {
			a.status.Set(locales.ErrorPrefix(err.Error()))
			a.progress.Set(0)
			return
		}
		a.aligned.Set(words)
		a.resultTab.Set(1)
		a.progress.Set(1)
		a.status.Set(locales.AlignDone(fmt.Sprintf("%d", len(words))))
	}()
}

func (a *App) exportResults() {
	segs := a.segments.Peek()
	words := a.aligned.Peek()
	if len(segs) == 0 && len(words) == 0 {
		a.status.Set(locales.ErrorPrefix("没有可导出的结果"))
		return
	}
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title: locales.Export(),
			Filters: []mygo.FileFilter{
				{Name: "SRT", Extensions: []string{"srt"}},
				{Name: "VTT", Extensions: []string{"vtt"}},
				{Name: "JSON", Extensions: []string{"json"}},
				{Name: "TXT", Extensions: []string{"txt"}},
			},
		})
		if err != nil || path == "" {
			return
		}
		data, err := exportData(path, segs, words, a.transcript.Peek())
		if err != nil {
			a.status.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			a.status.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		a.status.Set(locales.ExportDone(path))
	}()
}

func exportData(path string, segs []crispasr.Segment, words []crispasr.AlignedWord, text string) ([]byte, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".srt":
		return []byte(toSRT(segs, words)), nil
	case ".vtt":
		return []byte(toVTT(segs, words)), nil
	case ".json":
		return json.MarshalIndent(map[string]any{"text": text, "segments": segs, "words": words}, "", "  ")
	case ".txt":
		return []byte(text), nil
	}
	return nil, fmt.Errorf("unknown export format %q", filepath.Ext(path))
}

type cue struct {
	T0, T1 int64
	Text   string
}

func cues(segs []crispasr.Segment, words []crispasr.AlignedWord) []cue {
	if len(segs) > 0 {
		out := make([]cue, 0, len(segs))
		for _, seg := range segs {
			out = append(out, cue{T0: seg.T0, T1: seg.T1, Text: seg.Text})
		}
		return out
	}
	out := make([]cue, 0, len(words))
	for _, w := range words {
		out = append(out, cue{T0: w.T0, T1: w.T1, Text: w.Text})
	}
	return out
}

func srtTime(cs int64) string {
	if cs < 0 {
		cs = 0
	}
	return fmt.Sprintf("%02d:%02d:%02d,%03d", cs/360000, (cs%360000)/6000, (cs%6000)/100, (cs%100)*10)
}

func vttTime(cs int64) string {
	if cs < 0 {
		cs = 0
	}
	return fmt.Sprintf("%02d:%02d:%02d.%03d", cs/360000, (cs%360000)/6000, (cs%6000)/100, (cs%100)*10)
}

func toSRT(segs []crispasr.Segment, words []crispasr.AlignedWord) string {
	var b strings.Builder
	for i, c := range cues(segs, words) {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, srtTime(c.T0), srtTime(c.T1), c.Text)
	}
	return b.String()
}

func toVTT(segs []crispasr.Segment, words []crispasr.AlignedWord) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range cues(segs, words) {
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", vttTime(c.T0), vttTime(c.T1), c.Text)
	}
	return b.String()
}

// offsetSegments shifts every timestamp by cs centiseconds, for a clip that
// starts later in the source media.
func offsetSegments(segs []crispasr.Segment, cs int64) []crispasr.Segment {
	for i := range segs {
		segs[i].T0 += cs
		segs[i].T1 += cs
		for j := range segs[i].Words {
			segs[i].Words[j].T0 += cs
			segs[i].Words[j].T1 += cs
		}
	}
	return segs
}
