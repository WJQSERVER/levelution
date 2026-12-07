package app

import (
	"context"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/config"
	"levelution/locales"
	"levelution/models"
)

func (a *App) modelsPage() {
	ui.Column().Style(pageStyle).Children(func() {
		ui.Text(locales.ModelsHeading()).Style(headingStyle)

		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.ModelDir())
			ui.TextInput(a.modelDir).Style(s.Grow(1))
			ui.Button(locales.Refresh()).OnClick(func() {
				a.modelDir.Set(filepath.Clean(a.modelDir.Peek()))
				a.scanModels()
			})
			ui.Button(locales.OpenFolder()).OnClick(func() {
				mygo.Shell.OpenPath(a.modelDir.Peek())
			})
		})

		ui.Row().Style(rowStyle).Children(func() {
			ui.Button(locales.DownloadModel()).OnClick(func() { a.downloadBundle("qwen3") }).Disabled(a.downloading)
			ui.Button(locales.DownloadAligner()).OnClick(func() { a.downloadAligner() }).Disabled(a.downloading)
			ui.ProgressBar(func() float64 { return a.downloadProgress.Get() }).Style(s.Grow(1))
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.VadModel())
			for _, vm := range vadModelList {
				ui.Button(func() string {
					if a.vadPresent(vm) {
						return vm.Label + " ✓"
					}
					return vm.Label
				}).OnClick(func() { a.downloadVAD(vm) }).Disabled(a.downloading)
			}
		})

		ui.Show(func() bool { return a.engine != nil }, func() {
			ui.Watch(func() string { return a.quantTarget.Get() },
				func(string, string) { a.fetchQuantChoices() })
			a.quantSection()
		})
		ui.Text(a.downloadStatus).Style(mutedStyle)

		ui.Show(func() bool { return len(a.models.Get()) == 0 },
			func() { ui.Text(locales.NoModels()).Style(mutedStyle) },
			func() {
				cols := []ui.TableColumn{
					{Title: "文件", ID: "name", MinWidth: 240, Sortable: true},
					{Title: "后端", ID: "backend", Width: 120, Sortable: true},
					{Title: "量化", ID: "quant", Width: 100},
					{Title: "大小", ID: "size", Width: 100},
				}
				ui.Table(a.models, func(m ModelFile) string { return m.Path }, cols,
					func(m ModelFile, col int) {
						switch col {
						case 0:
							ui.Text(m.Name).Style(s.NoWrap(true))
						case 1:
							ui.Text(m.Backend)
						case 2:
							ui.Text(m.Quant)
						case 3:
							ui.Text(formatSize(m.Size))
						}
					}).OnActivate(func(m ModelFile) {
					if a.isAligner(m) {
						a.alignerName.Set(m.Name)
					} else {
						a.modelName.Set(m.Name)
					}
					a.page.Set("transcribe")
				}).Style(s.Grow(1))
			})
	})
}

