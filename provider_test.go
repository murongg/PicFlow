package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestUploadS3SignsRealBytesAndBuildsThePublicLink(t *testing.T) {
	var put bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/demo-bucket/img/example.png" || r.Method != http.MethodPut {
			t.Errorf("request %s %s", r.Method, r.URL.EscapedPath())
		}
		if !strings.Contains(r.Header.Get("Authorization"), "Credential=mock-key/") ||
			!strings.Contains(r.Header.Get("Authorization"), "/auto/s3/aws4_request") {
			t.Error("request missing SigV4 authorization")
		}
		if r.Header.Get("Content-Type") != "image/png" {
			t.Error("request missing image content type")
		}
		got, _ := io.ReadAll(r.Body)
		if string(got) != "image-fixture" {
			t.Errorf("unexpected payload %q", got)
		}
		put = true
		w.WriteHeader(200)
	}))
	defer server.Close()
	target := provider{id: "local-r2", backend: "r2", endpoint: server.URL, bucket: "demo-bucket", domain: "images.example.test"}
	link, err := uploadImage(context.Background(), server.Client(), target, credentials{access: "mock-key", secret: "mock-secret"},
		preparedImage{key: "img/example.png", mime: "image/png", data: []byte("image-fixture")})
	if err != nil || !put || link != "https://images.example.test/img/example.png" {
		t.Fatalf("got %q and %v, PUT = %v", link, err, put)
	}
}

func TestUploadGitHubSendsFileContentsAndReadsReturnedLink(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/repos/fake-user/demo/contents/deep/example.png" ||
			r.Header.Get("Authorization") != "Bearer mock-token" {
			t.Error("unexpected GitHub request")
		}
		var body struct{ Branch, Content string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Branch != "release" || body.Content != "Zml4dHVyZQ==" {
			t.Errorf("unexpected request body %+v", body)
		}
		w.WriteHeader(201)
		_, _ = io.WriteString(w, `{"content":{"download_url":"https://cdn.example.test/deep/example.png"}}`)
	}))
	defer server.Close()
	target := provider{id: "git", backend: "gh", endpoint: server.URL, bucket: "fake-user/demo", region: "release"}
	link, err := uploadImage(context.Background(), server.Client(), target, credentials{secret: "mock-token"},
		preparedImage{key: "deep/example.png", mime: "image/png", data: []byte("fixture")})
	if err != nil || link != "https://cdn.example.test/deep/example.png" {
		t.Fatalf("got %q and %v", link, err)
	}
}

func TestUploadLifecycleUsesServerResultAndCleansFailedFiles(t *testing.T) {
	store := localStore{dir: t.TempDir()}
	var requestBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestBody, _ = io.ReadAll(r.Body)
		if strings.Contains(r.URL.Path, "reject") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	image := fixturePNG(t, 32, 24)
	target := provider{id: "local", backend: "http", endpoint: server.URL, domain: "https://objects.example.test"}
	job := uploadTask{id: "saved", source: uploadSource{name: "sample.png", data: image},
		format: "Markdown", target: target, rules: imageRules{format: "original", pattern: "folder/{name}"}}
	pic, err := executeUpload(context.Background(), server.Client(), store, job, credentials{})
	if err != nil || pic.url != "https://objects.example.test/folder/sample.png" || pic.width != 32 || pic.bitmap == nil ||
		!bytes.Equal(image, requestBody) {
		t.Fatalf("successful upload %+v err=%v", pic, err)
	}
	if src, err := os.ReadFile(pic.asset); err != nil || !bytes.Equal(src, image) {
		t.Fatalf("source missing for re-upload: %v", err)
	}
	job.id, job.source.name = "failed", "reject.png"
	if _, err := executeUpload(context.Background(), server.Client(), store, job, credentials{}); !errors.Is(err, remoteStatus(http.StatusForbidden)) {
		t.Fatalf("upload failure error = %v", err)
	}
	if _, err := os.Stat(store.mediaPath(job.id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stray source after failed upload: %v", err)
	}
}

func TestGitHubDoesNotAcceptTokenizedDownloadURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		_, _ = io.WriteString(w, `{"content":{"download_url":"https://cdn.example.test/example.png?token=mock-private-token"}}`)
	}))
	defer server.Close()
	target := provider{id: "git", backend: "gh", endpoint: server.URL, bucket: "fake-user/demo"}
	link, err := uploadImage(context.Background(), server.Client(), target, credentials{secret: "mock-token"},
		preparedImage{key: "example.png", mime: "image/png", data: []byte("fixture")})
	if !errors.Is(err, errRemoteLink) || link != "" {
		t.Fatalf("temporary authenticated URL must not be copied or saved, got error: %v", err)
	}
}

