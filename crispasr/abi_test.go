package crispasr

import (
	"testing"
	"unsafe"
)

// The C struct is `int abi_version, n_threads, use_gpu, verbosity, flash_attn,
// n_gpu_layers; int reserved[6];` (src/crispasr_c_api.cpp).
func TestOpenParamsLayout(t *testing.T) {
	if got := unsafe.Sizeof(OpenParamsV1{}); got != 48 {
		t.Fatalf("OpenParamsV1 is %d bytes, want 48", got)
	}
	p := OpenParamsV1{}
	if unsafe.Offsetof(p.NThreads) != 4 || unsafe.Offsetof(p.UseGPU) != 8 ||
		unsafe.Offsetof(p.Verbosity) != 12 || unsafe.Offsetof(p.FlashAttn) != 16 ||
		unsafe.Offsetof(p.NGPULayers) != 20 || unsafe.Offsetof(p.Reserved) != 24 {
		t.Fatalf("unexpected field offsets: %+v", p)
	}
}

func TestVADOptionsLayout(t *testing.T) {
	o := VADOptions{}
	if got := unsafe.Sizeof(o); got != 24 {
		t.Fatalf("VADOptions is %d bytes, want 24", got)
	}
	if unsafe.Offsetof(o.MinSpeechDurationMS) != 4 || unsafe.Offsetof(o.ChunkSeconds) != 16 ||
		unsafe.Offsetof(o.NThreads) != 20 {
		t.Fatalf("unexpected field offsets: %+v", o)
	}
}

func TestCandidatePaths(t *testing.T) {
	paths := CandidatePaths()
	if len(paths) == 0 || paths[len(paths)-1] != LibraryName() {
		t.Fatalf("candidate paths = %v", paths)
	}
}
