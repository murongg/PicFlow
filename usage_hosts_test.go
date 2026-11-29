package main

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pkg/sftp"
)

func TestUsageUsesProviderReadEndpoints(t *testing.T) {
	for _, tc := range []struct {
		backend, method, uri, payload, auth string
		want                                hostUsage
	}{
		{"gh", "GET", "/repos/example/images", `{"size":20}`, "Bearer mock-token", hostUsage{label: "usageRepository", used: 20 << 10}},
		{"see", "GET", "/api/v1/usage", `{"code":200,"data":{"storage_usage_mb":"1.25","storage_usage_limit_mb":"10"}}`, "Bearer mock-token", hostUsage{label: "usageStorage", used: 1310720, limit: 10 << 20}},
		{"imgur", "GET", "/3/credits", `{"success":true,"data":{"ClientLimit":100,"ClientRemaining":64}}`, "Client-ID mock-client", hostUsage{label: "usageCredits", used: 36, limit: 100}},
		{"lsky", "GET", "/api/v1/profile", `{"status":true,"data":{"used_capacity":2.5,"capacity":1024}}`, "Bearer mock-token", hostUsage{label: "usageStorage", used: 2560, limit: 1 << 20}},
		{"up", "GET", "/images/?usage", "2048", "", hostUsage{label: "usageStorage", used: 2048}},
		{"dav", "PROPFIND", "/dav", `<d:multistatus xmlns:d="DAV:"><d:response><d:propstat><d:prop><d:quota-used-bytes>2048</d:quota-used-bytes></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat><d:propstat><d:prop><d:quota-available-bytes>8192</d:quota-available-bytes></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`, "", hostUsage{label: "usageStorage", used: 2048, limit: 10240}},
	} {
		t.Run(tc.backend, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != tc.method || req.URL.RequestURI() != tc.uri {
					t.Errorf("unexpected usage request: %s %s", req.Method, req.URL)
				}
				if tc.auth != "" && req.Header.Get("Authorization") != tc.auth {
					t.Error("incorrect authentication")
				}
				if tc.backend == "up" {
					digest := md5.Sum([]byte("mock-token"))
					mac := hmac.New(sha1.New, []byte(hex.EncodeToString(digest[:])))
					fmt.Fprintf(mac, "GET&/images/?usage&%s", req.Header.Get("Date"))
					want := "UPYUN mock-operator:" + base64.StdEncoding.EncodeToString(mac.Sum(nil))
					if req.Header.Get("Date") == "" || req.Header.Get("Authorization") != want {
						http.Error(w, "incorrect signature", http.StatusUnauthorized)
						return
					}
				}
				if tc.backend == "dav" && req.Header.Get("Depth") != "0" {
					t.Error("quota should be requested for the root resource only")
				}
				fmt.Fprint(w, tc.payload)
			}))
			defer srv.Close()
			host := provider{backend: tc.backend, endpoint: srv.URL}
			cred := credentials{secret: "mock-token"}
			switch tc.backend {
			case "gh":
				host.bucket = "example/images"
			case "up":
				host.bucket, cred.access = "images", "mock-operator"
			case "imgur":
				cred = credentials{access: "mock-client"}
			case "dav":
				host.endpoint += "/dav"
			}
			got, err := fetchHostUsage(context.Background(), srv.Client(), host, cred)
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v, want %+v", got, err, tc.want)
			}
		})
	}
}

func TestMinIOUsageMatchesQuotaScope(t *testing.T) {
	for _, tc := range []struct {
		name, summary string
		status        int
		want          hostUsage
		listings      int32
	}{
		{"versioned", `{"Buckets":[{"name":"other","size":95},{"name":"images","size":800,"details":{"quota":{"size":900,"quotatype":"hard"}}}]}`, 200, hostUsage{label: "usageStorage", used: 800, limit: 900}, 0},
		{"legacy quota", `{"Buckets":[{"name":"images","size":800,"details":{"quota":{"quota":900,"quotatype":"hard"}}}]}`, 200, hostUsage{label: "usageStorage", used: 800, limit: 900}, 0},
		{"empty bucket", `{"Buckets":[{"name":"images","size":0}]}`, 200, hostUsage{label: "usageStorage"}, 0},
		{"missing size", `{"Buckets":[{"name":"images","details":{"quota":{"size":900}}}]}`, 200, hostUsage{label: "usageObjects", used: 300}, 1},
		{"missing bucket", `{"Buckets":[{"name":"other","size":800}]}`, 200, hostUsage{label: "usageObjects", used: 300}, 1},
		{"access denied", "", 403, hostUsage{label: "usageObjects", used: 300}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var listings atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				switch req.URL.Path {
				case "/minio/admin/v3/accountinfo":
					if !strings.HasPrefix(req.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
						t.Error("unsigned account summary request")
					}
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.summary)
				case "/images":
					listings.Add(1)
					fmt.Fprint(w, `<ListBucketResult><Contents><Size>300</Size></Contents></ListBucketResult>`)
				default:
					t.Errorf("unexpected request: %s", req.URL)
					http.NotFound(w, req)
				}
			}))
			defer srv.Close()
			host := provider{backend: "minio", endpoint: srv.URL, bucket: "images"}
			got, err := fetchHostUsage(t.Context(), srv.Client(), host, credentials{access: "mock-access", secret: "mock-secret"})
			if err != nil || got != tc.want || listings.Load() != tc.listings {
				t.Fatalf("usage = %+v, err = %v, object listings = %d", got, err, listings.Load())
			}
		})
	}
}

