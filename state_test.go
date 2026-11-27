package main

import (
	"crypto/rand"
	"path/filepath"
	"strings"
	"testing"
)

func TestGallerySearchAndProviderFilter(t *testing.T) {
	s := state{images: []picture{
		{name: "Alpha.png", host: "r2", day: "今天", key: "alpha"},
		{name: "Alpha two.png", host: "gh", day: "昨天", key: "another"},
		{name: "Beta.png", host: "r2", day: "昨天", key: "beta", url: "https://images.example.test/img/beta.webp"},
	}, providers: []provider{{id: "r2", domain: "images.example.test"}}}
	s.query, s.filter = " ALPHA ", "r2"
	if got := s.visiblePictures(); len(got) != 1 || got[0].name != "Alpha.png" {
		t.Fatalf("filter and query did not intersect: %#v", got)
	}
	s.query = "example.test/img/beta"
	if got := s.visiblePictures(); len(got) != 1 || got[0].name != "Beta.png" {
		t.Fatalf("query did not match the generated URL: %#v", got)
	}
	s.query = "昨天"
	if got := s.visiblePictures(); len(got) != 1 || got[0].name != "Beta.png" {
		t.Fatalf("query did not match the date: %#v", got)
	}
}

func TestTicketsRememberTheirDestinationAndFormat(t *testing.T) {
	s := state{host: "r2", format: "Markdown", providers: []provider{
		{id: "r2", domain: "first.example.test"},
		{id: "gh", domain: "second.example.test"},
	}}
	s.addPreview("example.png")
	s.host, s.format = "gh", "URL"
	s.addPreview("second.png")
	if len(s.tickets) != 2 || s.tickets[0].picture.name != "second.png" {
		t.Fatalf("latest preview should appear first: %#v", s.tickets)
	}
	older := s.tickets[1]
	if got := s.link(older.picture, older.format); !strings.HasPrefix(got, "![example](https://first.example.test/") {
		t.Fatalf("earlier ticket changed with default settings: %q", got)
	}
	if len(s.images) != 2 || s.status == "" {
		t.Fatalf("preview should update the gallery and show feedback: %#v", s)
	}
}

func TestPreviewKeysRemainUniqueAfterDeletion(t *testing.T) {
	s := state{host: "r2", format: "URL"}
	s.addPreview("discard.png")
	s.addPreview("example.png")
	kept := s.images[0].key
	s.images = s.images[:1]
	s.addPreview("example.png")
	if s.images[0].key == kept {
		t.Fatalf("new record reused key %q after a deletion", kept)
	}
}

func (s *state) addPreview(name string) {
	key := rand.Text()
	pic := picture{name: filepath.Base(name), host: s.host, day: "今天", key: key,
		url: "https://" + s.provider(s.host).domain + "/img/" + key + ".webp", width: 32, height: 24, kb: 1}
	s.tickets = append([]ticket{{picture: pic, format: s.format}}, s.tickets...)
	s.images = append([]picture{pic}, s.images...)
	s.status = "uploadComplete"
	if s.notify {
		s.completionKey = pic.key
		s.status = ""
	}
}
