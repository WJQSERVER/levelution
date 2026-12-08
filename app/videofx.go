package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/locales"
	"levelution/media"
)

// rotateChoices are the quarter turns offered for video rotation.
var rotateChoices = []struct {
	Label string
	Turns int
}{
	{"0°", 0},
	{"90°", 1},
	{"180°", 2},
	{"270°", 3},
}

func rotateOptions() []string {
	out := make([]string, len(rotateChoices))
	for i, c := range rotateChoices {
		out[i] = c.Label
	}
	return out
}

func rotateTurns(label string) int {
	for _, c := range rotateChoices {
		if c.Label == label {
			return c.Turns
		}
	}
	return 0
}

// videoFilters is the export's effect chain, nil when every effect is off.
func (a *App) videoFilters() *media.VideoFilters {
	f := media.VideoFilters{
		Rotate90:   rotateTurns(a.veRotate.Peek()),
		FlipH:      a.veFlipH.Peek(),
		FlipV:      a.veFlipV.Peek(),
		Brightness: a.veBrightness.Peek(),
		Contrast:   a.veContrast.Peek(),
		Saturation: a.veSaturation.Peek(),
		Blur:       a.veBlur.Peek(),
		Sharpen:    a.veSharpen.Peek(),
		Denoise:    a.veDenoise.Peek(),
		FadeIn:     time.Duration(a.veFadeIn.Peek() * float64(time.Second)),
		FadeOut:    time.Duration(a.veFadeOut.Peek() * float64(time.Second)),
	}
	if f.Empty() {
		return nil
	}
	return &f
}

// videoEffectsSection binds the video effect controls.
func (a *App) videoEffectsSection() {
	ui.Collapsible(locales.VideoEffects(), a.veOpen, func() {
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.Brightness())
			ui.Slider(a.veBrightness, -0.5, 0.5).Style(s.Width(110))
			ui.Textf("%.2f", a.veBrightness)
			ui.Text(locales.Contrast())
			ui.Slider(a.veContrast, 0.5, 2).Style(s.Width(110))
			ui.Textf("%.2f", a.veContrast)
			ui.Text(locales.Saturation())
			ui.Slider(a.veSaturation, 0, 2).Style(s.Width(110))
			ui.Textf("%.2f", a.veSaturation)
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.Blur())
			ui.Slider(a.veBlur, 0, 10).Style(s.Width(110))
			ui.Textf("%.1f", a.veBlur)
			ui.Text(locales.Sharpen())
			ui.Slider(a.veSharpen, 0, 2).Style(s.Width(110))
			ui.Textf("%.2f", a.veSharpen)
			ui.Switch(a.veDenoise, locales.VideoDenoise())
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.Rotate())
			ui.Select(a.veRotate, rotateOptions()).Style(s.Width(90))
			ui.Switch(a.veFlipH, locales.FlipH())
			ui.Switch(a.veFlipV, locales.FlipV())
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.FadeIn())
			ui.Slider(a.veFadeIn, 0, 10).Style(s.Width(110))
			ui.Textf("%.1f", a.veFadeIn)
			ui.Text(locales.FadeOut())
			ui.Slider(a.veFadeOut, 0, 10).Style(s.Width(110))
			ui.Textf("%.1f", a.veFadeOut)
		})
		ui.Text("监视器实时预览；模糊、锐化和降噪为近似效果").Style(mutedStyle)
	})
}
