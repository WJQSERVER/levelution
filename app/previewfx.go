package app

import "github.com/egoist/mygo/ui/shader"

// previewEffectShader draws the video effects over the monitor's picture in
// one GPU pass, mirroring the order of the export chain: rotation, flips,
// eq, blur, unsharp and denoise. blur, sharpen and denoise are
// approximations of ffmpeg's filters, from a 3×3 neighbourhood.
const previewEffectShader = `package main

var Rotate float
var FlipH float
var FlipV float
var Brightness float
var Contrast float
var Saturation float
var Blur float
var Sharpen float
var Denoise float

func unpremul(c vec4) vec3 {
	if c.a <= 0.0 {
		return vec3(0.0, 0.0, 0.0)
	}
	return c.rgb / c.a
}

func premul(rgb vec3, a float) vec4 {
	return vec4(clamp(rgb, vec3(0.0, 0.0, 0.0), vec3(1.0, 1.0, 1.0)) * a, a)
}

func sourcePos(pos vec2) vec2 {
	size := rectSize()
	c := size * 0.5
	q := pos - c
	if Rotate != 0.0 {
		rad := Rotate * 3.14159265358979 / 180.0
		ca := cos(rad)
		sa := sin(rad)
		q = vec2(q.x*ca-q.y*sa, q.x*sa+q.y*ca)
	}
	p := c + q
	if FlipH > 0.5 {
		p.x = size.x - p.x
	}
	if FlipV > 0.5 {
		p.y = size.y - p.y
	}
	return p
}

func adjust(rgb vec3) vec3 {
	r := rgb + vec3(Brightness, Brightness, Brightness)
	r = (r - vec3(0.5, 0.5, 0.5)) * Contrast + vec3(0.5, 0.5, 0.5)
	l := dot(r, vec3(0.299, 0.587, 0.114))
	r = mix(vec3(l, l, l), r, Saturation)
	return clamp(r, vec3(0.0, 0.0, 0.0), vec3(1.0, 1.0, 1.0))
}

func LayerEffect(pos vec2) vec4 {
	p := sourcePos(pos)
	c := layerAt(p)
	a := c.a
	rgb := unpremul(c)
	if Blur > 0.0 || Sharpen > 0.0 || Denoise > 0.0 {
		sum := vec3(0.0, 0.0, 0.0)
		wa := 0.0
		for y := -1; y <= 1; y++ {
			for x := -1; x <= 1; x++ {
				n := layerAt(p + vec2(float(x), float(y)))
				sum = sum + unpremul(n) * n.a
				wa = wa + n.a
			}
		}
		avg := vec3(0.0, 0.0, 0.0)
		if wa > 0.0 {
			avg = sum / wa
		}
		if Blur > 0.0 {
			rgb = mix(rgb, avg, Blur)
		}
		if Denoise > 0.0 {
			rgb = mix(rgb, avg, 0.6)
		}
		if Sharpen > 0.0 {
			rgb = rgb + (rgb - avg) * Sharpen
		}
	}
	return premul(adjust(rgb), a)
}
`

// previewUniforms are the shader's variables, looked up once.
type previewUniforms struct {
	rotate, flipH, flipV, brightness, contrast, saturation, blur, sharpen, denoise shader.Uniform
}

// previewFXState is what the preview's effect depends on, for a watch.
type previewFXState struct {
	rotate                           float64
	flipH, flipV                     bool
	brightness, contrast, saturation float64
	blur, sharpen                    float64
	denoise                          bool
}

// ensurePreviewShader compiles the effect shader the first time the monitor
// shows it.
func (a *App) ensurePreviewShader() {
	if a.previewShader != nil {
		return
	}
	sh := shader.MustCompile(previewEffectShader)
	a.previewShader = sh
	a.previewValues = sh.NewValues()
	a.previewUniforms = previewUniforms{
		rotate:     sh.Uniform("Rotate"),
		flipH:      sh.Uniform("FlipH"),
		flipV:      sh.Uniform("FlipV"),
		brightness: sh.Uniform("Brightness"),
		contrast:   sh.Uniform("Contrast"),
		saturation: sh.Uniform("Saturation"),
		blur:       sh.Uniform("Blur"),
		sharpen:    sh.Uniform("Sharpen"),
		denoise:    sh.Uniform("Denoise"),
	}
}

// previewFX reads the effect controls.
func (a *App) previewFX() previewFXState {
	sat := a.veSaturation.Get()
	if sat == 0 {
		// The export's eq treats 0 as neutral.
		sat = 1
	}
	return previewFXState{
		rotate:     float64(rotateTurns(a.veRotate.Get())) * 90,
		flipH:      a.veFlipH.Get(),
		flipV:      a.veFlipV.Get(),
		brightness: a.veBrightness.Get(),
		contrast:   a.veContrast.Get(),
		saturation: sat,
		blur:       a.veBlur.Get(),
		sharpen:    a.veSharpen.Get(),
		denoise:    a.veDenoise.Get(),
	}
}

// setPreviewFX writes a state into the shader's uniforms.
func (a *App) setPreviewFX(st previewFXState) {
	v := a.previewValues
	u := a.previewUniforms
	v.Float(u.rotate, float32(st.rotate))
	if st.flipH {
		v.Float(u.flipH, 1)
	} else {
		v.Float(u.flipH, 0)
	}
	if st.flipV {
		v.Float(u.flipV, 1)
	} else {
		v.Float(u.flipV, 0)
	}
	v.Float(u.brightness, float32(st.brightness))
	v.Float(u.contrast, float32(st.contrast))
	v.Float(u.saturation, float32(st.saturation))
	b := st.blur / 3
	if b > 1 {
		b = 1
	}
	v.Float(u.blur, float32(b))
	v.Float(u.sharpen, float32(st.sharpen))
	if st.denoise {
		v.Float(u.denoise, 1)
	} else {
		v.Float(u.denoise, 0)
	}
}

// previewEffectsActive reports whether any video effect would change the
// picture, from the controls.
func (a *App) previewEffectsActive() bool {
	sat := a.veSaturation.Get()
	return rotateTurns(a.veRotate.Get()) != 0 || a.veFlipH.Get() || a.veFlipV.Get() ||
		a.veBrightness.Get() != 0 || a.veContrast.Get() != 1 ||
		(sat != 1 && sat != 0) ||
		a.veBlur.Get() > 0 || a.veSharpen.Get() > 0 || a.veDenoise.Get()
}

// previewFade is the opacity of the video at the playhead from the fade in
// and out, as the export applies them to each clip.
func (a *App) previewFade() float64 {
	clips := a.editClips.Peek()
	idx := compositeIndexAt(clips, a.playhead.Get())
	if idx < 0 {
		return 1
	}
	c := clips[idx]
	local := a.playhead.Get() - c.Start
	opacity := 1.0
	if in := a.veFadeIn.Get(); in > 0 && local < in {
		opacity = local / in
	}
	if out := a.veFadeOut.Get(); out > 0 {
		if remain := c.length() - local; remain < out {
			if o := remain / out; o < opacity {
				opacity = o
			}
		}
	}
	if opacity < 0 {
		return 0
	}
	if opacity > 1 {
		return 1
	}
	return opacity
}
