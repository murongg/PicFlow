package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/transfer"
)

func TestClipboardImageSources(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Example.PNG")
	original := fixturePNG(t, 32, 24)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	icon := fixturePNG(t, 16, 16)
	readIcon := func() []byte {
		t.Error("image-file clipboard should not read the file icon")
		return icon
	}
	sources := clipboardImageSources("Clipboard.png", func() ([]string, error) {
		return []string{"unrelated.txt", path}, nil
	}, readIcon)
	if len(sources) != 1 || sources[0].name != filepath.Base(path) {
		t.Fatalf("want original filename, got %+v", sources)
	}
	if data, err := sources[0].read(); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("want original pixels, read error: %v", err)
	}
	if got := clipboardImageSources("Clipboard.png", func() ([]string, error) {
		return []string{"unrelated.txt"}, nil
	}, readIcon); len(got) != 0 {
		t.Fatal("non-image file should not have been queued")
	}
	sources = clipboardImageSources("Clipboard.png", func() ([]string, error) {
		return nil, transfer.ErrFormat
	}, func() []byte { return original })
	if len(sources) != 1 || sources[0].name != "Clipboard.png" || !bytes.Equal(sources[0].data, original) {
		t.Fatal("clipboard pixel data should still upload directly")
	}
}
