package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"levelution/crispasr"
	"levelution/locales"
	"levelution/models"
)

// VADModel is a voice-activity-detection model the app can download and use.
type VADModel struct {
	Label    string
	Filename string
	URL      string
}

// vadModelList mirrors the VAD models the CrispASR CLI resolves, with the
// same pinned URLs (examples/cli/crispasr_vad_cli.cpp).
var vadModelList = []VADModel{
	{
		Label:    "Silero V6.3",
		Filename: "ggml-silero-v6.3.0.bin",
		URL: "https://huggingface.co/cstr/silero-vad-GGUF/resolve/baa429e63d02402131ff3ed4369e9b40d4981627/" +
			"ggml-silero-v6.3.0.bin",
	},
	{
		Label:    "FireRedVAD",
		Filename: "firered-vad.gguf",
		URL:      "https://huggingface.co/cstr/firered-vad-GGUF/resolve/main/firered-vad.gguf",
	},
}

func (a *App) vadModelOptions() []string {
	out := make([]string, len(vadModelList))
	for i, m := range vadModelList {
		out[i] = m.Label
	}
	return out
}

func findVAD(label string) (VADModel, bool) {
	for _, m := range vadModelList {
		if m.Label == label {
			return m, true
		}
	}
	return VADModel{}, false
}

func isVADFile(name string) bool {
	for _, m := range vadModelList {
		if strings.EqualFold(m.Filename, name) {
			return true
		}
	}
	n := strings.ToLower(name)
	return strings.Contains(n, "vad") && !strings.Contains(n, "asr")
}

func (a *App) vadPresent(m VADModel) bool {
	for _, f := range a.models.Get() {
		if strings.EqualFold(f.Name, m.Filename) {
			return true
		}
	}
	return false
}

func (a *App) vadOptions() crispasr.VADOptions {
	return crispasr.VADOptions{
		Threshold:            float32(a.vadThreshold.Peek()),
		MinSpeechDurationMS:  int32(a.vadMinSpeech.Peek()),
		MinSilenceDurationMS: int32(a.vadMinSilence.Peek()),
		SpeechPadMS:          int32(a.vadPad.Peek()),
		ChunkSeconds:         30,
		NThreads:             int32(a.threadsValue()),
	}
}

// downloadVAD downloads one VAD model from the models page.
func (a *App) downloadVAD(m VADModel) {
	if a.downloading.Peek() {
		return
	}
	a.downloading.Set(true)
	a.downloadProgress.Set(0)
	a.downloadStatus.Set(locales.Downloading())
	dest := filepath.Join(a.modelDir.Peek(), m.Filename)
	go func() {
		defer a.downloading.Set(false)
		_, err := models.DownloadTo(context.Background(), m.URL, dest, models.DownloadOptions{
			SHA256: a.hfSHA256(m.URL),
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

// ensureVADModel returns the path of a VAD model, downloading it when it is
// not in the model directory yet. It blocks: call it from a worker goroutine.
func (a *App) ensureVADModel(label string) (string, error) {
	m, ok := findVAD(label)
	if !ok {
		return "", fmt.Errorf("unknown VAD model %q", label)
	}
	dest := filepath.Join(a.modelDir.Peek(), m.Filename)
	if _, err := os.Stat(dest); err == nil {
		return dest, nil
	}
	a.downloadStatus.Set(locales.Downloading())
	_, err := models.DownloadTo(context.Background(), m.URL, dest, models.DownloadOptions{
		SHA256: a.hfSHA256(m.URL),
		Progress: func(done, total int64) {
			if total > 0 {
				a.downloadProgress.Set(float64(done) / float64(total))
			}
		},
	})
	if err != nil {
		return "", err
	}
	a.downloadProgress.Set(1)
	a.scanModels()
	return dest, nil
}
