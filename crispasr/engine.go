package crispasr

import (
	"errors"
	"fmt"
	"math"
	"sync"
)

// Segment is one transcribed span. Times are in centiseconds, as the C ABI
// reports them.
type Segment struct {
	T0      int64
	T1      int64
	Text    string
	Speaker string
	Words   []Word
}

// Word is a word inside a segment.
type Word struct {
	Text string
	T0   int64
	T1   int64
	P    float32
}

// Transcript is the result of one transcription.
type Transcript struct {
	Segments []Segment
}

// Text joins the segments' text.
func (t *Transcript) Text() string {
	out := ""
	for i, s := range t.Segments {
		if i > 0 && s.Text != "" {
			out += "\n"
		}
		out += s.Text
	}
	return out
}

// AlignedChar is one character with its measured span.
type AlignedChar struct {
	Text string
	T0   int64
	T1   int64
}

// AlignedWord is a word with a refined timestamp.
type AlignedWord struct {
	Text  string
	T0    int64
	T1    int64
	Chars []AlignedChar
}

// OpenOptions configures a session.
type OpenOptions struct {
	Backend        string // empty: let the library detect it from the GGUF
	Threads        int
	UseGPU         bool
	FlashAttention bool
	GPULayers      int // -1: as many as possible
}

// Engine owns one loaded CrispASR session. It serializes calls into the C
// library, which requires external synchronization per session.
type Engine struct {
	lib *Lib

	mu      sync.Mutex
	session uintptr
	model   string
	backend string
	opts    OpenOptions
}

// NewEngine wraps a loaded library.
func NewEngine(lib *Lib) *Engine { return &Engine{lib: lib} }

// Lib returns the loaded library.
func (e *Engine) Lib() *Lib { return e.lib }

// Open loads modelPath, closing the previous session first.
func (e *Engine) Open(modelPath string, opts OpenOptions) error {
	if e.lib == nil {
		return errors.New("crispasr library is not loaded")
	}
	if modelPath == "" {
		return errors.New("model path is empty")
	}
	threads := opts.Threads
	if threads <= 0 {
		threads = 4
	}
	backend := opts.Backend

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session != 0 && e.model == modelPath && e.opts == opts {
		return nil
	}
	if e.session != 0 {
		e.lib.SessionClose(e.session)
		e.session = 0
	}

	var s uintptr
	if e.lib.SessionOpenWithParams != nil {
		params := &OpenParamsV1{
			ABIVersion: 2,
			NThreads:   int32(threads),
			Verbosity:  0,
			NGPULayers: int32(opts.GPULayers),
		}
		if opts.UseGPU {
			params.UseGPU = 1
		}
		if opts.FlashAttention {
			params.FlashAttn = 1
		}
		s = e.lib.SessionOpenWithParams(modelPath, backend, params)
	} else if backend != "" {
		s = e.lib.SessionOpenExplicit(modelPath, backend, int32(threads))
	} else {
		s = e.lib.SessionOpen(modelPath, int32(threads))
	}
	if s == 0 {
		return fmt.Errorf("could not load model %s (backend %q)", modelPath, backend)
	}
	e.session = s
	e.model = modelPath
	e.opts = opts
	e.backend = ""
	if e.lib.SessionBackend != nil {
		e.backend = e.lib.SessionBackend(s)
	}
	return nil
}

// Close unloads the session.
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session != 0 {
		e.lib.SessionClose(e.session)
		e.session = 0
	}
	e.model = ""
	e.backend = ""
	e.opts = OpenOptions{}
}

// Opened reports whether a model is loaded.
func (e *Engine) Opened() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.session != 0
}

// Model is the loaded model's path.
func (e *Engine) Model() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.model
}

// Backend is the backend the loaded model runs on.
func (e *Engine) Backend() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.backend
}

// Progress is the library-wide progress of the running job, 0 to 100, or -1
// when no job reports progress.
func (e *Engine) Progress() int {
	if e.lib == nil || e.lib.GetProgress == nil {
		return -1
	}
	return int(e.lib.GetProgress())
}

// ResetProgress clears the progress of a previous job.
func (e *Engine) ResetProgress() {
	if e.lib != nil && e.lib.ResetProgress != nil {
		e.lib.ResetProgress()
	}
}

