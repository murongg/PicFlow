package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestImageKitUploadReturnsDeliveryURL(t *testing.T) {
	const original = "https://cdn.example.test/media/server-name.png"
	for _, tc := range []struct {
		name, key, folder, body, wantLink string
		status                            int
		wantErr                           error
	}{
		{"folders", "gallery/2026/sample.png", "/gallery/2026", `{"url":"` + original + `","thumbnailUrl":"https://cdn.example.test/thumb"}`, original, 200, nil},
		{"root", "sample.png", "/", `{"url":"` + original + `"}`, original, 200, nil},
		{"missing URL", "sample.png", "/", `{"filePath":"/sample.png","thumbnailUrl":"https://cdn.example.test/thumb"}`, "", 200, errRemoteLink},
		{"private asset", "sample.png", "/", `{"isPrivateFile":true,"url":"` + original + `"}`, "", 200, errRemoteLink},
		{"draft", "sample.png", "/", `{"isPublished":false,"url":"` + original + `"}`, "", 200, errRemoteLink},
		{"invalid URL", "sample.png", "/", `{"url":"https://user:mock@cdn.example.test/sample.png"}`, "", 200, errRemoteLink},
		{"name collision", "sample.png", "/", "{}", "", 409, remoteStatus(409)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
				checkImageKitAuth(t, r)
				if r.Method != "POST" || r.URL.String() != "https://upload.imagekit.io/api/v1/files/upload" {
					t.Fatalf("unexpected upload %s %s", r.Method, r.URL)
				}
				checkImageHostFormFile(t, r, "file", "sample.png")
				if r.PostFormValue("fileName") != "sample.png" || r.PostFormValue("folder") != tc.folder || r.PostFormValue("useUniqueFileName") != "false" || r.PostFormValue("overwriteFile") != "false" {
					t.Errorf("incorrect ImageKit upload destination")
				}
				if got := r.PostFormValue("responseFields"); !strings.Contains(got, "isPrivateFile") || !strings.Contains(got, "isPublished") {
					t.Error("missing asset visibility in responseFields")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			link, err := uploadImage(t.Context(), client, provider{backend: "imagekit"}, credentials{secret: "mock-private-key"}, preparedImage{key: tc.key, mime: "image/png", data: []byte("mock image")})
			if link != tc.wantLink || !errors.Is(err, tc.wantErr) {
				t.Fatalf("upload = %q, %v", link, err)
			}
		})
	}
}

func checkImageKitAuth(t *testing.T, r *http.Request) {
	t.Helper()
	username, password, ok := r.BasicAuth()
	if !ok || username != "mock-private-key" || password != "" {
		t.Fatal("invalid ImageKit Basic authentication")
	}
}

func TestImageKitUsage(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		captions   []string
		wantErr    error
	}{
		{"storage and bandwidth", `{"mediaLibraryStorageBytes":512,"bandwidthBytes":2048,"originalCacheStorageBytes":99}`, 200, []string{"Storage used · 512 B", "Bandwidth · 2.0 KB"}, nil},
		{"empty library", `{"mediaLibraryStorageBytes":0}`, 200, []string{"Storage used · 0 B"}, nil},
		{"bandwidth only", `{"bandwidthBytes":0}`, 200, []string{"Bandwidth · 0 B"}, nil},
		{"missing metrics", "{}", 200, nil, errUsageUnavailable},
		{"invalid storage", `{"mediaLibraryStorageBytes":-1}`, 200, nil, errUsageUnavailable},
		{"malformed response", "not JSON", 200, nil, errUsageUnavailable},
		{"permission denied", "{}", 403, nil, remoteStatus(403)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Near UTC midnight, the local date may already be tomorrow.
				time.Sleep(23 * time.Hour)
				end := time.Now().UTC()
				client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
					checkImageKitAuth(t, r)
					q := r.URL.Query()
					if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "api.imagekit.io" || r.URL.Path != "/v1/accounts/usage" || q.Get("endDate") != end.Format(time.DateOnly) || q.Get("startDate") != end.AddDate(0, 0, -30).Format(time.DateOnly) {
						t.Fatalf("unexpected usage request %s %s", r.Method, r.URL)
					}
					return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
				})}
				got, err := fetchHostUsage(t.Context(), client, provider{backend: "imagekit"}, credentials{secret: "mock-private-key"})
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("usage error = %v; want %v", err, tc.wantErr)
				}
				if err == nil {
					if got.limit != 0 || got.bandwidth.Limit != 0 {
						t.Error("unexpected quota")
					}
					checkHostUsageCaptions(t, got, tc.captions...)
				}
			})
		})
	}
}

func TestImageKitConnectionUsesMediaPermission(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		code       int
		wantErr    error
	}{
		{"empty media library", "[]", 200, nil},
		{"unexpected HTML", "<html>sign in</html>", 200, errHostConfig},
		{"missing result", "null", 200, errHostConfig},
		{"denied", "{}", 401, remoteStatus(401)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
				checkImageKitAuth(t, r)
				if r.Method != "GET" || r.URL.String() != "https://api.imagekit.io/v1/files?limit=1" {
					t.Fatalf("unexpected probe %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			err := testConnection(t.Context(), client, provider{backend: "imagekit"}, credentials{secret: "mock-private-key"})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("probe error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestImageKitUsagePeriodAndKeyPermissionsFitWindow(t *testing.T) {
	host := provider{id: "mock-imagekit", name: "ImageKit", backend: "imagekit"}
	a := &app{state: newState()}
	a.host, a.providers, a.page = host.id, []provider{host}, "hosts"
	a.usage = map[string]*usageView{host.id: {host: host, expires: time.Now().Add(time.Hour), other: hostUsage{label: "usageStorage", used: 1024, bandwidth: usageAmount[int64]{Used: new(int64(200))}}}}
	for _, lang := range languages {
		a.locale = lang.tag
		for _, theme := range []string{"light", "dark"} {
			a.theme = theme
			for _, size := range [][2]int{{680, 510}, {1120, 688}} {
				checkVisible := func(tester *ui.Tester, text string) {
					t.Helper()
					rect, ok := tester.Find(text)
					if !ok || rect.X < 0 || rect.Y < 0 || rect.X+rect.W > float32(size[0]) || rect.Y+rect.H > float32(size[1]) {
						t.Fatalf("%s/%s %v: missing or clipped %q: %+v", lang.tag, theme, size, text, rect)
					}
				}
				tester := ui.NewTester(a.view, size[0], size[1])
				checkVisible(tester, a.t("imagekitUsagePeriod", host.name))
				checkVisible(tester, a.t("usageBandwidth")+" · 200 B")
				a.beginEdit(-1, providerKind("imagekit"))
				checkVisible(ui.NewTester(a.view, size[0], size[1]), a.t("imagekitPermissions"))
				a.closeEdit()
			}
		}
	}
}
