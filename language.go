package main

import (
	"embed"
	"io/fs"
	"time"

	"github.com/egoist/mygo/i18n"
	_ "github.com/egoist/mygo/locales/ja"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	_ "github.com/egoist/mygo/locales/zh-Hant"
)

//go:embed locales/*.json
var translations embed.FS

var catalog = func() *i18n.Catalog {
	messages, err := fs.Sub(translations, "locales")
	if err != nil {
		panic(err)
	}
	c, err := i18n.NewCatalog(messages, "en")
	if err != nil {
		panic(err)
	}
	i18n.Register(c)
	return c
}()

var languages = []struct{ tag, name string }{
	{"zh-Hans", "简体中文"},
	{"zh-Hant", "繁體中文"},
	{"en", "English"},
	{"ja", "日本語"},
	{"ko", "한국어"},
	{"fr", "Français"},
	{"de", "Deutsch"},
	{"es", "Español"},
	{"pt-BR", "Português (Brasil)"},
	{"ru", "Русский"},
}

func (s *state) t(key string, values ...any) string {
	var args map[string]any
	if len(values) != 0 {
		args = map[string]any{"value": values[0]}
		if len(values) > 1 {
			args["detail"] = values[1]
		}
	}
	return catalog.Format(s.language(), key, args)
}

func (s *state) language() string {
	if s.locale == "" {
		return "zh-Hans"
	}
	return s.locale
}

func (s *state) statusMessage() string {
	if s.status == "" {
		return ""
	}
	switch s.status {
	case "exportError":
		return s.t(s.status, s.statusDetail)
	case "linksChecked":
		return s.t(s.status, s.checkedLinks, s.brokenLinks)
	}
	return s.t(s.status)
}

func (s *state) dateLabel(day string) string {
	switch day {
	case "今天":
		return s.t("today")
	case "昨天":
		return s.t("yesterday")
	}
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return i18n.FormatDate(s.language(), date, i18n.DateOptions{Skeleton: "MMMEd"})
}

func (s *state) providerName(p provider) string {
	if p.nameKey != "" {
		return s.t(p.nameKey)
	}
	return p.name
}

func (s *state) providerDetail(p provider) string {
	if p.domain != "" {
		return p.domain
	}
	if p.bucket != "" {
		return p.bucket
	}
	return p.endpoint
}
