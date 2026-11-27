package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	stdDraw "image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gen2brain/avif"
	"github.com/gen2brain/h265/heic"
	"github.com/gen2brain/webp"
	"golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/tiff"
)

const maxImageBytes = 40 << 20
const maxImagePixels = 60_000_000

var errImageFormat = errors.New("unsupported image format")
var errImageSize = errors.New("image exceeds size limit")
var errObjectName = errors.New("invalid image path template")
var watermarkFont, _ = opentype.Parse(gobold.TTF)

type imageRules struct {
	format, pattern, watermark      string
	longest, quality                int
	rotate                          int
	watermarkPosition               string
	watermarkSize, watermarkOpacity int
	strip                           bool
}

type preparedImage struct {
	data, thumb   []byte
	key, mime     string
	width, height int
}

func prepareImage(data []byte, filename string, rules imageRules, now time.Time) (preparedImage, error) {
	var out preparedImage
	if len(data) > maxImageBytes {
		return out, errImageSize
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		if strings.EqualFold(filepath.Ext(filename), ".svg") && isSVG(data) {
			out.data, out.mime = data, "image/svg+xml"
			out.key, err = objectName(rules.pattern, filename, "svg", data, now)
			return out, err
		}
		return out, errImageFormat
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > maxImagePixels/config.Height {
		return out, errImageSize
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return out, errImageFormat
	}
	out.data = data
	// Re-encoding an animated GIF with a single-image encoder would destroy its frames.
	if format != "gif" {
		original := format
		if rules.format == "WebP" || rules.format == "AVIF" {
			format = strings.ToLower(rules.format)
		}
		img = rotateImage(img, rules.rotate)
		resized := fitImage(img, rules.longest)
		watermarked := rules.watermark != "" && img.Bounds().Dx() > 800
		img = resized
		if watermarked {
			img, err = addWatermark(img, rules)
			if err != nil {
				return out, err
			}
		}
		if rules.strip || rules.rotate != 0 || format != original || resized.Bounds().Dx() != config.Width || resized.Bounds().Dy() != config.Height || watermarked {
			out.data, err = encodeImage(img, format, rules.quality)
			if err != nil {
				return out, err
			}
		}
	}
	ext := format
	if ext == "jpeg" {
		ext = "jpg"
	}
	out.mime = "image/" + format
	out.width, out.height = img.Bounds().Dx(), img.Bounds().Dy()
	out.key, err = objectName(rules.pattern, filename, ext, out.data, now)
	if err != nil {
		return out, err
	}
	var thumb bytes.Buffer
	if err := png.Encode(&thumb, fitImage(img, 320)); err == nil {
		out.thumb = thumb.Bytes()
	}
	return out, nil
}

func prepareUpload(data []byte, name string, rules imageRules, now time.Time) (preparedImage, error) {
	prepared, err := prepareImage(data, name, rules, now)
	if !errors.Is(err, errImageFormat) || isImagePath(name) {
		return prepared, err
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	contentType := mime.TypeByExtension("." + ext)
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	if ext == "" {
		ext = "bin"
	}
	key, err := objectName(rules.pattern, name, ext, data, now)
	return preparedImage{data: data, key: key, mime: contentType}, err
}

func rotateImage(img image.Image, degrees int) image.Image {
	if degrees != 90 && degrees != 180 && degrees != 270 {
		return img
	}
	src := img.Bounds()
	w, h := src.Dx(), src.Dy()
	bounds := image.Rect(0, 0, w, h)
	if degrees != 180 {
		bounds = image.Rect(0, 0, h, w)
	}
	dst := image.NewNRGBA(bounds)
	for y := range h {
		for x := range w {
			px, py := h-1-y, x
			switch degrees {
			case 180:
				px, py = w-1-x, h-1-y
			case 270:
				px, py = y, w-1-x
			}
			dst.Set(px, py, img.At(src.Min.X+x, src.Min.Y+y))
		}
	}
	return dst
}

func isSVG(data []byte) bool {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		if element, ok := token.(xml.StartElement); ok {
			return element.Name.Local == "svg" && element.Name.Space == "http://www.w3.org/2000/svg"
		}
	}
}

func fitImage(img image.Image, limit int) image.Image {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	longest := max(width, height)
	if limit <= 0 || longest <= limit {
		return img
	}
	dst := image.NewNRGBA(image.Rect(0, 0, max(1, width*limit/longest), max(1, height*limit/longest)))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return dst
}

func encodeImage(img image.Image, format string, quality int) ([]byte, error) {
	var output bytes.Buffer
	var err error
	quality = min(100, max(1, quality))
	switch format {
	case "png":
		err = png.Encode(&output, img)
	case "bmp":
		err = bmp.Encode(&output, img)
	case "jpeg":
		err = jpeg.Encode(&output, img, &jpeg.Options{Quality: quality})
	case "webp":
		err = webp.Encode(&output, img, webp.Options{Quality: quality, Method: 3})
	case "avif":
		err = avif.Encode(&output, img, avif.Options{Quality: quality, QualityAlpha: 100, Speed: 7})
	case "tiff":
		err = tiff.Encode(&output, img, nil)
	case "heic":
		err = heic.Encode(&output, img, heic.EncodeOptions{Quality: quality})
	default:
		return nil, errImageFormat
	}
	return output.Bytes(), err
}

func addWatermark(img image.Image, rules imageRules) (image.Image, error) {
	text := rules.watermark
	rect := image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy())
	dst := image.NewNRGBA(rect)
	stdDraw.Draw(dst, rect, img, img.Bounds().Min, stdDraw.Src)
	size := max(14, min(52, rect.Dx()/28))
	if rules.watermarkSize > 0 {
		size = min(96, rules.watermarkSize)
	}
	face, err := opentype.NewFace(watermarkFont, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil, err
	}
	defer face.Close()
	margin := max(6, size/2)
	drawer := font.Drawer{Dst: dst, Face: face}
	x := max(margin, rect.Dx()-margin-drawer.MeasureString(text).Ceil())
	y := max(size, rect.Dy()-margin)
	if rules.watermarkPosition == "topLeft" || rules.watermarkPosition == "bottomLeft" {
		x = margin
	}
	if rules.watermarkPosition == "topLeft" || rules.watermarkPosition == "topRight" {
		y = margin + face.Metrics().Ascent.Ceil()
	}
	opacity := rules.watermarkOpacity
	if opacity <= 0 {
		opacity = 84
	}
	alpha := uint8(min(100, opacity) * 255 / 100)
	drawer.Dot, drawer.Src = fixed.P(x+1, y+1), image.NewUniform(color.NRGBA{A: uint8(int(alpha) * 3 / 4)})
	drawer.DrawString(text)
	drawer.Dot, drawer.Src = fixed.P(x, y), image.NewUniform(color.NRGBA{R: 255, G: 255, B: 255, A: alpha})
	drawer.DrawString(text)
	return dst, nil
}

