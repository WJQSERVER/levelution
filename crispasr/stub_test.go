package crispasr

// This test builds a tiny C stub of libcrispasr with the symbols the binding
// resolves, then drives the purego calls end to end: string, slice, int32,
// int64 and float32 arguments and returns, and the open-params struct layout.
// It needs a C compiler and runs on Linux only.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

const stubC = `
#include <stdint.h>
#include <stddef.h>
#include <string.h>

typedef struct {
    int abi_version, n_threads, use_gpu, verbosity, flash_attn, n_gpu_layers;
    int reserved[6];
} open_params_v1;

typedef struct { int marker; } session;

typedef struct {
    const char* text;
    int64_t t0, t1;
    int nwords;
    const char* wtext[2];
    int64_t wt0[2], wt1[2];
    float wp[2];
} segment;

typedef struct { int nseg; segment segs[2]; } result;

typedef struct {
    const char* text;
    int64_t t0, t1;
    int nchars;
    const char* ctext[4];
    int64_t ct0[4], ct1[4];
} aword;

typedef struct { int n; aword words[2]; } align_result;

static int g_progress = -1;
static result g_result;
static align_result g_align;

int crispasr_get_progress(void) { return g_progress; }
void crispasr_reset_progress(void) { g_progress = -1; }

void* crispasr_session_open_with_params(const char* path, const char* backend, const open_params_v1* p) {
    static session s;
    s.marker = 1;
    if (!path || !backend || !p) return 0;
    if (p->abi_version != 2 || p->n_threads != 6 || p->use_gpu != 1 ||
        p->flash_attn != 1 || p->n_gpu_layers != -1) return 0;
    return &s;
}
const char* crispasr_session_backend(void* s) { return s ? "qwen3-stub" : ""; }
void crispasr_session_close(void* s) { (void)s; }

void* crispasr_session_transcribe_lang(void* s, const float* pcm, int n, const char* lang) {
    if (!s || !pcm || n != 32000) return 0;
    if (!lang || strcmp(lang, "zh") != 0) return 0;
    if (pcm[0] != 0.5f) return 0;
    memset(&g_result, 0, sizeof(g_result));
    g_result.nseg = 2;
    g_result.segs[0].text = "你好";
    g_result.segs[0].t0 = 0; g_result.segs[0].t1 = 120;
    g_result.segs[0].nwords = 2;
    g_result.segs[0].wtext[0] = "你"; g_result.segs[0].wt0[0] = 0;  g_result.segs[0].wt1[0] = 60; g_result.segs[0].wp[0] = 0.9f;
    g_result.segs[0].wtext[1] = "好"; g_result.segs[0].wt0[1] = 60; g_result.segs[0].wt1[1] = 120; g_result.segs[0].wp[1] = 0.8f;
    g_result.segs[1].text = "世界";
    g_result.segs[1].t0 = 120; g_result.segs[1].t1 = 300;
    return &g_result;
}

typedef struct {
    float threshold;
    int32_t min_speech_duration_ms, min_silence_duration_ms, speech_pad_ms, chunk_seconds, n_threads;
} vad_abi_opts;

void* crispasr_session_transcribe_vad_lang(void* s, const float* pcm, int n, int sr,
                                           const char* vad, const vad_abi_opts* o, const char* lang) {
    if (!s || !pcm || n != 32000 || sr != 16000 || !vad || !o) return 0;
    if (o->threshold != 0.5f || o->min_speech_duration_ms != 250 ||
        o->min_silence_duration_ms != 100 || o->speech_pad_ms != 30 ||
        o->chunk_seconds != 30 || o->n_threads != 6) return 0;
    if (!lang || strcmp(lang, "zh") != 0) return 0;
    memset(&g_result, 0, sizeof(g_result));
    g_result.nseg = 1;
    g_result.segs[0].text = "vad";
    g_result.segs[0].t0 = 10; g_result.segs[0].t1 = 20;
    return &g_result;
}

int crispasr_session_result_n_segments(result* r) { return r ? r->nseg : 0; }
const char* crispasr_session_result_segment_text(result* r, int i) { return r->segs[i].text; }
int64_t crispasr_session_result_segment_t0(result* r, int i) { return r->segs[i].t0; }
int64_t crispasr_session_result_segment_t1(result* r, int i) { return r->segs[i].t1; }
int crispasr_session_result_n_words(result* r, int i) { return r->segs[i].nwords; }
const char* crispasr_session_result_word_text(result* r, int i, int w) { return r->segs[i].wtext[w]; }
int64_t crispasr_session_result_word_t0(result* r, int i, int w) { return r->segs[i].wt0[w]; }
int64_t crispasr_session_result_word_t1(result* r, int i, int w) { return r->segs[i].wt1[w]; }
float crispasr_session_result_word_p(result* r, int i, int w) { return r->segs[i].wp[w]; }
void crispasr_session_result_free(result* r) { (void)r; }

void* crispasr_align_words_abi(const char* model, const char* transcript,
                               const float* samples, int n, int64_t offset, int threads) {
    if (!model || !transcript || !samples || n <= 0) return 0;
    memset(&g_align, 0, sizeof(g_align));
    g_align.n = 2;
    g_align.words[0].text = "你好";
    g_align.words[0].t0 = offset + 10; g_align.words[0].t1 = offset + 70;
    g_align.words[0].nchars = 2;
    g_align.words[0].ctext[0] = "你"; g_align.words[0].ct0[0] = offset + 10; g_align.words[0].ct1[0] = offset + 40;
    g_align.words[0].ctext[1] = "好"; g_align.words[0].ct0[1] = offset + 40; g_align.words[0].ct1[1] = offset + 70;
    g_align.words[1].text = "世界";
    g_align.words[1].t0 = offset + 70; g_align.words[1].t1 = offset + 150;
    return &g_align;
}
int crispasr_align_result_n_words(align_result* r) { return r->n; }
const char* crispasr_align_result_word_text(align_result* r, int i) { return r->words[i].text; }
int64_t crispasr_align_result_word_t0(align_result* r, int i) { return r->words[i].t0; }
int64_t crispasr_align_result_word_t1(align_result* r, int i) { return r->words[i].t1; }
int crispasr_align_result_n_characters(align_result* r, int w) { return r->words[w].nchars; }
const char* crispasr_align_result_character_text(align_result* r, int w, int i) { return r->words[w].ctext[i]; }
int64_t crispasr_align_result_character_t0(align_result* r, int w, int i) { return r->words[w].ct0[i]; }
int64_t crispasr_align_result_character_t1(align_result* r, int w, int i) { return r->words[w].ct1[i]; }
void crispasr_align_result_free(align_result* r) { (void)r; }
void crispasr_free_aligner_cache(void) {}

int crispasr_detect_backend_from_gguf(const char* path, char* out, int cap) {
    const char* name = "qwen3";
    int n = (int)strlen(name);
    if (cap < n + 1) return -5;
    memcpy(out, name, n + 1);
    return n;
}
int crispasr_cache_dir_abi(const char* override, char* out, int cap) {
    const char* d = (override && override[0]) ? override : "/tmp/crispasr-stub";
    int n = (int)strlen(d);
    if (cap < n + 1) return 2;
    memcpy(out, d, n + 1);
    return 0;
}

int crispasr_session_set_hotwords(void* s, const char* hw, float boost) {
    if (!s || !hw) return -1;
    if (strcmp(hw, "Qwen3, ggml") != 0 || boost != 1.5f) return -2;
    return 0;
}
int crispasr_session_set_autochunk(void* s, int enabled, int chunk) {
    if (!s) return -1;
    return (enabled == 1 && chunk == 30) ? 0 : -2;
}
int crispasr_enhance_audio_rnnoise(const float* in, int n, float* out, int cap) {
    if (!in || !out || n <= 0 || cap < n) return -1;
    for (int i = 0; i < n; i++) out[i] = in[i] * 0.5f;
    return 0;
}

typedef struct { int n; const char* text[2]; double start[2], end[2]; } ultra_align_result;
static ultra_align_result g_ultra;

void* crispasr_align_words_ultra_abi(const char* base, const char* head, const char* txt,
                                     const float* pcm, int n, int th) {
    if (!base || !head || !txt || !pcm || n <= 0) return 0;
    g_ultra.n = 2;
    g_ultra.text[0] = "你"; g_ultra.start[0] = 100; g_ultra.end[0] = 420;
    g_ultra.text[1] = "好"; g_ultra.start[1] = 420; g_ultra.end[1] = 700;
    return &g_ultra;
}
int crispasr_ultra_align_result_n_words(const ultra_align_result* r) { return r->n; }
const char* crispasr_ultra_align_result_word_text(const ultra_align_result* r, int i) { return r->text[i]; }
double crispasr_ultra_align_result_word_start_ms(const ultra_align_result* r, int i) { return r->start[i]; }
double crispasr_ultra_align_result_word_end_ms(const ultra_align_result* r, int i) { return r->end[i]; }
void crispasr_ultra_align_result_free(ultra_align_result* r) { (void)r; }

/* Symbols the binding resolves but this test does not call. */
int crispasr_session_open(const char* p, int t) { (void)p; (void)t; return 0; }
int crispasr_session_open_explicit(const char* p, const char* b, int t) { (void)p; (void)b; (void)t; return 0; }
int crispasr_session_available_backends(char* out, int cap) { (void)out; (void)cap; return 0; }
void* crispasr_session_transcribe(void* s, const float* pcm, int n) { (void)s; (void)pcm; (void)n; return 0; }
`