// Transcribe runs pcm (mono float32, 16 kHz) through the loaded session.
// language may be empty to let the backend decide.
func (e *Engine) Transcribe(pcm []float32, language string) (*Transcript, error) {
	if len(pcm) == 0 {
		return nil, errors.New("no audio samples")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == 0 {
		return nil, errors.New("no model loaded")
	}
	n := int32(len(pcm))
	var r uintptr
	if language == "" {
		r = e.lib.SessionTranscribe(e.session, pcm, n)
	} else {
		r = e.lib.SessionTranscribeLang(e.session, pcm, n, language)
	}
	if r == 0 {
		return nil, errors.New("transcription failed")
	}
	defer e.lib.ResultFree(r)
	return e.readResult(r), nil
}

// TranscribeVAD runs pcm through the loaded session, first slicing it into
// speech regions with the VAD model at vadModel (mono float32 PCM at
// sampleRate). Timestamps are remapped to the original audio.
func (e *Engine) TranscribeVAD(pcm []float32, sampleRate int, vadModel string, opts VADOptions, language string) (*Transcript, error) {
	if len(pcm) == 0 {
		return nil, errors.New("no audio samples")
	}
	if vadModel == "" {
		return nil, errors.New("no VAD model")
	}
	if e.lib == nil || (e.lib.SessionTranscribeVAD == nil && e.lib.SessionTranscribeVADLang == nil) {
		return nil, errors.New("VAD is not available in this library")
	}
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	if opts.NThreads <= 0 {
		opts.NThreads = 4
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == 0 {
		return nil, errors.New("no model loaded")
	}
	n := int32(len(pcm))
	var r uintptr
	switch {
	case language != "" && e.lib.SessionTranscribeVADLang != nil:
		r = e.lib.SessionTranscribeVADLang(e.session, pcm, n, int32(sampleRate), vadModel, &opts, language)
	case e.lib.SessionTranscribeVAD != nil:
		r = e.lib.SessionTranscribeVAD(e.session, pcm, n, int32(sampleRate), vadModel, &opts)
	default:
		r = e.lib.SessionTranscribeVADLang(e.session, pcm, n, int32(sampleRate), vadModel, &opts, "")
	}
	if r == 0 {
		return nil, errors.New("transcription with VAD failed")
	}
	defer e.lib.ResultFree(r)
	return e.readResult(r), nil
}

func (e *Engine) readResult(r uintptr) *Transcript {
	t := &Transcript{}
	nSeg := e.lib.ResultNSegments(r)
	for i := int32(0); i < nSeg; i++ {
		seg := Segment{
			T0:   e.lib.ResultSegmentT0(r, i),
			T1:   e.lib.ResultSegmentT1(r, i),
			Text: e.lib.ResultSegmentText(r, i),
		}
		if e.lib.ResultSegmentSpkr != nil {
			seg.Speaker = e.lib.ResultSegmentSpkr(r, i)
		}
		nWords := e.lib.ResultNWords(r, i)
		for w := int32(0); w < nWords; w++ {
			seg.Words = append(seg.Words, Word{
				Text: e.lib.ResultWordText(r, i, w),
				T0:   e.lib.ResultWordT0(r, i, w),
				T1:   e.lib.ResultWordT1(r, i, w),
				P:    e.lib.ResultWordP(r, i, w),
			})
		}
		t.Segments = append(t.Segments, seg)
	}
	return t
}

// Align refines word timestamps of transcript against pcm with the given
// aligner model. tOffsetCS shifts every timestamp (centiseconds).
func (e *Engine) Align(alignerModel, transcript string, pcm []float32, tOffsetCS int64, threads int) ([]AlignedWord, error) {
	if e.lib == nil || e.lib.AlignWords == nil {
		return nil, errors.New("alignment is not available in this library")
	}
	if alignerModel == "" {
		return nil, errors.New("no aligner model")
	}
	if transcript == "" {
		return nil, errors.New("empty transcript")
	}
	if len(pcm) == 0 {
		return nil, errors.New("no audio samples")
	}
	if threads <= 0 {
		threads = 4
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.lib.AlignWords(alignerModel, transcript, pcm, int32(len(pcm)), tOffsetCS, int32(threads))
	if r == 0 {
		return nil, errors.New("alignment failed")
	}
	defer e.lib.AlignResultFree(r)
	n := e.lib.AlignResultNWords(r)
	words := make([]AlignedWord, 0, n)
	for i := int32(0); i < n; i++ {
		w := AlignedWord{
			Text: e.lib.AlignResultWordText(r, i),
			T0:   e.lib.AlignResultWordT0(r, i),
			T1:   e.lib.AlignResultWordT1(r, i),
		}
		nChars := e.lib.AlignResultNChars(r, i)
		for c := int32(0); c < nChars; c++ {
			w.Chars = append(w.Chars, AlignedChar{
				Text: e.lib.AlignResultCharText(r, i, c),
				T0:   e.lib.AlignResultCharT0(r, i, c),
				T1:   e.lib.AlignResultCharT1(r, i, c),
			})
		}
		words = append(words, w)
	}
	return words, nil
}

// SetHotwords biases the decoder towards the given words. Qwen3 follows it as
// a system-turn hint.
func (e *Engine) SetHotwords(text string, boost float32) error {
	if e.lib == nil || e.lib.SessionSetHotwords == nil {
		return errors.New("hotwords are not available in this library")
	}
	if boost <= 0 {
		boost = 1.5
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == 0 {
		return errors.New("no model loaded")
	}
	if rc := e.lib.SessionSetHotwords(e.session, text, boost); rc < 0 {
		return fmt.Errorf("setting hotwords failed (rc=%d)", rc)
	}
	return nil
}

// SetAutochunk controls automatic chunking of long audio. chunkSeconds <= 0
// keeps the library's default (30 s).
func (e *Engine) SetAutochunk(enabled bool, chunkSeconds int) error {
	if e.lib == nil || e.lib.SessionSetAutochunk == nil {
		return errors.New("autochunk is not available in this library")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == 0 {
		return errors.New("no model loaded")
	}
	on := int32(0)
	if enabled {
		on = 1
	}
	if rc := e.lib.SessionSetAutochunk(e.session, on, int32(chunkSeconds)); rc < 0 {
		return fmt.Errorf("setting autochunk failed (rc=%d)", rc)
	}
	return nil
}

// Enhance denoises 16 kHz mono PCM with RNNoise, returning the filtered
// samples. When the library was built without RNNoise it returns the input
// unchanged.
func (e *Engine) Enhance(pcm []float32) ([]float32, error) {
	if len(pcm) == 0 {
		return nil, errors.New("no audio samples")
	}
	if e.lib == nil || e.lib.EnhanceAudioRNNoise == nil {
		return pcm, nil
	}
	out := make([]float32, len(pcm))
	e.mu.Lock()
	rc := e.lib.EnhanceAudioRNNoise(pcm, int32(len(pcm)), out, int32(len(out)))
	e.mu.Unlock()
	if rc != 0 {
		return pcm, fmt.Errorf("RNNoise unavailable (rc=%d)", rc)
	}
	return out, nil
}

// AlignUltra refines word boundaries with the experimental Ultra aligner: the
// base aligner GGUF plus a separately converted local-head GGUF. It takes at
// most 120 seconds of 16 kHz mono audio.
func (e *Engine) AlignUltra(alignerModel, headModel, transcript string, pcm []float32, threads int) ([]AlignedWord, error) {
	if e.lib == nil || e.lib.AlignWordsUltra == nil {
		return nil, errors.New("Ultra alignment is not available in this library")
	}
	if alignerModel == "" || headModel == "" {
		return nil, errors.New("Ultra alignment needs the base aligner and the local head")
	}
	if transcript == "" {
		return nil, errors.New("empty transcript")
	}
	if len(pcm) == 0 || len(pcm) > 120*16000 {
		return nil, errors.New("Ultra alignment takes at most 120 seconds of audio")
	}
	if threads <= 0 {
		threads = 4
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.lib.AlignWordsUltra(alignerModel, headModel, transcript, pcm, int32(len(pcm)), int32(threads))
	if r == 0 {
		return nil, errors.New("Ultra alignment failed")
	}
	defer e.lib.UltraResultFree(r)
	n := e.lib.UltraResultNWords(r)
	words := make([]AlignedWord, 0, n)
	for i := int32(0); i < n; i++ {
		start := e.lib.UltraResultWordStart(r, i)
		end := e.lib.UltraResultWordEnd(r, i)
		words = append(words, AlignedWord{
			Text: e.lib.UltraResultWordText(r, i),
			T0:   int64(math.Round(start / 10)), // milliseconds to centiseconds
			T1:   int64(math.Round(end / 10)),
		})
	}
	return words, nil
}

// FreeAlignerCache releases the process-wide aligner cache.
func (e *Engine) FreeAlignerCache() {
	if e.lib != nil && e.lib.FreeAlignerCache != nil {
		e.lib.FreeAlignerCache()
	}
}
