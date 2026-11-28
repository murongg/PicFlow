package main

import (
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestSettingsShowSoftwareUpdate(t *testing.T) {
	version := mygo.App.Version()
	mygo.App.SetVersion("9.8.7")
	t.Cleanup(func() { mygo.App.SetVersion(version) })

	for _, language := range languages {
		t.Run(language.tag, func(t *testing.T) {
			a := &app{state: newState()}
			a.page, a.locale = "settings", language.tag
			const width, height = 680, 510
			view := ui.NewTester(a.view, width, height)
			action := a.t("checkForUpdates")
			bounds, found := view.Find(action)
			if !found || bounds.X < sidebarWidth(true) || bounds.X+bounds.W > width || bounds.Y+bounds.H > height {
				t.Errorf("update action %q is missing or outside the settings pane: %v", action, bounds)
			}
			if !view.HasText(a.t("currentVersion", "9.8.7")) {
				t.Error("settings do not show the current application version")
			}
		})
	}
}

func TestMacSidebarFitsBelowTrafficLights(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS traffic lights")
	}
	a := &app{state: newState()}
	for _, width := range []int{1120, 680} {
		view := ui.NewTester(a.view, width, 560)
		for _, bottom := range []float32{31, 48} {
			view.SetTitleBar(ui.TitleBar{Height: bottom + 16, Left: 76, Bottom: bottom})
			upload, ok := view.Find(a.t("upload"))
			if gap := upload.Y - bottom; !ok || gap < 40 || gap > 48 {
				t.Errorf("width %d, controls end at %.0f: first navigation row starts at %.1f", width, bottom, upload.Y)
			}
			if width > 860 {
				brand, ok := view.Find("PicFlow")
				if gap := brand.Y - bottom; !ok || gap < 6 || gap > 18 {
					t.Errorf("controls end at %.0f: brand starts at %.1f", bottom, brand.Y)
				}
			}
		}
	}
}

func TestMainWindowAndTrayUseNeutralColors(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			a := &app{state: newState()}
			a.theme, a.host, a.notify = theme, "mock-host", false
			a.providers = []provider{{id: a.host, name: "Example host", domain: "images.example.test"}}
			a.addPreview("Example.png")
			a.status = "recordDeleted"
			for _, surface := range []struct {
				name          string
				render        func(*ui.Context)
				width, height int
			}{{"window", a.view, 1120, 560}, {"tray", a.trayView, 348, 465}} {
				view := ui.NewTester(surface.render, surface.width, surface.height)
				view.Advance(250 * time.Millisecond)
				frame := view.Image()
				for y := 0; y < frame.Bounds().Dy(); y++ {
					for x := 0; x < frame.Bounds().Dx(); x++ {
						pixel := frame.RGBAAt(x, y)
						if pixel.R != pixel.G || pixel.G != pixel.B {
							t.Fatalf("%s has a tinted pixel at (%d, %d): %v", surface.name, x, y, pixel)
						}
					}
				}
			}
		})
	}
}

func TestSidebarBackdrop(t *testing.T) {
	for _, layout := range []struct {
		name  string
		width int
		theme string
	}{
		{"regular light", 1120, "light"},
		{"narrow dark", 680, "dark"},
	} {
		t.Run(layout.name, func(t *testing.T) {
			a := &app{state: newState()}
			a.page, a.theme = "hosts", layout.theme
			a.providers = []provider{{id: "r2", name: "示例图床", domain: "images.example.test"}}
			view := ui.NewTester(a.view, layout.width, 560)
			check := func(wantGlass bool) {
				t.Helper()
				frame := view.Image()
				side := frame.RGBAAt(20, 460).A
				if (wantGlass && side >= 128) || (!wantGlass && side != 255) {
					t.Errorf("sidebar alpha = %d, want glass %v", side, wantGlass)
				}
				if pane := frame.RGBAAt(layout.width-15, 460).A; pane != 255 {
					t.Errorf("content pane alpha = %d, want 255", pane)
				}
				if layout.width > 860 {
					row, ok := view.Find("上传到 示例图床")
					if !ok {
						t.Fatal("sidebar provider row missing")
					}
					if idle := frame.RGBAAt(int(row.X+row.W-6), int(row.Y+row.H/2)).A; idle != side {
						t.Errorf("idle provider row alpha = %d, want sidebar alpha %d", idle, side)
					}
				}
			}
			check(false)
			view.SetVibrancy(true)
			check(true)
			view.SetPreferences(ui.Preferences{ReduceTransparency: true})
			check(false)
		})
	}
}

