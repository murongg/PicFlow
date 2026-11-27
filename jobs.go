package main

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type uploadSource struct {
	path, name, remote string
	data               []byte
}

type uploadTask struct {
	id, format, problem string
	created             time.Time
	source              uploadSource
	target, mirror      provider
	rules, mirrorRules  imageRules
	attempts            int
	failed, staged      bool
}

func (source uploadSource) read() ([]byte, error) {
	if source.path == "" {
		if len(source.data) > maxImageBytes {
			return nil, errImageSize
		}
		return source.data, nil
	}
	f, err := os.Open(source.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errImageFormat
	}
	if st.Size() > maxImageBytes {
		return nil, errImageSize
	}
	data, err := io.ReadAll(io.LimitReader(f, maxImageBytes+1))
	if len(data) > maxImageBytes {
		return nil, errImageSize
	}
	return data, err
}

func executeUpload(ctx context.Context, client *http.Client, store localStore, job uploadTask, cred credentials) (picture, error) {
	src, err := readUploadSource(ctx, client, job.source)
	if err != nil {
		return picture{}, err
	}
	now := job.created
	if now.IsZero() {
		now = time.Now()
	}
	prepared, err := prepareUpload(src, job.source.name, job.rules, now)
	if err != nil {
		return picture{}, err
	}
	asset, thumb := store.mediaPath(job.id), store.thumbPath(job.id)
	if err := atomicWrite(asset, src); err != nil {
		return picture{}, err
	}
	success := false
	defer func() {
		if !success {
			_ = os.Remove(asset)
			_ = os.Remove(thumb)
		}
	}()
	if len(prepared.thumb) > 0 {
		if err := atomicWrite(thumb, prepared.thumb); err != nil {
			return picture{}, err
		}
	}
	link, err := uploadImage(ctx, client, job.target, cred, prepared)
	if err != nil {
		return picture{}, err
	}
	pic := picture{
		key: job.id, host: job.target.id, name: job.source.name, url: link, asset: asset, created: now, savedFormat: job.format,
		width: prepared.width, height: prepared.height, mb: float64(len(src)) / (1 << 20), kb: (len(prepared.data) + 1023) / 1024,
	}
	if job.mirror.backend != "" {
		pic.mirrorURL, pic.mirrorFailed = uploadMirror(ctx, client, job, src, now)
	}
	if len(prepared.thumb) > 0 {
		pic.bitmap, _ = ui.DecodeBitmap(prepared.thumb)
	}
	success = true
	return pic, nil
}

func (a *app) requireHost() bool {
	if a.store == nil {
		a.setStatus("storageError", "")
		return false
	}
	if a.provider(a.host).backend == "" {
		a.setStatus("configureHost", "")
		a.navigate("hosts")
		if mygo.App.IsReady() {
			a.showMain()
		}
		return false
	}
	return true
}

func (a *app) uploadFiles(paths []string) {
	if len(paths) == 0 || !a.requireHost() {
		return
	}
	for _, path := range paths {
		a.enqueueUpload(uploadSource{path: path, name: filepath.Base(path)}, a.provider(a.host), a.format)
	}
}

func (a *app) enqueueUpload(source uploadSource, target provider, format string) {
	if err := a.queueUpload(source, target, format, nil); err != nil {
		if errors.Is(err, errImageSize) {
			a.setStatus("imageTooLarge", "")
		} else {
			a.setStatus("storageError", "")
		}
	}
}

func (a *app) queueUpload(source uploadSource, target provider, format string, reply chan uploadResult) error {
	if a.store == nil || a.quitting || target.backend == "" {
		return errHostConfig
	}
	task := uploadTask{id: rand.Text(), source: source, target: target, format: format, created: time.Now(), rules: a.rulesFor(target)}
	if mirror := a.provider(a.mirrorHost); mirror.backend != "" && mirror.id != target.id {
		task.mirror, task.mirrorRules = mirror, a.rulesFor(mirror)
	}
	if err := a.store.stageTask(&task); err != nil {
		return err
	}
	a.tasks = append(a.tasks, task)
	if err := a.store.save(a.state); err != nil {
		a.tasks = a.tasks[:len(a.tasks)-1]
		a.clearStagedTask(task)
		return err
	}
	if reply != nil {
		if a.uploadReplies == nil {
			a.uploadReplies = make(map[string]chan uploadResult)
		}
		a.uploadReplies[task.id] = reply
	}
	a.tickets = append([]ticket{task.ticket()}, a.tickets...)
	a.nextUpload()
	a.redraw()
	return nil
}

