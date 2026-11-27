package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestQueueRestoresClipboardAndRetryState(t *testing.T) {
	store := localStore{dir: t.TempDir()}
	s := newState()
	s.queuePaused, s.queueDelay, s.queueRetries = true, 3, 2
	task := uploadTask{id: "clipboard-job", format: "HTML", created: time.Now(), failed: true,
		source: uploadSource{name: "Example.png", data: fixturePNG(t, 4, 3)},
		target: provider{id: "original", backend: "http", endpoint: "https://upload.example.test"},
		rules:  imageRules{format: "WebP", pattern: "{name}", longest: 100, quality: 82}}
	want := task.source.data
	if err := store.stageTask(&task); err != nil {
		t.Fatal(err)
	}
	s.tasks = []uploadTask{task}
	if err := store.save(s); err != nil {
		t.Fatal(err)
	}
	got, err := store.load()
	if err != nil || len(got.tasks) != 1 || !got.queuePaused || got.queueDelay != 3 || got.queueRetries != 2 {
		t.Fatalf("queue settings were lost: %v", err)
	}
	restored := got.tasks[0]
	data, err := restored.source.read()
	if err != nil || !bytes.Equal(data, want) || !restored.failed || restored.target.id != "original" || restored.rules != task.rules {
		t.Fatal("restored task lost its input, target, rules or retry state")
	}
}

func TestQueueRetainsRemoteSuccessUntilHistoryIsCommitted(t *testing.T) {
	store := &localStore{dir: t.TempDir()}
	a := &app{state: newState(), store: store}
	a.autoCopy, a.notify, a.queuePaused = false, false, true
	job := uploadTask{id: "mock-job", format: "URL", source: uploadSource{name: "mock.png", data: fixturePNG(t, 3, 2)}}
	if err := store.stageTask(&job); err != nil {
		t.Fatal(err)
	}
	a.tasks, a.tickets = []uploadTask{job}, []ticket{job.ticket()}
	pic := picture{key: job.id, name: job.source.name, url: "https://images.example.test/mock.png"}
	if err := store.saveUploadReceipt(pic); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(store.dir, "library.json")
	if err := os.Mkdir(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	a.finishUpload(job, pic, nil)
	receipt, ok := store.uploadReceipt(job.id)
	if !ok || len(a.images) != 0 || len(a.tasks) != 1 || !a.tasks[0].failed {
		t.Fatal("failed history write lost the queued result")
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	a.finishUpload(a.tasks[0], receipt, nil)
	reloaded, err := store.load()
	if err != nil || len(reloaded.tasks) != 0 || len(reloaded.images) != 1 || reloaded.images[0].url != pic.url {
		t.Fatalf("history recovery failed: %v", err)
	}
	if _, ok := store.uploadReceipt(job.id); ok {
		t.Fatal("completed receipt was retained")
	}
}
