package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"strings"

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
	timelineSubH    = 34
	timelineHeaderW = 44
	// edgeGrab is how close to a clip's edge a press trims instead of moves.
	edgeGrab = 5
)

// What a press on the timeline started.
const (
	dragNone = iota
	dragMove
	dragTrimLeft
	dragTrimRight
)

// What a drag moves: a clip or a subtitle.
const (
	dragKindClip = iota
	dragKindSub
)

// timelineEnd is where the last clip on any track ends.
func timelineEnd(clips []EditClip) float64 {
	var end float64
	for _, c := range clips {
		if e := c.end(); e > end {
			end = e
		}
	}
	return end
}

// timelineLength is where the timeline's content ends, clips or subtitles.
func (a *App) timelineLength() float64 {
	total := timelineEnd(a.editClips.Peek())
	for _, c := range a.subs.Peek() {
		if c.End > total {
			total = c.End
		}
	}
	return total
}

// layoutClips returns each clip's start and the timeline's total length, in
// seconds.
func layoutClips(clips []EditClip) ([]float64, float64) {
	starts := make([]float64, len(clips))
	for i, c := range clips {
		starts[i] = c.Start
	}
	return starts, timelineEnd(clips)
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

// snapTo moves v to the nearest candidate within tol.
func snapTo(v float64, candidates []float64, tol float64) float64 {
	best, bestD := v, tol
	for _, c := range candidates {
		if d := math.Abs(v - c); d < bestD {
			best, bestD = c, d
		}
	}
	return best
}

// xToSec maps a widget x to a timeline time.
func (a *App) xToSec(x float32, pps float64) float64 {
	if pps <= 0 {
		return 0
	}
	return (float64(x-timelineHeaderW) + a.scrollX.Peek()) / pps
}

// clampScroll keeps the view inside the content.
func (a *App) clampScroll() {
	total := a.timelineLength()
	pps := a.timelineZoom.Peek()
	maxX := float64(total)*pps - float64(a.timelineW)
	if maxX < 0 {
		maxX = 0
	}
	v := a.scrollX.Peek()
	if v > maxX {
		a.scrollX.Set(maxX)
	} else if v < 0 {
		a.scrollX.Set(0)
	}
}

// anchorZoom keeps the playhead (or the view's centre) at the same place
// when the zoom changes.
func (a *App) anchorZoom(zoom, prev float64) {
	if prev <= 0 || a.timelineW <= 0 {
		a.clampScroll()
		return
	}
	anchor := a.playhead.Peek()
	sx := anchor*prev - a.scrollX.Peek()
	if sx < 0 || sx > float64(a.timelineW) {
		anchor = (a.scrollX.Peek() + float64(a.timelineW)/2) / prev
		sx = float64(a.timelineW) / 2
	}
	a.scrollX.Set(math.Max(0, anchor*zoom-sx))
	a.clampScroll()
}

// timelineScroll pans the timeline with the wheel or a touchpad.
func (a *App) timelineScroll(ev ui.ScrollEvent) bool {
	dx, dy := ev.Distance()
	a.scrollX.Update(func(v float64) float64 { return math.Max(0, v+float64(dx+dy)) })
	a.clampScroll()
	return true
}

// drawTimeline paints the ruler, the video and audio tracks with their clips
// and waveforms, and the playhead.
func (a *App) drawTimeline(p *ui.Painter, r ui.Rect) {
	clips := a.editClips.Peek()
	total := a.timelineLength()
	pps := float32(a.timelineZoom.Peek())
	if pps <= 0 {
		pps = 40
	}
	scroll := float32(a.scrollX.Peek())
	contentX := r.X + timelineHeaderW
	contentW := r.W - timelineHeaderW
	contentEnd := contentX + contentW
	a.timelineW = contentW
	toX := func(sec float64) float32 { return contentX + float32(sec)*pps - scroll }

	vY := r.Y + timelineRulerH
	aY := vY + timelineTrackH
	sY := aY + timelineWaveH

	// Track backgrounds and headers.
	p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: timelineRulerH}, s.Palette.Surface, 0)
	p.Fill(ui.Rect{X: r.X, Y: vY, W: r.W, H: timelineTrackH}, s.Palette.Background, 0)
	p.Fill(ui.Rect{X: r.X, Y: aY, W: r.W, H: timelineWaveH}, s.Palette.Surface, 0)
	p.Fill(ui.Rect{X: r.X, Y: sY, W: r.W, H: timelineSubH}, s.Palette.Background, 0)
	p.Fill(ui.Rect{X: r.X, Y: r.Y, W: timelineHeaderW, H: r.H}, s.Palette.SurfaceHover, 0)
	p.Text(ui.ShapeText("V1", s.Of(s.FontSize(11)), 0), r.X+10, vY+14, s.Palette.TextMuted)
	p.Text(ui.ShapeText("A1", s.Of(s.FontSize(11)), 0), r.X+10, aY+14, s.Palette.TextMuted)
	p.Text(ui.ShapeText("S1", s.Of(s.FontSize(11)), 0), r.X+10, sY+10, s.Palette.TextMuted)

	// The content area, clipped under the header and the tracks.
	area := ui.Rect{X: contentX, Y: r.Y, W: contentW, H: r.H}
	p.Clip(area, 0, func() {
		// Ruler ticks and grid.
		step := tickStep(pps)
		first := math.Floor(float64(scroll/pps)/step) * step
		for t := first; toX(t) <= contentEnd; t += step {
			x := toX(t)
			if x < contentX {
				continue
			}
			p.Line(x, r.Y+timelineRulerH-6, x, r.Y+timelineRulerH, 1, s.Palette.BorderStrong)
			p.Text(ui.ShapeText(clock(t), s.Of(s.FontSize(10)), 0), x+2, r.Y+3, s.Palette.TextMuted)
			p.Line(x, vY, x, aY+timelineWaveH+timelineSubH, 1, s.Palette.Border)
		}
		p.Text(ui.ShapeText(clock(total), s.Of(s.FontSize(10)), 0), toX(total)+2, r.Y+3, s.Palette.TextMuted)

		selectedID := a.editSelected.Peek()
		waves := a.showWaves.Peek()
		for _, c := range clips {
			x := toX(c.Start)
			w := float32(c.length()) * pps
			if w < 1 || x+w < contentX || x > contentEnd {
				continue
			}
			if c.onVideo() {
				vr := ui.Rect{X: x, Y: vY + 4, W: w - 1, H: timelineTrackH - 8}
				p.Fill(vr, s.Palette.Accent, 4)
				p.Clip(vr, 4, func() {
					p.Text(ui.ShapeText(c.Name, s.Of(s.FontSize(11)), 0), x+6, vY+12, s.Palette.AccentText)
					if waves {
						a.drawWaveform(p, ui.Rect{X: vr.X, Y: vr.Y + vr.H - 14, W: vr.W, H: 12}, c, s.Palette.AccentText)
					}
				})
				if c.ID == selectedID {
					p.Border(vr, s.Palette.Text, 2, 4)
				}
			}
			if c.onAudio() {
				ar := ui.Rect{X: x, Y: aY + 2, W: w - 1, H: timelineWaveH - 4}
				p.Fill(ar, s.Palette.SurfaceHover, 3)
				if waves {
					p.Clip(ar, 3, func() { a.drawWaveform(p, ar, c, s.Palette.Success) })
				}
				if c.ID == selectedID {
					p.Border(ar, s.Palette.Text, 2, 3)
				}
			}
		}

		// Subtitle track.
		subSel := a.subSelected.Peek()
		for _, c := range a.subs.Peek() {
			x := toX(c.Start)
			w := float32(c.length()) * pps
			if w < 1 || x+w < contentX || x > contentEnd {
				continue
			}
			sr := ui.Rect{X: x, Y: sY + 4, W: w - 1, H: timelineSubH - 8}
			p.Fill(sr, s.Palette.Warning, 3)
			p.Clip(sr, 3, func() {
				line := c.Text
				if i := strings.IndexByte(line, '\n'); i >= 0 {
					line = line[:i]
				}
				p.Text(ui.ShapeText(line, s.Of(s.FontSize(11)), 0), x+6, sY+11, s.Palette.Background)
			})
			if c.ID == subSel {
				p.Border(sr, s.Palette.Text, 2, 3)
			}
		}

		// Playhead.
		phX := toX(a.playhead.Peek())
		if phX >= contentX && phX <= contentEnd {
			p.Line(phX, r.Y+timelineRulerH-8, phX, aY+timelineWaveH+timelineSubH, 1.5, s.Palette.Accent)
			var head ui.Path
			head.MoveTo(phX-5, r.Y+2).LineTo(phX+5, r.Y+2).LineTo(phX, r.Y+10).Close()
			p.FillPath(&head, s.Palette.Accent)
		}
	})
}