func TestWebDAVCreatesParentCollections(t *testing.T) {
	got := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Method + " " + r.URL.EscapedPath()
		user, password, ok := r.BasicAuth()
		if !ok || user != "test-user" || password != "test-password" {
			t.Error("missing WebDAV credentials")
		}
		if r.Method == "MKCOL" && r.URL.Path == "/dav/folder" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	host := provider{id: "local", backend: "dav", endpoint: server.URL + "/dav", domain: "https://images.example.test"}
	link, err := uploadImage(context.Background(), server.Client(), host, credentials{access: "test-user", secret: "test-password"},
		preparedImage{key: "folder/sub/a.png", mime: "image/png", data: []byte("fixture")})
	if err != nil || link != "https://images.example.test/folder/sub/a.png" {
		t.Fatalf("got %q: %v", link, err)
	}
	for _, want := range []string{"MKCOL /dav/folder", "MKCOL /dav/folder/sub", "PUT /dav/folder/sub/a.png"} {
		select {
		case request := <-got:
			if request != want {
				t.Fatalf("got %q, want %q", request, want)
			}
		default:
			t.Fatalf("did not send %q", want)
		}
	}
}

func TestCheckLinksFallsBackFromHeadAndPreservesUnknown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		case "/offline":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusMethodNotAllowed)
			} else if r.Header.Get("Range") == "bytes=0-0" {
				w.WriteHeader(http.StatusPartialContent)
			}
		}
	}))
	defer server.Close()
	for resource, status := range map[string]linkState{"/image": linkAlive, "/missing": linkDead, "/offline": linkUnknown} {
		if got := probeLink(context.Background(), server.Client(), server.URL+resource); got != status {
			t.Errorf("probe %s = %v, want %v", resource, got, status)
		}
	}
}

func TestConfiguredHTTPUploader(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/files" || r.Header.Get("X-Example") != "mock" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		if err := r.ParseMultipartForm(1024); err != nil {
			t.Errorf("invalid multipart data: %v", err)
			return
		}
		file, _, err := r.FormFile("payload")
		if err != nil || r.FormValue("folder") != "example" {
			t.Errorf("form not configured: %v", err)
			return
		}
		defer file.Close()
		data, _ := io.ReadAll(file)
		if string(data) != "sample" {
			t.Errorf("payload = %q", data)
		}
		io.WriteString(w, `{"data":{"link":"https://images.example.test/sample.txt"}}`)
	}))
	defer server.Close()
	p := provider{backend: "http", endpoint: server.URL + "/files", custom: &customUpload{Method: "POST", FileField: "payload", ResultPath: "data.link"}}
	cred := credentials{headers: `{"X-Example":"mock"}`, fields: `{"folder":"example"}`}
	url, err := uploadImage(context.Background(), server.Client(), p, cred, preparedImage{key: "sample.txt", data: []byte("sample"), mime: "text/plain"})
	if err != nil || url != "https://images.example.test/sample.txt" {
		t.Fatalf("upload = %q, %v", url, err)
	}
}

func TestOBSAndCloudinaryHostConfiguration(t *testing.T) {
	for _, tc := range []struct {
		backend, endpoint, bucket string
		fields                    []string
	}{
		{"obs", "https://obs.example.test", "demo-bucket", []string{"Bucket", "Access Key ID", "Secret Access Key", "Public base URL"}},
		{"cloudinary", "", "mock-cloud", []string{"Cloud name", "API key", "API secret"}},
	} {
		t.Run(tc.backend, func(t *testing.T) {
			a := &app{state: newState()}
			a.locale = "en"
			kind := providerKind(tc.backend)
			if providerTypes[kind].id != tc.backend || !supportsUsage(tc.backend) {
				t.Fatal("host missing from add-host or usage menu")
			}
			a.beginEdit(-1, kind)
			tester := ui.NewTester(func(c *ui.Context) { a.hostFields(c, a.setPalette(c), &a.edit) }, 380, 600)
			for _, field := range tc.fields {
				if _, ok := tester.Find(field); !ok {
					t.Errorf("missing field %q", field)
				}
			}
			a.edit.bucket, a.edit.endpoint = tc.bucket, tc.endpoint
			a.edit.access, a.edit.secret = "mock-access", "mock-secret"
			host, cred, err := a.candidateHost()
			if err != nil || host.backend != tc.backend || cred.access != a.edit.access || cred.secret != a.edit.secret {
				t.Fatalf("candidate = %+v, %v", host, err)
			}
			if got := saveProvider(host).provider(); got != host {
				t.Errorf("configuration lost after reload: %+v", got)
			}
			raw, err := json.Marshal(saveProvider(host))
			if err != nil || strings.Contains(string(raw), cred.secret) || strings.Contains(string(raw), cred.access) {
				t.Error("credentials leaked into host record")
			}
			for _, bad := range []string{"../other", "bad/name", ""} {
				host.bucket = bad
				if err := validateHost(host, cred); !errors.Is(err, errHostConfig) {
					t.Errorf("accepted invalid bucket/cloud name %q", bad)
				}
			}
			host.bucket = tc.bucket
			if err := validateHost(host, credentials{access: "mock-access"}); !errors.Is(err, errHostConfig) {
				t.Error("accepted missing secret")
			}
			host.endpoint = "http://api.example.test"
			if err := validateHost(host, cred); !errors.Is(err, errHostConfig) {
				t.Error("accepted cleartext endpoint")
			}
		})
	}
}

