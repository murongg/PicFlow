package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type cloudBucket struct {
	client *http.Client
	host   provider
	cred   credentials
}

type cloudObject struct {
	key, etag string
	size      int64
	folder    bool
}

type cloudPage struct {
	items []cloudObject
	next  string
}

func (b cloudBucket) request(ctx context.Context, method, key string, q url.Values, headers map[string]string) (*http.Response, error) {
	if !isS3(b.host.backend) || b.host.bucket == "" {
		return nil, errHostConfig
	}
	base, err := endpointFor(b.host)
	if err != nil {
		return nil, err
	}
	if b.host.backend == "cos" || b.host.backend == "oss" {
		prefix := b.host.bucket + "."
		if !strings.HasPrefix(base.Host, prefix) {
			base.Host = prefix + base.Host
		}
	} else {
		base = base.JoinPath(b.host.bucket)
	}
	if key != "" {
		appendObjectKey(base, key)
	}
	base.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, method, base.String(), nil)
	if err != nil {
		return nil, err
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	if err := signS3Request(ctx, req, b.host, b.cred, nil); err != nil {
		return nil, err
	}
	res, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		res.Body.Close()
		return nil, remoteStatus(res.StatusCode)
	}
	return res, nil
}

func appendObjectKey(base *url.URL, key string) {
	// Object keys are literal. Cleaning the path could target a different file.
	base.RawPath = strings.TrimSuffix(base.EscapedPath(), "/") + "/" + escapeObjectKey(key)
	base.Path = strings.TrimSuffix(base.Path, "/") + "/" + key
}

func escapeObjectKey(key string) string {
	parts := strings.Split(key, "/")
	for i := range parts {
		part := url.PathEscape(parts[i])
		// PathEscape leaves + alone, which S3's copy-source header decodes as space.
		parts[i] = strings.ReplaceAll(part, "+", "%2B")
	}
	return strings.Join(parts, "/")
}

func (b cloudBucket) list(ctx context.Context, prefix, after string) (cloudPage, error) {
	q := url.Values{"list-type": {"2"}, "prefix": {prefix}, "delimiter": {"/"}, "max-keys": {"100"}}
	if after != "" {
		q.Set("continuation-token", after)
	}
	res, err := b.request(ctx, http.MethodGet, "", q, nil)
	if err != nil {
		return cloudPage{}, err
	}
	defer res.Body.Close()
	var response struct {
		XMLName               xml.Name `xml:"ListBucketResult"`
		NextContinuationToken string
		Contents              []struct {
			Key  string
			ETag string
			Size int64
		}
		Prefixes []struct{ Prefix string } `xml:"CommonPrefixes"`
	}
	if err := xml.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&response); err != nil {
		return cloudPage{}, err
	}
	out := cloudPage{next: response.NextContinuationToken}
	for _, entry := range response.Prefixes {
		if entry.Prefix != "" {
			out.items = append(out.items, cloudObject{key: entry.Prefix, folder: true})
		}
	}
	for _, entry := range response.Contents {
		if entry.Key != "" && entry.Key != prefix {
			out.items = append(out.items, cloudObject{key: entry.Key, etag: entry.ETag, size: entry.Size})
		}
	}
	return out, nil
}