// peakIndex is the waveform index drawn at a column of a clip's width.
func peakIndex(n int, c EditClip, col, cols int) (int, bool) {
	from, to := peakWindow(n, c)
	if from >= to || cols <= 0 {
		return 0, false
	}
	idx := from + int(float64(col)/float64(cols)*float64(to-from))
	if idx >= to {
		idx = to - 1
	}
	return idx, true
}

// drawWaveform paints the trimmed clip's peaks inside box.
func (a *App) drawWaveform(p *ui.Painter, box ui.Rect, c EditClip, col s.Color) {
	a.waveMu.Lock()
	peaks := a.waveforms[c.Path]
	a.waveMu.Unlock()
	if len(peaks) == 0 {
		return
	}
	mid := box.Y + box.H/2
	half := box.H / 2
	cols := int(box.W)
	for i := 0; i < cols; i++ {
		idx, ok := peakIndex(len(peaks), c, i, cols)
		if !ok {
			return
		}
		pk := peaks[idx]
		x := box.X + float32(i)
		p.Line(x, mid-pk.Hi*half, x, mid-pk.Lo*half, 1, col)
	}
}

// clipAt hit-tests a press: which clip on that track, and whether on an edge.
func (a *App) clipAt(x, y float32) (index, mode int) {
	clips := a.editClips.Peek()
	pps := a.timelineZoom.Peek()
	sec := a.xToSec(x, pps)
	grab := edgeGrab / pps

	audioTrack := false
	switch {
	case y >= timelineRulerH && y < timelineRulerH+timelineTrackH:
	case y >= timelineRulerH+timelineTrackH && y < timelineRulerH+timelineTrackH+timelineWaveH:
		audioTrack = true
	default:
		return -1, dragNone
	}

	best := -1
	for i, c := range clips {
		on := c.onVideo()
		if audioTrack {
			on = c.onAudio()
		}
		if !on || sec < c.Start || sec >= c.end() {
			continue
		}
		// The clip placed later wins when they overlap.
		if best < 0 || c.Start >= clips[best].Start {
			best = i
		}
	}
	if best < 0 {
		return -1, dragNone
	}
	c := clips[best]
	switch {
	case sec-c.Start <= grab:
		return best, dragTrimLeft
	case c.end()-sec <= grab:
		return best, dragTrimRight
	default:
		return best, dragMove
	}
}