func TestSidebarProviderKeepsSelectionOnHover(t *testing.T) {
	a := &app{state: newState()}
	a.page, a.host = "hosts", "mock-host"
	a.providers = []provider{{id: a.host, name: "Example host"}}
	view := ui.NewTester(a.view, 1120, 560)
	view.SetVibrancy(true)
	row, ok := view.Find(a.t("uploadTo", "Example host"))
	if !ok {
		t.Fatal("selected provider missing")
	}
	x, y := row.X+row.W-8, row.Y+row.H/2
	frame := view.Image()
	selected := frame.RGBAAt(int(x), int(y))
	if selected.A <= frame.RGBAAt(20, 460).A || selected.A == 255 {
		t.Errorf("selected provider should highlight over the glass, got %v", selected)
	}
	view.Move(x, y)
	view.Advance(250 * time.Millisecond)
	if hover := view.Image().RGBAAt(int(x), int(y)); hover != selected {
		t.Errorf("hover replaced the selected background: %v → %v", selected, hover)
	}
}

func TestSuccessNoticeExpiresInWindowAndTray(t *testing.T) {
	for _, surface := range []string{"window", "tray"} {
		t.Run(surface, func(t *testing.T) {
			a := &app{state: newState()}
			render, width, height := a.view, 1120, 560
			if surface == "tray" {
				render, width, height = a.trayView, 348, 465
			}
			view := ui.NewTester(render, width, height)
			deleted := a.t("recordDeleted")
			a.setStatus("recordDeleted", "")
			view.Frame()
			view.Advance(3 * time.Second)
			if !view.HasText(deleted) {
				t.Fatal("the deletion notice disappeared before it could be read")
			}

			a.setStatus("recordDeleted", "")
			view.Frame()
			view.Advance(2 * time.Second)
			if !view.HasText(deleted) {
				t.Fatal("the previous deadline cleared the replacement notice")
			}
			view.Advance(3 * time.Second)
			if view.HasText(deleted) {
				t.Fatal("the deletion notice should disappear automatically")
			}

			for _, status := range []string{"storageError", "checkingLinks"} {
				a.setStatus(status, "")
				view.Frame()
				view.Advance(10 * time.Second)
				if !view.HasText(a.t(status)) {
					t.Errorf("%s disappeared before the operation changed it", status)
				}
			}
		})
	}
}

func TestNoticeDismissContrast(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			a := &app{state: newState()}
			a.theme, a.status, a.checkedLinks = theme, "linksChecked", 1
			view := ui.NewTester(a.view, 1120, 560)
			view.Advance(250 * time.Millisecond)
			button, ok := view.Find(a.t("dismissNotice"))
			if !ok {
				t.Fatal("notice dismiss button missing")
			}
			x, y := button.X+button.W/2, button.Y+button.H/2
			sample := func() uint8 { return view.Image().RGBAAt(int(button.X+5), int(y)).G }
			rest := sample()
			view.Move(x, y)
			view.Advance(250 * time.Millisecond)
			hover := sample()
			view.Press(x, y)
			view.Advance(250 * time.Millisecond)
			pressed := sample()
			// The inverse notice needs to keep its background polarity in both themes.
			if theme == "light" && !(rest < hover && hover < pressed && pressed < 110) ||
				theme == "dark" && !(rest > hover && hover > pressed && pressed > 155) {
				t.Errorf("dismiss background lost contrast: rest=%d hover=%d pressed=%d", rest, hover, pressed)
			}
			view.Release(x, y)
			if a.status != "" {
				t.Fatal("dismiss did not clear the notice")
			}
		})
	}
}

func TestGalleryNavigationAndClipboard(t *testing.T) {
	a := &app{state: state{
		page: "upload", host: "r2", format: "Markdown", filter: "all",
		providers: []provider{{id: "r2", name: "示例图床", short: "R2", domain: "images.example.test"}},
		images:    []picture{{name: "Example.png", host: "r2", key: "example", day: "今天", url: "https://images.example.test/img/example.webp"}},
	}}
	view := ui.NewTester(a.view, 1160, 724)
	for _, target := range []string{"图库", "Example.png", "复制 Markdown"} {
		if err := view.Click(target); err != nil {
			t.Fatalf("click %q: %v", target, err)
		}
	}
	if got := view.Clipboard(); got != "![Example](https://images.example.test/img/example.webp)" {
		t.Fatalf("copied %q", got)
	}
}