func (b cloudBucket) preview(ctx context.Context, key string) ([]byte, error) {
	res, err := b.request(ctx, http.MethodGet, key, nil, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return readUploadBytes(res.Body)
}

func (b cloudBucket) download(ctx context.Context, key, path string) error {
	res, err := b.request(ctx, http.MethodGet, key, nil, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	file, err := os.CreateTemp(filepath.Dir(path), ".picflow-download-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, copyErr := io.Copy(file, res.Body)
	closeErr := file.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (b cloudBucket) delete(ctx context.Context, key, etag string) error {
	if key == "" {
		return errObjectName
	}
	var headers map[string]string
	if etag != "" {
		headers = map[string]string{"If-Match": etag}
	}
	res, err := b.request(ctx, http.MethodDelete, key, nil, headers)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func (b cloudBucket) rename(ctx context.Context, old, name string) error {
	if old == "" || name == "" || old == name {
		return errObjectName
	}
	res, err := b.request(ctx, http.MethodHead, name, nil, nil)
	switch {
	case err == nil:
		res.Body.Close()
		return errCloudExists
	case !errors.Is(err, remoteStatus(http.StatusNotFound)):
		return err
	}
	source, err := b.request(ctx, http.MethodHead, old, nil, nil)
	if err != nil {
		return err
	}
	etag := source.Header.Get("ETag")
	source.Body.Close()
	if etag == "" {
		return errors.New("S3 did not identify the source version")
	}
	res, err = b.request(ctx, http.MethodPut, name, nil, map[string]string{
		"If-None-Match":              "*",
		"X-Amz-Copy-Source":          "/" + url.PathEscape(b.host.bucket) + "/" + escapeObjectKey(old),
		"X-Amz-Copy-Source-If-Match": etag,
	})
	if err != nil {
		return err
	}
	var copied struct {
		XMLName xml.Name `xml:"CopyObjectResult"`
		ETag    string
	}
	err = xml.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&copied)
	res.Body.Close()
	if err != nil || copied.ETag == "" {
		return errors.New("S3 did not confirm the copy")
	}
	// A server can report a successful copy before denying removal of the original.
	if err := b.delete(ctx, old, etag); err != nil {
		return errCloudCopied
	}
	return nil
}

var errCloudExists = errors.New("cloud object already exists")
var errCloudCopied = errors.New("cloud object copied, original could not be removed")

type cloudViewState struct {
	host, prefix, input, query, next, message string
	activeKey, viewMode, previewKey           string
	tokens                                    []string
	items                                     []cloudObject
	selected                                  map[string]bool
	deleteTargets                             []cloudObject
	busy, isError, selecting                  bool
	renameOpen, previewOpen, removeOpen       bool
	renameKey, renameName, previewName        string
	copiedKey                                 string
	copiedUntil                               time.Time
	bitmap                                    *ui.Bitmap
	thumbs                                    map[string]*ui.Bitmap
	thumbGen                                  int
	thumbCancel                               context.CancelFunc
}

type cloudCrumb struct {
	label, prefix string
}

func cloudFileExt(name string) string {
	ext := strings.TrimPrefix(strings.ToUpper(filepath.Ext(name)), ".")
	if ext == "" || len(ext) > 5 {
		return ""
	}
	return ext
}

func formatCloudSize(size int64) string {
	switch {
	case size >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(size)/(1<<30))
	case size >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(size)/(1<<20))
	case size >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(size)/(1<<10))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

func cloudBreadcrumbs(prefix string) []cloudCrumb {
	trimmed := strings.Trim(prefix, "/")
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, "/")
	crumbs := make([]cloudCrumb, 0, len(parts))
	var current strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		current.WriteString(part)
		current.WriteByte('/')
		crumbs = append(crumbs, cloudCrumb{label: part, prefix: current.String()})
	}
	return crumbs
}

func (a *app) runCloud(work func(context.Context, cloudBucket) (func(), error)) {
	if a.cloud.busy {
		return
	}
	host := a.provider(a.cloud.host)
	if !isS3(host.backend) {
		return
	}
	a.cloud.busy, a.cloud.message, a.cloud.isError = true, "", false
	a.redraw()
	go func() {
		cred, err := loadCredentials(host.credentialKey)
		var commit func()
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			commit, err = work(ctx, cloudBucket{client: providerClient, host: host, cred: cred})
			cancel()
		}
		mygo.RunOnMain(func() {
			a.cloud.busy = false
			if err != nil {
				a.cloud.isError = true
				var status remoteStatus
				switch {
				case errors.Is(err, errCloudExists):
					a.cloud.message = a.t("cloudExists")
				case errors.Is(err, errCloudCopied):
					a.cloud.message = a.t("cloudCopied")
				case errors.As(err, &status):
					a.cloud.message = a.t("uploadHTTPError", int(status))
				default:
					a.cloud.message = a.t("cloudFailed")
				}
			}
			if commit != nil {
				commit()
			}
			a.redraw()
		})
	}()
}

func decodeCloudBitmap(data []byte, maxSide int) (*ui.Bitmap, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImagePixels/cfg.Height {
		return nil, errImageFormat
	}
	// Decode through Go's registered decoders (including WebP/AVIF/HEIC) and re-encode as PNG
	// because mygo's native bitmap decoder does not support every cloud image format directly.
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errImageFormat
	}
	if maxSide > 0 {
		img = fitImage(img, maxSide)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return ui.DecodeBitmap(buf.Bytes())
}

func (a *app) cancelCloudThumbs() {
	if a.cloud.thumbCancel != nil {
		a.cloud.thumbCancel()
		a.cloud.thumbCancel = nil
	}
	a.cloud.thumbGen++
	a.cloud.thumbs = make(map[string]*ui.Bitmap)
}

func (a *app) loadCloudThumbs(b cloudBucket, items []cloudObject) {
	a.cancelCloudThumbs()
	var keys []string
	for _, item := range items {
		if !item.folder && isImagePath(item.key) && item.size > 0 && item.size <= maxImageBytes {
			keys = append(keys, item.key)
		}
	}
	if len(keys) == 0 {
		return
	}
	gen := a.cloud.thumbGen
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	a.cloud.thumbCancel = cancel

	go func() {
		defer cancel()
		jobs := make(chan string, len(keys))
		for _, key := range keys {
			jobs <- key
		}
		close(jobs)

		workers := min(4, len(keys))
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for key := range jobs {
					if ctx.Err() != nil {
						return
					}
					data, err := b.preview(ctx, key)
					if err != nil {
						continue
					}
					thumb, err := decodeCloudBitmap(data, 360)
					if err != nil {
						continue
					}
					k := key
					mygo.RunOnMain(func() {
						if a.cloud.thumbGen != gen {
							return
						}
						if a.cloud.thumbs == nil {
							a.cloud.thumbs = make(map[string]*ui.Bitmap)
						}
						a.cloud.thumbs[k] = thumb
						a.redraw()
					})
				}
			}()
		}
		wg.Wait()
	}()
}

func (a *app) loadCloud(prefix string, tokens []string) {
	a.runCloud(func(ctx context.Context, b cloudBucket) (func(), error) {
		page, err := b.list(ctx, prefix, tokens[len(tokens)-1])
		if err != nil {
			return nil, err
		}
		return func() {
			a.cloud.prefix, a.cloud.input, a.cloud.next = prefix, prefix, page.next
			a.cloud.items, a.cloud.tokens = page.items, tokens
			a.cloud.selected = make(map[string]bool)
			a.cloud.selecting = false
			a.cloud.activeKey, a.cloud.previewKey, a.cloud.bitmap = "", "", nil
			a.loadCloudThumbs(b, page.items)
		}, nil
	})
}

