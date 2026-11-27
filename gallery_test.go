package main

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestGalleryDeletion(t *testing.T) {
	for _, batch := range []bool{false, true} {
		name := "broken links"
		if batch {
			name = "visible selection"
		}
		t.Run(name, func(t *testing.T) {
			a := &app{state: newState(), store: &localStore{dir: t.TempDir()}}
			a.page = "gallery"
			a.images = []picture{
				{key: "bad", name: "Sample A.png", url: "https://images.example.test/a.png", dead: true},
				{key: "ok", name: "Sample B.png", url: "https://images.example.test/b.png"},
				{key: "keep", name: "Other.png", url: "https://images.example.test/c.png"},
			}
			for _, pic := range a.images {
				a.tickets = append(a.tickets, ticket{picture: pic})
				for _, path := range []string{a.store.mediaPath(pic.key), a.store.thumbPath(pic.key)} {
					if err := atomicWrite(path, fixturePNG(t, 2, 2)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := a.store.save(a.state); err != nil {
				t.Fatal(err)
			}
			width := 1120
			if batch {
				width = 680
				a.query = "sample"
			}
			view := ui.NewTester(a.view, width, 560)
			click := func(text string) {
				t.Helper()
				if err := view.Click(text); err != nil {
					t.Fatalf("click %q: %v", text, err)
				}
			}
			trigger := a.t("cleanBroken")
			want := []string{"ok", "keep"}
			if batch {
				click(a.t("selectImages"))
				click("Sample A.png")
				if !view.HasText(a.t("selectedImages", 1)) {
					t.Fatal("clicking a tile should select it in multi-select mode")
				}
				click(a.t("selectVisible"))
				if !view.HasText(a.t("selectedImages", 2)) {
					t.Fatal("select visible should include only matching pictures")
				}
				trigger, want = a.t("deleteSelected"), []string{"keep"}
			}
			click(trigger)
			if !view.HasText(a.t("deleteRecordsTitle", 3-len(want))) {
				t.Fatal("confirmation should show the count being deleted")
			}
			click(a.t("cancel"))
			if len(a.images) != 3 {
				t.Fatal("cancelling should not delete images")
			}
			click(trigger)
			click(a.t("delete"))
			saved, err := a.store.load()
			if err != nil {
				t.Fatal(err)
			}
			var kept []string
			for _, pic := range saved.images {
				kept = append(kept, pic.key)
			}
			if !slices.Equal(kept, want) || len(a.tickets) != len(want) {
				t.Fatalf("kept records = %v and %d recent uploads, want %v", kept, len(a.tickets), want)
			}
			for _, key := range []string{"bad", "ok", "keep"} {
				for _, path := range []string{a.store.mediaPath(key), a.store.thumbPath(key)} {
					_, err := os.Stat(path)
					if slices.Contains(want, key) && err != nil || !slices.Contains(want, key) && !errors.Is(err, os.ErrNotExist) {
						t.Errorf("unexpected file state for %q: %v", path, err)
					}
				}
			}
		})
	}
}