func TestTrayUsesSharedUploadHistory(t *testing.T) {
	a := &app{state: state{
		host: "r2", format: "URL", providers: []provider{{id: "r2", name: "示例图床", domain: "images.example.test"}},
	}}
	a.addPreview("Example.png")
	a.format = "Markdown"
	view := ui.NewTester(a.trayView, 348, 465)
	if !view.HasText("Example.png") {
		t.Fatal("new upload missing from tray history")
	}
	if err := view.Click("复制最近一条"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("已复制") {
		t.Fatal("quick action did not confirm copying the saved ticket format")
	}
	if got := view.Clipboard(); got != a.link(a.images[0], "URL") {
		t.Fatalf("copied %q", got)
	}
}

func TestUploadPreviewShowsCompletionActions(t *testing.T) {
	a := &app{state: state{
		page: "upload", host: "r2", format: "URL", notify: true,
		providers: []provider{{id: "r2", name: "示例图床", domain: "images.example.test"}},
	}}
	a.addPreview("Example.png")
	view := ui.NewTester(a.view, 1160, 724)
	if err := view.Click("复制链接"); err != nil {
		t.Fatal(err)
	}
	if got := view.Clipboard(); got != a.link(a.images[0], "URL") {
		t.Fatalf("copied %q", got)
	}
}

func TestSidebarChoosesProviderAndTicketOwnFormat(t *testing.T) {
	a := &app{state: state{
		page: "upload", host: "r2", format: "Markdown", filter: "all",
		providers: []provider{
			{id: "r2", name: "第一图床", domain: "first.example.test"},
			{id: "gh", name: "第二图床", domain: "second.example.test"},
		},
	}}
	a.addPreview("Example.png")
	view := ui.NewTester(a.view, 1120, 680)
	for _, target := range []string{"上传到 第二图床", "Example.png 的 HTML 链接格式"} {
		if err := view.Click(target); err != nil {
			t.Fatalf("click %q: %v", target, err)
		}
	}
	if a.host != "gh" || a.format != "Markdown" || a.tickets[0].format != "HTML" || a.tickets[0].picture.host != "r2" {
		t.Fatalf("destination or format leaked between controls: %#v", a.state)
	}
}

func TestDefaultLinkFormatUpdatesRecentUploads(t *testing.T) {
	a := &app{state: newState(), store: &localStore{dir: t.TempDir()}}
	a.format, a.notify, a.autoCopy = "URL", false, false
	a.host = "r2"
	a.providers = []provider{{id: "r2", name: "Mock host", domain: "images.example.test"}}
	for _, name := range []string{"One.png", "Two.png"} {
		a.addPreview(name)
	}
	a.tickets[0].format = "BBCode"
	a.tickets = append(a.tickets, ticket{picture: picture{key: "pending", name: "Pending.png"}, format: "URL", pending: true})
	view := ui.NewTester(a.view, 1120, 800)
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
	}
	click(a.t("defaultLinkFormat", "Markdown"))
	for _, row := range a.tickets {
		if row.format != "Markdown" || (!row.pending && !view.HasText(a.link(row.picture, "Markdown"))) {
			t.Errorf("%s did not switch to Markdown", row.picture.name)
		}
	}
	click(a.t("copyFile", "Two.png"))
	if want := a.link(a.tickets[0].picture, "Markdown"); view.Clipboard() != want {
		t.Fatalf("copy returned %q, want %q", view.Clipboard(), want)
	}
	click(a.t("fileLinkFormat", "Two.png", "HTML"))
	if a.tickets[0].format != "HTML" || a.tickets[1].format != "Markdown" || a.format != "Markdown" {
		t.Fatal("changing a single row should only change that row")
	}

	a.finishUpload(uploadTask{id: "pending", format: "URL"}, picture{
		key: "pending", name: "Pending.png", url: "https://images.example.test/pending.png", savedFormat: "URL",
	}, nil)
	saved, err := a.store.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.tickets) != 3 || saved.format != "Markdown" {
		t.Fatalf("reloaded %d recent uploads with format %q", len(saved.tickets), saved.format)
	}
	for _, row := range saved.tickets {
		if row.format != "Markdown" {
			t.Errorf("after reopening, %s used %q", row.picture.name, row.format)
		}
	}
}

func TestDropWithoutAHostOpensConfiguration(t *testing.T) {
	store := localStore{dir: t.TempDir()}
	a := &app{state: newState(), store: &store}
	view := ui.NewTester(a.view, 1120, 688)
	area, ok := view.Find("把图片拖到这里，钉上去就有链接")
	if !ok || !view.DropFiles(area.X+area.W/2, area.Y+area.H/2, "/tmp/example.png") {
		t.Fatal("upload area did not accept the file")
	}
	if a.page != "hosts" || a.status != "configureHost" || len(a.tickets) != 0 {
		t.Fatalf("drop without a host should lead to configuration, got page %q, %q and %d tickets", a.page, a.status, len(a.tickets))
	}
}

