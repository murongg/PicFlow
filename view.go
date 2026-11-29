package main

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type palette struct {
	base, layer, panel, card, control, hover, border, divider, text, muted, faint ui.Color
	drop, gridLine, dash, code, selection, chip, onChip                           ui.Color
	accent, onAccent, soft, warning, warnText, error, errorText                   ui.Color
}

var light = palette{
	base: ui.Hex("#E9E9E9"), layer: ui.Hex("#F6F6F6"), panel: ui.Hex("#FAFAFA"),
	card: ui.Hex("#FFFFFF"), control: ui.Hex("#EAEAEA"), hover: ui.Hex("#F0F0F0"),
	border: ui.Hex("#D8D8D8"), divider: ui.Hex("#E5E5E5"), text: ui.Hex("#181818"),
	muted: ui.Hex("#505050"), faint: ui.Hex("#646464"),
	drop: ui.Hex("#FCFCFC"), gridLine: ui.Hex("#ECECEC"), dash: ui.Hex("#919191"), code: ui.Hex("#EEEEEE"),
	selection: ui.Hex("#FAFAFA"), chip: ui.Hex("#191919"), onChip: ui.Hex("#FFFFFF"),
	accent: ui.Hex("#202020"), onAccent: ui.Hex("#FFFFFF"), soft: ui.Hex("#E4E4E4"),
	warning: ui.Hex("#FBEDE3"), warnText: ui.Hex("#A54E18"), error: ui.Hex("#FBEDE3"),
	errorText: ui.Hex("#B3261E"),
}

var dark = palette{
	base: ui.Hex("#181818"), layer: ui.Hex("#141414"), panel: ui.Hex("#202020"),
	card: ui.Hex("#202020"), control: ui.Hex("#272727"), hover: ui.Hex("#2E2E2E"),
	border: ui.Hex("#383838"), divider: ui.Hex("#292929"), text: ui.Hex("#F3F3F3"),
	muted: ui.Hex("#BBBBBB"), faint: ui.Hex("#999999"),
	drop: ui.Hex("#191919"), gridLine: ui.Hex("#262626"), dash: ui.Hex("#686868"), code: ui.Hex("#262626"),
	selection: ui.Hex("#303030"), chip: ui.Hex("#EEEEEE"), onChip: ui.Hex("#191919"),
	accent: ui.Hex("#EEEEEE"), onAccent: ui.Hex("#181818"), soft: ui.Hex("#373737"),
	warning: ui.Hex("#392E26"), warnText: ui.Hex("#EE9C62"), error: ui.Hex("#392E26"),
	errorText: ui.Hex("#F27A70"),
}

func (a *app) setPalette(c *ui.Context) palette {
	t := *c.Theme()
	isDark := a.theme == "dark" || a.theme == "system" && t.Dark
	p := light
	if isDark {
		p = dark
	}
	t.Dark, t.Background, t.Surface = isDark, p.base, p.card
	t.SurfaceHover, t.SurfacePressed, t.Border = p.hover, p.soft, p.border
	t.Text, t.TextMuted, t.Radius, t.FontSize = p.text, p.muted, 7, 13
	if runtime.GOOS == "windows" {
		t.Radius = 5
	}
	t.Accent, t.AccentText = p.accent, p.onAccent
	t.AccentHover, t.AccentPressed = p.accent.Mix(p.onAccent, .10), p.accent.Mix(p.onAccent, .18)
	t.InactiveAccent, t.Focus, t.Selection = p.accent, p.accent, p.soft
	c.SetTheme(&t)
	return p
}

