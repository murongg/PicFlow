package main

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
)

func (a *app) rules(c *ui.Context, p palette) {
	settingsGroup(c.Key("compression"), p, a.t("compression"), a.t("compressionHint"), func() {
		settingRow(c.Key("format"), p, a.t("convertFormat"), a.t("keepGIF"), true, func() {
			settingSelect(c.Key("output-format"), p, &a.formatImage, a.t("convertFormat"), 168, []selectOption{
				{"WebP", "WebP"}, {"AVIF", "AVIF"}, {"original", a.t("keepOriginal")},
			}).OnChange(a.persistSoon)
		})
		settingRow(c.Key("quality"), p, a.t("quality"), a.t("qualityHint"), false, func() {
			ui.Slider(c, &a.quality, 40, 100).Width(144).Label(a.t("quality")).OnChange(a.persistSoon)
			label(c, fmt.Sprintf("%.0f", a.quality), 12, p.muted).Width(28)
		})
		settingRow(c.Key("size"), p, a.t("longestSide"), a.t("longestHint"), false, func() {
			settingSelect(c.Key("max-side"), p, &a.maxSide, a.t("longestSide"), 168, []selectOption{
				{"2560 px", "2560 px"}, {"1920 px", "1920 px"}, {"unlimited", a.t("unlimited")},
			}).OnChange(a.persistSoon)
		})
		settingRow(c.Key("exif"), p, a.t("stripExif"), a.t("stripExifHint"), false, func() {
			ui.Switch(c, &a.strip).Size(32, 19).Label(a.t("stripExif")).OnChange(a.persistSoon)
		})
		settingRow(c.Key("rotation"), p, a.t("rotateImage"), "", false, func() {
			a.intPicker(c, p, &a.rotate, a.t("rotateImage"), rotationOptions(a), a.persistSoon)
		})
	})
	settingsGroup(c.Key("naming"), p, a.t("naming"), a.t("namingHint"), func() {
		settingRow(c.Key("path"), p, a.t("pathRule"), a.t("example", a.filenamePreview()), true, func() {
			ui.TextInput(c, &a.pattern).Label(a.t("pathRule")).Font("monospace").Height(26).Width(246).Shrink(1).OnChange(a.persistSoon)
		})
		ui.Row(c).Wrap().Gap(6).Padding(0, 14, 10).Children(func() {
			for _, token := range []string{"{yyyy}", "{mm}", "{dd}", "{hash6}", "{name}", "{timestamp}"} {
				button(c.Key(token), p, token, "", false).Height(21).Background(p.control).
					OnClick(func() { a.pattern += token; a.persistSoon() })
			}
		})
	})
	settingsGroup(c.Key("watermark"), p, a.t("watermark"), "", func() {
		settingRow(c.Key("enable"), p, a.t("addWatermark"), a.t("watermarkHint"), true, func() {
			ui.Switch(c, &a.watermark).Size(32, 19).Label(a.t("addWatermark")).OnChange(a.persistSoon)
		})
		if a.watermark {
			settingRow(c.Key("text"), p, a.t("watermarkText"), "", false, func() {
				ui.TextInput(c, &a.watermarkText).Label(a.t("watermarkText")).Height(26).Width(190).OnChange(a.persistSoon)
			})
			settingRow(c.Key("watermark-options"), p, a.t("watermarkOptions"), "", false, func() {
				a.watermarkOptions(c, p, &a.watermarkPosition, &a.watermarkSize, &a.watermarkOpacity, a.persistSoon)
			})
		}
	})
}

func (a *app) filenamePreview() string {
	ext := strings.ToLower(a.formatImage)
	if a.formatImage == "original" {
		ext = "png"
	}
	example, err := objectName(a.pattern, a.t("screenshot"), ext, []byte("example"), time.Now())
	if err != nil {
		return a.t("invalidPath")
	}
	return example
}

