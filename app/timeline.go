package app

import (
	"context"
	"fmt"
	"os"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/audio"
	"levelution/media"
)

// wavePeak is one column of a waveform.
type wavePeak struct{ Lo, Hi float32 }

// peaksPerSecond is the waveform resolution kept per clip.
const peaksPerSecond = 50

// Timeline geometry, in DIPs.
const (
	timelineRulerH  = 22
	timelineTrackH  = 44
	timelineWaveH   = 64
	timelineHeaderW = 44
)

// layoutClips places clips end to end and returns each one's start and the
// total length, all in seconds.
func layoutClips(clips []EditClip) ([]float64, float64) {
	starts := make([]float64, len(clips))
	var total float64
	for i, c := range clips {
		starts[i] = total
		total += c.length()
	}
	return starts, total
}

// tickStep is the ruler's label spacing for a zoom, in seconds.
func tickStep(pxPerSecond float32) float64 {
	switch {
	case pxPerSecond >= 120:
		return 1
	case pxPerSecond >= 60:
		return 2
	case pxPerSecond >= 30:
		return 5
	case pxPerSecond >= 12:
		return 10
	case pxPerSecond >= 6:
		return 30
	default:
		return 60
	}
}

// clock formats seconds for the ruler, as m:ss.
func clock(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	m := int(sec) / 60
	return fmt.Sprintf("%d:%02d", m, int(sec)%60)
}

// drawTimeline paints the ruler, the video and audio tracks with their clips
// and waveforms, and the playhead.
func (a *App) drawTimeline(p *ui.Painter, r ui.Rect) {
	clips := a.editClips.Peek()
	starts, total := layoutClips(clips)
	pps := float32(a.timelineZoom.Peek())
	if pps <= 0 {
		pps = 40
	}
	contentX := r.X + timelineHeaderW
	contentW := r.W - timelineHeaderW
	contentEnd := contentX + contentW

	vY := r.Y + timelineRulerH
	aY := vY + timelineTrackH

	// Track backgrounds and headers.
	p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: timelineRulerH}, s.Palette.Surface, 0)
	p.Fill(ui.Rect{X: r.X, Y: vY, W: r.W, H: timelineTrackH}, s.Palette.Background, 0)
	p.Fill(ui.Rect{X: r.X, Y: aY, W: r.W, H: timelineWaveH}, s.Palette.Surface, 0)
	p.Fill(ui.Rect{X: r.X, Y: r.Y, W: timelineHeaderW, H: r.H}, s.Palette.SurfaceHover, 0)
	p.Text(ui.ShapeText("V1", s.Of(s.FontSize(11)), 0), r.X+10, vY+14, s.Palette.TextMuted)
	p.Text(ui.ShapeText("A1", s.Of(s.FontSize(11)), 0), r.X+10, aY+14, s.Palette.TextMuted)

	// Ruler ticks and grid.
	step := tickStep(pps)
	p.Text(ui.ShapeText(clock(total), s.Of(s.FontSize(10)), 0), contentEnd-40, r.Y+4, s.Palette.TextMuted)
	for t := 0.0; t*float64(pps) <= float64(contentW); t += step {
		x := contentX + float32(t)*pps
		p.Line(x, r.Y+timelineRulerH-6, x, r.Y+timelineRulerH, 1, s.Palette.BorderStrong)
		p.Text(ui.ShapeText(clock(t), s.Of(s.FontSize(10)), 0), x+2, r.Y+3, s.Palette.TextMuted)
		p.Line(x, vY, x, aY+timelineWaveH, 1, s.Palette.Border)
	}

	selected := a.editSelected.Peek()
	for i, c := range clips {
		x := contentX + float32(starts[i])*pps
		w := float32(c.length()) * pps
		if w < 1 || x > contentEnd {
			continue
		}
		// Video block.
		vr := ui.Rect{X: x, Y: vY + 4, W: w - 1, H: timelineTrackH - 8}
		p.Fill(vr, s.Palette.Accent, 4)
		p.Clip(vr, 4, func() {
			p.Text(ui.ShapeText(c.Name, s.Of(s.FontSize(11)), 0), x+6, vY+12, s.Palette.AccentText)
		})
		if i == selected {
			p.Border(vr, s.Palette.Text, 2, 4)
		}

		// Audio block with the waveform.
		ar := ui.Rect{X: x, Y: aY + 2, W: w - 1, H: timelineWaveH - 4}
		p.Fill(ar, s.Palette.SurfaceHover, 3)
		a.drawWaveform(p, ar, c)
		if i == selected {
			p.Border(ar, s.Palette.Text, 2, 3)
		}
	}

	// Playhead.
	phX := contentX + float32(a.playhead.Peek())*pps
	if phX >= contentX && phX <= contentEnd {
		p.Line(phX, r.Y+timelineRulerH-8, phX, aY+timelineWaveH, 1.5, s.Palette.Accent)
		var head ui.Path
		head.MoveTo(phX-5, r.Y+2).LineTo(phX+5, r.Y+2).LineTo(phX, r.Y+10).Close()
		p.FillPath(&head, s.Palette.Accent)
	}
}

