package models

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// GGUF value types (gguf.h).
const (
	ggufUint8   = 0
	ggufInt8    = 1
	ggufUint16  = 2
	ggufInt16   = 3
	ggufUint32  = 4
	ggufInt32   = 5
	ggufFloat32 = 6
	ggufBool    = 7
	ggufString  = 8
	ggufArray   = 9
	ggufUint64  = 10
	ggufInt64   = 11
	ggufFloat64 = 12
)

const ggufMagic = 0x46554747 // "GGUF"

// GGUFQuantLevel reads general.file_type from a GGUF file's metadata and
// names it ("Q4_K_M", "F16", ...). It is the authoritative level: the file
// name is only a hint. Returns "" when the file declares none.
func GGUFQuantLevel(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return ggufQuantLevel(f)
}

func ggufQuantLevel(r io.Reader) (string, error) {
	g := &ggufReader{r: bufio.NewReaderSize(r, 64<<10)}
	magic, err := g.u32()
	if err != nil {
		return "", err
	}
	if magic != ggufMagic {
		return "", errors.New("not a GGUF file")
	}
	version, err := g.u32()
	if err != nil {
		return "", err
	}
	if version < 2 || version > 3 {
		return "", fmt.Errorf("unsupported GGUF version %d", version)
	}
	if _, err := g.u64(); err != nil { // tensor count
		return "", err
	}
	nKV, err := g.u64()
	if err != nil {
		return "", err
	}
	if nKV > 1<<20 {
		return "", errors.New("implausible GGUF metadata count")
	}
	for i := uint64(0); i < nKV; i++ {
		key, err := g.str()
		if err != nil {
			return "", err
		}
		typ, err := g.u32()
		if err != nil {
			return "", err
		}
		if key == "general.file_type" {
			if typ != ggufUint32 {
				return "", fmt.Errorf("general.file_type has type %d", typ)
			}
			v, err := g.u32()
			if err != nil {
				return "", err
			}
			return fileTypeName(v), nil
		}
		if err := g.skip(typ, 0); err != nil {
			return "", err
		}
	}
	return "", nil
}

type ggufReader struct{ r *bufio.Reader }

func (g *ggufReader) u32() (uint32, error) {
	var b [4]byte
	if _, err := io.ReadFull(g.r, b[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b[:]), nil
}

func (g *ggufReader) u64() (uint64, error) {
	var b [8]byte
	if _, err := io.ReadFull(g.r, b[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(b[:]), nil
}

func (g *ggufReader) str() (string, error) {
	n, err := g.u64()
	if err != nil {
		return "", err
	}
	if n > 1<<24 {
		return "", errors.New("implausible GGUF string length")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(g.r, b); err != nil {
		return "", err
	}
	return string(b), nil
}

// skip consumes one metadata value of the given type.
func (g *ggufReader) skip(typ uint32, depth int) error {
	if depth > 4 {
		return errors.New("GGUF array nested too deeply")
	}
	switch typ {
	case ggufUint8, ggufInt8, ggufBool:
		_, err := g.r.Discard(1)
		return err
	case ggufUint16, ggufInt16:
		_, err := g.r.Discard(2)
		return err
	case ggufUint32, ggufInt32, ggufFloat32:
		_, err := g.r.Discard(4)
		return err
	case ggufUint64, ggufInt64, ggufFloat64:
		_, err := g.r.Discard(8)
		return err
	case ggufString:
		_, err := g.str()
		return err
	case ggufArray:
		elem, err := g.u32()
		if err != nil {
			return err
		}
		n, err := g.u64()
		if err != nil {
			return err
		}
		// Scalars are fixed size: skip them in one read.
		if n > 0 && elem != ggufString && elem != ggufArray {
			size := map[uint32]int64{
				ggufUint8: 1, ggufInt8: 1, ggufBool: 1,
				ggufUint16: 2, ggufInt16: 2,
				ggufUint32: 4, ggufInt32: 4, ggufFloat32: 4,
				ggufUint64: 8, ggufInt64: 8, ggufFloat64: 8,
			}[elem]
			if size == 0 {
				return fmt.Errorf("unknown GGUF array element type %d", elem)
			}
			_, err := g.r.Discard(int(size * int64(n)))
			return err
		}
		for i := uint64(0); i < n; i++ {
			if err := g.skip(elem, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("unknown GGUF value type %d", typ)
}

// fileTypeName names general.file_type the way llama.cpp's ftype enum does.
func fileTypeName(v uint32) string {
	if name, ok := fileTypeNames[v]; ok {
		return name
	}
	return fmt.Sprintf("type %d", v)
}

var fileTypeNames = map[uint32]string{
	0:  "F32",
	1:  "F16",
	2:  "Q4_0",
	3:  "Q4_1",
	7:  "Q8_0",
	8:  "Q5_0",
	9:  "Q5_1",
	10: "Q2_K",
	11: "Q3_K_S",
	12: "Q3_K_M",
	13: "Q3_K_L",
	14: "Q4_K_S",
	15: "Q4_K_M",
	16: "Q5_K_S",
	17: "Q5_K_M",
	18: "Q6_K",
	19: "IQ2_XXS",
	20: "IQ2_XS",
	21: "Q2_K_S",
	22: "IQ3_XS",
	23: "IQ3_XXS",
	24: "IQ1_S",
	25: "IQ4_NL",
	26: "IQ3_S",
	27: "IQ3_M",
	28: "IQ2_S",
	29: "IQ2_M",
	30: "IQ4_XS",
	31: "IQ1_M",
	32: "BF16",
	36: "TQ1_0",
	37: "TQ2_0",
	38: "MXFP4",
}

// normalizeQuant makes a filename hint and a GGUF-declared level comparable:
// "Q4_K_M" and "q4_k_m" are the same, "F16" and "F16" too.
func normalizeQuant(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }
