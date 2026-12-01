package main

import (
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// Building blocks the pages share.

// overlay makes e cover its parent, over what comes before it.
func overlay(e ui.Element) ui.Element { return e.Absolute().Top(0).Left(0).Right(0).Bottom(0) }

// sectionTitle heads a group of settings: an icon and a title, on the
// backdrop.
func sectionTitle(c *ui.Context, svg *ui.SVG, s string) {
	current.onBackdrop(c, ui.Row(c).Gap(6).AlignItems(ui.Center), true).Children(func() {
		drawIcon(c, svg, 14, c.Theme().Text)
		ui.Text(c, s).FontSize(tahoe.TextSize(c, 13)).Bold()
	})
}

// group is a rounded panel of rows, as System Settings draws them, on the
// content layer.
func group(c *ui.Context, fn func()) {
	current.fillContent(c, ui.Column(c).FillWidth().Radius(14)).Children(fn)
}

func groupRow(c *ui.Context, title, detail string, control func()) {
	t := c.Theme()
	ui.Row(c).Gap(16).AlignItems(ui.Center).Padding(12, 14).FillWidth().Children(func() {
		ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, title)
			if detail != "" {
				ui.Text(c, detail).FontSize(tahoe.TextSize(c, 11)).TextColor(t.TextMuted)
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(control)
	})
}

// glassButton is a capsule of interactive glass; prominent tints it with
// the accent, for the page's main action.
func glassButton(c *ui.Context, svg *ui.SVG, label string, prominent bool) ui.Element {
	return glassButtonKey(c, "glass-"+label, svg, label, prominent)
}

// glassButtonKey is glassButton with a caller-chosen key, so a button whose
// label changes in place (such as "复制" to "已复制") keeps its identity.
func glassButtonKey(c *ui.Context, key string, svg *ui.SVG, label string, prominent bool) ui.Element {
	t := c.Theme()
	g, fg := glass.Glass{Interactive: true}, t.Text
	if prominent {
		g.Tint, fg = t.Accent, t.AccentText
	}
	b := current.fillControl(c, ui.ButtonBase(c.Key(key)).Padding(8, 16).Gap(6).Radius(999), g).TextColor(fg).Label(label)
	b.Children(func() {
		if svg != nil {
			drawIcon(c, svg, c.Theme().FontSize, fg)
		}
		ui.Text(c, label).FontWeight(600).SingleLine()
	})
	return b
}

// switchRow leaves the visible title to the switch.
func switchRow(c *ui.Context, detail string, control func()) {
	ui.Column(c).FillWidth().Padding(12, 14).Gap(3).Children(func() {
		control()
		ui.Text(c, detail).FontSize(tahoe.TextSize(c, 11)).TextColor(c.Theme().TextMuted)
	})
}

func mediaPill(c *ui.Context, label string) ui.Element {
	if current.glass || c.Preferences().ReduceTransparency {
		return tahoe.MediaPill(c, label).PassThrough()
	}
	return mediaSurface(c, ui.Row(c).PassThrough().Radius(999).Padding(3, 9)).Children(func() { ui.Text(c, label).FontSize(tahoe.TextSize(c, 12)).FontWeight(600) })
}

// playlistBadge keeps the playlist order in the app accent.
func playlistBadge(c *ui.Context, text string) ui.Element {
	t := c.Theme()
	return current.fillControl(c, ui.Box(c).PassThrough().Padding(3, 9).Radius(999), glass.Glass{Tint: t.Accent}).Children(func() {
		ui.Text(c, text).FontSize(tahoe.TextSize(c, 11)).FontWeight(600).TextColor(t.AccentText)
	})
}

func iconButton(c *ui.Context, svg *ui.SVG, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(label)).Size(28, 28).Radius(6).Center().TextColor(t.TextMuted).Label(label).Tooltip(label)
	switch {
	case b.Pressed():
		b.Background(t.SurfacePressed).TextColor(t.Text)
	case b.Hovered():
		b.Background(t.SurfaceHover).TextColor(t.Text)
	}
	b.Children(func() { drawIcon(c, svg, 15, c.Theme().Text) })
	return b
}

func thumbBox(c *ui.Context, bm *ui.Bitmap, w, h, r float32) ui.Element {
	t := c.Theme()
	return ui.Box(c).Size(w, h).Shrink(0).Radius(r).Clip().Background(t.SurfaceHover).Center().TextColor(t.TextMuted).Children(func() {
		if bm != nil {
			ui.Image(c, bm).Size(w, h).Fit(ui.Cover)
		} else {
			drawIcon(c, iconFilm, c.Theme().FontSize, c.Theme().TextMuted)
		}
	})
}

func emptyState(c *ui.Context, svg *ui.SVG, title, detail string, action ...func()) {
	t := c.Theme()
	ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(40).Children(func() {
		ui.Box(c).Size(64, 64).Radius(18).Center().Background(t.Accent.Alpha(0.12)).TextColor(t.Accent).Children(func() {
			drawIcon(c, svg, 28, t.Accent)
		})
		ui.Text(c, title).FontSize(tahoe.TextSize(c, 16)).Bold()
		ui.Text(c, detail).FontSize(tahoe.TextSize(c, 12)).TextColor(t.TextMuted)
		if len(action) > 0 && action[0] != nil {
			ui.Box(c).Margin(6, 0, 0, 0).Children(action[0])
		}
	})
}
