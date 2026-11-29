package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type localStore struct{ dir string }

type library struct {
	Version  int
	Settings preferences
	Hosts    []savedHost
	Images   []savedImage
	Tasks    []savedTask `json:",omitempty"`
}

type preferences struct {
	Host, Format, ImageFormat, MaxSide, Pattern, WatermarkText, Theme   string
	CaptureKey, PasteKey, PanelKey                                      string
	Quality                                                             float64
	Strip, Watermark, AutoCopy, Notify, Watch, CloseToTray, ShowTaskbar bool
	QueuePaused, APIEnabled                                             bool
	QueueDelay, QueueRetries                                            int
	MirrorHost                                                          string
	Rotate                                                              int
	LinkTemplate                                                        string
	SyncEndpoint, SyncUsername                                          string
	WatermarkPosition                                                   string
	WatermarkSize, WatermarkOpacity                                     int
}

type savedHost struct {
	ID, Name, NameKey, Short, Domain, Status, Backend, Endpoint, Bucket, Region, CredentialKey string
	QiniuBucket                                                                                string        `json:",omitempty"`
	Rules                                                                                      *savedRules   `json:",omitempty"`
	Custom                                                                                     *customUpload `json:",omitempty"`
}

type savedImage struct {
	ID, Name, Host, URL, Format string
	Created                     time.Time
	Width, Height, KB           int
	MB                          float64
	Dead                        bool
	MirrorURL                   string `json:",omitempty"`
	MirrorFailed                bool   `json:",omitempty"`
}

func librarySnapshot(s state) library {
	data := library{
		Version: 1,
		Settings: preferences{
			Host: s.host, Format: s.format, ImageFormat: s.formatImage, MaxSide: s.maxSide, Pattern: s.pattern,
			WatermarkText: s.watermarkText, Theme: s.theme, Quality: s.quality,
			CaptureKey: s.captureKey, PasteKey: s.pasteKey, PanelKey: s.panelKey,
			Strip: s.strip, Watermark: s.watermark, AutoCopy: s.autoCopy, Notify: s.notify,
			Watch: s.watch, CloseToTray: s.closeToTray, ShowTaskbar: s.showTaskbar,
			QueuePaused: s.queuePaused, QueueDelay: s.queueDelay, QueueRetries: s.queueRetries, APIEnabled: s.apiEnabled,
			MirrorHost: s.mirrorHost, Rotate: s.rotate,
			LinkTemplate: s.linkTemplate, SyncEndpoint: s.syncEndpoint, SyncUsername: s.syncUsername,
			WatermarkPosition: s.watermarkPosition, WatermarkSize: s.watermarkSize, WatermarkOpacity: s.watermarkOpacity,
		},
	}
	for _, p := range s.providers {
		data.Hosts = append(data.Hosts, saveProvider(p))
	}
	for _, task := range s.tasks {
		data.Tasks = append(data.Tasks, saveTask(task))
	}
	for _, p := range s.images {
		if p.url != "" {
			data.Images = append(data.Images, savePicture(p))
		}
	}
	return data
}

