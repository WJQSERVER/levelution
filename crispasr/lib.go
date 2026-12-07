// Package crispasr binds the CrispASR C ABI with purego.
//
// The C library (libcrispasr.so on Linux, crispasr.dll on Windows) is loaded
// at runtime, so the app keeps building with CGO_ENABLED=0 and cross-compiles
// like any other pure Go program. Only the symbols the app uses are resolved;
// a missing required symbol is reported by name instead of panicking.
package crispasr

import (
	"fmt"
	"strings"

	"github.com/ebitengine/purego"
)

// Opaque C handles.
type (
	Session     uintptr
	Result      uintptr
	AlignResult uintptr
)

// OpenParamsV1 mirrors struct crispasr_open_params_v1 from
// src/crispasr_c_api.cpp. It is passed by pointer, so only the layout of the
// fields matters; abi_version must be 2.
type OpenParamsV1 struct {
	ABIVersion int32
	NThreads   int32
	UseGPU     int32
	Verbosity  int32
	FlashAttn  int32
	NGPULayers int32
	Reserved   [6]int32
}

// VADOptions mirrors struct crispasr_vad_abi_opts from
// src/crispasr_c_api.cpp. Zero fields mean the library's defaults.
type VADOptions struct {
	Threshold            float32 // 0.5 typical
	MinSpeechDurationMS  int32   // 250
	MinSilenceDurationMS int32   // 100
	SpeechPadMS          int32   // 30
	ChunkSeconds         int32   // 30 (0 = no max-split)
	NThreads             int32   // 4
}

// Lib is a loaded libcrispasr with the functions the app uses.
type Lib struct {
	handle uintptr

	// Progress polling (the FFI path: no callback crosses into Go).
	GetProgress   func() int32
	ResetProgress func()

	// Sessions.
	SessionOpen           func(modelPath string, nThreads int32) uintptr
	SessionOpenExplicit   func(modelPath, backendName string, nThreads int32) uintptr
	SessionOpenWithParams func(modelPath, backendName string, params *OpenParamsV1) uintptr
	SessionClose          func(s uintptr)
	SessionBackend        func(s uintptr) string
	SessionAvailable      func(out []byte, outCap int32) int32

	// Transcription.
	SessionTranscribe        func(s uintptr, pcm []float32, nSamples int32) uintptr
	SessionTranscribeLang    func(s uintptr, pcm []float32, nSamples int32, language string) uintptr
	SessionTranscribeVAD     func(s uintptr, pcm []float32, nSamples int32, sampleRate int32, vadModelPath string, opts *VADOptions) uintptr
	SessionTranscribeVADLang func(s uintptr, pcm []float32, nSamples int32, sampleRate int32, vadModelPath string, opts *VADOptions, language string) uintptr

	// Results.
	ResultFree         func(r uintptr)
	ResultNSegments    func(r uintptr) int32
	ResultSegmentText  func(r uintptr, i int32) string
	ResultSegmentT0    func(r uintptr, i int32) int64
	ResultSegmentT1    func(r uintptr, i int32) int64
	ResultNWords       func(r uintptr, iSeg int32) int32
	ResultWordText     func(r uintptr, iSeg, iWord int32) string
	ResultWordT0       func(r uintptr, iSeg, iWord int32) int64
	ResultWordT1       func(r uintptr, iSeg, iWord int32) int64
	ResultWordP        func(r uintptr, iSeg, iWord int32) float32
	ResultSegmentSpkr  func(r uintptr, i int32) string
	ResultSegmentNoSpk func(r uintptr, i int32) float32

	// Session tuning.
	SessionSetHotwords  func(s uintptr, hotwords string, boost float32) int32
	SessionSetAutochunk func(s uintptr, enabled int32, chunkSeconds int32) int32
	// Denoise 16 kHz mono PCM in place-of-output; needs CRISPASR_RNNOISE.
	EnhanceAudioRNNoise func(in []float32, nSamples int32, out []float32, outCap int32) int32

	// Forced alignment.
	AlignWords          func(alignerModel, transcript string, samples []float32, nSamples int32, tOffsetCS int64, nThreads int32) uintptr
	AlignResultNWords   func(r uintptr) int32
	AlignResultWordText func(r uintptr, i int32) string
	AlignResultWordT0   func(r uintptr, i int32) int64
	AlignResultWordT1   func(r uintptr, i int32) int64
	AlignResultNChars   func(r uintptr, word int32) int32
	AlignResultCharText func(r uintptr, word, i int32) string
	AlignResultCharT0   func(r uintptr, word, i int32) int64
	AlignResultCharT1   func(r uintptr, word, i int32) int64
	AlignResultFree     func(r uintptr)
	FreeAlignerCache    func()
	// Experimental Ultra alignment: a base aligner plus a local-head GGUF.
	AlignWordsUltra      func(alignerModel, headModel, transcript string, samples []float32, nSamples int32, nThreads int32) uintptr
	UltraResultNWords    func(r uintptr) int32
	UltraResultWordText  func(r uintptr, i int32) string
	UltraResultWordStart func(r uintptr, i int32) float64
	UltraResultWordEnd   func(r uintptr, i int32) float64
	UltraResultFree      func(r uintptr)

	// Model detection and registry.
	DetectBackendFromGGUF  func(path string, outName []byte, outCap int32) int32
	DetectBackendsFromGGUF func(path string, out []byte, outCap int32) int32
	CacheDir               func(override string, out []byte, outCap int32) int32
	RegistryLookup         func(backend string, filename []byte, filenameCap int32, url []byte, urlCap int32, size []byte, sizeCap int32) int32
	RegistryLookupByFile   func(filename string, outFilename []byte, filenameCap int32, url []byte, urlCap int32, size []byte, sizeCap int32) int32
	RegistryListBackends   func(out []byte, outCap int32) int32
	RegistryBundleInfo     func(backend string, outBackend []byte, backendCap int32, license []byte, licenseCap int32, requiresAcceptance *int32) int32
	RegistryBundleItem     func(backend string, index int32, outKind *int32, filename []byte, filenameCap int32, url []byte, urlCap int32, size []byte, sizeCap int32) int32
	BackendCaps            func(backend string, out []byte, outCap int32) int32
}

