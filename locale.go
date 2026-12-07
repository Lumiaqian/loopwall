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
	"github.com/egoist/mygo/plugins/glass"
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
	t := c.Theme()
	size := tahoe.TextSize(c, 12)
	const padding, gap, iconSize = 16, 8, 13
	var widest float32
	for _, tag := range tags {
		width, _ := c.MeasureText(0, ui.Span{Text: label(tag), Size: size, Weight: 600})
		widest = max(widest, width)
	}
	menuWidth := max(136, widest+2*padding+gap+iconSize)
	ui.Row(c.Key("language-row")).Gap(10).AlignItems(ui.Center).Children(func() {
		current.onBackdrop(c, ui.Text(c, locales.Language()).FontSize(size).AccessHidden(true), true)
		selector := ui.SelectBase(c.Key("language"), &chosen)
		trigger := selector.Trigger.Width(menuWidth).Padding(8, padding).Radius(999).Gap(gap).AlignItems(ui.Center)
		current.fillControl(c, trigger, glass.Glass{Interactive: true}).
			Label(locales.Language()).Value(label(chosen)).
			Children(func() {
				ui.Text(c, label(chosen)).FontSize(size).FontWeight(600).Grow(1).SingleLine().AccessHidden(true)
				drawIcon(c, iconDown, iconSize, t.TextMuted).AccessHidden(true)
			})
		selector.Popup(func(panel ui.Element) {
			panel.AttachTo(trigger, ui.AnchorBottomEnd, ui.AnchorTopEnd).
				Width(menuWidth).Margin(6, 0, 0, 0).Padding(4).Radius(12).
				Background(solidPane(t)).Border(1, t.Border).Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18))
			for _, tag := range tags {
				name := label(tag)
				// Item handles input as it is built. Keep its identity in this fixed list.
				item := selector.Item(tag).FillWidth().AlignItems(ui.Center).Gap(gap).
					Padding(6, 12).Radius(8).Label(name)
				mark := t.Accent
				if item.Highlighted() {
					item.Background(t.Accent).TextColor(t.AccentText)
					mark = t.AccentText
				}
				item.Children(func() {
					ui.Text(c, name).FontSize(size).Grow(1).SingleLine().AccessHidden(true)
					if tag == chosen {
						drawIcon(c, iconCheck, iconSize, mark).AccessHidden(true)
					}
				})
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
