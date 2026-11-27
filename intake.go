package main

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func isImagePath(name string) bool {
	return slices.Contains(imageExtensions, strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), "."))
}

func remoteSource(raw string) (uploadSource, error) {
	href, err := publicAddress(strings.TrimSpace(raw))
	if err != nil {
		return uploadSource{}, err
	}
	u, _ := url.Parse(href)
	u.Fragment = ""
	name := path.Base(u.Path)
	if name == "." || name == "/" || name == "" {
		name = "download"
	}
	return uploadSource{name: name, remote: u.String()}, nil
}

func inputURLs(text string) ([]uploadSource, error) {
	seen := make(map[string]bool)
	var sources []uploadSource
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		source, err := remoteSource(line)
		if err != nil {
			return nil, err
		}
		if !seen[source.remote] {
			seen[source.remote] = true
			sources = append(sources, source)
		}
	}
	if len(sources) == 0 || len(sources) > 100 {
		return nil, errRemoteLink
	}
	return sources, nil
}

func readUploadSource(ctx context.Context, client *http.Client, source uploadSource) ([]byte, error) {
	if source.remote == "" {
		return source.read()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.remote, nil)
	if err != nil {
		return nil, errRemoteLink
	}
	reader := *client
	reader.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || (next.URL.Scheme != "http" && next.URL.Scheme != "https") || next.URL.User != nil {
			return errRemoteLink
		}
		next.Header.Del("Referer")
		return nil
	}
	res, err := reader.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, remoteStatus(res.StatusCode)
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if kind == "text/html" {
		return nil, errRemoteLink
	}
	return readUploadBytes(res.Body)
}

func readUploadBytes(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxImageBytes+1))
	if len(data) > maxImageBytes {
		return nil, errImageSize
	}
	if err == nil && len(data) == 0 {
		err = errImageFormat
	}
	return data, err
}

func uploadMirror(ctx context.Context, client *http.Client, job uploadTask, src []byte, now time.Time) (string, bool) {
	cred, err := loadCredentials(job.mirror.credentialKey)
	if err != nil {
		return "", true
	}
	file, err := prepareUpload(src, job.source.name, job.mirrorRules, now)
	if err != nil {
		return "", true
	}
	href, err := uploadImage(ctx, client, job.mirror, cred, file)
	return href, err != nil
}

func (a *app) enqueueURLs(text string) error {
	sources, err := inputURLs(text)
	if err != nil {
		return err
	}
	if !a.requireHost() {
		return errHostConfig
	}
	for _, source := range sources {
		if err := a.queueUpload(source, a.provider(a.host), a.format, nil); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) urlDrop(e ui.Element) {
	drop, ok := ui.DropData(e, transfer.DropOptions{Formats: []transfer.Format{transfer.URIList, transfer.Text, transfer.PNG}})
	if !ok {
		return
	}
	// File drops keep using MyGo's native file entry point.
	if paths, _ := drop.Data.Files(); len(paths) != 0 {
		a.uploadFiles(paths)
		return
	}
	for _, f := range []transfer.Format{transfer.URIList, transfer.Text} {
		if data, err := drop.Data.Read(f); err == nil {
			if _, valid := inputURLs(string(data)); valid == nil {
				if err := a.enqueueURLs(string(data)); err != nil && !errors.Is(err, errHostConfig) {
					a.setStatus("uploadFailed", "")
				}
				return
			}
		}
	}
	if data, err := drop.Data.Read(transfer.PNG); err == nil && a.requireHost() {
		a.enqueueUpload(uploadSource{name: a.t("clipboardFile"), data: data}, a.provider(a.host), a.format)
	}
}

func (a *app) intakeDialogs(c *ui.Context, p palette) {
	ui.DialogBase(c.Key("url-intake"), &a.urlOpen, func(back, panel ui.Element) {
		styleWorkDialog(back, panel, p, 500)
		label(c, a.t("uploadURLs"), 15, p.text).Bold()
		label(c, a.t("uploadURLsHint"), 12, p.muted)
		ui.TextArea(c.Key("urls"), &a.urlText).FillWidth().Height(120).Label(a.t("uploadURLs")).AutoFocus()
		if a.urlError != "" {
			label(c, a.urlError, 12, p.errorText)
		}
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			button(c.Key("cancel"), p, a.t("cancel"), "", false).OnClick(func() { a.urlOpen = false })
			button(c.Key("submit"), p, a.t("upload"), "i-up", true).OnClick(func() {
				if err := a.enqueueURLs(a.urlText); err != nil {
					a.urlError = a.uploadProblem(err)
					if errors.Is(err, errRemoteLink) {
						a.urlError = a.t("invalidURLs")
					}
					return
				}
				a.urlOpen, a.urlText, a.urlError = false, "", ""
			})
		})
	})
}

func styleWorkDialog(back, panel ui.Element, p palette, width float32) {
	back.Background(ui.RGBA(0, 0, 0, .24))
	panel.Width(width).MaxWidthPercent(92).Gap(12).Padding(16).Radius(10).
		Background(p.card).Border(1, p.border).Shadow(0, 7, 24, 0, ui.RGBA(0, 0, 0, .17))
}

func (a *app) confirmFileUpload(path string) {
	target := a.provider(a.host)
	if target.backend == "" {
		a.showMain()
		a.requireHost()
		return
	}
	result, err := mygo.Dialog.Message(mygo.MessageOptions{Title: "PicFlow",
		Message: a.t("confirmOpenedFile", filepath.Base(path), a.providerName(target)), Type: mygo.MessageQuestion,
		Buttons: []string{a.t("cancel"), a.t("upload")}, DefaultButton: 0, CancelButton: 0})
	if err == nil && result.Button == 1 {
		a.enqueueUpload(uploadSource{name: filepath.Base(path), path: path}, target, a.format)
	}
}
