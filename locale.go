package main

import (
	"errors"
	"slices"
	"strings"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/native"
	"github.com/egoist/mygo/ui"
)

func languageSetting(c *ui.Context, chosen string, apply func(string)) {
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
	ui.Row(c.Key("language-row")).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.Language()).AccessHidden(true)
		selector := ui.SelectBase(c.Key("language"), &chosen)
		t := c.Theme()
		current.fillContent(c, selector.Trigger.Padding(6, 12).Radius(8).Gap(8).AlignItems(ui.Center)).
			Label(locales.Language()).Value(label(chosen)).
			Children(func() {
				ui.Text(c, label(chosen)).AccessHidden(true)
				drawIcon(c, iconDown, 12, t.TextMuted)
			})
		selector.Popup(func(panel ui.Element) {
			panel.Padding(4).Radius(8).Background(solidPane(t)).Border(1, t.Border)
			for _, tag := range tags {
				name := label(tag)
				// Item handles input as it is built. Keep its identity in this fixed list.
				item := selector.Item(tag).
					Padding(6, 10).Radius(6).Label(name)
				if item.Highlighted() {
					item.Background(t.SurfaceHover)
				}
				item.Children(func() { ui.Text(c, name).AccessHidden(true) })
			}
		})
		if selector.Trigger.Changed() {
			apply(chosen)
		}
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
