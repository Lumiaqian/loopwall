package main

import (
	"math"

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

func glassSegmented(c *ui.Context, selected *int, label string, labels ...string) bool {
	before := *selected
	if !current.glass && !c.Preferences().ReduceTransparency {
		solidSegments(c, selected, label, labels)
	} else if next := tahoe.Segmented(c, label, before, labels); next >= 0 {
		*selected = next
	}
	return *selected != before
}

// The SDK has no app-scoped opaque preference. Use the same radio and drag
// behaviors on solid surfaces for the local no-glass look.
func solidSegments(c *ui.Context, selected *int, label string, labels []string) {
	size := tahoe.TextSize(c, 11.5)
	var widest float32
	for _, name := range labels {
		w, _ := c.MeasureText(0, ui.Span{Text: name, Size: size * 1.08, Weight: 600})
		widest = max(widest, w)
	}
	width := float32(math.Ceil(float64(widest + tahoe.TextSize(c, 22))))
	t := c.Theme()
	parts := behaviors.SegmentedGroup(c.Key(label), selected, behaviors.SegmentedGroupOptions{Label: label, Labels: labels})
	parts.Track.Padding(3).Radius(999).Background(solidBackground(t)).Border(1, t.Border).Children(func() {
		for i, name := range labels {
			item := parts.Segment(i).Size(width, tahoe.TextSize(c, 24)).Shrink(0).Center().Radius(999)
			dir := float32(1)
			if c.Direction() == ui.RightToLeft {
				dir = -1
			}
			drag := behaviors.TrackDrag(c, item, "solid-drag", 0, false, behaviors.TrackDragOptions{Min: -float32(len(labels)) * width, Max: float32(len(labels)) * width})
			if drag.Released && drag.WasDrag {
				*selected = min(len(labels)-1, max(0, i+int(math.Round(float64(dir*drag.Pos/width)))))
			}
			if i == *selected {
				item.Background(solidRaised(t)).Border(1, t.Border)
			}
			item.Children(func() { ui.Text(c, name).FontSize(size).FontWeight(600).NoWrap() })
		}
	})
}

const switchWidth = 48

func glassSwitch(c *ui.Context, on *bool, label string) bool {
	if current.glass || c.Preferences().ReduceTransparency {
		return tahoe.Switch(c, label, on, label)
	}
	t := c.Theme()
	track := behaviors.SwitchTrack(c.Key(label), on, behaviors.SwitchTrackOptions{Label: label, Max: switchWidth - 2*3 - 20})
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
		Label: "分区",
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
