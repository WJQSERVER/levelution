package models

import (
	"bytes"
	"encoding/binary"
	"testing"
)

type ggufBuilder struct{ bytes.Buffer }

func (b *ggufBuilder) u32(v uint32) { binary.Write(&b.Buffer, binary.LittleEndian, v) }
func (b *ggufBuilder) u64(v uint64) { binary.Write(&b.Buffer, binary.LittleEndian, v) }
func (b *ggufBuilder) str(s string) {
	b.u64(uint64(len(s)))
	b.WriteString(s)
}

func (b *ggufBuilder) header(nKV uint64) {
	b.WriteString("GGUF")
	b.u32(3)
	b.u64(0) // tensors
	b.u64(nKV)
}

func TestGGUFQuantLevel(t *testing.T) {
	var b ggufBuilder
	b.header(2)
	b.str("general.architecture")
	b.u32(ggufString)
	b.str("qwen3")
	b.str("general.file_type")
	b.u32(ggufUint32)
	b.u32(15)

	got, err := ggufQuantLevel(&b.Buffer)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Q4_K_M" {
		t.Errorf("quant = %q, want Q4_K_M", got)
	}
}

func TestGGUFQuantLevelSkipsArray(t *testing.T) {
	var b ggufBuilder
	b.header(2)
	b.str("tokenizer.ggml.tokens")
	b.u32(ggufArray)
	b.u32(ggufString)
	b.u64(2)
	b.str("a")
	b.str("b")
	b.str("general.file_type")
	b.u32(ggufUint32)
	b.u32(1)

	got, err := ggufQuantLevel(&b.Buffer)
	if err != nil {
		t.Fatal(err)
	}
	if got != "F16" {
		t.Errorf("quant = %q, want F16", got)
	}
}

func TestGGUFQuantLevelMissing(t *testing.T) {
	var b ggufBuilder
	b.header(1)
	b.str("general.architecture")
	b.u32(ggufString)
	b.str("qwen3")

	got, err := ggufQuantLevel(&b.Buffer)
	if err != nil || got != "" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestGGUFQuantLevelInvalid(t *testing.T) {
	if _, err := ggufQuantLevel(bytes.NewReader([]byte("not a gguf file at all"))); err == nil {
		t.Error("garbage did not fail")
	}
	var b ggufBuilder
	b.header(1)
	b.str("general.file_type")
	b.u32(ggufUint32)
	if _, err := ggufQuantLevel(&b.Buffer); err == nil {
		t.Error("truncated metadata did not fail")
	}
}

func TestNormalizeQuant(t *testing.T) {
	if normalizeQuant(" q4_k_m ") != "Q4_K_M" {
		t.Error("normalizeQuant did not normalize")
	}
}
