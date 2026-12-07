package app

import (
	"bytes"
	"context"
	"os"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/audio"
	"levelution/locales"
	"levelution/media"
)

// audioFilters is the preprocessing chain, nil when off or empty.
func (a *App) audioFilters() *media.AudioFilters {
	if !a.afOn.Peek() {
		return nil
	}
	f := media.AudioFilters{
		TrimSilence: a.afTrim.Peek(),
		HighPassHz:  a.afHighPass.Peek(),
		Denoise:     a.afDenoise.Peek(),
		Compressor:  a.afComp.Peek(),
		Limiter:     a.afLimit.Peek(),
		Loudnorm:    a.afLoudnorm.Peek(),
		VolumeDB:    a.afVolume.Peek(),
		FadeIn:      time.Duration(a.afFadeIn.Peek() * float64(time.Second)),
		FadeOut:     time.Duration(a.afFadeOut.Peek() * float64(time.Second)),
	}
	if a.afEQ.Peek() {
		f.EQ = &media.EQ{
			Frequency: a.afEQFreq.Peek(),
			Width:     a.afEQWidth.Peek(),
			GainDB:    a.afEQGain.Peek(),
		}
	}
	if f.Empty() {
		return nil
	}
	return &f
}

// applyAudioFilters runs the chain over 16 kHz mono samples with ffmpeg,
// returning the input unchanged when it is off or fails.
func (a *App) applyAudioFilters(samples []float32) []float32 {
	filters := a.audioFilters()
	if filters == nil || len(samples) == 0 {
		return samples
	}
	tool := a.mediaTool()
	if !tool.Available() {
		a.status.Set(locales.ErrorPrefix(locales.MediaToolsMissing()))
		return samples
	}
	in, err := os.CreateTemp("", "levelution-fx-*.wav")
	if err != nil {
		a.status.Set(locales.ErrorPrefix(err.Error()))
		return samples
	}
	in.Close()
	defer os.Remove(in.Name())
	out := in.Name() + "-out.wav"
	defer os.Remove(out)

	var buf bytes.Buffer
	if err := audio.EncodeWAV(&buf, samples, audio.TargetRate); err != nil {
		a.status.Set(locales.ErrorPrefix(err.Error()))
		return samples
	}
	if err := os.WriteFile(in.Name(), buf.Bytes(), 0o644); err != nil {
		a.status.Set(locales.ErrorPrefix(err.Error()))
		return samples
	}
	a.status.Set(locales.ApplyingEffects())
	if err := tool.ApplyAudio(context.Background(), in.Name(), out, *filters, nil); err != nil {
		a.status.Set(locales.ErrorPrefix(err.Error()))
		return samples
	}
	clip, err := audio.DecodeFile(out)
	if err != nil {
		a.status.Set(locales.ErrorPrefix(err.Error()))
		return samples
	}
	return audio.Resample(clip.Mono(), clip.SourceRate, audio.TargetRate)
}

// audioEffectsSection binds the preprocessing chain controls.
func (a *App) audioEffectsSection() {
	ui.Collapsible(locales.AudioEffects(), a.afOpen, func() {
		ui.Row().Style(rowStyle).Children(func() {
			ui.Switch(a.afOn, locales.EnableEffects())
			ui.Switch(a.afTrim, locales.TrimSilence())
			ui.Text(locales.HighPass())
			ui.Slider(a.afHighPass, 0, 300).Style(s.Width(120))
			ui.Textf("%.0f", a.afHighPass)
			ui.Switch(a.afDenoise, locales.SpectralDenoise())
			ui.Switch(a.afLoudnorm, locales.Loudnorm())
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Switch(a.afComp, locales.Compressor())
			ui.Switch(a.afLimit, locales.Limiter())
			ui.Text(locales.VolumeDB())
			ui.Slider(a.afVolume, -24, 24).Style(s.Width(140))
			ui.Textf("%.1f", a.afVolume)
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Switch(a.afEQ, locales.Equalizer())
			ui.Text(locales.EqFreq())
			ui.Slider(a.afEQFreq, 100, 8000).Style(s.Width(120))
			ui.Textf("%.0f", a.afEQFreq)
			ui.Text(locales.EqWidth())
			ui.Slider(a.afEQWidth, 0.5, 4).Style(s.Width(90))
			ui.Textf("%.1f", a.afEQWidth)
			ui.Text(locales.EqGain())
			ui.Slider(a.afEQGain, -12, 12).Style(s.Width(90))
			ui.Textf("%.1f", a.afEQGain)
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.FadeIn())
			ui.Slider(a.afFadeIn, 0, 10).Style(s.Width(110))
			ui.Textf("%.1f", a.afFadeIn)
			ui.Text(locales.FadeOut())
			ui.Slider(a.afFadeOut, 0, 10).Style(s.Width(110))
			ui.Textf("%.1f", a.afFadeOut)
		})
	})
}
