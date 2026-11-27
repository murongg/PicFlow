package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoreReloadsSettingsAndRealLinks(t *testing.T) {
	folder := t.TempDir()
	config := localStore{dir: folder}
	s := newState()
	s.formatImage, s.maxSide, s.host, s.quality = "AVIF", "1920 px", "storage", 67
	s.providers = []provider{{id: "storage", backend: "r2", bucket: "example", domain: "example.test"}}
	s.images = []picture{{key: "test-id", name: "Image.png", host: "storage", url: "https://archive.example.test/img.png", created: time.Now()}}
	if err := config.save(s); err != nil {
		t.Fatal(err)
	}
	got, err := config.load()
	if err != nil {
		t.Fatal(err)
	}
	if got.host != s.host || got.quality != 67 || got.formatImage != "AVIF" || got.maxSide != "1920 px" || len(got.images) != 1 ||
		got.link(got.images[0], "URL") != s.images[0].url || len(got.providers) != 1 || got.providers[0].bucket != "example" {
		t.Fatalf("store lost settings or records: %+v", got)
	}
	raw, err := os.ReadFile(filepath.Join(folder, "library.json"))
	if err != nil || strings.Contains(string(raw), "Secret") {
		t.Fatalf("unexpected library content: %v", err)
	}
}

func TestNewInstallDoesNotPretendItHasUploadedImages(t *testing.T) {
	s, err := (localStore{dir: t.TempDir()}).load()
	if err != nil || len(s.images) != 0 || len(s.providers) != 0 || len(s.tickets) != 0 {
		t.Fatalf("unexpected first launch: %v, %d images, %d providers, %d tickets", err, len(s.images), len(s.providers), len(s.tickets))
	}
}