func (a *app) openCloudPreview(key string, openModal bool) {
	a.runCloud(func(ctx context.Context, b cloudBucket) (func(), error) {
		data, err := b.preview(ctx, key)
		if err != nil {
			return nil, err
		}
		thumb, err := decodeCloudBitmap(data, 1600)
		if err != nil {
			return nil, err
		}
		return func() {
			a.cloud.previewKey, a.cloud.previewName, a.cloud.bitmap = key, key, thumb
			if openModal {
				a.cloud.previewOpen = true
			}
		}, nil
	})
}

func (a *app) downloadCloud(key string) {
	target, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: a.t("downloadFile"), Parent: a.window,
		DefaultPath: filepath.Base(key)})
	if err != nil || target == "" {
		return
	}
	a.runCloud(func(ctx context.Context, b cloudBucket) (func(), error) {
		err := b.download(ctx, key, target)
		if err != nil {
			return nil, err
		}
		return func() { a.cloud.message = a.t("cloudDownloaded") }, nil
	})
}

func (a *app) cloudCopyLink(c *ui.Context, key string) {
	if href, err := providerObjectURL(a.provider(a.cloud.host), key); err == nil {
		c.WriteClipboard(href)
		a.cloud.copiedKey = key
		a.cloud.copiedUntil = c.Now().Add(1500 * time.Millisecond)
		c.After(1500 * time.Millisecond)
	}
}

func (a *app) cloudCopyConfirmed(c *ui.Context, key string) bool {
	if a.cloud.copiedKey != key || a.cloud.copiedUntil.IsZero() {
		return false
	}
	remaining := a.cloud.copiedUntil.Sub(c.Now())
	if remaining <= 0 {
		a.cloud.copiedKey = ""
		a.cloud.copiedUntil = time.Time{}
		return false
	}
	c.After(remaining)
	return true
}

func (a *app) cloudVisibleItems() []cloudObject {
	m := &a.cloud
	needle := strings.ToLower(strings.TrimSpace(m.query))
	if needle == "" {
		return m.items
	}
	out := make([]cloudObject, 0, len(m.items))
	for _, item := range m.items {
		name := strings.TrimPrefix(item.key, m.prefix)
		if strings.Contains(strings.ToLower(name), needle) {
			out = append(out, item)
		}
	}
	return out
}

func (a *app) cloudActiveObject() (cloudObject, bool) {
	if a.cloud.activeKey == "" {
		return cloudObject{}, false
	}
	for _, item := range a.cloud.items {
		if !item.folder && item.key == a.cloud.activeKey {
			return item, true
		}
	}
	return cloudObject{}, false
}

func (a *app) cloudPartitionVisible() (folders, files []cloudObject) {
	for _, item := range a.cloudVisibleItems() {
		if item.folder {
			folders = append(folders, item)
		} else {
			files = append(files, item)
		}
	}
	return folders, files
}

