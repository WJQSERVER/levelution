// Package app is Levelution's window: its state, its views and the work
// behind them.
package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"levelution/config"
	"levelution/crispasr"
	"levelution/locales"
	"levelution/models"
)

// ModelFile is one model file found in the model directory.
type ModelFile struct {
	Path    string
	Name    string
	Backend string
	Quant   string // declared by the GGUF metadata
	Size    int64
}

// App holds the window's state in signals, so that the view runs once and
// only what reads a changed signal is made again.
type App struct {
	engine  *crispasr.Engine
	libPath string
	libErr  error

	page *ui.Signal[string]

	// Settings, shared by every page.
	threads      *ui.Signal[float64]
	useGPU       *ui.Signal[bool]
	flashAttn    *ui.Signal[bool]
	gpuLayers    *ui.Signal[float64]
	language     *ui.Signal[string]
	appearance   *ui.Signal[string]
	denoise      *ui.Signal[bool]
	advancedOpen *ui.Signal[bool]
	fontChoice   *ui.Signal[string]
	fontPath     *ui.Signal[string]
	fontFamilies *ui.Signal[[]ui.FontFamily]
	alignerFiles map[string]bool
	ultraHead    *ui.Signal[string]

	// Media tools and video.
	ffmpegPath       *ui.Signal[string]
	ffprobePath      *ui.Signal[string]
	mediaToolsStatus *ui.Signal[string]
	mediaReport      *ui.Signal[string]
	envOpen          *ui.Signal[bool]
	videoPath        *ui.Signal[string]
	mediaDuration    *ui.Signal[float64]
	clipStart        *ui.Signal[float64]
	clipEnd          *ui.Signal[float64]
	videoProgress    *ui.Signal[float64]
	videoRunning     *ui.Signal[bool]
	burnCancelMu     sync.Mutex
	burnCancel       context.CancelFunc

	// Updates.
	updateStatus     *ui.Signal[string]
	updateVersion    *ui.Signal[string]
	updateChecking   *ui.Signal[bool]
	updateInstalling *ui.Signal[bool]
	updateProgress   *ui.Signal[float64]

	// Audio preprocessing chain.
	afOpen     *ui.Signal[bool]
	afOn       *ui.Signal[bool]
	afTrim     *ui.Signal[bool]
	afHighPass *ui.Signal[float64]
	afDenoise  *ui.Signal[bool]
	afComp     *ui.Signal[bool]
	afLimit    *ui.Signal[bool]
	afLoudnorm *ui.Signal[bool]
	afVolume   *ui.Signal[float64]
	afEQ       *ui.Signal[bool]
	afEQFreq   *ui.Signal[float64]
	afEQWidth  *ui.Signal[float64]
	afEQGain   *ui.Signal[float64]
	afFadeIn   *ui.Signal[float64]
	afFadeOut  *ui.Signal[float64]

	// Export encoding and presets.
	encOpen         *ui.Signal[bool]
	decHW           *ui.Signal[string]
	encVideoCodec   *ui.Signal[string]
	encCRF          *ui.Signal[float64]
	encPreset       *ui.Signal[string]
	encWidth        *ui.Signal[float64]
	encHeight       *ui.Signal[float64]
	encFPS          *ui.Signal[float64]
	encAudioCodec   *ui.Signal[string]
	encAudioBitrate *ui.Signal[string]
	encAudioRate    *ui.Signal[string]
	encChannels     *ui.Signal[string]
	presets         *ui.Signal[[]encodePreset]
	presetChoice    *ui.Signal[string]
	presetName      *ui.Signal[string]
	presetStatus    *ui.Signal[string]

	// Video effects.
	veOpen       *ui.Signal[bool]
	veBrightness *ui.Signal[float64]
	veContrast   *ui.Signal[float64]
	veSaturation *ui.Signal[float64]
	veBlur       *ui.Signal[float64]
	veSharpen    *ui.Signal[float64]
	veDenoise    *ui.Signal[bool]
	veRotate     *ui.Signal[string]
	veFlipH      *ui.Signal[bool]
	veFlipV      *ui.Signal[bool]
	veFadeIn     *ui.Signal[float64]
	veFadeOut    *ui.Signal[float64]

	// Blind image watermark.
	iwOpen     *ui.Signal[bool]
	iwImage    *ui.Signal[string]
	iwText     *ui.Signal[string]
	iwPassword *ui.Signal[string]
	iwBitLen   *ui.Signal[float64]
	iwStatus   *ui.Signal[string]
	iwRunning  *ui.Signal[bool]

	// Edit page.
	wmOpen       *ui.Signal[bool]
	wmOn         *ui.Signal[bool]
	wmPath       *ui.Signal[string]
	wmPosition   *ui.Signal[string]
	wmOpacity    *ui.Signal[float64]
	wmMargin     *ui.Signal[float64]
	editClips    *ui.Signal[[]EditClip]
	editSelected *ui.Signal[int]
	editStart    *ui.Signal[float64]
	editIn       *ui.Signal[float64]
	editOut      *ui.Signal[float64]
	editRunning  *ui.Signal[bool]
	editProgress *ui.Signal[float64]
	editStatus   *ui.Signal[string]
	editCancelMu sync.Mutex
	editCancel   context.CancelFunc
	nextClipID   int

	// Preview player for the edit timeline.
	previewPlayer *ui.Signal[*ui.VideoPlayer]
	previewPath   string
	previewMuted  *ui.Signal[bool]
	// The clip the preview shows and where on the timeline it was last put.
	previewClipID int
	previewSec    float64
	// The preview's clock while the timeline plays.
	previewPlay    atomic.Bool
	previewGen     atomic.Int64
	previewBaseSec atomic.Int64 // playhead at the base, in nanoseconds
	previewBaseAt  atomic.Int64 // when the base was set, Unix nanoseconds
	previewPlaying *ui.Signal[bool]
	// The monitor's effect shader, compiled once, and the watermark it
	// shows.
	previewShader   *shader.Shader
	previewValues   *shader.Values
	previewUniforms previewUniforms
	wmImage         *ui.Signal[ui.ImageSource]

	// Subtitle track.
	subs        *ui.Signal[[]SubtitleCue]
	subSelected *ui.Signal[int]
	subStart    *ui.Signal[float64]
	subEnd      *ui.Signal[float64]
	subText     *ui.Signal[string]
	subSize     *ui.Signal[float64]
	subPos      *ui.Signal[string]
	subOpen     *ui.Signal[bool]
	subStatus   *ui.Signal[string]
	nextSubID   int

	// Timeline.
	timelineZoom *ui.Signal[float64]
	playhead     *ui.Signal[float64]
	waveRevision *ui.Signal[int]
	waveMu       sync.Mutex
	waveforms    map[string][]wavePeak
	scrubbing    bool
	scrollX      *ui.Signal[float64]
	showWaves    *ui.Signal[bool]
	timelineW    float32
	dragMode     int
	dragKind     int
	dragIndex    int
	dragStartX   float32
	dragStartPos float64
	dragIn       float64
	dragOut      float64
	dragSubStart float64
	dragSubEnd   float64

	// Transcribe page.
	mediaPath     *ui.Signal[string]
	mediaInfo     *ui.Signal[string]
	modelName     *ui.Signal[string]
	alignerName   *ui.Signal[string]
	vadOn         *ui.Signal[bool]
	vadModel      *ui.Signal[string]
	vadThreshold  *ui.Signal[float64]
	vadMinSpeech  *ui.Signal[float64]
	vadMinSilence *ui.Signal[float64]
	vadPad        *ui.Signal[float64]
	hotwords      *ui.Signal[string]
	autoChunk     *ui.Signal[bool]
	alignOffset   *ui.Signal[float64]
	running       *ui.Signal[bool]
	progress      *ui.Signal[float64]
	status        *ui.Signal[string]
	segments      *ui.Signal[[]crispasr.Segment]
	aligned       *ui.Signal[[]crispasr.AlignedWord]
	transcript    *ui.Signal[string]
	resultTab     *ui.Signal[int]

	pcmMu sync.Mutex
	pcm   []float32

	// Models page.
	modelDir         *ui.Signal[string]
	models           *ui.Signal[[]ModelFile]
	downloading      *ui.Signal[bool]
	downloadProgress *ui.Signal[float64]
	downloadStatus   *ui.Signal[string]

	// Quantization choice for the model downloads.
	quantTarget  *ui.Signal[string]
	quantChoice  *ui.Signal[string]
	quantChoices *ui.Signal[[]models.QuantChoice]
	quantStatus  *ui.Signal[string]
	hfMu         sync.Mutex
	hfCache      map[string][]models.HFFile
	backends     map[string]bool // backends the loaded library supports

	saveMu    sync.Mutex
	saveTimer *time.Timer
}

