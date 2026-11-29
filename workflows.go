package main

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
)

func providerKind(backend string) int {
	if backend == "sftp" {
		backend = "dav"
	}
	for i, kind := range providerTypes {
		if kind.id == backend {
			return i
		}
	}
	return 0
}

func rotationOptions(a *app) []selectOption {
	return []selectOption{{"0", a.t("rotateOff")}, {"90", "90°"}, {"180", "180°"}, {"270", "270°"}}
}

func numberOptions(values ...int) []selectOption {
	out := make([]selectOption, 0, len(values))
	for _, value := range values {
		text := strconv.Itoa(value)
		out = append(out, selectOption{text, text})
	}
	return out
}

func (a *app) intPicker(c *ui.Context, p palette, value *int, title string, options []selectOption, changed func()) ui.Element {
	text := strconv.Itoa(*value)
	return settingSelect(c, p, &text, title, 106, options).OnChange(func() {
		if n, err := strconv.Atoi(text); err == nil {
			*value = n
			if changed != nil {
				changed()
			}
		}
	})
}

func (a *app) workflowSettings(c *ui.Context, p palette) {
	settingsGroup(c.Key("workflow"), p, a.t("workflowSettings"), "", func() {
		settingRow(c.Key("api"), p, a.t("localUploadAPI"), "http://"+uploadAPIAddress+"/upload", true, func() {
			ui.Switch(c, &a.apiEnabled).Size(32, 19).Label(a.t("localUploadAPI")).OnChange(func() {
				a.updateUploadAPI()
				a.persistSoon()
			})
		})
		settingRow(c.Key("interval"), p, a.t("queueInterval"), "", false, func() {
			a.intPicker(c, p, &a.queueDelay, a.t("queueInterval"), numberOptions(0, 1, 3, 5, 10, 30, 60, 300), a.persistSoon)
		})
		settingRow(c.Key("retries"), p, a.t("queueRetries"), "", false, func() {
			a.intPicker(c, p, &a.queueRetries, a.t("queueRetries"), numberOptions(0, 1, 2, 3, 4, 5), a.persistSoon)
		})
		settingRow(c.Key("mirror"), p, a.t("mirrorHost"), a.t("mirrorHint"), false, func() {
			options := []selectOption{{"", a.t("rotateOff")}}
			for _, host := range a.providers {
				if host.status != "disabled" {
					options = append(options, selectOption{host.id, a.providerName(host)})
				}
			}
			settingSelect(c, p, &a.mirrorHost, a.t("mirrorHost"), 148, options).OnChange(a.persistSoon)
		})
		settingRow(c.Key("template"), p, a.t("linkTemplate"), "$url  $fileName  $extName", false, func() {
			ui.TextInput(c, &a.linkTemplate).Width(230).Shrink(1).Height(26).
				Label(a.t("linkTemplate")).Placeholder("$url").OnChange(a.persistSoon)
		})
	})
}