func (a *app) view(c *ui.Context) {
	p := a.setPalette(c)
	if c.Vibrancy() && !c.Preferences().ReduceTransparency {
		// Let the native material through the sidebar while the content pane covers it.
		c.Root().Background(p.base.Alpha(0.28))
	}
	w, _ := c.Size()
	compact := w <= 860

	if a.recording != "" {
		a.recordShortcut(c)
	} else {
		primary := ui.Ctrl
		if runtime.GOOS == "darwin" {
			primary = ui.Cmd
		}
		if c.Shortcut(primary, ui.KeyK) {
			a.navigate("gallery")
			a.focusSearch = true
		}
		if !c.FocusTakesText() && c.Shortcut(primary, ui.KeyV) {
			a.pasteImage()
		}
	}

	ui.Column(c).Fill().Children(func() {
		if runtime.GOOS != "darwin" {
			a.titlebar(c, p)
		}
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			a.sidebar(c, p, compact)
			ui.Column(c).Grow(1).MinWidth(0).Background(p.layer).Children(func() {
				a.pageHeader(c, p)
				ui.Column(c.Key("page-host")).Grow(1).MinHeight(0).Clip().Children(func() {
					ui.Column(c.Key(a.page)).Grow(1).MinHeight(0).FillWidth().
						Background(p.layer).Transition(pageMotion).Children(func() {
						a.content(c, p, compact)
					})
					a.statusToast(c, p)
				})
			})
		})
	})
	a.completion(c, p)
	a.hostDialog(c, p)
	a.removeDialog(c, p)
	a.intakeDialogs(c, p)
	a.linkDialog(c, p)
	a.cloudDialogs(c, p)
	a.hostRemovalDialog(c, p)
	a.backupDialog(c, p)
}

func (a *app) titlebar(c *ui.Context, p palette) {
	height := titlebarHeight(c)
	bar := c.TitleBar()
	ui.Row(c).FillWidth().Height(height).AlignItems(ui.Center).
		Padding(0, bar.Right+12, 0, 12).Gap(8).DragWindow().Children(func() {
		if runtime.GOOS == "windows" {
			glyph(c, "pin", 14, p.accent)
			label(c, "PicFlow", 12, p.muted)
		} else {
			ui.Spacer(c)
			label(c, "PicFlow", 13, p.text).FontWeight(600)
			ui.Spacer(c)
		}
	})
}

func titlebarHeight(c *ui.Context) float32 {
	switch runtime.GOOS {
	case "darwin":
		return 0
	case "windows":
		return max(34, c.TitleBar().Height)
	default:
		return max(46, c.TitleBar().Height)
	}
}

func sidebarWidth(compact bool) float32 {
	if compact {
		return 64
	}
	return 220
}

func (a *app) sidebar(c *ui.Context, p palette, compact bool) {
	const topPadding = 10
	ui.Column(c).Width(sidebarWidth(compact)).FillHeight().Padding(topPadding, 10, 12).
		BorderWidth(0, 1, 0, 0).BorderColor(p.divider).Children(func() {
		if runtime.GOOS == "darwin" {
			// The column padding already contributes to the clearance under the traffic lights.
			ui.Box(c).FillWidth().Height(max(26, c.TitleBar().Bottom+6-topPadding)).DragWindow()
		}
		ui.Row(c).FillWidth().Height(36).Padding(0, 8, 6).Gap(9).AlignItems(ui.Center).
			DragWindow().Children(func() {
			glyph(c, "pin", 22, p.accent)
			if !compact {
				label(c, "PicFlow", 15, p.text).FontWeight(650)
			}
		})
		ui.Column(c).FillWidth().Gap(1).Children(func() {
			for _, n := range []struct{ id, icon, detail string }{
				{"upload", "i-up", ""},
				{"gallery", "i-gal", fmt.Sprint(len(a.images))},
				{"hosts", "i-host", fmt.Sprint(len(a.providers))},
				{"cloud", "i-folder", ""},
				{"rules", "i-rule", ""},
				{"settings", "i-set", ""},
			} {
				a.navItem(c.Key(n.id), p, n.id, a.t(n.id), n.icon, n.detail, compact)
			}
		})
		if compact {
			ui.Spacer(c)
			a.hostPicker(c.Key("compact-provider"), p, true)
			return
		}
		label(c, a.t("destination"), 11.5, p.faint).Padding(8, 9, 5).Margin(13, 0, 0)
		ui.Scroll(c.Key("destinations")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				for _, host := range a.providers {
					if host.status != "disabled" {
						a.sidebarProvider(c.Key(host.id), p, host)
					}
				}
			})
		})
		if len(a.providers) == 0 {
			button(c.Key("add-first-host"), p, a.t("addHost"), "i-host", false).
				FillWidth().OnClick(func() { a.navigate("hosts") })
		}
		a.usageFooter(c.Key("usage"), p)

	})
}

