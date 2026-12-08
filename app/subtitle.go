package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/media"
)

// SubtitleCue is one subtitle of the subtitle track, timed in timeline
// seconds.
type SubtitleCue struct {
	ID    int
	Start float64
	End   float64
	Text  string
}

// length is the cue's length in seconds.
func (c SubtitleCue) length() float64 {
	if d := c.End - c.Start; d > 0 {
		return d
	}
	return 0
}

// subtitleAt is the cue shown at a time, the later one winning an overlap.
func subtitleAt(cues []SubtitleCue, sec float64) (SubtitleCue, bool) {
	best := -1
	for i, c := range cues {
		if sec < c.Start || sec >= c.End {
			continue
		}
		if best < 0 || c.Start >= cues[best].Start {
			best = i
		}
	}
	if best < 0 {
		return SubtitleCue{}, false
	}
	return cues[best], true
}

// srtClock formats seconds as SRT's HH:MM:SS,mmm.
func srtClock(sec float64) string {
	ms := int64(math.Round(sec * 1000))
	if ms < 0 {
		ms = 0
	}
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, (ms%3600000)/60000, (ms%60000)/1000, ms%1000)
}

// parseClock reads a subtitle timecode: HH:MM:SS,mmm or MM:SS.mmm, with a
// comma or a dot before the fraction and cue settings after it ignored.
func parseClock(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		s = s[:i]
	}
	s = strings.Replace(s, ",", ".", 1)
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	var clock [3]float64
	for i, p := range parts {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil || v < 0 {
			return 0, false
		}
		clock[3-len(parts)+i] = v
	}
	sec := clock[0]*3600 + clock[1]*60 + clock[2]
	if math.IsNaN(sec) || math.IsInf(sec, 0) {
		return 0, false
	}
	return sec, true
}

// parseSubtitles reads SRT or WebVTT text. Blocks without a timing line
// (numbers, headers, notes) are skipped, and so are cues with no text.
func parseSubtitles(data string) []SubtitleCue {
	data = strings.TrimPrefix(data, "\ufeff")
	data = strings.ReplaceAll(data, "\r\n", "\n")
	data = strings.ReplaceAll(data, "\r", "\n")
	var out []SubtitleCue
	for _, block := range strings.Split(data, "\n\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		at := -1
		for i, ln := range lines {
			if strings.Contains(ln, "-->") {
				at = i
				break
			}
		}
		if at < 0 {
			continue
		}
		halves := strings.SplitN(lines[at], "-->", 2)
		if len(halves) != 2 {
			continue
		}
		start, ok1 := parseClock(halves[0])
		end, ok2 := parseClock(halves[1])
		text := strings.TrimSpace(strings.Join(lines[at+1:], "\n"))
		if !ok1 || !ok2 || text == "" {
			continue
		}
		if end <= start {
			end = start + 0.5
		}
		out = append(out, SubtitleCue{Start: start, End: end, Text: text})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// cuesToSRT writes the cues as an SRT file, numbered in time order.
func cuesToSRT(cues []SubtitleCue) string {
	sorted := append([]SubtitleCue(nil), cues...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })
	var b strings.Builder
	n := 0
	for _, c := range sorted {
		text := strings.TrimSpace(c.Text)
		if text == "" {
			continue
		}
		n++
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", n, srtClock(c.Start), srtClock(c.End), text)
	}
	return b.String()
}

// normalizeSubtitles sorts the cues, clamps their times and gives each a
// fresh ID.
func normalizeSubtitles(cues []SubtitleCue, next *int) []SubtitleCue {
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].Start < cues[j].Start })
	out := cues[:0]
	for _, c := range cues {
		c.Text = strings.TrimSpace(c.Text)
		if c.Text == "" {
			continue
		}
		if c.Start < 0 {
			c.Start = 0
		}
		if c.End <= c.Start {
			c.End = c.Start + 0.5
		}
		*next = *next + 1
		c.ID = *next
		out = append(out, c)
	}
	return out
}

// nextSubtitleID returns a fresh cue ID, past every cue in the track.
func (a *App) nextSubtitleID() int {
	for _, c := range a.subs.Peek() {
		if c.ID >= a.nextSubID {
			a.nextSubID = c.ID + 1
		}
	}
	a.nextSubID++
	return a.nextSubID
}

