package main

import (
	"slices"
	"testing"
	"time"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/egoist/mygo/ui"
)

const idThree = "33333333-3333-4333-8333-333333333333"

func TestMoveVideoID(t *testing.T) {
	base := []string{"a", "b", "c", "d"}
	if got := moveVideoID(base, 0, 2); !slices.Equal(got, []string{"b", "c", "a", "d"}) {
		t.Fatalf("forward 0->2 = %v", got)
	}
	if got := moveVideoID(base, 3, 1); !slices.Equal(got, []string{"a", "d", "b", "c"}) {
		t.Fatalf("backward 3->1 = %v", got)
	}
	if got := moveVideoID(base, 1, 1); !slices.Equal(got, base) {
		t.Fatalf("noop 1->1 = %v", got)
	}
	if got := moveVideoID(base, -1, 2); !slices.Equal(got, base) {
		t.Fatalf("out of bounds = %v", got)
	}
	if !slices.Equal(base, []string{"a", "b", "c", "d"}) {
		t.Fatal("moveVideoID mutated input slice")
	}
}

func TestPlaylistDragReorderAndBatchActions(t *testing.T) {
	m1, m2, m3 := media(idOne), media(idTwo), media(idThree)
	m1.Name, m2.Name, m3.Name = "视频一", "视频二", "视频三"
	cfg := catalog.Default()
	cfg.Media = []catalog.MediaEntry{m1, m2, m3}
	cfg.Playlist.VideoIDs = []string{idOne, idTwo, idThree}

	a := &application{
		root:    t.TempDir(),
		host:    &fakeHost{},
		config:  cfg,
		section: sectionPlay,
	}
	tt := ui.NewTester(a.view, 960, 760)

	r1, ok1 := tt.Find("视频一")
	r3, ok3 := tt.Find("视频三")
	if !ok1 || !ok3 {
		t.Fatalf("playlist rows not found: ok1=%v ok3=%v", ok1, ok3)
	}

	// Drag first row onto third row to reorder quietly without toast spam.
	tt.Press(ui.Point{X: r1.X + 10, Y: r1.Y + r1.H/2}, 0)
	for step := 1; step <= 4; step++ {
		f := float32(step) / 4
		tt.MoveTo(ui.Point{X: r1.X + 10, Y: r1.Y + r1.H/2 + (r3.Y+r3.H/2-(r1.Y+r1.H/2))*f})
	}
	tt.Release(ui.Point{X: r1.X + 10, Y: r3.Y + r3.H/2})

	want := []string{idTwo, idThree, idOne}
	if !slices.Equal(a.config.Playlist.VideoIDs, want) {
		t.Fatalf("after drag reorder = %v, want %v", a.config.Playlist.VideoIDs, want)
	}
	if a.status != "" {
		t.Fatalf("reorder produced unexpected toast status %q", a.status)
	}

	// Accessible step buttons also reorder quietly.
	if err := tt.Click("下移"); err != nil {
		t.Fatal(err)
	}
	want = []string{idThree, idTwo, idOne}
	if !slices.Equal(a.config.Playlist.VideoIDs, want) || a.status != "" {
		t.Fatalf("after step down: ids=%v status=%q", a.config.Playlist.VideoIDs, a.status)
	}

	// Clear playlist then add all back.
	if err := tt.Click("清空轮播"); err != nil {
		t.Fatal(err)
	}
	if len(a.config.Playlist.VideoIDs) != 0 {
		t.Fatalf("after clear: %v", a.config.Playlist.VideoIDs)
	}
	if err := tt.Click("全部加入轮播"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a.config.Playlist.VideoIDs, []string{idOne, idTwo, idThree}) {
		t.Fatalf("after addAll: %v", a.config.Playlist.VideoIDs)
	}
}

func TestThemeManagementControls(t *testing.T) {
	cfg := catalog.Default()
	cfg.Media = []catalog.MediaEntry{media(idOne), media(idTwo)}
	cfg.Playlist.VideoIDs = []string{idTwo, idOne}
	a := &application{root: t.TempDir(), host: &fakeHost{}, config: cfg, section: sectionPlay}
	tt := ui.NewTester(a.view, 1000, 800)
	click := func(label string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("主题名称")
	tt.Type("山景")
	click("创建并切换")
	if a.config.ActiveTheme != "山景" || len(a.config.Playlist.VideoIDs) != 0 {
		t.Fatal("new theme must start empty")
	}
	a.togglePlaylist(idOne)
	click("主题名称")
	tt.Type("雪山")
	click("重命名当前主题")
	if a.config.ActiveTheme != "雪山" || !slices.Equal(a.config.Playlist.VideoIDs, []string{idOne}) {
		t.Fatal("rename lost current list")
	}
	switchTo := func(name string) {
		t.Helper()
		click("当前：" + a.config.ActiveTheme)
		if err := tt.ChooseMenuItem(name); err != nil {
			t.Fatal(err)
		}
		if a.config.ActiveTheme != name {
			t.Fatalf("selected %q, got %q", name, a.config.ActiveTheme)
		}
	}
	switchTo("默认主题")
	switchTo("雪山")
	click("删除当前主题")
	if a.config.ActiveTheme != "默认主题" || !slices.Equal(cfg.Playlist.VideoIDs, a.config.Playlist.VideoIDs) || len(a.config.OtherThemes) != 0 || len(a.config.Media) != 2 {
		t.Fatal("delete did not restore previous queue and library")
	}
}

func TestPlaybackErrorsFollowRuntime(t *testing.T) {
	a := &application{root: t.TempDir(), host: &fakeHost{}, config: catalog.Default(), section: sectionPlay}
	a.runtime.UpdatedAtUnix = float64(time.Now().Unix())
	a.runtime.Errors = []string{"fallback"}
	tt := ui.NewTester(a.view, 960, 760)
	defer tt.Close()
	if !tt.HasText("fallback") {
		t.Fatal("missing fresh error")
	}
	issue := catalog.RuntimeError{Kind: "decodeFailed", Name: "Movie", Detail: "detail"}
	a.runtime.ErrorDetails = []catalog.RuntimeError{issue}
	a.live.Notify()
	tt.Frame()
	localized := runtimeErrorText(issue, "fallback")
	if !tt.HasText(localized) || tt.HasText("fallback") {
		t.Fatal("detail-only update missed")
	}
	a.runtime.UpdatedAtUnix -= catalog.RuntimeStaleAfter.Seconds() + 1
	a.live.Notify()
	tt.Frame()
	if tt.HasText(localized) {
		t.Fatal("stale error still visible")
	}
}
