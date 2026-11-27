package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalUploadIntegration(t *testing.T) {
	calls := 0
	handler := uploadAPI(func(ctx context.Context, sources []uploadSource, host, config string) ([]string, error) {
		calls++
		if len(sources) != 2 || sources[0].name != "sample.txt" || sources[1].remote == "" || host != "s3" || config != "Example" {
			t.Errorf("incorrect upload request: %+v / %q / %q", sources, host, config)
		}
		return []string{"https://images.example.test/ok.txt"}, nil
	})
	for _, browser := range []bool{true, false} {
		req := httptest.NewRequest(http.MethodPost, "http://localhost:36677/upload?picbed=s3&configName=Example",
			bytes.NewBufferString(`{"list":["/tmp/sample.txt","https://images.example.test/example.png"]}`))
		req.Header.Set("Content-Type", "application/json")
		if browser {
			req.Header.Set("Origin", "https://other.example.test")
		}
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if browser && resp.Code != http.StatusForbidden || !browser && (resp.Code != http.StatusOK || !bytes.Contains(resp.Body.Bytes(), []byte("ok.txt"))) {
			t.Fatalf("unexpected response %d: %q", resp.Code, resp.Body.String())
		}
	}
	if calls != 1 {
		t.Fatalf("expected one allowed call, got %d", calls)
	}
}

func TestURLInputAndNonImageUpload(t *testing.T) {
	sources, err := inputURLs("https://images.example.test/item.png#section\nhttps://images.example.test/item.png")
	if err != nil || len(sources) != 1 || sources[0].name != "item.png" {
		t.Fatalf("incorrect URL batch %+v: %v", sources, err)
	}
	data := []byte("Synthetic file")
	got, err := prepareUpload(data, "sample.txt", imageRules{pattern: "{name}"}, time.Now())
	if err != nil || got.key != "sample.txt" || !bytes.Equal(data, got.data) {
		t.Fatalf("plain file upload lost its data: %+v, %v", got, err)
	}
	s := newState()
	pic := picture{name: "sample.txt", url: "https://images.example.test/sample.txt"}
	if link := s.link(pic, "Markdown"); link != "[sample](https://images.example.test/sample.txt)" {
		t.Fatalf("plain files should be linked, got %q", link)
	}
}

func TestURLUploadFollowsRedirectAndWritesOriginalBytes(t *testing.T) {
	body := fixturePNG(t, 8, 5)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image.png" {
			http.Redirect(w, r, "/download.png", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(body)
	}))
	defer server.Close()
	source, err := remoteSource(server.URL + "/image.png")
	if err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	store := localStore{dir: t.TempDir()}
	job := uploadTask{id: "url-upload", format: "URL", source: source, target: provider{backend: "local", endpoint: target}, rules: imageRules{pattern: "{name}", format: "original"}}
	pic, err := executeUpload(context.Background(), server.Client(), store, job, credentials{})
	if err != nil || pic.width != 8 || pic.height != 5 {
		t.Fatalf("URL upload failed: %v", err)
	}
	written, err := os.ReadFile(filepath.Join(target, "image.png"))
	if err != nil || !bytes.Equal(written, body) {
		t.Fatal("the target lost the source image bytes")
	}
}
