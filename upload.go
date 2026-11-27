package main

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *app) upload(c *ui.Context, p palette, compact bool) {
	drop := ui.Column(c.Key("drop-area")).FillWidth().Height(210).Center().Gap(10).Padding(12).
		Radius(14).BorderStyle(ui.BorderDashed).Clip()
	over := a.imageDropArea(drop, p, p.drop)
	a.urlDrop(drop)
	drop.
		Draw(func(draw *ui.Painter, r ui.Rect) {
			for x := r.X + 24; x < r.X+r.W; x += 24 {
				draw.Fill(ui.Rect{X: x, Y: r.Y, W: 1, H: r.H}, p.gridLine, 0)
			}
			for y := r.Y + 17; y < r.Y+r.H; y += 24 {
				draw.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: 1}, p.gridLine, 0)
			}
		}).Children(func() {
		pin := ui.Icon(c.Key("pin"), icons["pin"]).Size(46, 46).TextColor(p.accent)
		pinPose := ui.Pose{}
		title := a.t("dropTitle")
		if over {
			pinPose = ui.Pose{Y: -3, Scale: 1.07}
			title = a.t("releaseToAdd")
		}
		pin.AnimatePose(pinPose, pressMotion)
		label(c, title, 15, p.text).FontWeight(500)
		ui.Row(c).AlignItems(ui.Center).Justify(ui.Center).Gap(14).Wrap().Children(func() {
			paste := "Ctrl+V"
			if runtime.GOOS == "darwin" {
				paste = "Cmd+V"
			}
			keyAction(c.Key("paste"), p, paste, a.t("pasteClipboard"), a.pasteImage)
			keyAction(c.Key("capture"), p, a.captureKey, a.t("captureUpload"), a.captureImage)
			keyAction(c.Key("file"), p, "", a.t("clickChooseFiles"), a.chooseFiles)
			keyAction(c.Key("url"), p, "", a.t("uploadURLs"), func() { a.urlOpen = true })
		})
		ui.Row(c).Absolute().Bottom(10).Right(12).AlignItems(ui.Center).Gap(4).Children(func() {
			label(c, a.t("sendTo"), 11.5, p.faint)
			label(c, a.providerName(a.provider(a.host)), 11.5, p.accent).FontWeight(500)
			if a.formatImage != "original" {
				label(c, a.t("convertTo", a.formatImage), 11.5, p.faint)
			}
		})
	})
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		a.queueControls(c, p)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(9).Children(func() {
			label(c, a.t("recentlyUploaded"), 13, p.text).FontWeight(600)
			if a.autoCopy && !compact {
				label(c, a.t("autoCopyHint"), 12, p.faint)
			}
			ui.Spacer(c)
			a.formatButtons(c.Key("default-format"), p, &a.format, "")
		})
		if len(a.tickets) == 0 {
			label(c, a.t("trayEmpty"), 12, p.muted)
		}
		for i := range a.tickets {
			a.ticketRow(c.Key(a.tickets[i].picture.key), p, &a.tickets[i], compact)
		}
	})
}

func (a *app) editUploadHost(id string) {
	for i, host := range a.providers {
		if host.id == id {
			a.beginHostEdit(i, 0)
			return
		}
	}
}

func (a *app) formatButtons(c *ui.Context, p palette, selected *string, fileName string) {
	group := ui.Row(c).AlignItems(ui.Center).Gap(2).Wrap()
	if fileName == "" {
		group.Radius(7).Padding(2).Background(p.control)
	}
	group.Children(func() {
		for _, format := range formats {
			if format == "Custom" && a.linkTemplate == "" {
				continue
			}
			active := format == *selected
			name, h, padding := a.t("defaultLinkFormat", format), float32(24), float32(10)
			if fileName != "" {
				name, h, padding = a.t("fileLinkFormat", fileName, format), 20, 8
			}
			b := ui.ButtonBase(c.Key(format)).Label(name).Selected(active).Height(h).
				Radius(5).Padding(0, padding).Center().Transition(controlMotion)
			ink := p.muted
			switch {
			case active && fileName == "":
				b.Background(p.card).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, .10))
				ink = p.text
			case active:
				b.Background(p.soft)
				ink = p.accent
			case b.Hovered():
				b.Background(p.hover)
			}
			b.Children(func() { label(c, format, 11.5, ink) }).OnClick(func() {
				if fileName == "" {
					a.applyListFormat(format)
				} else {
					*selected = format
				}
			})
		}
	})
}

