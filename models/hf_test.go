package models

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseHFURL(t *testing.T) {
	cases := []struct {
		raw                       string
		endpoint, repo, rev, file string
		ok                        bool
	}{
		{
			raw:      "https://huggingface.co/cstr/silero-vad-GGUF/resolve/baa429/ggml-silero-v6.3.0.bin",
			endpoint: "https://huggingface.co", repo: "cstr/silero-vad-GGUF", rev: "baa429",
			file: "ggml-silero-v6.3.0.bin", ok: true,
		},
		{
			raw:      "https://huggingface.co/cstr/firered-vad-GGUF/resolve/main/firered-vad.gguf",
			endpoint: "https://huggingface.co", repo: "cstr/firered-vad-GGUF", rev: "main",
			file: "firered-vad.gguf", ok: true,
		},
		{
			raw:      "https://hf-mirror.com/cstr/demo/resolve/v1/sub/dir/model.gguf",
			endpoint: "https://hf-mirror.com", repo: "cstr/demo", rev: "v1",
			file: "sub/dir/model.gguf", ok: true,
		},
		{raw: "https://example.com/not/a/hf/url", ok: false},
		{raw: "", ok: false},
	}
	for _, c := range cases {
		endpoint, repo, rev, file, ok := ParseHFURL(c.raw)
		if ok != c.ok || endpoint != c.endpoint || repo != c.repo || rev != c.rev || file != c.file {
			t.Errorf("ParseHFURL(%q) = %q %q %q %q %v", c.raw, endpoint, repo, rev, file, ok)
		}
	}
}

func TestQuantLevel(t *testing.T) {
	cases := map[string]string{
		"qwen3-asr-1.7b-q4_k_m.gguf": "Q4_K_M",
		"model-f16.gguf":             "F16",
		"model.q8_0.gguf":            "Q8_0",
		"model-bf16.gguf":            "BF16",
		"model-iq3_xxs.gguf":         "IQ3_XXS",
		"firered-vad.gguf":           "",
		"ggml-silero-v6.3.0.bin":     "",
	}
	for name, want := range cases {
		if got := QuantLevel(name); got != want {
			t.Errorf("QuantLevel(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestQuantChoices(t *testing.T) {
	files := []HFFile{
		{Path: "qwen3-asr-1.7b-f16.gguf", Size: 3400},
		{Path: "qwen3-asr-1.7b-q8_0.gguf", Size: 1800},
		{Path: "qwen3-asr-1.7b-q4_k_m-00001-of-00002.gguf", Size: 500},
		{Path: "qwen3-asr-1.7b-q4_k_m-00002-of-00002.gguf", Size: 500},
		{Path: "other-model-q4_k.gguf", Size: 900},
		{Path: "tokenizer.json", Size: 10},
	}
	got := QuantChoices(files, "qwen3-asr-1.7b-q8_0.gguf")
	if len(got) != 3 {
		t.Fatalf("choices = %+v", got)
	}
	want := []string{"F16", "Q8_0", "Q4_K_M"}
	for i, w := range want {
		if got[i].Label != w {
			t.Errorf("choice %d = %q, want %q", i, got[i].Label, w)
		}
	}
	if len(got[2].Files) != 2 || got[2].Size != 1000 {
		t.Errorf("sharded choice = %+v", got[2])
	}

	// A file without a quantization suffix is still offered.
	got = QuantChoices([]HFFile{{Path: "vad.gguf", Size: 5}}, "vad.gguf")
	if len(got) != 1 || got[0].Label != "default" {
		t.Errorf("choices = %+v", got)
	}
}

func TestRepoQuantChoices(t *testing.T) {
	files := []HFFile{
		{Path: "cohere-transcribe-2-nano-f16.gguf", Size: 918},
		{Path: "cohere-transcribe-2-nano-q4_k.gguf", Size: 283},
		{Path: "cohere-transcribe-2-nano-q8_0.gguf", Size: 504},
		{Path: "cohere-transcribe-2-q4_k-down-q5_k.gguf", Size: 1314},
		{Path: "README.md", Size: 7},
	}
	got := RepoQuantChoices(files)
	if len(got) != 3 {
		t.Fatalf("choices = %+v", got)
	}
	for i, want := range []string{"F16", "Q8_0", "Q4_K"} {
		if got[i].Label != want {
			t.Errorf("choice %d = %q, want %q", i, got[i].Label, want)
		}
	}
}

func TestQuantChoicesRealRepo(t *testing.T) {
	// The files of cstr/qwen3-asr-0.6b-GGUF.
	files := []HFFile{
		{Path: "qwen3-asr-0.6b-en-de.imatrix.gguf", Size: 1},
		{Path: "qwen3-asr-0.6b-q3_k-imatrix.gguf", Size: 531},
		{Path: "qwen3-asr-0.6b-q4_k-imatrix.gguf", Size: 631},
		{Path: "qwen3-asr-0.6b-q4_k.gguf", Size: 631},
		{Path: "qwen3-asr-0.6b-q8_0.gguf", Size: 1006},
		{Path: "qwen3-asr-0.6b.gguf", Size: 1882},
	}
	got := QuantChoices(files, "qwen3-asr-0.6b-q8_0.gguf")
	labels := make([]string, len(got))
	for i, c := range got {
		labels[i] = c.Label
	}
	want := []string{"default", "Q8_0", "Q4_K (imatrix)", "Q4_K", "Q3_K (imatrix)"}
	if len(labels) != len(want) {
		t.Fatalf("labels = %v, want %v", labels, want)
	}
	for i := range want {
		if labels[i] != want[i] {
			t.Errorf("label %d = %q, want %q", i, labels[i], want[i])
		}
	}
}

func TestQuantBase(t *testing.T) {
	cases := map[string]string{
		"model-q4_k.gguf":                "model.gguf",
		"model-q4_k-imatrix.gguf":        "model.gguf",
		"model-q8_0-00001-of-00002.gguf": "model.gguf",
		"model.gguf":                     "model.gguf",
		"dir/model-f16.gguf":             "dir/model.gguf",
	}
	for in, want := range cases {
		if got := QuantBase(in); got != want {
			t.Errorf("QuantBase(%q) = %q, want %q", in, got, want)
		}
	}
	if got := quantSuffix("model-q4_k-imatrix.gguf"); got != "-imatrix" {
		t.Errorf("quantSuffix = %q", got)
	}
}

func TestListRepoFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/models/cstr/demo/tree/main" || r.URL.Query().Get("recursive") != "1" {
			t.Errorf("request = %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[
			{"type":"file","path":"model-q8_0.gguf","size":123,
			 "lfs":{"oid":"abc123","size":456,"pointerSize":134}},
			{"type":"file","path":"config.json","size":10},
			{"type":"directory","path":"sub"}
		]`))
	}))
	defer srv.Close()

	files, err := ListRepoFiles(context.Background(), srv.URL, "cstr/demo", "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %+v", files)
	}
	if files[0].Path != "model-q8_0.gguf" || files[0].Size != 456 || files[0].SHA256 != "abc123" {
		t.Errorf("LFS file = %+v", files[0])
	}
	if files[1].Path != "config.json" || files[1].SHA256 != "" {
		t.Errorf("plain file = %+v", files[1])
	}
}
