package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// Keep the read-only R2 token last so existing vault entries and backups
// still decode with the same upload credentials.
type credentialRecord [5]string

func credentialWire(cred credentials) credentialRecord {
	return credentialRecord{cred.access, cred.secret, cred.headers, cred.fields, cred.r2Token}
}

func (wire credentialRecord) credentials() credentials {
	return credentials{access: wire[0], secret: wire[1], headers: wire[2], fields: wire[3], r2Token: wire[4]}
}

func loadCredentials(key string) (credentials, error) {
	if key == "" {
		return credentials{}, nil
	}
	raw, err := mygo.Secrets.Get(key)
	if err != nil {
		return credentials{}, err
	}
	var wire credentialRecord
	if err := json.Unmarshal(raw, &wire); err != nil {
		return credentials{}, err
	}
	return wire.credentials(), nil
}

func (a *app) beginHostEdit(index, kind int) {
	a.openHostEditor(index, kind, false)
}

func (a *app) openHostEditor(index, kind int, duplicate bool) {
	a.beginEdit(index, kind)
	if duplicate {
		a.edit.index, a.edit.kind = -1, providerKind(a.providers[index].backend)
		a.edit.name += " " + a.t("copySuffix")
	}
	if index < 0 || a.providers[index].credentialKey == "" {
		return
	}
	key, revision := a.providers[index].credentialKey, a.edit.revision
	a.edit.busy = true
	go func() {
		cred, err := loadCredentials(key)
		mygo.RunOnMain(func() {
			if a.edit.revision != revision {
				return
			}
			a.edit.busy = false
			if err != nil {
				a.edit.problem = a.t("credentialUnavailable")
			} else {
				a.edit.access, a.edit.secret = cred.access, cred.secret
				a.edit.headers, a.edit.fields = cred.headers, cred.fields
				a.edit.r2Token = cred.r2Token
			}
			a.redraw()
		})
	}()
}

func (a *app) candidateHost() (provider, credentials, error) {
	f := a.edit
	p := providerTypes[f.kind]
	if f.index >= 0 {
		p = a.providers[f.index]
	} else {
		p.id = f.backend + "-" + rand.Text()
	}
	name := strings.TrimSpace(f.name)
	if name != f.initialName {
		p.name, p.nameKey = name, ""
	}
	p.backend, p.endpoint, p.bucket = f.backend, strings.TrimSpace(f.endpoint), strings.TrimSpace(f.bucket)
	p.region, p.domain = strings.TrimSpace(f.region), strings.TrimSpace(f.domain)
	cred := credentials{access: strings.TrimSpace(f.access), secret: f.secret}
	if f.backend == "r2" {
		cred.r2Token = strings.TrimSpace(f.r2Token)
	}
	if f.backend == "qn" {
		p.qiniuBucket = strings.TrimSpace(f.qiniuBucket)
	}
	p.rules, p.custom = nil, nil
	if f.ownRules {
		rules := f.rules.rules()
		p.rules = &rules
	}
	if f.backend == "http" && f.advanced {
		custom := f.custom
		if custom.Method == "" {
			custom.Method = "POST"
		}
		p.custom = &custom
		cred.headers, cred.fields = strings.TrimSpace(f.headers), strings.TrimSpace(f.fields)
	}
	if name == "" {
		return p, cred, errHostConfig
	}
	return p, cred, validateHost(p, cred)
}

func (a *app) testHost() {
	if a.edit.busy {
		return
	}
	p, cred, err := a.candidateHost()
	if err != nil {
		a.edit.problem = a.t("invalidHost")
		return
	}
	revision := a.edit.revision
	a.edit.busy, a.edit.tested, a.edit.problem = true, false, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		err := testConnection(ctx, providerClient, p, cred)
		cancel()
		mygo.RunOnMain(func() {
			if a.edit.revision != revision {
				return
			}
			a.edit.busy, a.edit.tested = false, err == nil
			if err != nil {
				a.edit.problem = a.uploadProblem(err)
			}
			a.redraw()
		})
	}()
}

func (a *app) saveHost() {
	if a.edit.busy || a.store == nil {
		return
	}
	p, cred, err := a.candidateHost()
	if err != nil {
		a.edit.problem = a.t("invalidHost")
		return
	}
	index, revision, previous := a.edit.index, a.edit.revision, p.credentialKey
	p.credentialKey = ""
	p.status = "configured"
	if a.edit.tested {
		p.status = "connected"
	}
	if cred != (credentials{}) {
		p.credentialKey = "host-" + rand.Text()
	}
	a.edit.busy, a.edit.problem = true, ""
	go func() {
		var err error
		if p.credentialKey != "" {
			secrets, _ := json.Marshal(credentialWire(cred))
			err = mygo.Secrets.Set(p.credentialKey, secrets)
		}
		mygo.RunOnMain(func() {
			if a.edit.revision != revision {
				if err == nil {
					a.deleteSecret(p.credentialKey)
				}
				return
			}
			a.edit.busy = false
			if err != nil {
				a.edit.problem = a.t("credentialUnavailable")
				a.redraw()
				return
			}
			next := a.state
			next.providers = append([]provider(nil), a.providers...)
			if index < 0 {
				next.providers = append(next.providers, p)
			} else {
				next.providers[index] = p
			}
			if next.host == "" {
				next.host = p.id
			}
			// Commit the new credential reference only after the vault write succeeds.
			if err := a.store.save(next); err != nil {
				a.deleteSecret(p.credentialKey)
				a.edit.problem = a.t("storageError")
				a.redraw()
				return
			}
			a.state = next
			a.pruneUsage()
			a.closeEdit()
			if previous != "" {
				a.retiredSecrets = append(a.retiredSecrets, previous)
			}
			a.clearRetiredSecrets()
			a.setStatus("hostSaved", "")
		})
	}()
}

func (a *app) deleteSecret(key string) {
	if key != "" {
		go func() { _ = mygo.Secrets.Delete(key) }()
	}
}

func (a *app) clearRetiredSecrets() {
	a.retiredSecrets = slices.DeleteFunc(a.retiredSecrets, func(key string) bool {
		for _, task := range a.tasks {
			if task.target.credentialKey == key || task.mirror.credentialKey == key {
				return false
			}
		}
		a.deleteSecret(key)
		return true
	})
}
