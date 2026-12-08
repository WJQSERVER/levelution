package app

import (
	"context"
	"path"
	"path/filepath"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/locales"
	"levelution/models"
)

// quantTarget is a model the user can download at a chosen quantization.
type quantTarget struct {
	Label string
	URL   string // a Hugging Face resolve URL from the registry
	Repo  string // a Hugging Face repo, for models the registry does not know
}

// resolveTarget gives the Hugging Face coordinates of a target, and the file
// the registry points at ("" for a whole-repo target).
func resolveTarget(t quantTarget) (endpoint, repo, revision, file string, ok bool) {
	if t.URL != "" {
		return models.ParseHFURL(t.URL)
	}
	if t.Repo != "" {
		return "https://huggingface.co", t.Repo, "main", "", true
	}
	return "", "", "", "", false
}

// ultraRepo hosts the Ultra aligner's quantizations and local head.
const ultraRepo = "wjqserver/Qwen3-ForcedAligner-Ultra-GGUF"

// quantTargets are the models that offer several quantizations: the registry
// entries, and the Cohere 2 repos the registry has no entries for yet.
func (a *App) quantTargets() []quantTarget {
	var out []quantTarget
	if a.engine != nil {
		lib := a.engine.Lib()
		if bundle, ok := lib.DefaultBundle("qwen3"); ok && len(bundle.Artifacts) > 0 {
			out = append(out, quantTarget{Label: "Qwen3-ASR", URL: bundle.Artifacts[0].URL})
		}
		if entry, ok := lib.Lookup("qwen3-forced-aligner"); ok {
			out = append(out, quantTarget{Label: "Qwen3 对齐器", URL: entry.URL})
		}
		if entry, ok := lib.Lookup("wav2vec2-aligner-ja"); ok {
			out = append(out, quantTarget{Label: "Wav2Vec2 (ja)", URL: entry.URL})
		}
	}
	// The Ultra aligner and its local head are not in the registry.
	out = append(out, quantTarget{Label: "Qwen3 Ultra 对齐器", Repo: ultraRepo})
	// Cohere 2 needs the cohere_v2 runtime (CrispASR v0.8.57+).
	if a.backends["cohere_v2"] {
		out = append(out,
			quantTarget{Label: "Cohere 2", Repo: "cstr/cohere-transcribe-2.0-GGUF"},
			quantTarget{Label: "Cohere 2 Nano", Repo: "cstr/cohere-transcribe-2.0-nano-GGUF"},
		)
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

func (a *App) quantTargetByLabel(label string) (quantTarget, bool) {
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
	target, ok := a.quantTargetByLabel(a.quantTarget.Peek())
	if !ok {
		return
	}
	endpoint, repo, revision, file, ok := resolveTarget(target)
	if !ok {
		a.quantStatus.Set(locales.ErrorPrefix("无法解析模型地址 " + target.Label))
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
		var choices []models.QuantChoice
		if file != "" {
			choices = models.QuantChoices(files, file)
		} else {
			choices = models.RepoQuantChoices(files)
		}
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

// hfSHA256 looks a file's sha256 up in the Hugging Face metadata, "" when it
// cannot be known. It is authoritative, unlike the ETag response headers.
func (a *App) hfSHA256(rawURL string) string {
	endpoint, repo, revision, file, ok := models.ParseHFURL(rawURL)
	if !ok {
		return ""
	}
	key := repo + "@" + revision
	a.hfMu.Lock()
	files, cached := a.hfCache[key]
	a.hfMu.Unlock()
	if !cached {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var err error
		files, err = models.ListRepoFiles(ctx, endpoint, repo, revision)
		if err != nil {
			return ""
		}
		a.hfMu.Lock()
		a.hfCache[key] = files
		a.hfMu.Unlock()
	}
	for _, f := range files {
		if f.Path == file {
			return f.SHA256
		}
	}
	return ""
}

// downloadQuant downloads the chosen quantization of the chosen target,
// verifying its sha256 from Hugging Face's LFS metadata.
func (a *App) downloadQuant() {
	if a.downloading.Peek() {
		return
	}
	target, ok := a.quantTargetByLabel(a.quantTarget.Peek())
	if !ok {
		a.downloadStatus.Set(locales.ErrorPrefix("未选择模型"))
		return
	}
	choice, ok := a.chooseQuant(a.quantChoice.Peek())
	if !ok {
		a.downloadStatus.Set(locales.ErrorPrefix("未选择量化等级"))
		return
	}
	endpoint, repo, revision, _, ok := resolveTarget(target)
	if !ok {
		a.downloadStatus.Set(locales.ErrorPrefix("无法解析模型地址 " + target.Label))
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