func TestS3UsageListsEncodedKeysAndPreservesContinuationTokens(t *testing.T) {
	const token = "next%2F+/="
	var pages atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		q := req.URL.Query()
		if q.Get("list-type") != "2" || q.Has("delimiter") {
			t.Error("expected an ungrouped ListObjectsV2 request")
		}
		key := "image\x01.png"
		if q.Get("encoding-type") == "url" {
			key = "image%01.png"
		}
		switch pages.Add(1) {
		case 1:
			fmt.Fprintf(w, `<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>%s</NextContinuationToken><Contents><Key>%s</Key><Size>100</Size></Contents></ListBucketResult>`, token, key)
		case 2:
			if q.Get("continuation-token") != token {
				t.Errorf("token changed: %q", q.Get("continuation-token"))
			}
			fmt.Fprintf(w, `<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>%s</Key><Size>200</Size></Contents></ListBucketResult>`, key)
		default:
			http.Error(w, "unexpected extra page", 400)
		}
	}))
	defer srv.Close()
	host := provider{backend: "s3", endpoint: srv.URL, bucket: "images"}
	got, err := fetchHostUsage(t.Context(), srv.Client(), host, credentials{access: "mock-access", secret: "mock-secret"})
	if err != nil || got != (hostUsage{label: "usageObjects", used: 300}) || pages.Load() != 2 {
		t.Fatalf("usage = %+v, err = %v, pages = %d", got, err, pages.Load())
	}
}

func TestAListUsageCountsNestedAndPaginatedFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var query struct {
			Path string
			Page int
		}
		if req.Method != "POST" || req.URL.Path != "/api/fs/list" ||
			req.Header.Get("Authorization") != "mock-token" || json.NewDecoder(req.Body).Decode(&query) != nil {
			http.Error(w, "bad list request", http.StatusBadRequest)
			return
		}
		switch {
		case query.Path == "/images" && query.Page == 1:
			fmt.Fprint(w, `{"code":200,"data":{"total":2,"content":[{"name":"gallery","is_dir":true}]}}`)
		case query.Path == "/images" && query.Page == 2:
			fmt.Fprint(w, `{"code":200,"data":{"total":2,"content":[{"name":"sample","size":100}]}}`)
		case query.Path == "/images/gallery" && query.Page == 1:
			fmt.Fprint(w, `{"code":200,"data":{"has_more":false,"content":[{"name":"poster","size":200}]}}`)
		default:
			http.NotFound(w, req)
		}
	}))
	defer srv.Close()
	host := provider{backend: "alist", endpoint: srv.URL, bucket: "/images"}
	got, err := fetchHostUsage(context.Background(), srv.Client(), host, credentials{secret: "mock-token"})
	if err != nil || got != (hostUsage{label: "usageFolder", used: 300}) {
		t.Fatalf("AList usage: %+v, %v", got, err)
	}
}

func TestS3UsageRejectsAnIncompleteListing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		fmt.Fprint(w, `<ListBucketResult><IsTruncated>true</IsTruncated><Contents><Size>100</Size></Contents></ListBucketResult>`)
	}))
	defer srv.Close()
	host := provider{backend: "s3", endpoint: srv.URL, bucket: "images"}
	result, err := fetchHostUsage(context.Background(), srv.Client(), host, credentials{})
	if err == nil || result != (hostUsage{}) {
		t.Fatalf("incomplete data published as %+v, %v", result, err)
	}
}

type usageTransport func(*http.Request) (*http.Response, error)

