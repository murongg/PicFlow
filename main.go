package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"
)

//go:embed resources/icon.png
var appIcon []byte

type app struct {
	state
	prefsTimer        *time.Timer
	localeChoice      string
	window            *mygo.Window
	flyout            *mygo.Window
	tray              *mygo.Tray
	trayLoading       bool
	trayLoadingTimer  *time.Timer
	dropPanel         *mygo.Window
	dropPanelTimer    *time.Timer
	dragOnTray        bool
	dragOnDropPanel   bool
	focusSearch       bool
	store             *localStore
	hotkeys           map[string]string
	activeUpload      string
	cancelUpload      context.CancelFunc
	queueTimer        *time.Timer
	uploadReplies     map[string]chan uploadResult
	uploadServer      *http.Server
	urlOpen           bool
	urlText, urlError string
	linkEdit          linkEditor
	cloud             cloudViewState
	usage             map[string]*usageView
	hostRemovalOpen   bool
	hostRemovalID     string
	backup            backupState
	checkingLinks     bool
	statusUntil       time.Time
	gallerySelection  map[string]bool
	pendingRemoval    map[string]bool
	remove            bool
	retiredSecrets    []string
	watchStop         func()
	clipboardPrompt   bool
	clipboardHash     [32]byte
	capturing         bool
	captureStop       func()
	shownCompletion   string
	completionUntil   time.Time
	completionPaused  time.Time
	copyRequest       uint64
	copied            copyConfirmation
	quitting          bool
}

func main() {
	if maybeUploadCLI(os.Args) {
		return
	}
	a := &app{state: newState()}
	mygo.App.SetName("PicFlow")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.Use(native.Plugin)
	a.updateSystemAppearance()
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
		a.pruneUsage()
		a.updateUploadAPI()
		if a.cancelUpload != nil {
			a.cancelUpload()
		}
		a.persist()
	})
	mygo.App.OnWindowAllClosed(func() {
		if a.tray == nil {
			mygo.App.Quit()
		}
	})
	mygo.App.WhenReady(a.start)
	mygo.App.OnOpenFile(func(path string) {
		mygo.App.WhenReady(func() { a.confirmFileUpload(path) })
	})
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		if len(args) == 0 {
			mygo.App.WhenReady(a.showMain)
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *app) start() {
	defer a.redraw()
	a.openLibrary()
	a.startup = mygo.App.OpenAtLogin()
	a.updateSystemAppearance()
	a.localeChanged(mygo.App.Locale())
	mygo.App.OnLocaleChanged(a.localeChanged)
	a.openMain()
	a.startTray()
	a.startShortcuts()
	a.updateTaskbar()
	a.updateClipboardWatch()
	a.restoreQueue()
	a.nextUpload()
	a.updateUploadAPI()
}

func (a *app) localeChanged(tag string) {
	a.locale = tag
	a.localeChoice = ""
	if mygo.App.ChosenLocale() != "" {
		a.localeChoice = tag
	}
	if a.tray != nil && runtime.GOOS == "linux" {
		a.tray.SetMenu(a.trayMenu())
	}
	a.redraw()
}

func (a *app) openMain() {
	options := mygo.WindowOptions{
		Title: "PicFlow", Width: 1120, Height: 688, MinWidth: 680, MinHeight: 510,
		TitleBarStyle: mygo.TitleBarHidden, Content: ui.View(a.view),
	}
	switch runtime.GOOS {
	case "darwin":
		options.TrafficLightPosition = &mygo.Point{X: 16, Y: 17}
		options.Vibrancy = mygo.VibrancySidebar
	case "windows":
		options.TitleBarHeight = 34
	default:
		options.TitleBarHeight = 46
	}
	a.window = mygo.NewWindow(options)
	if err := a.window.SetIcon(appIcon); err != nil {
		log.Printf("window icon: %v", err)
	}
	a.window.OnFileDrop(func(e *mygo.FileDropEvent) { a.uploadFiles(e.Paths) })
	a.window.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting && a.closeToTray && a.tray != nil {
			e.PreventDefault()
			a.window.Hide()
		}
	})
	a.window.OnClosed(func() { a.window = nil })
	a.updateTaskbar()
}

