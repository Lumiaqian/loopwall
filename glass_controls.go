package main

import (
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/behaviors"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const switchWidth = 48
const segmentTrackHeight = 34

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// Watch also runs on mount. Only user changes should persist settings.
func onChange[T comparable](get func() T, apply func(T, T)) {
	first := true
	ui.Watch(get, func(next, prev T) {
		if first {
			first = false
			return
		}
		apply(next, prev)
	})
}

func bound[T comparable](dst *T, changed ...func()) *ui.Signal[T] {
	value := ui.NewSignal(*dst)
	onChange(value.Get, func(next, _ T) {
		*dst = next
		for _, fn := range changed {
			fn()
		}
	})
	return value
}

func glassSegmented(key string, selected *int, label string, labels ...string) *ui.Signal[int] {
	value := bound(selected)
	tahoe.SegmentedControl(value, tahoe.SegmentedOptions{Key: key, Label: label, Labels: labels, MaxWidth: 360})
	return value
}

func glassSwitch(key string, on *bool, label string, changed ...func()) *ui.Signal[bool] {
	value := bound(on, changed...)
	tahoe.Switch(key, value, label)
	return value
}

// navItem is a page of the sidebar's navigation.
type navItem struct {
	id          string
	icon        *ui.SVG
	label       string
	badge       string // a count or update tag after the label, if any
	accentBadge bool
}

func glassNav(selected *string, items []navItem, changed ...func()) *ui.Signal[int] {
	c := ui.Current()
	const gap, inset = 2, 10
	rowH := max(34, tahoe.TextSize(14)+20)
	at := 0
	for i, it := range items {
		if it.id == *selected {
			at = i
		}
	}
	index := ui.NewSignal(at)
	onChange(index.Get, func(i, _ int) {
		*selected = items[i].id
		for _, fn := range changed {
			fn()
		}
	})
	nav := behaviors.NavList(index, len(items), behaviors.NavListOptions{Label: locales.Navigation()})
	nav.Root.Key("nav").Style(s.Gap(gap), s.Padding(0, inset))
	target := func() float32 { return float32(index.Get()) * (rowH + gap) }
	y := ui.AnimateTo(target, ui.Smooth)
	swell := ui.AnimateTo(func() float32 {
		if current.glass && !c.Preferences().ReduceTransparency && !c.Preferences().ReduceMotion && absf(y.Get()-target()) > 0.5 {
			return 1
		}
		return 0
	}, ui.Smooth)
	nav.Root.Children(func() {
		lens := ui.Box().Style(s.Position(s.Absolute), s.Radius(12), s.Dynamic(func() s.Attr {
			l := swell.Get()
			return s.Of(s.Top(y.Get()-l*3), s.Left(inset-l*4), s.Right(inset-l*4), s.Height(rowH+l*6), s.Shadow(s.BoxShadow{Spread: 1, Color: s.RGBA(255, 255, 255, 0.45*l), Inset: true}))
		})).PassThrough(true)
		current.fillControl(lens, glass.Glass{Tint: s.Palette.Accent.Alpha(0.24)})
		for i, it := range items {
			b := nav.Item(i, it.label).Key("nav-"+it.id).Style(s.Height(rowH), s.Padding(0, 10), s.Gap(10), s.Radius(12), s.Align(s.Center), s.ZIndex(1), s.Hover(s.Background(s.Palette.SurfaceHover)))
			b.Children(func() {
				drawIcon(it.icon, 16, s.Palette.Accent)
				ui.Text(it.label).Style(s.Grow(1), s.SingleLine(true), s.Dynamic(func() s.Attr {
					if index.Get() == i {
						return s.FontWeight(600)
					}
					return s.FontWeight(400)
				}))
				if it.badge != "" {
					if it.accentBadge {
						ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Accent))
							ui.Text(it.badge).Style(s.FontSize(tahoe.TextSize(11)), s.FontWeight(600), s.TextColor(s.Palette.Accent))
						})
					} else {
						ui.Text(it.badge).Style(s.FontSize(tahoe.TextSize(11)), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
					}
				}
			})
		}
	})
	return index
}
