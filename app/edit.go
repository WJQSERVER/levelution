package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/locales"
	"levelution/media"
)

// Track kinds of an edit clip.
const (
	trackAV    = iota // linked video and audio
	trackVideo        // video only
	trackAudio        // audio only
)

func trackName(track int) string {
	switch track {
	case trackVideo:
		return "V"
	case trackAudio:
		return "A"
	}
	return "V+A"
}

// EditClip is one clip of the edit timeline.
type EditClip struct {
	ID       int
	Path     string
	Name     string
	Duration float64 // source length in seconds, 0 when unknown
	In       float64
	Out      float64 // 0 = to the end
	Start    float64 // timeline position in seconds
	Track    int
}

// onVideo reports whether the clip shows on the video track.
func (c EditClip) onVideo() bool { return c.Track == trackAV || c.Track == trackVideo }

// onAudio reports whether the clip sounds on the audio track.
func (c EditClip) onAudio() bool { return c.Track == trackAV || c.Track == trackAudio }

// end is where the clip stops on the timeline.
func (c EditClip) end() float64 { return c.Start + c.length() }

// length is the clip's trimmed length in seconds.
func (c EditClip) length() float64 {
	end := c.Out
	if end <= 0 {
		end = c.Duration
	}
	if d := end - c.In; d > 0 {
		return d
	}
	return 0
}

func (a *App) mediaExtensions() []string {
	ext := []string{"wav", "wave", "mp3", "flac", "ogg", "oga"}
	return append(ext, videoExts...)
}

// addClips appends files to the edit timeline.
func (a *App) addClips() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:    locales.AddClips(),
			Multiple: true,
			Filters:  []mygo.FileFilter{{Name: "Media", Extensions: a.mediaExtensions()}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		tool := a.mediaTool()
		list := a.editClips.Peek()
		var added []EditClip
		for _, p := range paths {
			c := EditClip{Path: p, Name: filepath.Base(p), Start: timelineEnd(list), Track: trackAV}
			if tool.ProbeAvailable() {
				if info, err := tool.Probe(context.Background(), p); err == nil {
					c.Duration = info.Duration.Seconds()
				}
			}
			a.nextClipID++
			c.ID = a.nextClipID
			list = append(list, c)
			added = append(added, c)
		}
		a.editClips.Set(list)
		for _, c := range added {
			a.startWaveform(c)
		}
	}()
}

// splitAtPlayhead cuts every clip crossing the playhead in two; with none,
// the chosen clip is split at its middle.
func (a *App) splitAtPlayhead() {
	clips := a.editClips.Peek()
	sec := a.playhead.Peek()
	for _, c := range clips {
		if c.ID >= a.nextClipID {
			a.nextClipID = c.ID + 1
		}
	}
	var out []EditClip
	splits := 0
	for _, c := range clips {
		if sec > c.Start+0.05 && sec < c.end()-0.05 {
			out = append(out, a.splitClip(c, sec)...)
			splits++
		} else {
			out = append(out, c)
		}
	}
	if splits == 0 {
		if c, idx, ok := a.selectedClip(); ok {
			out = make([]EditClip, 0, len(clips)+1)
			out = append(out, clips[:idx]...)
			out = append(out, a.splitClip(c, c.Start+c.length()/2)...)
			out = append(out, clips[idx+1:]...)
			splits = 1
		}
	}
	if splits == 0 {
		a.editStatus.Set(locales.ErrorPrefix(locales.NothingToSplit()))
		return
	}
	a.editClips.Set(out)
}

// splitClip cuts one clip at a timeline time.
func (a *App) splitClip(c EditClip, sec float64) []EditClip {
	left, right := c, c
	src := c.In + (sec - c.Start)
	left.Out = src
	right.In = src
	right.Start = sec
	a.nextClipID++
	right.ID = a.nextClipID
	return []EditClip{left, right}
}

// selectedClip returns the chosen clip and its index.
func (a *App) selectedClip() (EditClip, int, bool) {
	list := a.editClips.Peek()
	id := a.editSelected.Peek()
	for i, c := range list {
		if c.ID == id {
			return c, i, true
		}
	}
	return EditClip{}, -1, false
}

func (a *App) removeClip() {
	_, idx, ok := a.selectedClip()
	if !ok {
		return
	}
	list := a.editClips.Peek()
	list = append(list[:idx:idx], list[idx+1:]...)
	a.editClips.Set(list)
	if len(list) == 0 {
		a.editSelected.Set(0)
	} else {
		if idx >= len(list) {
			idx = len(list) - 1
		}
		a.editSelected.Set(list[idx].ID)
	}
	a.syncEditFields()
}

