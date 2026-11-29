package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCloudflareImagesUploadsPublicVariant(t *testing.T) {
	const base = "https://delivery.example.test/hash/mock/"
	const variants = `{"success":true,"result":{"variants":["` + base + `thumb","` + base + `public"]}}`
	for _, tc := range []struct {
		name, variant, body, want string
		status                    int
		err                       error
	}{
		{"default", "", variants, base + "public", 200, nil},
		{"account without public variant", "", `{"success":true,"result":{"variants":["https://delivery.example.test","http://delivery.example.test/bad","` + base + `original"]}}`, base + "original", 200, nil},
		{"configured variant", "thumb", variants, base + "thumb", 200, nil},
		{"missing variant", "other", variants, "", 200, errRemoteLink},
		{"private image", "", `{"success":true,"result":{"requireSignedURLs":true,"variants":["` + base + `public"]}}`, "", 200, errRemoteLink},
		{"invalid link", "", `{"success":true,"result":{"variants":["javascript:public","https://name:password@delivery.example.test/public"]}}`, "", 200, errRemoteLink},
		{"failed envelope", "", `{"success":false,"result":{"variants":["` + base + `public"]}}`, "", 200, errRemoteLink},
		{"denied", "", "{}", "", 403, remoteStatus(403)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := provider{backend: "cloudflareimages", bucket: testR2Account, region: tc.variant}
			client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.String() != cloudflareAPI+"/accounts/"+testR2Account+"/images/v1" || r.Header.Get("Authorization") != "Bearer mock-images" {
					t.Fatal("incorrect upload endpoint or authentication")
				}
				checkImageHostFormFile(t, r, "file", "sample.png")
				if r.PostFormValue("requireSignedURLs") != "false" {
					t.Error("upload must allow public delivery")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			link, err := uploadImage(t.Context(), client, host, credentials{secret: "mock-images"}, preparedImage{mime: "image/png", key: "gallery/sample.png", data: []byte("mock image")})
			if link != tc.want || !errors.Is(err, tc.err) {
				t.Fatalf("got %q, %v", link, err)
			}
		})
	}
}

func TestCloudflareImagesUsageCountsAndConnection(t *testing.T) {
	host := provider{backend: "cloudflareimages", bucket: testR2Account}
	cred := credentials{secret: "mock-read"}
	for _, tc := range []struct {
		name, body, caption string
		status              int
		err                 error
	}{
		{"quota", `{"success":true,"result":{"count":{"current":2,"allowed":8}}}`, "Images · 2 / 8", 200, nil},
		{"zero", `{"success":true,"result":{"count":{"current":0}}}`, "Images · 0", 200, nil},
		{"missing count", `{"success":true,"result":{"count":{"allowed":8}}}`, "", 200, errUsageUnavailable},
		{"failure", `{"success":false}`, "", 200, errUsageUnavailable},
		{"invalid", `{"success":true,"result":{"count":{"current":-1}}}`, "", 200, errUsageUnavailable},
		{"denied", "{}", "", 401, remoteStatus(401)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.URL.String() != cloudflareAPI+"/accounts/"+testR2Account+"/images/v1/stats" || r.Header.Get("Authorization") != "Bearer mock-read" {
					t.Fatal("incorrect statistics request")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			got, err := fetchHostUsage(t.Context(), client, host, cred)
			if !errors.Is(err, tc.err) {
				t.Fatalf("usage: %v", err)
			}
			if err == nil {
				checkHostUsageCaptions(t, got, tc.caption)
			}
			if err := testConnection(t.Context(), client, host, cred); !errors.Is(err, tc.err) {
				t.Fatalf("connection: %v", err)
			}
		})
	}
}

func TestCloudflareImagesRejectsInvalidConfigurationAndFiles(t *testing.T) {
	client := &http.Client{Transport: usageTransport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected network request"); return nil, nil })}
	for _, tc := range []struct {
		account, key, variant, mime string
		size                        int
		err                         error
	}{
		{"bad/id", "mock", "", "image/png", 1, errHostConfig}, {testR2Account, "", "", "image/png", 1, errHostConfig}, {testR2Account, "mock", "../bad", "image/png", 1, errHostConfig},
		{testR2Account, "mock", "", "text/plain", 1, errImageFormat}, {testR2Account, "mock", "", "image/png", 10<<20 + 1, errImageSize},
	} {
		_, err := uploadImage(t.Context(), client, provider{backend: "cloudflareimages", bucket: tc.account, region: tc.variant}, credentials{secret: tc.key}, preparedImage{mime: tc.mime, data: make([]byte, tc.size)})
		if !errors.Is(err, tc.err) {
			t.Errorf("got %v, want %v", err, tc.err)
		}
	}
}
