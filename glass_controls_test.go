package main

import (
	"bytes"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Retained controls handle the release without rebuilding the view.
func heldFrames(t *testing.T, tt *ui.Tester, frames *int, x, y float32) {
	t.Helper()
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + 20, Y: y})
	tt.Advance(3 * time.Second)
	tt.Release(ui.Point{X: x + 20, Y: y})
	tt.Advance(3 * time.Second)
	if *frames != 1 || tt.FrameRequested() {
		t.Fatalf("builds=%d pending=%v", *frames, tt.FrameRequested())
	}
}

// drag presses at from, moves to to in steps and lets go, then settles.
func drag(tt *ui.Tester, from, to, y float32) {
	tt.Press(ui.Point{X: from, Y: y}, 0)
	for i := 1; i <= 8; i++ {
		tt.MoveTo(ui.Point{X: from + (to-from)*float32(i)/8, Y: y})
	}
	tt.Release(ui.Point{X: to, Y: y})
	tt.Advance(time.Second)
}

func TestGlassSwitch(t *testing.T) {
	var on bool
	changes, frames := 0, 0
	tt := ui.NewTester(func() {
		frames++
		ui.Column().Style(style.Padding(40)).Children(func() {
			glassSwitch("test-switch", &on, "开关", func() {
				changes++
			})
		})
	}, 200, 120)
	r, _ := tt.Find("开关")
	y, left, right := r.Y+r.H/2, r.X+12, r.X+r.W-12
	steps := []struct {
		name    string
		do      func()
		on      bool
		changes int
	}{
		{"tap", func() { tt.Click("开关"); tt.Advance(time.Second) }, true, 1},
		{"tap back", func() { tt.Click("开关"); tt.Advance(time.Second) }, false, 2},
		{"drag on", func() { drag(tt, left, right, y) }, true, 3},
		{"drag off", func() { drag(tt, right, left, y) }, false, 4},
		{"short drag", func() { drag(tt, left, left+6, y) }, false, 4},
	}
	for _, s := range steps {
		s.do()
		if on != s.on || changes != s.changes {
			t.Fatalf("%s: on=%v changes=%d, want %v %d", s.name, on, changes, s.on, s.changes)
		}
	}
	heldFrames(t, tt, &frames, left, y)
}

func TestGlassSegmented(t *testing.T) {
	sel, changes, frames := 0, 0, 0
	tt := ui.NewTester(func() {
		frames++
		ui.Column().Style(style.Padding(40)).Children(func() {
			onChange(glassSegmented("test-mode", &sel, "模式", "播完一遍", "按时长").Get, func(mode, _ int) {
				changes++
			})
		})
	}, 320, 120)
	a, _ := tt.Find("播完一遍")
	b, _ := tt.Find("按时长")
	ax, bx, y := a.X+a.W/2, b.X+b.W/2, a.Y+a.H/2
	steps := []struct {
		name         string
		do           func()
		sel, changes int
	}{
		{"click second", func() { tt.ClickAt(ui.Point{X: bx, Y: y}); tt.Advance(time.Second) }, 1, 1},
		{"click first", func() { tt.ClickAt(ui.Point{X: ax, Y: y}); tt.Advance(time.Second) }, 0, 2},
		{"drag right", func() { drag(tt, ax, bx, y) }, 1, 3},
		{"drag left", func() { drag(tt, bx, ax, y) }, 0, 4},
		{"short drag", func() { drag(tt, ax, ax+30, y) }, 0, 4},
	}
	for _, s := range steps {
		s.do()
		if sel != s.sel || changes != s.changes {
			t.Fatalf("%s: sel=%d changes=%d, want %d %d", s.name, sel, changes, s.sel, s.changes)
		}
	}
	heldFrames(t, tt, &frames, ax, y)
}

