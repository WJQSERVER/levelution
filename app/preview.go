package app

import (
	"math"
	"os"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"github.com/egoist/mygo/ui/video"
	_ "golang.org/x/image/webp"

	"levelution/locales"
)

// clipIndexAt is the video clip under a timeline time, or -1.
func clipIndexAt(clips []EditClip, sec float64) int {
	best := -1
	for i, c := range clips {
		if !c.onVideo() || sec < c.Start || sec >= c.end() {
			continue
		}
		// The clip placed later wins when they overlap.
		if best < 0 || c.Start >= clips[best].Start {
			best = i
		}
	}
	return best
}

// compositeIndexAt is the clip the monitor shows at a timeline time: the
// top video clip, or the audio one where no video plays.
func compositeIndexAt(clips []EditClip, sec float64) int {
	if idx := clipIndexAt(clips, sec); idx >= 0 {
		return idx
	}
	best := -1
	for i, c := range clips {
		if !c.onAudio() || sec < c.Start || sec >= c.end() {
			continue
		}
		if best < 0 || c.Start >= clips[best].Start {
			best = i
		}
	}
	return best
}

// openPreview shows path in the monitor, reusing the player for the same
// file.
func (a *App) openPreview(path string) {
	if path == "" {
		return
	}
	if a.previewPath == path && a.previewPlayer.Peek() != nil {
		return
	}
	if old := a.previewPlayer.Peek(); old != nil {
		old.Close()
	}
	p, err := video.Open(path)
	if err != nil {
		a.previewPath = ""
		a.previewPlayer.Set(nil)
		a.editStatus.Set(locales.ErrorPrefix(err.Error()))
		return
	}
	p.SetMuted(a.previewMuted.Peek())
	a.previewPath = path
	a.previewPlayer.Set(p)
}

// closePreviewPlayer releases the monitor's player.
func (a *App) closePreviewPlayer() {
	if p := a.previewPlayer.Peek(); p != nil {
		p.Close()
		a.previewPlayer.Set(nil)
	}
	a.previewPath = ""
	a.previewClipID = -1
}

// ensurePreviewAt shows the composition at a timeline time in the monitor.
// It seeks when the clip changes or the time jumped, as after a scrub.
func (a *App) ensurePreviewAt(sec float64, force bool) {
	clips := a.editClips.Peek()
	idx := compositeIndexAt(clips, sec)
	if idx < 0 {
		a.closePreviewPlayer()
		a.previewSec = sec
		return
	}
	c := clips[idx]
	offset := c.In + (sec - c.Start)
	if offset < 0 {
		offset = 0
	}
	if c.Out > 0 && offset > c.Out {
		offset = c.Out
	}
	jump := force || a.previewClipID != c.ID || math.Abs(sec-a.previewSec) > 0.5
	if a.previewClipID != c.ID {
		a.previewClipID = c.ID
		a.openPreview(c.Path)
		jump = true
	}
	p := a.previewPlayer.Peek()
	if p == nil {
		a.previewSec = sec
		return
	}
	if jump {
		p.Seek(secDuration(offset))
	}
	if a.previewPlay.Load() && !p.Playing() && !p.Ended() {
		p.Play()
	}
	a.previewSec = sec
}

// secDuration converts seconds to a duration.
func secDuration(seconds float64) time.Duration {
	return time.Duration(seconds * float64(time.Second))
}

// syncPreviewToPlayhead shows the composition at the playhead.
func (a *App) syncPreviewToPlayhead() {
	a.ensurePreviewAt(a.playhead.Peek(), true)
}

// previewSelected shows the chosen clip, moving the playhead into it when
// it is elsewhere.
func (a *App) previewSelected() {
	c, _, ok := a.selectedClip()
	if !ok {
		return
	}
	if sec := a.playhead.Peek(); sec < c.Start || sec >= c.end() {
		a.playhead.Set(c.Start)
	}
	a.syncPreviewToPlayhead()
}

