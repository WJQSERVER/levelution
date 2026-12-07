package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/config"
	"levelution/locales"
	"levelution/media"
)

// encodePreset is a saved export configuration.
type encodePreset struct {
	Name   string              `json:"name"`
	Encode media.EncodeOptions `json:"encode"`
}

var (
	videoCodecOptions  = []string{"H.264", "H.265"}
	audioCodecOptions  = []string{"AAC", "MP3"}
	encoderPresets     = []string{"ultrafast", "veryfast", "fast", "medium", "slow", "veryslow"}
	audioBitrateOption = []string{"96k", "128k", "192k", "256k", "320k"}
	audioRateOptions   = []string{"16000", "22050", "44100", "48000"}
	channelOptions     = []string{"1", "2"}
)

// hwChoices are the decoder accelerations offered. Encoding is configured
// separately, so any of these can be paired with any encoder.
func hwChoices() []struct{ Code, Label string } {
	return []struct{ Code, Label string }{
		{"", locales.HwOff()},
		{"cuda", "CUDA"},
		{"qsv", "QSV"},
		{"vaapi", "VAAPI"},
		{"d3d11va", "D3D11VA"},
		{"vulkan", "Vulkan"},
	}
}

func hwOptions() []string {
	cs := hwChoices()
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Label
	}
	return out
}

func hwCode(label string) string {
	for _, c := range hwChoices() {
		if c.Label == label {
			return c.Code
		}
	}
	return ""
}

func hwLabel(code string) string {
	for _, c := range hwChoices() {
		if c.Code == code {
			return c.Label
		}
	}
	return hwChoices()[0].Label
}

// decodeOptions reads the decoder choice.
func (a *App) decodeOptions() media.DecodeOptions {
	return media.DecodeOptions{HWAccel: hwCode(a.decHW.Peek())}
}

func videoCodecKey(label string) string {
	if label == "H.265" {
		return "h265"
	}
	return "h264"
}

func videoCodecLabel(codec string) string {
	if codec == "h265" {
		return "H.265"
	}
	return "H.264"
}

func audioCodecKey(label string) string {
	if label == "MP3" {
		return "libmp3lame"
	}
	return "aac"
}

func audioCodecLabel(codec string) string {
	if codec == "libmp3lame" {
		return "MP3"
	}
	return "AAC"
}

func intFromLabel(label string, def int) int {
	n, err := strconv.Atoi(label)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func rateFromLabel(label string) int { return intFromLabel(label, 48000) }

// encodeOptions reads the export settings.
func (a *App) encodeOptions() media.EncodeOptions {
	return media.EncodeOptions{
		VideoCodec:    videoCodecKey(a.encVideoCodec.Peek()),
		CRF:           int(a.encCRF.Peek()),
		Preset:        a.encPreset.Peek(),
		Width:         int(a.encWidth.Peek()),
		Height:        int(a.encHeight.Peek()),
		FPS:           int(a.encFPS.Peek()),
		AudioCodec:    audioCodecKey(a.encAudioCodec.Peek()),
		AudioBitrate:  a.encAudioBitrate.Peek(),
		AudioRate:     rateFromLabel(a.encAudioRate.Peek()),
		AudioChannels: intFromLabel(a.encChannels.Peek(), 2),
	}
}

// safeFileName keeps a preset name usable as a file name.
func safeFileName(name string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_",
		"\"", "_", "<", "_", ">", "_", "|", "_")
	return strings.TrimSpace(r.Replace(name))
}

// loadPresets reads the preset files from the config directory.
func (a *App) loadPresets() {
	var list []encodePreset
	entries, err := os.ReadDir(config.PresetDir())
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			var p encodePreset
			if ok, err := config.LoadJSON(filepath.Join("presets", e.Name()), &p); ok && err == nil && p.Name != "" {
				list = append(list, p)
			}
		}
	}
	a.presets.Set(list)
	if a.presetChoice.Peek() == "" && len(list) > 0 {
		a.presetChoice.Set(list[0].Name)
	}
}

func (a *App) presetOptions() []string {
	ps := a.presets.Peek()
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Name
	}
	return out
}

func (a *App) presetByName(name string) (encodePreset, bool) {
	for _, p := range a.presets.Peek() {
		if p.Name == name {
			return p, true
		}
	}
	return encodePreset{}, false
}

