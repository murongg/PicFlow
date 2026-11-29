package main

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

type usageView struct {
	host       provider
	expires    time.Time
	loading    bool
	problem    string
	r2         r2Usage
	qiniuBytes *int64
	qiniuMonth *qiniuMonth
}

const usageTTL = 5 * time.Minute

func (a *app) usageFor(host provider, now time.Time, force bool) *usageView {
	next := usageView{host: host, problem: "working", expires: now.Add(usageTTL)}
	if saved := a.usage[host.id]; saved != nil && saved.host == host {
		sameMonth := saved.qiniuMonth == nil || saved.qiniuMonth.start.Equal(qiniuMonthStart(now))
		if sameMonth && (saved.loading || !force && now.Before(saved.expires)) {
			return saved
		}
		next.problem, next.r2, next.qiniuBytes = saved.problem, saved.r2, saved.qiniuBytes
		if sameMonth {
			next.qiniuMonth = saved.qiniuMonth
		}
	}
	if a.usage == nil {
		a.usage = make(map[string]*usageView)
	}
	a.usage[host.id] = &next
	a.loadUsage(&next, now)
	return &next
}

func (a *app) loadUsage(view *usageView, now time.Time) {
	host := view.host
	var account, region, endpoint string
	if host.backend == "r2" {
		account = r2AccountID(host.endpoint)
		if account == "" {
			view.problem = "r2UsageEndpoint"
			return
		}
	} else {
		region, endpoint = qiniuUsageAPI(host)
		if region == "" {
			view.problem = "qiniuUsageRegion"
			return
		}
	}
	if host.credentialKey == "" {
		view.problem = "usageSetup"
		return
	}

	view.loading = true
	go func() {
		cred, err := loadCredentials(host.credentialKey)
		var r2 r2Usage
		var qiniuBytes *int64
		var month *qiniuMonth
		problem := "usageUnavailable"
		switch {
		case err != nil:
		case host.backend == "r2" && cred.r2Token == "":
			problem = "usageSetup"
		default:
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			if host.backend == "r2" {
				r2, err = fetchR2Usage(ctx, providerClient, cloudflareAPI, account, cred.r2Token)
			} else {
				qiniuBytes, month, err = loadQiniuStorage(ctx, host, cred, endpoint, region, now)
			}
			cancel()
			if err == nil {
				problem = ""
			} else if host.backend == "qn" && (errors.Is(err, remoteStatus(http.StatusUnauthorized)) ||
				errors.Is(err, remoteStatus(http.StatusForbidden))) {
				problem = "uploadDenied"
			}
		}
		mygo.RunOnMain(func() {
			// Switching hosts leaves requests running so their results can populate the cache.
			if a.usage[host.id] != view || a.quitting {
				return
			}
			view.r2, view.qiniuBytes, view.qiniuMonth = r2, qiniuBytes, month
			view.loading, view.problem, view.expires = false, problem, time.Now().Add(usageTTL)
			if a.host == host.id {
				a.redraw()
			}
		})
	}()
}

func loadQiniuStorage(ctx context.Context, host provider, cred credentials, endpoint, region string, now time.Time) (*int64, *qiniuMonth, error) {
	bucketCtx, cancelBucket := context.WithTimeout(ctx, 4*time.Second)
	size, err := fetchQiniuUsage(bucketCtx, providerClient, endpoint, region, cmp.Or(host.qiniuBucket, host.bucket), cred, now)
	cancelBucket()
	var bucketBytes *int64
	if err == nil {
		bucketBytes = &size
	}
	billCtx, cancelBill := context.WithTimeout(ctx, 4*time.Second)
	month, billErr := fetchQiniuBill(billCtx, providerClient, qiniuBillEndpoint, cred, now)
	cancelBill()
	if billErr != nil {
		month, billErr = estimateQiniuMonth(ctx, providerClient, qiniuStatsEndpoint, cred, now)
	}
	if billErr == nil {
		return bucketBytes, &month, nil
	}
	return bucketBytes, nil, err
}

