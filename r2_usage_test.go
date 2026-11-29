package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const testR2Account = "1234567890abcdef1234567890abcdef"

func TestR2AccountID(t *testing.T) {
	for _, endpoint := range []string{
		"https://" + testR2Account + ".r2.cloudflarestorage.com",
		"https://" + testR2Account + ".eu.r2.cloudflarestorage.com/",
	} {
		if got := r2AccountID(endpoint); got != testR2Account {
			t.Errorf("account for %q = %q", endpoint, got)
		}
	}
	for _, endpoint := range []string{
		"https://" + testR2Account + ".r2.cloudflarestorage.com.example.test",
		"https://storage.example.test",
		"https://example.r2.cloudflarestorage.com",
	} {
		if got := r2AccountID(endpoint); got != "" {
			t.Errorf("unrecognized endpoint %q returned %q", endpoint, got)
		}
	}
}

func TestR2UsageReadsTheCurrentStandardStorageMeter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/accounts/"+testR2Account+"/billable-usage" || r.URL.RawQuery != "" {
			t.Errorf("unexpected billing request: %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer mock-read-token" {
			t.Error("expected the separate Cloudflare read token")
		}
		fmt.Fprint(w, `{"success":true,"result":[
			{"ServiceFamilyName":"R2","ServiceName":"R2 Data Storage","BillingPeriodStart":"2040-01-17T00:00:00Z","SubscriptionId":"fixture","ConsumedUnit":"GB-months","ConsumedQuantity":7},
			{"ServiceFamilyName":"R2","ServiceName":"R2 Data Storage (First 10GB-Month included)","BillingPeriodStart":"2040-02-17T00:00:00Z","SubscriptionId":"fixture","ConsumedUnit":"GB-months","ConsumedQuantity":1.75},
			{"ServiceFamilyName":"R2","ServiceName":"R2 Data Storage","BillingPeriodStart":"2040-02-16T19:00:00-05:00","SubscriptionId":"fixture","ConsumedUnit":"GB-month","ConsumedQuantity":2.25},
			{"ServiceFamilyName":"R2","ServiceName":"R2 Data Storage","BillingPeriodStart":"2040-01-17T00:00:00Z","SubscriptionId":"fixture","ConsumedUnit":"GB-months","ConsumedQuantity":4},
			{"ServiceFamilyName":"R2","ServiceName":"R2 Infrequent Access Storage","BillingPeriodStart":"2040-02-17T00:00:00Z","SubscriptionId":"fixture","ConsumedUnit":"GB-months","ConsumedQuantity":14},
			{"ServiceFamilyName":"R2","ServiceName":"R2 Class B Operations","BillingPeriodStart":"2040-02-17T00:00:00Z","SubscriptionId":"fixture","ConsumedUnit":"Requests","ConsumedQuantity":180}
		]}`)
	}))
	defer server.Close()

	got, err := fetchR2Usage(context.Background(), server.Client(), server.URL, testR2Account, "mock-read-token")
	if err != nil || !got.billing || got.amount != 4 {
		t.Fatalf("wanted 4 GB-month of Standard storage, got %+v, %v", got, err)
	}
}

func TestR2UsageFallsBackWithoutInventingQuota(t *testing.T) {
	for _, billing := range []string{
		`{"success":false}`,
		`{"success":true,"result":[]}`,
		`{"success":true,"result":[{"ServiceFamilyName":"R2","ServiceName":"R2 Data Storage","BillingPeriodStart":"2040-02-17T00:00:00Z","ConsumedUnit":"GB","ConsumedQuantity":8}]}`,
		`{"success":true,"result":[
			{"ServiceFamilyName":"R2","ServiceName":"R2 Data Storage","BillingPeriodStart":"2040-02-17T00:00:00Z","SubscriptionId":"one","ConsumedUnit":"GB-month","ConsumedQuantity":2},
			{"ServiceFamilyName":"R2","ServiceName":"R2 Data Storage","BillingPeriodStart":"2040-02-17T00:00:00Z","SubscriptionId":"two","ConsumedUnit":"GB-month","ConsumedQuantity":3}
		]}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/accounts/" + testR2Account + "/billable-usage":
				fmt.Fprint(w, billing)
			case "/accounts/" + testR2Account + "/r2/metrics":
				fmt.Fprint(w, `{"success":true,"result":{"standard":{"published":{"payloadSize":1600000000,"metadataSize":200000000},"uploaded":{"payloadSize":2000000000}},"infrequentAccess":{"published":{"payloadSize":3000000000}}}}`)
			default:
				t.Errorf("unexpected request: %s", r.URL)
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		got, err := fetchR2Usage(context.Background(), server.Client(), server.URL, testR2Account, "mock-read-token")
		server.Close()
		if err != nil || got.billing || got.amount != 1.8 {
			t.Fatalf("wanted 1.8 GB of stored Standard objects, got %+v, %v", got, err)
		}
	}
}

func TestR2UsageRejectsMissingMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"success":true}`)
	}))
	defer server.Close()
	if _, err := fetchR2Usage(context.Background(), server.Client(), server.URL, testR2Account, "mock-read-token"); err == nil {
		t.Error("missing metrics must not look like zero usage")
	}
}

