package main

import (
	"fmt"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
)

func (a *app) gallery(c *ui.Context, p palette, compact bool) {
	current, selected := a.picture(a.selected)
	pictures := a.visiblePictures()
	a.galleryTools(c, p, compact, pictures)
	if selected && compact {
		ui.Scroll(c.Key("compact-details")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(20).Gap(10).Children(func() { a.pictureDetails(c, p, current) })
		})
		return
	}
	w, _ := c.Size()
	gridWidth := w - sidebarWidth(compact) - 40
	if !compact && a.gallerySelection == nil {
		gridWidth -= 290
	}
	columns := max(2, int((gridWidth+12)/144))
	tileHeight := ((gridWidth - float32(columns-1)*12) / float32(columns)) * .75
	ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Scroll(c.Key("gallery-grid")).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(18, 20, 30).Gap(10).Children(func() {
				if len(pictures) == 0 {
					label(c, a.t("noMatchingImages"), 13, p.muted).Padding(15, 0)
					return
				}
				for first := 0; first < len(pictures); {
					last := first + 1
					for last < len(pictures) && a.pictureDay(pictures[last]) == a.pictureDay(pictures[first]) {
						last++
					}
					caption := label(c, a.dateLabel(a.pictureDay(pictures[first])), 12, p.faint)
					if first > 0 {
						caption.Margin(10, 0, 0)
					}
					ui.Grid(c.Key(pictures[first].key + "-day")).Columns(columns).Gap(12).FillWidth().Children(func() {
						for _, pic := range pictures[first:last] {
							a.galleryTile(c.Key(pic.key), p, pic, tileHeight)
						}
					})
					first = last
				}
			})
		})
		if !compact && a.gallerySelection == nil {
			ui.Scroll(c.Key("details")).Width(290).Shrink(0).MinHeight(0).
				BorderWidth(0, 0, 0, 1).BorderColor(p.divider).Children(func() {
				ui.Column(c).FillWidth().Padding(16).Gap(10).Children(func() {
					if selected {
						a.pictureDetails(c, p, current)
					} else {
						ui.Box(c).FillWidth().Height(80).Center().Children(func() {
							label(c, a.t("chooseImageDetails"), 13, p.muted)
						})
					}
				})
			})
		}
	})
}

func (a *app) galleryTools(c *ui.Context, p palette, compact bool, pictures []picture) {
	ui.Row(c).FillWidth().MinHeight(52).Shrink(0).AlignItems(ui.Center).Gap(7).Wrap().
		Padding(10, 20).BorderWidth(0, 0, 1, 0).BorderColor(p.divider).Children(func() {
		searchWidth := float32(210)
		if compact {
			searchWidth = 160
		}
		const fontSize = 12
		placeholder := a.t("searchHint")
		hintWidth, _ := c.MeasureText(0, ui.Span{Text: placeholder, Size: fontSize})
		const decoration = 2*8 + 13 + 6 + 2*2 + 2 // padding, icon, gap and room for rounding
		ui.Row(c).Width(max(searchWidth, hintWidth+decoration)).Height(28).Gap(6).AlignItems(ui.Center).
			Padding(0, 8).Radius(c.Theme().Radius).Background(p.control).Children(func() {
			glyph(c, "i-search", 13, p.faint)
			field := ui.TextInput(c.Key("gallery-search"), &a.query).Label(a.t("searchImages")).
				Placeholder(placeholder).Height(26).Grow(1).MinWidth(0).
				Padding(0, 2).Border(0, ui.Transparent).Background(ui.Transparent).FontSize(fontSize)
			field.OnChange(func() {
				a.selected = ""
				clear(a.gallerySelection)
			})
			if a.focusSearch {
				field.Focus()
				a.focusSearch = false
			}
		})
		options := []selectOption{{"all", a.t("all")}}
		for _, host := range a.providers {
			name := host.short
			if host.nameKey == "" && host.name != "" {
				name = host.name
			}
			options = append(options, selectOption{host.id, name})
		}
		for _, option := range options {
			active := a.filter == option.value
			bg, ink, border := ui.Transparent, p.muted, p.border
			if active {
				bg, ink, border = p.chip, p.onChip, p.chip
			}
			ui.ButtonBase(c.Key(option.value)).Label(option.name).Selected(active).Height(24).
				Padding(0, 9).Radius(12).Center().Background(bg).Border(1, border).Transition(controlMotion).
				Children(func() { label(c, option.name, 12, ink) }).
				OnClick(func() {
					if a.filter != option.value {
						a.filter, a.selected = option.value, ""
						clear(a.gallerySelection)
					}
				})
		}
		ui.Spacer(c)
		button(c.Key("links"), p, a.t("checkLinks"), "i-link", false).
			Disabled(a.checkingLinks || len(a.images) == 0).OnClick(a.checkLinks)
		button(c.Key("clean-broken"), p, a.t("cleanBroken"), "", false).
			Disabled(a.checkingLinks || !slices.ContainsFunc(a.images, func(pic picture) bool { return pic.dead })).
			OnClick(func() {
				broken := make(map[string]bool)
				for _, pic := range a.images {
					if pic.dead {
						broken[pic.key] = true
					}
				}
				a.beginRemoval(broken)
			})
		if a.gallerySelection == nil {
			button(c.Key("rewrite"), p, a.t("rewriteLinks"), "", false).Disabled(len(pictures) == 0).
				OnClick(func() { a.editLinks(pictures, nil) })
			button(c.Key("select"), p, a.t("selectImages"), "", false).Disabled(len(pictures) == 0).
				OnClick(func() {
					a.selected = ""
					a.gallerySelection = make(map[string]bool)
				})
		}
	})
	if a.gallerySelection != nil {
		ui.Row(c.Key("gallery-selection")).FillWidth().Shrink(0).Gap(7).Wrap().AlignItems(ui.Center).
			Padding(7, 20).BorderWidth(0, 0, 1, 0).BorderColor(p.divider).Children(func() {
			label(c, a.t("selectedImages", len(a.gallerySelection)), 12, p.muted)
			ui.Spacer(c)
			button(c.Key("select-visible"), p, a.t("selectVisible"), "", false).Disabled(len(pictures) == 0).
				OnClick(func() {
					for _, pic := range pictures {
						a.gallerySelection[pic.key] = true
					}
				})
			button(c.Key("delete-selection"), p, a.t("deleteSelected"), "i-del", false).
				Disabled(len(a.gallerySelection) == 0).OnClick(func() { a.beginRemoval(a.gallerySelection) })
			button(c.Key("rewrite-selection"), p, a.t("rewriteLinks"), "", false).
				Disabled(len(a.gallerySelection) == 0).OnClick(func() { a.editLinks(pictures, a.gallerySelection) })
			button(c.Key("done-selecting"), p, a.t("doneSelecting"), "", false).
				OnClick(func() { a.gallerySelection = nil })
		})
	}
}

