package main

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func obsTestHost() provider {
	return provider{backend: "obs", bucket: "demo-bucket", endpoint: "https://obs.example.test"}
}

func TestOBSUploadAndConnection(t *testing.T) {
	host := obsTestHost()
	cred := credentials{access: "mock-ak", secret: "mock-sk"}
	key := "gallery/样 张+&.png"
	payload := preparedImage{key: key, mime: "image/png", data: []byte("mock image data")}
	calls := 0
	client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		resource := "/demo-bucket/"
		if r.Host != "demo-bucket.obs.example.test" {
			t.Errorf("host = %s", r.Host)
		}
		switch r.Method {
		case "HEAD":
			if r.URL.RequestURI() != "/" {
				t.Errorf("connection check = %s", r.URL)
			}
		case "PUT":
			expected := "/gallery/%E6%A0%B7%20%E5%BC%A0%2B%26.png"
			if r.URL.RequestURI() != expected {
				t.Errorf("object path = %s", r.URL.RequestURI())
			}
			resource += strings.TrimPrefix(expected, "/")
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != string(payload.data) || r.Header.Get("Content-Type") != payload.mime {
				t.Errorf("invalid upload body")
			}
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
		checkOBSTestSignature(t, r, resource)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if err := testConnection(t.Context(), client, host, cred); err != nil {
		t.Error(err)
	}
	for _, base := range []string{"", "https://cdn.example.test/media"} {
		host.domain = base
		link, err := uploadImage(t.Context(), client, host, cred, payload)
		if base == "" {
			base = "https://demo-bucket.obs.example.test"
		}
		parsed, parseErr := url.Parse(link)
		prefix, _ := url.Parse(base)
		if err != nil || parseErr != nil || parsed.Scheme != prefix.Scheme || parsed.Host != prefix.Host || parsed.Path != prefix.Path+"/"+key || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil || strings.Contains(link, " ") {
			t.Errorf("link = %q, %v", link, err)
		}
	}
	if calls != 3 {
		t.Errorf("requests = %d", calls)
	}
}

func checkOBSTestSignature(t *testing.T, r *http.Request, resource string) {
	t.Helper()
	date := r.Header.Get("Date")
	if _, err := http.ParseTime(date); err != nil {
		t.Fatalf("invalid OBS date %q", date)
	}
	mac := hmac.New(sha1.New, []byte("mock-sk"))
	fmt.Fprintf(mac, "%s\n\n%s\n%s\n%s", r.Method, r.Header.Get("Content-Type"), date, resource)
	want := "OBS mock-ak:" + base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if r.Header.Get("Authorization") != want {
		t.Errorf("incorrect OBS signature for %s", resource)
	}
}

func TestOBSUsageHandlesOptionalQuota(t *testing.T) {
	for _, tc := range []struct {
		name, stat, quota   string
		statCode, quotaCode int
		used, limit         int64
		wantErr             error
	}{
		{"limited", "<Size>512</Size><ObjectNumber>3</ObjectNumber>", "<StorageQuota>2048</StorageQuota>", 200, 200, 512, 2048, nil},
		{"unlimited", "<Size>0</Size><ObjectNumber>0</ObjectNumber>", "<StorageQuota>0</StorageQuota>", 200, 200, 0, 0, nil},
		{"quota denied", "<Size>512</Size><ObjectNumber>3</ObjectNumber>", "", 200, 403, 512, 0, nil},
		{"no storage permission", "", "", 403, 200, 0, 0, remoteStatus(403)},
		{"empty usage element", "<Size/>", "", 200, 200, 0, 0, errUsageUnavailable},
		{"invalid optional quota", "<Size>512</Size><ObjectNumber>3</ObjectNumber>", "<StorageQuota>bad</StorageQuota>", 200, 200, 512, 0, nil},
		{"missing usage", "<ObjectNumber>0</ObjectNumber>", "", 200, 200, 0, 0, errUsageUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.Host != "demo-bucket.obs.example.test" {
					t.Errorf("incorrect OBS usage request %s %s", r.Method, r.URL)
				}
				checkOBSTestSignature(t, r, "/demo-bucket/?"+r.URL.RawQuery)
				var body string
				var status int
				switch r.URL.RawQuery {
				case "storageinfo":
					status, body = tc.statCode, "<GetBucketStorageInfoResult>"+tc.stat+"</GetBucketStorageInfoResult>"
				case "quota":
					status, body = tc.quotaCode, "<Quota>"+tc.quota+"</Quota>"
				default:
					t.Fatalf("unexpected query %q", r.URL.RawQuery)
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			usage, err := fetchHostUsage(t.Context(), client, obsTestHost(), credentials{access: "mock-ak", secret: "mock-sk"})
			if err == nil && tc.used == 512 {
				checkHostUsageCaptions(t, usage, "Objects · 3")
			}
			if !errors.Is(err, tc.wantErr) || (err == nil && (usage.used != tc.used || usage.limit != tc.limit || usage.label != "usageStorage")) {
				t.Fatalf("usage = %+v, err = %v", usage, err)
			}
		})
	}
}