func TestGlassSegmentedArrowKeys(t *testing.T) {
	sel, changes := 0, 0
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Padding(40)).Children(func() {
			onChange(glassSegmented("test-mode", &sel, "模式", "甲", "乙", "丙").Get, func(mode, _ int) {
				changes++
			})
		})
	}, 360, 120)
	if err := tt.Click("甲"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	// Move between the individual radio options.
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyRight)

	tt.Advance(time.Second)
	if sel != 2 {
		t.Fatalf("after KeyRight x2: sel=%d, want 2", sel)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Advance(time.Second)
	if sel != 1 || changes == 0 {
		t.Fatalf("after KeyLeft: sel=%d changes=%d", sel, changes)
	}
}

func TestLibraryFilterLensMotion(t *testing.T) {
	previous := current
	t.Cleanup(func() { current = previous })
	for _, tc := range []struct {
		name, look string
		prefs      ui.Preferences
	}{
		{name: "standard"},
		{name: "max", look: "max"},
		{name: "none", look: "none"},
		{name: "reduce transparency", prefs: ui.Preferences{ReduceTransparency: true}},
		{name: "reduce motion", prefs: ui.Preferences{ReduceMotion: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current = lookFor(tc.look)
			a := &application{}
			tt := ui.NewTester(func() {
				c := ui.Current()
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24), style.Background(solidBackground(c.Theme()))).Children(func() {
					a.libraryToolbar()
				})
			}, 580, 100)
			tt.SetDark(true)
			tt.SetPreferences(tc.prefs)
			first, firstFound := tt.Find("全部")
			last, lastFound := tt.Find("未轮播")
			if !firstFound || !lastFound {
				t.Fatal("missing library filter segments")
			}
			x0, x2 := first.X+first.W/2, last.X+last.W/2
			y := first.Y + first.H/2
			// Sample below the text on a flat backdrop, so the bright slider
			// remains measurable during both the solid and glass transitions.
			row := int(first.Y + first.H - 5)
			brightness := func(frame *image.RGBA, x int) int {
				p := frame.RGBAAt(x, row)
				return (int(p.R) + int(p.G) + int(p.B)) / 3
			}
			track := brightness(tt.Image(), int((x0+x2)/2))
			lensCenter := func() float32 {
				t.Helper()
				frame := tt.Image()
				var pixels, sum int
				for x := int(first.X) + 5; x < int(last.X+last.W)-5; x++ {
					weight := max(0, brightness(frame, x)-track-6)
					pixels += weight
					sum += x * weight
				}
				if pixels == 0 {
					t.Fatal("slider disappeared from the track")
				}
				return float32(sum) / float32(pixels)
			}
			assertAt := func(step string, want float32) {
				t.Helper()
				if got := lensCenter(); absf(got-want) > 6 {
					t.Fatalf("%s: slider x=%.1f, want %.1f", step, got, want)
				}
			}

			tt.Press(ui.Point{X: x2, Y: y}, 0)
			assertAt("press on another segment", x0)
			tt.MoveTo(ui.Point{X: x2 - 2, Y: y})
			assertAt("below drag threshold", x0)
			tt.Release(ui.Point{X: x2 - 2, Y: y})
			if a.libraryFilter != libraryFilterNotInPlaylist {
				t.Fatalf("click selected %d", a.libraryFilter)
			}
			if tc.prefs.ReduceMotion {
				assertAt("reduced motion release", x2)
			} else {
				assertAt("first frame of click transition", x0)
				tt.Advance(80 * time.Millisecond)
				if got := lensCenter(); got <= x0+6 || got >= x2-6 {
					t.Fatalf("click slider did not slide between segments, x=%.1f", got)
				}
			}
			tt.Advance(2 * time.Second)
			assertAt("settled after click", x2)

			to := x0 + 12
			tt.Press(ui.Point{X: x2, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x2 - (x2-x0)*0.18, Y: y})
			tt.Advance(17 * time.Millisecond)
			tt.MoveTo(ui.Point{X: to, Y: y})
			assertAt("drag follows pointer", to)
			if a.libraryFilter != libraryFilterNotInPlaylist {
				t.Fatalf("drag committed before release: %d", a.libraryFilter)
			}
			tt.Release(ui.Point{X: to, Y: y})
			if tc.prefs.ReduceMotion {
				assertAt("reduced motion snap", x0)
			} else {
				assertAt("first frame after drag release", to)
				tt.Advance(17 * time.Millisecond)
				if got := lensCenter(); got <= x0+5 || got > to+1 {
					t.Fatalf("drag spring did not start from the release point: x=%.1f", got)
				}
			}
			if a.libraryFilter != libraryFilterAll || !tt.Focused("全部") {
				t.Fatalf("drag selected %d, focus on 全部 = %t", a.libraryFilter, tt.Focused("全部"))
			}
			tt.Key(0, ui.KeyRight)
			tt.Key(0, ui.KeyEnd)
			tt.Key(0, ui.KeyHome)
			tt.Advance(2 * time.Second)
			assertAt("settled after rapid keyboard changes", x0)
			if a.libraryFilter != libraryFilterAll || tt.FrameRequested() {
				t.Fatalf("final selection=%d frame pending=%t", a.libraryFilter, tt.FrameRequested())
			}
		})
	}
}