func choice(c *ui.Context, p palette, text string, active bool) ui.Element {
	bg, ink := ui.Transparent, p.muted
	b := ui.ButtonBase(c).Label(text).Selected(active).Height(24).Padding(0, 8).Radius(5).Center()
	if active {
		bg, ink = p.card, p.text
	} else if b.Hovered() {
		bg = p.hover
	}
	return b.Background(bg).Children(func() { label(c, text, 12, ink) })
}

func (a *app) galleryTile(c *ui.Context, p palette, pic picture, height float32) {
	b := ui.ButtonBase(c).Label(pic.name).FillWidth().Height(height).Radius(8).Clip().Border(2, ui.Transparent).Transition(controlMotion)
	selecting := a.gallerySelection != nil
	selected := a.selected == pic.key
	if selecting {
		selected = a.gallerySelection[pic.key]
		b.AccessSelected(selected)
	}
	hover := b.Hovered()
	b.Children(func() {
		thumbnail(c, pic).Fill()
		ui.Box(c).Absolute().Top(6).Left(6).Children(func() {
			if pic.dead {
				tag(c, a.t("brokenLink"), p.warning, p.warnText)
			} else {
				tag(c, a.provider(pic.host).short, p.panel, p.muted)
			}
		})
		if selecting {
			badge := ui.Box(c).Absolute().Top(6).Right(6).Size(20, 20).Center().Radius(5).Background(p.card).Border(1, p.border)
			if selected {
				badge.Background(p.accent).Border(1, p.accent).Children(func() {
					glyph(c, "i-ok", 13, p.onAccent)
				})
			}
		}
		if selected || hover {
			ui.Box(c.Key("caption")).Absolute().Bottom(0).Left(0).Right(0).Height(24).Padding(5, 7).Transition(fadeMotion).
				Background(ui.RGBA(0, 0, 0, .65)).Children(func() {
				label(c, pic.name, 11, ui.Hex("#FFFFFF")).MaxLines(1)
			})
		}
	})
	if selected {
		b.Border(2, p.accent)
	}
	b.OnClick(func() {
		if !selecting {
			a.openPicture(pic)
		} else if selected {
			delete(a.gallerySelection, pic.key)
		} else {
			a.gallerySelection[pic.key] = true
		}
	})
}

func (a *app) openPicture(pic picture) {
	a.navigate("gallery")
	a.selected = pic.key
}