func (a *app) navItem(c *ui.Context, p palette, page, name, icon, detail string, compact bool) {
	active := a.page == page
	ink := p.muted
	b := ui.ButtonBase(c).Label(name).Selected(active).FillWidth().Height(33).
		Radius(c.Theme().Radius).AlignItems(ui.Center).Justify(ui.Start).Gap(10).Padding(0, 9).Transition(controlMotion)
	if active {
		b.Background(p.selection).Border(0.5, p.divider)
		ink = p.text
	} else if b.Hovered() {
		b.Background(p.hover)
	}
	if compact {
		b.Padding(0).Justify(ui.Center)
	}
	b.Children(func() {
		if active && runtime.GOOS == "windows" {
			ui.Box(c).Absolute().Left(0).Top(8).Size(3, 17).Radius(2).Background(p.accent)
		}
		glyph(c, icon, 16, ink)
		if !compact {
			label(c, name, 13, ink).Shrink(1).MaxLines(1)
			if detail != "" {
				ui.Spacer(c)
				label(c, detail, 11.5, p.faint)
			}
		}
	})
	b.OnClick(func() { a.navigate(page) })
}

func (a *app) sidebarProvider(c *ui.Context, p palette, host provider) {
	active := a.host == host.id
	ink := p.muted
	if active {
		ink = p.text
	}
	b := ui.ButtonBase(c).Label(a.t("uploadTo", a.providerName(host))).Selected(active).FillWidth().MinHeight(31).
		AlignItems(ui.Center).Justify(ui.Start).Gap(9).Padding(5, 9).Radius(c.Theme().Radius).Transition(controlMotion)
	if active {
		b.Background(p.selection.Alpha(.80)).Border(.5, p.divider)
	} else if b.Hovered() {
		b.Background(p.hover)
	}
	b.Children(func() {
		dot := ui.Box(c).Size(8, 8).Radius(4).Border(1, p.faint).Shrink(0)
		if active {
			dot.Background(p.accent).Border(1, p.accent)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			label(c, a.providerName(host), 13, ink).FillWidth().MaxLines(2)
			if host.id == "r2" {
				label(c, a.t("default"), 11, p.faint)
			}
			if host.status == "expiredKey" {
				label(c, a.t("needsUpdate"), 11, p.warnText)
			}
		})
	}).OnClick(func() { a.host = host.id; a.persistSoon(); a.redraw() })
}

func (a *app) pageHeader(c *ui.Context, p palette) {
	detail := ""
	switch a.page {
	case "upload":
		detail = a.t("todayCount", a.todayCount())
	case "gallery":
		detail = a.t("galleryCount", len(a.images))
	case "hosts":
		detail = a.t("hostCount", len(a.providers))
	case "cloud":
		if host := a.provider(a.cloud.host); isS3(host.backend) && host.bucket != "" {
			detail = host.bucket
		}
	}
	ui.Row(c).FillWidth().Height(52).Shrink(0).AlignItems(ui.Center).Gap(10).
		Padding(0, 20).BorderWidth(0, 0, 1, 0).BorderColor(p.divider).DragWindow().Children(func() {
		label(c, a.t(a.page), 15, p.text).FontWeight(600)
		if detail != "" {
			label(c, detail, 12, p.faint)
		}
	})
}

