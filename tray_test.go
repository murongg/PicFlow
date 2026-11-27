package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestMenuBarImageFiles(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "Example.PNG")
	second := filepath.Join(dir, "示例 2.png")
	document := filepath.Join(dir, "example.txt")
	folder := filepath.Join(dir, "folder.png")
	for _, path := range []string{first, second, document} {
		if err := os.WriteFile(path, fixturePNG(t, 3, 2), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	paths := []string{document, first, folder, filepath.Join(dir, "missing.png"), second}
	if got := menuBarImageFiles(paths); !slices.Equal(got, []string{first, second}) {
		t.Fatalf("want both image files in drop order, got %v", got)
	}
}

func TestTrayDropPanelQueuesImagesForSelectedHost(t *testing.T) {
	store := &localStore{dir: t.TempDir()}
	a := &app{state: newState(), store: store}
	a.host, a.format, a.queuePaused = "mock-host", "Markdown", true
	a.providers = []provider{{id: a.host, name: "Example host", backend: "local", endpoint: t.TempDir()}}
	imagePath := filepath.Join(t.TempDir(), "example.png")
	if err := os.WriteFile(imagePath, fixturePNG(t, 3, 2), 0o600); err != nil {
		t.Fatal(err)
	}
	document := filepath.Join(t.TempDir(), "example.txt")
	if err := os.WriteFile(document, []byte("synthetic document"), 0o600); err != nil {
		t.Fatal(err)
	}
	view := ui.NewTester(a.trayDropView, 292, 168)
	prompt, ok := view.Find(a.t("releaseToAdd"))
	if !ok || !view.DropFiles(prompt.X+prompt.W/2, prompt.Y+prompt.H/2, imagePath, document) {
		t.Fatal("upload panel did not accept the drop")
	}
	if len(a.tasks) != 1 {
		t.Fatalf("want one image task, got %d", len(a.tasks))
	}
	task := a.tasks[0]
	if task.source.path != imagePath || task.target.id != a.host || task.format != "Markdown" {
		t.Fatalf("drop lost the selected image, host or format: %+v", task)
	}
}

func TestTrayHistoryCopyUsesCompactIcon(t *testing.T) {
	a := &app{state: newState()}
	a.format = "Markdown"
	pic := picture{key: "sample", name: "Example.png", url: "https://images.example.test/example.png", savedFormat: "URL"}
	a.images = []picture{pic}
	view := ui.NewTester(a.trayView, 330, 464)
	view.Advance(250 * time.Millisecond)
	name := a.t("copyFile", pic.name)
	before, ok := view.Find(name)
	if !ok || before.W != before.H || before.W < 26 || before.W > 30 {
		t.Fatalf("want a compact square copy control, got %v", before)
	}
	if _, ok := view.Find(a.t("copy")); ok {
		t.Fatal("copy action has a persistent text label")
	}
	view.Move(before.X+before.W/2, before.Y+before.H/2)
	view.Advance(700 * time.Millisecond)
	if tip, ok := view.Find(a.t("copyLink")); !ok || tip.X < 0 || tip.X+tip.W > 330 {
		t.Fatalf("copy tooltip did not fit in the tray: %v", tip)
	}
	before, ok = view.Find(name)
	if !ok {
		t.Fatal("copy control disappeared on hover")
	}
	if err := view.Click(name); err != nil {
		t.Fatal(err)
	}
	view.Advance(250 * time.Millisecond)
	after, ok := view.Find(name)
	if !ok || after != before || a.copied.key != pic.key || a.copied.format != a.format {
		t.Fatalf("copy confirmation moved the button or used the wrong format: %v -> %v", before, after)
	}
	if got, want := view.Clipboard(), a.link(pic, "Markdown"); got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}
}

func TestTrayFooterIconsFitInEveryLanguage(t *testing.T) {
	const width, height = 330, 464
	for _, lang := range languages {
		t.Run(lang.tag, func(t *testing.T) {
			a := &app{state: newState()}
			a.locale = lang.tag
			view := ui.NewTester(a.trayView, width, height)
			view.Advance(250 * time.Millisecond)
			open, hasOpen := view.Find(a.t("openApp"))
			quit, hasQuit := view.Find(a.t("quit"))
			count, hasCount := view.Find(a.t("todayShort", 0))
			if !hasOpen || !hasQuit || open.W != 26 || open.H != 26 || quit.W != 26 || quit.H != 26 {
				t.Fatalf("want two compact square footer buttons: open=%v quit=%v", open, quit)
			}
			if !hasCount || open.X < 0 || open.Y+open.H > height || quit.Y+quit.H > height ||
				open.X+open.W > quit.X || quit.X+quit.W > count.X || count.X+count.W > width {
				t.Fatalf("tray footer actions overlap: open=%v quit=%v count=%v", open, quit, count)
			}
		})
	}
}