func (a *app) pictureDetails(c *ui.Context, p palette, pic picture) {
	thumbnail(c, pic).FillWidth().Height(192).Radius(8)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			label(c, pic.name, 13, p.text).FontWeight(600)
			label(c, a.t("uploadedOn", a.dateLabel(a.pictureDay(pic))), 11.5, p.faint)
		})
		iconButton(c.Key("close-details"), a.t("closeDetails"), "i-x", ui.Transparent, p.muted).
			OnClick(func() { a.selected = "" })
	})
	status := a.t("uploadComplete")
	if pic.dead {
		status = a.t("brokenLink")
	}
	rows := [][2]string{{a.t("host"), a.providerName(a.provider(pic.host))}}
	size := fmt.Sprintf("%d KB", pic.kb)
	if pic.width > 0 && pic.height > 0 {
		rows = append(rows, [2]string{a.t("dimensions"), fmt.Sprintf("%d × %d", pic.width, pic.height)})
		size = fileSize(pic)
	}
	rows = append(rows, [2]string{a.t("size"), size}, [2]string{a.t("status"), status})
	for _, row := range rows {
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			label(c, row[0], 12, p.faint).Width(58)
			label(c, row[1], 12, p.text).Grow(1)
		})
	}
	if pic.mirrorURL != "" {
		button(c.Key("mirror-link"), p, a.t("copyMirrorLink"), "i-link", false).OnClick(func() {
			c.WriteClipboard(pic.mirrorURL)
		})
	} else if pic.mirrorFailed {
		label(c, a.t("mirrorFailed"), 12, p.warnText)
	}
	for _, format := range formats {
		if format == "Custom" && a.linkTemplate == "" {
			continue
		}
		ui.Row(c.Key(format)).FillWidth().MinWidth(0).Height(24).AlignItems(ui.Center).Gap(7).
			Children(func() {
				label(c, format, 11.5, p.faint).Width(58).Shrink(0)
				label(c, a.link(pic, format), 11, p.muted).Font("monospace").Grow(1).MinWidth(0).
					Padding(4, 6).Radius(4).Background(p.control).MaxLines(1)
				icon, bg, ink := "i-copy", p.card, p.muted
				if a.copyConfirmed(c, pic, format) {
					icon, bg, ink = "i-ok", p.soft, p.accent
				}
				iconButton(c.Key("copy"), a.t("copyFormat", format), icon, bg, ink).
					Size(24, 24).Border(1, p.border).OnClick(func() { a.copy(c, pic, format) })
			})
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Margin(4, 0, 0).Children(func() {
		button(c.Key("edit-link"), p, a.t("editLink"), "", false).OnClick(func() {
			a.linkEdit = linkEditor{open: true, ids: map[string]bool{pic.key: true}, single: pic.key, replace: pic.url}
		})
		button(c.Key("reupload"), p, a.t("reupload"), "", false).Disabled(pic.asset == "").OnClick(func() { a.reupload(pic) })
		button(c.Key("delete"), p, a.t("deleteRecord"), "", false).
			OnClick(func() { a.beginRemoval(map[string]bool{pic.key: true}) })
	})
}

func (a *app) beginRemoval(ids map[string]bool) {
	if len(ids) != 0 {
		a.pendingRemoval = maps.Clone(ids)
		a.remove = true
	}
}

func (a *app) removeDialog(c *ui.Context, p palette) {
	if !a.remove {
		a.pendingRemoval = nil
		return
	}
	ui.DialogBase(c.Key("remove"), &a.remove, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .24))
		title := a.t("deleteRecordsTitle", len(a.pendingRemoval))
		panel.Label(title).Width(360).MaxWidthPercent(90).Padding(16).Gap(16).Radius(10).
			Background(p.card).Border(1, p.border).Shadow(0, 7, 24, 0, ui.RGBA(0, 0, 0, .17))
		ui.Row(c).Gap(11).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Size(34, 34).Shrink(0).Center().Radius(8).Background(p.error).Children(func() {
				glyph(c, "i-del", 17, p.errorText)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				label(c, title, 15, p.text).FontWeight(650)
				label(c, a.t("deleteRecordsHint"), 12, p.muted)
			})
		})
		ui.Row(c).FillWidth().Justify(ui.End).Gap(7).Wrap().Children(func() {
			button(c.Key("cancel"), p, a.t("cancel"), "", false).OnClick(func() { a.remove = false })
			destructive := p
			destructive.card, destructive.text, destructive.border = p.error, p.errorText, p.errorText.Alpha(.3)
			button(c.Key("confirm"), destructive, a.t("delete"), "", false).OnClick(a.deleteRecords)
		})
	})
}