func (store localStore) save(s state) error {
	encoded, err := json.MarshalIndent(librarySnapshot(s), "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(store.dir, "library.json"), encoded)
}

func (store localStore) load() (state, error) {
	s := newState()
	raw, err := os.ReadFile(filepath.Join(store.dir, "library.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	data := library{Settings: preferences{
		Format: s.format, ImageFormat: s.formatImage, MaxSide: s.maxSide, Pattern: s.pattern, WatermarkText: s.watermarkText,
		Theme: s.theme, Quality: s.quality, CaptureKey: s.captureKey, PasteKey: s.pasteKey, PanelKey: s.panelKey,
		Strip: s.strip, AutoCopy: s.autoCopy, Notify: s.notify, CloseToTray: s.closeToTray, ShowTaskbar: s.showTaskbar,
	}}
	if err := json.Unmarshal(raw, &data); err != nil {
		return s, err
	}
	if data.Version != 1 {
		return s, fmt.Errorf("unsupported library version %d", data.Version)
	}
	prefs := data.Settings
	s.host, s.format, s.formatImage, s.maxSide = prefs.Host, prefs.Format, prefs.ImageFormat, prefs.MaxSide
	s.pattern, s.watermarkText, s.theme, s.quality = prefs.Pattern, prefs.WatermarkText, prefs.Theme, prefs.Quality
	s.captureKey, s.pasteKey, s.panelKey = prefs.CaptureKey, prefs.PasteKey, prefs.PanelKey
	s.strip, s.watermark, s.autoCopy, s.notify = prefs.Strip, prefs.Watermark, prefs.AutoCopy, prefs.Notify
	s.watch, s.closeToTray, s.showTaskbar = prefs.Watch, prefs.CloseToTray, prefs.ShowTaskbar
	s.queuePaused, s.apiEnabled = prefs.QueuePaused, prefs.APIEnabled
	s.queueDelay, s.queueRetries = min(300, max(0, prefs.QueueDelay)), min(5, max(0, prefs.QueueRetries))
	s.mirrorHost, s.rotate = prefs.MirrorHost, prefs.Rotate
	s.linkTemplate = prefs.LinkTemplate
	s.syncEndpoint, s.syncUsername = prefs.SyncEndpoint, prefs.SyncUsername
	s.watermarkPosition, s.watermarkSize, s.watermarkOpacity = prefs.WatermarkPosition, prefs.WatermarkSize, prefs.WatermarkOpacity
	for _, p := range data.Hosts {
		s.providers = append(s.providers, p.provider())
	}
	for _, job := range data.Tasks {
		if !safeRecordKey(job.ID) || job.Name == "" {
			return newState(), errors.New("invalid upload task")
		}
		s.tasks = append(s.tasks, store.restoreTask(job))
	}
	for _, rec := range data.Images {
		p, err := store.loadPicture(rec)
		if err != nil {
			return newState(), err
		}
		s.images = append(s.images, p)
		if len(s.tickets) < 20 {
			format := p.savedFormat
			if format == "" {
				format = s.format
			}
			s.tickets = append(s.tickets, ticket{picture: p, format: format})
		}
	}
	return s, nil
}

func saveProvider(p provider) savedHost {
	saved := savedHost{ID: p.id, Name: p.name, NameKey: p.nameKey, Short: p.short, Domain: p.domain, Status: p.status,
		Backend: p.backend, Endpoint: p.endpoint, Bucket: p.bucket, Region: p.region, CredentialKey: p.credentialKey,
		QiniuBucket: p.qiniuBucket, Custom: p.custom}
	if p.rules != nil {
		rules := saveRules(*p.rules)
		saved.Rules = &rules
	}
	return saved
}

func (p savedHost) provider() provider {
	host := provider{id: p.ID, name: p.Name, nameKey: p.NameKey, short: p.Short, domain: p.Domain, status: p.Status,
		backend: p.Backend, endpoint: p.Endpoint, bucket: p.Bucket, region: p.Region, credentialKey: p.CredentialKey,
		qiniuBucket: p.QiniuBucket, custom: p.Custom}
	if p.Rules != nil {
		rules := p.Rules.rules()
		host.rules = &rules
	}
	return host
}

func savePicture(p picture) savedImage {
	return savedImage{ID: p.key, Name: p.name, Host: p.host, URL: p.url, Format: p.savedFormat, Created: p.created,
		Width: p.width, Height: p.height, KB: p.kb, MB: p.mb, Dead: p.dead, MirrorURL: p.mirrorURL, MirrorFailed: p.mirrorFailed}
}

func (store localStore) loadPicture(rec savedImage) (picture, error) {
	if !safeRecordKey(rec.ID) {
		return picture{}, errors.New("invalid image record id")
	}
	href, err := recordAddress(rec.URL)
	if err != nil {
		return picture{}, err
	}
	mirror, _ := recordAddress(rec.MirrorURL)
	p := picture{key: rec.ID, name: rec.Name, host: rec.Host, url: href, savedFormat: rec.Format,
		created: rec.Created, width: rec.Width, height: rec.Height, kb: rec.KB, mb: rec.MB, dead: rec.Dead,
		mirrorURL: mirror, mirrorFailed: rec.MirrorFailed}
	if _, err := os.Stat(store.mediaPath(rec.ID)); err == nil {
		p.asset = store.mediaPath(rec.ID)
	}
	if data, err := os.ReadFile(store.thumbPath(rec.ID)); err == nil {
		p.bitmap, _ = ui.DecodeBitmap(data)
	}
	return p, nil
}

func safeRecordKey(key string) bool {
	return key != "" && strings.IndexFunc(key, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '-' || r == '_')
	}) < 0
}

func (store localStore) mediaPath(id string) string {
	return filepath.Join(store.dir, "media", id+".source")
}
func (store localStore) thumbPath(id string) string {
	return filepath.Join(store.dir, "media", id+".png")
}

func atomicWrite(dest string, data []byte) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".picflow-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), dest)
}
