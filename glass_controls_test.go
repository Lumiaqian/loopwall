package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// heldFrames checks that a control held at (x, y) keeps drawing, so the
// frame of its release comes at once even where a release asks for none,
// and that let go it draws nothing more. frames counts the view's builds.
func heldFrames(t *testing.T, tt *ui.Tester, frames *int, x, y float32) {
	t.Helper()
	count := func() int {
		tt.Advance(3 * time.Second) // let animations settle; a lens eases home in about 1.3s
		*frames = 0
		tt.Advance(200 * time.Millisecond)
		return *frames
	}
	tt.Press(x, y)
	tt.Move(x+20, y)
	if n := count(); n < 8 {
		t.Fatalf("held: %d frames in 200ms, want a frame every %v", n, 16*time.Millisecond)
	}
	tt.Release(x+20, y)
	if n := count(); n != 0 {
		t.Fatalf("let go: %d frames in 200ms, want none", n)
	}
}

// drag presses at from, moves to to in steps and lets go, then settles.
func drag(tt *ui.Tester, from, to, y float32) {
	tt.Press(from, y)
	for i := 1; i <= 8; i++ {
		tt.Move(from+(to-from)*float32(i)/8, y)
	}
	tt.Release(to, y)
	tt.Advance(time.Second)
}

func TestGlassSwitch(t *testing.T) {
	var on bool
	changes, frames := 0, 0
	tt := ui.NewTester(func(c *ui.Context) {
		frames++
		ui.Column(c).Padding(40).Children(func() {
			if glassSwitch(c, &on, "开关") {
				changes++
			}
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
	tt := ui.NewTester(func(c *ui.Context) {
		frames++
		ui.Column(c).Padding(40).Children(func() {
			if glassSegmented(c, &sel, "模式", "播完一遍", "按时长") {
				changes++
			}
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
		{"click second", func() { tt.ClickAt(bx, y); tt.Advance(time.Second) }, 1, 1},
		{"click first", func() { tt.ClickAt(ax, y); tt.Advance(time.Second) }, 0, 2},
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
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(40).Children(func() {
			if glassSegmented(c, &sel, "模式", "甲", "乙", "丙") {
				changes++
			}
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

// TestGlassNav checks that a click chooses a page, that Up and Down move
// the choice while the navigation has the focus, and stop at its ends.
func TestGlassNav(t *testing.T) {
	section, changes := "a", 0
	items := []navItem{
		{id: "a", icon: iconLibrary, label: "甲", badge: "1"},
		{id: "b", icon: iconPlaylist, label: "乙"},
		{id: "c", icon: iconSettings, label: "丙"},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		if glassNav(c, &section, items) {
			changes++
		}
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
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Children(func() {
			glassNav(c, &section, items)
			ui.TextInput(c, &query).Width(120).Label("输入框")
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
			tt := ui.NewTester(func(c *ui.Context) {
				if control == "switch" {
					glassSwitch(c, &on, "开关")
				} else {
					glassSegmented(c, &selected, "模式", "一", "二")
				}
			}, 320, 90)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Frame()
			initial := append([]byte(nil), tt.Image().Pix...)
			on = true
			selected = 1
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
