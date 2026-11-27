package main

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const trayDropGrace = 400 * time.Millisecond

func (a *app) trayDragHover(over bool) {
	a.dragOnTray = over
	if over && a.dropPanel == nil && a.tray != nil && !a.quitting {
		if a.flyout != nil {
			a.flyout.Close()
		}
		panel := mygo.NewFlyout(mygo.FlyoutOptions{
			Tray: a.tray, Placement: mygo.PlacementBottom, Gap: 4,
			Width: 292, Height: 168, Hidden: true, Shadow: true, CornerRadius: 14,
			Content: ui.View(a.trayDropView),
		})
		a.dropPanel = panel
		panel.OnClosed(func() {
			a.cancelDropPanelClose()
			a.dropPanel = nil
			a.dragOnDropPanel = false
		})
		// Finder must keep focus while its drag crosses into our window.
		panel.ShowInactive()
	}
	a.updateDropPanelClose()
}

func (a *app) updateDropPanelClose() {
	if a.dragOnTray || a.dragOnDropPanel {
		a.cancelDropPanelClose()
		return
	}
	// The drag exits the icon before entering the panel across the gap.
	if a.dropPanelTimer == nil {
		a.closeDropPanelAfter(trayDropGrace)
	}
}

func (a *app) cancelDropPanelClose() {
	if a.dropPanelTimer != nil {
		a.dropPanelTimer.Stop()
		a.dropPanelTimer = nil
	}
}

func (a *app) closeDropPanelAfter(delay time.Duration) {
	if a.dropPanel == nil {
		return
	}
	a.cancelDropPanelClose()
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if a.dropPanelTimer == timer {
				a.dropPanel.Close()
			}
		})
	})
	a.dropPanelTimer = timer
}

func (a *app) uploadTrayImages(paths []string) {
	// Close on the next main-loop turn, after AppKit finishes the drop callback.
	a.closeDropPanelAfter(0)
	a.uploadFiles(paths)
}

func (a *app) trayDropView(c *ui.Context) {
	p := a.setPalette(c)
	root := ui.Column(c.Key("tray-drop-panel")).Fill().Padding(10).Background(p.panel)
	over := root.FileDragOver()
	if a.dragOnDropPanel != over {
		a.dragOnDropPanel = over
		a.updateDropPanelClose()
	}
	if files := root.DroppedFiles(); len(files) > 0 {
		a.uploadTrayImages(menuBarImageFiles(files))
	}
	root.Children(func() {
		zone := ui.Column(c.Key("tray-drop-zone")).Fill().Center().Padding(12).Gap(9).
			Radius(10).Background(p.card).Border(1, p.dash).BorderStyle(ui.BorderDashed).Transition(controlMotion)
		if over {
			zone.Background(p.soft).BorderColor(p.accent).BorderStyle(ui.BorderSolid)
		}
		zone.Children(func() {
			glyph(c, "i-up", 30, p.accent)
			label(c, a.t("releaseToAdd"), 16, p.text).FontWeight(650).MaxLines(2).TextAlign(ui.Center)
			if target := a.provider(a.host); target.backend != "" {
				label(c, a.t("uploadTo")+" "+a.providerName(target), 11, p.muted).MaxLines(1).TextAlign(ui.Center)
			}
		})
	})
}
