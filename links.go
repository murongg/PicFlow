package main

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

type linkEditor struct {
	open, regex           bool
	ids                   map[string]bool
	single, find, replace string
}

type linkChange struct{ id, before, after string }

func (e linkEditor) changes(pictures []picture) ([]linkChange, error) {
	var replace func(string) string
	switch {
	case e.single != "":
		replace = func(string) string { return strings.TrimSpace(e.replace) }
	case e.find == "":
		return nil, nil
	case e.regex:
		pattern, err := regexp.Compile(e.find)
		if err != nil {
			return nil, err
		}
		replace = func(value string) string { return pattern.ReplaceAllString(value, e.replace) }
	default:
		replace = func(value string) string { return strings.ReplaceAll(value, e.find, e.replace) }
	}
	var changes []linkChange
	for _, pic := range pictures {
		if !e.ids[pic.key] {
			continue
		}
		value := replace(pic.url)
		if value == pic.url {
			continue
		}
		if len(value) > 16384 {
			return nil, errRemoteLink
		}
		href, err := publicAddress(value)
		if err != nil {
			return nil, errors.New("invalid resulting link")
		}
		changes = append(changes, linkChange{pic.key, pic.url, href})
	}
	return changes, nil
}

func (a *app) editLinks(pictures []picture, selection map[string]bool) {
	edit := linkEditor{open: true, ids: make(map[string]bool)}
	for _, pic := range pictures {
		if len(selection) == 0 || selection[pic.key] {
			edit.ids[pic.key] = true
		}
	}
	if len(edit.ids) > 0 {
		a.linkEdit = edit
	}
}

func (a *app) applyLinkChanges(changes []linkChange) {
	if a.store == nil || len(changes) == 0 {
		return
	}
	urls := make(map[string]string, len(changes))
	for _, change := range changes {
		urls[change.id] = change.after
	}
	next := a.state
	next.images = slices.Clone(next.images)
	for i := range next.images {
		if href := urls[next.images[i].key]; href != "" {
			next.images[i].url, next.images[i].dead = href, false
		}
	}
	if err := a.store.save(next); err != nil {
		a.linkEdit.open = false
		a.setStatus("storageError", "")
		return
	}
	a.images = next.images
	for i := range a.tickets {
		if href := urls[a.tickets[i].picture.key]; href != "" {
			a.tickets[i].picture.url, a.tickets[i].picture.dead = href, false
		}
	}
	a.linkEdit.open = false
	a.setStatus("linksEdited", "")
}

func (a *app) linkDialog(c *ui.Context, p palette) {
	e := &a.linkEdit
	ui.DialogBase(c.Key("link-editor"), &e.open, func(back, panel ui.Element) {
		styleWorkDialog(back, panel, p, 540)
		title := "rewriteLinks"
		if e.single != "" {
			title = "editLink"
		}
		label(c, a.t(title), 15, p.text).Bold()
		if e.single == "" {
			field(c.Key("find"), p, a.t("findText"), "", &e.find, false)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Switch(c, &e.regex).Size(32, 19).Label(a.t("regex"))
				label(c, a.t("regex"), 12, p.muted)
			})
		}
		field(c.Key("replacement"), p, a.t("linkReplacement"), "", &e.replace, false)
		changes, err := e.changes(a.images)
		if err != nil {
			label(c, a.t("invalidRewrite"), 12, p.errorText)
		} else {
			label(c, a.t("rewriteCount", len(changes)), 12, p.muted)
			for _, change := range changes[:min(3, len(changes))] {
				ui.Column(c.Key(change.id)).FillWidth().MinWidth(0).Gap(2).Padding(6).Radius(5).Background(p.code).Children(func() {
					label(c, change.before, 11, p.faint).FillWidth().MaxLines(1)
					label(c, change.after, 11, p.text).FillWidth().MaxLines(1)
				})
			}
		}
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			button(c.Key("cancel"), p, a.t("cancel"), "", false).OnClick(func() { e.open = false })
			button(c.Key("apply"), p, a.t("applyChanges"), "", true).
				Disabled(err != nil || len(changes) == 0 || a.store == nil).OnClick(func() { a.applyLinkChanges(changes) })
		})
	})
}
