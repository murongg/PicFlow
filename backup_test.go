package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEncryptedBackupAndPicListImport(t *testing.T) {
	config := []byte(`{"picBed":{"uploader":"github","github":{"repo":"example/test","branch":"images","token":"mock-token"}},"uploaded":[{"imgUrl":"https://files.example.test/a.png","fileName":"a.png","type":"github"}]}`)
	bundle, err := readLegacyLibrary(config)
	if err != nil || len(bundle.Library.Hosts) != 1 || len(bundle.Library.Images) != 1 {
		t.Fatalf("old config import failed: %+v, %v", bundle, err)
	}
	host := bundle.Library.Hosts[0]
	if host.Backend != "gh" || bundle.Secrets[host.ID][1] != "mock-token" || host.CredentialKey != "" {
		t.Fatal("the GitHub credential must arrive separately from host configuration")
	}
	var compressed bytes.Buffer
	zip := gzip.NewWriter(&compressed)
	zip.Write([]byte(`{"gallery":[{"id":"q","imgUrl":"https://files.example.test/b.png","fileName":"b.png","type":"github","createdAt":1600000000000}]}`))
	zip.Close()
	gallery, err := readLegacyLibrary(compressed.Bytes())
	if err != nil || len(gallery.Library.Images) != 1 || gallery.Library.Images[0].Name != "b.png" {
		t.Fatalf("PicList gallery import failed: %v", err)
	}
	ciphertext, err := sealBackup(bundle, "example-passphrase")
	if err != nil || bytes.Contains(ciphertext, []byte("mock-token")) {
		t.Fatal("backup was not encrypted")
	}
	if _, err := openBackup(ciphertext, "wrong-passphrase"); err == nil {
		t.Fatal("an invalid passphrase should not restore an archive")
	}
	recovered, err := openBackup(ciphertext, "example-passphrase")
	if err != nil || recovered.Secrets[host.ID] != bundle.Secrets[host.ID] {
		t.Fatal("encrypted backup lost credential data")
	}
}

func TestWebDAVRoundTripAndDuplicateImport(t *testing.T) {
	var remote []byte
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dav/mock.pfb" {
			t.Errorf("WebDAV path = %s", r.URL.Path)
		}
		if user, password, ok := r.BasicAuth(); !ok || user != "fixture" || password != "fixture-pass" {
			t.Error("missing WebDAV auth")
		}
		if r.Method == "PUT" {
			remote, _ = io.ReadAll(r.Body)
			w.WriteHeader(201)
		} else {
			w.Write(remote)
		}
	}))
	defer service.Close()
	a := &app{state: newState(), store: &localStore{dir: t.TempDir()}}
	bundle := profileBundle{Library: library{Version: 1, Images: []savedImage{
		{ID: "sample", Name: "Sample.png", URL: "https://images.example.test/sample.png"},
		{ID: "sample", Name: "Sample.png", URL: "https://images.example.test/sample.png"},
	}}}
	encrypted, err := sealBackup(bundle, "test-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := syncBackup(context.Background(), service.Client(), service.URL+"/dav/mock.pfb", "fixture", "fixture-pass", encrypted); err != nil {
		t.Fatal(err)
	}
	downloaded, err := syncBackup(context.Background(), service.Client(), service.URL+"/dav/mock.pfb", "fixture", "fixture-pass", nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := openBackup(downloaded, "test-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := a.mergeBackup(result, nil, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(a.images) != 1 {
		t.Fatal("duplicate history imported")
	}
}