func (a *App) settingsPage() {
	a.loadFontFamilies()
	ui.Column().Style(pageStyle).Children(func() {
		ui.Text(locales.SettingsHeading()).Style(headingStyle)
		a.updateSection()

		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.Appearance())
			ui.Select(a.appearance, appearanceOptions()).Style(s.Width(140))
			ui.Text(locales.Threads())
			ui.Slider(a.threads, 1, 32).Style(s.Width(180))
			ui.Textf("%.0f", a.threads)
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.Font())
			ui.Combobox(a.fontChoice, a.fontOptions).Style(s.Width(220))
			ui.Button(locales.ChooseFile()).OnClick(a.pickFont)
			ui.Text(a.fontPath).Style(mutedStyle)
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.GpuLayers())
			ui.Slider(a.gpuLayers, -1, 64).Style(s.Width(200))
			ui.Textf("%.0f", a.gpuLayers)
		})
		ui.Switch(a.useGPU, locales.UseGPU())
		ui.Switch(a.flashAttn, locales.FlashAttention())
		ui.Switch(a.denoise, locales.Denoise())

		ui.Watch(func() string { return a.ffmpegPath.Get() + "\x00" + a.ffprobePath.Get() },
			func(string, string) { a.refreshMediaTools() })
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.FfmpegPath())
			ui.TextInput(a.ffmpegPath).Placeholder("ffmpeg").Style(s.Grow(1))
			ui.Button(locales.ChooseFile()).OnClick(func() {
				a.pickMediaTool(a.ffmpegPath, locales.FfmpegPath())
			})
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.FfprobePath())
			ui.TextInput(a.ffprobePath).Placeholder("ffprobe").Style(s.Grow(1))
			ui.Button(locales.ChooseFile()).OnClick(func() {
				a.pickMediaTool(a.ffprobePath, locales.FfprobePath())
			})
			ui.Button(locales.Check()).OnClick(a.checkMediaTools)
		})
		ui.Text(a.mediaToolsStatus).Style(mutedStyle)
		ui.Show(func() bool { return a.mediaReport.Get() != "" }, func() {
			ui.Text(a.mediaReport).Style(monoStyle)
		})
		ui.Collapsible(locales.Environment(), a.envOpen, func() {
			// What this process inherited: if ffmpeg's directory is missing
			// here, the app was started before PATH changed.
			ui.Text("PATH").Style(s.FontWeight(s.Bold))
			ui.Text(os.Getenv("PATH")).Style(monoStyle)
		})

		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.LibraryPath())
			ui.Text(a.libPath).Style(mutedStyle)
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.ModelDir())
			ui.Text(a.modelDir).Style(mutedStyle)
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.ConfigDir())
			ui.Text(config.Dir()).Style(mutedStyle)
			ui.Button(locales.OpenFolder()).OnClick(func() { mygo.Shell.OpenPath(config.Dir()) })
		})
	})
}

func (a *App) downloadBundle(backend string) {
	if a.engine == nil || a.downloading.Peek() {
		return
	}
	lib := a.engine.Lib()
	bundle, ok := lib.DefaultBundle(backend)
	if !ok || len(bundle.Artifacts) == 0 {
		a.downloadStatus.Set(locales.ErrorPrefix("注册表中没有 " + backend))
		return
	}
	a.downloading.Set(true)
	a.downloadProgress.Set(0)
	a.downloadStatus.Set(locales.Downloading())
	dir := a.modelDir.Peek()
	go func() {
		defer a.downloading.Set(false)
		for i, art := range bundle.Artifacts {
			dest := filepath.Join(dir, art.Filename)
			if _, err := os.Stat(dest); err == nil {
				continue
			}
			base := i
			_, err := models.DownloadTo(context.Background(), art.URL, dest, models.DownloadOptions{
				SHA256: a.hfSHA256(art.URL),
				Progress: func(done, total int64) {
					if total > 0 {
						frac := (float64(base) + float64(done)/float64(total)) / float64(len(bundle.Artifacts))
						a.downloadProgress.Set(frac)
					}
				},
			})
			if err != nil {
				a.downloadStatus.Set(locales.ErrorPrefix(err.Error()))
				return
			}
		}
		a.downloadProgress.Set(1)
		a.downloadStatus.Set(locales.DownloadDone())
		a.scanModels()
	}()
}

func (a *App) downloadAligner() {
	if a.engine == nil || a.downloading.Peek() {
		return
	}
	entry, ok := a.engine.Lib().Lookup("qwen3-forced-aligner")
	if !ok {
		a.downloadStatus.Set(locales.ErrorPrefix("注册表中没有对齐器"))
		return
	}
	a.downloading.Set(true)
	a.downloadProgress.Set(0)
	a.downloadStatus.Set(locales.Downloading())
	dest := filepath.Join(a.modelDir.Peek(), entry.Filename)
	go func() {
		defer a.downloading.Set(false)
		if _, err := os.Stat(dest); err == nil {
			a.downloadProgress.Set(1)
			a.downloadStatus.Set(locales.DownloadDone())
			return
		}
		_, err := models.DownloadTo(context.Background(), entry.URL, dest, models.DownloadOptions{
			SHA256: a.hfSHA256(entry.URL),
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
		a.downloadProgress.Set(1)
		a.downloadStatus.Set(locales.DownloadDone())
		a.scanModels()
	}()
}
