package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCloudinaryUploadReturnsDeliveryURL(t *testing.T) {
	const link = "https://res.cloudinary.com/mock-cloud/image/upload/v7/gallery/photo.png"
	host := provider{backend: "cloudinary", bucket: "mock-cloud"}
	cred := credentials{access: "mock-api-key", secret: "mock-api-secret"}
	for _, tc := range []struct {
		mime, key, kind, id, response string
		wantErr                       error
	}{
		{"image/png", "gallery/pic.v2.png", "image", "gallery/pic.v2", `{"secure_url":"` + link + `"}`, nil},
		{"audio/mpeg", "gallery/sound.mp3", "video", "gallery/sound", `{"secure_url":"` + link + `"}`, nil},
		{"text/plain", "gallery/notes.txt", "raw", "gallery/notes.txt", `{"secure_url":"` + link + `"}`, nil},
		{"image/png", "gallery/photo.png", "image", "gallery/photo", `{"url":"http://cdn.example.test/img"}`, errRemoteLink},
		{"image/png", "gallery/photo.png", "image", "gallery/photo", `{"secure_url":"http://cdn.example.test/img"}`, errRemoteLink},
	} {
		called := false
		client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
			called = true
			user, password, ok := r.BasicAuth()
			if r.Method != "POST" || r.URL.String() != "https://api.cloudinary.com/v1_1/mock-cloud/"+tc.kind+"/upload" || !ok || user != cred.access || password != cred.secret {
				t.Error("incorrect Cloudinary upload endpoint or authentication")
			}
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatal(err)
			}
			defer r.MultipartForm.RemoveAll()
			if id := r.FormValue("public_id"); id != tc.id {
				t.Errorf("public_id = %q", id)
			}
			file, header, err := r.FormFile("file")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			data, err := io.ReadAll(file)
			if err != nil || string(data) != "mock payload" || header.Header.Get("Content-Type") != tc.mime {
				t.Error("incorrect upload payload")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
		})}
		got, err := uploadImage(t.Context(), client, host, cred, preparedImage{key: tc.key, mime: tc.mime, data: []byte("mock payload")})
		if !called || !errors.Is(err, tc.wantErr) || (err == nil && got != link) || (err != nil && got != "") {
			t.Errorf("%s: link=%q err=%v", tc.key, got, err)
		}
	}
}

func TestCloudinaryUsageAndPing(t *testing.T) {
	host := provider{backend: "cloudinary", bucket: "mock-cloud", endpoint: "https://api-eu.cloudinary.com"}
	cred := credentials{access: "mock-api-key", secret: "mock-api-secret"}
	for _, tc := range []struct {
		name, route, body string
		code              int
		wantErr           error
		captions          []string
	}{
		{"ping", "ping", `{"status":"ok"}`, 200, nil, nil},
		{"unexpected ping response", "ping", "<html></html>", 200, errHostConfig, nil},
		{"all metrics", "usage", `{"storage":{"usage":512,"limit":1024},"credits":{"usage":2.75,"limit":25},"bandwidth":{"usage":200,"limit":500}}`, 200, nil, []string{"Storage used · 512 B / 1.0 KB", "Bandwidth · 200 B / 500 B", "Plan credits · 2.75 / 25"}},
		{"empty environment", "usage", `{"storage":{"usage":0}}`, 200, nil, []string{"Storage used · 0 B"}},
		{"missing usage", "usage", `{"storage":{"limit":12}}`, 200, errUsageUnavailable, nil},
		{"denied", "usage", "{}", 401, remoteStatus(401), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
				key, secret, ok := r.BasicAuth()
				if r.Method != "GET" || r.URL.String() != host.endpoint+"/v1_1/mock-cloud/"+tc.route || !ok || key != cred.access || secret != cred.secret {
					t.Error("incorrect Cloudinary read endpoint or authentication")
				}
				return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			var err error
			if tc.route == "ping" {
				err = testConnection(t.Context(), client, host, cred)
			} else {
				var usage hostUsage
				usage, err = fetchHostUsage(t.Context(), client, host, cred)
				if err == nil {
					checkHostUsageCaptions(t, usage, tc.captions...)
				}
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