// New builds the app state and loads the CrispASR library.
func New() *App {
	p := loadPrefs()
	langLabel := p.Language
	if langLabel == "" {
		langLabel = languageChoices[0].Label
	}
	a := &App{
		page:             ui.NewSignal("transcribe"),
		threads:          ui.NewSignal(p.Threads),
		useGPU:           ui.NewSignal(p.UseGPU),
		flashAttn:        ui.NewSignal(p.FlashAttention),
		gpuLayers:        ui.NewSignal(p.GPULayers),
		language:         ui.NewSignal(langLabel),
		appearance:       ui.NewSignal(appearanceLabel(p.Appearance)),
		denoise:          ui.NewSignal(p.Denoise),
		advancedOpen:     ui.NewSignal(false),
		fontChoice:       ui.NewSignal(fontFamilyLabel(p.FontFamily)),
		fontPath:         ui.NewSignal(p.FontPath),
		fontFamilies:     newSliceSignal[ui.FontFamily](),
		alignerFiles:     map[string]bool{},
		ultraHead:        ui.NewSignal(p.UltraHeadPath),
		ffmpegPath:       ui.NewSignal(p.FFmpegPath),
		ffprobePath:      ui.NewSignal(p.FFprobePath),
		mediaToolsStatus: ui.NewSignal(""),
		mediaReport:      ui.NewSignal(""),
		envOpen:          ui.NewSignal(false),
		videoPath:        ui.NewSignal(""),
		mediaDuration:    ui.NewSignal(0.0),
		clipStart:        ui.NewSignal(0.0),
		clipEnd:          ui.NewSignal(0.0),
		videoProgress:    ui.NewSignal(0.0),
		videoRunning:     ui.NewSignal(false),
		updateStatus:     ui.NewSignal(""),
		updateVersion:    ui.NewSignal(""),
		updateChecking:   ui.NewSignal(false),
		updateInstalling: ui.NewSignal(false),
		updateProgress:   ui.NewSignal(0.0),
		afOpen:           ui.NewSignal(false),
		afOn:             ui.NewSignal(false),
		afTrim:           ui.NewSignal(false),
		afHighPass:       ui.NewSignal(0.0),
		afDenoise:        ui.NewSignal(false),
		afComp:           ui.NewSignal(false),
		afLimit:          ui.NewSignal(false),
		afLoudnorm:       ui.NewSignal(false),
		afVolume:         ui.NewSignal(0.0),
		afEQ:             ui.NewSignal(false),
		afEQFreq:         ui.NewSignal(1000.0),
		afEQWidth:        ui.NewSignal(1.0),
		afEQGain:         ui.NewSignal(0.0),
		afFadeIn:         ui.NewSignal(0.0),
		afFadeOut:        ui.NewSignal(0.0),
		encOpen:          ui.NewSignal(false),
		decHW:            ui.NewSignal(hwLabel(p.DecodeHW)),
		encVideoCodec:    ui.NewSignal("H.264"),
		encCRF:           ui.NewSignal(20.0),
		encPreset:        ui.NewSignal("veryfast"),
		encWidth:         ui.NewSignal(0.0),
		encHeight:        ui.NewSignal(0.0),
		encFPS:           ui.NewSignal(0.0),
		encAudioCodec:    ui.NewSignal("AAC"),
		encAudioBitrate:  ui.NewSignal("192k"),
		encAudioRate:     ui.NewSignal("48000"),
		encChannels:      ui.NewSignal("2"),
		presets:          newSliceSignal[encodePreset](),
		presetChoice:     ui.NewSignal(""),
		presetName:       ui.NewSignal(""),
		presetStatus:     ui.NewSignal(""),
		veOpen:           ui.NewSignal(false),
		veBrightness:     ui.NewSignal(0.0),
		veContrast:       ui.NewSignal(1.0),
		veSaturation:     ui.NewSignal(1.0),
		veBlur:           ui.NewSignal(0.0),
		veSharpen:        ui.NewSignal(0.0),
		veDenoise:        ui.NewSignal(false),
		veRotate:         ui.NewSignal("0°"),
		veFlipH:          ui.NewSignal(false),
		veFlipV:          ui.NewSignal(false),
		veFadeIn:         ui.NewSignal(0.0),
		veFadeOut:        ui.NewSignal(0.0),
		iwOpen:           ui.NewSignal(false),
		iwImage:          ui.NewSignal(""),
		iwText:           ui.NewSignal(""),
		iwPassword:       ui.NewSignal(""),
		iwBitLen:         ui.NewSignal(0.0),
		iwStatus:         ui.NewSignal(""),
		iwRunning:        ui.NewSignal(false),
		wmOpen:           ui.NewSignal(false),
		wmOn:             ui.NewSignal(p.WatermarkOn),
		wmPath:           ui.NewSignal(p.WatermarkPath),
		wmPosition:       ui.NewSignal(wmPositionLabel(p.WatermarkPosition)),
		wmOpacity:        ui.NewSignal(p.WatermarkOpacity),
		wmMargin:         ui.NewSignal(p.WatermarkMargin),
		editClips:        newSliceSignal[EditClip](),
		editSelected:     ui.NewSignal(0),
		editStart:        ui.NewSignal(0.0),
		editIn:           ui.NewSignal(0.0),
		editOut:          ui.NewSignal(0.0),
		editRunning:      ui.NewSignal(false),
		editProgress:     ui.NewSignal(0.0),
		editStatus:       ui.NewSignal(""),
		previewPlayer:    ui.NewSignal[*ui.VideoPlayer](nil),
		previewMuted:     ui.NewSignal(false),
		previewClipID:    -1,
		previewPlaying:   ui.NewSignal(false),
		wmImage:          ui.NewSignal[ui.ImageSource](nil),
		subs:             newSliceSignal[SubtitleCue](),
		subSelected:      ui.NewSignal(0),
		subStart:         ui.NewSignal(0.0),
		subEnd:           ui.NewSignal(0.0),
		subText:          ui.NewSignal(""),
		subSize:          ui.NewSignal(18.0),
		subPos:           ui.NewSignal("底部"),
		subOpen:          ui.NewSignal(true),
		subStatus:        ui.NewSignal(""),
		timelineZoom:     ui.NewSignal(40.0),
		playhead:         ui.NewSignal(0.0),
		waveRevision:     ui.NewSignal(0),
		waveforms:        map[string][]wavePeak{},
		scrollX:          ui.NewSignal(0.0),
		showWaves:        ui.NewSignal(true),
		mediaPath:        ui.NewSignal(""),
		mediaInfo:        ui.NewSignal(""),
		modelName:        ui.NewSignal(""),
		alignerName:      ui.NewSignal(""),
		vadOn:            ui.NewSignal(p.VADOn),
		vadModel:         ui.NewSignal(p.VADModel),
		vadThreshold:     ui.NewSignal(p.VADThreshold),
		vadMinSpeech:     ui.NewSignal(p.VADMinSpeech),
		vadMinSilence:    ui.NewSignal(p.VADMinSilence),
		vadPad:           ui.NewSignal(p.VADSpeechPad),
		hotwords:         ui.NewSignal(p.Hotwords),
		autoChunk:        ui.NewSignal(p.AutoChunk),
		alignOffset:      ui.NewSignal(p.AlignOffsetSec),
		running:          ui.NewSignal(false),
		progress:         ui.NewSignal(0.0),
		status:           ui.NewSignal(locales.StatusReady()),
		segments:         newSliceSignal[crispasr.Segment](),
		aligned:          newSliceSignal[crispasr.AlignedWord](),
		transcript:       ui.NewSignal(""),
		resultTab:        ui.NewSignal(0),
		modelDir:         ui.NewSignal(""),
		models:           newSliceSignal[ModelFile](),
		downloading:      ui.NewSignal(false),
		downloadProgress: ui.NewSignal(0.0),
		downloadStatus:   ui.NewSignal(""),
		quantTarget:      ui.NewSignal(""),
		quantChoice:      ui.NewSignal(""),
		quantChoices:     newSliceSignal[models.QuantChoice](),
		quantStatus:      ui.NewSignal(""),
		hfCache:          map[string][]models.HFFile{},
		backends:         map[string]bool{},
	}

	// A portable install keeps everything, models included, inside its
	// folder.
	portableDir, portable := config.Portable()
	lib, path, err := crispasr.LoadDefault()
	if err != nil {
		a.libErr = err
	} else {
		a.libPath = path
		a.engine = crispasr.NewEngine(lib)
		for _, b := range lib.AvailableBackends() {
			a.backends[b] = true
		}
		cacheOverride := ""
		if portable {
			cacheOverride = filepath.Join(portableDir, "models")
		}
		if dir := lib.ModelCacheDir(cacheOverride); dir != "" {
			a.modelDir.Set(dir)
		}
	}
	if portable {
		a.modelDir.Set(filepath.Join(portableDir, "models"))
	} else if a.modelDir.Peek() == "" {
		a.modelDir.Set(defaultModelDir())
	}
	if ts := a.quantTargets(); len(ts) > 0 {
		a.quantTarget.Set(ts[0].Label)
	}
	// A saved custom font is registered before the window opens.
	if p.FontFamily == customFontFamily && p.FontPath != "" {
		if err := registerFont(p.FontPath); err != nil {
			a.fontChoice.Set(fontFamilyLabel(""))
		}
	}
	if a.engine != nil {
		// Known aligner files, so a wav2vec2 aligner whose name does not
		// say "align" is still treated as one.
		for _, key := range []string{"qwen3-forced-aligner", "wav2vec2-aligner-ja"} {
			if entry, ok := a.engine.Lib().Lookup(key); ok {
				a.alignerFiles[entry.Filename] = true
			}
		}
	}
	a.scanModels()
	a.loadPresets()
	return a
}

