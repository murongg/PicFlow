package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

func (a *app) openLibrary() {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err == nil {
		store := localStore{dir: dir}
		var recovered state
		recovered, err = store.load()
		if err == nil {
			a.state, a.store = recovered, &store
			return
		}
	}
	log.Printf("read PicFlow library: %v", err)
	a.setStatus("storageError", "")
}

func (a *app) persist() {
	if a.store != nil {
		if err := a.store.save(a.state); err != nil {
			log.Printf("save PicFlow library: %v", err)
			a.setStatus("storageError", "")
		}
	}
}

func (a *app) persistSoon() {
	if a.store == nil {
		return
	}
	if a.prefsTimer != nil {
		a.prefsTimer.Stop()
	}
	a.prefsTimer = time.AfterFunc(180*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if !a.quitting {
				a.persist()
			}
		})
	})
}

func (a *app) setStatus(key, detail string) {
	a.status, a.statusDetail = key, detail
	a.statusUntil = time.Time{}
	a.redraw()
}

func (a *app) updateTaskbar() {
	show := a.showTaskbar || a.tray == nil
	if runtime.GOOS == "darwin" {
		if show {
			mygo.App.Dock.Show()
		} else {
			mygo.App.Dock.Hide()
		}
	} else if a.window != nil {
		a.window.SetSkipTaskbar(!show)
	}
}

func (a *app) updateStartup() {
	if err := mygo.App.SetOpenAtLogin(a.startup); err != nil {
		a.startup = mygo.App.OpenAtLogin()
		a.setStatus("startupFailed", "")
	}
}

func (a *app) startShortcuts() {
	a.hotkeys = make(map[string]string)
	a.bindShortcut("capture", a.captureKey)
	a.bindShortcut("paste", a.pasteKey)
	a.bindShortcut("tray", a.panelKey)
}

func (a *app) bindShortcut(action, key string) bool {
	if a.hotkeys == nil {
		return false
	}
	old := a.hotkeys[action]
	if old == key {
		return true
	}
	var callback func()
	switch action {
	case "capture":
		callback = a.captureImage
	case "paste":
		callback = a.pasteImage
	case "tray":
		callback = a.toggleTray
	default:
		return false
	}
	if err := mygo.GlobalShortcut.Register(key, callback); err != nil {
		log.Printf("PicFlow shortcut %q: %v", action, err)
		return false
	}
	if old != "" {
		mygo.GlobalShortcut.Unregister(old)
	}
	a.hotkeys[action] = key
	return true
}

var imageExtensions = []string{"png", "jpg", "jpeg", "webp", "avif", "heic", "heif", "gif", "svg", "bmp", "tif", "tiff"}

func clipboardImageSources(name string, readFiles func() ([]string, error), readImage func() []byte) []uploadSource {
	paths, err := readFiles()
	if err != nil && !errors.Is(err, transfer.ErrFormat) {
		return nil
	}
	if len(paths) != 0 {
		// Finder can supply an image representation of a copied file's icon.
		// Prefer the actual file, or skip the item if it is not an image.
		var images []uploadSource
		for _, path := range paths {
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
			if slices.Contains(imageExtensions, ext) {
				images = append(images, uploadSource{name: filepath.Base(path), path: path})
			}
		}
		return images
	}
	if data := readImage(); len(data) != 0 {
		return []uploadSource{{name: name, data: data}}
	}
	return nil
}

func (a *app) clipboardImages() []uploadSource {
	return clipboardImageSources(a.t("clipboardFile"), mygo.Clipboard.ReadFiles, mygo.Clipboard.ReadImage)
}

func (a *app) pasteImage() {
	if !a.requireHost() {
		return
	}
	images := a.clipboardImages()
	if len(images) == 0 {
		a.setStatus("emptyClipboard", "")
		return
	}
	target, format := a.provider(a.host), a.format
	for _, source := range images {
		a.enqueueUpload(source, target, format)
	}
}

