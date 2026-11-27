package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

func (a *app) reupload(pic picture) {
	if a.requireHost() {
		a.enqueueUpload(uploadSource{path: pic.asset, name: pic.name}, a.provider(a.host), a.format)
	}
}

func (a *app) deleteRecords() {
	a.remove = false
	if a.store == nil {
		a.setStatus("storageError", "")
		return
	}
	ids := a.pendingRemoval
	var deleted []string
	next := a.state
	next.images = slices.DeleteFunc(slices.Clone(a.images), func(p picture) bool {
		if !ids[p.key] {
			return false
		}
		deleted = append(deleted, p.key)
		return true
	})
	if len(deleted) == 0 {
		return
	}
	// Commit the history before removing its local media so a failed write leaves records intact.
	if err := a.store.save(next); err != nil {
		a.setStatus("storageError", "")
		return
	}
	a.images = next.images
	a.tickets = slices.DeleteFunc(a.tickets, func(t ticket) bool { return ids[t.picture.key] })
	if ids[a.selected] {
		a.selected = ""
	}
	if ids[a.completionKey] {
		a.completionKey = ""
	}
	status := "recordDeleted"
	if len(deleted) > 1 {
		status = "recordsDeleted"
	}
	for _, id := range deleted {
		delete(a.gallerySelection, id)
		for _, file := range []string{a.store.mediaPath(id), a.store.thumbPath(id)} {
			if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
				status = "storageError"
			}
		}
	}
	a.setStatus(status, "")
}

type linkState uint8

const (
	linkUnknown linkState = iota
	linkAlive
	linkDead
)

var linkClient = &http.Client{Timeout: 8 * time.Second}

func probeLink(ctx context.Context, client *http.Client, link string) linkState {
	test := func(method string) (int, error) {
		req, err := http.NewRequestWithContext(ctx, method, link, nil)
		if err != nil {
			return 0, err
		}
		if method == http.MethodGet {
			req.Header.Set("Range", "bytes=0-0")
		}
		res, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		res.Body.Close()
		return res.StatusCode, nil
	}
	code, err := test(http.MethodHead)
	if err != nil {
		return linkUnknown
	}
	if code == 405 || code == 403 || code == 501 {
		code, err = test(http.MethodGet)
	}
	if err != nil {
		return linkUnknown
	}
	switch {
	case code >= 200 && code < 300:
		return linkAlive
	case code == http.StatusNotFound || code == http.StatusGone:
		return linkDead
	default:
		return linkUnknown
	}
}

func (a *app) checkLinks() {
	if a.checkingLinks || len(a.images) == 0 {
		return
	}
	a.checkingLinks = true
	a.setStatus("checkingLinks", "")
	snapshot := slices.Clone(a.images)
	go func() {
		results := make([]linkState, len(snapshot))
		var workers sync.WaitGroup
		workers.Add(min(4, len(snapshot)))
		for worker := range min(4, len(snapshot)) {
			go func() {
				defer workers.Done()
				for i := worker; i < len(snapshot); i += min(4, len(snapshot)) {
					results[i] = probeLink(context.Background(), linkClient, snapshot[i].url)
				}
			}()
		}
		workers.Wait()
		type checkedLink struct {
			url   string
			state linkState
		}
		checked := make(map[string]checkedLink, len(snapshot))
		for i, pic := range snapshot {
			checked[pic.key] = checkedLink{pic.url, results[i]}
		}
		mygo.RunOnMain(func() {
			a.checkingLinks = false
			count, broken := 0, 0
			for i := range a.images {
				pic := &a.images[i]
				if result := checked[pic.key]; result.url == pic.url && result.state != linkUnknown {
					count++
					pic.dead = result.state == linkDead
					if pic.dead {
						broken++
					}
				}
			}
			a.checkedLinks, a.brokenLinks = count, broken
			a.setStatus("linksChecked", "")
			a.persist()
		})
	}()
}