type binder struct {
	handle  uintptr
	missing []string
}

// fn resolves name and registers it into the function pointer fptr.
func (b *binder) fn(name string, fptr any, required bool) {
	addr, err := symbol(b.handle, name)
	if err != nil || addr == 0 {
		if required {
			b.missing = append(b.missing, name)
		}
		return
	}
	purego.RegisterFunc(fptr, addr)
}

// Load opens the CrispASR shared library at path and resolves the ABI.
func Load(path string) (*Lib, error) {
	handle, err := openLibrary(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	l := &Lib{handle: handle}
	b := &binder{handle: handle}

	b.fn("crispasr_get_progress", &l.GetProgress, true)
	b.fn("crispasr_reset_progress", &l.ResetProgress, true)

	b.fn("crispasr_session_open", &l.SessionOpen, true)
	b.fn("crispasr_session_open_explicit", &l.SessionOpenExplicit, true)
	b.fn("crispasr_session_open_with_params", &l.SessionOpenWithParams, true)
	b.fn("crispasr_session_close", &l.SessionClose, true)
	b.fn("crispasr_session_backend", &l.SessionBackend, true)
	b.fn("crispasr_session_available_backends", &l.SessionAvailable, true)

	b.fn("crispasr_session_transcribe", &l.SessionTranscribe, true)
	b.fn("crispasr_session_transcribe_lang", &l.SessionTranscribeLang, true)
	b.fn("crispasr_session_transcribe_vad", &l.SessionTranscribeVAD, false)
	b.fn("crispasr_session_transcribe_vad_lang", &l.SessionTranscribeVADLang, false)

	b.fn("crispasr_session_result_free", &l.ResultFree, true)
	b.fn("crispasr_session_result_n_segments", &l.ResultNSegments, true)
	b.fn("crispasr_session_result_segment_text", &l.ResultSegmentText, true)
	b.fn("crispasr_session_result_segment_t0", &l.ResultSegmentT0, true)
	b.fn("crispasr_session_result_segment_t1", &l.ResultSegmentT1, true)
	b.fn("crispasr_session_result_n_words", &l.ResultNWords, true)
	b.fn("crispasr_session_result_word_text", &l.ResultWordText, true)
	b.fn("crispasr_session_result_word_t0", &l.ResultWordT0, true)
	b.fn("crispasr_session_result_word_t1", &l.ResultWordT1, true)
	b.fn("crispasr_session_result_word_p", &l.ResultWordP, true)
	b.fn("crispasr_session_result_segment_speaker", &l.ResultSegmentSpkr, false)
	b.fn("crispasr_session_result_segment_no_speech_prob", &l.ResultSegmentNoSpk, false)
	b.fn("crispasr_session_set_hotwords", &l.SessionSetHotwords, false)
	b.fn("crispasr_session_set_autochunk", &l.SessionSetAutochunk, false)
	b.fn("crispasr_enhance_audio_rnnoise", &l.EnhanceAudioRNNoise, false)

	b.fn("crispasr_align_words_abi", &l.AlignWords, true)
	b.fn("crispasr_align_result_n_words", &l.AlignResultNWords, true)
	b.fn("crispasr_align_result_word_text", &l.AlignResultWordText, true)
	b.fn("crispasr_align_result_word_t0", &l.AlignResultWordT0, true)
	b.fn("crispasr_align_result_word_t1", &l.AlignResultWordT1, true)
	b.fn("crispasr_align_result_n_characters", &l.AlignResultNChars, true)
	b.fn("crispasr_align_result_character_text", &l.AlignResultCharText, true)
	b.fn("crispasr_align_result_character_t0", &l.AlignResultCharT0, true)
	b.fn("crispasr_align_result_character_t1", &l.AlignResultCharT1, true)
	b.fn("crispasr_align_result_free", &l.AlignResultFree, true)
	b.fn("crispasr_free_aligner_cache", &l.FreeAlignerCache, true)
	b.fn("crispasr_align_words_ultra_abi", &l.AlignWordsUltra, false)
	b.fn("crispasr_ultra_align_result_n_words", &l.UltraResultNWords, false)
	b.fn("crispasr_ultra_align_result_word_text", &l.UltraResultWordText, false)
	b.fn("crispasr_ultra_align_result_word_start_ms", &l.UltraResultWordStart, false)
	b.fn("crispasr_ultra_align_result_word_end_ms", &l.UltraResultWordEnd, false)
	b.fn("crispasr_ultra_align_result_free", &l.UltraResultFree, false)

	b.fn("crispasr_detect_backend_from_gguf", &l.DetectBackendFromGGUF, true)
	b.fn("crispasr_detect_backends_from_gguf", &l.DetectBackendsFromGGUF, false)
	b.fn("crispasr_cache_dir_abi", &l.CacheDir, true)
	b.fn("crispasr_registry_lookup_abi", &l.RegistryLookup, false)
	b.fn("crispasr_registry_lookup_by_filename_abi", &l.RegistryLookupByFile, false)
	b.fn("crispasr_registry_list_backends_abi", &l.RegistryListBackends, false)
	b.fn("crispasr_registry_default_bundle_info_abi", &l.RegistryBundleInfo, false)
	b.fn("crispasr_registry_default_bundle_artifact_abi", &l.RegistryBundleItem, false)
	b.fn("crispasr_backend_caps_abi", &l.BackendCaps, false)

	if len(b.missing) > 0 {
		return nil, fmt.Errorf("%s is missing required symbols: %s", path, strings.Join(b.missing, ", "))
	}
	return l, nil
}