func objectName(pattern, filename, ext string, payload []byte, now time.Time) (string, error) {
	if pattern == "" {
		pattern = "img/{yyyy}/{mm}/{hash6}"
	}
	name := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	name = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' || r == '-' {
			return r
		}
		return '-'
	}, name)
	name = strings.Trim(name, "-")
	if name == "" {
		name = "image"
	}
	sum := sha256.Sum256(payload)
	key := strings.NewReplacer("{yyyy}", now.Format("2006"), "{mm}", now.Format("01"), "{dd}", now.Format("02"),
		"{hash6}", hex.EncodeToString(sum[:3]), "{name}", name, "{timestamp}", strconv.FormatInt(now.Unix(), 10)).Replace(pattern)
	if strings.ContainsAny(key, "{}\\?#%") || strings.IndexFunc(key, unicode.IsControl) >= 0 || len(key) > 900 {
		return "", errObjectName
	}
	for segment := range strings.SplitSeq(key, "/") {
		if strings.TrimSpace(segment) == "" || segment == "." || segment == ".." {
			return "", errObjectName
		}
	}
	return fmt.Sprintf("%s.%s", key, ext), nil
}

func (s *state) rulesForUpload() imageRules {
	longest, _ := strconv.Atoi(strings.SplitN(s.maxSide, " ", 2)[0])
	r := imageRules{format: s.formatImage, pattern: s.pattern, longest: longest, quality: int(s.quality), strip: s.strip, rotate: s.rotate}
	r.watermarkPosition, r.watermarkSize, r.watermarkOpacity = s.watermarkPosition, s.watermarkSize, s.watermarkOpacity
	if s.watermark {
		r.watermark = strings.TrimSpace(s.watermarkText)
	}
	return r
}

func (s *state) rulesFor(host provider) imageRules {
	if host.rules != nil {
		return *host.rules
	}
	return s.rulesForUpload()
}