func (a *app) content(c *ui.Context, p palette, compact bool) {
	if a.page == "gallery" {
		a.gallery(c.Key("gallery-page"), p, compact)
	} else if a.page == "cloud" {
		a.cloudPage(c.Key("cloud-page"), p, compact)
	} else {
		padding, contentWidth := float32(24), float32(860)
		if compact {
			padding = 18
		}
		if a.page == "rules" || a.page == "settings" {
			contentWidth = 720
		}
		if a.page == "hosts" {
			contentWidth = 880
		}
		ui.Scroll(c.Key(a.page)).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(contentWidth).Padding(22, padding, 30).Gap(20).Children(func() {
				switch a.page {
				case "hosts":
					a.hosts(c, p, compact)
				case "rules":
					a.rules(c, p)
				case "settings":
					a.settings(c, p)
				default:
					a.upload(c, p, compact)
				}
			})
		})
	}
}

func (a *app) visibleStatus(c *ui.Context) string {
	switch a.status {
	case "recordDeleted", "recordsDeleted", "linksChecked", "hostSaved", "shortcutSaved", "historyExported", "linksEdited", "hostRemoved":
		now := c.Now()
		if a.statusUntil.IsZero() {
			// Give the message time to be read even if its window was hidden.
			a.statusUntil = now.Add(4 * time.Second)
		}
		remaining := a.statusUntil.Sub(now)
		if remaining <= 0 {
			a.setStatus("", "")
			return ""
		}
		c.After(remaining)
	}
	return a.statusMessage()
}

func (a *app) statusToast(c *ui.Context, p palette) {
	ui.Column(c.Key("status-toast-host")).Absolute().Left(12).Right(12).Bottom(16).
		ZIndex(2).AlignItems(ui.Center).PassThrough().Children(func() {
		message := a.visibleStatus(c)
		if message == "" {
			return
		}
		ui.Row(c.Key("status-toast")).Transition(noticeMotion).MaxWidthPercent(94).
			AlignItems(ui.Center).Gap(7).Radius(8).Padding(3, 4, 3, 10).
			Background(p.chip).Shadow(0, 2, 9, 0, ui.RGBA(0, 0, 0, .16)).Children(func() {
			glyph(c, "i-info", 14, p.onChip)
			label(c, message, 12, p.onChip).Shrink(1)
			iconButton(c, a.t("dismissNotice"), "i-x", ui.Transparent, p.onChip).
				OnClick(func() { a.setStatus("", "") })
		})
	})
}

func label(c *ui.Context, text string, size float32, ink ui.Color) ui.Element {
	return ui.Text(c, text).FontSize(size).TextColor(ink)
}

func glyph(c *ui.Context, name string, size float32, ink ui.Color) {
	ui.Icon(c, icons[name]).Size(size, size).Shrink(0).TextColor(ink)
}

func button(c *ui.Context, p palette, text, icon string, primary bool) ui.Element {
	bg, ink, outline := p.card, p.text, p.border
	if primary {
		bg, ink, outline = p.accent, p.onAccent, p.accent
	}
	b := ui.ButtonBase(c).Label(text).Height(28).Shrink(0).Radius(c.Theme().Radius).Padding(0, 10).Gap(6).
		AlignItems(ui.Center).Justify(ui.Center).Border(1, outline).TextColor(ink)
	if b.Pressed() {
		bg = bg.Mix(ink, 0.13)
	} else if b.Hovered() {
		bg = bg.Mix(ink, 0.06)
	}
	pressFeedback(b)
	b.Background(bg).Children(func() {
		if icon != "" {
			glyph(c, icon, 13, ink)
		}
		label(c, text, 12.5, ink).NoWrap()
	})
	return b
}