func (a *app) applyListFormat(format string) {
	a.format = format
	keys := make(map[string]bool, len(a.tickets))
	for i := range a.tickets {
		row := &a.tickets[i]
		row.format = format
		keys[row.picture.key] = true
	}
	for i := range a.tasks {
		a.tasks[i].format = format
	}
	for i := range a.images {
		if keys[a.images[i].key] {
			a.images[i].savedFormat = format
		}
	}
	a.persist()
}

func (a *app) ticketRow(c *ui.Context, p palette, t *ticket, compact bool) {
	pic := t.picture
	thumbWidth, nameWidth := float32(116), float32(190)
	if compact {
		thumbWidth, nameWidth = 84, 132
	}
	row := ui.Row(c).FillWidth().MinHeight(87).AlignItems(ui.Stretch)
	if !t.failed {
		row.Height(87)
	}
	row.Border(1, p.border).Radius(10).Background(p.card).Clip().Transition(ticketMotion).
		DrawOver(func(draw *ui.Painter, r ui.Rect) {
			// Draw only the half of each punch inside the ticket.
			draw.Clip(r, 10, func() {
				x := r.X + thumbWidth + nameWidth + 1
				line := new(ui.Path).MoveTo(x, r.Y+7).LineTo(x, r.Y+r.H-7).Dash(0, 2, 2)
				draw.StrokePath(line, 1, p.border)
				for _, y := range []float32{r.Y, r.Y + r.H} {
					cut := new(ui.Path).Circle(x, y, 7.5)
					draw.FillPath(cut, p.layer)
					draw.StrokePath(cut, 1, p.border)
				}
			})
		}).Children(func() {
		thumbnail(c, pic).Width(thumbWidth).FillHeight().Shrink(0)
		ui.Column(c).Width(nameWidth).Shrink(0).Justify(ui.Center).Gap(3).Padding(0, 14).Children(func() {
			label(c, pic.name, 12.5, p.text).FillWidth().MaxLines(1).FontWeight(500)
			if t.failed {
				label(c, fmt.Sprintf("%.1f MB · %s", pic.mb, a.t("notUploaded")), 11.5, p.faint)
			} else if !t.pending {
				if pic.width > 0 && pic.height > 0 {
					label(c, fmt.Sprintf("%d × %d", pic.width, pic.height), 11.5, p.faint)
					ui.Row(c).AlignItems(ui.Center).Gap(2).Children(func() {
						label(c, fmt.Sprintf("%.1f MB", pic.mb), 11.5, p.faint)
						label(c, fmt.Sprintf("→ %d KB", pic.kb), 11.5, p.accent)
					})
				} else {
					label(c, fmt.Sprintf("%d KB", pic.kb), 11.5, p.faint)
				}
			}
		})
		body := ui.Column(c).Grow(1).MinWidth(0).Padding(0, 13, 0, 18).Gap(7).Justify(ui.Center)
		if t.failed {
			body.Padding(10, 13, 10, 18)
		}
		body.Children(func() {
			if t.pending {
				key := "queueWaiting"
				if pic.key == a.activeUpload {
					key = "uploading"
				}
				label(c, a.t(key), 12, p.muted)
				button(c.Key("cancel-job"), p, a.t("cancel"), "", false).Height(22).OnClick(func() { a.cancelTask(pic.key) })
				return
			}
			if t.failed {
				label(c, t.problem, 12, p.errorText).FillWidth()
				// The actions can need a second row just after the full sidebar appears.
				ui.Row(c).FillWidth().Gap(7).Wrap().Children(func() {
					button(c.Key("retry"), p, a.t("retryUpload"), "", false).OnClick(func() { a.retryUpload(pic.key) })
					button(c.Key("credentials"), p, a.t("updateKey"), "", false).OnClick(func() { a.editUploadHost(pic.host) })
					button(c.Key("discard-job"), p, a.t("discardTask"), "", false).OnClick(func() { a.cancelTask(pic.key) })
				})
				return
			}
			a.formatButtons(c.Key("format"), p, &t.format, pic.name)
			ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Height(26).Grow(1).MinWidth(0).Clip().Radius(5).Background(p.code).
					Padding(0, 8).Justify(ui.Center).Children(func() {
					label(c, a.link(pic, t.format), 11.5, p.accent).Font("monospace").FillWidth().MaxLines(1)
				})
				a.copyButton(c.Key("copy"), p, pic, t.format, a.t("copyFile", pic.name), a.t("copy"), false).Height(26).Width(76)
			})
		})
	})
	if pic.mirrorFailed {
		label(c, a.t("mirrorFailed"), 11, p.warnText)
	}
}

