package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// prefs is what the app keeps between runs.
type prefs struct {
	Threads        float64 `json:"threads"`
	UseGPU         bool    `json:"use_gpu"`
	FlashAttention bool    `json:"flash_attention"`
	GPULayers      float64 `json:"gpu_layers"`

	Language string `json:"language"` // a label of languageChoices

	VADOn          bool    `json:"vad_on"`
	VADModel       string  `json:"vad_model"`
	VADThreshold   float64 `json:"vad_threshold"`
	VADMinSpeech   float64 `json:"vad_min_speech_ms"`
	VADMinSilence  float64 `json:"vad_min_silence_ms"`
	VADSpeechPad   float64 `json:"vad_speech_pad_ms"`
	AutoChunk      bool    `json:"auto_chunk"`
	Hotwords       string  `json:"hotwords"`
	AlignOffsetSec float64 `json:"align_offset_seconds"`
	Denoise        bool    `json:"denoise"`

	Appearance string `json:"appearance"`  // system | light | dark
	FontFamily string `json:"font_family"` // "" is the system font
	FontPath   string `json:"font_path"`

	FFmpegPath  string `json:"ffmpeg_path"`
	FFprobePath string `json:"ffprobe_path"`

	WatermarkOn       bool    `json:"watermark_on"`
	WatermarkPath     string  `json:"watermark_path"`
	WatermarkPosition string  `json:"watermark_position"`
	WatermarkOpacity  float64 `json:"watermark_opacity"`
	WatermarkMargin   float64 `json:"watermark_margin"`
}

func defaultPrefs() prefs {
	return prefs{
		Threads:        4,
		UseGPU:         true,
		FlashAttention: true,
		GPULayers:      -1,
		VADOn:          true,
		VADModel:       "Silero V6.3",
		VADThreshold:   0.5,
		VADMinSpeech:   250,
		VADMinSilence:  100,
		VADSpeechPad:   30,
		AutoChunk:      true,
		Appearance:     "system",
	}
}

func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "levelution", "settings.json")
}

// loadPrefs reads the saved settings, keeping defaults for what is missing.
func loadPrefs() prefs {
	p := defaultPrefs()
	path := settingsPath()
	if path == "" {
		return p
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return p
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return defaultPrefs()
	}
	return p
}

func savePrefs(p prefs) error {
	path := settingsPath()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// scheduleSave writes the settings after a quiet moment, so dragging a slider
// does not hit the disk on every step.
func (a *App) scheduleSave(p prefs) {
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	if a.saveTimer != nil {
		a.saveTimer.Stop()
	}
	a.saveTimer = time.AfterFunc(400*time.Millisecond, func() { savePrefs(p) })
}

// SaveNow writes the settings at once, as the app quits.
func (a *App) SaveNow() {
	a.saveMu.Lock()
	if a.saveTimer != nil {
		a.saveTimer.Stop()
		a.saveTimer = nil
	}
	a.saveMu.Unlock()
	savePrefs(a.prefsSnapshot(false))
}

// prefsSnapshot reads the state; tracked makes it subscribe the effect that
// saves the settings as they change.
func (a *App) prefsSnapshot(tracked bool) prefs {
	var p prefs
	if tracked {
		p = prefs{
			Threads:           a.threads.Get(),
			UseGPU:            a.useGPU.Get(),
			FlashAttention:    a.flashAttn.Get(),
			GPULayers:         a.gpuLayers.Get(),
			Language:          a.language.Get(),
			VADOn:             a.vadOn.Get(),
			VADModel:          a.vadModel.Get(),
			VADThreshold:      a.vadThreshold.Get(),
			VADMinSpeech:      a.vadMinSpeech.Get(),
			VADMinSilence:     a.vadMinSilence.Get(),
			VADSpeechPad:      a.vadPad.Get(),
			AutoChunk:         a.autoChunk.Get(),
			Hotwords:          a.hotwords.Get(),
			AlignOffsetSec:    a.alignOffset.Get(),
			Denoise:           a.denoise.Get(),
			Appearance:        appearanceCode(a.appearance.Get()),
			FontFamily:        fontFamilyOf(a.fontChoice.Get()),
			FontPath:          a.fontPath.Get(),
			FFmpegPath:        a.ffmpegPath.Get(),
			FFprobePath:       a.ffprobePath.Get(),
			WatermarkOn:       a.wmOn.Get(),
			WatermarkPath:     a.wmPath.Get(),
			WatermarkPosition: wmPositionCode(a.wmPosition.Get()),
			WatermarkOpacity:  a.wmOpacity.Get(),
			WatermarkMargin:   a.wmMargin.Get(),
		}
		return p
	}
	return prefs{
		Threads:           a.threads.Peek(),
		UseGPU:            a.useGPU.Peek(),
		FlashAttention:    a.flashAttn.Peek(),
		GPULayers:         a.gpuLayers.Peek(),
		Language:          a.language.Peek(),
		VADOn:             a.vadOn.Peek(),
		VADModel:          a.vadModel.Peek(),
		VADThreshold:      a.vadThreshold.Peek(),
		VADMinSpeech:      a.vadMinSpeech.Peek(),
		VADMinSilence:     a.vadMinSilence.Peek(),
		VADSpeechPad:      a.vadPad.Peek(),
		AutoChunk:         a.autoChunk.Peek(),
		Hotwords:          a.hotwords.Peek(),
		AlignOffsetSec:    a.alignOffset.Peek(),
		Denoise:           a.denoise.Peek(),
		Appearance:        appearanceCode(a.appearance.Peek()),
		FontFamily:        fontFamilyOf(a.fontChoice.Peek()),
		FontPath:          a.fontPath.Peek(),
		FFmpegPath:        a.ffmpegPath.Peek(),
		FFprobePath:       a.ffprobePath.Peek(),
		WatermarkOn:       a.wmOn.Peek(),
		WatermarkPath:     a.wmPath.Peek(),
		WatermarkPosition: wmPositionCode(a.wmPosition.Peek()),
		WatermarkOpacity:  a.wmOpacity.Peek(),
		WatermarkMargin:   a.wmMargin.Peek(),
	}
}
