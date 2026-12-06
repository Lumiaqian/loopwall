package main

import (
	"math"

	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// lensRim is the hairline that lights a lens's edge as it swells.
func lensRim(l float32) ui.Color { return ui.RGBA(255, 255, 255, 0.45*l) }

func lensPosition(c *ui.Context, e ui.Element, key string, target float32) float32 {
	if c.Preferences().ReduceMotion {
		return target
	}
	return e.AnimateTo(key, target, ui.Smooth)
}

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

const segmentTrackHeight = 34

// Keep the SDK's radio and drag behavior with Loopwall's three looks. The
// pressed radio and the visible lens have separate positions during a gesture.
func glassSegmented(c *ui.Context, key string, selected *int, label string, labels ...string) bool {
	if len(labels) == 0 {
		return false
	}
	const inset, magnify, dragThreshold = 3, 0.08, 3
	const position = "segment-position"
	before := *selected
	size := tahoe.TextSize(c, 12)
	height := tahoe.TextSize(c, segmentTrackHeight) - 2*inset
	var widest float32
	for _, name := range labels {
		w, _ := c.MeasureText(0, ui.Span{Text: name, Size: size * (1 + magnify), Weight: 600})
		widest = max(widest, w)
	}
	width := float32(math.Ceil(float64(widest + tahoe.TextSize(c, 22))))
	travel := float32(len(labels)-1) * width
	rtl := c.Direction() == ui.RightToLeft
	visualIndex := func(i int) int {
		if rtl {
			return len(labels) - 1 - i
		}
		return i
	}
	prefs := c.Preferences()
	t := c.Theme()
	translucent := current.glass && !prefs.ReduceTransparency
	background, border := t.Text.Alpha(0.06), t.Text.Alpha(0.07)
	if !translucent {
		background = solidBackground(t).Mix(t.Text, 0.06)
	}
	if prefs.HighContrast {
		border = t.Border
	}
	parts := behaviors.SegmentedGroup(c.Key(key), selected, behaviors.SegmentedGroupOptions{Label: label, Labels: labels})
	track := parts.Track.Size(travel+width+2*inset, height+2*inset).Padding(inset).Radius(999).Background(background).Border(1, border)
	displayed := ui.Local(track, position, func() float32 { return float32(visualIndex(*selected)) * width })
	track.Children(func() {
		items := make([]ui.Element, len(labels))
		var drag behaviors.TrackDragResult
		for i := range labels {
			item := parts.Segment(i).Size(width, height).Shrink(0).Radius(999).ZIndex(1)
			items[i] = item
			d := behaviors.TrackDrag(c, item, "segment-drag", *displayed, false, behaviors.TrackDragOptions{Max: travel, Threshold: dragThreshold})
			if d.Active || d.Released {
				drag = d
			}
		}
		if drag.WasDrag {
			*selected = visualIndex(int(drag.Pos/width + 0.5))
			items[*selected].Focus(ui.FocusOptions{PreventScroll: true})
		}
		target := float32(visualIndex(*selected)) * width
		dragging := drag.Active && drag.Moved > dragThreshold
		if dragging {
			// Update the same channel the spring uses on release, so its first
			// frame starts where the user last saw the lens.
			*displayed = track.Jump(position, drag.Pos)
		} else if target == *displayed {
			track.Jump(position, target)
		} else {
			spring := ui.Smooth
			// A new destination starts from the displayed position without
			// carrying the previous segment's or pointer's momentum.
			spring.Spring.Velocity = target - *displayed
			*displayed = min(travel, max(0, track.AnimateTo(position, target, spring)))
		}
		var swell float32
		if translucent {
			var goal float32
			if !prefs.ReduceMotion && (dragging || items[*selected].Pressed() || absf(*displayed-target) > 0.3) {
				goal = 1
			}
			swell = track.AnimateTo("segment-swell", goal, ui.Smooth)
		}
		outset := 2 * swell
		lens := ui.Box(c).Absolute().Left(inset+*displayed-outset).Top(inset-outset).
			Size(width+2*outset, height+2*outset).Radius(999).PassThrough()
		if translucent {
			g := glass.Glass{Tint: t.Text.Alpha(0.12 * (1 - swell))}
			if swell > 0.3 {
				g.Style = glass.Clear
			}
			lens.Material(g).InsetShadow(0, 0, 0, 1, lensRim(swell))
		} else {
			lens.Background(solidRaised(t)).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.12))
		}
		for i, name := range labels {
			checked := i == *selected
			items[i].Checked(checked).Children(func() {
				distance := absf(float32(visualIndex(i))*width-*displayed) / width
				scale := 1 + magnify*swell*max(0, 1-distance)
				text := ui.Text(c, name).FontSize(size * scale).FontWeight(500).NoWrap()
				if checked {
					text.FontWeight(600)
				} else if translucent {
					current.onBackdrop(c, text, true)
				} else if !prefs.HighContrast {
					text.TextColor(t.TextMuted)
				}
			})
		}
	})
	return *selected != before
}

