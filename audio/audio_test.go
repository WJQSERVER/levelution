package audio

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

// makeWAV builds a 16-bit PCM WAV with the given interleaved samples.
func makeWAV(t *testing.T, rate, channels int, samples []int16) []byte {
	t.Helper()
	var data bytes.Buffer
	for _, s := range samples {
		binary.Write(&data, binary.LittleEndian, s)
	}
	var b bytes.Buffer
	write := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	write(uint32(36 + data.Len()))
	b.WriteString("WAVE")
	b.WriteString("fmt ")
	write(uint32(16))
	write(uint16(1))
	write(uint16(channels))
	write(uint32(rate))
	write(uint32(rate * channels * 2))
	write(uint16(channels * 2))
	write(uint16(16))
	b.WriteString("data")
	write(uint32(data.Len()))
	b.Write(data.Bytes())
	return b.Bytes()
}

func TestDecodeWAV(t *testing.T) {
	in := []int16{0, 16384, -32768, 32767}
	clip, err := decodeWAV(bytes.NewReader(makeWAV(t, 44100, 2, in)))
	if err != nil {
		t.Fatal(err)
	}
	if clip.SourceRate != 44100 || clip.Channels != 2 {
		t.Fatalf("got rate %d channels %d", clip.SourceRate, clip.Channels)
	}
	want := []float32{0, 0.5, -1, 32767.0 / 32768}
	for i, w := range want {
		if math.Abs(float64(clip.Samples[i]-w)) > 1e-6 {
			t.Errorf("sample %d = %v, want %v", i, clip.Samples[i], w)
		}
	}
	mono := clip.Mono()
	if len(mono) != 2 {
		t.Fatalf("mono has %d samples", len(mono))
	}
	if math.Abs(float64(mono[0]-0.25)) > 1e-6 {
		t.Errorf("mono[0] = %v, want 0.25", mono[0])
	}
}

func TestResampleLengthAndDC(t *testing.T) {
	const n = 48000
	in := make([]float32, n)
	for i := range in {
		in[i] = 0.5
	}
	out := Resample(in, 48000, 16000)
	if len(out) != n/3 {
		t.Fatalf("resampled to %d samples, want %d", len(out), n/3)
	}
	for i, v := range out {
		if math.Abs(float64(v-0.5)) > 1e-3 {
			t.Fatalf("sample %d = %v, want 0.5", i, v)
		}
	}
}

func TestResampleSineFrequency(t *testing.T) {
	const srcRate = 44100
	const freq = 440.0
	in := make([]float32, srcRate)
	for i := range in {
		in[i] = float32(math.Sin(2 * math.Pi * freq * float64(i) / srcRate))
	}
	out := Resample(in, srcRate, TargetRate)
	if len(out) != TargetRate {
		t.Fatalf("got %d samples", len(out))
	}
	// Count zero crossings of the middle second: about 2*freq.
	crossings := 0
	for i := 1; i < len(out); i++ {
		if out[i-1] <= 0 && out[i] > 0 {
			crossings++
		}
	}
	if crossings < 430 || crossings > 450 {
		t.Errorf("%d positive crossings, want about %v", crossings, freq)
	}
}

func TestEncodeWAV(t *testing.T) {
	in := []float32{0, 0.5, -0.5, 1, -1}
	var b bytes.Buffer
	if err := EncodeWAV(&b, in, 16000); err != nil {
		t.Fatal(err)
	}
	clip, err := decodeWAV(&b)
	if err != nil {
		t.Fatal(err)
	}
	if clip.SourceRate != 16000 || clip.Channels != 1 || len(clip.Samples) != len(in) {
		t.Fatalf("decoded %+v", clip)
	}
	for i, v := range in {
		if d := math.Abs(float64(clip.Samples[i] - v)); d > 1e-4 {
			t.Errorf("sample %d = %v, want %v (diff %v)", i, clip.Samples[i], v, d)
		}
	}
}

func TestPeaks(t *testing.T) {
	p := Peaks([]float32{-1, 0.5, 0.25, 0.75}, 2)
	if len(p) != 2 {
		t.Fatalf("got %d buckets", len(p))
	}
	if p[0][0] != -1 || p[0][1] != 0.5 || p[1][0] != 0.25 || p[1][1] != 0.75 {
		t.Errorf("peaks = %v", p)
	}
}
