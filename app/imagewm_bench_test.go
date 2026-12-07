package app

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/kirklin/go-blind-watermark/bwm"
)

// benchImage fills a w x h image with a gradient and a bit of pattern.
func benchImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: uint8(x ^ y), A: 255})
		}
	}
	return img
}

// BenchmarkImageWatermark measures embedding and extraction of a short text.
func BenchmarkImageWatermark(b *testing.B) {
	bits := bwm.TextToBits(strings.Repeat("levelution", 4))
	for _, size := range []struct {
		name string
		w, h int
	}{{"720p", 1280, 720}, {"1080p", 1920, 1080}} {
		img := benchImage(size.w, size.h)
		wm := bwm.New(1, 1)
		b.Run(size.name+"/embed", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if _, err := wm.Embed(img, bits); err != nil {
					b.Fatal(err)
				}
			}
		})
		marked, err := wm.Embed(img, bits)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(size.name+"/extract", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if _, err := wm.Extract(marked, len(bits)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