func (a *app) startTray() {
	const tooltip = "PicFlow"
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{
		ID: "picflow", Icon: trayIconPNG(), IconIsTemplate: runtime.GOOS == "darwin", ToolTip: tooltip,
	})
	if err != nil {
		log.Printf("system tray: %v", err)
		return
	}
	if runtime.GOOS == "linux" {
		a.tray.SetMenu(a.trayMenu())
	} else {
		a.tray.OnClick(a.toggleTray)
		a.tray.OnRightClick(func() {
			if a.flyout != nil {
				a.flyout.Close()
			}
			a.tray.SetMenu(a.trayMenu())
			defer a.tray.SetMenu(nil)
			a.tray.PopUpMenu()
		})
	}
	removeDrop, err := registerTrayDrop(tooltip, a.trayDragHover, a.uploadTrayImages)
	if err != nil {
		log.Printf("menu bar drag and drop: %v", err)
	}
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		a.stopTrayLoadingTimer()
		if removeDrop != nil {
			removeDrop()
		}
		a.tray.Destroy()
	})
}

func (a *app) trayMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: a.t("openTray"), Click: func(*mygo.MenuItem, *mygo.Window) { a.toggleTray() }},
		{Label: a.t("openApp"), Click: func(*mygo.MenuItem, *mygo.Window) { a.showMain() }},
		mygo.Separator(),
		{Role: mygo.RoleQuit, Label: a.t("quit")},
	})
}

func (a *app) toggleTray() {
	if a.flyout != nil {
		a.flyout.Close()
		return
	}
	if a.tray == nil {
		return
	}
	a.flyout = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray: a.tray, Placement: mygo.PlacementBottom, Gap: 6,
		Width: 330, Height: 464, Focusable: true, Shadow: true, CornerRadius: 12, Content: ui.View(a.trayView),
	})
	a.flyout.OnClosed(func() { a.flyout = nil })
	a.flyout.OnFileDrop(func(e *mygo.FileDropEvent) { a.uploadFiles(e.Paths) })
}

func (a *app) showMain() {
	if a.flyout != nil {
		a.flyout.Close()
	}
	if a.window == nil {
		a.openMain()
	}
	a.window.Show()
	a.window.Invalidate()
}

func (a *app) redraw() {
	if a.window != nil {
		a.window.Invalidate()
	}
	if a.flyout != nil {
		a.flyout.Invalidate()
	}
}

func (a *app) chooseFiles() {
	if !a.requireHost() {
		return
	}
	if a.flyout != nil {
		a.flyout.Close()
	}
	parent := a.window
	if parent != nil && !parent.IsVisible() {
		parent = nil
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title: a.t("chooseFiles"), ButtonLabel: a.t("open"), Parent: parent, Multiple: true,
	})
	if err != nil {
		a.setStatus("chooseError", "")
		return
	}
	a.uploadFiles(paths)
}

type copyConfirmation struct {
	key, format string
	until       time.Time
}

func (a *app) copy(c *ui.Context, pic picture, format string) {
	a.copyRequest++
	request, now := a.copyRequest, c.Now()
	c.WriteClipboardThen(a.link(pic, format), func(err error) {
		// A late clipboard result must not replace feedback for a newer copy.
		if request != a.copyRequest {
			return
		}
		if err != nil {
			a.copied = copyConfirmation{}
			a.setStatus("copyError", "")
			return
		}
		a.copied = copyConfirmation{pic.key, format, now.Add(1600 * time.Millisecond)}
		a.setStatus("", "")
	})
}

func (a *app) copyConfirmed(c *ui.Context, pic picture, format string) bool {
	if a.copied.key != pic.key || a.copied.format != format {
		return false
	}
	if remaining := a.copied.until.Sub(c.Now()); remaining > 0 {
		c.After(remaining)
		return true
	}
	return false
}

func (a *app) exportHistory() {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title: a.t("exportTitle"), ButtonLabel: a.t("export"), Parent: a.window, DefaultPath: "picflow-history.json",
		Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil {
		a.setStatus("exportFailed", "")
		return
	}
	if path == "" {
		return
	}
	type record struct {
		Name string `json:"name"`
		Host string `json:"host"`
		URL  string `json:"url"`
	}
	records := make([]record, 0, len(a.images))
	for _, pic := range a.images {
		records = append(records, record{pic.name, a.providerName(a.provider(pic.host)), a.link(pic, "URL")})
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err == nil {
		err = atomicWrite(path, data)
	}
	if err != nil {
		a.setStatus("exportError", err.Error())
		return
	}
	a.setStatus("historyExported", "")
}