func (a *app) cloudPage(c *ui.Context, p palette, compact bool) {
	m := &a.cloud
	var hosts []provider
	for _, host := range a.providers {
		if isS3(host.backend) && host.status != "disabled" {
			hosts = append(hosts, host)
		}
	}
	if len(hosts) == 0 {
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Center().Padding(24).Children(func() {
			ui.Column(c).MaxWidth(380).FillWidth().Center().Padding(30, 24).Gap(10).
				Radius(12).Background(p.card).Border(1, p.border).Children(func() {
				ui.Box(c).Size(42, 42).Center().Radius(10).Background(p.control).Border(1, p.border).Children(func() {
					glyph(c, "i-host", 19, p.muted)
				})
				label(c, a.t("cloud"), 14.5, p.text).FontWeight(600)
				label(c, a.t("cloudNeedsHost"), 12.5, p.muted).LineHeight(1.5)
				button(c.Key("cloud-add-host"), p, a.t("addHost"), "i-add", true).Margin(4, 0, 0).
					OnClick(func() { a.navigate("hosts") })
			})
		})
		return
	}
	if !isS3(a.provider(m.host).backend) {
		m.host = hosts[0].id
	}
	folders, files := a.cloudPartitionVisible()
	active, hasActive := a.cloudActiveObject()

	a.cloudTopBar(c, p, compact, hosts, len(files) > 0)
	a.cloudPathBar(c, p, compact)
	if m.selecting {
		a.cloudSelectionBar(c, p, files)
	}

	if compact && hasActive && !m.selecting {
		ui.Scroll(c.Key("cloud-compact-inspector")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
				a.cloudInspectorFile(c, p, active)
			})
		})
		return
	}

	w, _ := c.Size()
	browserWidth := w - sidebarWidth(compact) - 40
	if !compact && !m.selecting {
		browserWidth -= 290
	}
	folderCols := max(2, int((browserWidth+10)/182))
	fileCols := max(2, int((browserWidth+12)/164))

	ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Scroll(c.Key("cloud-browser")).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(18, 20, 30).Gap(18).Children(func() {
				if m.message != "" && !m.busy {
					a.cloudBanner(c, p)
				}
				if len(m.items) == 0 && !m.busy {
					ui.Column(c).FillWidth().Center().Padding(48, 24).Gap(10).
						Radius(12).Background(p.card).Border(1, p.border).Children(func() {
						ui.Box(c).Size(42, 42).Center().Radius(10).Background(p.control).Border(1, p.border).Children(func() {
							glyph(c, "i-folder", 19, p.muted)
						})
						label(c, a.t("cloudEmpty"), 13, p.muted)
					})
					return
				}
				if len(folders) == 0 && len(files) == 0 && !m.busy {
					ui.Column(c).FillWidth().Center().Padding(40, 24).Gap(8).
						Radius(12).Background(p.card).Border(1, p.border).Children(func() {
						glyph(c, "i-search", 18, p.faint)
						label(c, a.t("noMatchingImages"), 13, p.muted)
					})
					return
				}
				if len(folders) > 0 {
					ui.Grid(c.Key("cloud-folders")).Columns(min(4, folderCols)).Gap(10).FillWidth().Children(func() {
						for _, folder := range folders {
							name := strings.TrimSuffix(strings.TrimPrefix(folder.key, m.prefix), "/")
							a.cloudFolderCard(c.Key(folder.key), p, folder, name)
						}
					})
				}
				if len(files) > 0 {
					if m.viewMode == "list" {
						ui.Column(c.Key("cloud-files-list")).FillWidth().Radius(10).Border(1, p.border).
							Background(p.card).Clip().Children(func() {
							for i, file := range files {
								name := strings.TrimPrefix(file.key, m.prefix)
								a.cloudFileListRow(c.Key(file.key), p, file, name, i > 0)
							}
						})
					} else {
						ui.Grid(c.Key("cloud-files-grid")).Columns(fileCols).Gap(12).FillWidth().Children(func() {
							for _, file := range files {
								name := strings.TrimPrefix(file.key, m.prefix)
								a.cloudFileCard(c.Key(file.key), p, file, name)
							}
						})
					}
				}
				if len(m.tokens) > 1 || m.next != "" {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.End).Gap(8).Children(func() {
						button(c.Key("previous"), p, a.t("previousPage"), "", false).Disabled(m.busy || len(m.tokens) < 2).
							OnClick(func() { a.loadCloud(m.prefix, m.tokens[:len(m.tokens)-1]) })
						button(c.Key("next"), p, a.t("nextPage"), "", false).Disabled(m.busy || m.next == "").
							OnClick(func() { a.loadCloud(m.prefix, append(append([]string(nil), m.tokens...), m.next)) })
					})
				}
			})
		})
		if !compact && !m.selecting {
			ui.Scroll(c.Key("cloud-inspector")).Width(290).Shrink(0).MinHeight(0).
				BorderWidth(0, 0, 0, 1).BorderColor(p.divider).Children(func() {
				ui.Column(c).FillWidth().Padding(16).Gap(12).Children(func() {
					if hasActive {
						a.cloudInspectorFile(c, p, active)
					} else {
						a.cloudInspectorSummary(c, p, len(folders), len(files))
					}
				})
			})
		}
	})
}

func (a *app) cloudTopBar(c *ui.Context, p palette, compact bool, hosts []provider, hasFiles bool) {
	m := &a.cloud
	ui.Row(c.Key("cloud-toolbar")).FillWidth().MinHeight(52).Shrink(0).AlignItems(ui.Center).Gap(7).Wrap().
		Padding(10, 20).BorderWidth(0, 0, 1, 0).BorderColor(p.divider).Children(func() {
		for _, host := range hosts {
			h := host
			active := m.host == h.id
			bg, ink, border := ui.Transparent, p.muted, p.border
			if active {
				bg, ink, border = p.chip, p.onChip, p.chip
			}
			b := ui.ButtonBase(c.Key("host-"+h.id)).Label(a.providerName(h)).Selected(active).
				Height(26).Padding(0, 10).Radius(13).Center().Border(1, border).
				Disabled(m.busy).Transition(controlMotion)
			if !active && b.Hovered() {
				bg, ink = p.hover, p.text
			}
			b.Background(bg).Children(func() {
				label(c, a.providerName(h), 12, ink).NoWrap()
			}).OnClick(func() {
				if m.host != h.id {
					m.host = h.id
					m.items, m.tokens, m.selected, m.next = nil, nil, nil, ""
					m.activeKey, m.previewKey, m.bitmap, m.selecting = "", "", nil, false
					a.cancelCloudThumbs()
					a.loadCloud("", []string{""})
				}
			})
		}
		ui.Spacer(c)
		searchWidth := float32(176)
		if compact {
			searchWidth = 140
		}
		ui.Row(c).Width(searchWidth).Height(28).Gap(6).AlignItems(ui.Center).
			Padding(0, 8).Radius(c.Theme().Radius).Background(p.control).Children(func() {
			glyph(c, "i-search", 13, p.faint)
			ui.TextInput(c.Key("search-page"), &m.query).Label(a.t("cloudSearch")).
				Placeholder(a.t("cloudSearch")).Height(26).Grow(1).MinWidth(0).
				Padding(0, 2).Border(0, ui.Transparent).Background(ui.Transparent).FontSize(12)
		})
		ui.Row(c.Key("cloud-view-mode")).Gap(2).Padding(2).Radius(7).Background(p.control).Children(func() {
			a.cloudViewToggle(c.Key("view-grid"), p, "i-grid", m.viewMode != "list", func() { m.viewMode = "grid" })
			a.cloudViewToggle(c.Key("view-list"), p, "i-list", m.viewMode == "list", func() { m.viewMode = "list" })
		})
		if !m.selecting {
			button(c.Key("select-mode"), p, a.t("selectImages"), "", false).
				Disabled(m.busy || !hasFiles).
				OnClick(func() {
					m.selecting = true
					m.activeKey = ""
					m.selected = make(map[string]bool)
				})
		}
		button(c.Key("browse"), p, a.t("cloudBrowse"), "", true).Disabled(m.busy).
			OnClick(func() { a.loadCloud(strings.TrimSpace(m.input), []string{""}) })
	})
}