// togglePreview plays or pauses the timeline.
func (a *App) togglePreview() {
	if a.previewPlay.Load() {
		a.pausePreview()
		return
	}
	if len(a.editClips.Peek()) == 0 {
		return
	}
	if total := a.timelineLength(); a.playhead.Peek() >= total {
		a.playhead.Set(0)
	}
	a.ensurePreviewAt(a.playhead.Peek(), true)
	if p := a.previewPlayer.Peek(); p != nil {
		p.Play()
	}
	a.previewPlay.Store(true)
	a.previewPlaying.Set(true)
	a.startPreviewClock()
}

// pausePreview stops the timeline's clock and the monitor's playback.
func (a *App) pausePreview() {
	a.previewPlay.Store(false)
	a.previewGen.Add(1)
	a.previewPlaying.Set(false)
	if p := a.previewPlayer.Peek(); p != nil {
		p.Pause()
	}
}

// startPreviewClock moves the playhead in real time while the timeline
// plays; the monitor follows it from the playhead, so every player change
// stays on the UI thread.
func (a *App) startPreviewClock() {
	from := a.playhead.Peek()
	a.previewBaseSec.Store(int64(from * float64(time.Second)))
	a.previewBaseAt.Store(time.Now().UnixNano())
	gen := a.previewGen.Add(1)
	total := a.timelineLength()
	go func() {
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for range tick.C {
			if a.previewGen.Load() != gen || !a.previewPlay.Load() {
				return
			}
			base := time.Duration(a.previewBaseSec.Load())
			at := time.Unix(0, a.previewBaseAt.Load())
			sec := (base + time.Since(at)).Seconds()
			if sec >= total {
				a.previewGen.Add(1)
				a.previewPlay.Store(false)
				a.previewPlaying.Set(false)
				a.playhead.Set(total)
				return
			}
			a.playhead.Set(sec)
		}
	}()
}

// previewRebase moves the clock's base after a seek while playing.
func (a *App) previewRebase(sec float64) {
	if !a.previewPlay.Load() {
		return
	}
	a.previewBaseSec.Store(int64(sec * float64(time.Second)))
	a.previewBaseAt.Store(time.Now().UnixNano())
}

// stopPreview pauses and goes back to the chosen clip's start.
func (a *App) stopPreview() {
	a.pausePreview()
	if c, _, ok := a.selectedClip(); ok {
		a.playhead.Set(c.Start)
	} else {
		a.playhead.Set(0)
	}
	a.syncPreviewToPlayhead()
}

// ClosePreview releases the monitor's player, as the app quits.
func (a *App) ClosePreview() {
	a.pausePreview()
	a.closePreviewPlayer()
}

// subtitleOverlayStyle places the subtitle over the monitor.
func subtitleOverlayStyle(pos string) s.Attr {
	switch pos {
	case "居中":
		return s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Align(s.Center))
	case "顶部":
		return s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(8), s.Align(s.Center))
	default:
		return s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(8), s.Align(s.Center))
	}
}

// activeSubtitleText is the subtitle shown at the playhead, read reactively.
func (a *App) activeSubtitleText() string {
	cues := a.subs.Get()
	sec := a.playhead.Get()
	if c, ok := subtitleAt(cues, sec); ok {
		return c.Text
	}
	return ""
}

// watermarkJustify places the watermark down the monitor.
func watermarkJustify(pos string) s.Alignment {
	switch wmPositionCode(pos) {
	case "top-left", "top-right":
		return s.Start
	case "center":
		return s.Center
	default:
		return s.End
	}
}

// watermarkAlign places the watermark across the monitor.
func watermarkAlign(pos string) s.Alignment {
	switch wmPositionCode(pos) {
	case "top-left", "bottom-left":
		return s.Start
	case "center":
		return s.Center
	default:
		return s.End
	}
}

