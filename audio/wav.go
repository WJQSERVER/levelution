package audio

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// EncodeWAV writes mono float32 samples as 16-bit PCM WAV at rate.
func EncodeWAV(w io.Writer, samples []float32, rate int) error {
	bw := bufio.NewWriter(w)
	dataLen := len(samples) * 2
	hdr := []any{
		[4]byte{'R', 'I', 'F', 'F'}, uint32(36 + dataLen),
		[4]byte{'W', 'A', 'V', 'E'},
		[4]byte{'f', 'm', 't', ' '}, uint32(16),
		uint16(1), uint16(1), uint32(rate), uint32(rate * 2),
		uint16(2), uint16(16),
		[4]byte{'d', 'a', 't', 'a'}, uint32(dataLen),
	}
	for _, v := range hdr {
		if err := binary.Write(bw, binary.LittleEndian, v); err != nil {
			return err
		}
	}
	for _, v := range samples {
		x := math.Max(-1, math.Min(1, float64(v)))
		if err := binary.Write(bw, binary.LittleEndian, int16(math.Round(x*32767))); err != nil {
			return err
		}
	}
	return bw.Flush()
}

const (
	wavFormatPCM        = 1
	wavFormatFloat      = 3
	wavFormatExtensible = 0xFFFE
)

// decodeWAV reads a RIFF/WAVE file: PCM 8/16/24/32-bit or IEEE float 32/64.
func decodeWAV(r io.Reader) (*Clip, error) {
	br := bufio.NewReader(r)
	var head [12]byte
	if _, err := io.ReadFull(br, head[:]); err != nil {
		return nil, err
	}
	if string(head[0:4]) != "RIFF" || string(head[8:12]) != "WAVE" {
		return nil, errors.New("not a RIFF/WAVE file")
	}

	var (
		format   uint16
		channels uint16
		rate     uint32
		bits     uint16
		data     []byte
	)
	for {
		var ch [8]byte
		if _, err := io.ReadFull(br, ch[:]); err != nil {
			break
		}
		id := string(ch[0:4])
		size := binary.LittleEndian.Uint32(ch[4:8])
		switch id {
		case "fmt ":
			buf := make([]byte, size)
			if _, err := io.ReadFull(br, buf); err != nil {
				return nil, err
			}
			if len(buf) < 16 {
				return nil, errors.New("short fmt chunk")
			}
			format = binary.LittleEndian.Uint16(buf[0:2])
			channels = binary.LittleEndian.Uint16(buf[2:4])
			rate = binary.LittleEndian.Uint32(buf[4:8])
			bits = binary.LittleEndian.Uint16(buf[14:16])
			if format == wavFormatExtensible && len(buf) >= 26 {
				format = binary.LittleEndian.Uint16(buf[24:26])
			}
		case "data":
			data = make([]byte, size)
			if _, err := io.ReadFull(br, data); err != nil {
				return nil, err
			}
		default:
			if _, err := io.CopyN(io.Discard, br, int64(size)); err != nil {
				return nil, err
			}
		}
		if size%2 == 1 {
			io.CopyN(io.Discard, br, 1)
		}
	}
	if data == nil {
		return nil, errors.New("WAV file has no data chunk")
	}
	if channels == 0 || rate == 0 {
		return nil, errors.New("WAV file has no format")
	}

	bytesPer := int(bits) / 8
	if bytesPer == 0 || (format != wavFormatPCM && format != wavFormatFloat) {
		return nil, fmt.Errorf("unsupported WAV encoding (format %d, %d bits)", format, bits)
	}
	frames := len(data) / (bytesPer * int(channels))
	samples := make([]float32, 0, frames*int(channels))
	for off := 0; off+bytesPer*int(channels) <= len(data); off += bytesPer * int(channels) {
		for c := 0; c < int(channels); c++ {
			b := data[off+c*bytesPer : off+(c+1)*bytesPer]
			samples = append(samples, wavSample(b, format, bits))
		}
	}
	return &Clip{Samples: samples, SourceRate: int(rate), Channels: int(channels)}, nil
}

func wavSample(b []byte, format uint16, bits uint16) float32 {
	if format == wavFormatFloat {
		if bits == 64 {
			v := math.Float64frombits(binary.LittleEndian.Uint64(b))
			return float32(v)
		}
		return math.Float32frombits(binary.LittleEndian.Uint32(b))
	}
	switch bits {
	case 8: // unsigned
		return (float32(b[0]) - 128) / 128
	case 16:
		return float32(int16(binary.LittleEndian.Uint16(b))) / 32768
	case 24:
		v := int32(b[0]) | int32(b[1])<<8 | int32(b[2])<<16
		if v&0x800000 != 0 {
			v |= ^0xFFFFFF
		}
		return float32(v) / 8388608
	case 32:
		return float32(float64(int32(binary.LittleEndian.Uint32(b))) / 2147483648)
	}
	return 0
}
