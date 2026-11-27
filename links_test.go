package main

import "testing"

func TestLinkTemplateAndScopedRewrite(t *testing.T) {
	s := newState()
	s.linkTemplate = "$fileName.$extName: $url"
	s.images = []picture{
		{key: "a", name: "sample.png", url: "https://old.example.test/a.png", dead: true},
		{key: "b", name: "other.png", url: "https://old.example.test/b.png"},
	}
	if got := s.link(s.images[0], "Custom"); got != "sample.png: https://old.example.test/a.png" {
		t.Fatalf("custom link = %q", got)
	}
	edit := linkEditor{ids: map[string]bool{"a": true}, find: "https://old.example.test/", replace: "https://new.example.test/"}
	changes, err := edit.changes(s.images)
	if err != nil || len(changes) != 1 || changes[0].after != "https://new.example.test/a.png" {
		t.Fatalf("preview = %+v, %v", changes, err)
	}
	edit.replace = "file:///tmp/"
	if _, err := edit.changes(s.images); err == nil {
		t.Fatal("invalid resulting URL should reject the operation")
	}
}
