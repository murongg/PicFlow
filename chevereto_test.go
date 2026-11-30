package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCheveretoUpload(t *testing.T) {
	const key = "mock-chevereto-key"
	const link = "https://cdn.example.test/original.png"
	const uploaded = `{"status_code":200,"image":{"url":"` + link + `","url_viewer":"https://gallery.example.test/image/mock","display_url":"https://cdn.example.test/preview.png","delete_url":"https://gallery.example.test/delete/mock"}}`
	for _, tc := range []struct {
		name, endpoint, route, response, wantLink string
		status                                    int
		wantErr                                   error
	}{
		{"site URL", "gallery.example.test", "/api/1/upload", uploaded, link, 200, nil},
		{"subdirectory", "https://gallery.example.test/photos/", "/photos/api/1/upload", uploaded, link, 200, nil},
		{"full endpoint", "https://gallery.example.test/photos/api/1/upload/", "/photos/api/1/upload/", uploaded, link, 200, nil},
		{"HTTP rejection", "gallery.example.test", "/api/1/upload", `{}`, "", 403, remoteStatus(403)},
		{"API rejection", "gallery.example.test", "/api/1/upload", `{"status_code":401,"error":{"message":"Invalid key"}}`, "", 200, remoteStatus(401)},
		{"missing original", "gallery.example.test", "/api/1/upload", `{"status_code":200,"image":{"url_viewer":"https://gallery.example.test/image/mock"}}`, "", 200, errRemoteLink},
		{"unsafe link", "gallery.example.test", "/api/1/upload", `{"status_code":200,"image":{"url":"javascript:alert(1)"}}`, "", 200, errRemoteLink},
		{"unexpected payload", "gallery.example.test", "/api/1/upload", `<html>Mock error</html>`, "", 200, errRemoteLink},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPost || r.URL.String() != "https://gallery.example.test"+tc.route {
					t.Fatal("wrong upload method or URL")
				}
				checkImageHostFormFile(t, r, "source", "sample.png")
				if r.PostFormValue("key") != key || r.PostFormValue("format") != "json" {
					t.Error("wrong API key or response format")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			})}
			host := provider{backend: "chevereto", endpoint: tc.endpoint}
			img := preparedImage{key: "gallery/sample.png", mime: "image/png", data: []byte("mock image")}
			got, err := uploadImage(t.Context(), client, host, credentials{secret: key}, img)
			if got != tc.wantLink || !errors.Is(err, tc.wantErr) {
				t.Fatalf("upload = %q, %v; want %q, %v", got, err, tc.wantLink, tc.wantErr)
			}
		})
	}
}

func TestCheveretoValidatesConfigurationWithoutUploading(t *testing.T) {
	client := &http.Client{Transport: usageTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected request")
		return nil, nil
	})}
	const endpoint = "https://gallery.example.test"
	const key = "mock-chevereto-key"
	for _, tc := range []struct{ endpoint, key string }{
		{"", key}, {endpoint, " "}, {"file:///gallery", key}, {endpoint + "?key=mock", key}, {endpoint + "?", key},
	} {
		host := provider{backend: "chevereto", endpoint: tc.endpoint}
		if _, err := uploadImage(t.Context(), client, host, credentials{secret: tc.key}, preparedImage{}); !errors.Is(err, errHostConfig) {
			t.Errorf("upload with invalid credentials or URL = %v", err)
		}
	}
	host := provider{backend: "chevereto", endpoint: endpoint}
	if err := testConnection(t.Context(), client, host, credentials{secret: key}); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("connection test = %v", err)
	}
}

func TestCheveretoHostEditor(t *testing.T) {
	kind := providerKind("chevereto")
	if providerTypes[kind].id != "chevereto" {
		t.Fatal("Chevereto is missing from the host catalog")
	}
	for _, layout := range []struct {
		theme, locale string
		width, height int
	}{
		{"light", "en", 1120, 688},
		{"dark", "de", 680, 510},
	} {
		t.Run(layout.theme, func(t *testing.T) {
			a := &app{state: newState()}
			a.theme, a.locale, a.page = layout.theme, layout.locale, "hosts"
			a.beginEdit(-1, kind)
			view := ui.NewTester(a.view, layout.width, layout.height)
			view.Advance(250 * time.Millisecond)
			for _, field := range []string{a.t("hostEndpoint"), "API key", a.t("save")} {
				bounds, ok := view.Find(field)
				if !ok || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > float32(layout.width) || bounds.Y+bounds.H > float32(layout.height) {
					t.Fatalf("field or action %q is missing or outside the editor: %v", field, bounds)
				}
				for i := 0; i < 48 && !view.Focused(field); i++ {
					view.Key(0, ui.KeyTab)
				}
				if !view.Focused(field) {
					t.Errorf("%q is unreachable by keyboard", field)
				}
			}
			if view.HasText(a.t("publicBase")) || view.HasText(a.t("testConnection")) {
				t.Fatal("unexpected public base field or connection test")
			}
			a.edit.endpoint, a.edit.secret = "https://gallery.example.test/photos", "mock-chevereto-key"
			host, cred, err := a.candidateHost()
			if err != nil || host.backend != "chevereto" || cred.secret != a.edit.secret || credentialWire(cred).credentials() != cred {
				t.Fatalf("invalid Chevereto configuration: %v", err)
			}
			saved := saveProvider(host)
			encoded, err := json.Marshal(saved)
			if err != nil || strings.Contains(string(encoded), cred.secret) || saved.provider() != host {
				t.Fatal("incorrect saved host or exposed credential")
			}
			a.closeEdit()
			a.providers, a.host = []provider{host}, host.id
			tray := ui.NewTester(a.trayView, 330, 464)
			if bounds, ok := tray.Find(a.t("switchHost")); !ok || bounds.X < 0 || bounds.X+bounds.W > 330 {
				t.Fatalf("destination selector is missing or outside the tray: %v", bounds)
			}
		})
	}
}
