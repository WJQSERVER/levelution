package app

import (
	"strings"
	"testing"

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

func TestFontChoices(t *testing.T) {
	for _, code := range []string{"system", "mono", "custom"} {
		if got := fontCode(fontLabel(code)); got != code {
			t.Errorf("fontCode(fontLabel(%q)) = %q", code, got)
		}
	}
	if got := fontCode("nonsense"); got != "system" {
		t.Errorf("unknown label maps to %q, want system", got)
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