// subAt hit-tests a press on the subtitle track: which cue, and whether on
// an edge.
func (a *App) subAt(x, y float32) (index, mode int) {
	top := float32(timelineRulerH + timelineTrackH + timelineWaveH)
	if y < top || y >= top+timelineSubH {
		return -1, dragNone
	}
	pps := a.timelineZoom.Peek()
	sec := a.xToSec(x, pps)
	grab := edgeGrab / pps
	cues := a.subs.Peek()
	// The cue drawn last wins when they overlap.
	for i := len(cues) - 1; i >= 0; i-- {
		c := cues[i]
		if sec < c.Start || sec >= c.End {
			continue
		}
		switch {
		case sec-c.Start <= grab:
			return i, dragTrimLeft
		case c.End-sec <= grab:
			return i, dragTrimRight
		default:
			return i, dragMove
		}
	}
	return -1, dragNone
}

// timelinePointer seeks, scrubs, selects, moves and trims clips and
// subtitles.
func (a *App) timelinePointer(e ui.PointerEvent) {
	pps := a.timelineZoom.Peek()
	switch e.Kind {
	case ui.PointerPress:
		if e.Button != 0 {
			return
		}
		a.scrubbing = true
		if idx, mode := a.subAt(e.X, e.Y); idx >= 0 {
			c := a.subs.Peek()[idx]
			a.dragKind = dragKindSub
			a.subSelected.Set(c.ID)
			a.syncSubtitleFields()
			a.dragIndex = idx
			a.dragStartX = e.X
			a.dragSubStart, a.dragSubEnd = c.Start, c.End
			a.dragMode = mode
			return
		}
		if idx, mode := a.clipAt(e.X, e.Y); idx >= 0 {
			c := a.editClips.Peek()[idx]
			a.dragKind = dragKindClip
			a.editSelected.Set(c.ID)
			a.dragIndex = idx
			a.dragStartX = e.X
			a.dragIn, a.dragOut = c.In, c.Out
			a.dragStartPos = c.Start
			a.dragMode = mode
			return
		}
		a.dragMode = dragNone
		a.seekTimeline(e.X)
	case ui.PointerMove:
		if !a.scrubbing {
			return
		}
		if a.dragKind == dragKindSub {
			switch a.dragMode {
			case dragMove:
				a.dragSubMove(e.X, pps)
			case dragTrimLeft, dragTrimRight:
				a.dragSubTrim(e.X, pps)
			}
			return
		}
		switch a.dragMode {
		case dragMove:
			a.dragMove(e.X, pps)
		case dragTrimLeft, dragTrimRight:
			a.dragTrim(e.X, pps)
		default:
			a.seekTimeline(e.X)
		}
	case ui.PointerRelease:
		wasSeek := a.dragMode == dragNone
		a.scrubbing = false
		a.dragMode = dragNone
		a.dragKind = dragKindClip
		if wasSeek {
			a.syncPreviewToPlayhead()
		}
	}
}

