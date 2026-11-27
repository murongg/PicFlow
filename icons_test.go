package main

import (
	"bytes"
	"image"
	"image/png"
	"runtime"
	"testing"
)

func TestMacMenuBarIconFillsItsCanvas(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS menu bar")
	}
	img, err := png.Decode(bytes.NewReader(trayIconPNG()))
	if err != nil {
		t.Fatal(err)
	}
	canvas := img.Bounds()
	var ink image.Rectangle
	for y := canvas.Min.Y; y < canvas.Max.Y; y++ {
		for x := canvas.Min.X; x < canvas.Max.X; x++ {
			_, _, _, alpha := img.At(x, y).RGBA()
			if alpha >= 0x8000 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if ink.Dx()*100 < canvas.Dx()*86 || ink.Dy()*100 < canvas.Dy()*80 {
		t.Errorf("artwork is too small: %v within %v", ink, canvas)
	}
	if !ink.In(canvas.Inset(1)) {
		t.Errorf("artwork reaches the edge: %v within %v", ink, canvas)
	}
}

func TestMenuBarSpinnerFrames(t *testing.T) {
	frames := traySpinnerFrames()
	if len(frames) < 8 {
		t.Fatalf("want enough frames for a rotating indicator, got %d", len(frames))
	}
	seen := make(map[string]bool)
	for i, frame := range frames {
		if seen[string(frame)] {
			t.Fatalf("frame %d duplicates an earlier phase", i)
		}
		seen[string(frame)] = true
		img, err := png.Decode(bytes.NewReader(frame))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Size() != image.Pt(36, 36) {
			t.Fatalf("frame %d has unexpected size: %v", i, img.Bounds())
		}
		var strongPixels int
		for y := range 36 {
			for x := range 36 {
				_, _, _, alpha := img.At(x, y).RGBA()
				if alpha > 0x8000 {
					strongPixels++
				}
				if alpha != 0 && (x == 0 || x == 35 || y == 0 || y == 35) {
					t.Fatalf("frame %d reaches the edge", i)
				}
			}
		}
		if strongPixels < 100 {
			t.Fatalf("frame %d has too little visible artwork", i)
		}
	}
}