// TestGlassNav checks that a click chooses a page, that Up and Down move
// the choice while the navigation has the focus, and stop at its ends.
func TestGlassNav(t *testing.T) {
	section, changes := "a", 0
	items := []navItem{
		{id: "a", icon: iconLibrary, label: "甲", badge: "1"},
		{id: "b", icon: iconPlaylist, label: "乙"},
		{id: "c", icon: iconSettings, label: "丙"},
	}
	tt := ui.NewTester(func() {
		glassNav(&section, items, func() { changes++ })
	}, 240, 160)
	if err := tt.Click("丙"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if section != "c" || changes != 1 {
		t.Fatalf("after a click: %q, %d changes", section, changes)
	}
	tt.Key(0, ui.KeyDown) // the last: stays
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyUp) // the first: stays
	tt.Advance(time.Second)
	if section != "a" || changes != 3 {
		t.Fatalf("after the keys: %q, %d changes", section, changes)
	}
}

func TestGlassNavIgnoresArrowsWhileTyping(t *testing.T) {
	section, query := "a", ""
	items := []navItem{
		{id: "a", icon: iconLibrary, label: "甲"},
		{id: "b", icon: iconPlaylist, label: "乙"},
	}
	tt := ui.NewTester(func() {
		ui.Row().Children(func() {
			glassNav(&section, items)
			ui.TextInput(bound(&query)).Style(style.Width(120)).Label("输入框")
		})
	}, 400, 160)
	if err := tt.Click("输入框"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyUp)
	tt.Advance(time.Second)
	if section != "a" {
		t.Fatalf("arrow keys in focused TextInput changed section to %q", section)
	}
}

// A reduced-motion selection must paint its settled geometry on the first frame.
func TestReducedMotionSelection(t *testing.T) {
	for _, control := range []string{"switch", "segments"} {
		t.Run(control, func(t *testing.T) {
			var on bool
			var selected int
			var toggle *ui.Signal[bool]
			var mode *ui.Signal[int]
			tt := ui.NewTester(func() {
				if control == "switch" {
					toggle = glassSwitch("test-switch", &on, "开关")
				} else {
					mode = glassSegmented("test-mode", &selected, "模式", "一", "二")
				}
			}, 320, 90)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()
			initial := append([]byte(nil), tt.Image().Pix...)
			if toggle != nil {
				toggle.Set(true)
			} else {
				mode.Set(1)
			}
			tt.Frame()
			immediate := append([]byte(nil), tt.Image().Pix...)
			tt.Advance(32 * time.Millisecond)
			if bytes.Equal(initial, immediate) || !bytes.Equal(immediate, tt.Image().Pix) {
				t.Fatal("selection did not settle on the first frame")
			}
			tt.Advance(2 * time.Second)
			if !bytes.Equal(immediate, tt.Image().Pix) {
				t.Fatal("lens changed after the immediate selection")
			}
		})
	}
}

func TestSolidControlInteractions(t *testing.T) {
	previous := current
	current = lookFor("none")
	t.Cleanup(func() { current = previous })
	t.Run("switch", TestGlassSwitch)
	t.Run("segments", TestGlassSegmented)
	t.Run("keys", TestGlassSegmentedHomeEndAndRTLViaSDK)
}
