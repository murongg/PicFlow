package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/gen2brain/webp"
)

func TestCloudListDownloadRenameAndDelete(t *testing.T) {
	ctx := context.Background()
	var copied bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned cloud request")
		}
		switch {
		case r.URL.Query().Get("list-type") == "2":
			if r.URL.Query().Get("prefix") != "demo/" || r.URL.Query().Get("delimiter") != "/" {
				t.Error("missing list options")
			}
			io.WriteString(w, `<ListBucketResult><NextContinuationToken>page2</NextContinuationToken><Contents><Key>demo/a b.png</Key><Size>4</Size></Contents><CommonPrefixes><Prefix>demo/sub/</Prefix></CommonPrefixes></ListBucketResult>`)
		case r.Method == "GET" && r.URL.EscapedPath() == "/assets/demo/a%20b.png":
			io.WriteString(w, "data")
		case r.Method == "HEAD" && r.URL.Path == "/assets/demo/new.png":
			w.WriteHeader(404)
		case r.Method == "HEAD" && r.URL.Path == "/assets/demo/a b.png":
			w.Header().Set("ETag", `"original"`)
		case r.Method == "PUT" && r.URL.Path == "/assets/demo/new.png":
			copied = r.Header.Get("X-Amz-Copy-Source") == "/assets/demo/a%20b.png" && r.Header.Get("If-None-Match") == "*" && r.Header.Get("X-Amz-Copy-Source-If-Match") == `"original"`
			io.WriteString(w, "<CopyObjectResult><ETag>mock-tag</ETag></CopyObjectResult>")
		case r.Method == "DELETE" && (r.URL.Path == "/assets/demo/a b.png" || r.URL.Path == "/assets/demo/new.png"):
			if !copied || (r.URL.Path == "/assets/demo/a b.png" && r.Header.Get("If-Match") != `"original"`) {
				t.Error("delete happened before copy")
			}
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected cloud operation %s %s", r.Method, r.URL)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	bucket := cloudBucket{client: server.Client(), host: provider{backend: "r2", endpoint: server.URL, bucket: "assets"}, cred: credentials{access: "mock", secret: "mock"}}
	page, err := bucket.list(ctx, "demo/", "")
	if err != nil || len(page.items) != 2 || page.next != "page2" || !page.items[0].folder {
		t.Fatalf("listing = %+v, %v", page, err)
	}
	data, err := bucket.preview(ctx, "demo/a b.png")
	if err != nil || string(data) != "data" {
		t.Fatalf("read %q, %v", data, err)
	}
	if err := bucket.rename(ctx, "demo/a b.png", "demo/new.png"); err != nil {
		t.Fatal(err)
	}
	if err := bucket.delete(ctx, "demo/new.png", ""); err != nil {
		t.Fatal(err)
	}
}

func TestFormatCloudSize(t *testing.T) {
	cases := []struct {
		bytes int64
		want  string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1024 * 1024, "1.0 MB"},
		{2621440, "2.5 MB"},
		{1024 * 1024 * 1024, "1.0 GB"},
	}
	for _, tc := range cases {
		if got := formatCloudSize(tc.bytes); got != tc.want {
			t.Errorf("formatCloudSize(%d) = %q, want %q", tc.bytes, got, tc.want)
		}
	}
}

func TestCloudBreadcrumbs(t *testing.T) {
	cases := []struct {
		prefix string
		want   []cloudCrumb
	}{
		{"", nil},
		{"photos/", []cloudCrumb{{label: "photos", prefix: "photos/"}}},
		{"2026/11/shots/", []cloudCrumb{
			{label: "2026", prefix: "2026/"},
			{label: "11", prefix: "2026/11/"},
			{label: "shots", prefix: "2026/11/shots/"},
		}},
		{"2026/11", []cloudCrumb{
			{label: "2026", prefix: "2026/"},
			{label: "11", prefix: "2026/11/"},
		}},
	}
	for _, tc := range cases {
		if got := cloudBreadcrumbs(tc.prefix); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("cloudBreadcrumbs(%q) = %+v, want %+v", tc.prefix, got, tc.want)
		}
	}
}