func (a *app) cloudViewToggle(c *ui.Context, p palette, icon string, active bool, onClick func()) {
	bg, ink := ui.Transparent, p.muted
	b := ui.ButtonBase(c).Selected(active).Size(24, 24).Radius(5).Center().Transition(controlMotion)
	if active {
		bg, ink = p.card, p.text
		b.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, .08))
	} else if b.Hovered() {
		bg = p.hover
	}
	b.Background(bg).Children(func() { glyph(c, icon, 13, ink) }).OnClick(onClick)
}

func (a *app) cloudPathBar(c *ui.Context, p palette, compact bool) {
	m := &a.cloud
	host := a.provider(m.host)
	rootLabel := host.bucket
	if rootLabel == "" {
		rootLabel = a.providerName(host)
	}
	crumbs := cloudBreadcrumbs(m.prefix)
	ui.Row(c.Key("cloud-path")).FillWidth().MinHeight(38).Shrink(0).AlignItems(ui.Center).Gap(6).Wrap().
		Padding(5, 20).Background(p.panel).BorderWidth(0, 0, 1, 0).BorderColor(p.divider).Children(func() {
		iconButton(c.Key("up"), a.t("cloudParent"), "i-back", ui.Transparent, p.muted).
			Disabled(m.busy || m.prefix == "").
			OnClick(func() {
				parent := strings.TrimSuffix(m.prefix, "/")
				a.loadCloud(parent[:strings.LastIndex(parent, "/")+1], []string{""})
			})
		a.cloudCrumb(c.Key("crumb-root"), p, rootLabel, len(crumbs) == 0, m.busy, func() {
			a.loadCloud("", []string{""})
		})
		for i, crumb := range crumbs {
			label(c, "/", 12, p.faint)
			isCurrent := i == len(crumbs)-1
			target := crumb.prefix
			a.cloudCrumb(c.Key("crumb-"+target), p, crumb.label, isCurrent, m.busy, func() {
				a.loadCloud(target, []string{""})
			})
		}
		ui.Spacer(c)
		if m.busy {
			label(c, a.t("working"), 11.5, p.muted)
		}
		prefixWidth := float32(168)
		if compact {
			prefixWidth = 132
		}
		ui.Row(c).Width(prefixWidth).Height(24).Gap(5).AlignItems(ui.Center).
			Padding(0, 7).Radius(5).Background(p.control).Children(func() {
			glyph(c, "i-folder", 12, p.faint)
			ui.TextInput(c.Key("cloud-prefix"), &m.input).Label(a.t("cloudPrefix")).
				Placeholder(a.t("cloudPrefix")).Height(22).Grow(1).MinWidth(0).
				Padding(0, 2).Border(0, ui.Transparent).Background(ui.Transparent).FontSize(11.5)
		})
	})
}

func (a *app) cloudCrumb(c *ui.Context, p palette, text string, current, busy bool, onClick func()) {
	if current {
		// Render the active segment as plain text so it stays full-contrast instead of inheriting disabled button opacity.
		ui.Box(c).Height(22).Padding(0, 6).Center().Children(func() {
			label(c, text, 12, p.text).FontWeight(550).MaxLines(1)
		})
		return
	}
	ink := p.muted
	b := ui.ButtonBase(c).Label(text).Height(22).Padding(0, 6).Radius(4).Center().
		Disabled(busy).Transition(controlMotion)
	if b.Hovered() {
		b.Background(p.hover)
		ink = p.text
	}
	b.Children(func() {
		label(c, text, 12, ink).MaxLines(1)
	}).OnClick(onClick)
}

func (a *app) cloudSelectionBar(c *ui.Context, p palette, files []cloudObject) {
	m := &a.cloud
	ui.Row(c.Key("cloud-selection")).FillWidth().Shrink(0).Gap(7).Wrap().AlignItems(ui.Center).
		Padding(7, 20).Background(p.panel).BorderWidth(0, 0, 1, 0).BorderColor(p.divider).Children(func() {
		label(c, a.t("selectedImages", len(m.selected)), 12, p.text).FontWeight(500)
		ui.Spacer(c)
		button(c.Key("select-visible"), p, a.t("selectVisible"), "", false).Disabled(m.busy || len(files) == 0).
			OnClick(func() {
				if m.selected == nil {
					m.selected = make(map[string]bool)
				}
				for _, item := range files {
					m.selected[item.key] = true
				}
			})
		destructive := p
		destructive.card, destructive.text, destructive.border = p.error, p.errorText, p.errorText.Alpha(.3)
		button(c.Key("remove"), destructive, a.t("deleteSelected"), "i-del", false).
			Disabled(m.busy || len(m.selected) == 0).
			OnClick(func() {
				targets := make([]cloudObject, 0, len(m.selected))
				for _, item := range m.items {
					if m.selected[item.key] {
						targets = append(targets, item)
					}
				}
				m.deleteTargets = targets
				m.removeOpen = len(targets) > 0
			})
		button(c.Key("clear-selection"), p, a.t("doneSelecting"), "", false).
			OnClick(func() {
				m.selecting = false
				clear(m.selected)
			})
	})
}

