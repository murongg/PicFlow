package main

import (
	"testing"
	"time"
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
