package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type savedRules struct {
	Format, Pattern, Watermark      string
	Longest, Quality, Rotate        int
	WatermarkPosition               string
	WatermarkSize, WatermarkOpacity int
	Strip                           bool
}

func saveRules(r imageRules) savedRules {
	return savedRules{Format: r.format, Pattern: r.pattern, Watermark: r.watermark, Longest: r.longest,
		Quality: r.quality, Rotate: r.rotate, Strip: r.strip, WatermarkPosition: r.watermarkPosition, WatermarkSize: r.watermarkSize, WatermarkOpacity: r.watermarkOpacity}
}

func (r savedRules) rules() imageRules {
	return imageRules{format: r.Format, pattern: r.Pattern, watermark: r.Watermark, longest: r.Longest,
		quality: r.Quality, rotate: r.Rotate, strip: r.Strip, watermarkPosition: r.WatermarkPosition, watermarkSize: r.WatermarkSize, watermarkOpacity: r.WatermarkOpacity}
}

type savedTask struct {
	ID, Format, Name, Path, URL, Problem string
	Created                              time.Time
	Target, Mirror                       savedHost
	Rules, MirrorRules                   savedRules
	Attempts                             int
	Failed, Staged                       bool
}

func saveTask(job uploadTask) savedTask {
	path := job.source.path
	if job.staged {
		path = ""
	}
	return savedTask{ID: job.id, Format: job.format, Name: job.source.name, Path: path, URL: job.source.remote,
		Problem: job.problem, Created: job.created, Target: saveProvider(job.target), Mirror: saveProvider(job.mirror),
		Rules: saveRules(job.rules), MirrorRules: saveRules(job.mirrorRules),
		Attempts: job.attempts, Failed: job.failed, Staged: job.staged}
}

func (store localStore) queuedSource(id string) string {
	return filepath.Join(store.dir, "queue", id+".source")
}

func (store localStore) saveUploadReceipt(pic picture) error {
	data, err := json.Marshal(savePicture(pic))
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(store.dir, "queue", pic.key+".json"), data)
}

func (store localStore) uploadReceipt(id string) (picture, bool) {
	data, err := os.ReadFile(filepath.Join(store.dir, "queue", id+".json"))
	var rec savedImage
	if err != nil || json.Unmarshal(data, &rec) != nil || rec.ID != id {
		return picture{}, false
	}
	pic, err := store.loadPicture(rec)
	return pic, err == nil
}

func (store localStore) removeUploadReceipt(id string) {
	_ = os.Remove(filepath.Join(store.dir, "queue", id+".json"))
}

func (store localStore) stageTask(job *uploadTask) error {
	if len(job.source.data) == 0 {
		return nil
	}
	if len(job.source.data) > maxImageBytes {
		return errImageSize
	}
	if err := atomicWrite(store.queuedSource(job.id), job.source.data); err != nil {
		return err
	}
	job.staged = true
	job.source.path, job.source.data = store.queuedSource(job.id), nil
	return nil
}

func (store localStore) restoreTask(job savedTask) uploadTask {
	source := uploadSource{name: job.Name, path: job.Path, remote: job.URL}
	if job.Staged {
		source.path = store.queuedSource(job.ID)
	}
	return uploadTask{id: job.ID, format: job.Format, created: job.Created, source: source,
		target: job.Target.provider(), mirror: job.Mirror.provider(), rules: job.Rules.rules(), mirrorRules: job.MirrorRules.rules(),
		failed: job.Failed, problem: job.Problem, attempts: job.Attempts, staged: job.Staged}
}

type uploadResult struct {
	url string
	err error
}

func (job uploadTask) ticket() ticket {
	return ticket{
		picture: picture{key: job.id, name: job.source.name, host: job.target.id, created: job.created},
		format:  job.format, pending: !job.failed, failed: job.failed, problem: job.problem,
	}
}

func (a *app) restoreQueue() {
	for _, task := range a.tasks {
		a.tickets = append([]ticket{task.ticket()}, a.tickets...)
	}
}

func (a *app) taskIndex(id string) int {
	return slices.IndexFunc(a.tasks, func(job uploadTask) bool { return job.id == id })
}

func (a *app) replyUpload(id string, result uploadResult) {
	if reply := a.uploadReplies[id]; reply != nil {
		delete(a.uploadReplies, id)
		reply <- result
	}
}

func (a *app) clearStagedTask(job uploadTask) {
	if job.staged {
		_ = os.Remove(a.store.queuedSource(job.id))
	}
}

func (a *app) cancelTask(id string) {
	i := a.taskIndex(id)
	if i < 0 || a.store == nil {
		return
	}
	if a.activeUpload == id {
		a.cancelUpload()
		return
	}
	job := a.tasks[i]
	next := a.state
	next.tasks = slices.Delete(slices.Clone(next.tasks), i, i+1)
	if err := a.store.save(next); err != nil {
		a.setStatus("storageError", "")
		return
	}
	a.tasks = next.tasks
	a.tickets = slices.DeleteFunc(a.tickets, func(row ticket) bool { return row.picture.key == id })
	a.clearStagedTask(job)
	if _, found := a.store.uploadReceipt(job.id); found {
		a.store.removeUploadReceipt(job.id)
		_ = os.Remove(a.store.mediaPath(job.id))
		_ = os.Remove(a.store.thumbPath(job.id))
	}
	a.replyUpload(id, uploadResult{err: context.Canceled})
	a.clearRetiredSecrets()
	a.redraw()
}

func (a *app) setQueuePaused(paused bool) {
	a.queuePaused = paused
	a.persist()
	if !paused {
		a.nextUpload()
	}
	a.redraw()
}

func (a *app) nextUploadDelayed() {
	if a.queueDelay <= 0 || a.quitting || a.queuePaused {
		a.nextUpload()
		return
	}
	if !slices.ContainsFunc(a.tasks, func(job uploadTask) bool { return !job.failed }) {
		a.nextUpload()
		return
	}
	a.queueTimer = time.AfterFunc(time.Duration(a.queueDelay)*time.Second, func() {
		mygo.RunOnMain(func() {
			a.queueTimer = nil
			a.nextUpload()
		})
	})
}

func retryableUpload(err error) bool {
	var status remoteStatus
	if errors.As(err, &status) {
		return status == 429 || status >= 500
	}
	var network net.Error
	return errors.As(err, &network)
}

func (a *app) queueControls(c *ui.Context, p palette) {
	if len(a.tasks) == 0 && !a.queuePaused {
		return
	}
	ui.Row(c.Key("queue-controls")).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		label(c, a.t("queueCount", len(a.tasks)), 12, p.muted)
		action := "queuePause"
		if a.queuePaused {
			action = "queueResume"
		}
		button(c.Key("pause"), p, a.t(action), "", false).Height(24).
			OnClick(func() { a.setQueuePaused(!a.queuePaused) })
	})
}