func (a *App) seekTimeline(x float32) {
	pps := a.timelineZoom.Peek()
	if pps <= 0 {
		return
	}
	sec := a.xToSec(x, pps)
	if sec < 0 {
		sec = 0
	}
	if total := a.timelineLength(); total > 0 && sec > total {
		sec = total
	}
	a.playhead.Set(sec)
	a.previewRebase(sec)
}

// dragMove places the dragged clip at the pointer, snapping to the other
// clips' edges, the playhead and round seconds.
func (a *App) dragMove(x float32, pps float64) {
	clips := a.editClips.Peek()
	if a.dragIndex < 0 || a.dragIndex >= len(clips) {
		return
	}
	delta := float64(x-a.dragStartX) / pps
	start := a.dragStartPos + delta
	if start < 0 {
		start = 0
	}
	start = snapTo(start, a.snapCandidates(clips, a.dragIndex), edgeGrab/pps)
	c := clips[a.dragIndex]
	c.Start = start
	clips[a.dragIndex] = c
	a.editClips.Set(clips)
	a.editStart.Set(c.Start)
}

// snapCandidates are the times a dragged edge snaps to.
func (a *App) snapCandidates(clips []EditClip, except int) []float64 {
	cands := []float64{0, a.playhead.Peek()}
	for i, c := range clips {
		if i == except {
			continue
		}
		cands = append(cands, c.Start, c.end())
	}
	for _, c := range a.subs.Peek() {
		cands = append(cands, c.Start, c.End)
	}
	return cands
}

// subSnapCandidates are the times a dragged subtitle edge snaps to: clips,
// the other cues, the playhead and zero.
func (a *App) subSnapCandidates(cues []SubtitleCue, except int) []float64 {
	cands := []float64{0, a.playhead.Peek()}
	for i, c := range cues {
		if i == except {
			continue
		}
		cands = append(cands, c.Start, c.End)
	}
	for _, c := range a.editClips.Peek() {
		cands = append(cands, c.Start, c.end())
	}
	return cands
}