func TestR2UsageTokenUsesCompatibleCredentialRecord(t *testing.T) {
	var old credentialRecord
	if err := json.Unmarshal([]byte(`["mock-access","mock-secret","",""]`), &old); err != nil {
		t.Fatal(err)
	}
	cred := old.credentials()
	if cred.access != "mock-access" || cred.secret != "mock-secret" || cred.r2Token != "" {
		t.Fatal("legacy credentials changed")
	}
	cred.r2Token = "mock-read-token"
	if got := credentialWire(cred).credentials(); got != cred {
		t.Fatal("the read token did not round-trip through the credential record")
	}
}

func TestR2UsageCardFitsWideSidebarAndCompactHosts(t *testing.T) {
	for _, lang := range languages {
		t.Run(lang.tag, func(t *testing.T) {
			for _, width := range []int{1120, 680} {
				a := &app{state: newState()}
				a.page, a.locale, a.host = "hosts", lang.tag, "fixture"
				a.providers = []provider{{
					id: "fixture", backend: "r2", name: "Example R2",
					endpoint: "https://" + testR2Account + ".r2.cloudflarestorage.com",
				}}
				a.usage = map[string]*usageView{a.host: {host: a.providers[0], expires: time.Now().Add(time.Hour), r2: r2Usage{amount: 4, billing: true}}}
				view := ui.NewTester(a.view, width, 510)
				text := a.t("r2UsageAllowance", "4", "10")
				bounds, found := view.Find(text)
				if !found || bounds.X+bounds.W > float32(width) || bounds.Y+bounds.H > 510 {
					t.Fatalf("at width %d, R2 allowance %q is missing or clipped: %+v", width, text, bounds)
				}
				if width == 1120 && bounds.X+bounds.W > sidebarWidth(false) {
					t.Fatalf("R2 allowance fell outside the sidebar: %+v", bounds)
				}
				title, hasTitle := view.Find(a.t("r2UsageTitle"))
				bar, hasBar := view.Find(text + " · " + a.t("r2UsageLeft", "6"))
				if !hasTitle || !hasBar || title.Y+title.H > bar.Y || bar.Y+bar.H > bounds.Y {
					t.Fatalf("at width %d, expected the cycle title, progress bar and allowance in order", width)
				}
				a.usage[a.host].r2 = r2Usage{amount: 4}
				view.Frame()
				estimate := a.t("r2StorageEstimate", "4", "10")
				bar, found = view.Find(estimate)
				if !found || bar.W <= 0 || bar.H != 4 || bar.Y+bar.H > 510 {
					t.Fatalf("at width %d, the storage estimate progress bar is missing or clipped: %+v", width, bar)
				}
				y := int(bar.Y + bar.H/2)
				image := view.Image()
				if image.At(int(bar.X+bar.W*.2), y) == image.At(int(bar.X+bar.W*.6), y) {
					t.Fatal("the progress bar does not show the filled and remaining portions")
				}
				if view.HasText(text) || view.HasText(a.t("r2UsageLeft", "6")) || !view.HasText(a.t("r2CurrentStorage", "4")) {
					t.Fatal("snapshot storage was presented as a billing allowance")
				}
			}
		})
	}
}

func TestR2UsageRemainsVisibleWithManyDestinations(t *testing.T) {
	a := &app{state: newState()}
	a.host, a.locale = "fixture", "en"
	a.providers = []provider{{
		id: a.host, backend: "r2", name: "Example R2",
		endpoint: "https://" + testR2Account + ".r2.cloudflarestorage.com",
	}}
	for i := range 14 {
		a.providers = append(a.providers, provider{id: fmt.Sprint(i), backend: "s3", name: "Example target"})
	}
	a.usage = map[string]*usageView{a.host: {host: a.providers[0], expires: time.Now().Add(time.Hour), r2: r2Usage{amount: 4, billing: true}}}
	view := ui.NewTester(a.view, 1120, 510)
	rect, found := view.Find(a.t("r2UsageAllowance", "4", "10"))
	if !found || rect.Y+rect.H > 510 {
		t.Fatalf("the usage card fell below the sidebar: %v", rect)
	}
}

func TestR2UsageFooterUsesSidebarBackground(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			a := &app{state: newState()}
			a.host, a.locale, a.theme = "fixture", "en", theme
			a.providers = []provider{{
				id: a.host, backend: "r2", name: "Example R2",
				endpoint: "https://" + testR2Account + ".r2.cloudflarestorage.com",
			}}
			a.usage = map[string]*usageView{a.host: {host: a.providers[0], expires: time.Now().Add(time.Hour), r2: r2Usage{amount: 4, billing: true}}}
			view := ui.NewTester(a.view, 1120, 688)
			allowance, found := view.Find(a.t("r2UsageAllowance", "4", "10"))
			if !found {
				t.Fatal("the usage footer is missing")
			}
			// The padding left of the allowance should show the same surface as the sidebar margin.
			y := int(allowance.Y + allowance.H/2)
			frame := view.Image()
			if frame.At(int(allowance.X)-4, y) != frame.At(4, y) {
				t.Fatal("the usage footer has a separate card background")
			}
		})
	}
}
