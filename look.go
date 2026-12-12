package main

import (
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// look is how much Liquid Glass the window shows (prefs.Glass): what the
// backdrop shows of the wallpaper, and what fills panes and controls.
type look struct {
	key          string
	label, about func() string
	glass        bool        // false: a plain background and solid surfaces
	blur         float32     // how much the backdrop blurs the wallpaper
	tone, dark   float32     // how far the backdrop fades toward the theme's background, light and dark
	pane         glass.Glass // the glass of the sidebar, the one large pane of glass
	// The content layer (groups, cards) is no glass, as Apple keeps Liquid
	// Glass to the controls and navigation floating over content: a
	// standard material, the backdrop blurred by contentBlur under the
	// theme's background at content.
	content, contentBlur float32
}

// looks are the choices of prefs.Glass, in the order the settings show them.
// The more glass, the more of the wallpaper the glass has to bend: its
// refraction shows only over detail.
var looks = []look{
	{key: "none", label: locales.LookNone, about: locales.LookNoneDetail},
	{key: "", label: locales.LookStandard, about: locales.LookStandardDetail, glass: true, blur: 32, tone: 0.38, dark: 0.38, pane: glass.Glass{Clarity: 0.3}, content: 0.5},
	{key: "max", label: locales.LookMax, about: locales.LookMaxDetail, glass: true, blur: 8, tone: 0.2, dark: 0.42, pane: glass.Glass{Clarity: 0.5}, content: 0.45, contentBlur: 24},
}

// current is the look of the frame being built; view sets it first. The
// app has one window, built on the main thread.
var current = &looks[1]

func lookFor(key string) *look {
	for i := range looks {
		if looks[i].key == key {
			return &looks[i]
		}
	}
	return &looks[1]
}

// Solid surfaces of the look without glass, as grouped settings draw them:
// panes on a gray background, controls raised on panes.
func solidBackground(t *ui.Theme) s.Color { return pick(t, s.RGB(242, 242, 247), s.RGB(28, 28, 30)) }
func solidPane(t *ui.Theme) s.Color       { return pick(t, s.RGB(255, 255, 255), s.RGB(44, 44, 46)) }
func solidRaised(t *ui.Theme) s.Color     { return pick(t, s.RGB(255, 255, 255), s.RGB(72, 72, 76)) }

func pick(t *ui.Theme, light, dark s.Color) s.Color {
	if t.Dark {
		return dark
	}
	return light
}

// fillPane fills a large pane: the look's glass, or a solid card.
func (l *look) fillPane(e ui.Element) ui.Element {
	c := ui.Current()
	prefs := ui.Untrack(c.Preferences)
	if prefs.HighContrast {
		e.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	}
	if l.glass && !prefs.ReduceTransparency {
		return e.Material(l.pane)
	}
	t := ui.Untrack(c.Theme)
	if !prefs.HighContrast {
		e.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(0.06)))
	}
	return e.Style(s.Background(solidPane(t)))
}

// fillContent fills a pane of the content layer, a group or a card: the
// look's standard material, or a solid card.
func (l *look) fillContent(e ui.Element) ui.Element {
	c := ui.Current()
	prefs := ui.Untrack(c.Preferences)
	t := ui.Untrack(c.Theme)
	if !l.glass || prefs.ReduceTransparency {
		return l.fillPane(e)
	}
	rim := s.Palette.Text.Alpha(0.07)
	if prefs.HighContrast {
		rim = s.Palette.Border
	}
	return e.Material(contentMaterial{blur: l.contentBlur, tint: l.contentTint(t)}).
		Style(s.BorderWidth(1), s.BorderColor(rim))
}

// contentMaterial is a standard material: what is under it blurred, if at
// all, under a tint of the background; opaque with Reduce Transparency.
type contentMaterial struct {
	blur float32
	tint s.Color
}

func (m contentMaterial) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	tint := m.tint
	if p.Preferences().ReduceTransparency {
		tint.A = 255
	} else if m.blur > 0 {
		glass.Blur{Radius: m.blur}.PaintMaterial(p, box, radii)
	}
	p.FillRadii(box, radii, tint)
}

// backdropTone is the tone over the blurred wallpaper: it lightens it in
// light mode and darkens it in dark mode, as far as the look says.
func (l *look) backdropTone(t *ui.Theme) s.Color {
	return pick(t, s.RGBA(255, 255, 255, 1.1*l.tone), s.RGBA(0, 0, 0, l.dark))
}

// contentTint is the tint of the content layer's material.
func (l *look) contentTint(t *ui.Theme) s.Color {
	return pick(t, s.RGBA(255, 255, 255, l.content), s.RGBA(28, 28, 30, l.content))
}

// edgeTone is the color that content fades into under the page's title:
// the backdrop's tone, deeper, or without glass the plain background.
func (l *look) edgeTone(t *ui.Theme) s.Color {
	if !l.glass {
		return solidBackground(t)
	}
	return pick(t, s.RGBA(255, 255, 255, min(1, 1.6*l.tone)), s.RGBA(0, 0, 0, min(1, 1.3*l.dark)))
}

var solidMedia = s.RGB(32, 32, 36)

func mediaSurface(e ui.Element) ui.Element {
	c := ui.Current()
	prefs := ui.Untrack(c.Preferences)
	if current.glass || prefs.ReduceTransparency {
		return tahoe.MediaGlass(e)
	}
	if prefs.HighContrast {
		e.Style(s.BorderWidth(1), s.BorderColor(s.RGB(255, 255, 255)))
	}
	return e.Style(s.Background(solidMedia), s.TextColor(s.RGB(255, 255, 255)))
}

// fillControl fills a control with g, or without glass, with its tint or a
// raised surface.
func (l *look) fillControl(e ui.Element, g glass.Glass) ui.Element {
	c := ui.Current()
	prefs := ui.Untrack(c.Preferences)
	if prefs.HighContrast {
		e.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	}
	t := ui.Untrack(c.Theme)
	g.Tint = t.Resolve(g.Tint)
	if prefs.ReduceTransparency {
		bg := solidRaised(t)
		if g.Tint.A > 0 && !isWhite(g.Tint) {
			bg = bg.MixOklab(g.Tint.Alpha(1), float32(g.Tint.A)/255)
		}
		return e.Style(s.Background(bg))
	}
	switch {
	case l.glass:
		return e.Material(g)
	case g.Tint.A > 0 && !isWhite(g.Tint):
		return e.Style(s.Background(g.Tint))
	}
	return e.Style(s.Background(solidRaised(t)), s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.12)}))
}

// onBackdrop styles text set straight on the backdrop, which glass leaves
// light in places and dark in others: a firmer color, and a soft halo of
// the theme's background that keeps it apart from the wallpaper. muted is
// for secondary text.
func (l *look) onBackdrop(e ui.Element, muted bool) ui.Element {
	c := ui.Current()
	switch {
	case ui.Untrack(c.Preferences).HighContrast:
		return e.Style(s.TextColor(s.Palette.Text))
	case !l.glass && muted:
		return e.Style(s.TextColor(s.Palette.TextMuted))
	case !l.glass:
		return e
	case muted:
		e.Style(s.TextColor(s.Palette.Text.Alpha(0.72)))
	}
	return e.Style(ui.TextShadow(0, 0, 6, s.Palette.Background.Alpha(0.75)))
}

func isWhite(c s.Color) bool { return c.R == 255 && c.G == 255 && c.B == 255 }
