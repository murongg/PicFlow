package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestUploadcarePermanentDelivery(t *testing.T) {
	const id = "12345678-abcd-4000-8000-000000000012"
	host := provider{backend: "uploadcare", bucket: "mockproject", domain: "https://media.example.test"}
	for _, tc := range []struct {
		name, body string
		cred       credentials
		status     int
		err        error
	}{
		{"public key only", `{"file":"` + id + `"}`, credentials{}, 200, nil},
		{"usage token is private", `{"sample.png":"` + id + `"}`, credentials{access: "mock-stats"}, 200, nil},
		{"signed project", `{"file":"` + id + `"}`, credentials{access: "mock-stats", secret: "mock-signing-secret"}, 200, nil},
		{"missing file", `{"error":"unexpected"}`, credentials{}, 200, errRemoteLink},
		{"invalid UUID", `{"file":"https://other.example.test"}`, credentials{}, 200, errRemoteLink},
		{"denied", "{}", credentials{}, 403, remoteStatus(403)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.String() != "https://upload.uploadcare.com/base/" {
					t.Fatalf("wrong upload request %v", r.URL)
				}
				checkImageHostFormFile(t, r, "file", "sample.png")
				if r.PostFormValue("UPLOADCARE_PUB_KEY") != host.bucket || r.PostFormValue("UPLOADCARE_STORE") != "1" {
					t.Fatal("invalid project or temporary storage")
				}
				if len(r.MultipartForm.Value) != 2 {
					t.Fatal("unexpected upload fields")
				}
				auth := r.Header.Get("Authorization")
				if tc.cred.secret != "" {
					checkUploadcareUploadToken(t, auth, tc.cred.secret)
				} else if auth != "" {
					t.Fatal("unexpected upload credentials")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			link, err := uploadImage(t.Context(), client, host, tc.cred, preparedImage{mime: "image/png", data: []byte("mock image"), key: "gallery/sample.png"})
			if !errors.Is(err, tc.err) || err == nil && link != host.domain+"/"+id+"/" || err != nil && link != "" {
				t.Fatalf("got %q, %v", link, err)
			}
		})
	}
}

func checkUploadcareUploadToken(t *testing.T, auth, secret string) {
	t.Helper()
	jwt, ok := strings.CutPrefix(auth, "Bearer ")
	parts := strings.Split(jwt, ".")
	if !ok || len(parts) != 3 {
		t.Fatal("missing signed upload token")
	}
	enc := base64.RawURLEncoding
	header, _ := enc.DecodeString(parts[0])
	var alg struct{ Alg string }
	if json.Unmarshal(header, &alg) != nil || alg.Alg != "HS256" {
		t.Fatal("unexpected JWT algorithm")
	}
	key := sha256.Sum256([]byte(secret))
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if enc.EncodeToString(mac.Sum(nil)) != parts[2] {
		t.Fatal("invalid upload signature")
	}
	payload, _ := enc.DecodeString(parts[1])
	var claims struct {
		Iat, Exp int64
		UC       struct{ Restrictions struct{ Scope []string } }
	}
	now := time.Now().Unix()
	if json.Unmarshal(payload, &claims) != nil || claims.Iat > now || claims.Exp <= now || claims.Exp-claims.Iat > 600 || strings.Join(claims.UC.Restrictions.Scope, ",") != "/base/" {
		t.Fatalf("incorrect upload token claims: %s", payload)
	}
}