// drawWaveform paints the trimmed clip's peaks inside box.
func (a *App) drawWaveform(p *ui.Painter, box ui.Rect, c EditClip) {
	a.waveMu.Lock()
	peaks := a.waveforms[c.ID]
	a.waveMu.Unlock()
	if len(peaks) == 0 {
		return
	}
	from, to := peakWindow(len(peaks), c)
	if from >= to {
		return
	}
	mid := box.Y + box.H/2
	half := box.H / 2
	span := float64(to - from)
	cols := int(box.W)
	for col := 0; col < cols; col++ {
		idx := from + int(float64(col)/float64(cols)*span)
		if idx >= len(peaks) {
			idx = len(peaks) - 1
		}
		pk := peaks[idx]
		x := box.X + float32(col)
		p.Line(x, mid-pk.Hi*half, x, mid-pk.Lo*half, 1, s.Palette.Success)
	}
}

// timelinePointer seeks, scrubs and selects clips.
func (a *App) timelinePointer(e ui.PointerEvent) {
	switch e.Kind {
	case ui.PointerPress:
		if e.Button != 0 {
			return
		}
		a.scrubbing = true
		a.selectClipAt(e.X, e.Y)
		a.seekTimeline(e.X)
	case ui.PointerMove:
		if a.scrubbing {
			a.seekTimeline(e.X)
		}
	case ui.PointerRelease:
		a.scrubbing = false
	}
}

func (a *App) seekTimeline(x float32) {
	pps := float32(a.timelineZoom.Peek())
	if pps <= 0 {
		return
	}
	sec := float64(x-timelineHeaderW) / float64(pps)
	if sec < 0 {
		sec = 0
	}
	if _, total := layoutClips(a.editClips.Peek()); total > 0 && sec > total {
		sec = total
	}
	a.playhead.Set(sec)
}

// selectClipAt chooses the clip under a press in the video track.
func (a *App) selectClipAt(x, y float32) {
	if y < timelineRulerH || y > timelineRulerH+timelineTrackH {
		return
	}
	clips := a.editClips.Peek()
	starts, _ := layoutClips(clips)
	pps := a.timelineZoom.Peek()
	sec := float64(x-timelineHeaderW) / pps
	for i := len(clips) - 1; i >= 0; i-- {
		if sec >= starts[i] && sec < starts[i]+clips[i].length() {
			a.editSelected.Set(i)
			return
		}
	}
}

// startWaveform computes a clip's waveform once, in the background.
func (a *App) startWaveform(c EditClip) {
	a.waveMu.Lock()
	_, ok := a.waveforms[c.ID]
	a.waveMu.Unlock()
	if ok {
		return
	}
	go func() {
		samples, err := a.clipSamples(c)
		if err != nil || len(samples) == 0 {
			return
		}
		n := len(samples) / (audio.TargetRate / peaksPerSecond)
		if n < 1 {
			n = 1
		}
		raw := audio.Peaks(samples, n)
		peaks := make([]wavePeak, len(raw))
		for i, pk := range raw {
			peaks[i] = wavePeak{Lo: pk[0], Hi: pk[1]}
		}
		a.waveMu.Lock()
		a.waveforms[c.ID] = peaks
		a.waveMu.Unlock()
		a.waveRevision.Update(func(v int) int { return v + 1 })
	}()
}

// clipSamples decodes the whole source of a clip at 16 kHz mono.
func (a *App) clipSamples(c EditClip) ([]float32, error) {
	if audio.SupportedExt(c.Path) {
		clip, err := audio.DecodeFile(c.Path)
		if err != nil {
			return nil, err
		}
		return audio.Resample(clip.Mono(), clip.SourceRate, audio.TargetRate), nil
	}
	tool := a.mediaTool()
	if !tool.Available() {
		return nil, fmt.Errorf("ffmpeg not found")
	}
	tmp, err := os.CreateTemp("", "levelution-wave-*.wav")
	if err != nil {
		return nil, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := tool.ExtractAudio(context.Background(), c.Path, tmp.Name(), media.ExtractOptions{}); err != nil {
		return nil, err
	}
	clip, err := audio.DecodeFile(tmp.Name())
	if err != nil {
		return nil, err
	}
	return audio.Resample(clip.Mono(), clip.SourceRate, audio.TargetRate), nil
}

// timelineHeight is the widget's height.
func timelineHeight() float32 {
	return timelineRulerH + timelineTrackH + timelineWaveH + 4
}

// peakWindow is the index range of a trimmed clip inside its waveform.
func peakWindow(n int, c EditClip) (from, to int) {
	from = int(c.In * peaksPerSecond)
	to = n
	if c.Out > c.In {
		to = int(c.Out * peaksPerSecond)
	}
	if from < 0 {
		from = 0
	}
	if to > n {
		to = n
	}
	if from > to {
		from = to
	}
	return from, to
}