func (a *app) usageFooter(c *ui.Context, p palette) {
	host := a.provider(a.host)
	if host.status == "disabled" || (host.backend != "r2" && host.backend != "qn") {
		return
	}
	view := a.usageFor(host, time.Now(), false)
	configure := view.problem == "usageSetup" || view.problem == "r2UsageEndpoint" || view.problem == "qiniuUsageRegion"
	title := "Cloudflare R2"
	if host.backend == "qn" {
		title = a.t("qiniu")
	} else if view.problem == "" && view.r2.billing {
		title = a.t("r2UsageTitle")
	}
	ui.Column(c).FillWidth().MaxWidth(290).Shrink(0).Gap(5).Padding(5, 9, 3).Children(func() {
		ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
			label(c, title, 11.5, p.muted).Grow(1).MinWidth(0).MaxLines(2)
			if !configure {
				refresh := a.t("refreshUsage")
				iconButton(c.Key("refresh"), refresh, "i-refresh", ui.Transparent, p.muted).
					Size(21, 21).Tooltip(refresh).Disabled(view.loading).
					OnClick(func() { a.usageFor(host, time.Now(), true); a.redraw() })
			}
		})
		if view.problem != "" {
			if view.problem != "usageSetup" {
				label(c, a.t(view.problem), 11.5, p.muted).FillWidth().MaxLines(3)
			}
			if configure {
				button(c.Key("configure"), p, a.t("usageSetup"), "", false).OnClick(func() {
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

		if host.backend == "qn" {
			a.qiniuUsageDetails(c, p, view.qiniuMonth)
			return
		}
		a.r2UsageDetails(c, p, view.r2)
	})
}

func (a *app) qiniuUsageDetails(c *ui.Context, p palette, month *qiniuMonth) {
	switch {
	case month == nil:
		label(c, a.t("qiniuMonthlyUnavailable"), 11.5, p.faint).MaxLines(2)
	case !month.estimated && month.used > 0 && month.freeUsed == 0:
		label(c, a.t("qiniuMonthlyTotal", a.usageNumber(month.used)), 11.5, p.muted).MaxLines(2)
	default:
		usageKey := "qiniuMonthlyUsage"
		if month.estimated {
			usageKey = "qiniuMonthlyEstimate"
		}
		used := a.usageNumber(month.used)
		if month.used > 0 && month.used < .005 {
			used = "<" + a.usageNumber(.01)
		}
		caption := a.t(usageKey, used, a.usageNumber(qiniuFreeGB))
		usageProgress(c, p, month.freeUsed/qiniuFreeGB, a.t("qiniu")+" · "+caption)
		label(c, caption, 11.5, p.muted).FillWidth().MaxLines(2)
	}
}

func (a *app) r2UsageDetails(c *ui.Context, p palette, usage r2Usage) {
	used := a.usageNumber(usage.amount)
	limit := a.usageNumber(r2FreeGBMonth)
	var caption, progress, remaining string
	if usage.billing {
		caption = a.t("r2UsageAllowance", used, limit)
		remaining = a.t("r2UsageLeft", a.usageNumber(max(0, r2FreeGBMonth-usage.amount)))
		progress = caption + " · " + remaining
	} else {
		label(c, a.t("r2CurrentStorage", used), 11.5, p.muted).FillWidth().MaxLines(2)
		// The current GB would contribute the same number of GB-months
		// if held for the full 30 days. Keep that projection separate from billing.
		caption = a.t("r2StorageEstimate", used, limit)
		progress = caption
	}
	usageProgress(c, p, usage.amount/r2FreeGBMonth, progress)
	label(c, caption, 11.5, p.faint).FillWidth().MaxLines(2).Tooltip(remaining)
}

func (a *app) usageNumber(value float64) string {
	return i18n.FormatNumber(a.language(), value, i18n.NumberOptions{MaxFractionDigits: 2})
}

func usageProgress(c *ui.Context, p palette, fraction float64, text string) {
	ui.Progress(c.Key("storage-progress"), min(1, fraction)).
		FillWidth().Height(4).Radius(2).Background(p.faint.Alpha(.16)).TextColor(p.accent).Label(text)
}