func (a *app) settings(c *ui.Context, p palette) {
	language := a.t("language")
	settingsGroup(c.Key("language"), p, "", "", func() {
		settingRow(c, p, language, "", true, func() {
			options := []selectOption{{"", a.t("systemLanguage")}}
			for _, lang := range languages {
				options = append(options, selectOption{lang.tag, lang.name})
			}
			settingSelect(c.Key("language-picker"), p, &a.localeChoice, language, 184, options).
				OnChange(func() { mygo.App.SetLocale(a.localeChoice) })
		})
	})
	settingsGroup(c.Key("updates"), p, "", "", func() {
		detail := ""
		if version := mygo.App.Version(); version != "" {
			detail = a.t("currentVersion", version)
		}
		settingRow(c, p, a.t("softwareUpdate"), detail, true, func() {
			button(c.Key("check-for-updates"), p, a.t("checkForUpdates"), "", false).
				OnClick(updater.CheckForUpdates)
		})
	})
	settingsGroup(c.Key("shortcuts"), p, a.t("shortcuts"), a.t("shortcutsHint"), func() {
		a.shortcutSetting(c.Key("capture"), p, a.t("captureAndUpload"), "capture", a.captureKey, true)
		a.shortcutSetting(c.Key("paste"), p, a.t("uploadClipboard"), "paste", a.pasteKey, false)
		a.shortcutSetting(c.Key("tray"), p, a.t("openTray"), "tray", a.panelKey, false)
	})
	settingsGroup(c.Key("after-upload"), p, a.t("afterUpload"), "", func() {
		settingRow(c.Key("copy"), p, a.t("autoCopy"), a.t("autoCopyFormat"), true, func() {
			ui.Switch(c, &a.autoCopy).Size(32, 19).Label(a.t("autoCopy")).OnChange(a.persistSoon)
		})
		settingRow(c.Key("notification"), p, a.t("notification"), "", false, func() {
			ui.Switch(c, &a.notify).Size(32, 19).Label(a.t("notification")).OnChange(a.persistSoon)
		})
		settingRow(c.Key("watch"), p, a.t("watchClipboard"), a.t("watchHint"), false, func() {
			ui.Switch(c, &a.watch).Size(32, 19).Label(a.t("watchClipboard")).OnChange(func() { a.updateClipboardWatch(); a.persistSoon() })
		})
	})
	settingsGroup(c.Key("general"), p, a.t("general"), "", func() {
		settingRow(c.Key("startup"), p, a.t("startAtLogin"), "", true, func() {
			ui.Switch(c, &a.startup).Size(32, 19).Label(a.t("startAtLogin")).OnChange(a.updateStartup)
		})
		title, detail := a.t("showTaskbar"), a.t("trayOnly")
		if runtime.GOOS == "darwin" {
			title, detail = a.t("showDock"), a.t("menuBarOnly")
		} else if runtime.GOOS == "linux" {
			detail = a.t("topPanelOnly")
		}
		settingRow(c.Key("taskbar"), p, title, detail, false, func() {
			ui.Switch(c, &a.showTaskbar).Size(32, 19).Label(title).OnChange(func() { a.updateTaskbar(); a.persistSoon() })
		})
		settingRow(c.Key("close-to-tray"), p, a.t("minimizeToTray"), "", false, func() {
			ui.Switch(c, &a.closeToTray).Size(32, 19).Label(a.t("minimizeToTray")).OnChange(a.persistSoon)
		})
		settingRow(c.Key("theme"), p, a.t("appearance"), "", false, func() {
			ui.Row(c).Gap(2).Padding(2).Radius(7).Background(p.control).Children(func() {
				for _, mode := range []string{"system", "light", "dark"} {
					choice(c.Key(mode), p, a.t(mode), a.theme == mode).OnClick(func() {
						a.theme = mode
						a.updateSystemAppearance()
						a.persistSoon()
						a.redraw()
					})
				}
			})
		})
		settingRow(c.Key("export"), p, a.t("uploadHistory"), a.t("exportHistoryCount", len(a.images)), false, func() {
			button(c, p, a.t("export"), "", false).OnClick(a.exportHistory)
		})
	})
	a.workflowSettings(c, p)
	settingsGroup(c.Key("backup-sync"), p, a.t("backupSync"), "", func() {
		settingRow(c.Key("backup"), p, a.t("backupSync"), a.t("backupHint"), true, func() {
			button(c, p, a.t("backupSync"), "", false).OnClick(func() { a.backup.open = true })
		})
	})
}

func (a *app) updateSystemAppearance() {
	mode := mygo.ThemeSystem
	switch a.theme {
	case "light":
		mode = mygo.ThemeLight
	case "dark":
		mode = mygo.ThemeDark
	}
	mygo.Theme.SetSource(mode)
}

