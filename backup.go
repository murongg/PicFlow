package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/scrypt"
)

const backupMagic = "PicFlow backup v1\n"
const maxBackupBytes = 48 << 20

type profileBundle struct {
	Library library
	Secrets map[string][4]string
	Native  bool
	Skipped int `json:"-"`
}

type backupState struct {
	open, busy, confirm, restoreSettings bool
	password, remotePassword, message    string
	data                                 profileBundle
}

func credentialWire(cred credentials) [4]string {
	return [4]string{cred.access, cred.secret, cred.headers, cred.fields}
}

func readBackupBytes(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBackupBytes+1))
	if len(data) > maxBackupBytes {
		return nil, errors.New("backup exceeds size limit")
	}
	return data, err
}

func backupAEAD(password string, salt []byte) (cipher.AEAD, error) {
	key, err := scrypt.Key([]byte(password), salt, 1<<16, 8, 1, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func sealBackup(data profileBundle, password string) ([]byte, error) {
	if len(strings.TrimSpace(password)) < 8 {
		return nil, errors.New("backup passphrase is too short")
	}
	plain, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if len(plain) > maxBackupBytes-256 {
		return nil, errors.New("backup exceeds size limit")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	cipher, err := backupAEAD(password, salt)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	header := append([]byte(backupMagic), salt...)
	header = append(header, nonce...)
	return cipher.Seal(header, nonce, plain, header), nil
}

func openBackup(data []byte, password string) (profileBundle, error) {
	var bundle profileBundle
	if !bytes.HasPrefix(data, []byte(backupMagic)) || len(data) < len(backupMagic)+16+12+16 || len(data) > maxBackupBytes {
		return bundle, errors.New("invalid PicFlow backup")
	}
	saltEnd := len(backupMagic) + 16
	cipher, err := backupAEAD(password, data[len(backupMagic):saltEnd])
	if err != nil {
		return bundle, err
	}
	nonceEnd := saltEnd + cipher.NonceSize()
	plain, err := cipher.Open(nil, data[saltEnd:nonceEnd], data[nonceEnd:], data[:nonceEnd])
	if err != nil {
		return bundle, err
	}
	if err := json.Unmarshal(plain, &bundle); err != nil {
		return bundle, err
	}
	if bundle.Library.Version != 1 {
		return profileBundle{}, errors.New("unsupported PicFlow backup version")
	}
	return bundle, nil
}

func backupSnapshot(data library) (profileBundle, error) {
	bundle := profileBundle{Library: data, Native: true, Secrets: make(map[string][4]string)}
	bundle.Library.Tasks = nil
	bundle.Library.Settings.APIEnabled = false
	bundle.Library.Settings.SyncEndpoint, bundle.Library.Settings.SyncUsername = "", ""
	for i := range bundle.Library.Hosts {
		host := &bundle.Library.Hosts[i]
		if host.CredentialKey == "" {
			continue
		}
		cred, err := loadCredentials(host.CredentialKey)
		if err != nil {
			return profileBundle{}, err
		}
		bundle.Secrets[host.ID] = credentialWire(cred)
		host.CredentialKey = ""
	}
	return bundle, nil
}

func syncBackup(ctx context.Context, client *http.Client, endpoint, user, password string, data []byte) ([]byte, error) {
	u, err := httpAddress(endpoint)
	if err != nil {
		return nil, err
	}
	method := http.MethodGet
	if data != nil {
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if user != "" {
		req.SetBasicAuth(user, password)
	}
	if data != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, remoteStatus(res.StatusCode)
	}
	if method == http.MethodGet {
		return readBackupBytes(res.Body)
	}
	return nil, nil
}

func (a *app) exportBackup(remote bool) {
	if a.backup.busy {
		return
	}
	target := ""
	if !remote {
		var err error
		target, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Title: a.t("exportBackup"), Parent: a.window, DefaultPath: "PicFlow.pfb"})
		if err != nil || target == "" {
			return
		}
	}
	data := librarySnapshot(a.state)
	password, remotePassword := a.backup.password, a.backup.remotePassword
	endpoint, username := a.syncEndpoint, a.syncUsername
	a.backup.busy, a.backup.message = true, ""
	a.redraw()
	go func() {
		bundle, err := backupSnapshot(data)
		if err == nil {
			var encrypted []byte
			encrypted, err = sealBackup(bundle, password)
			if err == nil {
				if remote {
					ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
					_, err = syncBackup(ctx, providerClient, endpoint, username, remotePassword, encrypted)
					cancel()
				} else {
					err = atomicWrite(target, encrypted)
				}
			}
		}
		mygo.RunOnMain(func() {
			a.backup.busy = false
			if err != nil {
				a.backup.message = a.t("backupFailed")
			} else {
				a.backup.message = a.t("backupComplete")
				a.persistSoon()
			}
			a.redraw()
		})
	}()
}

func (a *app) readBackup(remote, legacy bool) {
	if a.backup.busy {
		return
	}
	var paths []string
	if !remote {
		var err error
		paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: a.t("importBackup"), Parent: a.window, Multiple: legacy,
			Filters: []mygo.FileFilter{{Name: "PicFlow / PicGo / PicList", Extensions: []string{"pfb", "json", "db"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
	}
	password, remotePassword := a.backup.password, a.backup.remotePassword
	endpoint, username := a.syncEndpoint, a.syncUsername
	a.backup.busy, a.backup.message = true, ""
	a.backup.data = profileBundle{}
	a.redraw()
	go func() {
		var data profileBundle
		var err error
		if remote {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			raw, readErr := syncBackup(ctx, providerClient, endpoint, username, remotePassword, nil)
			cancel()
			if readErr == nil {
				data, readErr = openBackup(raw, password)
			}
			err = readErr
		} else {
			data, err = readBackupFiles(paths, password, legacy)
		}
		mygo.RunOnMain(func() {
			a.backup.busy = false
			if err != nil {
				a.backup.message = a.t("backupFailed")
			} else {
				a.backup.data, a.backup.restoreSettings = data, data.Native && !remote
				a.persistSoon()
			}
			a.redraw()
		})
	}()
}

func readBackupFiles(paths []string, password string, legacy bool) (profileBundle, error) {
	data := profileBundle{Library: library{Version: 1}, Secrets: make(map[string][4]string)}
	for _, pathname := range paths {
		reader, err := os.Open(pathname)
		if err != nil {
			return profileBundle{}, err
		}
		raw, err := readBackupBytes(reader)
		reader.Close()
		if err != nil {
			return profileBundle{}, err
		}
		if !legacy {
			return openBackup(raw, password)
		}
		batch, err := readLegacyLibrary(raw)
		if err != nil {
			return profileBundle{}, err
		}
		data.Library.Hosts = append(data.Library.Hosts, batch.Library.Hosts...)
		data.Library.Images = append(data.Library.Images, batch.Library.Images...)
		if batch.Library.Settings.Host != "" {
			data.Library.Settings.Host = batch.Library.Settings.Host
		}
		for key, value := range batch.Secrets {
			data.Secrets[key] = value
		}
		data.Skipped += batch.Skipped
	}
	return data, nil
}

func (a *app) commitBackup() {
	if a.store == nil || a.backup.busy {
		return
	}
	bundle, replace := a.backup.data, a.backup.restoreSettings
	a.backup.busy, a.backup.message = true, ""
	a.redraw()
	go func() {
		var hosts []provider
		created := make(map[string]bool)
		seen := make(map[string]bool)
		var err error
		for _, saved := range bundle.Library.Hosts {
			if !safeRecordKey(saved.ID) || seen[saved.ID] {
				bundle.Skipped++
				continue
			}
			seen[saved.ID] = true
			p := saved.provider()
			secret := bundle.Secrets[p.id]
			cred := credentials{access: secret[0], secret: secret[1], headers: secret[2], fields: secret[3]}
			if validateHost(p, cred) != nil {
				bundle.Skipped++
				continue
			}
			p.credentialKey = ""
			if cred != (credentials{}) {
				raw, _ := json.Marshal(secret)
				p.credentialKey = "host-" + rand.Text()
				if err = mygo.Secrets.Set(p.credentialKey, raw); err != nil {
					break
				}
				created[p.credentialKey] = true
			}
			hosts = append(hosts, p)
		}
		mygo.RunOnMain(func() {
			a.backup.busy = false
			if err == nil {
				err = a.mergeBackup(bundle, hosts, replace)
			}
			if err != nil {
				for key := range created {
					a.deleteSecret(key)
				}
				a.backup.message = a.t("backupFailed")
			} else {
				a.backup.data = profileBundle{}
				a.backup.message = a.t("backupComplete")
				if bundle.Skipped > 0 {
					a.backup.message = a.t("backupSkipped", bundle.Skipped)
				}
			}
			a.redraw()
		})
	}()
}

func (a *app) mergeBackup(bundle profileBundle, hosts []provider, replace bool) error {
	next := a.state
	next.providers, next.images = slices.Clone(next.providers), slices.Clone(next.images)
	var retired []string
	for _, host := range hosts {
		index := slices.IndexFunc(next.providers, func(p provider) bool { return p.id == host.id })
		if index < 0 {
			next.providers = append(next.providers, host)
		} else {
			if key := next.providers[index].credentialKey; key != "" {
				retired = append(retired, key)
			}
			next.providers[index] = host
		}
	}
	if replace {
		next.restorePreferences(bundle.Library.Settings)
	}
	if next.provider(next.host).backend == "" && len(next.providers) > 0 {
		next.host = bundle.Library.Settings.Host
		if next.provider(next.host).backend == "" {
			next.host = next.providers[0].id
		}
	}
	byURL, byID := make(map[string]string), make(map[string]int)
	for i, pic := range next.images {
		byURL[pic.url], byID[pic.key] = pic.key, i
	}
	for _, rec := range bundle.Library.Images {
		if existing := byURL[rec.URL]; existing != "" && existing != rec.ID {
			continue
		}
		if next.provider(rec.Host).backend == "" {
			for _, host := range next.providers {
				if host.backend == rec.Host || importedBackend(rec.Host) == host.backend || host.name == rec.Host {
					rec.Host = host.id
					break
				}
			}
		}
		pic, err := a.store.loadPicture(rec)
		if err != nil {
			continue
		}
		if i, found := byID[pic.key]; found {
			delete(byURL, next.images[i].url)
			next.images[i] = pic
		} else {
			byID[pic.key] = len(next.images)
			next.images = append(next.images, pic)
		}
		byURL[pic.url] = pic.key
	}
	// Stable ordering keeps undated legacy records in their source order.
	slices.SortStableFunc(next.images, func(a, b picture) int { return b.created.Compare(a.created) })
	if err := a.store.save(next); err != nil {
		return err
	}
	a.state = next
	a.retiredSecrets = append(a.retiredSecrets, retired...)
	a.clearRetiredSecrets()
	a.tickets = nil
	for _, pic := range a.images[:min(20, len(a.images))] {
		a.tickets = append(a.tickets, ticket{picture: pic, format: firstText(pic.savedFormat, a.format)})
	}
	a.restoreQueue()
	if replace {
		a.updateSystemAppearance()
		a.updateClipboardWatch()
		a.updateTaskbar()
		a.bindShortcut("capture", a.captureKey)
		a.bindShortcut("paste", a.pasteKey)
		a.bindShortcut("tray", a.panelKey)
	}
	return nil
}

func (s *state) restorePreferences(p preferences) {
	s.host, s.format, s.formatImage, s.maxSide = p.Host, p.Format, p.ImageFormat, p.MaxSide
	s.pattern, s.watermarkText, s.theme, s.quality = p.Pattern, p.WatermarkText, p.Theme, p.Quality
	s.captureKey, s.pasteKey, s.panelKey = p.CaptureKey, p.PasteKey, p.PanelKey
	s.strip, s.watermark, s.autoCopy, s.notify = p.Strip, p.Watermark, p.AutoCopy, p.Notify
	s.watch, s.closeToTray, s.showTaskbar = p.Watch, p.CloseToTray, p.ShowTaskbar
	s.queueDelay, s.queueRetries = min(300, max(0, p.QueueDelay)), min(5, max(0, p.QueueRetries))
	s.mirrorHost, s.rotate, s.linkTemplate = p.MirrorHost, p.Rotate, p.LinkTemplate
	s.watermarkPosition, s.watermarkSize, s.watermarkOpacity = p.WatermarkPosition, p.WatermarkSize, p.WatermarkOpacity
}

func (a *app) backupDialog(c *ui.Context, p palette) {
	b := &a.backup
	if !b.open {
		if !b.busy {
			*b = backupState{}
		}
		return
	}
	ui.DialogBase(c.Key("backup"), &b.open, func(back, panel ui.Element) {
		styleWorkDialog(back, panel, p, 540)
		label(c, a.t("backupSync"), 15, p.text).Bold()
		label(c, a.t("backupHint"), 12, p.muted)
		ui.Scroll(c).FillWidth().MinHeight(0).MaxHeight(360).Children(func() {
			ui.Column(c).FillWidth().Gap(10).Padding(2).Children(func() {
				field(c.Key("passphrase"), p, a.t("backupPassword"), a.t("backupPasswordHint"), &b.password, true).Disabled(b.busy)
				valid := len(strings.TrimSpace(b.password)) >= 8
				ui.Row(c).Gap(8).Wrap().Children(func() {
					button(c.Key("export"), p, a.t("exportBackup"), "", false).Disabled(b.busy || !valid).OnClick(func() { a.exportBackup(false) })
					button(c.Key("import"), p, a.t("importBackup"), "", false).Disabled(b.busy || !valid).OnClick(func() { a.readBackup(false, false) })
					button(c.Key("legacy"), p, a.t("importLegacy"), "", false).Disabled(b.busy).OnClick(func() { a.readBackup(false, true) })
				})
				field(c.Key("endpoint"), p, a.t("syncEndpoint"), "https://example.test/dav/PicFlow.pfb", &a.syncEndpoint, false).
					Disabled(b.busy).OnChange(a.persistSoon)
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.Column(c.Key("user")).Grow(1).MinWidth(0).Children(func() {
						field(c, p, a.t("username"), "", &a.syncUsername, false).Disabled(b.busy).OnChange(a.persistSoon)
					})
					ui.Column(c.Key("remote-password")).Grow(1).MinWidth(0).Children(func() {
						field(c, p, a.t("password"), "", &b.remotePassword, true).Disabled(b.busy)
					})
				})
				_, endpointErr := httpAddress(a.syncEndpoint)
				ui.Row(c).Gap(8).Wrap().Children(func() {
					button(c.Key("pull"), p, a.t("syncPull"), "", false).Disabled(b.busy || !valid || endpointErr != nil).
						OnClick(func() { b.confirm = false; a.readBackup(true, false) })
					button(c.Key("push"), p, a.t("syncPush"), "", false).Disabled(b.busy || !valid || endpointErr != nil).
						OnClick(func() { b.confirm = true })
					if b.confirm {
						button(c.Key("confirm-push"), p, a.t("syncOverwrite"), "", true).Disabled(b.busy || !valid || endpointErr != nil).
							OnClick(func() { b.confirm = false; a.exportBackup(true) })
					}
				})
			})
		})
		if b.busy {
			label(c, a.t("working"), 12, p.muted)
		} else if b.message != "" {
			label(c, b.message, 12, p.muted)
		}
		if b.data.Library.Version == 1 && !b.busy {
			label(c, a.t("importPreview", len(b.data.Library.Hosts), len(b.data.Library.Images)), 12, p.muted)
			if b.data.Skipped > 0 {
				label(c, a.t("backupSkipped", b.data.Skipped), 12, p.warnText)
			}
			if b.data.Native {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Switch(c, &b.restoreSettings).Size(32, 19).Label(a.t("restorePreferences"))
					label(c, a.t("restorePreferences"), 12, p.text)
				})
			}
		}
		ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
			button(c.Key("close"), p, a.t("doneSelecting"), "", false).Disabled(b.busy).OnClick(func() { b.open = false })
			if b.data.Library.Version == 1 && !b.busy {
				button(c.Key("apply"), p, a.t("applyChanges"), "", true).OnClick(a.commitBackup)
			}
		})
	})
}
