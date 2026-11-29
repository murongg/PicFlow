package main

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

type usageView struct {
	host       provider
	expires    time.Time
	loading    bool
	cancelScan context.CancelFunc
	problem    string
	r2         r2Usage
	qiniuBytes *int64
	qiniuMonth *qiniuMonth
	other      hostUsage
}

const usageTTL = 5 * time.Minute

func (a *app) usageFor(host provider, now time.Time, force bool) *usageView {
	next := usageView{host: host, problem: "working", expires: now.Add(usageTTL)}
	if saved := a.usage[host.id]; saved != nil && saved.host == host {
		sameMonth := saved.qiniuMonth == nil || saved.qiniuMonth.start.Equal(qiniuMonthStart(now))
		if sameMonth && (saved.loading || !force && now.Before(saved.expires)) {
			return saved
		}
		next.problem, next.r2, next.qiniuBytes, next.other = saved.problem, saved.r2, saved.qiniuBytes, saved.other
		if sameMonth {
			next.qiniuMonth = saved.qiniuMonth
		}
	}
	if previous := a.usage[host.id]; previous != nil && previous.cancelScan != nil {
		previous.cancelScan()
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
	switch host.backend {
	case "r2":
		account = r2AccountID(host.endpoint)
		if account == "" {
			view.problem = "r2UsageEndpoint"
			return
		}
	case "qn":
		region, endpoint = qiniuUsageAPI(host)
		if region == "" {
			view.problem = "qiniuUsageRegion"
			return
		}
	}
	if host.credentialKey == "" && host.backend != "local" && host.backend != "dav" {
		view.problem = "usageSetup"
		return
	}

	ctx, cancelScan := usageScanContext(host.backend)
	view.cancelScan = cancelScan
	if cancelScan != nil {
		view.problem = "working"
	}
	view.loading = true
	go func() {
		cred, err := loadCredentials(host.credentialKey)
		cancel := cancelScan
		if cancel == nil {
			// A keychain prompt must not consume the time budget for a metadata request.
			ctx, cancel = context.WithTimeout(ctx, 12*time.Second)
		}
		defer cancel()
		result := usageView{host: host, problem: "usageUnavailable"}
		switch {
		case err != nil:
		case host.backend == "r2" && cred.r2Token == "", host.backend == "uploadcare" && cred.access == "":
			result.problem = "usageSetup"
		default:
			switch host.backend {
			case "r2":
				result.r2, err = fetchR2Usage(ctx, providerClient, cloudflareAPI, account, cred.r2Token)
			case "qn":
				result.qiniuBytes, result.qiniuMonth, err = loadQiniuStorage(ctx, host, cred, endpoint, region, now)
			default:
				result.other, err = fetchHostUsage(ctx, providerClient, host, cred)
			}
			if err == nil {
				result.problem = ""
			} else if errors.Is(err, remoteStatus(http.StatusUnauthorized)) || errors.Is(err, remoteStatus(http.StatusForbidden)) {
				result.problem = "uploadDenied"
			}
		}
		mygo.RunOnMain(func() {
			if errors.Is(ctx.Err(), context.Canceled) {
				result.problem = "usageCanceled"
			}
			a.finishUsage(view, result)
		})
	}()
}

func usageScanContext(backend string) (context.Context, context.CancelFunc) {
	switch backend {
	case "s3", "oss", "cos", "minio", "alist", "sftp", "local":
		// Scans use per-request timeouts. A healthy later page may start minutes after the first.
		return context.WithCancel(context.Background())
	default:
		return context.Background(), nil
	}
}

func (a *app) finishUsage(view *usageView, result usageView) {
	// A host switch may populate the cache, but a removed or reconfigured host must not.
	if a.usage[result.host.id] != view || a.quitting {
		return
	}
	if result.problem != "" {
		result.other = view.other
	}
	result.expires = time.Now().Add(usageTTL)
	*view = result
	if a.host == result.host.id {
		a.redraw()
	}
}

func (a *app) pruneUsage() {
	for id, view := range a.usage {
		if a.quitting || view.host != a.provider(id) {
			if view.cancelScan != nil {
				view.cancelScan()
			}
			delete(a.usage, id)
		}
	}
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
	if host.status == "disabled" || !supportsUsage(host.backend) {
		return
	}
	view := a.usageFor(host, time.Now(), false)
	configure := view.problem == "usageSetup" || view.problem == "r2UsageEndpoint" || view.problem == "qiniuUsageRegion"
	title := a.providerName(host)
	switch host.backend {
	case "uploadcare":
		if view.other.day != "" {
			title += " · " + view.other.day + " UTC"
		}
	case "imagekit":
		title = a.t("imagekitUsagePeriod", title)
	case "qn":
		title = a.t("qiniu")
	case "r2":
		title = "Cloudflare R2"
		if view.problem == "" && view.r2.billing {
			title = a.t("r2UsageTitle")
		}
	}
	ui.Column(c).FillWidth().MaxWidth(290).Shrink(0).Gap(5).Padding(5, 9, 3).Children(func() {
		ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
			label(c, title, 11.5, p.muted).Grow(1).MinWidth(0).MaxLines(2)
			if view.cancelScan != nil {
				cancel := a.t("cancel")
				iconButton(c.Key("cancel-scan"), cancel, "i-x", ui.Transparent, p.muted).
					Size(21, 21).Tooltip(cancel).OnClick(view.cancelScan)
			} else if !configure {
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
			if view.other.label == "" || configure {
				return
			}
		}

		switch host.backend {
		case "qn":
			a.qiniuUsageDetails(c, p, view.qiniuMonth)
		case "r2":
			a.r2UsageDetails(c, p, view.r2)
		default:
			a.hostUsageDetails(c, p, view.other, view.problem != "")
		}
	})
}

func (a *app) hostUsageDetails(c *ui.Context, p palette, usage hostUsage, stale bool) {
	caption := func(key, value string) string {
		text := a.t(key) + " · " + value
		if stale {
			return a.t("usageLastResult", text)
		}
		return text
	}
	row := func(text string) { label(c, text, 11.5, p.muted).FillWidth().MaxLines(2) }
	format := formatCloudSize
	if usage.label == "usageCredits" || usage.label == "images" {
		format = func(value int64) string { return a.usageNumber(float64(value)) }
	}
	text := caption(usage.label, formatUsageAmount(usage.used, usage.limit, format))
	if usage.limit > 0 {
		usageProgress(c, p, float64(usage.used)/float64(usage.limit), text)
	}
	row(text)
	if usage.objects != nil {
		row(caption("usageObjectCount", strconv.FormatInt(*usage.objects, 10)))
	}
	if usage.operations != nil {
		row(caption("usageOperations", strconv.FormatInt(*usage.operations, 10)))
	}
	if bw := usage.bandwidth; bw.Used != nil && *bw.Used >= 0 {
		row(caption("usageBandwidth", formatUsageAmount(*bw.Used, bw.Limit, formatCloudSize)))
	}
	if credits := usage.credits; credits.Used != nil && *credits.Used >= 0 {
		formatCredits := func(n float64) string {
			return i18n.FormatNumber(a.language(), n, i18n.NumberOptions{MaxFractionDigits: 6})
		}
		row(caption("usagePlanCredits", formatUsageAmount(*credits.Used, credits.Limit, formatCredits)))
	}
}

func formatUsageAmount[T int64 | float64](used, limit T, format func(T) string) string {
	value := format(used)
	if limit > 0 {
		value += " / " + format(limit)
	}
	return value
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
