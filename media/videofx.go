package media

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// VideoFilters is a video processing chain; zero values are off. The chain
// runs in a fixed, documented order: quarter turns, crop, rotate, flips, eq,
// gblur, unsharp, hqdn3d, fade in, fade out.
type VideoFilters struct {
	CropW, CropH, CropX, CropY       float64 // crop rectangle; all 0 = no crop
	Rotate90                         int     // quarter turns clockwise: 1 = 90°, 2 = 180°, 3 = 270°
	RotateDegrees                    float64 // clockwise, 0 = off
	FlipH, FlipV                     bool
	Brightness, Contrast, Saturation float64 // eq; neutral is 0, 1, 1 (0 contrast/saturation also mean 1)
	Blur                             float64 // gblur sigma, <= 0 off
	Sharpen                          float64 // unsharp amount, <= 0 off
	Denoise                          bool    // hqdn3d
	FadeIn, FadeOut                  time.Duration
}

// hasCrop reports whether the crop rectangle does anything.
func (f VideoFilters) hasCrop() bool {
	return f.CropW > 0 || f.CropH > 0 || f.CropX != 0 || f.CropY != 0
}

// eq returns the eq filter's values and whether it changes anything.
func (f VideoFilters) eq() (brightness, contrast, saturation float64, active bool) {
	contrast = f.Contrast
	if contrast == 0 {
		contrast = 1
	}
	saturation = f.Saturation
	if saturation == 0 {
		saturation = 1
	}
	return f.Brightness, contrast, saturation,
		f.Brightness != 0 || contrast != 1 || saturation != 1
}

// Empty reports whether the chain does nothing.
func (f VideoFilters) Empty() bool {
	_, _, _, eq := f.eq()
	return !f.hasCrop() && f.Rotate90%4 == 0 && f.RotateDegrees == 0 && !f.FlipH && !f.FlipV && !eq &&
		f.Blur <= 0 && f.Sharpen <= 0 && !f.Denoise && f.FadeIn <= 0 && f.FadeOut <= 0
}

// Filter is the ffmpeg -vf chain. duration is the clip's length, used to place
// the fade-out; an unknown (zero) duration skips it. It does not depend on
// anything but the filters and the duration.
func (f VideoFilters) Filter(duration time.Duration) string {
	var parts []string
	switch ((f.Rotate90 % 4) + 4) % 4 {
	case 1:
		parts = append(parts, "transpose=1") // 90° clockwise
	case 2:
		parts = append(parts, "hflip", "vflip") // 180°
	case 3:
		parts = append(parts, "transpose=2") // 270° clockwise
	}
	if f.hasCrop() {
		w, h := "iw", "ih"
		if f.CropW > 0 {
			w = fmt.Sprintf("%.0f", f.CropW)
		}
		if f.CropH > 0 {
			h = fmt.Sprintf("%.0f", f.CropH)
		}
		parts = append(parts, fmt.Sprintf("crop=%s:%s:%.0f:%.0f", w, h, f.CropX, f.CropY))
	}
	if f.RotateDegrees != 0 {
		parts = append(parts, fmt.Sprintf("rotate=%.6f", f.RotateDegrees*math.Pi/180))
	}
	if f.FlipH {
		parts = append(parts, "hflip")
	}
	if f.FlipV {
		parts = append(parts, "vflip")
	}
	if brightness, contrast, saturation, ok := f.eq(); ok {
		parts = append(parts, fmt.Sprintf("eq=brightness=%.3f:contrast=%.3f:saturation=%.3f",
			brightness, contrast, saturation))
	}
	if f.Blur > 0 {
		parts = append(parts, fmt.Sprintf("gblur=sigma=%.2f", f.Blur))
	}
	if f.Sharpen > 0 {
		parts = append(parts, fmt.Sprintf("unsharp=5:5:%.2f", f.Sharpen))
	}
	if f.Denoise {
		parts = append(parts, "hqdn3d")
	}
	if f.FadeIn > 0 {
		parts = append(parts, fmt.Sprintf("fade=t=in:st=0:d=%.3f", f.FadeIn.Seconds()))
	}
	if f.FadeOut > 0 && duration > 0 {
		st := duration.Seconds() - f.FadeOut.Seconds()
		if st < 0 {
			st = 0
		}
		parts = append(parts, fmt.Sprintf("fade=t=out:st=%.3f:d=%.3f", st, f.FadeOut.Seconds()))
	}
	return strings.Join(parts, ",")
}
