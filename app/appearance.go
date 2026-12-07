package app

import (
	"github.com/egoist/mygo"

	"levelution/locales"
)

type appearanceChoice struct{ Code, Label string }

// appearanceChoices are the light/dark modes, following the desktop by
// default. MyGo reads the desktop's preference (GNOME, KDE, Windows, macOS)
// through its own settings, and its default theme already follows the
// desktop's accent color, contrast and text scale.
func appearanceChoices() []appearanceChoice {
	return []appearanceChoice{
		{"system", locales.AppearanceSystem()},
		{"light", locales.AppearanceLight()},
		{"dark", locales.AppearanceDark()},
	}
}

func appearanceOptions() []string {
	cs := appearanceChoices()
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Label
	}
	return out
}

func appearanceCode(label string) string {
	for _, c := range appearanceChoices() {
		if c.Label == label {
			return c.Code
		}
	}
	return "system"
}

func appearanceLabel(code string) string {
	for _, c := range appearanceChoices() {
		if c.Code == code {
			return c.Label
		}
	}
	return appearanceChoices()[0].Label
}

// ApplyAppearance hands the chosen mode to MyGo. It runs once the app is
// ready, and again when the setting changes.
func (a *App) ApplyAppearance() {
	if !mygo.App.IsReady() {
		return
	}
	switch appearanceCode(a.appearance.Peek()) {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}
