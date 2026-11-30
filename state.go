package main

import (
	"crypto/rand"
	"time"

	"github.com/egoist/mygo/ui"
	"html"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type provider struct {
	id, name, nameKey, short, domain, status string
	backend, endpoint, bucket, region        string
	credentialKey                            string
	qiniuBucket                              string
	rules                                    *imageRules
	custom                                   *customUpload
}

type picture struct {
	name, host, day, key    string
	width, height, kb       int
	mb                      float64
	dead                    bool
	url, asset, savedFormat string
	created                 time.Time
	bitmap                  *ui.Bitmap
	mirrorURL               string
	mirrorFailed            bool
}

type ticket struct {
	picture picture
	format  string
	failed  bool
	pending bool
	source  uploadSource
	problem string
}

func (p picture) isImage() bool {
	return p.width > 0 && p.height > 0 || isImagePath(p.name)
}

type hostForm struct {
	index, kind                          int
	name, access, secret, bucket, domain string
	endpoint, region, backend            string
	problem                              string
	revision                             string
	busy                                 bool
	tested                               bool
	initialName                          string
	ownRules, advanced                   bool
	rules                                savedRules
	custom                               customUpload
	headers, fields                      string
	r2Token                              string
	qiniuBucket                          string
}

type state struct {
	strip, watermark                          bool
	completionKey                             string
	page, host, format, filter, query, status string
	locale, statusDetail                      string
	checkedLinks, brokenLinks                 int
	providers                                 []provider
	images                                    []picture
	tickets                                   []ticket
	tasks                                     []uploadTask
	selected                                  string

	formatImage, maxSide, pattern, watermarkText, theme        string
	quality                                                    float64
	captureKey, pasteKey, panelKey, recording                  string
	autoCopy, notify, watch, startup, closeToTray, showTaskbar bool
	queuePaused, apiEnabled                                    bool
	queueDelay, queueRetries                                   int
	mirrorHost                                                 string
	rotate                                                     int
	linkTemplate                                               string
	syncEndpoint, syncUsername                                 string

	watermarkPosition               string
	watermarkSize, watermarkOpacity int
	editOpen                        bool
	edit                            hostForm
}

var formats = []string{"URL", "Markdown", "HTML", "BBCode", "Custom"}

var providerTypes = []provider{
	{id: "s3", nameKey: "s3Compatible", short: "S3"},
	{id: "r2", name: "Cloudflare R2", short: "R2"},
	{id: "gh", name: "GitHub", short: "GH"},
	{id: "oss", nameKey: "alibabaOSS", short: "OSS"},
	{id: "cos", nameKey: "tencentCOS", short: "COS"},
	{id: "qn", nameKey: "qiniu", short: "QN"},
	{id: "up", nameKey: "upyun", short: "UP"},
	{id: "see", nameKey: "formerlySMMS", short: "SE"},
	{id: "imgur", name: "Imgur", short: "IM"},
	{id: "minio", name: "MinIO", short: "S3"},
	{id: "dav", name: "WebDAV / SFTP", short: "DAV"},
	{id: "http", nameKey: "customHTTP", short: "API"},
	{id: "local", nameKey: "localHost", short: "L"},
	{id: "alist", name: "AList", short: "AL"},
	{id: "lsky", name: "Lsky Pro", short: "LP"},
	{id: "obs", nameKey: "huaweiOBS", short: "OBS"},
	{id: "cloudinary", name: "Cloudinary", short: "CL"},
	{id: "imgbb", name: "ImgBB", short: "BB"},
	{id: "imagekit", name: "ImageKit", short: "IK"},
	{id: "cloudflareimages", name: "Cloudflare Images", short: "CF"},
	{id: "uploadcare", name: "Uploadcare", short: "UC"},
	{id: "chevereto", name: "Chevereto", short: "CH"},
}

func newState() state {
	s := state{
		page: "upload", format: "Markdown", filter: "all",
		strip:       true,
		formatImage: "WebP", maxSide: "2560 px", pattern: "img/{yyyy}/{mm}/{hash6}",
		watermarkText: "PicFlow", quality: 82, theme: "light",
		captureKey: "Ctrl+Shift+U", pasteKey: "Ctrl+Shift+V", panelKey: "Ctrl+Shift+T",
		autoCopy: true, notify: true, closeToTray: true, showTaskbar: true,
	}
	if runtime.GOOS == "darwin" {
		s.captureKey, s.pasteKey, s.panelKey = "Cmd+Shift+U", "Cmd+Shift+V", "Cmd+Shift+T"
	}
	return s
}

func (s *state) navigate(page string) {
	s.page = page
}

func (s *state) provider(id string) provider {
	for _, p := range s.providers {
		if p.id == id {
			return p
		}
	}
	return provider{id: id, nameKey: "noHost"}
}

func (s *state) visiblePictures() []picture {
	query := strings.ToLower(strings.TrimSpace(s.query))
	var visible []picture
	for _, pic := range s.images {
		if s.filter != "all" && pic.host != s.filter {
			continue
		}
		haystack := strings.ToLower(pic.name + " " + s.link(pic, "URL") + " " + s.pictureDay(pic))
		if strings.Contains(haystack, query) || strings.Contains(strings.ToLower(s.dateLabel(s.pictureDay(pic))), query) {
			visible = append(visible, pic)
		}
	}
	return visible
}

func (s *state) picture(key string) (picture, bool) {
	i := slices.IndexFunc(s.images, func(pic picture) bool { return pic.key == key })
	if i < 0 {
		return picture{}, false
	}
	return s.images[i], true
}

func (s *state) link(pic picture, format string) string {
	url := pic.url
	if url == "" {
		return ""
	}
	name := strings.TrimSuffix(pic.name, filepath.Ext(pic.name))
	switch format {
	case "Markdown":
		alt := strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`).Replace(name)
		markup := "[" + alt + "](" + strings.NewReplacer("(", "%28", ")", "%29").Replace(url) + ")"
		if pic.isImage() {
			return "!" + markup
		}
		return markup
	case "HTML":
		if pic.isImage() {
			return `<img src="` + html.EscapeString(url) + `" alt="` + html.EscapeString(name) + `">`
		}
		return `<a href="` + html.EscapeString(url) + `">` + html.EscapeString(name) + `</a>`
	case "BBCode":
		if pic.isImage() {
			return "[img]" + url + "[/img]"
		}
		escaped := strings.NewReplacer("[", "%5B", "]", "%5D").Replace(url)
		text := strings.NewReplacer("[", "&#91;", "]", "&#93;").Replace(name)
		return "[url=" + escaped + "]" + text + "[/url]"
	case "Custom":
		if s.linkTemplate == "" {
			return url
		}
		ext := strings.TrimPrefix(filepath.Ext(pic.name), ".")
		return strings.NewReplacer("$url", url, "$fileName", name, "$extName", ext).Replace(s.linkTemplate)
	default:
		return url
	}
}

func (s *state) beginEdit(index, kind int) {
	s.edit = hostForm{index: index, kind: kind, revision: rand.Text(), rules: saveRules(s.rulesForUpload())}
	if index >= 0 {
		p := s.providers[index]
		s.edit.name, s.edit.domain = s.providerName(p), p.domain
		s.edit.endpoint, s.edit.bucket, s.edit.region, s.edit.backend = p.endpoint, p.bucket, p.region, p.backend
		s.edit.qiniuBucket = p.qiniuBucket
		if p.rules != nil {
			s.edit.ownRules = true
			s.edit.rules = saveRules(*p.rules)
		}
		if p.custom != nil {
			s.edit.advanced, s.edit.custom = true, *p.custom
		}
	} else {
		s.edit.name = s.providerName(providerTypes[kind])
		s.edit.backend = providerTypes[kind].id
	}
	s.edit.initialName = s.edit.name
	s.editOpen = true
}

func (s *state) closeEdit() {
	s.editOpen = false
	s.edit = hostForm{}
}

func (s *state) todayCount() int {
	count := 0
	for _, pic := range s.images {
		if s.pictureDay(pic) == "今天" {
			count++
		}
	}
	return count
}

func (s *state) pictureDay(pic picture) string {
	if pic.created.IsZero() {
		return pic.day
	}
	now := time.Now()
	date := pic.created.In(now.Location()).Format(time.DateOnly)
	switch date {
	case now.Format(time.DateOnly):
		return "今天"
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return "昨天"
	default:
		return date
	}
}
