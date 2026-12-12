package main

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	titleBarHeight = 52
	headerHeight   = 72
	sidebarWidth   = 220
	windowRadius   = 26
	sidebarInset   = 8
	sectionLibrary = "library"
	sectionPlay    = "playlist"
	sectionSetting = "settings"
	sectionNearby  = "nearby"
)

func (a *application) navigate(page string) {
	a.section = page
	if a.page != nil {
		a.page.Set(page)
	}
}

func (a *application) view() {
	c := ui.Current()
	a.revision, a.live = ui.NewSignal(0), ui.NewSignal(0)
	a.page = ui.NewSignal(a.section)
	a.focus = ui.NewSignal(focusNone)
	ui.OnCleanup(func() { a.live = nil; a.revision = nil; a.page = nil; a.scroll = nil; a.focus = nil })
	for key, page := range map[ui.Key]string{ui.Key1: sectionLibrary, ui.Key2: sectionPlay, ui.Key3: sectionNearby, ui.Key4: sectionSetting, ui.KeyComma: sectionSetting} {
		ui.Shortcut(ui.Cmd, key, func() { a.navigate(page) })
	}
	ui.Shortcut(ui.Cmd, ui.KeyO, a.chooseImport)
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		a.navigate(sectionLibrary)
		if len(a.config.Media) > 0 {
			a.focus.Set(focusSearch)
		}
	})
	ui.Dynamic(func() {
		a.revision.Get()
		current = lookFor(a.prefs.Glass)
		t := a.prefs.theme(c.Theme(), c.Preferences())
		t.Radius = 7
		// Everything sits on glass: control faces, hovers, selections and lines
		// are tints of the text color, so what is under them shows through.
		t.Surface, t.SurfaceHover, t.SurfacePressed = t.Text.Alpha(0.06), t.Text.Alpha(0.08), t.Text.Alpha(0.12)
		if !c.Preferences().HighContrast {
			t.Border = t.Text.Alpha(0.12)
		}
		root := ui.Themed(&t).Style(style.FontSize(tahoe.TextSize(13)), style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip))
		if a.status != "" {
			c.Toast(a.status)
			a.status = ""
		}
		over := ui.NewSignal[float32](0)
		root.OnFileDrop(func(files []string) { a.importPaths(files, nil) }).OnFileDragOver(func(active bool) {
			if active {
				over.Set(1)
			} else {
				over.Set(0)
			}
		})
		hint := ui.AnimateTo(over.Get, ui.Smooth)
		root.Children(func() {
			ui.DynamicOn(func() string { a.live.Get(); return a.ambientID() }, func(string) { a.backdrop(current, 1) })
			overlay(ui.Row()).Style(style.Align(style.Stretch)).Children(func() {
				// The sidebar floats as a pane of Liquid Glass over the backdrop.
				current.fillPane(ui.Column().Style(style.Width(sidebarWidth), style.NoShrink(true), style.Margin(sidebarInset, 0, sidebarInset, sidebarInset), style.Radius(tahoe.ConcentricRadius(tahoe.WindowRadius(a.window, windowRadius), sidebarInset, 4)))).
					Children(func() { a.sidebar() })
				ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.Dynamic(func() {
						switch a.page.Get() {
						case sectionPlay:
							a.playlistView()
						case sectionSetting:
							a.settingsView()
						case sectionNearby:
							a.nearbyView()
						default:
							a.libraryView()
						}
					})
				})
			})
			ui.Dynamic(func() { dropHint(hint.Get()) })
		})
	})
	glassToasts()
}

// dropHint shows, as files are dragged over the window, that letting go
// imports them: the window dims and a pane of glass says so, by k, from 0
// to 1 as the files come over it.
func dropHint(k float32) {
	if k < 0.01 {
		return
	}
	overlay(ui.Box()).PassThrough(true).Style(style.Background(style.RGBA(0, 0, 0, 0.22*k)), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		pane := ui.Column().Style(style.Gap(10), style.Padding(28, 40), style.Radius(28), style.Align(style.Center), style.Opacity(k)).Style(style.Scale(0.94 + 0.06*k))
		current.fillControl(pane, glass.Glass{}).Style(style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: style.Palette.Accent.Alpha(0.6), Inset: true})).Children(func() {
			drawIcon(iconImport, 34, style.Palette.Accent)
			ui.Text(locales.DropToImport()).Style(style.FontSize(tahoe.TextSize(17)), style.FontWeight(style.Bold))
			ui.Text(locales.DropFormats()).Style(style.FontSize(tahoe.TextSize(12)), style.TextColor(style.Palette.TextMuted))
		})
	})
}

