package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestQiniuUsageAppearsWhenSelected(t *testing.T) {
	a := &app{state: newState()}
	a.locale, a.host = "en", "fixture"
	a.providers = []provider{{
		id: a.host, backend: "qn", name: "Example host",
		endpoint: "https://s3.ap-southeast-1.qiniucs.com", bucket: "example-bucket", region: "ap-southeast-1",
	}}
	view := ui.NewTester(a.view, 1120, 688)
	title, found := view.Find(a.t("qiniu"))
	if !found || title.X+title.W > sidebarWidth(false) || title.Y < 600 {
		t.Fatalf("Qiniu usage did not appear in the sidebar footer: %+v", title)
	}
}

func TestQiniuUsageQueriesLatestSignedStorageSample(t *testing.T) {
	now := time.Date(2040, 1, 17, 18, 7, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const uri = "/v6/space?begin=20400118000000&bucket=example-bucket&end=20400118020500&g=5min&region=as0"
		const date = "20400117T180700Z"
		const contentType = "application/x-www-form-urlencoded"
		if r.Method != "GET" || r.URL.RequestURI() != uri || r.Header.Get("X-Qiniu-Date") != date || r.Header.Get("Content-Type") != contentType {
			t.Errorf("unexpected Qiniu request: %s %s", r.Method, r.URL)
		}
		mac := hmac.New(sha1.New, []byte("mock-secret"))
		fmt.Fprintf(mac, "GET %s\nHost: %s\nContent-Type: %s\nX-Qiniu-Date: %s\n\n", uri, r.Host, contentType, date)
		if want := "Qiniu mock-access:" + base64.URLEncoding.EncodeToString(mac.Sum(nil)); r.Header.Get("Authorization") != want {
			t.Error("Qiniu request did not use the management signature")
		}
		open := now.Truncate(5 * time.Minute)
		fmt.Fprintf(w, `{"times":[%d,%d,%d,%d],"datas":[2621440,6000,null,0]}`,
			open.Add(-10*time.Minute).Unix(), open.Add(-15*time.Minute).Unix(),
			open.Add(-5*time.Minute).Unix(), open.Unix())
	}))
	defer server.Close()

	cred := credentials{access: "mock-access", secret: "mock-secret"}
	got, err := fetchQiniuUsage(context.Background(), server.Client(), server.URL, "as0", "example-bucket", cred, now)
	if err != nil || got != 2621440 {
		t.Fatalf("wanted newest valid sample of 2621440 bytes, got %d, %v", got, err)
	}
}

func TestQiniuUsageDistinguishesZeroFromMissing(t *testing.T) {
	cases := []struct {
		body   string
		failed bool
	}{
		{`{"times":[4000],"datas":[0]}`, false},
		{`{"times":[],"datas":[]}`, true},
		{`{"times":[4000],"datas":[null]}`, true},
		{`{"times":[4000,4300],"datas":[12]}`, true},
		{`{"times":[4000],"datas":[-1]}`, true},
	}
	for _, tc := range cases {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, tc.body)
		}))
		cred := credentials{access: "mock-access", secret: "mock-secret"}
		now := time.Date(2040, 1, 17, 18, 7, 0, 0, time.UTC)
		got, err := fetchQiniuUsage(context.Background(), server.Client(), server.URL, "as0", "example-bucket", cred, now)
		server.Close()
		if got != 0 || (err != nil) != tc.failed {
			t.Errorf("response %s: got %d, %v", tc.body, got, err)
		}
	}
}

func TestQiniuMonthlyUsageUsesTheCurrentStandardStorageBill(t *testing.T) {
	now := time.Date(2040, 2, 18, 0, 10, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/billing-api/v2/bill/snapshot" || r.URL.Query().Get("date") != "2040-02-18T00:00:00" {
			t.Errorf("unexpected billing request: %s", r.URL)
			http.Error(w, "unexpected billing request", http.StatusBadRequest)
			return
		}
		if r.Header.Get("X-Qiniu-Date") != "20400218T001000Z" || r.Header.Get("Authorization") == "" {
			t.Error("missing managed authentication")
		}
		fmt.Fprint(w, `{"code":0,"data":{"list":[
			{"product":"对象存储","item":"标准存储-亚太","start":"2040-02-01T00:00:00","end":"2040-02-18T00:00:00","usage_unit":"GB","total_usage":4096,"package_usage":4096,"usage_coefficient":1024},
			{"product":"对象存储","item":"存储空间-华南","start":"2040-02-05T00:00:00","end":"2040-02-18T00:00:00","usage_unit":"GB","total_usage":8192,"package_usage":6144,"usage_coefficient":1024},
			{"product":"对象存储","item":"标准存储CDN回源流出流量-华南","usage_unit":"GB","total_usage":32768,"package_usage":1024,"usage_coefficient":1024},
			{"product":"对象存储","item":"低频存储-亚太","usage_unit":"GB","total_usage":32768,"package_usage":0,"usage_coefficient":1024},
			{"product":"对象存储","item":"标准存储-亚太","start":"2040-01-01T00:00:00","end":"2040-02-01T00:00:00","usage_unit":"GB","total_usage":20480,"package_usage":10240,"usage_coefficient":1024}
		]}}`)
	}))
	defer server.Close()
	cred := credentials{access: "mock-access", secret: "mock-secret"}
	got, err := fetchQiniuBill(context.Background(), server.Client(), server.URL, cred, now)
	if err != nil || got.used != 12 || got.freeUsed != 10 || got.estimated {
		t.Fatalf("expected 12 GB, of which 10 GB are free: %+v, %v", got, err)
	}
}