// unlink separates the chosen clip's video and audio into two clips that
// can be moved and trimmed independently.
func (a *App) unlinkClip() {
	c, idx, ok := a.selectedClip()
	if !ok || c.Track != trackAV {
		return
	}
	list := a.editClips.Peek()
	for _, other := range list {
		if other.ID >= a.nextClipID {
			a.nextClipID = other.ID + 1
		}
	}
	video := c
	video.Track = trackVideo
	audio := c
	audio.Track = trackAudio
	audio.ID = a.nextClipID
	a.nextClipID++
	out := make([]EditClip, 0, len(list)+1)
	out = append(out, list[:idx]...)
	out = append(out, video, audio)
	out = append(out, list[idx+1:]...)
	a.editClips.Set(out)
}

// syncEditFields copies the chosen clip's times into the fields.
func (a *App) syncEditFields() {
	if c, _, ok := a.selectedClip(); ok {
		a.editStart.Set(c.Start)
		a.editIn.Set(c.In)
		a.editOut.Set(c.Out)
	}
}

// applyClipTimes writes the fields back to the chosen clip.
func (a *App) applyClipTimes() {
	_, idx, ok := a.selectedClip()
	if !ok {
		return
	}
	start, in, out := a.editStart.Peek(), a.editIn.Peek(), a.editOut.Peek()
	if start < 0 || in < 0 || (out > 0 && out <= in) {
		a.editStatus.Set(locales.ErrorPrefix("出点必须大于入点"))
		return
	}
	list := a.editClips.Peek()
	list[idx].Start, list[idx].In, list[idx].Out = start, in, out
	a.editClips.Set(list)
	a.editStatus.Set("")
}

// sec converts seconds to a duration.
func sec(seconds float64) time.Duration {
	return time.Duration(seconds * float64(time.Second))
}

// sourceOf is the stream of clip c for the span [t0, t1).
func sourceOf(c *EditClip, t0, t1 float64) *media.SourceSpec {
	in := c.In + (t0 - c.Start)
	out := in + (t1 - t0)
	if c.Out > 0 && out > c.Out {
		out = c.Out
	}
	if out < in {
		out = in
	}
	return &media.SourceSpec{Path: c.Path, In: sec(in), Out: sec(out)}
}

// timelineParts turns the tracks into consecutive output parts: for every
// span between clip boundaries, the video clip on top and the audio clip.
// Subtitles past the last clip extend the last part, over black.
func timelineParts(clips []EditClip, subs []SubtitleCue) []media.Part {
	end := timelineEnd(clips)
	for _, c := range subs {
		if c.End > end {
			end = c.End
		}
	}
	if end <= 0 {
		return nil
	}
	bounds := []float64{0, end}
	for _, c := range clips {
		bounds = append(bounds, c.Start, c.end())
	}
	sort.Float64s(bounds)
	cover := func(t float64, video bool) *EditClip {
		var best *EditClip
		for i := range clips {
			c := &clips[i]
			on := c.onVideo()
			if !video {
				on = c.onAudio()
			}
			if !on || t < c.Start || t >= c.end() {
				continue
			}
			if best == nil || c.Start >= best.Start {
				best = c
			}
		}
		return best
	}
	var parts []media.Part
	for i := 0; i+1 < len(bounds); i++ {
		t0, t1 := bounds[i], bounds[i+1]
		if t1-t0 <= 1e-6 {
			continue
		}
		vc, ac := cover(t0, true), cover(t0, false)
		p := media.Part{Duration: sec(t1 - t0)}
		if vc != nil {
			p.Video = sourceOf(vc, t0, t1)
		}
		if ac != nil {
			p.Audio = sourceOf(ac, t0, t1)
		}
		parts = append(parts, p)
	}
	return parts
}