// setSubtitles replaces the track.
func (a *App) setSubtitles(cues []SubtitleCue) {
	cues = normalizeSubtitles(cues, &a.nextSubID)
	a.subs.Set(cues)
	a.subSelected.Set(0)
	if len(cues) > 0 {
		a.subSelected.Set(cues[0].ID)
	}
	a.syncSubtitleFields()
}

// selectedSubtitle returns the chosen cue and its index.
func (a *App) selectedSubtitle() (SubtitleCue, int, bool) {
	list := a.subs.Peek()
	id := a.subSelected.Peek()
	for i, c := range list {
		if c.ID == id {
			return c, i, true
		}
	}
	return SubtitleCue{}, -1, false
}

// syncSubtitleFields copies the chosen cue into the fields.
func (a *App) syncSubtitleFields() {
	if c, _, ok := a.selectedSubtitle(); ok {
		a.subStart.Set(c.Start)
		a.subEnd.Set(c.End)
		a.subText.Set(c.Text)
	}
}

// addSubtitle adds a cue at the playhead, up to the next cue.
func (a *App) addSubtitle() {
	start := a.playhead.Peek()
	end := start + 2
	for _, c := range a.subs.Peek() {
		if c.Start > start && c.Start < end {
			end = c.Start
		}
	}
	if end <= start+0.1 {
		end = start + 0.1
	}
	c := SubtitleCue{ID: a.nextSubtitleID(), Start: start, End: end, Text: "新字幕"}
	list := append(a.subs.Peek(), c)
	a.subs.Set(list)
	a.subSelected.Set(c.ID)
	a.syncSubtitleFields()
}

// removeSubtitle drops the chosen cue.
func (a *App) removeSubtitle() {
	_, idx, ok := a.selectedSubtitle()
	if !ok {
		return
	}
	list := a.subs.Peek()
	list = append(list[:idx:idx], list[idx+1:]...)
	a.subs.Set(list)
	if len(list) > 0 {
		if idx >= len(list) {
			idx = len(list) - 1
		}
		a.subSelected.Set(list[idx].ID)
	} else {
		a.subSelected.Set(0)
	}
	a.syncSubtitleFields()
}

// applySubtitle writes the fields back to the chosen cue.
func (a *App) applySubtitle() {
	_, idx, ok := a.selectedSubtitle()
	if !ok {
		return
	}
	start, end, text := a.subStart.Peek(), a.subEnd.Peek(), a.subText.Peek()
	if end <= start {
		a.subStatus.Set("错误：结束时间必须大于开始时间")
		return
	}
	if strings.TrimSpace(text) == "" {
		a.subStatus.Set("错误：字幕文本为空")
		return
	}
	list := a.subs.Peek()
	list[idx].Start, list[idx].End, list[idx].Text = start, end, text
	a.subs.Set(list)
	a.subStatus.Set("")
}

// splitSubtitle cuts the chosen cue at the playhead.
func (a *App) splitSubtitle() {
	c, idx, ok := a.selectedSubtitle()
	sec := a.playhead.Peek()
	if !ok {
		a.subStatus.Set("错误：没有选中字幕")
		return
	}
	if sec <= c.Start+0.05 || sec >= c.End-0.05 {
		a.subStatus.Set("错误：播放头不在选中字幕内")
		return
	}
	left, right := c, c
	left.End = sec
	right.Start = sec
	right.ID = a.nextSubtitleID()
	list := a.subs.Peek()
	out := make([]SubtitleCue, 0, len(list)+1)
	out = append(out, list[:idx]...)
	out = append(out, left, right)
	out = append(out, list[idx+1:]...)
	a.subs.Set(out)
	a.subSelected.Set(right.ID)
	a.syncSubtitleFields()
}

// mediaSubtitles converts the cue track for the exporter.
func mediaSubtitles(cues []SubtitleCue) []media.Subtitle {
	if len(cues) == 0 {
		return nil
	}
	out := make([]media.Subtitle, len(cues))
	for i, c := range cues {
		out[i] = media.Subtitle{Start: sec(c.Start), End: sec(c.End), Text: c.Text}
	}
	return out
}