// scrollPage wraps a page so it scrolls when the window is short.
func scrollPage(fn func()) ui.Element {
	return ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(scrollPageStyle).Children(fn)
	})
}

// View makes the window's interface.
func (a *App) View() {
	// These need the running app; view tests run the rest without one.
	if mygo.App.IsReady() {
		ui.Effect(func() { a.scheduleSave(a.prefsSnapshot(true)) })
		ui.Watch(func() string { return a.appearance.Get() },
			func(string, string) { a.ApplyAppearance() })
	}
	// The font is a property of the whole window: changing it remakes the UI.
	ui.DynamicOn(func() string { return a.fontChoice.Get() }, func(string) {
		ui.Row().Style(rootStyle, fontAttr(a.fontFamily())).Children(func() {
			ui.Sidebar(a.page, func() {
				ui.SidebarSection(locales.AppTitle(), nil, func() {
					ui.SidebarItem("transcribe", nil, locales.NavTranscribe())
					ui.SidebarItem("edit", nil, locales.NavEdit())
					ui.SidebarItem("models", nil, locales.NavModels())
					ui.SidebarItem("settings", nil, locales.NavSettings())
				})
			}).Style(s.Width(200), s.Height(s.Fill))

			ui.Column().Style(contentStyle).Children(func() {
				ui.Show(func() bool { return a.page.Get() == "transcribe" }, a.transcribePage)
				ui.Show(func() bool { return a.page.Get() == "edit" }, a.editPage)
				ui.Show(func() bool { return a.page.Get() == "models" }, a.modelsPage)
				ui.Show(func() bool { return a.page.Get() == "settings" }, a.settingsPage)
			})
		})
	})
}