// glassToasts draws the window's toasts as capsules of glass rising from
// the bottom of the content, after it so the glass shows it through.
func glassToasts() {
	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(style.Padding(0, 0, 28, sidebarWidth+8), style.Align(style.Center), style.Gap(8))
	}, func(t ui.ToastParts) {
		current.fillControl(t.Root.Style(style.Padding(10, 20), style.Radius(999)), glass.Glass{}).Children(func() {
			ui.Text(t.Title).Style(style.FontWeight(600), style.TextColor(style.Palette.Text))
		})
	})
}

// backdrop fills its parent with the wallpaper now playing, blurred and
// toned as l says, for the glass to show through; scale shrinks the blur
// for a preview. Without glass it is the plain background.
func (a *application) backdrop(l *look, scale float32) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	if !l.glass || ui.Untrack(c.Preferences).ReduceTransparency {
		overlay(ui.Box()).Style(style.Background(solidBackground(t)))
		return
	}
	if bm := a.thumb(a.ambientID()); bm != nil {
		// Overscan so the blur does not fade in at the edges.
		over := 2 * l.blur * scale
		ui.Image(bm).Fit(ui.Cover).Style(style.Position(style.Absolute), style.Top(-over), style.Left(-over), style.Right(-over), style.Bottom(-over)).Blur(l.blur * scale).Cache()
	} else {
		overlay(ui.Box()).Style(ui.GradientFill(ui.LinearGradient{From: style.Palette.Accent.Alpha(0.35), To: style.Palette.Background, Angle: 135}))
	}
	overlay(ui.Box()).Style(style.Background(l.backdropTone(t)))
}

// ambientID is the video the backdrop shows: the one on the first display
// that reports playback, else the first of the playlist or the library.
func (a *application) ambientID() string {
	for _, d := range a.displays {
		if s := a.displayState(d.Identifier); s.ok {
			return s.media.ID
		}
	}
	if len(a.config.Playlist.VideoIDs) > 0 {
		return a.config.Playlist.VideoIDs[0]
	}
	if len(a.config.Media) > 0 {
		return a.config.Media[0].ID
	}
	return ""
}

func (a *application) sidebar() {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	ui.Box().Style(style.Height(titleBarHeight), style.NoShrink(true)).DragWindow()
	ui.Column().Style(style.Padding(0, 16, 14, 18), style.Gap(2)).Children(func() {
		ui.Text("Loopwall").Style(style.FontSize(tahoe.TextSize(17)), style.FontWeight(style.Bold))
		ui.Text(locales.LocalVideoWallpaper()).Style(style.FontSize(tahoe.TextSize(12)), style.TextColor(style.Palette.TextMuted))
	})
	ui.Column().Style(style.Grow(1)).Children(func() {
		setBadge, setAccent := "", false
		if updateAvailable() != "" {
			setBadge, setAccent = locales.UpdateBadge(), true
		}
		nav := glassNav(&a.section, []navItem{
			{id: sectionLibrary, icon: iconLibrary, label: locales.Library(), badge: strconv.Itoa(len(a.config.Media))},
			{id: sectionPlay, icon: iconPlaylist, label: locales.SidebarPlayback(), badge: strconv.Itoa(len(a.config.Playlist.VideoIDs))},
			{id: sectionNearby, icon: iconNearby, label: locales.NearbyMacs(), badge: a.nearbyBadge()},
			{id: sectionSetting, icon: iconSettings, label: locales.Settings(), badge: setBadge, accentBadge: setAccent},
		}, func() { a.navigate(a.section) })
		onChange(a.page.Get, func(page, _ string) {
			nav.Set(map[string]int{sectionPlay: 1, sectionNearby: 2, sectionSetting: 3}[page])
		})
	})
	// Live state of each display, always in view.
	ui.Column().Style(style.Padding(12, 14, 16, 14), style.Gap(10)).Children(func() {
		ui.Text(locales.NowPlaying()).Style(style.FontSize(tahoe.TextSize(11)), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
		if len(a.displays) == 0 {
			ui.Text(locales.NoDisplays()).Style(style.FontSize(tahoe.TextSize(12)), style.TextColor(style.Palette.TextMuted))
		}
		ui.Show(func() bool { a.live.Get(); return a.wallpaperStalled(time.Now()) }, func() {
			repair := ui.ButtonBase().Key("side-repair").Style(style.Width(style.Fill), style.Padding(8, 10), style.Radius(10), style.Gap(8), style.Align(style.Center), style.TextColor(style.Palette.Warning)).Label(locales.RepairWallpaper())
			repair.Style(style.Background(style.Palette.Warning.Alpha(0.16)), style.Hover(style.Background(style.Palette.Warning.Alpha(0.24))), style.Pressed(style.Background(style.Palette.Warning.Alpha(0.3))))
			repair.OnClick(func() { a.startWallpaperRepair() })
			repair.Children(func() {
				drawIcon(iconAlert, 15, style.Palette.Text)
				ui.Text(locales.RepairWallpaper()).Style(style.FontSize(tahoe.TextSize(12)), style.FontWeight(600), style.SingleLine(true))
			})
		})
		for _, d := range a.displays {
			state := a.liveDisplay(d.Identifier)
			row := ui.ButtonBase().Key("side-"+d.Identifier).Style(style.Width(style.Fill), style.Padding(6, 8), style.Radius(10), style.Gap(8), style.Align(style.Center)).
				Label(func() string { return locales.DisplayStatus(d.Name, state.Get().short()) }).Tooltip(locales.ViewPlayback())
			row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
			row.OnClick(func() { a.navigate(sectionPlay) })
			row.Children(func() {
				ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.NoShrink(true), style.Background(func() style.Color { return state.Get().color(t) }))
				ui.Column().Style(style.Gap(1), style.MinWidth(0), style.Grow(1)).Children(func() {
					ui.Text(d.Name).Style(style.FontSize(tahoe.TextSize(12)), style.FontWeight(600), style.SingleLine(true))
					ui.Text(func() string { return state.Get().short() }).Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				})
			})
		}
	})
}

