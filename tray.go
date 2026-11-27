package main

import (
	"log"
	"os"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) updateTrayLoading() {
	if runtime.GOOS != "darwin" || a.tray == nil {
		return
	}
	loading := a.activeUpload != ""
	if loading == a.trayLoading {
		return
	}
	a.trayLoading = loading
	if loading {
		a.drawTrayLoadingFrame(0)
		return
	}
	a.stopTrayLoadingTimer()
	if err := a.tray.SetIcon(trayIconPNG(), true); err != nil {
		log.Printf("restore menu bar icon: %v", err)
	}
}

func (a *app) drawTrayLoadingFrame(frame int) {
	frames := traySpinnerFrames()
	if err := a.tray.SetIcon(frames[frame], true); err != nil {
		log.Printf("menu bar loading icon: %v", err)
		return
	}
	if mygo.Theme.Preferences().ReduceMotion {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(75*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			// An old frame can already be waiting on the main loop when the upload ends.
			if a.trayLoadingTimer == timer {
				a.trayLoadingTimer = nil
				a.drawTrayLoadingFrame((frame + 1) % len(frames))
			}
		})
	})
	a.trayLoadingTimer = timer
}

func (a *app) stopTrayLoadingTimer() {
	if a.trayLoadingTimer != nil {
		a.trayLoadingTimer.Stop()
		a.trayLoadingTimer = nil
	}
}

func menuBarImageFiles(paths []string) []string {
	var images []string
	for _, path := range paths {
		if !isImagePath(path) {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			images = append(images, path)
		}
	}
	return images
}

func (a *app) trayView(c *ui.Context) {
	p := a.setPalette(c)
	if c.Shortcut(ui.Ctrl, ui.KeyV) || c.Shortcut(ui.Cmd, ui.KeyV) {
		a.pasteImage()
	}
	panel := ui.Column(c.Key("tray-content")).Fill().Padding(10).Gap(8).Background(p.panel)
	reveal(c, panel, ui.Pose{Y: 4, Fade: .15})
	panel.Children(func() {
		ui.Row(c).FillWidth().Height(26).Gap(8).Padding(0, 4).AlignItems(ui.Center).Children(func() {
			glyph(c, "pin", 15, p.accent)
			label(c, "PicFlow", 13, p.text).FontWeight(650)
			ui.Spacer(c)
			a.hostPicker(c.Key("tray-provider"), p, false)
		})
		drop := ui.ButtonBase(c.Key("drop-area")).Label(a.t("dropOrPaste")).FillWidth().Height(72).
			Gap(9).Center().Radius(9).BorderStyle(ui.BorderDashed)
		over := a.imageDropArea(drop, p, p.card)
		drop.Children(func() {
			glyph(c, "pin", 22, p.accent)
			if over {
				label(c, a.t("releaseToAdd"), 12, p.accent)
			} else {
				label(c, a.t("dropOrPaste"), 12, p.muted)
			}
		}).OnClick(a.chooseFiles)
		ui.Grid(c).Columns(2).FillWidth().Gap(6).Children(func() {
			trayAction(c.Key("capture"), p, a.t("captureUpload"), "i-shot", a.captureKey).OnClick(a.captureImage)
			trayAction(c.Key("paste"), p, a.t("uploadClipboard"), "i-clip", a.pasteKey).OnClick(a.pasteImage)
			trayAction(c.Key("choose"), p, a.t("chooseFiles"), "i-file", "").OnClick(a.chooseFiles)
			latest, format := picture{}, a.format
			if len(a.images) > 0 {
				latest = a.images[0]
			}
			for _, t := range a.tickets {
				if !t.failed && !t.pending {
					latest, format = t.picture, t.format
					break
				}
			}
			text, icon := a.t("copyLatest"), "i-link"
			if a.copyConfirmed(c, latest, format) {
				text, icon = a.t("copied"), "i-ok"
			}
			trayAction(c.Key("latest"), p, text, icon, "").Label(a.t("copyLatest")).
				Disabled(latest.key == "").OnClick(func() { a.copy(c, latest, format) })
		})
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(4).Children(func() {
			label(c, a.t("recentlyUploaded"), 11.5, p.faint).Padding(2, 4, 0)
			ui.Scroll(c.Key("recent")).Grow(1).MinHeight(0).FillWidth().Children(func() {
				ui.Column(c).Gap(1).FillWidth().Children(func() {
					if len(a.images) == 0 {
						label(c, a.t("trayEmpty"), 12, p.muted).Padding(4)
					}
					for _, pic := range a.images[:min(4, len(a.images))] {
						ui.Row(c.Key(pic.key)).FillWidth().Height(40).Gap(9).AlignItems(ui.Center).Transition(ticketMotion).
							Padding(3, 4).Children(func() {
							thumbnail(c, pic).Size(34, 26).Shrink(0).Radius(4)
							ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
								label(c, pic.name, 12, p.text).FillWidth().MaxLines(1)
								label(c, a.dateLabel(a.pictureDay(pic))+" · "+a.provider(pic.host).short, 10.5, p.faint)
							})
							icon, tip, ink := "i-copy", a.t("copyLink"), p.muted
							if a.copyConfirmed(c, pic, a.format) {
								icon, tip, ink = "i-ok", a.t("copied"), p.accent
							}
							iconButton(c.Key("copy"), a.t("copyFile", pic.name), icon, ui.Transparent, ink).
								Size(28, 28).Tooltip(tip).OnClick(func() { a.copy(c, pic, a.format) })
						})
					}
				})
			})
		})
		ui.Column(c).FillWidth().Gap(3).Padding(5, 4, 0).
			BorderWidth(1, 0, 0, 0).BorderColor(p.divider).Children(func() {
			message := a.visibleStatus(c)
			if message != "" {
				label(c, message, 11.5, p.faint).FillWidth()
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				open, quit := a.t("openApp"), a.t("quit")
				iconButton(c.Key("main"), open, "i-open", ui.Transparent, p.muted).
					Tooltip(open).OnClick(a.showMain)
				iconButton(c.Key("quit"), quit, "i-power", ui.Transparent, p.muted).
					Tooltip(quit).OnClick(mygo.App.Quit)
				if message == "" {
					label(c, a.t("todayShort", a.todayCount()), 11.5, p.faint).Grow(1).MinWidth(0).TextAlign(ui.End)
				}
			})
		})
	})
}

func trayAction(c *ui.Context, p palette, name, icon, keys string) ui.Element {
	h := float32(38)
	if keys != "" {
		h = 52
	}
	b := ui.ButtonBase(c).Label(name).FillWidth().Height(h).Padding(0, 8).Gap(7).
		AlignItems(ui.Center).Justify(ui.Start).Radius(7).Background(p.card).Border(1, p.border)
	if b.Pressed() {
		b.Background(p.soft).Border(1, p.accent)
	} else if b.Hovered() {
		b.Background(p.hover).Border(1, p.accent)
	}
	pressFeedback(b)
	return b.Children(func() {
		glyph(c, icon, 14, p.muted)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			label(c, name, 11.5, p.text).FillWidth().MaxLines(2)
			keycaps(c, p, keys)
		})
	})
}