func (f usageTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestCOSUsageUsesNativeSigningAndMarkers(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: usageTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		auth := req.Header.Get("Authorization")
		if req.Host != "images-100.cos.example.test" || req.URL.Query().Has("list-type") ||
			!strings.HasPrefix(auth, "q-sign-algorithm=sha1&q-ak=mock-access&") {
			return nil, fmt.Errorf("not a native COS list request")
		}
		body := `<ListBucketResult><IsTruncated>true</IsTruncated><Contents><Key>part one</Key><Size>12</Size></Contents></ListBucketResult>`
		if calls == 2 {
			if req.URL.Query().Get("marker") != "part one" || !strings.Contains(req.URL.RawQuery, "part%20one") {
				return nil, fmt.Errorf("incorrect COS pagination")
			}
			body = `<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Size>20</Size></Contents></ListBucketResult>`
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	host := provider{backend: "cos", endpoint: "https://cos.example.test", bucket: "images-100"}
	cred := credentials{access: "mock-access", secret: "mock-secret"}
	result, err := fetchHostUsage(context.Background(), client, host, cred)
	if err != nil || result != (hostUsage{label: "usageObjects", used: 32}) || calls != 2 {
		t.Fatalf("COS usage: %+v, %v after %d calls", result, err, calls)
	}
}

func TestUsageCountsFolderFilesAndMapsSFTPQuota(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := fetchHostUsage(context.Background(), nil, provider{backend: "local", endpoint: dir}, credentials{})
	if err != nil || got != (hostUsage{label: "usageFolder", used: 3}) {
		t.Fatalf("local usage: %+v, %v", got, err)
	}
	got, err = sftpQuota(&sftp.StatVFS{Frsize: 1024, Blocks: 10, Bfree: 5, Bavail: 3})
	if err != nil || got != (hostUsage{label: "usageFilesystem", used: 5120, limit: 8192}) {
		t.Fatalf("SFTP usage: %+v, %v", got, err)
	}
}

func TestSFTPUsageAlsoWorksForFileListings(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sample"), []byte("sample"), 0o600); err != nil {
		t.Fatal(err)
	}
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	server, err := sftp.NewServer(left)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	go func() { _ = server.Serve() }()
	client, err := sftp.NewClientPipe(right, right)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := sftpFolderUsage(ctx, client, filepath.ToSlash(dir))
	if err != nil || got != (hostUsage{label: "usageFolder", used: 6}) {
		t.Fatalf("SFTP folder usage: %+v, %v", got, err)
	}
	t.Run("linked root", func(t *testing.T) {
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(dir, alias); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("cannot create symlink: %v", err)
			}
			t.Fatal(err)
		}
		if err := os.Symlink(dir, filepath.Join(dir, "nested-link")); err != nil {
			t.Fatal(err)
		}
		got, err := sftpFolderUsage(ctx, client, filepath.ToSlash(alias))
		if err != nil || got != (hostUsage{label: "usageFolder", used: 6}) {
			t.Fatalf("linked folder usage = %+v, %v", got, err)
		}
	})
}

type usageStatVFSCmd struct {
	sftp.FileCmder
	err error
}

func (cmd usageStatVFSCmd) StatVFS(*sftp.Request) (*sftp.StatVFS, error) {
	return nil, cmd.err
}

func TestSFTPUsageFallsBackOnlyForUnsupportedStatVFS(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status error
	}{
		{"unsupported", sftp.ErrSSHFxOpUnsupported},
		{"permission denied", sftp.ErrSSHFxPermissionDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			left, right := net.Pipe()
			defer left.Close()
			defer right.Close()
			handlers := sftp.InMemHandler()
			handlers.FileCmd = usageStatVFSCmd{handlers.FileCmd, tc.status}
			server := sftp.NewRequestServer(left, handlers)
			defer server.Close()
			go func() { _ = server.Serve() }()
			client, err := sftp.NewClientPipe(right, right)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			file, err := client.Create("/sample")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = file.Write([]byte("sample")); err != nil {
				t.Fatal(err)
			}
			if err = file.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := sftpClientUsage(t.Context(), client, "/")
			if tc.status == sftp.ErrSSHFxPermissionDenied {
				if !errors.Is(err, os.ErrPermission) {
					t.Fatalf("expected permission error, got %v", err)
				}
			} else if err != nil || got != (hostUsage{label: "usageFolder", used: 6}) {
				t.Fatalf("SFTP fallback = %+v, %v", got, err)
			}
		})
	}
}