// pageFrame lays out a page whose content scrolls under a floating header:
// the content blurs progressively as it reaches the top, and the header's
// title and glass buttons stay on it.
func pageFrame(title, subtitle string, actions func(), body func(top func() float32)) {
	c := ui.Current()
	bar := c.TitleBar().Get()
	minimum := max(float32(headerHeight), tahoe.TextSize(headerHeight))
	height := ui.NewSignal(minimum)
	ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		body(height.Get)
		layer := style.Of(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0))
		ui.Box().Style(layer, style.Height(height.Get)).PassThrough(true).
			Material(glass.Blur{Radius: 16, Mask: &ui.LinearGradient{From: style.RGB(0, 0, 0), To: style.Transparent, Angle: 180, Start: 0.85, End: 1}})
		// The backdrop's tone over it, so what scrolls under the title fades
		// out rather than shows through it, as a scroll edge does.
		edge := current.edgeTone(ui.Untrack(c.Theme))
		ui.Box().Style(layer, style.Height(height.Get), ui.GradientFill(ui.LinearGradient{From: edge, To: edge.Alpha(0), Angle: 180, Start: 0.75, End: 1})).PassThrough(true)
		header := ui.Column().Style(layer, style.MinHeight(minimum), style.Justify(style.Center), style.Gap(2), style.Padding(8, bar.Right+20, 14, 24)).DragWindow()
		size := header.Size()
		// Follow wrapped titles without rebuilding the scrolling controls.
		ui.Watch(size.Get, func(next, _ ui.Size) { height.Set(max(minimum, next.Height)) })
		header.Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(10), style.Width(style.Fill)).Children(func() {
				current.onBackdrop(ui.Text(title).Style(style.FontSize(tahoe.TextSize(20)), style.FontWeight(style.Bold), style.MinWidth(0), style.Grow(1)), false)
				if actions != nil {
					actions()
				}
			})
			if subtitle != "" {
				current.onBackdrop(ui.Text(subtitle).Style(style.FontSize(tahoe.TextSize(12)), style.Width(style.Fill)), true)
			}
		})
	})
}

// scrollBody is a page's scrolling column, starting under the header.
func (a *application) scrollBody(top func() float32, maxWidth float32, fn func()) {
	if a.scroll == nil {
		a.scroll = make(map[string]*ui.ScrollState)
	}
	if a.scroll[a.section] == nil {
		a.scroll[a.section] = ui.NewScrollState()
	}
	scroll := overlay(ui.ScrollView().TrackScroll(a.scroll[a.section]))
	ui.Effect(func() { scroll.ScrollbarInsets(style.Pad(top(), 0, 0, 0)) })
	padding := style.Dynamic(func() style.Attr { return style.Padding(top()+14, 24, 28, 24) })
	scroll.Children(func() {
		if maxWidth == 0 {
			ui.Column().Style(style.Width(style.Fill), padding, style.Gap(26)).Children(fn)
			return
		}
		// Centered in the pane, as System Settings centers its column.
		ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), padding).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(maxWidth), style.Gap(26)).Children(fn)
		})
	})
}

// --- formatting ---

// shortPath writes the home directory as ~, as Finder's path bar does.
func shortPath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// shorten cuts s to n characters, ending it with an ellipsis.
func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func clock(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	s := int(sec)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func resolution(w, h int64) string {
	switch {
	case w >= 7680 || h >= 4320:
		return "8K"
	case w >= 3840 || h >= 2160:
		return "4K"
	case h >= 1440:
		return "1440p"
	case h >= 1080:
		return "1080p"
	}
	return fmt.Sprintf("%d×%d", w, h)
}

func trimFloat(f float64) string {
	return strconv.FormatFloat(math.Round(f*100)/100, 'f', -1, 64)
}