// --- shared state helpers -------------------------------------------------

func newSliceSignal[T any]() *ui.Signal[[]T] {
	return ui.NewSignalFunc([]T(nil), func(prev, next []T) bool { return false })
}

func (a *App) threadsValue() int {
	n := int(a.threads.Peek())
	if n < 1 {
		return 1
	}
	return n
}

// modelOptions are the model files, without aligners, for the model select.
func (a *App) modelOptions() []string {
	var out []string
	for _, m := range a.models.Peek() {
		if a.isAligner(m) || isVADFile(m.Name) {
			continue
		}
		out = append(out, m.Name)
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// alignerOptions are the aligner files for the aligner select.
func (a *App) alignerOptions() []string {
	out := []string{""}
	for _, m := range a.models.Peek() {
		if a.isAligner(m) && !isVADFile(m.Name) {
			out = append(out, m.Name)
		}
	}
	return out
}

func (a *App) isAligner(m ModelFile) bool {
	if isVADFile(m.Name) {
		return false
	}
	if a.alignerFiles[m.Name] {
		return true
	}
	n := strings.ToLower(m.Name)
	if strings.Contains(n, "aligner") || strings.Contains(n, "align") {
		return true
	}
	// Every quantization of a known aligner is an aligner too.
	base := models.QuantBase(m.Name)
	for known := range a.alignerFiles {
		if models.QuantBase(known) == base {
			return true
		}
	}
	return false
}

func (a *App) modelByName(name string) (ModelFile, bool) {
	for _, m := range a.models.Peek() {
		if m.Name == name {
			return m, true
		}
	}
	return ModelFile{}, false
}

// scanModels rereads the model directory.
func (a *App) scanModels() {
	dir := a.modelDir.Peek()
	entries, err := os.ReadDir(dir)
	if err != nil {
		a.models.Set(nil)
		return
	}
	var list []ModelFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		vad := isVADFile(name)
		if !vad && !strings.HasSuffix(strings.ToLower(name), ".gguf") {
			continue
		}
		path := filepath.Join(dir, name)
		if path == a.ultraHead.Peek() || isUltraHeadFile(name) {
			// The Ultra aligner's local head is a sidecar, not a model.
			continue
		}
		m := ModelFile{Path: path, Name: name}
		if info, err := e.Info(); err == nil {
			m.Size = info.Size()
		}
		if vad {
			m.Backend = "vad"
		} else if a.engine != nil {
			m.Backend = a.engine.Lib().DetectBackend(path)
		}
		if !vad && strings.HasSuffix(strings.ToLower(name), ".gguf") {
			if q, err := models.GGUFQuantLevel(path); err == nil {
				m.Quant = q
			}
		}
		list = append(list, m)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	a.models.Set(list)

	// Seed the selects with a Qwen3 model and an aligner when they are empty.
	if a.modelName.Peek() == "" {
		for _, m := range list {
			if a.isAligner(m) || isVADFile(m.Name) {
				continue
			}
			if m.Backend == "qwen3" || strings.Contains(strings.ToLower(m.Name), "qwen3") {
				a.modelName.Set(m.Name)
				break
			}
		}
	}
	if a.alignerName.Peek() == "" {
		for _, m := range list {
			if a.isAligner(m) && !isVADFile(m.Name) {
				a.alignerName.Set(m.Name)
				break
			}
		}
	}
}

// ensureModelEntry adds a model picked outside the model directory to the list.
func (a *App) ensureModelEntry(path string) {
	name := filepath.Base(path)
	for _, m := range a.models.Peek() {
		if m.Name == name {
			return
		}
	}
	m := ModelFile{Path: path, Name: name}
	if info, err := os.Stat(path); err == nil {
		m.Size = info.Size()
	}
	if a.engine != nil {
		m.Backend = a.engine.Lib().DetectBackend(path)
	}
	list := append(a.models.Peek(), m)
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	a.models.Set(list)
}

func (a *App) pcmSnapshot() []float32 {
	a.pcmMu.Lock()
	defer a.pcmMu.Unlock()
	return a.pcm
}

func (a *App) setPCM(pcm []float32) {
	a.pcmMu.Lock()
	a.pcm = pcm
	a.pcmMu.Unlock()
}

// --- formatting -----------------------------------------------------------

func formatTime(cs int64) string {
	if cs < 0 {
		cs = 0
	}
	h := cs / 360000
	m := (cs % 360000) / 6000
	sec := (cs % 6000) / 100
	frac := cs % 100
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, sec, frac)
	}
	return fmt.Sprintf("%02d:%02d.%02d", m, sec, frac)
}

func formatSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func defaultModelDir() string {
	if d := os.Getenv("CRISPASR_CACHE_DIR"); d != "" {
		return d
	}
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "crispasr")
	}
	return "."
}

// --- styles ---------------------------------------------------------------

var (
	rootStyle       = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	contentStyle    = s.Of(s.Grow(1), s.Height(s.Fill))
	pageStyle       = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(10))
	scrollPageStyle = s.Of(s.Width(s.Fill), s.Padding(16), s.Gap(10))
	rowStyle        = s.Of(s.Gap(8), s.Align(s.Center))
	headingStyle    = s.Of(s.FontSize(22), s.FontWeight(s.Bold))
	mutedStyle      = s.TextColor(s.Palette.TextMuted)
	monoStyle       = s.Of(s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
)