func TestOBSAndCloudinaryRejectedUploadReturnsNoLink(t *testing.T) {
	client := &http.Client{Transport: usageTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 403, Body: http.NoBody}, nil
	})}
	for _, host := range []provider{obsTestHost(), {backend: "cloudinary", bucket: "mock-cloud"}} {
		link, err := uploadImage(t.Context(), client, host, credentials{access: "mock-key", secret: "mock-secret"}, preparedImage{key: "photo.png", mime: "image/png", data: []byte("mock")})
		if link != "" || !errors.Is(err, remoteStatus(403)) {
			t.Fatalf("%s rejected upload = %q, %v", host.backend, link, err)
		}
	}
}

func checkImageHostFormFile(t *testing.T, r *http.Request, field, name string) {
	t.Helper()
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.MultipartForm.RemoveAll() })
	file, part, err := r.FormFile(field)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil || string(data) != "mock image" || part.Filename != name || part.Header.Get("Content-Type") != "image/png" {
		t.Error("incorrect uploaded file")
	}
}

func TestImgBBAndImageKitHostSetup(t *testing.T) {
	for _, tc := range []struct {
		backend, keyLabel string
		hasUsage          bool
	}{
		{"imgbb", "API key", false}, {"imagekit", "Private API key", true},
	} {
		t.Run(tc.backend, func(t *testing.T) {
			a := &app{state: newState()}
			a.locale, a.page = "en", "hosts"
			kind := providerKind(tc.backend)
			if providerTypes[kind].id != tc.backend || supportsUsage(tc.backend) != tc.hasUsage {
				t.Fatalf("missing host or incorrect usage capability")
			}
			a.beginEdit(-1, kind)
			if _, _, err := a.candidateHost(); !errors.Is(err, errHostConfig) {
				t.Error("missing key accepted")
			}
			tester := ui.NewTester(a.view, 1120, 688)
			if _, ok := tester.Find(tc.keyLabel); !ok {
				t.Errorf("missing %q field", tc.keyLabel)
			}
			if _, ok := tester.Find(a.t("testConnection")); ok != tc.hasUsage {
				t.Error("incorrect connection test availability")
			}
			for i := 0; i < 48 && !tester.Focused(tc.keyLabel); i++ {
				tester.Key(0, ui.KeyTab)
			}
			if !tester.Focused(tc.keyLabel) {
				t.Errorf("%s field is not reachable by keyboard", tc.keyLabel)
			}
			if _, ok := tester.Find(a.t("publicBase")); ok {
				t.Error("unexpected public domain field")
			}
			a.edit.secret = "mock-api-key"
			host, cred, err := a.candidateHost()
			if err != nil || host.backend != tc.backend || cred.secret != a.edit.secret || credentialWire(cred).credentials() != cred {
				t.Fatalf("invalid host configuration: %v", err)
			}
			stored := saveProvider(host)
			encoded, err := json.Marshal(stored)
			if err != nil || strings.Contains(string(encoded), cred.secret) || stored.provider() != host {
				t.Error("incorrect saved host or exposed credential")
			}
		})
	}
}

func TestCloudflareImagesAndUploadcareHostEditor(t *testing.T) {
	for _, backend := range []string{"cloudflareimages", "uploadcare"} {
		t.Run(backend, func(t *testing.T) {
			a := &app{state: newState()}
			a.locale, a.page = "en", "hosts"
			a.beginEdit(-1, providerKind(backend))
			if a.edit.backend != backend || !supportsUsage(backend) {
				t.Fatal("missing host or usage registration")
			}
			fields := []string{"Account ID", a.t("accessToken"), "Delivery variant"}
			if backend == "uploadcare" {
				fields = []string{"Public key", a.t("publicBase"), "Project secret (signed uploads)", "Usage token (optional)"}
			}
			tester := ui.NewTester(a.view, 1120, 688)
			for _, field := range fields {
				if _, ok := tester.Find(field); !ok {
					t.Errorf("missing field %s", field)
				}
				for i := 0; i < 48 && !tester.Focused(field); i++ {
					tester.Key(0, ui.KeyTab)
				}
				if !tester.Focused(field) {
					t.Errorf("field %s is unreachable by keyboard", field)
				}

			}
			if _, ok := tester.Find(a.t("testConnection")); ok != (backend == "cloudflareimages") {
				t.Error("wrong connection test availability")
			}
			if backend == "uploadcare" {
				a.edit.bucket, a.edit.domain, a.edit.access = "mockproject", "cdn.example.test", "mock-usage-token"
			} else {
				a.edit.bucket, a.edit.region = testR2Account, "thumb"
			}
			a.edit.secret = "mock-private-key"
			host, cred, err := a.candidateHost()
			if err != nil || host.backend != backend || host.region != a.edit.region || cred.access != a.edit.access || cred.secret != a.edit.secret || credentialWire(cred).credentials() != cred {
				t.Fatalf("invalid form configuration: %v", err)
			}
			saved := saveProvider(host)
			encoded, _ := json.Marshal(saved)
			if strings.Contains(string(encoded), "mock-private-key") || strings.Contains(string(encoded), "mock-usage-token") || saved.provider() != host {
				t.Error("incorrect saved host or exposed credential")
			}
		})
	}
}