const switchWidth = 48

func glassSwitch(c *ui.Context, key string, on *bool, label string) bool {
	if current.glass || c.Preferences().ReduceTransparency {
		return tahoe.Switch(c, key, on, label)
	}
	t := c.Theme()
	track := behaviors.SwitchTrack(c.Key(key), on, behaviors.SwitchTrackOptions{Label: label, Max: switchWidth - 2*3 - 20})
	track.Switch.AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Text(c, label).FontSize(tahoe.TextSize(c, 12.5)).Grow(1)
		ui.Box(c).Size(switchWidth, 26).Radius(13).Background(solidPane(t).Mix(t.Text, 0.32).MixOklab(t.Accent, track.Progress)).Border(1, t.Border).Children(func() {
			ui.Box(c).Absolute().Top(3).Left(3+track.Target).Size(20, 20).Radius(10).Background(ui.RGB(255, 255, 255)).PassThrough()
		})
	})
	return track.Changed
}

// navItem is a page of the sidebar's navigation.
type navItem struct {
	id          string
	icon        *ui.SVG
	label       string
	badge       string // a count or update tag after the label, if any
	accentBadge bool
}

// glassNav is the sidebar's navigation in the Liquid Glass style: a lens
// of glass tinted with the accent under the page chosen, which slides to
// the next one chosen, swelling into clear glass on the way, as a tab
// bar's does. Up and Down choose too. It reports whether *selected changed.
func glassNav(c *ui.Context, selected *string, items []navItem) bool {
	t := c.Theme()
	const rowH, gap, inset = 34, 2, 10
	from := *selected
	at := 0
	for i, it := range items {
		if it.id == *selected {
			at = i
		}
	}
	nav := behaviors.NavList(c.Key("nav"), &at, len(items), behaviors.NavListOptions{
		Label: locales.Navigation(),
	})
	nav.Root.Gap(gap).Padding(0, inset)
	*selected = items[at].id
	target := float32(at * (rowH + gap))
	y := lensPosition(c, nav.Root, "lens", target)
	var swell float32
	if absf(y-target) > 0.5 {
		swell = 1
	}
	l := lensPosition(c, nav.Root, "swell", swell)
	if !current.glass || c.Preferences().ReduceMotion || c.Preferences().ReduceTransparency {
		l = 0
	}
	nav.Root.Children(func() {
		lens := ui.Box(c).Absolute().Top(y - l*3).Left(inset - l*4).Right(inset - l*4).Height(rowH + l*6).Radius(12).PassThrough().ZIndex(0)
		g := glass.Glass{Tint: t.Accent.Alpha(0.24 * (1 - l))}
		if l > 0.3 {
			g.Style = glass.Clear
		}
		current.fillControl(c, lens, g).InsetShadow(0, 0, 0, 1, lensRim(l))
		for i, it := range items {
			on := i == at
			b := nav.Item(c.Key("nav-"+it.id), i, it.label).Height(rowH).Padding(0, 10).Gap(10).Radius(12).AlignItems(ui.Center).
				ZIndex(1) // over the lens, which is placed Absolute
			if b.Hovered() && !on {
				b.Background(t.SurfaceHover)
			}
			b.Children(func() {
				drawIcon(c, it.icon, 16, t.Accent)
				name := ui.Text(c, it.label).Grow(1).SingleLine()
				if on {
					name.FontWeight(600)
				}
				if it.badge != "" {
					if it.accentBadge {
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(6, 6).Radius(3).Background(t.Accent)
							ui.Text(c, it.badge).FontSize(tahoe.TextSize(c, 11)).FontWeight(600).TextColor(t.Accent)
						})
					} else {
						ui.Text(c, it.badge).FontSize(tahoe.TextSize(c, 11)).FontWeight(600).TextColor(t.TextMuted)
					}
				}
			})
		}
	})
	*selected = items[at].id
	return *selected != from
}