func TestQiniuMonthlyEstimateUsesAllCompletedAccountDays(t *testing.T) {
	now := time.Date(2040, 2, 3, 10, 0, 0, 0, time.UTC)
	firstDay := time.Date(2040, 1, 31, 16, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.URL.Path != "/v6/space" || query.Get("begin") != "20400201000000" ||
			query.Get("end") != "20400203000000" || query.Get("g") != "day" || query.Has("bucket") || query.Has("region") {
			t.Errorf("unexpected account usage request: %s", r.URL)
		}
		fmt.Fprintf(w, `{"times":[%d,%d,%d],"datas":[31138512896,0,99999999999]}`,
			firstDay.Unix(), firstDay.AddDate(0, 0, 1).Unix(), firstDay.AddDate(0, 0, 2).Unix())
	}))
	defer server.Close()
	cred := credentials{access: "mock-access", secret: "mock-secret"}
	got, err := estimateQiniuMonth(context.Background(), server.Client(), server.URL, cred, now)
	if err != nil || got.used != 1 || got.freeUsed != 1 || !got.estimated {
		t.Fatalf("expected a 1 GB-month estimate using the full leap month: %+v, %v", got, err)
	}
}

func TestQiniuUsageUsesMeteringRegion(t *testing.T) {
	tests := []struct{ region, endpoint, wantRegion, wantEndpoint string }{
		{"ap-southeast-1", "", "as0", "https://api.qiniuapi.com"},
		{"", "https://s3.cn-east-1.qiniucs.com", "z0", "https://api.qiniuapi.com"},
		{"us-north-1", "", "na0", "https://api.qiniuapi.com"},
		{"ap-southeast-2", "", "ap-southeast-2", "https://api-ap-southeast-2.qiniuapi.com"},
		{"ap-southeast-3", "", "ap-southeast-3", "https://api-ap-southeast-3.qiniuapi.com"},
		{"", "https://s3.example.test", "", ""},
	}
	for _, tc := range tests {
		region, endpoint := qiniuUsageAPI(provider{region: tc.region, endpoint: tc.endpoint})
		if region != tc.wantRegion || endpoint != tc.wantEndpoint {
			t.Errorf("region %q and endpoint %q: got %q and %q", tc.region, tc.endpoint, region, endpoint)
		}
	}
}

func TestQiniuUsageBucketSurvivesEditingAndPersistence(t *testing.T) {
	a := &app{state: newState()}
	a.beginEdit(-1, providerKind("qn"))
	a.edit.endpoint, a.edit.region = "https://s3.ap-southeast-1.qiniucs.com", "ap-southeast-1"
	a.edit.bucket, a.edit.qiniuBucket = "example-s3-alias", " example-original "
	a.edit.access, a.edit.secret, a.edit.domain = "mock-access", "mock-secret", "https://images.example.test"
	host, _, err := a.candidateHost()
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(saveProvider(host))
	if err != nil {
		t.Fatal(err)
	}
	var restored savedHost
	if err := json.Unmarshal(wire, &restored); err != nil {
		t.Fatal(err)
	}
	host = restored.provider()
	if host.bucket != "example-s3-alias" || host.qiniuBucket != "example-original" {
		t.Fatal("upload and metering bucket names did not round-trip separately")
	}
	a.providers = []provider{host}
	a.beginEdit(0, 0)
	if a.edit.qiniuBucket != "example-original" {
		t.Fatal("editing a saved host lost its metering bucket name")
	}
}

func TestQiniuUsageShowsMonthlyProgress(t *testing.T) {
	for _, lang := range languages {
		t.Run(lang.tag, func(t *testing.T) {
			host := provider{id: "fixture", backend: "qn", name: "Example host", bucket: "example-bucket"}
			size := int64(2621440)
			now := time.Now()
			cached := &usageView{
				host: host, expires: now.Add(time.Hour), qiniuBytes: &size,
				qiniuMonth: &qiniuMonth{start: qiniuMonthStart(now), used: 4, freeUsed: 4, estimated: true},
			}
			a := &app{state: newState(), usage: map[string]*usageView{host.id: cached}}
			a.page, a.locale, a.host = "hosts", lang.tag, host.id
			a.providers = []provider{host, {id: "other", backend: "s3"}}
			for _, layout := range []struct {
				width, height int
				theme         string
			}{{1120, 688, "light"}, {680, 510, "dark"}} {
				a.theme = layout.theme
				view := ui.NewTester(a.view, layout.width, layout.height)
				monthly := a.t("qiniuMonthlyEstimate", "4", "10")
				bar, hasBar := view.Find(a.t("qiniu") + " · " + monthly)
				if !hasBar || bar.H != 4 {
					t.Fatal("Qiniu monthly progress bar is missing")
				}
				rect, found := view.Find(monthly)
				if !found || bar.Y+bar.H > rect.Y || rect.Y+rect.H > float32(layout.height) ||
					layout.width == 1120 && rect.X+rect.W > sidebarWidth(false) {
					t.Fatalf("Qiniu monthly caption missing or clipped at width %d: %+v", layout.width, rect)
				}
			}
			cached.qiniuMonth = nil
			unavailable := ui.NewTester(a.view, 1120, 688)
			if !unavailable.HasText(a.t("qiniuMonthlyUnavailable")) {
				t.Fatal("missing monthly usage should display its status")
			}
			a.host = "other"
			if ui.NewTester(a.view, 1120, 688).HasText(a.t("qiniuMonthlyUnavailable")) {
				t.Error("Qiniu usage remained visible after switching hosts")
			}
		})
	}
}
