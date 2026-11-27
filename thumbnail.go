package main

import "github.com/egoist/mygo/ui"

func thumbnail(c *ui.Context, pic picture) ui.Element {
	if pic.bitmap != nil {
		return ui.Image(c, pic.bitmap).Fit(ui.Cover)
	}
	icon := "i-file"
	if pic.isImage() {
		icon = "i-gal"
	}
	return ui.Box(c).Clip().Center().Background(c.Theme().Surface).Children(func() {
		glyph(c, icon, 20, c.Theme().TextMuted)
	})
}