func (a *app) hostWorkflowFields(c *ui.Context, p palette, f *hostForm) {
	invalidate := func() { f.tested, f.problem = false, "" }
	ui.Row(c.Key("processing")).Gap(9).AlignItems(ui.Center).Children(func() {
		ui.Switch(c, &f.ownRules).Size(32, 19).Label(a.t("hostProcessing")).Disabled(f.busy).OnChange(invalidate)
		label(c, a.t("hostProcessing"), 12, p.text)
	})
	if f.ownRules {
		settingSelect(c.Key("image-format"), p, &f.rules.Format, a.t("convertFormat"), 160,
			[]selectOption{{"original", a.t("keepOriginal")}, {"WebP", "WebP"}, {"AVIF", "AVIF"}}).Disabled(f.busy).OnChange(invalidate)
		ui.Row(c.Key("rotation")).Gap(7).AlignItems(ui.Center).Children(func() {
			label(c, a.t("rotateImage"), 12, p.muted)
			a.intPicker(c, p, &f.rules.Rotate, a.t("rotateImage"), rotationOptions(a), invalidate)
		})
		ui.Row(c.Key("quality")).Gap(7).AlignItems(ui.Center).Children(func() {
			label(c, a.t("quality"), 12, p.muted)
			a.intPicker(c, p, &f.rules.Quality, a.t("quality"), numberOptions(40, 60, 75, 82, 90, 100), invalidate)
		})
		ui.Row(c.Key("side")).Gap(7).AlignItems(ui.Center).Children(func() {
			label(c, a.t("longestSide"), 12, p.muted)
			a.intPicker(c, p, &f.rules.Longest, a.t("longestSide"), numberOptions(0, 1024, 1920, 2560, 4096), invalidate)
		})
		ui.Row(c.Key("metadata")).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Switch(c, &f.rules.Strip).Size(32, 19).Label(a.t("stripExif")).Disabled(f.busy).OnChange(invalidate)
			label(c, a.t("stripExif"), 12, p.muted)
		})
		field(c.Key("pattern"), p, a.t("pathRule"), "{name}", &f.rules.Pattern, false).Disabled(f.busy).OnChange(invalidate)
		field(c.Key("watermark"), p, a.t("watermarkText"), "", &f.rules.Watermark, false).Disabled(f.busy).OnChange(invalidate)
		if f.rules.Watermark != "" {
			a.watermarkOptions(c, p, &f.rules.WatermarkPosition, &f.rules.WatermarkSize, &f.rules.WatermarkOpacity, invalidate)
		}
	}
	if f.backend != "http" {
		return
	}
	ui.Row(c.Key("http")).Gap(9).AlignItems(ui.Center).Children(func() {
		ui.Switch(c, &f.advanced).Size(32, 19).Label(a.t("advancedHTTP")).Disabled(f.busy).OnChange(func() {
			if f.advanced && f.custom.Method == "" {
				f.custom.Method = "POST"
			}
			invalidate()
		})
		label(c, a.t("advancedHTTP"), 12, p.text)
	})
	if f.advanced {
		settingSelect(c.Key("http-method"), p, &f.custom.Method, a.t("httpMethod"), 100,
			[]selectOption{{"POST", "POST"}, {"PUT", "PUT"}}).Disabled(f.busy).OnChange(invalidate)
		field(c.Key("http-field"), p, a.t("httpFileField"), "file", &f.custom.FileField, false).Disabled(f.busy).OnChange(invalidate)
		field(c.Key("http-result"), p, a.t("httpResultPath"), "data.url", &f.custom.ResultPath, false).Disabled(f.busy).OnChange(invalidate)
		field(c.Key("http-headers"), p, a.t("httpHeaders"), `{"X-Name":"value"}`, &f.headers, true).Disabled(f.busy).OnChange(invalidate)
		field(c.Key("http-fields"), p, a.t("httpFields"), `{"folder":"images"}`, &f.fields, true).Disabled(f.busy).OnChange(invalidate)
	}
}

func (a *app) removeHost(id string) {
	if a.store == nil {
		return
	}
	host := a.provider(id)
	if host.backend == "" {
		return
	}
	next := a.state
	next.providers = slices.DeleteFunc(slices.Clone(next.providers), func(p provider) bool { return p.id == id })
	if next.host == id {
		next.host = ""
		if len(next.providers) > 0 {
			next.host = next.providers[0].id
		}
	}
	if next.mirrorHost == id {
		next.mirrorHost = ""
	}
	if next.filter == id {
		next.filter = "all"
	}
	if err := a.store.save(next); err != nil {
		a.setStatus("storageError", "")
		return
	}
	a.state = next
	delete(a.usage, id)
	if host.credentialKey != "" {
		a.retiredSecrets = append(a.retiredSecrets, host.credentialKey)
		a.clearRetiredSecrets()
	}
	a.setStatus("hostRemoved", "")
}

func (a *app) hostRemovalDialog(c *ui.Context, p palette) {
	ui.DialogBase(c.Key("host-removal"), &a.hostRemovalOpen, func(back, panel ui.Element) {
		styleWorkDialog(back, panel, p, 400)
		label(c, a.t("removeHost"), 15, p.text).Bold()
		label(c, a.t("removeHostHint", a.providerName(a.provider(a.hostRemovalID))), 12, p.muted)
		ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
			button(c.Key("cancel"), p, a.t("cancel"), "", false).OnClick(func() { a.hostRemovalOpen = false })
			destructive := p
			destructive.card, destructive.text = p.error, p.errorText
			button(c.Key("remove"), destructive, a.t("delete"), "", false).OnClick(func() {
				a.hostRemovalOpen = false
				a.removeHost(a.hostRemovalID)
			})
		})
	})
}

func (a *app) watermarkOptions(c *ui.Context, p palette, position *string, size, opacity *int, changed func()) {
	ui.Row(c).Gap(6).Wrap().Children(func() {
		settingSelect(c.Key("position"), p, position, a.t("watermarkPosition"), 118, []selectOption{
			{"", a.t("bottomRight")}, {"topLeft", a.t("topLeft")}, {"topRight", a.t("topRight")}, {"bottomLeft", a.t("bottomLeft")},
		}).OnChange(changed)
		a.intPicker(c.Key("size"), p, size, a.t("watermarkSize"),
			[]selectOption{{"0", a.t("autoSize")}, {"18", "18 px"}, {"24", "24 px"}, {"32", "32 px"}, {"48", "48 px"}}, changed)
		a.intPicker(c.Key("opacity"), p, opacity, a.t("watermarkOpacity"),
			[]selectOption{{"0", "84%"}, {"40", "40%"}, {"60", "60%"}, {"80", "80%"}, {"100", "100%"}}, changed)
	})
}