// exportVideo renders the timeline into one file.
func (a *App) exportVideo() {
	if a.editRunning.Peek() {
		return
	}
	clips := a.editClips.Peek()
	if len(clips) == 0 {
		a.editStatus.Set(locales.ErrorPrefix(locales.NoClips()))
		return
	}
	tool := a.mediaTool()
	if !tool.Available() {
		a.editStatus.Set(locales.ErrorPrefix(locales.MediaToolsMissing()))
		return
	}
	subs := a.subs.Peek()
	parts := timelineParts(clips, subs)
	if len(parts) == 0 {
		a.editStatus.Set(locales.ErrorPrefix(locales.NoClips()))
		return
	}
	go func() {
		out, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:   locales.ExportVideo(),
			Filters: []mygo.FileFilter{{Name: "MP4", Extensions: []string{"mp4"}}},
		})
		if err != nil || out == "" {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		a.editCancelMu.Lock()
		a.editCancel = cancel
		a.editCancelMu.Unlock()
		defer func() {
			a.editCancelMu.Lock()
			a.editCancel = nil
			a.editCancelMu.Unlock()
			cancel()
		}()
		a.editRunning.Set(true)
		defer a.editRunning.Set(false)
		a.editProgress.Set(0)
		a.editStatus.Set(locales.ExportingVideo())
		err = tool.ConcatParts(ctx, parts, out, media.ConcatOptions{
			Decode:    a.decodeOptions(),
			Encode:    a.encodeOptions(),
			Watermark: a.watermarkSpec(),
			Video:     a.videoFilters(),
			Subtitles: mediaSubtitles(subs),
			Progress: func(done, total time.Duration) {
				if total > 0 {
					a.editProgress.Set(float64(done) / float64(total))
				}
			},
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				a.editProgress.Set(0)
				a.editStatus.Set(locales.Canceled())
				return
			}
			a.editStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		a.editProgress.Set(1)
		a.editStatus.Set(locales.ExportVideoDone(out))
	}()
}

func (a *App) cancelEdit() {
	a.editCancelMu.Lock()
	cancel := a.editCancel
	a.editCancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

type wmChoice struct{ Code, Label string }

// wmPositionChoices are the watermark placements.
func wmPositionChoices() []wmChoice {
	return []wmChoice{
		{"bottom-right", locales.WmBottomRight()},
		{"bottom-left", locales.WmBottomLeft()},
		{"top-right", locales.WmTopRight()},
		{"top-left", locales.WmTopLeft()},
		{"center", locales.WmCenter()},
	}
}

func wmPositionOptions() []string {
	cs := wmPositionChoices()
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Label
	}
	return out
}

func wmPositionCode(label string) string {
	for _, c := range wmPositionChoices() {
		if c.Label == label {
			return c.Code
		}
	}
	return "bottom-right"
}

func wmPositionLabel(code string) string {
	for _, c := range wmPositionChoices() {
		if c.Code == code {
			return c.Label
		}
	}
	return wmPositionChoices()[0].Label
}

// watermarkSpec is what the export burns in, nil when the watermark is off.
func (a *App) watermarkSpec() *media.WatermarkSpec {
	if !a.wmOn.Peek() || a.wmPath.Peek() == "" {
		return nil
	}
	return &media.WatermarkSpec{
		ImagePath: a.wmPath.Peek(),
		Position:  wmPositionCode(a.wmPosition.Peek()),
		Margin:    int(a.wmMargin.Peek()),
		Opacity:   a.wmOpacity.Peek(),
	}
}

func (a *App) pickWatermark() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: locales.WatermarkImage(),
			Filters: []mygo.FileFilter{{
				Name:       "Image",
				Extensions: []string{"png", "jpg", "jpeg", "webp"},
			}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.wmPath.Set(paths[0])
		a.wmOn.Set(true)
	}()
}

