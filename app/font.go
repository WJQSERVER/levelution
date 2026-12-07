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

// fontFamilyLabel names a font family for the combobox.
func fontFamilyLabel(family string) string {
	switch family {
	case "":
		return locales.FontSystem()
	case "monospace":
		return locales.FontMono()
	}
	return family
}

// fontFamilyOf maps the combobox value back to a font family, "" for the
// theme's own.
func fontFamilyOf(label string) string {
	switch label {
	case locales.FontSystem():
		return ""
	case locales.FontMono():
		return "monospace"
	}
	return label
}

// fontFamily is what the root element sets, "" for the theme's own font.
func (a *App) fontFamily() string { return fontFamilyOf(a.fontChoice.Peek()) }

// fontOptions lists the default choices and every family the text system
// has, loaded in the background by loadFontFamilies.
func (a *App) fontOptions() []string {
	out := []string{locales.FontSystem(), locales.FontMono()}
	for _, f := range a.fontFamilies.Peek() {
		if f.Name == "" || f.Name == "monospace" {
			continue
		}
		out = append(out, f.Name)
	}
	return out
}

// loadFontFamilies asks the system for its fonts off the main thread: the
// first call can take a while with many fonts installed.
func (a *App) loadFontFamilies() {
	go func() { a.fontFamilies.Set(ui.FontFamilies()) }()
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
			a.fontChoice.Set(customFontFamily)
			a.fontFamilies.Set(ui.FontFamilies())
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
