package app

import (
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/kirklin/go-blind-watermark/bwm"

	"levelution/locales"
)

// seedFromPassword turns any passphrase into a stable seed.
func seedFromPassword(pw string) int64 {
	if pw == "" {
		return 1
	}
	var h uint64 = 14695981039346656037 // FNV-1a
	for i := 0; i < len(pw); i++ {
		h ^= uint64(pw[i])
		h *= 1099511628211
	}
	return int64(h)
}

func (a *App) blindWatermark() *bwm.BlindWatermark {
	seed := seedFromPassword(a.iwPassword.Peek())
	return bwm.New(seed, seed)
}

func (a *App) pickBlindImage() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: locales.BlindWatermark(),
			Filters: []mygo.FileFilter{{
				Name:       "Image",
				Extensions: []string{"png", "jpg", "jpeg", "bmp", "gif"},
			}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.iwImage.Set(paths[0])
	}()
}

func (a *App) decodeBlindImage() (image.Image, error) {
	f, err := os.Open(a.iwImage.Peek())
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

// embedImageWatermark hides the text in the chosen image.
func (a *App) embedImageWatermark() {
	if a.iwRunning.Peek() {
		return
	}
	if a.iwImage.Peek() == "" {
		a.iwStatus.Set(locales.ErrorPrefix(locales.NoFileChosen()))
		return
	}
	text := a.iwText.Peek()
	if text == "" {
		a.iwStatus.Set(locales.ErrorPrefix(locales.WatermarkTextNeeded()))
		return
	}
	a.iwRunning.Set(true)
	a.iwStatus.Set(locales.Running())
	go func() {
		defer a.iwRunning.Set(false)
		img, err := a.decodeBlindImage()
		if err != nil {
			a.iwStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		bits := bwm.TextToBits(text)
		marked, err := a.blindWatermark().Embed(img, bits)
		if err != nil {
			a.iwStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		out, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:   locales.EmbedWatermark(),
			Filters: []mygo.FileFilter{{Name: "PNG", Extensions: []string{"png"}}},
		})
		if err != nil || out == "" {
			return
		}
		if filepath.Ext(out) == "" {
			out += ".png"
		}
		f, err := os.Create(out)
		if err != nil {
			a.iwStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		if err := png.Encode(f, marked); err != nil {
			f.Close()
			a.iwStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		if err := f.Close(); err != nil {
			a.iwStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		// Extraction needs the exact bit length.
		a.iwBitLen.Set(float64(len(bits)))
		a.iwStatus.Set(locales.ImageWmEmbedded(out, fmt.Sprintf("%d", len(bits))))
	}()
}

// extractImageWatermark reads the text back from the chosen image.
func (a *App) extractImageWatermark() {
	if a.iwRunning.Peek() {
		return
	}
	if a.iwImage.Peek() == "" {
		a.iwStatus.Set(locales.ErrorPrefix(locales.NoFileChosen()))
		return
	}
	n := int(a.iwBitLen.Peek())
	if n <= 0 {
		a.iwStatus.Set(locales.ErrorPrefix(locales.WatermarkBitsNeeded()))
		return
	}
	a.iwRunning.Set(true)
	a.iwStatus.Set(locales.Running())
	go func() {
		defer a.iwRunning.Set(false)
		img, err := a.decodeBlindImage()
		if err != nil {
			a.iwStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		bits, err := a.blindWatermark().Extract(img, n)
		if err != nil {
			a.iwStatus.Set(locales.ErrorPrefix(err.Error()))
			return
		}
		text := bwm.BitsToText(bits)
		a.iwText.Set(text)
		a.iwStatus.Set(locales.ImageWmExtracted(text))
	}()
}

// blindWatermarkSection binds the image watermark controls.
func (a *App) blindWatermarkSection() {
	ui.Collapsible(locales.BlindWatermark(), a.iwOpen, func() {
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.ImageFile())
			ui.TextInput(a.iwImage).Style(s.Grow(1))
			ui.Button(locales.ChooseFile()).OnClick(a.pickBlindImage)
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(locales.WatermarkText())
			ui.TextInput(a.iwText).Style(s.Grow(1))
			ui.Text(locales.Password())
			ui.TextInput(a.iwPassword).Style(s.Width(160))
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Button(locales.EmbedWatermark()).OnClick(a.embedImageWatermark).Disabled(a.iwRunning)
			ui.Button(locales.ExtractWatermark()).OnClick(a.extractImageWatermark).Disabled(a.iwRunning)
			ui.Text(locales.WatermarkBits())
			ui.NumberInput(a.iwBitLen, 0, 1000000, 1).Style(s.Width(110))
			ui.Text(a.iwStatus).Style(mutedStyle)
		})
	})
}
