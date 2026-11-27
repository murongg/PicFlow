package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestAllLanguagesCoverTheSourceCatalog(t *testing.T) {
	raw, err := translations.ReadFile("locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	var source map[string]string
	if err := json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	for _, lang := range languages {
		for key := range source {
			if _, actual, ok := catalog.Message(lang.tag, key); !ok || actual != lang.tag {
				t.Errorf("%s is missing %s", lang.tag, key)
			}
		}
	}
}

func TestLocalizedGalleryAndCopyConfirmation(t *testing.T) {
	a := &app{state: state{
		locale: "de", page: "upload", host: "r2", format: "URL", filter: "all",
		providers: []provider{{id: "r2", name: "Example host", domain: "images.example.test"}},
	}}
	a.addPreview("Example.png")
	view := ui.NewTester(a.view, 1120, 688)
	if !view.HasText("Galerie") || !view.HasText("Zuletzt hochgeladen") {
		t.Fatal("navigation and content should use the chosen language")
	}
	if err := view.Click("Example.png kopieren"); err != nil {
		t.Fatal(err)
	}
	view.Advance(250 * time.Millisecond)
	copied, exists := view.Find("Kopiert")
	button, buttonExists := view.Find("Example.png kopieren")
	if !exists || !buttonExists || copied.X+copied.W > button.X+button.W || copied.Y+copied.H > button.Y+button.H {
		t.Fatalf("localized confirmation did not fit: %v in %v", copied, button)
	}
	if a.images[0].name != "Example.png" {
		t.Fatal("localized UI changed the file name")
	}
}

func TestGallerySearchMatchesLocalizedDate(t *testing.T) {
	s := state{locale: "en", query: "today", filter: "all", images: []picture{{name: "Example.png", day: "今天"}}}
	if len(s.visiblePictures()) != 1 {
		t.Fatal("search did not match the displayed date")
	}
}

func TestLocalizedTextFitsInConstrainedViews(t *testing.T) {
	for _, language := range languages {
		t.Run(language.tag, func(t *testing.T) {
			a := &app{state: state{locale: language.tag, format: "URL", page: "hosts"}}
			checkText := func(view *ui.Tester, text string, fontSize float32, weight int) {
				t.Helper()
				box, ok := view.Find(text)
				if !ok {
					t.Errorf("missing %q", text)
					return
				}
				width, height := ui.ShapeText(text, ui.Font{Size: fontSize, Weight: weight}, box.W).Size()
				if width > box.W+1 || height > box.H+1 {
					t.Errorf("%q needs %.1f × %.1f, has %.1f × %.1f", text, width, height, box.W, box.H)
				}
			}

			host := provider{id: "oss", nameKey: "alibabaOSS", status: "expiredKey"}
			sidebar := ui.NewTester(func(c *ui.Context) {
				a.sidebarProvider(c, a.setPalette(c), host)
			}, 200, 80)
			checkText(sidebar, a.providerName(host), 13, 400)
			checkText(sidebar, a.t("needsUpdate"), 11, 400)

			hosts := ui.NewTester(a.view, 680, 550)
			checkText(hosts, a.t("customHTTP"), 12.5, 400)
			checkText(hosts, a.t("s3Compatible"), 12.5, 400)

			a.page = "gallery"
			gallery := ui.NewTester(a.view, 680, 510)
			search, ok := gallery.Find(a.t("searchImages"))
			hint, _ := ui.ShapeText(a.t("searchHint"), ui.Font{Size: 12, Lang: language.tag}, 0).Size()
			if !ok || search.W < hint+4 {
				t.Errorf("search hint %q needs %.1f within the input, has %.1f", a.t("searchHint"), hint, search.W)
			}

			a.filter = "all"
			a.images = []picture{{key: "broken", name: "Example.png", url: "https://images.example.test/1.png", dead: true}}
			gallery.Frame()
			checkActions := func(keys ...string) {
				t.Helper()
				for _, key := range keys {
					text := a.t(key)
					r, ok := gallery.Find(text)
					if !ok || r.X < sidebarWidth(true) || r.X+r.W > 680 || r.Y+r.H > 510 {
						t.Errorf("gallery action %q falls outside the content pane: %v", text, r)
					}
				}
			}
			checkActions("cleanBroken", "selectImages")
			a.gallerySelection = map[string]bool{"broken": true}
			gallery.Frame()
			checkActions("selectVisible", "deleteSelected", "doneSelecting")
			a.beginRemoval(a.gallerySelection)
			gallery.Frame()
			checkText(gallery, a.t("deleteRecordsHint"), 12, 400)
			checkActions("cancel", "delete")
			a.remove = false

			const narrowTicketWidth = 593
			failed := ticket{
				failed:  true,
				problem: a.t("accessRejected"),
				picture: picture{name: "Example.png", key: "failure", mb: 1.5},
			}
			upload := ui.NewTester(func(c *ui.Context) {
				a.ticketRow(c, a.setPalette(c), &failed, false)
			}, narrowTicketWidth, 160)
			checkText(upload, a.t("accessRejected"), 12, 400)
			for _, action := range []string{"retryUpload", "updateKey"} {
				text := a.t(action)
				r, ok := upload.Find(text)
				if !ok || r.X+r.W > narrowTicketWidth {
					t.Errorf("failure action %q extends past the ticket: %v", text, r)
				}
			}

			a.status = "captureUnavailable"
			tray := ui.NewTester(a.trayView, 330, 464)
			checkText(tray, a.statusMessage(), 11.5, 400)
		})
	}
}