func buildStub(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("stub library test runs on Linux")
	}
	// Prefer the clang toolchain; the project's C builds target clang-23.
	var cc string
	for _, name := range []string{"clang-23", "clang", "cc", "gcc"} {
		if p, err := exec.LookPath(name); err == nil {
			cc = p
			break
		}
	}
	if cc == "" {
		t.Skip("no C compiler")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "stub.c")
	if err := os.WriteFile(src, []byte(stubC), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "libcrispasr-stub.so")
	cmd := exec.Command(cc, "-shared", "-fPIC", "-O1", "-o", out, src)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", cc, err, msg)
	}
	return out
}

func TestStubEndToEnd(t *testing.T) {
	lib, err := Load(buildStub(t))
	if err != nil {
		t.Fatal(err)
	}

	if got := lib.DetectBackend("model.gguf"); got != "qwen3" {
		t.Errorf("DetectBackend = %q", got)
	}
	if got := lib.ModelCacheDir(""); got != "/tmp/crispasr-stub" {
		t.Errorf("ModelCacheDir = %q", got)
	}
	if got := lib.GetProgress(); got != -1 {
		t.Errorf("progress before a job = %d, want -1", got)
	}

	eng := NewEngine(lib)
	if err := eng.Open("/models/qwen3.gguf", OpenOptions{
		Backend: "qwen3", Threads: 6, UseGPU: true, FlashAttention: true, GPULayers: -1,
	}); err != nil {
		t.Fatal(err)
	}
	if got := eng.Backend(); got != "qwen3-stub" {
		t.Errorf("Backend = %q", got)
	}

	pcm := make([]float32, 32000)
	pcm[0] = 0.5
	tr, err := eng.Transcribe(pcm, "zh")
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Segments) != 2 || tr.Segments[0].Text != "你好" || tr.Segments[1].T1 != 300 {
		t.Fatalf("transcript = %+v", tr)
	}
	if len(tr.Segments[0].Words) != 2 || tr.Segments[0].Words[1].Text != "好" || tr.Segments[0].Words[1].P != 0.8 {
		t.Errorf("words = %+v", tr.Segments[0].Words)
	}

	if _, err := eng.TranscribeVAD(pcm, 16000, "", VADOptions{}, "zh"); err == nil {
		t.Error("an empty VAD model did not fail")
	}
	vopts := VADOptions{
		Threshold: 0.5, MinSpeechDurationMS: 250, MinSilenceDurationMS: 100,
		SpeechPadMS: 30, ChunkSeconds: 30, NThreads: 6,
	}
	vtr, err := eng.TranscribeVAD(pcm, 16000, "silero-v6.3.0.bin", vopts, "zh")
	if err != nil {
		t.Fatal(err)
	}
	if len(vtr.Segments) != 1 || vtr.Segments[0].Text != "vad" || vtr.Segments[0].T0 != 10 {
		t.Fatalf("VAD transcript = %+v", vtr)
	}

	if err := eng.SetHotwords("Qwen3, ggml", 1.5); err != nil {
		t.Error(err)
	}
	if err := eng.SetAutochunk(true, 30); err != nil {
		t.Error(err)
	}
	uw, err := eng.AlignUltra("ultra-f16.gguf", "head.gguf", "你好", pcm, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(uw) != 2 || uw[0].T0 != 10 || uw[0].T1 != 42 || uw[1].T1 != 70 {
		t.Errorf("ultra words = %+v", uw)
	}
	if _, err := eng.AlignUltra("a.gguf", "h.gguf", "x", make([]float32, 120*16000+1), 4); err == nil {
		t.Error("Ultra alignment accepted more than 120 seconds")
	}

	denoised, err := eng.Enhance([]float32{1, -0.5})
	if err != nil {
		t.Fatal(err)
	}
	if denoised[0] != 0.5 || denoised[1] != -0.25 {
		t.Errorf("denoised = %v", denoised)
	}

	words, err := eng.Align("aligner.gguf", "你好世界", pcm, 100, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(words) != 2 || words[0].T0 != 110 || words[1].T1 != 250 {
		t.Fatalf("aligned = %+v", words)
	}
	if len(words[0].Chars) != 2 || words[0].Chars[1].Text != "好" || words[0].Chars[1].T1 != 170 {
		t.Errorf("chars = %+v", words[0].Chars)
	}

	eng.Close()
	if eng.Opened() {
		t.Error("session still open after Close")
	}
}
