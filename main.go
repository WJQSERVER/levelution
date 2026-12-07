package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"levelution/app"
	"levelution/locales"
)

func main() {
	a := app.New()
	mygo.App.WhenReady(func() {
		// Start in the saved appearance before the window opens.
		a.ApplyAppearance()
		mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
			a.SaveNow()
			a.ClosePreview()
		})
		mygo.NewWindow(mygo.WindowOptions{
			Title:     locales.AppTitle(),
			Width:     1100,
			Height:    720,
			MinWidth:  860,
			MinHeight: 560,
			StateKey:  "main",
			Content:   ui.View(a.View),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