func (a *app) copyButton(c *ui.Context, p palette, pic picture, format, name, text string, primary bool) ui.Element {
	// Reserve space for both states so confirming a copy never shifts the link.
	copied := a.t("copied")
	width, _ := c.MeasureText(0, ui.Span{Text: text, Size: 12.5})
	confirmedWidth, _ := c.MeasureText(0, ui.Span{Text: copied, Size: 12.5})
	const chrome = 13 + 6 + 2*7 + 2 // icon, gap, padding and border
	icon := "i-copy"
	if a.copyConfirmed(c, pic, format) {
		icon, text = "i-ok", copied
		if !primary {
			p.card, p.text, p.border = p.soft, p.accent, p.accent.Mix(p.border, .7)
		}
	}
	return button(c, p, text, icon, primary).Padding(0, 7).MinWidth(max(width, confirmedWidth) + chrome).Label(name).OnClick(func() { a.copy(c, pic, format) })
}

func iconButton(c *ui.Context, text, icon string, bg, ink ui.Color) ui.Element {
	b := ui.ButtonBase(c).Label(text).Size(26, 26).Shrink(0).Radius(5).Center().FocusRingColor(ink)
	// Derive feedback from the icon so inverse surfaces keep their contrast.
	if b.Pressed() {
		bg = bg.MixOklab(ink, .22)
	} else if b.Hovered() {
		bg = bg.MixOklab(ink, .13)
	}
	pressFeedback(b)
	b.Background(bg).Children(func() { glyph(c, icon, 14, ink) })
	return b
}

func tag(c *ui.Context, text string, bg, ink ui.Color) {
	ui.Box(c).Radius(4).Background(bg).Padding(1, 6).Children(func() { label(c, text, 10.5, ink) })
}

func providerLogo(c *ui.Context, p palette, provider provider, size float32) {
	ui.Box(c).Size(size, size).Shrink(0).Center().Radius(7).Background(p.card).Border(1, p.border).Children(func() {
		id := provider.backend
		// Catalog entries and older records can identify the host only through their ID.
		if providerLogos[id] == nil {
			id, _, _ = strings.Cut(provider.id, "-")
		}
		if logo := providerLogos[id]; logo != nil {
			ink := p.text
			if id == "minio" {
				ink = ui.Hex("#C72C48")
			}
			ui.Image(c, logo).Size(size*0.63, size*0.63).Fit(ui.Contain).TextColor(ink)
		} else {
			label(c, provider.short, 11, p.accent).Bold()
		}
	})
}

func (a *app) hostPicker(c *ui.Context, p palette, compact bool) {
	sel := ui.SelectBase(c, &a.host)
	trigger := sel.Trigger.Width(150).Height(23).Gap(7).Padding(0, 8).Radius(5).AlignItems(ui.Center).
		Background(p.control).Label(a.t("switchHost"))
	if compact {
		trigger.Width(40)
	}
	trigger.Children(func() {
		name := a.providerName(a.provider(a.host))
		if compact {
			name = a.provider(a.host).short
		}
		label(c, name, 11.5, p.text).Grow(1).MaxLines(1)
		if !compact {
			label(c, "⌄", 13, p.muted)
		}
	})
	if sel.Trigger.Changed() {
		a.persistSoon()
		a.redraw()
	}
	sel.Popup(func(panel ui.Element) {
		panel.MinWidth(160).Padding(4).MaxHeight(168).Radius(6).Background(p.panel).Border(1, p.border)
		reveal(c, panel, ui.Pose{Y: -3, Fade: .22})
		ui.Scroll(c).Shrink(1).Children(func() {
			for _, host := range a.providers {
				if host.status == "disabled" {
					continue
				}
				item := sel.Item(host.id).Height(27).Padding(0, 9).AlignItems(ui.Center).Radius(4)
				if item.Highlighted() || host.id == a.host {
					item.Background(p.soft)
				}
				item.Children(func() { label(c, a.providerName(host), 12, p.text) })
			}
		})
	})
}

func fileSize(pic picture) string {
	return fmt.Sprintf("%.1f MB → %d KB", pic.mb, pic.kb)
}