func TestCloudViewStatesAndSelectionBar(t *testing.T) {
	t.Run("no S3 host navigates to hosts", func(t *testing.T) {
		a := &app{state: newState()}
		a.page = "cloud"
		a.providers = []provider{{id: "gh", name: "GitHub", backend: "gh"}}
		view := ui.NewTester(a.view, 1120, 688)
		if !view.HasText(a.t("cloudNeedsHost")) {
			t.Fatal("missing empty host hint")
		}
		if err := view.Click(a.t("addHost")); err != nil {
			t.Fatalf("click addHost: %v", err)
		}
		if a.page != "hosts" {
			t.Fatalf("page = %q, want hosts", a.page)
		}
	})

	t.Run("populated master-detail, view toggle and multi-select mode", func(t *testing.T) {
		for _, width := range []int{1120, 680} {
			a := &app{state: newState()}
			a.page = "cloud"
			a.providers = []provider{{id: "r2", name: "Cloudflare R2", backend: "r2", bucket: "assets", domain: "https://cdn.example.test"}}
			a.cloud = cloudViewState{
				host:   "r2",
				prefix: "2026/11/",
				input:  "2026/11/",
				tokens: []string{""},
				items: []cloudObject{
					{key: "2026/11/banners/", folder: true},
					{key: "2026/11/hero.webp", size: 245760},
					{key: "2026/11/readme.txt", size: 840},
				},
				selected: make(map[string]bool),
			}
			view := ui.NewTester(a.view, width, 688)
			if !view.HasText("banners") || !view.HasText("hero.webp") || !view.HasText("240.0 KB") || !view.HasText("840 B") {
				t.Fatalf("width %d: expected folder, files and formatted sizes", width)
			}
			if !view.HasText("assets") || !view.HasText("2026") || !view.HasText("11") {
				t.Fatalf("width %d: expected breadcrumb segments", width)
			}
			// Clicking a file opens it in the inspector with actions.
			if err := view.Click("hero.webp"); err != nil {
				t.Fatalf("width %d: click file: %v", width, err)
			}
			if a.cloud.activeKey != "2026/11/hero.webp" {
				t.Fatalf("width %d: activeKey = %q", width, a.cloud.activeKey)
			}
			if !view.HasText(a.t("copyLink")) || !view.HasText(a.t("downloadFile")) || !view.HasText(a.t("renameFile")) {
				t.Fatalf("width %d: inspector actions missing for selected file", width)
			}
			// Multi-select bar stays hidden until multi-select mode is enabled.
			if view.HasText(a.t("deleteSelected")) {
				t.Fatalf("width %d: selection bar should stay hidden outside multi-select mode", width)
			}
			if err := view.Click(a.t("selectImages")); err != nil {
				t.Fatalf("width %d: enter multi-select: %v", width, err)
			}
			if !a.cloud.selecting || !view.HasText(a.t("deleteSelected")) {
				t.Fatalf("width %d: multi-select bar missing after clicking select", width)
			}
		}
	})
}

func TestCloudFileExt(t *testing.T) {
	cases := map[string]string{
		"hero.webp":        "WEBP",
		"archive.tar.gz":   "GZ",
		"README":           "",
		"longextension.abcdefg": "",
	}
	for name, want := range cases {
		if got := cloudFileExt(name); got != want {
			t.Errorf("cloudFileExt(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestDecodeCloudBitmapSupportsWebPAndPNG(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 220, G: 120, B: 60, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatal(err)
	}
	if bmp, err := decodeCloudBitmap(pngBuf.Bytes(), 360); err != nil || bmp == nil {
		t.Fatalf("decode PNG failed: bmp=%v err=%v", bmp, err)
	}
	var webpBuf bytes.Buffer
	if err := webp.Encode(&webpBuf, src, webp.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	if bmp, err := decodeCloudBitmap(webpBuf.Bytes(), 360); err != nil || bmp == nil {
		t.Fatalf("decode WebP failed: bmp=%v err=%v", bmp, err)
	}
}