func (a *app) cloudBanner(c *ui.Context, p palette) {
	m := &a.cloud
	bg, border, ink, icon := p.card, p.border, p.text, "i-info"
	if m.isError {
		bg, border, ink, icon = p.error, p.errorText.Alpha(.25), p.errorText, "i-warn"
	}
	ui.Row(c.Key("cloud-banner")).FillWidth().AlignItems(ui.Center).Gap(8).
		Padding(7, 10, 7, 12).Radius(8).Background(bg).Border(1, border).Children(func() {
		glyph(c, icon, 14, ink)
		label(c, m.message, 12, ink).Grow(1).MinWidth(0)
		iconButton(c.Key("dismiss-cloud-msg"), a.t("dismissNotice"), "i-x", ui.Transparent, ink).
			OnClick(func() { m.message, m.isError = "", false })
	})
}

func (a *app) cloudFolderCard(c *ui.Context, p palette, item cloudObject, name string) {
	m := &a.cloud
	b := ui.ButtonBase(c).Label(name).FillWidth().Height(46).Padding(0, 11).Gap(10).
		AlignItems(ui.Center).Justify(ui.Start).Radius(9).Background(p.card).
		Border(1, p.border).Disabled(m.busy).Transition(controlMotion)
	if b.Hovered() {
		b.Background(p.hover).Border(1, p.accent)
	}
	b.Children(func() {
		ui.Box(c).Size(26, 26).Shrink(0).Center().Radius(6).Background(p.control).Children(func() {
			glyph(c, "i-folder", 14, p.muted)
		})
		label(c, name, 12.5, p.text).FontWeight(500).Grow(1).MinWidth(0).MaxLines(1)
		glyph(c, "i-chev-r", 13, p.faint)
	}).OnClick(func() { a.loadCloud(item.key, []string{""}) })
}

func (a *app) cloudToggleFileSelection(item cloudObject) {
	m := &a.cloud
	if m.selecting {
		if m.selected == nil {
			m.selected = make(map[string]bool)
		}
		if m.selected[item.key] {
			delete(m.selected, item.key)
		} else {
			m.selected[item.key] = true
		}
		return
	}
	m.activeKey = item.key
}

func (a *app) cloudFileCard(c *ui.Context, p palette, item cloudObject, name string) {
	m := &a.cloud
	selected := m.activeKey == item.key
	if m.selecting {
		selected = m.selected[item.key]
	}
	borderColor := p.border
	borderW := float32(1)
	if selected {
		borderColor = p.accent
		borderW = 2
	}
	b := ui.ButtonBase(c).Label(name).Selected(selected).FillWidth().Radius(10).Clip().
		Background(p.card).Border(borderW, borderColor).Transition(controlMotion)
	if !selected && b.Hovered() {
		b.Border(1, p.accent.Mix(p.border, .55))
	}
	b.Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			ui.Box(c).FillWidth().Height(110).Background(p.control).Center().Clip().Children(func() {
				thumb := m.thumbs[item.key]
				if m.previewKey == item.key && m.bitmap != nil {
					thumb = m.bitmap
				}
				if thumb != nil {
					ui.Image(c, thumb).Fill().Fit(ui.Cover)
				} else {
					fileIcon := "i-file"
					if isImagePath(name) {
						fileIcon = "i-img"
					}
					glyph(c, fileIcon, 24, p.faint)
				}
				if ext := cloudFileExt(name); ext != "" {
					ui.Box(c).Absolute().Top(7).Left(7).Children(func() {
						tag(c, ext, p.card, p.muted)
					})
				}
				if m.selecting {
					badge := ui.Box(c).Absolute().Top(7).Right(7).Size(20, 20).Center().Radius(5).
						Background(p.card).Border(1, p.border)
					if selected {
						badge.Background(p.accent).Border(1, p.accent).Children(func() {
							glyph(c, "i-ok", 13, p.onAccent)
						})
					}
				}
			})
			ui.Column(c).FillWidth().Padding(8, 10).Gap(2).Children(func() {
				label(c, name, 12.5, p.text).FontWeight(500).MaxLines(1)
				label(c, formatCloudSize(item.size), 11, p.faint).MaxLines(1)
			})
		})
	}).OnClick(func() { a.cloudToggleFileSelection(item) })
}

func (a *app) cloudFileListRow(c *ui.Context, p palette, item cloudObject, name string, divider bool) {
	m := &a.cloud
	selected := m.activeKey == item.key
	if m.selecting {
		selected = m.selected[item.key]
	}
	b := ui.ButtonBase(c).Label(name).Selected(selected).FillWidth().MinHeight(44).
		Padding(7, 14).Gap(10).AlignItems(ui.Center).Justify(ui.Start).Transition(controlMotion)
	if divider {
		b.BorderWidth(1, 0, 0, 0).BorderColor(p.divider)
	}
	if selected {
		b.Background(p.soft.Alpha(.55))
	} else if b.Hovered() {
		b.Background(p.hover)
	}
	b.Children(func() {
		if m.selecting {
			badge := ui.Box(c).Size(17, 17).Shrink(0).Center().Radius(4).Background(p.card).Border(1, p.border)
			if selected {
				badge.Background(p.accent).Border(1, p.accent).Children(func() {
					glyph(c, "i-ok", 11, p.onAccent)
				})
			}
		}
		fileIcon := "i-file"
		if isImagePath(name) {
			fileIcon = "i-img"
		}
		ui.Box(c).Size(28, 28).Shrink(0).Center().Radius(6).Background(p.control).Clip().Children(func() {
			if thumb := m.thumbs[item.key]; thumb != nil {
				ui.Image(c, thumb).Fill().Fit(ui.Cover)
			} else {
				glyph(c, fileIcon, 14, p.muted)
			}
		})
		label(c, name, 12.5, p.text).FontWeight(500).Grow(1).MinWidth(80).MaxLines(1)
		if ext := cloudFileExt(name); ext != "" {
			tag(c, ext, p.control, p.muted)
		}
		ui.Row(c).MinWidth(62).Shrink(0).Justify(ui.End).Children(func() {
			label(c, formatCloudSize(item.size), 11.5, p.faint).NoWrap()
		})
	}).OnClick(func() { a.cloudToggleFileSelection(item) })
}