func (a *app) nextUpload() {
	if a.activeUpload != "" || a.queueTimer != nil || a.queuePaused || a.quitting || a.store == nil {
		return
	}
	i := slices.IndexFunc(a.tasks, func(task uploadTask) bool { return !task.failed })
	if i < 0 {
		a.clearRetiredSecrets()
		return
	}
	job := a.tasks[i]
	a.activeUpload = job.id
	a.updateTrayLoading()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	a.cancelUpload = cancel
	store := *a.store
	go func() {
		pic, found := store.uploadReceipt(job.id)
		var err error
		if !found {
			var cred credentials
			cred, err = loadCredentials(job.target.credentialKey)
			if err == nil {
				pic, err = executeUpload(ctx, providerClient, store, job, cred)
				if err == nil {
					if receiptErr := store.saveUploadReceipt(pic); receiptErr != nil {
						log.Printf("save upload receipt: %v", receiptErr)
					}
				}
			}
		}
		cancel()
		mygo.RunOnMain(func() { a.finishUpload(job, pic, err) })
	}()
}

func (a *app) finishUpload(job uploadTask, pic picture, err error) {
	a.activeUpload, a.cancelUpload = "", nil
	if a.quitting {
		return
	}
	// Let the next job start first so a batch doesn't flash the idle icon.
	defer a.updateTrayLoading()
	defer a.nextUploadDelayed()
	defer a.redraw()
	task := a.taskIndex(job.id)
	i := slices.IndexFunc(a.tickets, func(t ticket) bool { return t.picture.key == job.id })
	if i < 0 {
		return
	}
	t := &a.tickets[i]
	if err != nil {
		if errors.Is(err, context.Canceled) {
			a.cancelTask(job.id)
			return
		}
		if task >= 0 && retryableUpload(err) && a.tasks[task].attempts < a.queueRetries {
			a.tasks[task].attempts++
			a.persist()
			return
		}
		a.failTask(task, t, err)
		a.replyUpload(job.id, uploadResult{err: err})
		return
	}
	// The format may have changed from the list while this upload was in flight.
	pic.savedFormat = t.format
	next := a.state
	next.images = append([]picture{pic}, next.images...)
	if task >= 0 {
		next.tasks = slices.Delete(slices.Clone(next.tasks), task, task+1)
	}
	next.providers = slices.Clone(next.providers)
	for i := range next.providers {
		if next.providers[i].id == job.target.id && next.providers[i].credentialKey == job.target.credentialKey && next.providers[i].endpoint == job.target.endpoint {
			next.providers[i].status = "connected"
		}
	}
	if a.store != nil {
		if err := a.store.save(next); err != nil {
			a.failTask(task, t, err)
			a.setStatus("storageError", "")
			a.replyUpload(job.id, uploadResult{err: err})
			return
		}
		a.clearStagedTask(job)
		a.store.removeUploadReceipt(job.id)
	}
	a.images, a.tasks, a.providers = next.images, next.tasks, next.providers
	t.picture, t.pending, t.failed, t.source = pic, false, false, uploadSource{}
	a.setStatus("", "")
	a.replyUpload(job.id, uploadResult{url: pic.url})
	if a.autoCopy {
		if err := mygo.Clipboard.Write(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(a.link(pic, t.format)))))); err != nil {
			a.setStatus("copyError", "")
		}
	}
	if a.notify {
		a.completionKey = pic.key
		n := mygo.NewNotification(mygo.NotificationOptions{Title: "PicFlow", Body: a.t("uploadCompleteFile", pic.name)})
		n.OnClick(func() { a.openPicture(pic); a.showMain() })
		go func() {
			if err := n.Show(); err != nil {
				log.Print("notification unavailable")
			}
		}()
	}
}

func (a *app) uploadProblem(err error) string {
	switch {
	case errors.Is(err, errImageFormat):
		return a.t("unsupportedImage")
	case errors.Is(err, errImageSize):
		return a.t("imageTooLarge")
	case errors.Is(err, errObjectName):
		return a.t("invalidPath")
	case errors.Is(err, errHostConfig), errors.Is(err, errRemoteLink):
		return a.t("invalidHost")
	case errors.Is(err, remoteStatus(http.StatusUnauthorized)), errors.Is(err, remoteStatus(http.StatusForbidden)):
		return a.t("uploadDenied")
	}
	var code remoteStatus
	if errors.As(err, &code) {
		return a.t("uploadHTTPError", int(code))
	}
	return a.t("uploadFailed")
}

func (a *app) retryUpload(key string) {
	i := a.taskIndex(key)
	if i < 0 || !a.tasks[i].failed || a.store == nil {
		return
	}
	task := &a.tasks[i]
	if target := a.provider(task.target.id); target.backend != "" {
		task.target = target
	}
	if mirror := a.provider(task.mirror.id); mirror.backend != "" {
		task.mirror = mirror
	}
	task.failed, task.attempts, task.problem = false, 0, ""
	for j := range a.tickets {
		if a.tickets[j].picture.key == key {
			a.tickets[j] = task.ticket()
			break
		}
	}
	a.persist()
	a.nextUpload()
	a.redraw()
}

func (a *app) failTask(index int, t *ticket, err error) {
	t.pending, t.failed, t.problem = false, true, a.uploadProblem(err)
	if index >= 0 {
		a.tasks[index].failed, a.tasks[index].problem = true, t.problem
		a.persist()
	}
}
