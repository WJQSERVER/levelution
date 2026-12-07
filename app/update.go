package app

import (
	"context"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/locales"
)

// appVersion is the running app's version, "" outside a running app (tests).
func appVersion() string {
	if !mygo.App.IsReady() {
		return ""
	}
	return mygo.App.Version()
}

// checkUpdate asks the signed updater for a newer release.
func (a *App) checkUpdate() {
	if !mygo.Updater.Enabled() {
		a.updateStatus.Set(locales.UpdateUnavailable())
		return
	}
	if a.updateChecking.Peek() {
		return
	}
	a.updateChecking.Set(true)
	a.updateStatus.Set(locales.CheckingUpdate())
	go func() {
		defer a.updateChecking.Set(false)
		upd, err := mygo.Updater.Check(context.Background())
		if err != nil {
			a.updateStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		if upd == nil {
			a.updateVersion.Set("")
			a.updateStatus.Set(locales.UpToDate())
			return
		}
		a.updateVersion.Set(upd.Version)
		a.updateStatus.Set(locales.UpdateAvailable(upd.Version))
	}()
}

// installUpdate downloads the newer release and restarts into it.
func (a *App) installUpdate() {
	if a.updateInstalling.Peek() {
		return
	}
	a.updateInstalling.Set(true)
	a.updateProgress.Set(0)
	a.updateStatus.Set(locales.DownloadingUpdate())
	go func() {
		defer a.updateInstalling.Set(false)
		ctx := context.Background()
		upd, err := mygo.Updater.Check(ctx)
		if err != nil {
			a.updateStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		if upd == nil {
			a.updateStatus.Set(locales.UpToDate())
			return
		}
		err = upd.Install(ctx, func(downloaded, total int64) {
			if total > 0 {
				a.updateProgress.Set(float64(downloaded) / float64(total))
			}
		})
		if err != nil {
			a.updateStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		a.updateProgress.Set(1)
		a.updateStatus.Set(locales.UpdateInstalled())
		mygo.App.Relaunch()
	}()
}

// updateSection binds the update controls.
func (a *App) updateSection() {
	ui.Row().Style(rowStyle).Children(func() {
		ui.Text(locales.AppVersion())
		ui.Text(appVersion()).Style(mutedStyle)
		ui.Button(locales.CheckUpdate()).OnClick(a.checkUpdate).Disabled(a.updateChecking)
		ui.Button(locales.InstallUpdate()).OnClick(a.installUpdate).Disabled(a.updateInstalling)
		ui.ProgressBar(func() float64 { return a.updateProgress.Get() }).Style(s.Grow(1))
	})
	ui.Text(a.updateStatus).Style(mutedStyle)
}