func (a *app) cloudInspectorFile(c *ui.Context, p palette, item cloudObject) {
	m := &a.cloud
	host := a.provider(m.host)
	name := strings.TrimPrefix(item.key, m.prefix)
	fullRes := m.previewKey == item.key && m.bitmap != nil
	preview := m.thumbs[item.key]
	if fullRes {
		preview = m.bitmap
	}

	if preview != nil {
		ui.ButtonBase(c.Key("inspector-zoom")).Label(a.t("previewFile")).FillWidth().Height(192).
			Radius(9).Background(p.control).Border(1, p.border).Padding(6).Center().Clip().
			Children(func() {
				ui.Image(c, preview).Fill().Fit(ui.Contain)
			}).OnClick(func() {
			if fullRes {
				m.previewName, m.previewOpen = item.key, true
			} else {
				a.openCloudPreview(item.key, true)
			}
		})
	} else {
		ui.Column(c).FillWidth().Height(168).Radius(9).Background(p.control).Border(1, p.border).
			Center().Gap(10).Children(func() {
			fileIcon := "i-file"
			if isImagePath(name) {
				fileIcon = "i-img"
			}
			glyph(c, fileIcon, 28, p.faint)
			button(c.Key("inspector-preview"), p, a.t("previewFile"), "i-eye", false).
				Disabled(m.busy).OnClick(func() { a.openCloudPreview(item.key, false) })
		})
	}

	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			label(c, name, 13.5, p.text).FontWeight(600).MaxLines(2)
			if m.prefix != "" {
				label(c, item.key, 11, p.faint).Font("monospace").MaxLines(1)
			}
		})
		iconButton(c.Key("close-inspector"), a.t("closeDetails"), "i-x", ui.Transparent, p.muted).
			OnClick(func() { m.activeKey = "" })
	})

	rows := [][2]string{{a.t("host"), a.providerName(host)}}
	if host.bucket != "" {
		rows = append(rows, [2]string{a.t("bucket"), host.bucket})
	}
	rows = append(rows, [2]string{a.t("size"), formatCloudSize(item.size)})
	for _, row := range rows {
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			label(c, row[0], 12, p.faint).Width(56).Shrink(0)
			label(c, row[1], 12, p.text).Grow(1).MinWidth(0).MaxLines(1)
		})
	}

	if href, err := providerObjectURL(host, item.key); err == nil {
		ui.Row(c.Key("inspector-url")).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
			label(c, href, 11, p.muted).Font("monospace").Grow(1).MinWidth(0).
				Padding(5, 7).Radius(5).Background(p.control).MaxLines(1)
			copyIcon, copyBg, copyInk := "i-copy", p.card, p.muted
			if a.cloudCopyConfirmed(c, item.key) {
				copyIcon, copyBg, copyInk = "i-ok", p.soft, p.accent
			}
			iconButton(c.Key("inspector-copy-icon"), a.t("copyLink"), copyIcon, copyBg, copyInk).
				Size(26, 26).Border(1, p.border).OnClick(func() { a.cloudCopyLink(c, item.key) })
		})
	}

	copyText, copyIcon := a.t("copyLink"), "i-copy"
	if a.cloudCopyConfirmed(c, item.key) {
		copyText, copyIcon = a.t("copied"), "i-ok"
	}
	button(c.Key("inspector-copy"), p, copyText, copyIcon, true).FillWidth().
		OnClick(func() { a.cloudCopyLink(c, item.key) })

	ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
		button(c.Key("inspector-save"), p, a.t("downloadFile"), "i-exp", false).Grow(1).Disabled(m.busy).
			OnClick(func() { a.downloadCloud(item.key) })
		button(c.Key("inspector-rename"), p, a.t("renameFile"), "i-edit", false).Grow(1).Disabled(m.busy).
			OnClick(func() { m.renameKey, m.renameName, m.renameOpen = item.key, name, true })
	})

	destructive := p
	destructive.card, destructive.text, destructive.border = p.error, p.errorText, p.errorText.Alpha(.3)
	button(c.Key("inspector-delete"), destructive, a.t("delete"), "i-del", false).FillWidth().Disabled(m.busy).
		OnClick(func() {
			m.deleteTargets = []cloudObject{item}
			m.removeOpen = true
		})
}

