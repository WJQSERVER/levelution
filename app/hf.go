package app

import (
	"context"
	"path"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/locales"
	"levelution/models"
)

// quantTarget is a model the user can download at another quantization.
type quantTarget struct {
	Label string
	URL   string // a Hugging Face resolve URL from the registry
}

// quantTargets are the registry entries that offer several quantizations.
func (a *App) quantTargets() []quantTarget {
	if a.engine == nil {
		return nil
	}
	lib := a.engine.Lib()
	var out []quantTarget
	if bundle, ok := lib.DefaultBundle("qwen3"); ok && len(bundle.Artifacts) > 0 {
		out = append(out, quantTarget{Label: "Qwen3-ASR", URL: bundle.Artifacts[0].URL})
	}
	if entry, ok := lib.Lookup("qwen3-forced-aligner"); ok {
		out = append(out, quantTarget{Label: "Qwen3 对齐器", URL: entry.URL})
	}
	if entry, ok := lib.Lookup("wav2vec2-aligner-ja"); ok {
		out = append(out, quantTarget{Label: "Wav2Vec2 (ja)", URL: entry.URL})
	}
	return out
}

func (a *App) quantTargetOptions() []string {
	ts := a.quantTargets()
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Label
	}
	return out
}

func (a *App) quantTargetURL(label string) (quantTarget, bool) {
	for _, t := range a.quantTargets() {
		if t.Label == label {
			return t, true
		}
	}
	return quantTarget{}, false
}

func (a *App) quantChoiceOptions() []string {
	cs := a.quantChoices.Peek()
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Label
	}
	return out
}

func (a *App) chooseQuant(label string) (models.QuantChoice, bool) {
	for _, c := range a.quantChoices.Peek() {
		if c.Label == label {
			return c, true
		}
	}
	return models.QuantChoice{}, false
}

// fetchQuantChoices asks Hugging Face which quantizations a target has. It
// runs when the target changes; the repository listing is cached in memory.
func (a *App) fetchQuantChoices() {
	target, ok := a.quantTargetURL(a.quantTarget.Peek())
	if !ok {
		return
	}
	endpoint, repo, revision, file, ok := models.ParseHFURL(target.URL)
	if !ok {
		a.quantStatus.Set(locales.ErrorPrefix("无法解析模型地址 " + target.URL))
		return
	}
	a.quantStatus.Set(locales.FetchingQuants())
	a.quantChoices.Set(nil)
	a.quantChoice.Set("")

	go func() {
		cacheKey := repo + "@" + revision
		a.hfMu.Lock()
		files, cached := a.hfCache[cacheKey]
		a.hfMu.Unlock()
		if !cached {
			var err error
			files, err = models.ListRepoFiles(context.Background(), endpoint, repo, revision)
			if err != nil {
				a.quantStatus.Set(locales.ErrorPrefix(err.Error()))
				return
			}
			a.hfMu.Lock()
			a.hfCache[cacheKey] = files
			a.hfMu.Unlock()
		}
		choices := models.QuantChoices(files, file)
		a.quantChoices.Set(choices)
		if len(choices) == 0 {
			a.quantStatus.Set(locales.NoQuantChoices())
			return
		}
		// Keep the registry's own file chosen when it has a level.
		a.quantChoice.Set(choices[0].Label)
		for _, c := range choices {
			for _, f := range c.Files {
				if f.Path == file {
					a.quantChoice.Set(c.Label)
				}
			}
		}
		a.quantStatus.Set("")
	}()
}

// downloadQuant downloads the chosen quantization of the chosen target,
// verifying its sha256 from Hugging Face's LFS metadata.
func (a *App) downloadQuant() {
	if a.downloading.Peek() {
		return
	}
	target, ok := a.quantTargetURL(a.quantTarget.Peek())
	if !ok {
		a.downloadStatus.Set(locales.ErrorPrefix("未选择模型"))
		return
	}
	choice, ok := a.chooseQuant(a.quantChoice.Peek())
	if !ok {
		a.downloadStatus.Set(locales.ErrorPrefix("未选择量化等级"))
		return
	}
	endpoint, repo, revision, _, ok := models.ParseHFURL(target.URL)
	if !ok {
		a.downloadStatus.Set(locales.ErrorPrefix("无法解析模型地址 " + target.URL))
		return
	}

	a.downloading.Set(true)
	a.downloadProgress.Set(0)
	a.downloadStatus.Set(locales.Downloading())
	go func() {
		defer a.downloading.Set(false)
		count := len(choice.Files)
		for i, f := range choice.Files {
			url := models.ResolveURL(endpoint, repo, revision, f.Path)
			dest := filepath.Join(a.modelDir.Peek(), path.Base(f.Path))
			idx := i
			_, err := models.DownloadTo(context.Background(), url, dest, models.DownloadOptions{
				SHA256: f.SHA256,
				Progress: func(done, total int64) {
					if total > 0 {
						a.downloadProgress.Set((float64(idx) + float64(done)/float64(total)) / float64(count))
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

// quantSection is the model / quantization / download row of the models page.
func (a *App) quantSection() {
	ui.Row().Style(rowStyle).Children(func() {
		ui.Text(locales.QuantLevel())
		ui.Select(a.quantTarget, a.quantTargetOptions).Style(s.Width(160))
		ui.Select(a.quantChoice, a.quantChoiceOptions).Style(s.Width(120))
		ui.Button(locales.Download()).OnClick(a.downloadQuant).Disabled(a.downloading)
		ui.Text(a.quantStatus).Style(mutedStyle)
	})
}
