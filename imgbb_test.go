package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestImgBBUploadReturnsOriginalImage(t *testing.T) {
	const link = "https://images.example.test/mock-original.png"
	const key = "mock-imgbb-key"
	for _, tc := range []struct {
		name, response, wantLink string
		status                   int
		wantErr                  error
	}{
		{"original link", `{"success":true,"data":{"url":"` + link + `","url_viewer":"https://view.example.test/mock","display_url":"https://images.example.test/preview.png","delete_url":"https://manage.example.test/mock"}}`, link, 200, nil},
		{"missing original", `{"success":true,"data":{"display_url":"https://images.example.test/preview.png"}}`, "", 200, errRemoteLink},
		{"failure payload", `{"success":false,"data":{"url":"` + link + `"}}`, "", 200, errRemoteLink},
		{"unsafe link", `{"success":true,"data":{"url":"javascript:alert(1)"}}`, "", 200, errRemoteLink},
		{"server rejected key", "{}", "", 403, remoteStatus(403)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.String() != "https://api.imgbb.com/1/upload" {
					t.Fatal("wrong ImgBB method or endpoint, or credentials in URL")
				}
				checkImageHostFormFile(t, r, "image", "sample.png")
				if r.PostFormValue("key") != key || r.PostFormValue("expiration") != "" {
					t.Error("missing API key or unexpected expiration")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			})}
			link, err := uploadImage(t.Context(), client, provider{backend: "imgbb"}, credentials{secret: key}, preparedImage{key: "gallery/sample.png", mime: "image/png", data: []byte("mock image")})
			if link != tc.wantLink || !errors.Is(err, tc.wantErr) {
				t.Fatalf("upload = %q, %v", link, err)
			}
		})
	}
}

func TestImgBBRejectsUnsupportedUploadsBeforeSending(t *testing.T) {
	client := &http.Client{Transport: usageTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected network request")
		return nil, nil
	})}
	for _, tc := range []struct {
		img preparedImage
		err error
	}{
		{preparedImage{key: "sample.txt", mime: "text/plain", data: []byte("mock text")}, errImageFormat},
		{preparedImage{key: "sample.jpg", mime: "image/jpeg", data: make([]byte, (32<<20)+1)}, errImageSize},
	} {
		link, err := uploadImage(t.Context(), client, provider{backend: "imgbb"}, credentials{secret: "mock-imgbb-key"}, tc.img)
		if link != "" || !errors.Is(err, tc.err) {
			t.Fatalf("invalid upload = %q, %v; want %v", link, err, tc.err)
		}
	}
}
