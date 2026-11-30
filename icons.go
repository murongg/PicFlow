package main

import (
	"bytes"
	"embed"
	"fmt"
	"image/color"
	"image/png"
	"runtime"
	"sync"

	"github.com/egoist/mygo/ui"
)

const pinArtwork = ` fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M13.5 6H6a2.5 2.5 0 0 0-2.5 2.5v9A2.5 2.5 0 0 0 6 20h11.5a2.5 2.5 0 0 0 2.5-2.5V11"/><path d="M4.2 17.5c1.8-4 4.2-6 6.2-4.2 2 1.8 4.4 1.6 6.6-2.8l1.2-4.5"/><path d="M15.2 8.2 18.4 4.5l2.4 4.1"/></svg>`

// MyGo fits the menu bar image to 18 points. A tighter viewBox enlarges the glyph at that size.
var menuBarPin = ui.MustParseSVG([]byte(`<svg viewBox="1.5 1.5 21 21"` + pinArtwork))

const menuBarIconSize = 36

func trayIconPNG() []byte {
	if runtime.GOOS == "darwin" {
		return iconPNG(menuBarPin, menuBarIconSize, color.NRGBA{A: 255})
	}
	return iconPNG(icons["pin"], 32, color.NRGBA{R: 118, G: 118, B: 118, A: 255})
}

func iconPNG(icon *ui.SVG, size int, ink color.Color) []byte {
	var data bytes.Buffer
	_ = png.Encode(&data, icon.Image(size, size, ink))
	return data.Bytes()
}

var traySpinnerFrames = sync.OnceValue(func() [][]byte {
	const ring = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round"><circle cx="12" cy="12" r="8.6" stroke-opacity=".2"/><path transform="rotate(%d 12 12)" d="M12 3.4a8.6 8.6 0 1 1 -8.6 8.6"/></svg>`
	frames := make([][]byte, 12)
	for i := range frames {
		art := ui.MustParseSVG([]byte(fmt.Sprintf(ring, i*360/len(frames))))
		frames[i] = iconPNG(art, menuBarIconSize, color.NRGBA{A: 255})
	}
	return frames
})