func (a *app) updateClipboardWatch() {
	if a.watchStop != nil {
		a.watchStop()
		a.watchStop = nil
	}
	if !a.watch {
		return
	}
	a.watchStop = mygo.Clipboard.OnChanged(func() {
		if a.clipboardPrompt || a.capturing || a.quitting || a.provider(a.host).backend == "" {
			return
		}
		images := a.clipboardImages()
		if len(images) == 0 {
			a.clipboardHash = [32]byte{}
			return
		}
		if len(images[0].data) > maxImageBytes {
			return
		}
		sum := sha256.Sum256(images[0].data)
		if images[0].path != "" {
			hash := sha256.New()
			for _, source := range images {
				hash.Write([]byte(source.path))
				hash.Write([]byte{0})
			}
			sum = [32]byte(hash.Sum(nil))
		}
		if sum == a.clipboardHash {
			return
		}
		a.clipboardHash, a.clipboardPrompt = sum, true
		defer func() { a.clipboardPrompt = false }()
		p := a.provider(a.host)
		format := a.format
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Title: "PicFlow", Message: a.t("clipboardConfirm", a.providerName(p)), Type: mygo.MessageQuestion,
			Buttons: []string{a.t("cancel"), a.t("upload")}, DefaultButton: 0, CancelButton: 0,
		})
		if err == nil && result.Button == 1 {
			for _, source := range images {
				a.enqueueUpload(source, p, format)
			}
		}
	})
}

func (a *app) captureImage() {
	if a.capturing || !a.requireHost() {
		return
	}
	if a.flyout != nil {
		a.flyout.Close()
	}
	a.capturing = true
	target, format := a.provider(a.host), a.format
	name := a.t("screenshot") + ".png"
	if runtime.GOOS == "windows" {
		a.captureWindows(target, format, name)
		return
	}
	go func() {
		data, err := capturePNG()
		mygo.RunOnMain(func() {
			a.capturing = false
			if err != nil {
				a.setStatus("captureFailed", "")
			} else if len(data) != 0 {
				a.enqueueUpload(uploadSource{name: name, data: data}, target, format)
			}
		})
	}()
}

func capturePNG() ([]byte, error) {
	file, err := os.CreateTemp("", "picflow-screen-*.png")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	if err := file.Close(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.CommandContext(ctx, "/usr/sbin/screencapture", "-i", "-x", "-t", "png", file.Name())
	} else if p, err := exec.LookPath("gnome-screenshot"); err == nil {
		cmd = exec.CommandContext(ctx, p, "-a", "-f", file.Name())
	} else if p, err := exec.LookPath("spectacle"); err == nil {
		cmd = exec.CommandContext(ctx, p, "-r", "-b", "-n", "-o", file.Name())
	} else {
		return nil, os.ErrNotExist
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() == nil && len(output) == 0 {
			return nil, nil // Native capture tools return silently when the user cancels.
		}
		return nil, err
	}
	return (uploadSource{path: file.Name()}).read()
}

func (a *app) captureWindows(target provider, format, name string) {
	before := sha256.Sum256(mygo.Clipboard.ReadImage())
	done := func() {
		a.capturing = false
		if a.captureStop != nil {
			a.captureStop()
			a.captureStop = nil
		}
	}
	timer := time.AfterFunc(time.Minute, func() { mygo.RunOnMain(done) })
	unwatch := mygo.Clipboard.OnChanged(func() {
		data := mygo.Clipboard.ReadImage()
		if len(data) == 0 || sha256.Sum256(data) == before || !a.capturing {
			return
		}
		a.clipboardHash = sha256.Sum256(data)
		done()
		// Snipping Tool writes to the shared clipboard. Confirm the new image
		// before sending it, since the clipboard does not identify its owner.
		a.clipboardPrompt = true
		defer func() { a.clipboardPrompt = false }()
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Title: "PicFlow", Message: a.t("clipboardConfirm", a.providerName(target)), Type: mygo.MessageQuestion,
			Buttons: []string{a.t("cancel"), a.t("upload")}, DefaultButton: 0, CancelButton: 0,
		})
		if err == nil && result.Button == 1 {
			a.enqueueUpload(uploadSource{name: name, data: data}, target, format)
		}
	})
	a.captureStop = func() { timer.Stop(); unwatch() }
	if err := mygo.Shell.OpenExternal("ms-screenclip:"); err != nil {
		done()
		a.setStatus("captureFailed", "")
	}
}