func (a *App) editPage() {
	ui.Watch(func() int { return a.editSelected.Get() }, func(int, int) {
		a.syncEditFields()
		a.previewSelected()
	})
	ui.Watch(func() int { return a.subSelected.Get() }, func(int, int) {
		a.syncSubtitleFields()
	})
	scrollPage(func() {
		ui.Text(locales.EditHeading()).Style(headingStyle)

		a.previewView()

		ui.Row().Style(rowStyle).Children(func() {
			ui.Button(locales.AddClips()).OnClick(a.addClips)
			ui.Button(locales.SplitClip()).OnClick(a.splitAtPlayhead)
			ui.Button(locales.Unlink()).OnClick(a.unlinkClip).Disabled(a.editRunning)
			ui.Button(locales.RemoveClip()).OnClick(a.removeClip).Disabled(a.editRunning)
		})

		ui.Row().Style(rowStyle).Children(func() {
			ui.Switch(a.showWaves, locales.ShowWaveforms())
			ui.Button(locales.RegenerateWaveforms()).OnClick(a.regenerateWaveforms)
			ui.Text(locales.Zoom())
			ui.Slider(a.timelineZoom, 2, 200).Style(s.Width(200))
			ui.Textf("%.0f px/s", a.timelineZoom)
		})

		var timeline ui.Element
		ui.Box().Ref(&timeline).
			Style(s.Width(s.Fill), s.Height(timelineHeight())).
			Draw(func(p *ui.Painter, r ui.Rect) { a.drawTimeline(p, r) }).
			OnPointer(a.timelinePointer).
			OnScroll(a.timelineScroll)
		ui.Watch(func() float64 { return a.timelineZoom.Get() }, a.anchorZoom)
		ui.Effect(func() {
			a.waveRevision.Get()
			a.timelineZoom.Get()
			a.playhead.Get()
			a.editClips.Get()
			a.editSelected.Get()
			a.subs.Get()
			a.subSelected.Get()
			a.scrollX.Get()
			a.showWaves.Get()
			timeline.Repaint()
		})

		ui.Show(func() bool { return len(a.editClips.Get()) == 0 },
			func() { ui.Text(locales.NoClips()).Style(mutedStyle) },
			func() {
				cols := []ui.TableColumn{
					{Title: "文件", ID: "name", MinWidth: 200},
					{Title: "轨道", ID: "track", Width: 70},
					{Title: "起始", ID: "start", Width: 80},
					{Title: "入点", ID: "in", Width: 80},
					{Title: "出点", ID: "out", Width: 80},
					{Title: "时长", ID: "dur", Width: 80},
				}
				ui.Table(a.editClips, func(c EditClip) int { return c.ID }, cols,
					func(c EditClip, col int) {
						switch col {
						case 0:
							ui.Text(c.Name).Style(s.NoWrap(true))
						case 1:
							ui.Text(trackName(c.Track))
						case 2:
							ui.Textf("%.2f", c.Start)
						case 3:
							ui.Textf("%.2f", c.In)
						case 4:
							if c.Out > 0 {
								ui.Textf("%.2f", c.Out)
							} else {
								ui.Text("end")
							}
						case 5:
							ui.Textf("%.2f", c.length())
						}
					}).Select(a.editSelected).Style(s.Height(220))
			})

		ui.Row().Style(rowStyle).Children(func() {
			ui.Text("起始（秒）")
			ui.NumberInput(a.editStart, 0, 36000, 0.1).Style(s.Width(110))
			ui.Text(locales.ClipIn())
			ui.NumberInput(a.editIn, 0, 36000, 0.1).Style(s.Width(110))
			ui.Text(locales.ClipOut())
			ui.NumberInput(a.editOut, 0, 36000, 0.1).Style(s.Width(110))
			ui.Button(locales.ApplyTimes()).OnClick(a.applyClipTimes)
		})

		a.subtitleSection()

		ui.Collapsible(locales.Watermark(), a.wmOpen, func() {
			ui.Switch(a.wmOn, locales.WatermarkEnable())
			ui.Row().Style(rowStyle).Children(func() {
				ui.Text(locales.WatermarkImage())
				ui.TextInput(a.wmPath).Placeholder("logo.png").Style(s.Grow(1))
				ui.Button(locales.ChooseFile()).OnClick(a.pickWatermark)
			})
			ui.Row().Style(rowStyle).Children(func() {
				ui.Text(locales.WatermarkPosition())
				ui.Select(a.wmPosition, wmPositionOptions()).Style(s.Width(120))
				ui.Text(locales.WatermarkOpacity())
				ui.Slider(a.wmOpacity, 0.05, 1).Style(s.Width(140))
				ui.Textf("%.2f", a.wmOpacity)
				ui.Text(locales.WatermarkMargin())
				ui.Slider(a.wmMargin, 0, 80).Style(s.Width(120))
				ui.Textf("%.0f", a.wmMargin)
			})
		})

		ui.Row().Style(rowStyle).Children(func() {
			ui.PrimaryButton(locales.ExportVideo()).OnClick(a.exportVideo).Disabled(a.editRunning)
			ui.Show(func() bool { return a.editRunning.Get() }, func() {
				ui.Button(locales.Cancel()).OnClick(a.cancelEdit)
			})
			ui.ProgressBar(func() float64 { return a.editProgress.Get() }).Style(s.Grow(1))
		})
		ui.Text(a.editStatus).Style(mutedStyle)

		ui.Text(func() string {
			var total float64
			for _, c := range a.editClips.Get() {
				total += c.length()
			}
			return fmt.Sprintf("共 %d 个片段，总时长 %.1f s", len(a.editClips.Get()), total)
		}).Style(mutedStyle)

		a.encodeSection()
		a.videoEffectsSection()
		a.blindWatermarkSection()
	})
}