// dragSubMove slides the dragged cue, snapping its start.
func (a *App) dragSubMove(x float32, pps float64) {
	cues := a.subs.Peek()
	if a.dragIndex < 0 || a.dragIndex >= len(cues) {
		return
	}
	d := a.dragSubEnd - a.dragSubStart
	start := a.dragSubStart + float64(x-a.dragStartX)/pps
	if start < 0 {
		start = 0
	}
	start = snapTo(start, a.subSnapCandidates(cues, a.dragIndex), edgeGrab/pps)
	c := cues[a.dragIndex]
	c.Start, c.End = start, start+d
	cues[a.dragIndex] = c
	a.subs.Set(cues)
	a.subStart.Set(c.Start)
	a.subEnd.Set(c.End)
}

// dragSubTrim moves one edge of the dragged cue.
func (a *App) dragSubTrim(x float32, pps float64) {
	cues := a.subs.Peek()
	if a.dragIndex < 0 || a.dragIndex >= len(cues) {
		return
	}
	delta := float64(x-a.dragStartX) / pps
	tol := edgeGrab / pps
	c := cues[a.dragIndex]
	if a.dragMode == dragTrimLeft {
		start := snapTo(a.dragSubStart+delta, a.subSnapCandidates(cues, a.dragIndex), tol)
		if start < 0 {
			start = 0
		}
		if start > c.End-0.1 {
			start = c.End - 0.1
		}
		c.Start = start
	} else {
		end := snapTo(a.dragSubEnd+delta, a.subSnapCandidates(cues, a.dragIndex), tol)
		if end < c.Start+0.1 {
			end = c.Start + 0.1
		}
		c.End = end
	}
	cues[a.dragIndex] = c
	a.subs.Set(cues)
	a.subStart.Set(c.Start)
	a.subEnd.Set(c.End)
}

// dragTrim moves the dragged edge. The left edge keeps the content in place
// (both the start and the in point move), the right edge changes the out
// point. Edges snap like moves.
func (a *App) dragTrim(x float32, pps float64) {
	clips := a.editClips.Peek()
	if a.dragIndex < 0 || a.dragIndex >= len(clips) {
		return
	}
	delta := float64(x-a.dragStartX) / pps
	tol := edgeGrab / pps
	c := clips[a.dragIndex]
	cands := append(a.snapCandidates(clips, a.dragIndex), math.Round(a.dragStartPos+delta))

	if a.dragMode == dragTrimLeft {
		start := a.dragStartPos + delta
		if start < 0 {
			start = 0
		}
		if max := c.end() - 0.05; start > max {
			start = max
		}
		start = snapTo(start, cands, tol)
		d := start - c.Start
		in := a.dragIn + d
		if in < 0 {
			in, start = 0, c.Start+c.In
		}
		if c.Out > 0 && in > c.Out-0.05 {
			in, start = c.Out-0.05, c.Start+c.Out-0.05-c.In
		}
		if c.Duration > 0 && in > c.Duration-0.05 {
			in, start = c.Duration-0.05, c.Start+c.Duration-0.05-c.In
		}
		c.In = in
		c.Start = start
	} else {
		base := a.dragOut
		if base <= 0 {
			base = c.Duration
		}
		v := base + delta
		if v <= c.In+0.05 {
			v = c.In + 0.05
		}
		if c.Duration > 0 && v > c.Duration {
			v = c.Duration
		}
		v = snapTo(v, append(cands, c.In+c.length()), tol) // the edge in source time
		if v > c.In+0.05 {
			c.Out = v
		}
	}
	clips[a.dragIndex] = c
	a.editClips.Set(clips)
	a.editIn.Set(c.In)
	a.editOut.Set(c.Out)
	a.editStart.Set(c.Start)
}

// regenerateWaveforms drops the cache and computes every clip again, after
// a changed ffmpeg path or a failed first attempt.
func (a *App) regenerateWaveforms() {
	a.waveMu.Lock()
	a.waveforms = map[string][]wavePeak{}
	a.waveMu.Unlock()
	for _, c := range a.editClips.Peek() {
		a.startWaveform(c)
	}
	a.waveRevision.Update(func(v int) int { return v + 1 })
}

// startWaveform computes a clip's waveform once, in the background.
func (a *App) startWaveform(c EditClip) {
	a.waveMu.Lock()
	_, ok := a.waveforms[c.Path]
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
		a.waveforms[c.Path] = peaks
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
	return timelineRulerH + timelineTrackH + timelineWaveH + timelineSubH + 4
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