func TestCompletionStaysOpenWhileHovered(t *testing.T) {
	a := &app{state: state{
		page: "upload", host: "r2", format: "URL", filter: "all", notify: true,
		providers: []provider{{id: "r2", name: "示例图床", domain: "images.example.test"}},
	}}
	view := ui.NewTester(a.view, 1120, 688)
	a.addPreview("example.png")
	view.Frame()
	view.Advance(300 * time.Millisecond)
	btn, ok := view.Find("复制链接")
	if !ok {
		t.Fatal("completion action missing")
	}
	view.Move(btn.X+btn.W/2, btn.Y+btn.H/2)
	view.Advance(7 * time.Second)
	if _, ok := view.Find("复制链接"); !ok {
		t.Fatal("completion expired while the pointer was inside it")
	}
	view.Move(20, 100)
	view.Advance(7 * time.Second)
	if _, ok := view.Find("复制链接"); ok {
		t.Fatal("completion should expire after the pointer leaves")
	}
}

func TestRapidNavigationWithAndWithoutMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a := &app{state: state{page: "upload", filter: "all", format: "URL"}}
		view := ui.NewTesterWith(a.view, 1120, 688, ui.TesterOptions{
			Preferences: ui.Preferences{ReduceMotion: reduced},
		})
		for _, page := range []string{"图库", "设置", "上传前处理"} {
			if err := view.Click(page); err != nil {
				t.Fatalf("reduced motion %v, click %q: %v", reduced, page, err)
			}
		}
		if a.page != "rules" || !view.HasText("压缩和格式") {
			t.Fatalf("reduced motion %v: last requested page was not available immediately", reduced)
		}
		view.Advance(time.Second)
		if a.page != "rules" || view.HasText("搜索文件名或链接") {
			t.Fatalf("reduced motion %v: earlier transition changed the latest page", reduced)
		}
	}
}

func TestCopyConfirmationFitsOnOneLine(t *testing.T) {
	for _, surface := range []struct {
		name          string
		width, height int
	}{{"ticket", 1120, 688}, {"narrow ticket", 680, 510}} {
		t.Run(surface.name, func(t *testing.T) {
			a := &app{state: state{
				page: "upload", format: "URL", host: "r2",
				providers: []provider{{id: "r2", name: "示例图床", domain: "images.example.test"}},
			}}
			a.addPreview("Example.png")
			view := ui.NewTester(a.view, surface.width, surface.height)
			view.Advance(250 * time.Millisecond)
			const target = "复制：Example.png"
			before, buttonFound := view.Find(target)
			line, textFound := view.Find("复制")
			if !buttonFound || !textFound {
				t.Fatal("copy control or its label missing")
			}
			if err := view.Click(target); err != nil {
				t.Fatal(err)
			}
			view.Advance(250 * time.Millisecond)
			after, buttonFound := view.Find(target)
			confirmation, textFound := view.Find("已复制")
			if !buttonFound || !textFound {
				t.Fatal("copy confirmation missing")
			}
			if confirmation.H > line.H+1 || confirmation.Y < after.Y || confirmation.Y+confirmation.H > after.Y+after.H {
				t.Fatalf("confirmation should fit on one line inside the button: text=%v button=%v", confirmation, after)
			}
			if confirmation.X+confirmation.W > after.X+after.W || confirmation.W < line.W*1.4 {
				t.Fatalf("confirmation should show all three characters inside the button: text=%v button=%v", confirmation, after)
			}
			if after.W != before.W {
				t.Fatalf("copy button changed width: %.1f → %.1f", before.W, after.W)
			}
		})
	}
}

func TestNewWorkflowsAreReachableFromMainWindow(t *testing.T) {
	a := &app{state: newState()}
	a.providers = []provider{{id: "bucket", name: "Example bucket", backend: "r2"}}
	a.host = "bucket"
	view := ui.NewTester(a.view, 1120, 688)
	for _, step := range [][2]string{{"cloud", "cloudBrowse"}, {"upload", "uploadURLs"}, {"uploadURLs", "uploadURLsHint"}, {"cancel", "recentlyUploaded"}} {
		if err := view.Click(a.t(step[0])); err != nil {
			t.Fatalf("%s: %v", step[0], err)
		}
		if !view.HasText(a.t(step[1])) {
			t.Fatalf("%s is missing after %s", step[1], step[0])
		}
	}
}
