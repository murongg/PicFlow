package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

type r2UsageView struct {
	host, account, credentialKey, problem string
	data                                  r2Usage
}

func (a *app) loadR2Usage(host provider, account string) {
	view := &r2UsageView{host: host.id, account: account, credentialKey: host.credentialKey, problem: "working"}
	a.r2Usage = view
	switch {
	case account == "":
		view.problem = "r2UsageEndpoint"
		return
	case host.credentialKey == "":
		view.problem = "r2UsageSetup"
		return
	}

	go func() {
		cred, err := loadCredentials(host.credentialKey)
		var data r2Usage
		problem := "r2UsageUnavailable"
		switch {
		case err != nil:
		case cred.r2Token == "":
			problem = "r2UsageSetup"
		default:
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			data, err = fetchR2Usage(ctx, providerClient, cloudflareAPI, account, cred.r2Token)
			cancel()
			if err == nil {
				problem = ""
			}
		}
		mygo.RunOnMain(func() {
			// A refresh or a change of host can supersede an in-flight result.
			if a.r2Usage != view || a.quitting {
				return
			}
			view.data, view.problem = data, problem
			a.redraw()
		})
	}()
}

func (a *app) r2UsageCard(c *ui.Context, p palette) {
	host := a.provider(a.host)
	if host.backend != "r2" || host.status == "disabled" {
		return
	}
	account := r2AccountID(host.endpoint)
	view := a.r2Usage
	if view == nil || view.host != host.id || view.account != account || view.credentialKey != host.credentialKey {
		a.loadR2Usage(host, account)
		view = a.r2Usage
	}
	configure := view.problem == "r2UsageSetup" || view.problem == "r2UsageEndpoint"
	title := "Cloudflare R2"
	if view.problem == "" && view.data.billing {
		title = a.t("r2UsageTitle")
	}
	ui.Column(c).FillWidth().MaxWidth(290).Shrink(0).Gap(5).Padding(5, 9, 3).Children(func() {
		ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
			label(c, title, 11.5, p.muted).Grow(1).MinWidth(0).MaxLines(2)
			if !configure {
				refresh := a.t("r2RefreshUsage")
				iconButton(c.Key("refresh"), refresh, "i-refresh", ui.Transparent, p.muted).
					Size(21, 21).Tooltip(refresh).Disabled(view.problem == "working").
					OnClick(func() { a.loadR2Usage(host, account); a.redraw() })
			}
		})
		if view.problem != "" {
			if view.problem != "r2UsageSetup" {
				label(c, a.t(view.problem), 11.5, p.muted).FillWidth().MaxLines(2)
			}
			if configure {
				button(c.Key("configure"), p, a.t("r2UsageSetup"), "", false).OnClick(func() {
					for i, target := range a.providers {
						if target.id == host.id {
							a.beginHostEdit(i, 0)
							return
						}
					}
				})
			}
			return
		}

		number := func(value float64) string {
			return i18n.FormatNumber(a.language(), value, i18n.NumberOptions{MaxFractionDigits: 2})
		}
		used := number(view.data.amount)
		limit := number(r2FreeGBMonth)
		var caption, progress, remaining string
		if view.data.billing {
			caption = a.t("r2UsageAllowance", used, limit)
			remaining = a.t("r2UsageLeft", number(max(0, r2FreeGBMonth-view.data.amount)))
			progress = caption + " · " + remaining
		} else {
			label(c, a.t("r2CurrentStorage", used), 11.5, p.muted).FillWidth().MaxLines(2)
			// The current GB would contribute the same number of GB-months
			// if held for the full 30 days. Keep that projection separate from billing.
			caption = a.t("r2StorageEstimate", used, limit)
			progress = caption
		}
		ui.Progress(c.Key("storage-progress"), min(1, view.data.amount/r2FreeGBMonth)).
			FillWidth().Height(4).Radius(2).Background(p.faint.Alpha(.16)).TextColor(p.accent).Label(progress)
		label(c, caption, 11.5, p.faint).FillWidth().MaxLines(2).Tooltip(remaining)
	})
}
