package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"levelution/crispasr"
	"levelution/locales"
)

func TestViewNavigation(t *testing.T) {
	a := New()
	tt := ui.NewTester(a.View, 1100, 720)
	if !tt.HasText(locales.TranscribeHeading()) {
		t.Fatalf("transcribe page not shown, texts: %q", tt.Texts())
	}
	if err := tt.Click(locales.NavModels()); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(locales.ModelsHeading()) {
		t.Errorf("models page not shown after clicking, texts: %q", tt.Texts())
	}
	if err := tt.Click(locales.NavEdit()); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(locales.EditHeading()) {
		t.Errorf("edit page not shown after clicking, texts: %q", tt.Texts())
	}
	if err := tt.Click(locales.NavSettings()); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(locales.SettingsHeading()) {
		t.Errorf("settings page not shown after clicking, texts: %q", tt.Texts())
	}
}

func TestExportFormats(t *testing.T) {
	segs := []crispasr.Segment{
		{T0: 0, T1: 150, Text: "你好"},
		{T0: 150, T1: 320, Text: "世界"},
	}
	srt, err := exportData("out.srt", segs, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "1\n00:00:00,000 --> 00:00:01,500\n你好\n\n2\n00:00:01,500 --> 00:00:03,200\n世界\n\n"
	if string(srt) != want {
		t.Errorf("srt = %q, want %q", srt, want)
	}
	vtt, err := exportData("out.vtt", segs, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(vtt), "WEBVTT\n\n00:00:00.000 --> 00:00:01.500\n") {
		t.Errorf("vtt = %q", vtt)
	}
	txt, err := exportData("out.txt", segs, nil, "full text")
	if err != nil {
		t.Fatal(err)
	}
	if string(txt) != "full text" {
		t.Errorf("txt = %q", txt)
	}
	if _, err := exportData("out.xyz", segs, nil, ""); err == nil {
		t.Error("unknown extension did not fail")
	}
}

func TestExportFallsBackToWords(t *testing.T) {
	words := []crispasr.AlignedWord{
		{Text: "hello", T0: 10, T1: 40},
	}
	out, err := exportData("a.srt", nil, words, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "00:00:00,100 --> 00:00:00,400\nhello") {
		t.Errorf("srt = %q", out)
	}
}

func TestEditOperations(t *testing.T) {
	a := New()
	a.editClips.Set([]EditClip{
		{ID: 1, Name: "a.mp4", Duration: 10},
		{ID: 2, Name: "b.mp4", Duration: 5},
		{ID: 3, Name: "c.wav", Duration: 8},
	})

	a.editSelected.Set(1)
	a.removeClip()
	if got := a.editClips.Peek(); len(got) != 2 || got[1].ID != 3 {
		t.Fatalf("after removing: %+v", got)
	}

	// Unlinking makes a separate video and audio clip.
	a.editSelected.Set(3)
	a.unlinkClip()
	got := a.editClips.Peek()
	if len(got) != 3 || got[1].Track != trackVideo || got[2].Track != trackAudio || got[1].ID == got[2].ID {
		t.Fatalf("after unlinking: %+v", got)
	}

	a.editSelected.Set(2)
	a.editIn.Set(1)
	a.editOut.Set(4)
	a.applyClipTimes()
	if c := a.editClips.Peek()[0]; c.In != 1 || c.Out != 4 || c.length() != 3 {
		t.Errorf("after applying times: %+v", c)
	}

	// An out point before the in point is rejected.
	a.editIn.Set(5)
	a.editOut.Set(2)
	a.applyClipTimes()
	if c := a.editClips.Peek()[0]; c.In != 1 || c.Out != 4 {
		t.Errorf("invalid times were applied: %+v", c)
	}
}

func TestClipLength(t *testing.T) {
	cases := []struct {
		c    EditClip
		want float64
	}{
		{EditClip{Duration: 10, In: 2, Out: 0}, 8},
		{EditClip{Duration: 10, In: 2, Out: 5}, 3},
		{EditClip{Duration: 0}, 0},
		{EditClip{Duration: 10, In: 12}, 0},
	}
	for _, c := range cases {
		if got := c.c.length(); got != c.want {
			t.Errorf("%+v length = %v, want %v", c.c, got, c.want)
		}
	}
}

func TestLayoutClips(t *testing.T) {
	starts, total := layoutClips([]EditClip{
		{Duration: 10, Start: 0},
		{Duration: 3, Start: 10},
	})
	if total != 13 || starts[0] != 0 || starts[1] != 10 {
		t.Errorf("starts %v total %v", starts, total)
	}
}

func TestTickStep(t *testing.T) {
	cases := map[float32]float64{200: 1, 80: 2, 40: 5, 20: 10, 8: 30, 2: 60}
	for pps, want := range cases {
		if got := tickStep(pps); got != want {
			t.Errorf("tickStep(%v) = %v, want %v", pps, got, want)
		}
	}
}

func TestClock(t *testing.T) {
	if got := clock(75.4); got != "1:15" {
		t.Errorf("clock(75.4) = %q", got)
	}
	if got := clock(-1); got != "0:00" {
		t.Errorf("clock(-1) = %q", got)
	}
}

func TestSnapTo(t *testing.T) {
	if got := snapTo(1.04, []float64{1}, 0.1); got != 1 {
		t.Errorf("snapTo = %v, want 1", got)
	}
	if got := snapTo(1.4, []float64{1}, 0.1); got != 1.4 {
		t.Errorf("snapTo = %v, want 1.4", got)
	}
}

func TestDragMove(t *testing.T) {
	a := New()
	a.editClips.Set([]EditClip{
		{ID: 1, Duration: 10, Start: 0},
		{ID: 2, Duration: 10, Start: 10},
	})
	a.timelineZoom.Set(10)
	a.dragIndex = 0
	a.dragStartX = timelineHeaderW
	a.dragStartPos = 0
	a.dragMove(timelineHeaderW+250, 10) // +25 s
	if got := a.editClips.Peek()[0].Start; got != 25 {
		t.Errorf("start = %v, want 25", got)
	}
	// Dragging left of zero clamps.
	a.dragStartX = timelineHeaderW
	a.dragStartPos = 0
	a.dragMove(timelineHeaderW-100, 10)
	if got := a.editClips.Peek()[0].Start; got != 0 {
		t.Errorf("clamped start = %v, want 0", got)
	}
}

func TestDragTrim(t *testing.T) {
	a := New()
	a.editClips.Set([]EditClip{{ID: 1, Duration: 20, In: 0, Out: 10}})
	a.timelineZoom.Set(10)
	a.dragIndex = 0
	a.dragMode = dragTrimRight
	a.dragStartX = 100
	a.dragStartPos = 0
	a.dragIn, a.dragOut = 0, 10
	a.dragTrim(120, 10) // +2 s
	if got := a.editClips.Peek()[0].Out; got != 12 {
		t.Errorf("out = %v, want 12", got)
	}
	a.dragMode = dragTrimLeft
	a.dragStartX = 100
	a.dragStartPos = 0
	a.dragIn, a.dragOut = 0, 12
	a.dragTrim(130, 10) // in +3 s, start +3 s
	got := a.editClips.Peek()[0]
	if got.In != 3 || got.Start != 3 {
		t.Errorf("in = %v start = %v, want 3 and 3", got.In, got.Start)
	}
}

func TestPeakWindow(t *testing.T) {
	c := EditClip{In: 1, Out: 3}
	if from, to := peakWindow(500, c); from != 50 || to != 150 {
		t.Errorf("window = %d..%d, want 50..150", from, to)
	}
	c.Out = 0
	if from, to := peakWindow(500, c); from != 50 || to != 500 {
		t.Errorf("open window = %d..%d, want 50..500", from, to)
	}
	c.In = 20
	if from, to := peakWindow(500, c); from != 500 || to != 500 {
		t.Errorf("beyond window = %d..%d, want 500..500", from, to)
	}
}

func TestWatermarkSpec(t *testing.T) {
	a := New()
	if a.watermarkSpec() != nil {
		t.Error("watermark off but a spec exists")
	}
	a.wmOn.Set(true)
	a.wmPath.Set("/tmp/logo.png")
	a.wmPosition.Set(wmPositionLabel("top-left"))
	a.wmOpacity.Set(0.5)
	a.wmMargin.Set(8)
	got := a.watermarkSpec()
	if got == nil || got.ImagePath != "/tmp/logo.png" || got.Position != "top-left" ||
		got.Margin != 8 || got.Opacity != 0.5 {
		t.Errorf("spec = %+v", got)
	}
	a.wmOn.Set(false)
	if a.watermarkSpec() != nil {
		t.Error("disabled watermark still has a spec")
	}
}

func TestWmPositionRoundTrip(t *testing.T) {
	for _, code := range []string{"bottom-right", "bottom-left", "top-right", "top-left", "center"} {
		if got := wmPositionCode(wmPositionLabel(code)); got != code {
			t.Errorf("wmPositionCode(wmPositionLabel(%q)) = %q", code, got)
		}
	}
}

func TestVideoFiltersMapping(t *testing.T) {
	a := New()
	if a.videoFilters() != nil {
		t.Error("default effects should be off")
	}
	a.veBrightness.Set(0.2)
	f := a.videoFilters()
	if f == nil || f.Brightness != 0.2 {
		t.Fatalf("filters = %+v", f)
	}
	a.veRotate.Set("90°")
	if got := a.videoFilters().Rotate90; got != 1 {
		t.Errorf("turns = %d, want 1", got)
	}
	a.veFadeIn.Set(1.5)
	if got := a.videoFilters().FadeIn; got != 1500*time.Millisecond {
		t.Errorf("fade in = %v", got)
	}
}

func TestSeedFromPassword(t *testing.T) {
	if seedFromPassword("") != 1 {
		t.Error("empty password should use the default seed")
	}
	if seedFromPassword("abc") != seedFromPassword("abc") {
		t.Error("the same password gave different seeds")
	}
	if seedFromPassword("abc") == seedFromPassword("abd") {
		t.Error("different passwords gave the same seed")
	}
}

func TestEncodeOptions(t *testing.T) {
	a := New()
	o := a.encodeOptions()
	if o.VideoCodec != "h264" || o.CRF != 20 || o.Preset != "veryfast" ||
		o.AudioCodec != "aac" || o.AudioRate != 48000 || o.AudioChannels != 2 {
		t.Errorf("defaults = %+v", o)
	}
	a.encVideoCodec.Set("H.265")
	a.encCRF.Set(28)
	a.encAudioCodec.Set("MP3")
	a.encAudioRate.Set("44100")
	a.encChannels.Set("1")
	o = a.encodeOptions()
	if o.VideoCodec != "h265" || o.CRF != 28 || o.AudioCodec != "libmp3lame" ||
		o.AudioRate != 44100 || o.AudioChannels != 1 {
		t.Errorf("options = %+v", o)
	}
}

func TestPresetRoundTrip(t *testing.T) {
	t.Setenv("LEVELUTION_CONFIG_DIR", t.TempDir())
	a := New()
	a.encCRF.Set(33)
	a.encPreset.Set("slow")
	a.presetName.Set("测试预设")
	a.savePreset()
	if got := a.presets.Peek(); len(got) != 1 || got[0].Name != "测试预设" {
		t.Fatalf("presets = %+v", got)
	}
	a.encCRF.Set(20)
	a.encPreset.Set("veryfast")
	a.applyPreset("测试预设")
	if a.encCRF.Peek() != 33 || a.encPreset.Peek() != "slow" {
		t.Errorf("applied crf %v preset %q", a.encCRF.Peek(), a.encPreset.Peek())
	}
	a.presetChoice.Set("测试预设")
	a.deletePreset()
	if got := a.presets.Peek(); len(got) != 0 {
		t.Errorf("presets after delete = %+v", got)
	}
}

func TestAlignerVariants(t *testing.T) {
	a := New()
	a.alignerFiles["wav2vec2-large-xlsr-53-japanese-q4_k.gguf"] = true
	if !a.isAligner(ModelFile{Name: "wav2vec2-large-xlsr-53-japanese-q8_0.gguf"}) {
		t.Error("another quantization of a known aligner was not an aligner")
	}
	if a.isAligner(ModelFile{Name: "qwen3-asr-0.6b-q8_0.gguf"}) {
		t.Error("an ASR model was taken for an aligner")
	}
	if a.isAligner(ModelFile{Name: "ggml-silero-v6.3.0.bin"}) {
		t.Error("a VAD model was taken for an aligner")
	}
}

func TestAppVersionOutsideApp(t *testing.T) {
	if got := appVersion(); got != "" {
		t.Errorf("appVersion outside the app = %q, want empty", got)
	}
}

func TestDiagnoseTool(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)

	report := diagnoseTool("ffmpeg", "")
	if !strings.Contains(report, "未找到") || !strings.Contains(report, "PATH 共 1 个目录") {
		t.Errorf("empty PATH report:\n%s", report)
	}

	fake := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(fake, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	report = diagnoseTool("ffmpeg", "")
	if !strings.Contains(report, fake) {
		t.Errorf("report does not name %s:\n%s", fake, report)
	}

	report = diagnoseTool("ffmpeg", filepath.Join(dir, "missing", "ffmpeg"))
	if !strings.Contains(report, "不存在") {
		t.Errorf("missing explicit path not reported:\n%s", report)
	}

	// A PATH directory that is gone.
	t.Setenv("PATH", dir+string(os.PathListSeparator)+filepath.Join(dir, "gone"))
	if report = diagnoseTool("ffmpeg", ""); !strings.Contains(report, "1 个不存在") {
		t.Errorf("missing PATH directory not counted:\n%s", report)
	}

	// A dangling link is found by name but cannot be resolved - the shape of
	// a stale WinGet link.
	os.Remove(fake)
	if err := os.Symlink(filepath.Join(dir, "no-such-target"), fake); err != nil {
		t.Skip("symlinks are not available")
	}
	t.Setenv("PATH", dir)
	if report = diagnoseTool("ffmpeg", ""); !strings.Contains(report, "无法解析") {
		t.Errorf("dangling link not reported:\n%s", report)
	}
}

func TestUnbalancedQuotes(t *testing.T) {
	if !unbalancedQuotes("windows", `C:\a;"C:\b;C:\c`) {
		t.Error("an odd quote count was not detected")
	}
	if unbalancedQuotes("windows", `"C:\a";C:\b`) {
		t.Error("a balanced PATH was flagged")
	}
	if unbalancedQuotes("linux", `C:\a;"C:\b`) {
		t.Error("non-Windows PATH was checked")
	}
}

func TestPathAnomalies(t *testing.T) {
	bad := pathAnomaliesFor("windows", `C:\Windows\system32;C:\Program Files\VoukoderPro\:D:\VulkanSDK\Bin;D:\tools`)
	if len(bad) != 1 || bad[0] != `C:\Program Files\VoukoderPro\:D:\VulkanSDK\Bin` {
		t.Errorf("anomalies = %q", bad)
	}
	if got := pathAnomaliesFor("windows", `D:\tools;C:\Windows`); len(got) != 0 {
		t.Errorf("normal PATH flagged: %q", got)
	}
	if got := pathAnomaliesFor("linux", "/usr/bin:/bin"); got != nil {
		t.Errorf("linux PATH flagged: %q", got)
	}
}

func TestDecodeOptions(t *testing.T) {
	a := New()
	if o := a.decodeOptions(); o.HWAccel != "" {
		t.Errorf("default decode = %+v", o)
	}
	a.decHW.Set(hwLabel("vaapi"))
	if o := a.decodeOptions(); o.HWAccel != "vaapi" {
		t.Errorf("decode = %+v", o)
	}
	if got := hwCode(hwLabel("qsv")); got != "qsv" {
		t.Errorf("hw round trip = %q", got)
	}
	if got := hwCode("nonsense"); got != "" {
		t.Errorf("unknown label = %q", got)
	}
}

func TestClipIndexAt(t *testing.T) {
	clips := []EditClip{
		{Duration: 10, Start: 0},
		{Duration: 5, Start: 10},
		{Duration: 8, Start: 15},
	}
	cases := map[float64]int{0: 0, 9.9: 0, 10: 1, 14: 1, 15: 2, 22.9: 2, 23: -1, -1: -1}
	for sec, want := range cases {
		if got := clipIndexAt(clips, sec); got != want {
			t.Errorf("clipIndexAt(%v) = %d, want %d", sec, got, want)
		}
	}
}

func TestAudioFilters(t *testing.T) {
	a := New()
	if a.audioFilters() != nil {
		t.Error("the chain is on by default")
	}
	a.afOn.Set(true)
	if a.audioFilters() != nil {
		t.Error("an empty chain should be nil")
	}
	a.afVolume.Set(-3)
	f := a.audioFilters()
	if f == nil || f.VolumeDB != -3 {
		t.Fatalf("filters = %+v", f)
	}
	a.afEQ.Set(true)
	if f := a.audioFilters(); f.EQ == nil || f.EQ.Frequency != 1000 {
		t.Errorf("eq = %+v", f.EQ)
	}
}

func TestPeakIndex(t *testing.T) {
	c := EditClip{In: 1, Out: 3}
	if idx, ok := peakIndex(500, c, 0, 100); !ok || idx != 50 {
		t.Errorf("first column = %d, %v", idx, ok)
	}
	if idx, ok := peakIndex(500, c, 99, 100); !ok || idx != 149 {
		t.Errorf("last column = %d, %v", idx, ok)
	}
	if _, ok := peakIndex(500, c, 0, 0); ok {
		t.Error("zero columns returned an index")
	}
	c.Out = 0 // open end
	if idx, ok := peakIndex(500, c, 99, 100); !ok || idx != 495 {
		t.Errorf("open end last column = %d, %v", idx, ok)
	}
}

func TestSplitAtPlayhead(t *testing.T) {
	a := New()
	a.editClips.Set([]EditClip{
		{ID: 1, Path: "a.wav", Duration: 10, In: 2, Out: 8, Start: 0, Track: trackAV},
		{ID: 2, Path: "b.wav", Duration: 5, Start: 10, Track: trackVideo},
	})
	// a.wav spans 0..6 s; split it at 2.5.
	a.playhead.Set(2.5)
	a.splitAtPlayhead()
	got := a.editClips.Peek()
	if len(got) != 3 {
		t.Fatalf("clips = %+v", got)
	}
	if got[0].In != 2 || got[0].Out != 4.5 || got[0].Start != 0 {
		t.Errorf("left = %+v", got[0])
	}
	if got[1].In != 4.5 || got[1].Out != 8 || got[1].Start != 2.5 || got[1].ID == got[0].ID {
		t.Errorf("right = %+v", got[1])
	}
	if got[2].ID != 2 {
		t.Errorf("following clip = %+v", got[2])
	}

	// b.wav spans 10..15 s; split it at 12.
	a.playhead.Set(12)
	a.splitAtPlayhead()
	got = a.editClips.Peek()
	if len(got) != 4 {
		t.Fatalf("clips after second split = %+v", got)
	}
	if got[2].Out != 2 || got[3].In != 2 || got[3].Start != 12 {
		t.Errorf("b halves = %+v %+v", got[2], got[3])
	}
}

func TestTimelineParts(t *testing.T) {
	clips := []EditClip{
		{ID: 1, Path: "v.mp4", Start: 0, In: 0, Out: 10, Track: trackVideo},
		{ID: 2, Path: "a.wav", Start: 2, In: 5, Out: 20, Track: trackAudio},
	}
	parts := timelineParts(clips, nil)
	if len(parts) != 3 {
		t.Fatalf("parts = %+v", parts)
	}
	if parts[0].Video == nil || parts[0].Audio != nil ||
		parts[0].Video.In != 0 || parts[0].Video.Out != sec(2) {
		t.Errorf("part 0 = %+v", parts[0])
	}
	if parts[1].Video == nil || parts[1].Audio == nil ||
		parts[1].Video.In != sec(2) || parts[1].Audio.In != sec(5) || parts[1].Audio.Out != sec(13) {
		t.Errorf("part 1 = %+v", parts[1])
	}
	if parts[2].Video != nil || parts[2].Audio == nil ||
		parts[2].Audio.In != sec(13) || parts[2].Audio.Out != sec(20) {
		t.Errorf("part 2 = %+v", parts[2])
	}

	// A gap keeps its place with black and silence.
	gap := timelineParts([]EditClip{{Path: "a.wav", Start: 5, Duration: 5, Track: trackAudio}}, nil)
	if len(gap) != 2 || gap[0].Video != nil || gap[0].Audio != nil || gap[0].Duration != sec(5) {
		t.Errorf("gap parts = %+v", gap)
	}

	// A subtitle past the last clip keeps the output going, over black.
	tail := timelineParts(nil, []SubtitleCue{{Start: 1, End: 3, Text: "x"}})
	if len(tail) != 1 || tail[0].Duration != sec(3) || tail[0].Video != nil {
		t.Errorf("tail parts = %+v", tail)
	}
}

func TestFontFamilies(t *testing.T) {
	for _, family := range []string{"", "monospace", "Inter"} {
		if got := fontFamilyOf(fontFamilyLabel(family)); got != family {
			t.Errorf("fontFamilyOf(fontFamilyLabel(%q)) = %q", family, got)
		}
	}
}

func TestOffsetSegments(t *testing.T) {
	segs := []crispasr.Segment{{
		T0: 10, T1: 20,
		Words: []crispasr.Word{{T0: 10, T1: 15}},
	}}
	got := offsetSegments(segs, 100)
	if got[0].T0 != 110 || got[0].T1 != 120 || got[0].Words[0].T0 != 110 || got[0].Words[0].T1 != 115 {
		t.Errorf("offset segments = %+v", got)
	}
}

func TestIsVideoFile(t *testing.T) {
	for _, v := range []string{"a.mp4", "b.MKV", "c.webm", "d.mov"} {
		if !isVideoFile(v) {
			t.Errorf("%s is not a video", v)
		}
	}
	for _, v := range []string{"a.wav", "b.mp3", "c.flac", "d.txt"} {
		if isVideoFile(v) {
			t.Errorf("%s is a video", v)
		}
	}
}

func TestFormatHelpers(t *testing.T) {
	if got := formatTime(0); got != "00:00.00" {
		t.Errorf("formatTime(0) = %q", got)
	}
	if got := formatTime(372345); got != "1:02:03.45" {
		t.Errorf("formatTime(372345) = %q", got)
	}
	if got := formatSize(1536); got != "1.5 KB" {
		t.Errorf("formatSize(1536) = %q", got)
	}
}

func TestSubtitleOverlay(t *testing.T) {
	a := New()
	a.subs.Set([]SubtitleCue{{ID: 1, Start: 1, End: 3, Text: "叠加字幕"}})
	tt := ui.NewTester(a.View, 1100, 720)
	if err := tt.Click(locales.NavEdit()); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		n := 0
		for _, x := range tt.Texts() {
			if x == "叠加字幕" {
				n++
			}
		}
		return n
	}
	// At 2 s the cue shows over the monitor and in the table.
	a.playhead.Set(2)
	tt.Frame()
	if got := count(); got != 2 {
		t.Errorf("at 2 s: %d texts, want the overlay and the table", got)
	}
	// Past the cue only the table has it.
	a.playhead.Set(5)
	tt.Frame()
	if got := count(); got != 1 {
		t.Errorf("at 5 s: %d texts, want only the table", got)
	}
}

func TestCompositeIndexAt(t *testing.T) {
	clips := []EditClip{
		{ID: 1, Start: 0, Duration: 10, Track: trackVideo},
		{ID: 2, Start: 2, Duration: 5, Track: trackAudio},
		{ID: 3, Start: 12, Duration: 4, Track: trackAudio},
		{ID: 4, Start: 4, Duration: 3, Track: trackVideo},
	}
	cases := map[float64]int{
		1:  0, // the video
		3:  0, // video wins over the audio clip
		5:  3, // the video placed later wins
		11: -1,
		13: 2, // audio only where no video plays
		16: -1,
	}
	for sec, want := range cases {
		if got := compositeIndexAt(clips, sec); got != want {
			t.Errorf("compositeIndexAt(%v) = %d, want %d", sec, got, want)
		}
	}
}