func keycaps(c *ui.Context, p palette, keys string) {
	if keys == "" {
		return
	}
	parts := strings.Split(keys, "+")
	if runtime.GOOS == "darwin" {
		replacer := strings.NewReplacer("Cmd", "⌘", "Super", "⌘", "Shift", "⇧", "Alt", "⌥", "Ctrl", "⌃")
		for i := range parts {
			parts[i] = replacer.Replace(parts[i])
		}
	}
	ui.Row(c).Gap(3).AlignItems(ui.Center).Shrink(0).Children(func() {
		for _, key := range parts {
			ui.Box(c).Radius(4).MinWidth(16).Height(17).Padding(0, 4).Center().
				Border(1, p.border).Background(p.card).Children(func() {
				label(c, key, 10.5, p.muted)
			})
		}
	})
}

func keyAction(c *ui.Context, p palette, keys, name string, action func()) {
	b := ui.ButtonBase(c).Label(name).Gap(5).Height(23).Padding(0, 2).AlignItems(ui.Center).Transition(controlMotion)
	if b.Hovered() {
		b.Background(p.hover).Radius(4)
	}
	b.Children(func() {
		keycaps(c, p, keys)
		label(c, name, 12, p.muted)
	}).OnClick(action)
}

func (a *app) completion(c *ui.Context, p palette) {
	if !a.notify || a.completionKey == "" {
		return
	}
	if a.shownCompletion != a.completionKey {
		a.shownCompletion = a.completionKey
		a.completionUntil = c.Now().Add(6 * time.Second)
		a.completionPaused = time.Time{}
		if pic, ok := a.picture(a.completionKey); ok {
			c.Announce(a.t("uploadCompleteFile", pic.name))
		}
	}
	now := c.Now()
	if a.completionPaused.IsZero() && !now.Before(a.completionUntil) {
		a.completionKey = ""
		return
	}
	for _, t := range a.tickets {
		if t.picture.key != a.completionKey {
			continue
		}
		card := ui.Column(c.Key("upload-completed")).Absolute().Bottom(18).Right(18).ZIndex(2).
			Width(352).Padding(12).Gap(10).Radius(8).Border(1, p.border).Background(p.panel).
			Shadow(0, 5, 18, 0, ui.RGBA(0, 0, 0, .2)).Transition(noticeMotion)
		// Pause the deadline while the notification's actions are in use.
		if card.Hovered() || card.FocusWithin() {
			if a.completionPaused.IsZero() {
				a.completionPaused = now
			}
		} else {
			if !a.completionPaused.IsZero() {
				a.completionUntil = a.completionUntil.Add(now.Sub(a.completionPaused))
				a.completionPaused = time.Time{}
			}
			c.After(a.completionUntil.Sub(now))
		}
		card.Children(func() {
			ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
				glyph(c, "pin", 16, p.accent)
				label(c, "PicFlow", 12, p.muted).Grow(1)
				iconButton(c.Key("close"), a.t("closeCompletion"), "i-x", ui.Transparent, p.muted).
					OnClick(func() { a.completionKey = "" })
			})
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				thumbnail(c, t.picture).Size(58, 43).Shrink(0).Radius(4).Clip()
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					label(c, a.t("uploadCompleteFile", t.picture.name), 13, p.text).Bold().FillWidth().MaxLines(1)
					label(c, a.link(t.picture, t.format), 11, p.muted).Font("monospace").FillWidth().MaxLines(1)
				})
			})
			ui.Row(c).FillWidth().Gap(7).Children(func() {
				a.copyButton(c.Key("copy"), p, t.picture, t.format, a.t("copyLink"), a.t("copyLink"), true).Grow(1)
				button(c.Key("open"), p, a.t("open"), "i-open", false).Grow(1).
					OnClick(func() { a.completionKey = ""; a.openPicture(t.picture) })
			})
		})
		return
	}
}
