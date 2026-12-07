package app

import (
	"os"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"levelution/locales"
)

// customFontFamily is the family name a font chosen by the user is
// registered under.
const customFontFamily = "LevelutionCustom"

// customFontData keeps the registered font's bytes alive as long as the app.
var customFontData []byte

type fontChoice struct{ Code, Label string }

func fontChoices() []fontChoice {
	return []fontChoice{
		{"system", locales.FontSystem()},
		{"mono", locales.FontMono()},
		{"custom", locales.FontCustom()},
	}
}

func fontOptions() []string {
	cs := fontChoices()
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Label
	}
	return out
}

func fontCode(label string) string {
	for _, c := range fontChoices() {
		if c.Label == label {
			return c.Code
		}
	}
	return "system"
}

func fontLabel(code string) string {
	for _, c := range fontChoices() {
		if c.Code == code {
			return c.Label
		}
	}
	return fontChoices()[0].Label
}

// fontFamily is what the root element sets, "" for the theme's own font.
func (a *App) fontFamily() string {
	switch fontCode(a.fontChoice.Peek()) {
	case "mono":
		return "monospace"
	case "custom":
		return customFontFamily
	}
	return ""
}

// registerFont loads a font file and registers it with the UI.
func registerFont(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := ui.RegisterFont(data, customFontFamily); err != nil {
		return err
	}
	customFontData = data
	return nil
}

// pickFont asks for a font file and registers it on the main thread.
func (a *App) pickFont() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: locales.FontCustom(),
			Filters: []mygo.FileFilter{{
				Name:       "Font",
				Extensions: []string{"ttf", "otf", "ttc"},
			}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		mygo.RunOnMain(func() {
			if err := registerFont(paths[0]); err != nil {
				a.status.Set(locales.ErrorPrefix(err.Error()))
				return
			}
			a.fontPath.Set(paths[0])
			a.fontChoice.Set(fontLabel("custom"))
		})
	}()
}

// fontAttr applies a font family to the root, or nothing for the theme's.
func fontAttr(family string) s.Attr {
	if family == "" {
		return s.Of()
	}
	return s.Font(family)
}