// Vector artwork from the supplied desktop prototype.
var icons = map[string]*ui.SVG{
	"i-refresh": ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M20 10a8 8 0 1 0-1.5 7M20 4v6h-6"/></svg>`)),

	"pin":      ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"` + pinArtwork)),
	"i-up":     ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M12 16V4M6.5 9.5 12 4l5.5 5.5M4 20h16"/></svg>`)),
	"i-gal":    ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="m3.5 16 5-5 4 4 3-3 5 5"/><circle cx="15.5" cy="8.5" r="1.4"/></svg>`)),
	"i-host":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M7 18.5a4 4 0 0 1-.6-8A6 6 0 0 1 18 9.5a4.5 4.5 0 0 1-1 9z"/></svg>`)),
	"i-rule":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M4 6h9M17 6h3M4 12h3M11 12h9M4 18h11M19 18h1"/><circle cx="15" cy="6" r="2"/><circle cx="9" cy="12" r="2"/><circle cx="17" cy="18" r="2"/></svg>`)),
	"i-set":    ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M10.3 3h3.4l.5 2.4 1.7 1 2.3-.8 1.7 3-1.8 1.6v2l1.8 1.6-1.7 3-2.3-.8-1.7 1-.5 2.4h-3.4l-.5-2.4-1.7-1-2.3.8-1.7-3L5.6 13v-2L3.8 9.4l1.7-3 2.3.8 1.7-1z"/><circle cx="12" cy="12" r="2.8"/></svg>`)),
	"i-copy":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6"><rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/></svg>`)),
	"i-ok":     ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12.5 4.5 4.5L19 7"/></svg>`)),
	"i-shot":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M4 8V5a1 1 0 0 1 1-1h3M16 4h3a1 1 0 0 1 1 1v3M20 16v3a1 1 0 0 1-1 1h-3M8 20H5a1 1 0 0 1-1-1v-3"/></svg>`)),
	"i-clip":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="6" y="4" width="12" height="17" rx="2"/><path d="M9 4h6v3H9z"/></svg>`)),
	"i-file":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4"/></svg>`)),
	"i-link":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/></svg>`)),
	"i-x":      ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18"/></svg>`)),
	"i-search": ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="11" cy="11" r="6.5"/><path d="m20 20-4-4"/></svg>`)),
	"i-back":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M20 12H5M11 6l-6 6 6 6"/></svg>`)),
	"i-warn":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M12 6v8" stroke="currentColor" stroke-width="3" stroke-linecap="round"/><circle cx="12" cy="18.5" r="1.8" fill="currentColor"/></svg>`)),
	"i-info":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M12 11v7" stroke="currentColor" stroke-width="3" stroke-linecap="round"/><circle cx="12" cy="6" r="1.8" fill="currentColor"/></svg>`)),
	"i-del":    ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v6M14 11v6"/></svg>`)),
	"i-open":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"/></svg>`)),
	"i-add":    ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M12 5v14M5 12h14"/></svg>`)),
	"i-img":    ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M5 4h14v16H5z"/><path d="m5 15 4-4 3 3 2-2 5 5"/></svg>`)),
	"i-name":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M4 7V5h16v2M12 5v14M9 19h6"/></svg>`)),
	"i-mark":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M12 3c3 4 6 7 6 11a6 6 0 0 1-12 0c0-4 3-7 6-11z"/></svg>`)),
	"i-kb":     ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><rect x="2.5" y="6" width="19" height="12" rx="2"/><path d="M6 10h1M10 10h1M14 10h1M18 10h0M7 14h10"/></svg>`)),
	"i-bell":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M6 16V11a6 6 0 0 1 12 0v5l1.5 2h-15zM10 20.5h4"/></svg>`)),
	"i-power":  ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M12 3v8M7 6a7 7 0 1 0 10 0"/></svg>`)),
	"i-tray":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M3 13h5l1.5 3h5l1.5-3h5M5 5h14l2 8v6H3v-6z"/></svg>`)),
	"i-pal":    ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><circle cx="12" cy="12" r="9"/><path d="M12 3a9 9 0 0 0 0 18z" fill="currentColor"/></svg>`)),
	"i-exp":    ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M12 4v11M7.5 10.5 12 15l4.5-4.5M4 20h16"/></svg>`)),
	"i-folder": ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 6.5a2 2 0 0 1 2-2h4.2l2 2.2h6.8a2 2 0 0 1 2 2v8.8a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z"/></svg>`)),
	"i-eye":    ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 12s3.5-6 9.5-6 9.5 6 9.5 6-3.5 6-9.5 6-9.5-6-9.5-6z"/><circle cx="12" cy="12" r="2.7"/></svg>`)),
	"i-edit":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M4 20h4.2L19 9.2a1.8 1.8 0 0 0 0-2.5l-1.7-1.7a1.8 1.8 0 0 0-2.5 0L4 15.8z"/><path d="m13.5 6.5 4 4"/></svg>`)),
	"i-chev-r": ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="m9.5 6.5 5.5 5.5-5.5 5.5"/></svg>`)),
	"i-grid":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><rect x="4" y="4" width="6.5" height="6.5" rx="1.4"/><rect x="13.5" y="4" width="6.5" height="6.5" rx="1.4"/><rect x="4" y="13.5" width="6.5" height="6.5" rx="1.4"/><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.4"/></svg>`)),
	"i-list":   ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M9 6.5h11M9 12h11M9 17.5h11M4.5 6.5h.01M4.5 12h.01M4.5 17.5h.01"/></svg>`)),
}

//go:embed resources/logos/*.png
var logoFiles embed.FS

