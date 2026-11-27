package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/gen2brain/h265/heic"
)

func fixturePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 70, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPrepareImageConvertsAndNamesTheActualOutput(t *testing.T) {
	input := fixturePNG(t, 120, 80)
	for _, item := range []struct{ format, mime, ext string }{
		{"original", "image/png", "png"}, {"WebP", "image/webp", "webp"}, {"AVIF", "image/avif", "avif"},
	} {
		t.Run(item.format, func(t *testing.T) {
			out, err := prepareImage(input, "My photo.jpeg", imageRules{format: item.format, longest: 60, quality: 80, strip: true, pattern: "img/{yyyy}/{mm}/{name}"},
				time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
			if err != nil {
				t.Fatal(err)
			}
			if out.mime != item.mime || out.key != "img/2026/01/My-photo."+item.ext || out.width != 60 || out.height != 40 {
				t.Fatalf("unexpected output: %s %s %dx%d", out.mime, out.key, out.width, out.height)
			}
			c, _, err := image.DecodeConfig(bytes.NewReader(out.data))
			if err != nil || c.Width != 60 || c.Height != 40 {
				t.Fatalf("invalid encoded result: %+v %v", c, err)
			}
		})
	}
}

func TestObjectNameRejectsTraversalAndUnrecognizedTokens(t *testing.T) {
	for _, pattern := range []string{"../{name}", "/{name}", "foo/../../{name}", "img/{what}", "img//{name}"} {
		if _, err := objectName(pattern, "example.png", "png", []byte("synthetic"), time.Now()); err == nil {
			t.Errorf("accepted %q", pattern)
		}
	}
}

func TestPrepareHEICAsOriginalAndWebP(t *testing.T) {
	img, _, err := image.Decode(bytes.NewReader(fixturePNG(t, 64, 48)))
	if err != nil {
		t.Fatal(err)
	}
	var input bytes.Buffer
	if err := heic.Encode(&input, img, heic.EncodeOptions{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ format, mime string }{{"original", "image/heic"}, {"WebP", "image/webp"}} {
		out, err := prepareImage(input.Bytes(), "sample.heic", imageRules{format: item.format, longest: 32, quality: 80, strip: true}, time.Now())
		if err != nil || out.mime != item.mime || out.width != 32 || out.height != 24 {
			t.Fatalf("%s conversion failed: %s %d × %d %v", item.format, out.mime, out.width, out.height, err)
		}
	}
}

func TestRotationAndWatermarkOptions(t *testing.T) {
	data := fixturePNG(t, 9, 4)
	result, err := prepareImage(data, "sample.png", imageRules{format: "original", rotate: 90}, time.Now())
	if err != nil || result.width != 4 || result.height != 9 {
		t.Fatalf("rotation produced %d × %d: %v", result.width, result.height, err)
	}
	src := image.NewRGBA(image.Rect(0, 0, 1000, 100))
	marked, err := addWatermark(src, imageRules{watermark: "Demo", watermarkPosition: "topLeft", watermarkSize: 24, watermarkOpacity: 60})
	if err != nil {
		t.Fatal(err)
	}
	top := 0
	for y := 0; y < 48; y++ {
		for x := 0; x < 150; x++ {
			_, _, _, alpha := marked.At(x, y).RGBA()
			if alpha != 0 {
				top++
			}
		}
	}
	if top == 0 {
		t.Fatal("top-left watermark is missing")
	}
	if _, _, _, alpha := marked.At(950, 80).RGBA(); alpha != 0 {
		t.Fatal("unexpected watermark at the lower right")
	}
}
