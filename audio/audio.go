// Package audio decodes audio files into mono float32 samples and resamples
// them to the 16 kHz rate the ASR models take.
package audio

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hajimehoshi/go-mp3"
	"github.com/jfreymuth/oggvorbis"
	"github.com/mewkiz/flac"
)

// TargetRate is the sample rate the ASR models expect.
const TargetRate = 16000

// Clip is decoded audio: interleaved float32 samples in [-1, 1].
type Clip struct {
	Samples    []float32
	SourceRate int
	Channels   int
}

// Duration is the clip's length.
func (c *Clip) Duration() time.Duration {
	if c.SourceRate <= 0 || c.Channels <= 0 {
		return 0
	}
	frames := len(c.Samples) / c.Channels
	return time.Duration(float64(frames) / float64(c.SourceRate) * float64(time.Second))
}

// Mono mixes the clip's channels down to one.
func (c *Clip) Mono() []float32 {
	if c.Channels <= 1 {
		out := make([]float32, len(c.Samples))
		copy(out, c.Samples)
		return out
	}
	n := len(c.Samples) / c.Channels
	out := make([]float32, n)
	scale := 1 / float32(c.Channels)
	for i := 0; i < n; i++ {
		var sum float32
		for ch := 0; ch < c.Channels; ch++ {
			sum += c.Samples[i*c.Channels+ch]
		}
		out[i] = sum * scale
	}
	return out
}

// SupportedExt reports whether the file extension looks decodable.
func SupportedExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav", ".wave", ".mp3", ".flac", ".ogg", ".oga":
		return true
	}
	return false
}

// DecodeFile reads an audio file into a Clip at its source rate.
func DecodeFile(path string) (*Clip, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".wav", ".wave":
		return decodeWAV(f)
	case ".mp3":
		d, err := mp3.NewDecoder(f)
		if err != nil {
			return nil, err
		}
		// go-mp3 always yields 16-bit little-endian stereo.
		raw := make([]byte, d.Length())
		if _, err := readFull(d, raw); err != nil {
			return nil, err
		}
		samples := make([]float32, 0, len(raw)/2)
		for i := 0; i+1 < len(raw); i += 2 {
			v := int16(uint16(raw[i]) | uint16(raw[i+1])<<8)
			samples = append(samples, float32(v)/32768)
		}
		return &Clip{Samples: samples, SourceRate: d.SampleRate(), Channels: 2}, nil
	case ".flac":
		stream, err := flac.New(f)
		if err != nil {
			return nil, err
		}
		info := stream.Info
		channels := int(info.NChannels)
		bits := int(info.BitsPerSample)
		var samples []float32
		for {
			frame, err := stream.ParseNext()
			if err != nil {
				break
			}
			n := len(frame.Subframes[0].Samples)
			for i := 0; i < n; i++ {
				for ch := 0; ch < channels; ch++ {
					samples = append(samples, intToFloat(frame.Subframes[ch].Samples[i], bits))
				}
			}
		}
		return &Clip{Samples: samples, SourceRate: int(info.SampleRate), Channels: channels}, nil
	case ".ogg", ".oga":
		r, err := oggvorbis.NewReader(f)
		if err != nil {
			return nil, err
		}
		channels := r.Channels()
		var samples []float32
		buf := make([]float32, 4096*channels)
		for {
			n, err := r.Read(buf)
			samples = append(samples, buf[:n]...)
			if err != nil {
				break
			}
		}
		return &Clip{Samples: samples, SourceRate: r.SampleRate(), Channels: channels}, nil
	}
	return nil, fmt.Errorf("unsupported audio format %q", ext)
}

// DecodeFile16k decodes a file and returns mono 16 kHz samples.
func DecodeFile16k(path string) ([]float32, error) {
	clip, err := DecodeFile(path)
	if err != nil {
		return nil, err
	}
	if len(clip.Samples) == 0 {
		return nil, errors.New("audio file has no samples")
	}
	return Resample(clip.Mono(), clip.SourceRate, TargetRate), nil
}

func readFull(r interface{ Read([]byte) (int, error) }, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func intToFloat(v int32, bits int) float32 {
	switch {
	case bits <= 8:
		return float32(v) / 128
	case bits <= 16:
		return float32(v) / 32768
	case bits <= 24:
		return float32(v) / 8388608
	default:
		return float32(float64(v) / 2147483648)
	}
}

// Resample converts mono samples from srcRate to dstRate with a
// windowed-sinc kernel.
func Resample(in []float32, srcRate, dstRate int) []float32 {
	if srcRate <= 0 || dstRate <= 0 || len(in) == 0 {
		return nil
	}
	if srcRate == dstRate {
		out := make([]float32, len(in))
		copy(out, in)
		return out
	}
	ratio := float64(dstRate) / float64(srcRate)
	outLen := int(math.Round(float64(len(in)) * ratio))
	if outLen <= 0 {
		return nil
	}
	cutoff := math.Min(1, ratio)
	const taps = 32
	half := taps / 2
	out := make([]float32, outLen)
	for i := range out {
		center := float64(i) / ratio
		base := int(math.Floor(center))
		var acc, norm float64
		for k := -half + 1; k <= half; k++ {
			idx := base + k
			if idx < 0 || idx >= len(in) {
				continue
			}
			x := center - float64(idx)
			w := kernel(x, cutoff, float64(half))
			acc += float64(in[idx]) * w
			norm += w
		}
		if norm != 0 {
			acc /= norm
		}
		out[i] = float32(acc)
	}
	return out
}

func kernel(x, cutoff, half float64) float64 {
	if x < -half || x > half {
		return 0
	}
	w := 0.5 * (1 + math.Cos(math.Pi*x/half))
	v := x * cutoff
	var s float64
	if v == 0 {
		s = 1
	} else {
		s = math.Sin(math.Pi*v) / (math.Pi * v)
	}
	return cutoff * s * w
}

// Peaks reduces samples to n buckets of [min, max], for drawing a waveform.
func Peaks(samples []float32, n int) [][2]float32 {
	if n <= 0 || len(samples) == 0 {
		return nil
	}
	peaks := make([][2]float32, n)
	step := float64(len(samples)) / float64(n)
	for i := 0; i < n; i++ {
		start := int(float64(i) * step)
		end := int(float64(i+1) * step)
		if end > len(samples) {
			end = len(samples)
		}
		if start >= end {
			continue
		}
		lo, hi := samples[start], samples[start]
		for _, v := range samples[start:end] {
			if v < lo {
				lo = v
			}
			if v > hi {
				hi = v
			}
		}
		peaks[i] = [2]float32{lo, hi}
	}
	return peaks
}
