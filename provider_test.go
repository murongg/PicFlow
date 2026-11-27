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