// previewView is the monitor and its transport controls.
func (a *App) previewView() {
	a.ensurePreviewShader()
	ui.Watch(func() float64 { return a.playhead.Get() }, func(sec, _ float64) {
		a.ensurePreviewAt(sec, false)
	})
	// The watermark's picture follows its path, decoded for the monitor.
	ui.Watch(func() string {
		if !a.wmOn.Get() {
			return ""
		}
		return a.wmPath.Get()
	}, func(path, _ string) {
		if path == "" {
			a.wmImage.Set(nil)
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			a.wmImage.Set(nil)
			return
		}
		bm, err := ui.DecodeBitmapScaled(data, 160)
		if err != nil {
			a.wmImage.Set(nil)
			return
		}
		a.wmImage.Set(bm)
	})

	ui.Box().Style(s.Height(240), s.Width(s.Fill), s.Background(s.RGBA(0, 0, 0, 1)), s.Radius(6)).
		Children(func() {
			ui.Box().Style(s.Position(s.Relative), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				var videoBox ui.Element
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Opacity(a.previewFade)).
					Children(func() {
						ui.DynamicOn(func() bool { return a.previewEffectsActive() }, func(on bool) {
							box := ui.Box().Ref(&videoBox).Style(s.Width(s.Fill), s.Height(s.Fill))
							if on {
								// The video renders into a layer the effect
								// shader reads: all on the GPU.
								box.Effect(a.previewShader.Effect(shader.Options{Values: a.previewValues}))
							}
							box.Children(func() {
								ui.DynamicOn(func() *ui.VideoPlayer { return a.previewPlayer.Get() },
									func(p *ui.VideoPlayer) {
										if p == nil {
											ui.Text(locales.NoPreview()).Style(mutedStyle)
											return
										}
										ui.Video(p).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
									})
							})
							// Effect values change without remaking the
							// video: they go to the shader's uniforms and
							// one pass repaints.
							ui.Watch(func() previewFXState { return a.previewFX() }, func(st previewFXState, _ previewFXState) {
								a.setPreviewFX(st)
								videoBox.Repaint()
							})
						})
					})
				// The subtitle is a text layer over the video: the GPU
				// renderer composites both, nothing is drawn on the CPU.
				ui.Show(func() bool { return a.activeSubtitleText() != "" }, func() {
					ui.Box().Style(subtitleOverlayStyle(a.subPos.Get())).Children(func() {
						ui.Box().Style(
							s.Background(s.RGBA(0, 0, 0, 0.55)), s.Padding(3, 10), s.Radius(4),
							s.MaxWidth(s.Percent(92)),
						).Children(func() {
							ui.Text(func() string { return a.activeSubtitleText() }).Style(
								s.TextColor(s.RGBA(255, 255, 255, 1)),
								s.FontSize(a.subSize),
								s.TextAlign(s.Center),
							)
						})
					})
				})
				// The watermark sits over everything, as it does in the
				// export, at its place with its opacity.
				ui.Show(func() bool { return a.wmOn.Get() && a.wmImage.Get() != nil }, func() {
					ui.Box().Style(
						s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0),
						s.Padding(func() float64 { return a.wmMargin.Get() }),
					).Children(func() {
						ui.Column().Style(
							s.Width(s.Fill), s.Height(s.Fill),
							s.Justify(func() s.Alignment { return watermarkJustify(a.wmPosition.Get()) }),
							s.Align(func() s.Alignment { return watermarkAlign(a.wmPosition.Get()) }),
						).Children(func() {
							ui.Image(a.wmImage).Fit(ui.Contain).Style(s.Opacity(a.wmOpacity))
						})
					})
				})
			})
		})
	ui.Row().Style(rowStyle).Children(func() {
		ui.Button(func() string {
			if a.previewPlaying.Get() {
				return locales.Pause()
			}
			return locales.Play()
		}).OnClick(a.togglePreview)
		ui.Button(locales.Stop()).OnClick(a.stopPreview)
		ui.Switch(a.previewMuted, locales.Mute())
		ui.Watch(func() bool { return a.previewMuted.Get() }, func(v, _ bool) {
			if p := a.previewPlayer.Peek(); p != nil {
				p.SetMuted(v)
			}
		})
		ui.Text(func() string {
			return clock(a.playhead.Get()) + " / " + clock(a.timelineLength())
		}).Style(mutedStyle)
	})
}
