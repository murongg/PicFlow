package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestUsageCacheSurvivesHostSwitchAndSkipsInFlightRefresh(t *testing.T) {
	a := &app{}
	now := time.Date(2040, 4, 8, 10, 0, 0, 0, time.UTC)
	first := provider{id: "a", backend: "r2", endpoint: "https://" + testR2Account + ".r2.cloudflarestorage.com"}
	second := provider{id: "b", backend: "qn", region: "ap-southeast-1"}
	cached := a.usageFor(first, now, false)
	if a.usageFor(second, now, false) == cached || a.usageFor(first, now.Add(time.Minute), false) != cached {
		t.Fatal("switching hosts discarded a fresh usage result")
	}
	refreshed := a.usageFor(first, now.Add(time.Minute), true)
	if refreshed == cached {
		t.Fatal("manual refresh did not bypass the cache")
	}
	refreshed.loading = true
	if a.usageFor(first, now.Add(time.Minute), true) != refreshed {
		t.Fatal("an in-flight request was replaced")
	}
	refreshed.loading = false
	if a.usageFor(first, now.Add(6*time.Minute), false) == refreshed {
		t.Fatal("expired usage was treated as fresh")
	}
	first.endpoint = "https://custom.example.test"
	if updated := a.usageFor(first, now.Add(6*time.Minute), false); updated.problem != "r2UsageEndpoint" {
		t.Fatal("changed settings reused the previous result")
	}
}

func TestUsageCacheDoesNotCarryQiniuAllowanceIntoNextMonth(t *testing.T) {
	a := &app{}
	now := time.Date(2040, 4, 30, 15, 59, 0, 0, time.UTC)
	host := provider{id: "a", backend: "qn", region: "ap-southeast-1"}
	old := a.usageFor(host, now, false)
	old.qiniuMonth = &qiniuMonth{start: qiniuMonthStart(now), used: 4, freeUsed: 4}
	if next := a.usageFor(host, now.Add(time.Minute), false); next == old || next.qiniuMonth != nil {
		t.Fatal("the previous month's quota remained visible after midnight")
	}
}

func TestUsageFooterKeepsLastResultOnRefreshError(t *testing.T) {
	a := &app{state: newState()}
	host := provider{id: "fixture", backend: "s3", name: "Example storage"}
	a.host, a.providers, a.page = host.id, []provider{host}, "hosts"
	a.usage = map[string]*usageView{host.id: {host: host, other: hostUsage{label: "usageObjects", used: 300}, problem: "usageUnavailable", expires: time.Now().Add(time.Hour)}}
	for _, theme := range []string{"light", "dark"} {
		a.theme = theme
		for _, lang := range languages {
			a.locale = lang.tag
			for _, size := range [][2]int{{680, 510}, {1120, 688}} {
				tester := ui.NewTester(a.view, size[0], size[1])
				caption := a.t("usageObjects") + " · 300 B"
				if bounds, ok := tester.Find(a.t("usageLastResult", caption)); !ok || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > float32(size[0]) || bounds.Y+bounds.H > float32(size[1]) {
					t.Fatalf("%s/%s %v: previous result is hidden", theme, lang.tag, size)
				}
				if _, ok := tester.Find(a.t("usageUnavailable")); !ok {
					t.Fatalf("%s/%s %v: missing refresh error", theme, lang.tag, size)
				}
			}
		}
	}
}

func TestUsageScanCancellationAndRefreshResults(t *testing.T) {
	a := &app{state: newState()}
	host := provider{id: "fixture", backend: "s3", name: "Example storage"}
	old := hostUsage{label: "usageObjects", used: 30}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	view := &usageView{host: host, loading: true, cancelScan: cancel, other: old}
	a.usage = map[string]*usageView{host.id: view}
	a.host, a.providers, a.page = host.id, []provider{host}, "hosts"
	tester := ui.NewTester(a.view, 680, 510)
	for i := 0; i < 64 && !tester.Focused(a.t("cancel")); i++ {
		tester.Key(0, ui.KeyTab)
	}
	if !tester.Focused(a.t("cancel")) {
		t.Fatal("cancel scan is unreachable from the keyboard")
	}
	tester.Key(0, ui.KeySpace)
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("keyboard did not cancel scan: %v", ctx.Err())
	}
	for _, problem := range []string{"usageCanceled", "usageUnavailable", "uploadDenied"} {
		a.finishUsage(view, usageView{host: host, problem: problem})
		if view.loading || view.cancelScan != nil || view.other != old || view.problem != problem {
			t.Fatalf("%s discarded previous usage: %+v", problem, view)
		}
	}
	empty := hostUsage{label: "usageObjects"}
	a.finishUsage(view, usageView{host: host, other: empty})
	if view.other != empty || view.problem != "" {
		t.Fatalf("successful empty result did not replace cached value: %+v", view)
	}
}

func TestPruneUsageStopsOnlyObsoleteScans(t *testing.T) {
	a := &app{state: newState(), usage: make(map[string]*usageView)}
	contexts := make(map[string]context.Context)
	for _, id := range []string{"selected", "switched", "removed", "edited"} {
		host := provider{id: id, backend: "s3", bucket: "old"}
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		contexts[id] = ctx
		a.usage[id] = &usageView{host: host, loading: true, cancelScan: cancel}
		if id == "edited" {
			host.bucket = "new"
		}
		if id != "removed" {
			a.providers = append(a.providers, host)
		}
	}
	a.host = "selected"
	a.pruneUsage()
	for id, ctx := range contexts {
		stale := id == "removed" || id == "edited"
		if (ctx.Err() != nil) != stale || (a.usage[id] == nil) != stale {
			t.Fatalf("%s: err=%v cached=%v", id, ctx.Err(), a.usage[id] != nil)
		}
	}
	a.quitting = true
	a.pruneUsage()
	if len(a.usage) != 0 || contexts["switched"].Err() == nil || contexts["selected"].Err() == nil {
		t.Fatal("quit left scans running")
	}
}