func (a *app) cloudInspectorSummary(c *ui.Context, p palette, folderCount, fileCount int) {
	m := &a.cloud
	host := a.provider(m.host)
	ui.Column(c).FillWidth().Padding(16, 14).Gap(12).Radius(10).Background(p.card).Border(1, p.border).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			providerLogo(c, p, host, 34)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				label(c, a.providerName(host), 13, p.text).FontWeight(600).MaxLines(1)
				if host.bucket != "" {
					label(c, host.bucket, 11.5, p.faint).MaxLines(1)
				}
			})
		})
		ui.Box(c).FillWidth().Height(1).Background(p.divider)
		if len(m.items) == 0 {
			label(c, a.t("cloudEmpty"), 12, p.muted).LineHeight(1.45)
		} else {
			pathText := "/"
			if m.prefix != "" {
				pathText = "/" + m.prefix
			}
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				label(c, pathText, 11.5, p.muted).Font("monospace").MaxLines(2)
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						glyph(c, "i-folder", 13, p.faint)
						label(c, fmt.Sprintf("%d", folderCount), 12, p.muted)
					})
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						glyph(c, "i-file", 13, p.faint)
						label(c, fmt.Sprintf("%d", fileCount), 12, p.muted)
					})
				})
			})
		}
	})
}

func (a *app) cloudDialogs(c *ui.Context, p palette) {
	m := &a.cloud
	ui.DialogBase(c.Key("cloud-preview"), &m.previewOpen, func(back, panel ui.Element) {
		styleWorkDialog(back, panel, p, 600)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			label(c, filepath.Base(m.previewName), 14, p.text).FontWeight(600).Grow(1).MinWidth(0).MaxLines(1)
			iconButton(c.Key("close-preview"), a.t("doneSelecting"), "i-x", ui.Transparent, p.muted).
				OnClick(func() { m.previewOpen = false })
		})
		if m.bitmap != nil {
			ui.Box(c).FillWidth().Height(360).Radius(8).Background(p.control).Border(1, p.border).
				Padding(8).Center().Clip().Children(func() {
				ui.Image(c, m.bitmap).Fill().Fit(ui.Contain)
			})
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			button(c.Key("preview-copy"), p, a.t("copyLink"), "i-copy", false).
				OnClick(func() { a.cloudCopyLink(c, m.previewName) })
			button(c.Key("preview-save"), p, a.t("downloadFile"), "i-exp", false).Disabled(m.busy).
				OnClick(func() { a.downloadCloud(m.previewName) })
			ui.Spacer(c)
			button(c.Key("close"), p, a.t("doneSelecting"), "", true).
				OnClick(func() { m.previewOpen = false })
		})
	})
	ui.DialogBase(c.Key("cloud-rename"), &m.renameOpen, func(back, panel ui.Element) {
		styleWorkDialog(back, panel, p, 390)
		label(c, a.t("renameFile"), 15, p.text).FontWeight(650)
		label(c, a.t("cloudRenameHint"), 12, p.muted).LineHeight(1.45)
		field(c.Key("name"), p, a.t("name"), "", &m.renameName, false).AutoFocus()
		name := strings.TrimSpace(m.renameName)
		valid := name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\r\n")
		ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
			button(c.Key("cancel"), p, a.t("cancel"), "", false).OnClick(func() { m.renameOpen = false })
			button(c.Key("save"), p, a.t("applyChanges"), "", true).Disabled(!valid).OnClick(func() {
				key := m.renameKey
				newKey := key[:strings.LastIndex(key, "/")+1] + name
				m.renameOpen = false
				if newKey != key {
					a.runCloud(func(ctx context.Context, b cloudBucket) (func(), error) {
						err := b.rename(ctx, key, newKey)
						if err != nil {
							return nil, err
						}
						return func() { a.loadCloud(m.prefix, m.tokens) }, nil
					})
				}
			})
		})
	})
	ui.DialogBase(c.Key("cloud-delete"), &m.removeOpen, func(back, panel ui.Element) {
		styleWorkDialog(back, panel, p, 390)
		ui.Row(c).Gap(11).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Size(34, 34).Shrink(0).Center().Radius(8).Background(p.error).Children(func() {
				glyph(c, "i-del", 17, p.errorText)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				label(c, a.t("cloudRemoveCount", len(m.deleteTargets)), 15, p.text).FontWeight(650)
				label(c, a.t("cloudRemoveHint"), 12, p.muted).LineHeight(1.45)
			})
		})
		ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
			button(c.Key("cancel"), p, a.t("cancel"), "", false).OnClick(func() { m.removeOpen = false })
			destructive := p
			destructive.card, destructive.text, destructive.border = p.error, p.errorText, p.errorText.Alpha(.3)
			button(c.Key("delete"), destructive, a.t("delete"), "", false).OnClick(func() {
				m.removeOpen = false
				items := append([]cloudObject(nil), m.deleteTargets...)
				m.deleteTargets = nil
				a.runCloud(func(ctx context.Context, b cloudBucket) (func(), error) {
					deleted := make(map[string]bool)
					for _, item := range items {
						if b.delete(ctx, item.key, item.etag) == nil {
							deleted[item.key] = true
						}
					}
					return func() {
						m.items = filterCloudItems(m.items, deleted)
						for key := range deleted {
							delete(m.selected, key)
							delete(m.thumbs, key)
							if m.activeKey == key {
								m.activeKey = ""
							}
							if m.previewKey == key {
								m.previewKey, m.bitmap = "", nil
							}
						}
						m.message = a.t("cloudRemoveResult", len(deleted), len(items)-len(deleted))
						m.isError = len(deleted) < len(items)
					}, nil
				})
			})
		})
	})
}

func filterCloudItems(items []cloudObject, deleted map[string]bool) []cloudObject {
	out := items[:0]
	for _, item := range items {
		if !deleted[item.key] {
			out = append(out, item)
		}
	}
	return out
}