// subtitleSection is the subtitle track's controls on the edit page.
func (a *App) subtitleSection() {
	ui.Collapsible("字幕轨", a.subOpen, func() {
		ui.Row().Style(rowStyle).Children(func() {
			ui.Button("从转写生成").OnClick(a.generateSubtitles)
			ui.Button("在播放头添加").OnClick(a.addSubtitle)
			ui.Button("导入字幕…").OnClick(a.importSubtitles)
			ui.Button("导出字幕…").OnClick(a.exportSubtitles)
			ui.Button("删除").OnClick(a.removeSubtitle)
			ui.Button("在播放头切分").OnClick(a.splitSubtitle)
		})
		ui.Show(func() bool { return len(a.subs.Get()) == 0 },
			func() { ui.Text("还没有字幕").Style(mutedStyle) },
			func() {
				cols := []ui.TableColumn{
					{Title: "开始", ID: "start", Width: 90},
					{Title: "结束", ID: "end", Width: 90},
					{Title: "文本", ID: "text", MinWidth: 260},
				}
				ui.Table(a.subs, func(c SubtitleCue) int { return c.ID }, cols,
					func(c SubtitleCue, col int) {
						switch col {
						case 0:
							ui.Textf("%.2f", c.Start)
						case 1:
							ui.Textf("%.2f", c.End)
						case 2:
							ui.Text(c.Text).Style(s.NoWrap(true))
						}
					}).Select(a.subSelected).Style(s.Height(160))
			})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text("开始")
			ui.NumberInput(a.subStart, 0, 36000, 0.1).Style(s.Width(100))
			ui.Text("结束")
			ui.NumberInput(a.subEnd, 0, 36000, 0.1).Style(s.Width(100))
			ui.Text("文本")
			ui.TextInput(a.subText).Style(s.Grow(1))
			ui.Button("应用").OnClick(a.applySubtitle)
		})
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text("预览字号")
			ui.Slider(a.subSize, 10, 48).Style(s.Width(140))
			ui.Textf("%.0f", a.subSize)
			ui.Text("预览位置")
			ui.Select(a.subPos, []string{"底部", "居中", "顶部"}).Style(s.Width(100))
		})
		ui.Text(a.subStatus).Style(mutedStyle)
	})
}

// generateSubtitles fills the subtitle track from the transcript segments.
func (a *App) generateSubtitles() {
	segs := a.segments.Peek()
	if len(segs) == 0 {
		a.subStatus.Set("错误：没有可用的转写分段")
		return
	}
	var cues []SubtitleCue
	for _, sg := range segs {
		if strings.TrimSpace(sg.Text) == "" {
			continue
		}
		cues = append(cues, SubtitleCue{
			Start: float64(sg.T0) / 100,
			End:   float64(sg.T1) / 100,
			Text:  sg.Text,
		})
	}
	if len(cues) == 0 {
		a.subStatus.Set("错误：没有可用的转写分段")
		return
	}
	a.setSubtitles(cues)
	a.subStatus.Set(fmt.Sprintf("已生成 %d 条字幕", len(cues)))
}

// importSubtitles reads an SRT or WebVTT file into the subtitle track.
func (a *App) importSubtitles() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:   "导入字幕",
			Filters: []mygo.FileFilter{{Name: "Subtitle", Extensions: []string{"srt", "vtt"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			a.subStatus.Set("错误：" + err.Error())
			return
		}
		cues := parseSubtitles(string(data))
		if len(cues) == 0 {
			a.subStatus.Set("错误：文件里没有字幕")
			return
		}
		a.setSubtitles(cues)
		a.subStatus.Set(fmt.Sprintf("已导入 %d 条字幕", len(cues)))
	}()
}

// exportSubtitles writes the subtitle track as an SRT file.
func (a *App) exportSubtitles() {
	cues := a.subs.Peek()
	if len(cues) == 0 {
		a.subStatus.Set("错误：没有字幕可导出")
		return
	}
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:   "导出字幕",
			Filters: []mygo.FileFilter{{Name: "SRT", Extensions: []string{"srt"}}},
		})
		if err != nil || path == "" {
			return
		}
		if filepath.Ext(path) == "" {
			path += ".srt"
		}
		if err := os.WriteFile(path, []byte(cuesToSRT(cues)), 0o644); err != nil {
			a.subStatus.Set("错误：" + err.Error())
			return
		}
		a.subStatus.Set("字幕已导出：" + path)
	}()
}