type selectOption struct{ value, name string }

func settingSelect(c *ui.Context, p palette, value *string, title string, width float32, options []selectOption) ui.Element {
	sel := ui.SelectBase(c, value)
	selected := ""
	for _, option := range options {
		if option.value == *value {
			selected = option.name
			break
		}
	}
	trigger := sel.Trigger.Width(width).Height(26).Label(title).
		Padding(0, 8).Gap(6).AlignItems(ui.Center).Radius(5).Border(1, p.border).Background(p.card).
		Children(func() {
			label(c, selected, 12, p.text).Grow(1).MinWidth(0).MaxLines(1)
			label(c, "⌄", 13, p.muted)
		})
	sel.Popup(func(panel ui.Element) {
		panel.MinWidth(width).MaxHeight(284).Padding(4).Radius(6).Background(p.panel).Border(1, p.border)
		ui.Scroll(c).Shrink(1).Children(func() {
			for _, option := range options {
				item := sel.Item(option.value).Label(option.name).Height(24).Padding(0, 8).AlignItems(ui.Center).Radius(4)
				if item.Highlighted() || option.value == *value {
					item.Background(p.soft)
				}
				item.Children(func() { label(c, option.name, 12, p.text) })
			}
		})
	})
	return trigger
}

func settingsGroup(c *ui.Context, p palette, title, intro string, content func()) {
	ui.Column(c).FillWidth().Gap(7).Children(func() {
		if title != "" {
			label(c, title, 13, p.text).FontWeight(600)
		}
		if intro != "" {
			label(c, intro, 12, p.faint).LineHeight(1.5)
		}
		ui.Column(c).FillWidth().Radius(10).Border(1, p.border).Background(p.card).Clip().Children(content)
	})
}

func settingRow(c *ui.Context, p palette, text, detail string, first bool, control func()) {
	row := ui.Row(c).FillWidth().MinHeight(47).Padding(9, 14).Gap(11).AlignItems(ui.Center)
	if !first {
		row.BorderWidth(1, 0, 0, 0).BorderColor(p.divider)
	}
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			label(c, text, 13, p.text)
			if detail != "" {
				label(c, detail, 11.5, p.faint)
			}
		})
		control()
	})
}

func (a *app) shortcutSetting(c *ui.Context, p palette, text, id, keys string, first bool) {
	settingRow(c, p, text, "", first, func() {
		b := ui.ButtonBase(c.Key(id)).Label(a.t("editShortcut", text)).Height(26).Radius(6).
			Background(p.card).Border(1, p.border).Padding(0, 8).Center()
		b.Children(func() {
			if a.recording == id {
				label(c, a.t("pressShortcut"), 12, p.accent)
			} else {
				keycaps(c, p, keys)
			}
		})
		b.OnClick(func() { a.recording = id })
	})
}

func (a *app) recordShortcut(c *ui.Context) {
	if c.Shortcut(0, ui.KeyEscape) {
		a.recording = ""
		return
	}
	mods := c.Modifiers()
	if mods&(ui.Ctrl|ui.Alt|ui.Cmd) == 0 {
		return
	}
	for key := ui.KeyA; key <= ui.KeyZ; key++ {
		if !c.Shortcut(mods, key) {
			continue
		}
		var parts []string
		for _, mod := range []struct {
			bit  ui.Modifiers
			name string
		}{{ui.Ctrl, "Ctrl"}, {ui.Cmd, "Super"}, {ui.Shift, "Shift"}, {ui.Alt, "Alt"}} {
			if mods&mod.bit != 0 {
				parts = append(parts, mod.name)
			}
		}
		keys := strings.Join(append(parts, string(rune('A'+key-ui.KeyA))), "+")
		if !a.bindShortcut(a.recording, keys) {
			a.recording = ""
			a.setStatus("shortcutUnavailable", "")
			return
		}
		switch a.recording {
		case "capture":
			a.captureKey = keys
		case "paste":
			a.pasteKey = keys
		case "tray":
			a.panelKey = keys
		}
		a.recording = ""
		a.setStatus("shortcutSaved", "")
		a.persistSoon()
		return
	}
}
