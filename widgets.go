package main

import (
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Building blocks the pages share.

// overlay makes e cover its parent, over what comes before it.
func overlay(e ui.Element) ui.Element {
	return e.Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0))
}

// sectionTitle heads a group of settings: an icon and a title, on the
// backdrop.
func sectionTitle(svg *ui.SVG, s string) {
	current.onBackdrop(ui.Row().Style(style.Gap(6), style.Align(style.Center)), true).Children(func() {
		drawIcon(svg, 14, style.Palette.Text)
		ui.Text(s).Style(style.FontSize(tahoe.TextSize(13)), style.FontWeight(style.Bold))
	})
}

// group is a rounded panel of rows, as System Settings draws them, on the
// content layer.
func group(fn func()) {
	current.fillContent(ui.Column().Style(style.Width(style.Fill), style.Radius(14))).Children(fn)
}

func groupRow(title, detail string, control func()) {
	ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Padding(12, 14), style.Width(style.Fill)).Children(func() {
		ui.Column().Style(style.Gap(3), style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Text(title)
			if detail != "" {
				ui.Text(detail).Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(style.Palette.TextMuted))
			}
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(control)
	})
}

// glassButton is a capsule of interactive glass; prominent tints it with
// the accent, for the page's main action.
func glassButton(key string, svg *ui.SVG, label string, prominent bool) ui.Element {
	g, fg := glass.Glass{Interactive: true}, style.Palette.Text
	if prominent {
		g.Tint, fg = style.Palette.Accent, style.Palette.AccentText
	}
	b := current.fillControl(ui.ButtonBase().Key(key).Style(style.Padding(8, 16), style.Gap(6), style.Radius(999)), g).Style(style.TextColor(fg)).Label(label)
	b.Children(func() {
		if svg != nil {
			drawIcon(svg, tahoe.TextSize(13), fg)
		}
		ui.Text(label).Style(style.FontWeight(600), style.SingleLine(true))
	})
	return b
}

// switchRow leaves the visible title to the switch.
func switchRow(detail string, control func()) {
	ui.Column().Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(3)).Children(func() {
		control()
		ui.Text(detail).Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(style.Palette.TextMuted))
	})
}

func mediaPill(label string) ui.Element {
	c := ui.Current()
	if current.glass || ui.Untrack(c.Preferences).ReduceTransparency {
		return tahoe.MediaPill(label).PassThrough(true)
	}
	return mediaSurface(ui.Row().PassThrough(true).Style(style.Radius(999), style.Padding(3, 9))).Children(func() { ui.Text(label).Style(style.FontSize(tahoe.TextSize(12)), style.FontWeight(600)) })
}

// playlistBadge keeps the playlist order in the app accent.
func playlistBadge(text string) ui.Element {
	return current.fillControl(ui.Box().PassThrough(true).Style(style.Padding(3, 9), style.Radius(999)), glass.Glass{Tint: style.Palette.Accent}).Children(func() {
		ui.Text(text).Style(style.FontSize(tahoe.TextSize(11)), style.FontWeight(600), style.TextColor(style.Palette.AccentText))
	})
}

func iconButton(key string, svg *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase().Key(key).Style(style.Width(28), style.Height(28), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.TextColor(style.Palette.TextMuted)).Label(label).Tooltip(label)
	b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
	b.Children(func() { drawIcon(svg, 15, style.Palette.Text) })
	return b
}

func thumbBox(bm *ui.Bitmap, w, h, r float32) ui.Element {
	c := ui.Current()
	return ui.Box().Style(style.Width(w), style.Height(h), style.NoShrink(true), style.Radius(r), style.Overflow(style.Clip), style.Background(style.Palette.SurfaceHover), style.Align(style.Center), style.Justify(style.Center), style.TextColor(style.Palette.TextMuted)).Children(func() {
		if bm != nil {
			ui.Image(bm).Fit(ui.Cover).Style(style.Width(w), style.Height(h))
		} else {
			drawIcon(iconFilm, ui.Untrack(c.Theme).FontSize, style.Palette.TextMuted)
		}
	})
}

func emptyState(svg *ui.SVG, title, detail string, action ...func()) {
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(10), style.Padding(40)).Children(func() {
		ui.Box().Style(style.Width(64), style.Height(64), style.Radius(18), style.Align(style.Center), style.Justify(style.Center), style.Background(style.Palette.Accent.Alpha(0.12)), style.TextColor(style.Palette.Accent)).Children(func() {
			drawIcon(svg, 28, style.Palette.Accent)
		})
		ui.Text(title).Style(style.FontSize(tahoe.TextSize(16)), style.FontWeight(style.Bold))
		ui.Text(detail).Style(style.FontSize(tahoe.TextSize(12)), style.TextColor(style.Palette.TextMuted))
		if len(action) > 0 && action[0] != nil {
			ui.Box().Style(style.Margin(6, 0, 0, 0)).Children(action[0])
		}
	})
}
