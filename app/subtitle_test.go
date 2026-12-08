package app

import (
	"testing"

	"levelution/crispasr"
)

func TestParseSubtitlesSRT(t *testing.T) {
	data := "\ufeff1\r\n00:00:01,500 --> 00:00:03,000\r\n你好\r\n世界\r\n\r\n2\r\n00:00:04,000 --> 00:00:05,250\r\n再见\r\n"
	cues := parseSubtitles(data)
	if len(cues) != 2 {
		t.Fatalf("cues = %+v", cues)
	}
	if cues[0].Start != 1.5 || cues[0].End != 3 || cues[0].Text != "你好\n世界" {
		t.Errorf("cue 0 = %+v", cues[0])
	}
	if cues[1].Start != 4 || cues[1].End != 5.25 || cues[1].Text != "再见" {
		t.Errorf("cue 1 = %+v", cues[1])
	}
}

func TestParseSubtitlesVTT(t *testing.T) {
	data := "WEBVTT\n\nNOTE a comment\n\n00:01.000 --> 00:02.500 align:start position:10%\nHello\n\n01:00:03.000 --> 01:00:04.000\nWorld\n"
	cues := parseSubtitles(data)
	if len(cues) != 2 {
		t.Fatalf("cues = %+v", cues)
	}
	if cues[0].Start != 1 || cues[0].End != 2.5 || cues[0].Text != "Hello" {
		t.Errorf("cue 0 = %+v", cues[0])
	}
	if cues[1].Start != 3603 || cues[1].End != 3604 {
		t.Errorf("cue 1 = %+v", cues[1])
	}
}

func TestParseSubtitlesSkipsJunk(t *testing.T) {
	data := "1\nnot a timing line\n\n2\n00:00:02,000 --> 00:00:01,000\nbackwards\n\n3\n00:00:05,000 --> 00:00:06,000\n\n"
	cues := parseSubtitles(data)
	// The backwards cue is kept, with its end after its start; the empty
	// one is dropped.
	if len(cues) != 1 {
		t.Fatalf("cues = %+v", cues)
	}
	if cues[0].Start != 2 || cues[0].End <= cues[0].Start {
		t.Errorf("cue = %+v", cues[0])
	}
}

func TestCuesToSRT(t *testing.T) {
	out := cuesToSRT([]SubtitleCue{
		{Start: 1.5, End: 3, Text: "hi"},
		{Start: 0, End: 1, Text: "first"},
		{Start: 4, End: 5, Text: "  "},
	})
	want := "1\n00:00:00,000 --> 00:00:01,000\nfirst\n\n2\n00:00:01,500 --> 00:00:03,000\nhi\n\n"
	if out != want {
		t.Errorf("srt = %q, want %q", out, want)
	}
	// What is written reads back the same.
	if cues := parseSubtitles(out); len(cues) != 2 || cues[1].Text != "hi" {
		t.Errorf("round trip = %+v", cues)
	}
}

func TestSubtitleAt(t *testing.T) {
	cues := []SubtitleCue{
		{Start: 0, End: 2, Text: "a"},
		{Start: 1, End: 3, Text: "b"},
	}
	cases := map[float64]string{0: "a", 1: "b", 2.5: "b", 3: "", -1: ""}
	for sec, want := range cases {
		got := ""
		if c, ok := subtitleAt(cues, sec); ok {
			got = c.Text
		}
		if got != want {
			t.Errorf("subtitleAt(%v) = %q, want %q", sec, got, want)
		}
	}
}

func TestSubtitleEditing(t *testing.T) {
	a := New()
	a.subs.Set([]SubtitleCue{{ID: 1, Start: 0, End: 2, Text: "a"}, {ID: 2, Start: 2, End: 4, Text: "b"}})
	a.subSelected.Set(2)
	a.syncSubtitleFields()
	a.subText.Set("bee")
	a.subStart.Set(1.5)
	a.applySubtitle()
	if got := a.subs.Peek()[1]; got.Text != "bee" || got.Start != 1.5 {
		t.Fatalf("after applying: %+v", got)
	}

	// An end before the start is rejected.
	a.subEnd.Set(1)
	a.applySubtitle()
	if got := a.subs.Peek()[1]; got.End != 4 {
		t.Errorf("invalid times were applied: %+v", got)
	}

	// Splitting at the playhead cuts the chosen cue.
	a.playhead.Set(2.5)
	a.splitSubtitle()
	got := a.subs.Peek()
	if len(got) != 3 || got[1].End != 2.5 || got[2].Start != 2.5 {
		t.Fatalf("after splitting: %+v", got)
	}

	a.removeSubtitle()
	if got := a.subs.Peek(); len(got) != 2 {
		t.Errorf("after removing: %+v", got)
	}
}

func TestGenerateSubtitles(t *testing.T) {
	a := New()
	a.segments.Set([]crispasr.Segment{
		{T0: 100, T1: 250, Text: "你好"},
		{T0: 250, T1: 400, Text: " "},
		{T0: 400, T1: 600, Text: "世界"},
	})
	a.generateSubtitles()
	cues := a.subs.Peek()
	if len(cues) != 2 {
		t.Fatalf("cues = %+v", cues)
	}
	if cues[0].Start != 1 || cues[0].End != 2.5 || cues[1].Start != 4 || cues[1].End != 6 {
		t.Errorf("cues = %+v", cues)
	}
	if cues[0].ID == cues[1].ID || cues[0].ID == 0 {
		t.Errorf("ids = %d, %d", cues[0].ID, cues[1].ID)
	}
}

func TestSubtitleHitTest(t *testing.T) {
	a := New()
	a.subs.Set([]SubtitleCue{{ID: 1, Start: 5, End: 7, Text: "a"}})
	a.timelineZoom.Set(10)
	y := float32(timelineRulerH + timelineTrackH + timelineWaveH + 10)
	x := func(sec float64) float32 { return timelineHeaderW + float32(sec*10) }

	if idx, mode := a.subAt(x(6), y); idx != 0 || mode != dragMove {
		t.Errorf("middle = %d %d", idx, mode)
	}
	if idx, mode := a.subAt(x(5)+1, y); idx != 0 || mode != dragTrimLeft {
		t.Errorf("left edge = %d %d", idx, mode)
	}
	if idx, mode := a.subAt(x(7)-1, y); idx != 0 || mode != dragTrimRight {
		t.Errorf("right edge = %d %d", idx, mode)
	}
	if idx, _ := a.subAt(x(8), y); idx != -1 {
		t.Errorf("past the cue = %d", idx)
	}
	if idx, _ := a.subAt(x(6), 10); idx != -1 {
		t.Errorf("outside the lane = %d", idx)
	}
}

func TestSubtitleDrag(t *testing.T) {
	a := New()
	a.subs.Set([]SubtitleCue{{ID: 1, Start: 0, End: 2, Text: "a"}})
	a.timelineZoom.Set(10)
	a.dragIndex = 0
	a.dragStartX = timelineHeaderW
	a.dragSubStart, a.dragSubEnd = 0, 2

	a.dragMode = dragMove
	a.dragSubMove(timelineHeaderW+50, 10) // +5 s
	if got := a.subs.Peek()[0]; got.Start != 5 || got.End != 7 {
		t.Errorf("after moving: %+v", got)
	}

	a.dragStartX = timelineHeaderW
	a.dragSubStart, a.dragSubEnd = 5, 7
	a.dragMode = dragTrimRight
	a.dragSubTrim(timelineHeaderW+20, 10) // end +2 s
	if got := a.subs.Peek()[0]; got.Start != 5 || got.End != 9 {
		t.Errorf("after trimming: %+v", got)
	}
}