func TestUploadcareUsageIsOptional(t *testing.T) {
	client := &http.Client{Transport: usageTransport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected network request"); return nil, nil })}
	host := provider{backend: "uploadcare", bucket: "mockproject", domain: "cdn.example.test"}
	for _, cred := range []credentials{{}, {secret: "mock-signing-secret"}} {
		if err := validateHost(host, cred); err != nil {
			t.Fatalf("upload-only setup: %v", err)
		}
		if _, err := fetchHostUsage(t.Context(), client, host, cred); !errors.Is(err, errUsageUnavailable) {
			t.Fatalf("usage: %v", err)
		}
		if err := testConnection(t.Context(), client, host, cred); !errors.Is(err, errors.ErrUnsupported) {
			t.Fatalf("connection probe: %v", err)
		}
	}
	for _, bad := range []provider{{backend: "uploadcare", bucket: "../project", domain: host.domain}, {backend: "uploadcare", bucket: host.bucket}, {backend: "uploadcare", bucket: host.bucket, domain: "https://mock@cdn.example.test"}} {
		if err := validateHost(bad, credentials{}); !errors.Is(err, errHostConfig) {
			t.Error("accepted invalid project or CDN")
		}
	}
	if _, err := uploadImage(t.Context(), client, host, credentials{}, preparedImage{mime: "text/plain"}); !errors.Is(err, errImageFormat) {
		t.Fatalf("unexpected non-image result: %v", err)
	}
}

func TestUploadcareLatestDailyUsage(t *testing.T) {
	host := provider{backend: "uploadcare", bucket: "mockproject", domain: "cdn.example.test"}
	const units = `"units":{"traffic":"bytes","storage":"bytes","operations":"operations"}`
	for _, tc := range []struct {
		name, body string
		status     int
		err        error
	}{
		{"latest available report", `{` + units + `,"data":[{"date":"LATEST","storage":512,"traffic":2048,"operations":4},{"date":"FIRST","storage":9,"traffic":17,"operations":1}]}`, 200, nil},
		{"empty report", `{` + units + `,"data":[]}`, 200, errUsageUnavailable},
		{"missing storage", `{` + units + `,"data":[{"date":"LATEST","traffic":1}]}`, 200, errUsageUnavailable},
		{"unknown storage unit", `{"units":{"storage":"GiB"},"data":[{"date":"LATEST","storage":1}]}`, 200, errUsageUnavailable},
		{"denied", "{}", 403, remoteStatus(403)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				now := time.Now().UTC()
				start, end := now.AddDate(0, 0, -7).Format(time.DateOnly), now.AddDate(0, 0, -1).Format(time.DateOnly)
				client := &http.Client{Transport: usageTransport(func(r *http.Request) (*http.Response, error) {
					if r.Method != "GET" || r.URL.Host != "api.uploadcare.com" || r.URL.Scheme != "https" || r.URL.Path != "/projects/mockproject/usage/" || r.URL.Query().Get("from") != start || r.URL.Query().Get("to") != end || r.Header.Get("Authorization") != "Bearer mock-stats" {
						t.Fatalf("incorrect statistics request %v", r.URL)
					}
					body := strings.NewReplacer("FIRST", start, "LATEST", end).Replace(tc.body)
					return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}
				got, err := fetchHostUsage(t.Context(), client, host, credentials{access: "mock-stats", secret: "mock-signing-secret"})
				if !errors.Is(err, tc.err) {
					t.Fatalf("usage error: %v", err)
				}
				if err == nil {
					if got.day != end {
						t.Fatal("missing daily report date")
					}
					checkHostUsageCaptions(t, got, "Storage used · 512 B", "Bandwidth · 2.0 KB", "Operations · 4")
				}
			})
		})
	}
}

func TestUploadcareUsageFooterShowsReportedDayOrOffersSetup(t *testing.T) {
	host := provider{backend: "uploadcare", id: "mock-uploadcare", name: "Uploadcare"}
	a := &app{state: newState()}
	a.providers, a.host, a.page = []provider{host}, host.id, "hosts"
	if got := a.usageFor(host, time.Now(), false); got.loading || got.problem != "usageSetup" {
		t.Fatalf("upload-only host unexpectedly fetching usage: %+v", got)
	}
	if _, ok := ui.NewTester(a.view, 680, 510).Find(a.t("usageSetup")); !ok {
		t.Fatal("missing optional usage setup")
	}
	usage := hostUsage{day: "2025-01-02", label: "usageStorage", used: 512, operations: new(int64(4)), bandwidth: usageAmount[int64]{Used: new(int64(24))}}
	a.usage[host.id] = &usageView{host: host, other: usage, expires: time.Now().Add(time.Hour)}
	for _, lang := range languages {
		a.locale = lang.tag
		for _, theme := range []string{"light", "dark"} {
			a.theme = theme
			for _, size := range [][2]int{{680, 510}, {1120, 688}} {
				tester := ui.NewTester(a.view, size[0], size[1])
				for _, caption := range []string{"Uploadcare · 2025-01-02 UTC", a.t("usageOperations") + " · 4", a.t("usageBandwidth") + " · 24 B"} {
					rect, ok := tester.Find(caption)
					if !ok || rect.X < 0 || rect.Y < 0 || rect.X+rect.W > float32(size[0]) || rect.Y+rect.H > float32(size[1]) {
						t.Fatalf("%s/%s %v: clipped or missing %q", lang.tag, theme, size, caption)
					}
				}
			}
		}
	}
}