func bundledLogo(name string) *ui.Bitmap {
	data, err := logoFiles.ReadFile("resources/logos/" + name + ".png")
	if err != nil {
		panic(err)
	}
	logo, err := ui.DecodeBitmap(data)
	if err != nil {
		panic(fmt.Errorf("decode %s logo: %w", name, err))
	}
	return logo
}

var remoteFolderLogo = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M13 19H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h4l3 3h7a2 2 0 0 1 2 2v4m-5 9l5-5m0 4.5V17h-4.5"/></svg>`))

var providerLogos = map[string]ui.ImageSource{
	"s3":         ui.MustParseSVG([]byte(`<svg viewBox="0 0 256 256"><defs><linearGradient id="s3g" x1="0%" x2="100%" y1="100%" y2="0%"><stop offset="0%" stop-color="#1b660f"/><stop offset="100%" stop-color="#6cae3e"/></linearGradient></defs><path fill="url(#s3g)" d="M0 0h256v256H0z"/><path fill="#fff" d="m194.675 137.256l1.229-8.652c11.33 6.787 11.478 9.59 11.475 9.667c-.02.016-1.952 1.629-12.704-1.015m-6.218-1.728c-19.584-5.926-46.857-18.438-57.894-23.654c0-.045.013-.086.013-.131c0-4.24-3.45-7.69-7.693-7.69c-4.237 0-7.687 3.45-7.687 7.69s3.45 7.69 7.687 7.69c1.862 0 3.552-.695 4.886-1.8c12.986 6.148 40.048 18.478 59.776 24.302l-7.801 55.059q-.033.225-.032.451c0 4.848-21.463 13.754-56.532 13.754c-35.44 0-57.13-8.906-57.13-13.754q0-.22-.028-.435l-16.3-119.062c14.108 9.712 44.454 14.85 73.478 14.85c28.979 0 59.273-5.12 73.41-14.802zM48 65.528c.23-4.21 24.428-20.73 75.2-20.73c50.764 0 74.966 16.516 75.2 20.73v1.437c-2.784 9.443-34.144 19.434-75.2 19.434c-41.127 0-72.503-10.023-75.2-19.479zm156.8.07c0-11.087-31.79-27.2-81.6-27.2c-49.812 0-81.6 16.113-81.6 27.2l.3 2.414l17.754 129.676c.426 14.503 39.1 19.91 63.526 19.91c30.31 0 62.512-6.969 62.928-19.9l7.668-54.07c4.265 1.02 7.776 1.542 10.595 1.542c3.785 0 6.345-.925 7.897-2.774c1.274-1.517 1.76-3.354 1.396-5.31c-.83-4.428-6.087-9.202-16.794-15.311l7.603-53.639z"/></svg>`)),
	"r2":         ui.MustParseSVG([]byte(`<svg viewBox="0 0 256 117"><path fill="#fbad41" d="M205.52 50.813c-.858 0-1.705.03-2.551.058q-.207.012-.398.094a1.42 1.42 0 0 0-.92.994l-3.628 12.672c-1.565 5.449-.983 10.48 1.646 14.174c2.41 3.416 6.42 5.421 11.289 5.655l19.679 1.194c.585.03 1.092.312 1.4.776a1.92 1.92 0 0 1 .2 1.692a2.5 2.5 0 0 1-2.134 1.662l-20.448 1.193c-11.11.515-23.062 9.58-27.255 20.633l-1.474 3.9a1.092 1.092 0 0 0 .967 1.49h70.425a1.87 1.87 0 0 0 1.81-1.365A51.2 51.2 0 0 0 256 101.828c0-28.16-22.582-50.984-50.449-50.984"/><path fill="#f6821f" d="m174.782 115.362l1.303-4.583c1.568-5.449.987-10.48-1.639-14.173c-2.418-3.417-6.424-5.422-11.296-5.656l-92.312-1.193a1.82 1.82 0 0 1-1.459-.776a1.92 1.92 0 0 1-.203-1.693a2.5 2.5 0 0 1 2.154-1.662l93.173-1.193c11.063-.511 23.015-9.58 27.208-20.633l5.313-14.04c.214-.596.27-1.238.156-1.86C191.126 20.51 166.91 0 137.96 0C111.269 0 88.626 17.403 80.5 41.596a27 27 0 0 0-19.156-5.359C48.549 37.524 38.25 47.946 36.979 60.88a27.9 27.9 0 0 0 .702 9.642C16.773 71.145 0 88.454 0 109.726c0 1.923.137 3.818.413 5.667c.115.897.879 1.57 1.783 1.568h170.48a2.22 2.22 0 0 0 2.106-1.63"/></svg>`)),
	"gh":         ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="currentColor" d="M12 .297c-6.63 0-12 5.373-12 12c0 5.303 3.438 9.8 8.205 11.385c.6.113.82-.258.82-.577c0-.285-.01-1.04-.015-2.04c-3.338.724-4.042-1.61-4.042-1.61C4.422 18.07 3.633 17.7 3.633 17.7c-1.087-.744.084-.729.084-.729c1.205.084 1.838 1.236 1.838 1.236c1.07 1.835 2.809 1.305 3.495.998c.108-.776.417-1.305.76-1.605c-2.665-.3-5.466-1.332-5.466-5.93c0-1.31.465-2.38 1.235-3.22c-.135-.303-.54-1.523.105-3.176c0 0 1.005-.322 3.3 1.23c.96-.267 1.98-.399 3-.405c1.02.006 2.04.138 3 .405c2.28-1.552 3.285-1.23 3.285-1.23c.645 1.653.24 2.873.12 3.176c.765.84 1.23 1.91 1.23 3.22c0 4.61-2.805 5.625-5.475 5.92c.42.36.81 1.096.81 2.22c0 1.606-.015 2.896-.015 3.286c0 .315.21.69.825.57C20.565 22.092 24 17.592 24 12.297c0-6.627-5.373-12-12-12"/></svg>`)),
	"oss":        ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="#ff6a00" d="M14.752 4.64h5.274C22.242 4.64 24 6.475 24 8.691V15.8a3.947 3.947 0 0 1-3.974 3.975h-5.274l1.299-1.835l3.822-1.222c.688-.23 1.146-.918 1.146-1.605v-5.81c0-.687-.458-1.375-1.146-1.605L16.05 6.475l-1.3-1.835zM2.98 15.111c0 .688.46 1.376 1.147 1.606l3.822 1.146l1.3 1.835H3.974A3.947 3.947 0 0 1 0 15.723V8.69c0-2.216 1.758-4.05 3.975-4.05h5.273L7.95 6.474L4.127 7.697c-.688.23-1.146.918-1.146 1.606z"/><path fill="#ff6a00" d="M16.051 11.213H8.025v1.835h8.026z"/></svg>`)),
	"cos":        ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="#00a3ff" d="M20.048 17.142c-.353.35-1.061.874-2.3.874h-7.605c2.3-2.186 4.245-4.023 4.422-4.198s.62-.612 1.061-.962c.885-.787 1.592-.874 2.211-.874c.885 0 1.592.35 2.211.874c1.238 1.137 1.238 3.149 0 4.286m1.504-5.685a4.97 4.97 0 0 0-3.626-1.574c-1.238 0-2.3.437-3.273 1.137c-.353.35-.884.7-1.326 1.224c-.354.35-7.96 7.696-7.96 7.696c.442.088.973.088 1.415.088h9.64c.708 0 1.238 0 1.769-.088a5.47 5.47 0 0 0 3.272-1.4c2.034-1.923 2.034-5.159.089-7.083"/><path fill="#00c8dc" d="M9.17 10.932c-.973-.7-1.946-1.05-3.095-1.05a4.97 4.97 0 0 0-3.626 1.575a5.054 5.054 0 0 0 .088 7.171c.884.787 1.769 1.225 2.83 1.312l2.034-1.924h-1.15c-1.15-.087-1.857-.437-2.299-.874a3.12 3.12 0 0 1-.088-4.373c.619-.612 1.326-.875 2.21-.875c.531 0 1.327.088 2.123.875c.354.35 1.327 1.05 1.68 1.4h.09l1.326-1.313v-.087c-.62-.612-1.592-1.4-2.123-1.837"/><path fill="#006eff" d="M18.456 8.745c-.972-2.623-3.537-4.46-6.456-4.46c-3.449 0-6.19 2.536-6.721 5.685c.265 0 .53-.088.884-.088s.796.088 1.15.088C7.755 7.783 9.7 6.21 12 6.21a4.9 4.9 0 0 1 4.422 2.798s.089.087.089 0c.619-.088 1.326-.263 1.945-.263q0 .132 0 0"/></svg>`)),
	"qn":         ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="#06aeef" d="M23.111 4.6a.91.91 0 0 0-.861.161A13.44 13.44 0 0 1 7.947 8.897L7.38 6.831a1.076 1.076 0 0 0-1.211-.698l.27 2.18c-1.816-.827-2.313-.946-3.587-2.45C2.674 5.729 1.263 4.472.89 4.6a11.9 11.9 0 0 0 5.892 6.497l.738 5.97s.33 2.286 2.473 2.286h4.586c2.144 0 2.474-2.286 2.474-2.286l.518-4.28c-1.393-.11-2.268.857-2.546 1.814c-.465 1.614-.465 1.716-.557 1.998c-.188.575-.806.644-.806.644h-2.753s-.617-.07-.806-.644c-.12-.371-.727-2.54-1.335-4.74a11.877 11.877 0 0 0 14.342-7.26V4.6z"/></svg>`)),
	"imgur":      ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="#1bb76e" d="M21.147 3.043c-.002-.113-.069-.182-.189-.191a14 14 0 0 0-.51-.045l-.162-.01a22 22 0 0 0-1.085-.046l-.217-.005q-.259-.004-.532-.004l-.189-.001q-.442 0-.919.01l-.106.003a56 56 0 0 0-.87.026l-.237.009q-.502.02-1.027.049l-.012.001q-.537.032-1.095.071l-.275.021q-.455.034-.92.076l-.25.021q-.57.053-1.156.115l-.242.027q-.479.053-.965.113l-.33.042q-.604.076-1.212.164a.6.6 0 0 0-.154.045a.3.3 0 0 0-.097.074l-.003.002c-.045.055-.047.12.004.179l.005.012l3.488 3.456l-6.629 6.596c-.069.067-.068.165 0 .251c.856 1.093 1.44 1.793 2.143 2.492c.699.703 1.398 1.286 2.493 2.143a.22.22 0 0 0 .132.051a.17.17 0 0 0 .119-.051l6.597-6.629l3.455 3.488a.14.14 0 0 0 .101.047c.096 0 .187-.118.212-.292c.746-5.141.882-10.051.634-12.31M15.87 24l6.356-6.357l.026-.026l.156-.155l-.006-.006a3.14 3.14 0 0 0 .822-1.711c.804-5.53.903-10.591.654-12.952a2.9 2.9 0 0 0-.834-1.812a2.96 2.96 0 0 0-1.816-.855C20.458.042 19.476 0 18.318 0c-2.999 0-6.667.284-10.063.777a3.14 3.14 0 0 0-1.887.991L0 8.137V24zm1.528-6.707c-.151 0-.563.405-.563.613a.1.1 0 0 1-.099.1a.1.1 0 0 1-.099-.1c0-.208-.411-.613-.563-.613a.1.1 0 0 1-.099-.1c0-.054.044-.098.099-.098c.152 0 .563-.404.563-.614c0-.055.044-.098.099-.098c.054 0 .099.043.099.098c0 .21.412.614.563.614a.1.1 0 0 1 0 .198M5.4 7.045c.197 0 .735-.528.735-.801a.13.13 0 0 1 .128-.129c.071 0 .128.058.128.129c0 .272.538.801.735.801c.071 0 .128.057.128.128a.13.13 0 0 1-.128.128c-.197 0-.735.528-.735.801a.13.13 0 0 1-.128.128a.13.13 0 0 1-.128-.128c0-.273-.538-.801-.735-.801a.128.128 0 0 1 0-.256m-3.99 3.26c0-.065.057-.098.119-.118c.69-.228 1.269-.8 1.403-1.554c.011-.064.053-.118.118-.118c.066 0 .107.054.119.118c.133.754.711 1.326 1.401 1.554c.062.02.118.053.118.118s-.056.098-.118.119c-.69.227-1.269.799-1.403 1.553c-.011.064-.053.119-.119.119c-.065 0-.106-.054-.118-.119c-.134-.754-.713-1.326-1.403-1.553c-.061-.022-.117-.054-.117-.119m1.565 9.307c-.113 0-.42.302-.42.459c0 .04-.034.073-.074.073a.074.074 0 0 1-.074-.073c0-.157-.307-.459-.42-.459a.074.074 0 0 1-.074-.073c0-.039.034-.073.074-.073c.113 0 .42-.302.42-.457c0-.042.033-.073.074-.073s.074.031.074.073c0 .155.307.457.42.457c.04 0 .073.034.073.073a.073.073 0 0 1-.073.073m.568-3.047c-.14 0-.521.375-.521.568a.092.092 0 1 1-.183 0c0-.193-.381-.568-.521-.568a.09.09 0 0 1-.091-.09c0-.051.041-.092.091-.092c.14 0 .521-.375.521-.568a.09.09 0 0 1 .092-.09a.09.09 0 0 1 .091.09c0 .193.381.568.521.568a.091.091 0 0 1 0 .182m3.334 4.382c-.203 0-.758.546-.758.827c0 .073-.06.133-.132.133a.133.133 0 0 1-.133-.133c0-.281-.555-.827-.758-.827a.134.134 0 0 1-.133-.133c0-.073.059-.132.133-.132c.204 0 .758-.545.758-.828c0-.071.06-.132.133-.132s.132.061.132.132c0 .283.555.828.758.828c.074 0 .133.059.133.132a.133.133 0 0 1-.133.133m1.922-.806c-1.086-.851-1.869-1.498-2.653-2.287c-.789-.784-1.436-1.566-2.287-2.654c-.626-.8-.566-1.897.144-2.607l.001-.001l.002-.001L9.364 7.26L7.149 5.066l-.003-.003l-.002-.003c-.52-.52-.7-1.27-.472-1.958c.148-.447.464-.802.867-1.049a2 2 0 0 1 .371-.19a2 2 0 0 1 .468-.131l.014-.004C11.746 1.24 15.363.96 18.317.96h.002c1.125 0 2.072.041 2.818.121c.469.046.903.249 1.228.576c.328.331.525.767.562 1.237c.243 2.311.144 7.253-.651 12.714c-.001.01-.006.016-.007.025a2.3 2.3 0 0 1-.18.586l-.018.042c-.333.699-1.001 1.163-1.771 1.163c-.51 0-.992-.2-1.358-.567l-.003-.002l-.004-.004l-2.192-2.215l-5.333 5.359l-.001.002h-.001a1.94 1.94 0 0 1-1.378.573c-.44 0-.877-.151-1.231-.429m2.576 2.09c-.139 0-.518.373-.518.566a.09.09 0 0 1-.091.09a.09.09 0 0 1-.09-.09c0-.193-.379-.566-.519-.566a.09.09 0 1 1 0-.18c.139 0 .519-.373.519-.566a.09.09 0 0 1 .09-.09c.05 0 .091.041.091.09c0 .193.379.566.518.566c.05 0 .091.039.091.09s-.04.09-.091.09m2.115-2.437c.248 0 .922-.662.922-1.003c0-.088.072-.161.161-.161c.088 0 .161.073.161.161c0 .341.674 1.003.921 1.003c.089 0 .161.073.161.161a.16.16 0 0 1-.161.161c-.247 0-.921.662-.921 1.005a.16.16 0 0 1-.161.162a.16.16 0 0 1-.161-.162c0-.343-.674-1.005-.922-1.005a.161.161 0 0 1 0-.322"/></svg>`)),
	"minio":      ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="currentColor" d="M13.207.006a2.16 2.16 0 0 0-1.62.582a2.15 2.15 0 0 0-.095 3.035l3.408 3.55a3.042 3.042 0 0 1-.663 4.688l-.463.239V7.285a15.42 15.42 0 0 0-8.018 10.487v.017l6.549-3.328v7.621L13.779 24V13.682l.897-.463a4.443 4.443 0 0 0 1.22-7.03l-3.37-3.525a.75.75 0 0 1 .037-1.055a.75.75 0 0 1 1.056.038l.467.486l-.006.006l4.07 4.244a.057.057 0 0 0 .082 0a.06.06 0 0 0 0-.07l-3.14-5.143l-.149.143l.149-.145C14.494.393 13.829.054 13.207.006m-.902 9.865v2.994l-4.152 2.149a14 14 0 0 1 2.767-3.928a14 14 0 0 1 1.385-1.215"/></svg>`)),
	"up":         ui.MustParseSVG([]byte(`<svg viewBox="0 0 23 23"><path fill="#00A0FF" d="M18.274976,2.45954421 L18.274976,2.45954421 C17.8473239,2.13772434 17.4044541,1.8506631 16.9496523,1.59801462 C16.6203965,1.41488338 16.2070975,1.50048296 15.9803883,1.80137849 L13.1284521,5.590414 L12.9250882,5.86070118 C12.616238,6.27106042 12.123046,6.49448399 11.6099673,6.47096572 C11.4228587,6.46249223 11.2357501,6.46422151 11.0493332,6.47615358 C9.61592918,6.56694102 8.22921585,7.25848194 7.29782316,8.495958 C6.54904292,9.49081544 6.22047885,10.6708793 6.28117674,11.8239662 C6.29207123,12.0318262 6.41191065,12.2215288 6.60126732,12.3074742 C6.99381493,12.4857635 7.29592095,12.8501237 7.37149068,13.3154742 C7.47836047,13.9743317 7.07370787,14.621257 6.43456428,14.8130347 C5.68094205,15.0387063 4.90708718,14.5771603 4.73727144,13.8230192 C4.64527349,13.4145622 4.75093278,13.0083533 4.9904387,12.7024428 C5.12324776,12.5328 5.18999815,12.3216543 5.17097602,12.1068772 C5.03989624,10.627993 5.43382728,9.09774905 6.39686588,7.81790551 C7.61186125,6.20379125 9.46081235,5.34969758 11.3362215,5.33863016 C11.697642,5.33655502 12.0369276,5.16397241 12.2542987,4.87518188 L14.8807362,1.38565847 C15.0863481,1.11260443 14.9533661,0.720229748 14.6254938,0.624081523 C10.227923,-0.666137725 5.30378507,0.785423778 2.35449017,4.62651076 C-1.46705589,9.60373773 -0.538430057,16.779923 4.42738363,20.6158221 C4.89204241,20.9748216 5.37537746,21.2917995 5.87306557,21.5683121 C6.20041915,21.7502328 6.61216181,21.6611747 6.8374876,21.3620084 L9.68942378,17.5729729 L9.89261472,17.3028587 C10.201465,16.8924994 10.6948299,16.6690759 11.2077357,16.6925941 C11.3948443,16.7008947 11.5821258,16.6993383 11.7685427,16.6874063 C13.2019467,16.5966188 14.58866,15.904905 15.5200527,14.6676019 C16.2688329,13.6727444 16.5972241,12.4926806 16.5366991,11.3395936 C16.5258046,11.1317336 16.4057923,10.9420311 16.2166085,10.8560856 C15.823888,10.6774505 15.5219549,10.3134361 15.4463852,9.84791271 C15.3395154,9.1892282 15.744168,8.5421299 16.3833116,8.35052517 C17.1367609,8.12485353 17.9107887,8.58639959 18.0804315,9.34054061 C18.1724294,9.74899763 18.0667701,10.1552066 17.8274372,10.461117 C17.6946281,10.6307599 17.6278777,10.8419055 17.6468998,11.0565097 C17.7778067,12.5355669 17.3840486,14.0658108 16.4208371,15.3454814 C15.2058417,16.9597686 13.3570635,17.8138623 11.4816543,17.8249297 C11.1200609,17.8270048 10.7809482,17.9995874 10.5635771,18.288378 L7.93713968,21.7777285 C7.7330841,22.0488803 7.86122409,22.4422925 8.18684838,22.537749 C12.6195236,23.840765 17.588623,22.3572117 20.5310007,18.447818 C24.3231489,13.4097202 23.3130738,6.25169243 18.274976,2.45954421"/></svg>`)),
	"see":        ui.MustParseSVG([]byte(`<svg viewBox="0 0 32 32"><defs><linearGradient id="seeg" x1="32" y1="0" x2="0" y2="32" gradientUnits="userSpaceOnUse"><stop stop-color="#52CFE1"/><stop offset="1" stop-color="#D8F14C"/></linearGradient></defs><rect width="32" height="32" rx="16" fill="url(#seeg)"/><path d="M16 0L16.9065 5.50311C17.7172 10.4251 21.5749 14.2828 26.4969 15.0936L32 16L26.4969 16.9065C21.5749 17.7172 17.7172 21.5749 16.9065 26.4969L16 32L15.0936 26.4969C14.2828 21.5749 10.4251 17.7172 5.50311 16.9065L0 16L5.50311 15.0936C10.4251 14.2828 14.2828 10.4251 15.0936 5.50311L16 0Z" fill="white"/></svg>`)),
	"dav":        remoteFolderLogo,
	"sftp":       remoteFolderLogo,
	"http":       ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 13h5m3 3V8h3a2 2 0 0 1 2 2v1a2 2 0 0 1-2 2h-3m8-5v8M9 16v-5.5a2.5 2.5 0 0 0-5 0V16"/></svg>`)),
	"local":      icons["i-folder"],
	"alist":      bundledLogo("alist"),      // github.com/AlistGo/logo/blob/main/logo.png
	"lsky":       bundledLogo("lsky"),       // github.com/lsky-org/lsky-pro/blob/master/public/favicon.ico
	"obs":        bundledLogo("obs"),        // huaweicloud.com/product/obs.html, OBS product icon
	"cloudinary": bundledLogo("cloudinary"), // cloudinary.com, cloudinary_web_favicon.png
	"imgbb":      bundledLogo("imgbb"),      // simgbb.com/images/favicon.png
	"imagekit":   bundledLogo("imagekit"),   // imagekit.io/light-icon.png

	// Cloudflare Docs product icon (src/icons/images.svg).
	"cloudflareimages": ui.MustParseSVG([]byte(`<svg viewBox="0 0 48 48"><path fill="currentColor" d="M42 8.94H6l-1.5 1.5v29.903l1.5 1.5h36l1.5-1.5V10.44zm-1.5 3v14.018l-6-4.913-1.965.06-3.81 3.51-4.073-3-1.852.06-10.5 8.775-4.8-3.3V11.94zm-33 26.903V30.81l3.975 2.775 1.815-.082 10.523-8.753 4.125 3 1.905-.105 3.75-3.472 6.907 5.655v9zm6.81-14.723a3 3 0 1 0 0-6 3 3 0 0 0 0 6"/></svg>`)),
	"uploadcare":       bundledLogo("uploadcare"), // uploadcare.com/favicon-96x96.png
	"chevereto":        bundledLogo("chevereto"),  // chevereto.com/content/themes/v4/img/favicon.png
}
