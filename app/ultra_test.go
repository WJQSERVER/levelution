package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUltraFileNames(t *testing.T) {
	if !isUltraAligner("qwen3-forced-aligner-ultra-f16.gguf") {
		t.Error("the Ultra aligner was not recognized")
	}
	if isUltraAligner("qwen3-forced-aligner-0.6b-f16.gguf") {
		t.Error("the plain aligner was taken for Ultra")
	}
	if isUltraAligner("parakeet-ultra.gguf") {
		t.Error("a non-aligner Ultra model was taken for the Ultra aligner")
	}
	if !isUltraHeadFile("ultra-local-head-f32.gguf") {
		t.Error("the local head was not recognized")
	}
	if isUltraHeadFile("qwen3-forced-aligner-ultra-f16.gguf") {
		t.Error("the base aligner was taken for the head")
	}
}

func TestScanModelsSkipsUltraHead(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"qwen3-forced-aligner-ultra-f16.gguf", "ultra-local-head-f32.gguf"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := New()
	a.modelDir.Set(dir)
	a.scanModels()
	ms := a.models.Peek()
	if len(ms) != 1 || ms[0].Name != "qwen3-forced-aligner-ultra-f16.gguf" {
		t.Errorf("models = %+v", ms)
	}
}

func TestQuantTargetsHasUltra(t *testing.T) {
	a := New()
	for _, target := range a.quantTargets() {
		if target.Label == "Qwen3 Ultra 对齐器" {
			if target.Repo != ultraRepo {
				t.Errorf("repo = %q, want %q", target.Repo, ultraRepo)
			}
			return
		}
	}
	t.Error("the Ultra aligner is not a download target")
}
