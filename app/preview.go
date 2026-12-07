package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"levelution/locales"
)

// clipIndexAt is the clip under a timeline time, or -1.
func clipIndexAt(starts []float64, clips []EditClip, sec float64) int {
	for i := len(clips) - 1; i >= 0; i-- {
		if sec >= starts[i] && sec < starts[i]+clips[i].length() {
			return i
		}
	}
	return -1
}

// openPreview shows path in the monitor, reusing the player for the same file.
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

// syncPreviewToPlayhead opens the clip under the playhead and seeks to it.
func (a *App) syncPreviewToPlayhead() {
	clips := a.editClips.Peek()
	starts, _ := layoutClips(clips)
	sec := a.playhead.Peek()
	idx := clipIndexAt(starts, clips, sec)
	if idx < 0 {
		return
	}
	a.editSelected.Set(idx)
	a.openPreview(clips[idx].Path)
	p := a.previewPlayer.Peek()
	if p == nil {
		return
	}
	offset := sec - starts[idx]
	if offset < 0 {
		offset = 0
	}
	p.Seek(time.Duration(offset * float64(time.Second)))
}

// previewSelected shows the clip chosen in the list, at the playhead when it
// falls inside it.
func (a *App) previewSelected() {
	clips := a.editClips.Peek()
	idx := a.editSelected.Peek()
	if idx < 0 || idx >= len(clips) {
		return
	}
	a.openPreview(clips[idx].Path)
	starts, _ := layoutClips(clips)
	offset := a.playhead.Peek() - starts[idx]
	if offset < 0 || offset > clips[idx].length() {
		offset = 0
	}
	if p := a.previewPlayer.Peek(); p != nil {
		p.Seek(time.Duration(offset * float64(time.Second)))
	}
}

// togglePreview plays or pauses the monitor.
func (a *App) togglePreview() {
	p := a.previewPlayer.Peek()
	if p == nil {
		a.syncPreviewToPlayhead()
		p = a.previewPlayer.Peek()
		if p == nil {
			return
		}
	}
	if p.Playing() {
		p.Pause()
	} else {
		p.Play()
	}
}

// stopPreview pauses and rewinds to the clip's start.
func (a *App) stopPreview() {
	p := a.previewPlayer.Peek()
	if p == nil {
		return
	}
	p.Pause()
	p.Seek(0)
	clips := a.editClips.Peek()
	starts, _ := layoutClips(clips)
	if idx := a.editSelected.Peek(); idx >= 0 && idx < len(starts) {
		a.playhead.Set(starts[idx])
	}
}

// followPreview moves the playhead with the player.
func (a *App) followPreview(p *ui.VideoPlayer) {
	ui.Watch(func() time.Duration { return p.Position() }, func(pos time.Duration, _ time.Duration) {
		starts, _ := layoutClips(a.editClips.Peek())
		idx := a.editSelected.Peek()
		if idx >= 0 && idx < len(starts) {
			a.playhead.Set(starts[idx] + pos.Seconds())
		}
	})
}

// ClosePreview releases the monitor's player, as the app quits.
func (a *App) ClosePreview() {
	if p := a.previewPlayer.Peek(); p != nil {
		p.Close()
		a.previewPlayer.Set(nil)
	}
	a.previewPath = ""
}

// previewView is the monitor and its transport controls.
func (a *App) previewView() {
	ui.Box().Style(s.Height(220), s.Width(s.Fill), s.Background(s.Palette.Background), s.Radius(6)).
		Children(func() {
			ui.DynamicOn(func() *ui.VideoPlayer { return a.previewPlayer.Get() },
				func(p *ui.VideoPlayer) {
					if p == nil {
						ui.Text(locales.NoPreview()).Style(mutedStyle)
						return
					}
					ui.Video(p).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
					a.followPreview(p)
				})
		})
	ui.Row().Style(rowStyle).Children(func() {
		ui.Button(func() string {
			if p := a.previewPlayer.Peek(); p != nil && p.Playing() {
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
			_, total := layoutClips(a.editClips.Get())
			return clock(a.playhead.Get()) + " / " + clock(total)
		}).Style(mutedStyle)
	})
}
