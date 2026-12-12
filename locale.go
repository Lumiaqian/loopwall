package main

import (
	"errors"
	"slices"
	"strings"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/native"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func languageSetting(chosen string, apply func(string)) {

	tags := append([]string{""}, locales.Catalog.Languages()...)
	if !slices.Contains(tags, chosen) {
		chosen = i18n.Match([]string{chosen}, tags[1:])
	}
	label := func(tag string) string {
		if tag == "" {
			return locales.FollowSystem()
		}
		return i18n.Autonym(tag)
	}
	names := make([]string, len(tags))
	for i, tag := range tags {
		names[i] = label(tag)
	}
	choice := ui.NewSignal(max(0, slices.Index(tags, chosen)))
	onChange(choice.Get, func(i, _ int) { apply(tags[i]) })
	ui.Row().Key("language-row").Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		current.onBackdrop(ui.Text(locales.Language()).Style(s.FontSize(tahoe.TextSize(12))).AccessHidden(true), true)
		tahoe.Select(choice, tahoe.SelectOptions{Key: "language", Label: locales.Language(), Options: names, MinWidth: max(136, tahoe.TextSize(132)), Chevron: iconDown, Check: iconCheck})
	})
}

func themeDisplayName(name string) string {
	if name == "" || name == catalog.DefaultThemeName {
		return locales.DefaultTheme()
	}
	return name
}

func runtimeErrorText(issue catalog.RuntimeError, fallback string) string {
	switch issue.Kind {
	case "decodeFailed":
		detail := issue.Detail
		if detail == "" {
			detail = locales.NativeDecodeFailed()
		}
		return locales.DecodeVideoFailed(issue.Name, detail)
	case "noPlayableVideos":
		return locales.NoPlayableVideos()
	case "unverifiedCallers":
		return locales.UnverifiedCallerNotice(issue.Count)
	}
	return fallback
}

// problemText is the presentation boundary for known local errors. Details
// from the OS, the filesystem and other external sources remain diagnostic text.
func problemText(err error) string {
	var schema catalog.UnsupportedSchemaError
	switch {
	case errors.Is(err, catalog.ErrInvalidAdvance):
		return locales.InvalidCatalogAdvanceMode()
	case errors.Is(err, catalog.ErrInvalidInterval):
		return locales.InvalidCatalogInterval()
	case errors.Is(err, catalog.ErrInvalidMedia):
		return locales.InvalidCatalogMedia()
	case errors.Is(err, catalog.ErrInvalidDimensions):
		return locales.InvalidCatalogDimensions()
	case errors.Is(err, catalog.ErrInvalidTheme):
		return locales.InvalidCatalogTheme()
	case errors.Is(err, catalog.ErrInvalidPlaylist):
		return locales.InvalidCatalogPlaylist()
	case errors.Is(err, catalog.ErrInvalidPin):
		return locales.InvalidCatalogPin()
	case errors.Is(err, catalog.ErrUnsupportedVideo):
		return locales.UnsupportedVideoFormat()
	case errors.As(err, &schema):
		return locales.UnsupportedCatalogSchema(int(schema))
	}

	var failure *native.Error
	if errors.As(err, &failure) && failure.Domain == "Loopwall" {
		switch failure.Number {
		case 1:
			return locales.NoVideoTrack()
		case 2:
			return locales.InvalidVideoSizeOrDuration()
		case 3:
			return locales.ThumbnailWriteFailed()
		case 4:
			return locales.ThumbnailSaveFailed()
		case 10:
			return locales.DeviceIDTooLong()
		case 11:
			return locales.InvalidPort()
		}
	}
	return err.Error()
}

// The native sharing bridge carries Bonjour diagnostics as strings. Interpret
// the known values here so the app can switch language without a bridge change.
func bonjourProblem(detail string) string {
	switch detail {
	case "本地网络权限未开启":
		return locales.LocalNetworkDenied()
	case "局域网中已有同名的服务":
		return locales.BonjourNameConflict()
	case "系统的 Bonjour 服务没有运行":
		return locales.BonjourUnavailable()
	}
	if code, ok := strings.CutPrefix(detail, "Bonjour 错误（"); ok {
		if code, ok := strings.CutSuffix(code, "）"); ok {
			return locales.BonjourError(code)
		}
	}
	return detail
}