// applyPreset loads a preset into the export controls.
func (a *App) applyPreset(name string) {
	p, ok := a.presetByName(name)
	if !ok {
		return
	}
	e := p.Encode
	a.encVideoCodec.Set(videoCodecLabel(e.VideoCodec))
	crf := e.CRF
	if crf <= 0 {
		crf = 20
	}
	a.encCRF.Set(float64(crf))
	preset := e.Preset
	if preset == "" {
		preset = "veryfast"
	}
	a.encPreset.Set(preset)
	a.encWidth.Set(float64(e.Width))
	a.encHeight.Set(float64(e.Height))
	a.encFPS.Set(float64(e.FPS))
	a.encAudioCodec.Set(audioCodecLabel(e.AudioCodec))
	bitrate := e.AudioBitrate
	if bitrate == "" {
		bitrate = "192k"
	}
	a.encAudioBitrate.Set(bitrate)
	rate := e.AudioRate
	if rate <= 0 {
		rate = 48000
	}
	a.encAudioRate.Set(strconv.Itoa(rate))
	ch := e.AudioChannels
	if ch <= 0 {
		ch = 2
	}
	a.encChannels.Set(strconv.Itoa(ch))
	a.presetStatus.Set(locales.PresetApplied(name))
}

// savePreset writes the current controls as a named preset.
func (a *App) savePreset() {
	name := strings.TrimSpace(a.presetName.Peek())
	if name == "" {
		a.presetStatus.Set(locales.ErrorPrefix(locales.PresetNameNeeded()))
		return
	}
	p := encodePreset{Name: name, Encode: a.encodeOptions()}
	if err := config.SaveJSON(filepath.Join("presets", safeFileName(name)+".json"), p); err != nil {
		a.presetStatus.Set(locales.ErrorPrefix(err.Error()))
		return
	}
	a.loadPresets()
	a.presetChoice.Set(name)
	a.presetStatus.Set(locales.PresetSaved(name))
}

func (a *App) deletePreset() {
	name := a.presetChoice.Peek()
	if name == "" {
		return
	}
	if err := os.Remove(config.Path("presets", safeFileName(name)+".json")); err != nil && !os.IsNotExist(err) {
		a.presetStatus.Set(locales.ErrorPrefix(err.Error()))
		return
	}
	a.presetChoice.Set("")
	a.loadPresets()
	a.presetStatus.Set(locales.PresetDeleted(name))
}

// encodeSection binds the export encoding controls and presets.
func (a *App) encodeSection() {
	ui.Collapsible(locales.EncodeSettings(), a.encOpen, func() {
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.VideoCodec())
			ui.Select(a.encVideoCodec, videoCodecOptions).Style(s.Width(100))
			ui.Text("CRF")
			ui.Slider(a.encCRF, 0, 51).Style(s.Width(140))
			ui.Textf("%.0f", a.encCRF)
			ui.Text(locales.EncoderPreset())
			ui.Select(a.encPreset, encoderPresets).Style(s.Width(110))
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.DecodeAccel())
			ui.Select(a.decHW, hwOptions()).Style(s.Width(110))
			ui.Text(locales.DecodeHint()).Style(mutedStyle)
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.Resolution())
			ui.NumberInput(a.encWidth, 0, 7680, 2).Style(s.Width(90))
			ui.Text("×")
			ui.NumberInput(a.encHeight, 0, 4320, 2).Style(s.Width(90))
			ui.Text(locales.FrameRate())
			ui.NumberInput(a.encFPS, 0, 240, 1).Style(s.Width(80))
			ui.Text(locales.HintAutoZero()).Style(mutedStyle)
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.AudioCodec())
			ui.Select(a.encAudioCodec, audioCodecOptions).Style(s.Width(90))
			ui.Text(locales.AudioBitrate())
			ui.Select(a.encAudioBitrate, audioBitrateOption).Style(s.Width(90))
			ui.Text(locales.AudioRate())
			ui.Select(a.encAudioRate, audioRateOptions).Style(s.Width(100))
			ui.Text(locales.Channels())
			ui.Select(a.encChannels, channelOptions).Style(s.Width(70))
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.Preset())
			ui.Select(a.presetChoice, a.presetOptions).Style(s.Width(160))
			ui.Button(locales.ApplyPreset()).OnClick(func() { a.applyPreset(a.presetChoice.Peek()) })
			ui.Button(locales.DeletePreset()).OnClick(a.deletePreset)
			ui.TextInput(a.presetName).Placeholder(locales.PresetName()).Style(s.Width(160))
			ui.Button(locales.SavePreset()).OnClick(a.savePreset)
			ui.Text(a.presetStatus).Style(mutedStyle)
		})
	})
}