func TestSFTPScanConnectionTimesOutOnlyWhenIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		left, right := net.Pipe()
		defer left.Close()
		defer right.Close()
		ctx, cancel := usageScanContext("sftp")
		defer cancel()
		conn := sftpConnection(ctx, left)
		go func() {
			for range 2 {
				select {
				case <-time.After(40 * time.Second):
				case <-ctx.Done():
					return
				}
				if _, err := right.Write([]byte{1}); err != nil {
					return
				}
			}
		}()
		var packet [1]byte
		for range 2 {
			if _, err := io.ReadFull(conn, packet[:]); err != nil {
				t.Fatalf("active scan interrupted: %v", err)
			}
		}
		if _, err := conn.Read(packet[:]); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("stalled scan: %v", err)
		}
	})
}

func TestUsageScanCompletesSlowPages(t *testing.T) {
	for _, backend := range []string{"s3", "alist"} {
		t.Run(backend, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := usageScanContext(backend)
				defer cancel()
				pages := 0
				client := &http.Client{Transport: usageTransport(func(req *http.Request) (*http.Response, error) {
					select {
					case <-time.After(7 * time.Second):
					case <-req.Context().Done():
						return nil, req.Context().Err()
					}
					pages++
					var body string
					if backend == "s3" {
						body = fmt.Sprintf(`<ListBucketResult><IsTruncated>%t</IsTruncated><NextContinuationToken>next</NextContinuationToken><Contents><Size>3</Size></Contents></ListBucketResult>`, pages == 1)
					} else {
						body = fmt.Sprintf(`{"code":200,"data":{"total":2,"content":[{"name":"sample%d","size":3}]}}`, pages)
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}
				host := provider{backend: backend, endpoint: "https://storage.example.test", bucket: "images"}
				got, err := fetchHostUsage(ctx, client, host, credentials{access: "mock-access", secret: "mock-secret"})
				if err != nil || got.used != 6 || pages != 2 {
					t.Fatalf("slow scan = %+v, %v after %d pages", got, err, pages)
				}
			})
		})
	}
}

func TestUsageFooterShowsRealQuotaAndStorageUnits(t *testing.T) {
	for _, lang := range languages {
		host := provider{id: "fixture", backend: "see", name: "Example host"}
		a := &app{state: newState(), usage: map[string]*usageView{
			host.id: {host: host, expires: time.Now().Add(time.Hour), other: hostUsage{label: "usageStorage", used: 2 << 20, limit: 8 << 20}},
		}}
		a.host, a.locale, a.providers = host.id, lang.tag, []provider{host}
		for _, width := range []int{680, 1120} {
			a.page = "hosts"
			tester := ui.NewTester(a.view, width, 510)
			if bar, ok := tester.Find(a.t("usageStorage") + " · 2.0 MB / 8.0 MB"); !ok || bar.H != 4 || bar.Y+bar.H > 510 {
				t.Fatalf("%s at %d: missing or clipped storage quota: %+v", lang.tag, width, bar)
			}
		}
	}
}

func checkHostUsageCaptions(t *testing.T, usage hostUsage, captions ...string) {
	t.Helper()
	a := &app{state: newState()}
	a.locale = "en"
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Children(func() { a.hostUsageDetails(c, a.setPalette(c), usage, false) })
	}, 330, 200)
	for _, caption := range captions {
		if _, ok := tester.Find(caption); !ok {
			t.Errorf("missing usage caption %q", caption)
		}
	}
}

func TestCloudinaryUsageFooterFitsMainWindow(t *testing.T) {
	host := provider{id: "mock-host", name: "Cloudinary", backend: "cloudinary"}
	a := &app{state: newState()}
	a.host, a.providers, a.page = host.id, []provider{host}, "hosts"
	usage := hostUsage{label: "usageStorage", used: 512,
		bandwidth: usageAmount[int64]{Used: new(int64(200))},
		credits:   usageAmount[float64]{Used: new(2.75), Limit: 25}}
	a.usage = map[string]*usageView{host.id: {host: host, other: usage, expires: time.Now().Add(time.Hour)}}
	for _, lang := range languages {
		a.locale = lang.tag
		for _, theme := range []string{"light", "dark"} {
			a.theme = theme
			for _, size := range [][2]int{{680, 510}, {1120, 688}} {
				tester := ui.NewTester(a.view, size[0], size[1])
				caption := a.t("usagePlanCredits") + " · " + a.usageNumber(2.75) + " / " + a.usageNumber(25)
				bounds, ok := tester.Find(caption)
				if !ok || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > float32(size[0]) || bounds.Y+bounds.H > float32(size[1]) {
					t.Fatalf("%s/%s at %v: credits clipped: %+v", lang.tag, theme, size, bounds)
				}
			}
		}
	}
}
