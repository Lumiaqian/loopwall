package main

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/Lumiaqian/loopwall/internal/platform"
	"github.com/Lumiaqian/loopwall/internal/share"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/uitest"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/native"
	"github.com/egoist/mygo/ui"
)

var testLocale atomic.Pointer[string]

func init() {
	// Headless tests use source-language labels independently of macOS settings.
	source := locales.Catalog.Source()
	testLocale.Store(&source)
	i18n.SetLocaleFunc(func() string { return *testLocale.Load() })
}

func useTestLocale(t *testing.T, initial string) func(string) {
	t.Helper()
	before := testLocale.Load()
	set := func(tag string) { testLocale.Store(&tag) }
	set(initial)
	t.Cleanup(func() { testLocale.Store(before) })
	return set
}

func TestLanguageSettingKeepsKeyboardFocus(t *testing.T) {
	set := useTestLocale(t, "zh-Hans")
	chosen := ""
	tt := ui.NewTester(func() {
		languageSetting(chosen, func(tag string) {
			chosen = tag
			set(tag)
		})
	}, 320, 180)
	opts := uitest.AuditOptions{RequiredInteractive: []string{"语言"}, RequireFocusable: true}
	uitest.AssertAgentReady(t, tt, opts)
	uitest.AssertThemeParity(t, tt, opts)
	uitest.AssertDirectionParity(t, tt, opts)

	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeySpace)
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	tt.SetLocale("en")
	defer tt.SetLocale("")
	if chosen != "en" {
		t.Fatalf("selected %q, want en", chosen)
	}
	node, ok := tt.AccessByRole(ui.RolePopUpButton, "Language")
	if !ok || !node.Focused || node.Value != "English" {
		t.Fatalf("language selector lost focus or value after relabeling: %+v", node)
	}
	tt.Key(0, ui.KeySpace)
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyEnter)
	if chosen != "" {
		t.Fatalf("Follow System selected %q, want empty tag", chosen)
	}
}

func TestLocaleChangeKeepsLibrarySearchFocused(t *testing.T) {
	set := useTestLocale(t, "zh-Hans")
	a := &application{section: sectionLibrary, config: catalog.Default()}
	a.config.Media = []catalog.MediaEntry{media(idOne)}

	a.libraryQuery = a.config.Media[0].Name
	tt := ui.NewTester(a.view, 900, 600)
	tt.Key(ui.Cmd, ui.KeyF)
	set("en")
	tt.SetLocale("en")
	defer tt.SetLocale("")
	tt.Frame()
	if node, ok := tt.AccessNamed("Search Library"); !ok || !node.Focused || node.Value != a.config.Media[0].Name {
		t.Fatalf("search lost focus or its query after relabeling: %+v", node)
	}
}

func TestLocalizedCompactLayouts(t *testing.T) {
	set := useTestLocale(t, "en")
	store, err := share.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := share.Peer{Name: "Fixture Mac", Device: "peer"}
	a := &application{
		root: t.TempDir(), host: &fakeHost{}, config: catalog.Default(),
		displays: []platform.DisplayInfo{{Identifier: "A", Name: "Fixture Display", BuiltIn: true}},
		share: &sharing{
			store: store, peers: []share.Peer{p}, codes: make(map[string]*string),
		},
	}
	a.share.browsing.Store(true)
	a.config.Media = []catalog.MediaEntry{media(idOne)}
	a.config.Playlist.VideoIDs = []string{idOne}
	a.config.Playlist.AdvanceMode = "duration"
	a.interval = "60"
	*a.share.code(p.Device) = "123456"
	for _, tag := range []string{"zh-Hans", "en", "en-XA"} {
		set(tag)
		for _, scale := range []float32{1, 1.5} {
			for _, dark := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%.1f/dark=%t", tag, scale, dark), func(t *testing.T) {
					check := func(width, height int, view func(), labels ...string) *ui.Tester {
						t.Helper()
						tt := ui.NewTesterWith(view, float32(width), float32(height), ui.TesterOptions{
							Dark: dark, Preferences: ui.Preferences{TextScale: scale, ReduceMotion: true},
						})
						tt.SetLocale(tag)
						t.Cleanup(func() { tt.SetLocale(""); tt.Close() })
						tt.Advance(time.Second)
						for _, label := range labels {
							node, ok := tt.AccessNamed(label)
							b := node.Bounds
							if !ok || node.Offscreen || !node.Focusable || b.X < 0 || b.Y < 0 || b.X+b.W > float32(width)+.01 || b.Y+b.H > float32(height)+.01 {
								t.Errorf("%q outside %d×%d or unreachable: %+v", label, width, height, node)
							}
						}
						return tt
					}
					a.section = sectionLibrary
					library := check(760, 520, a.view, locales.ImportVideos(), locales.SearchLibrary(), locales.FilterAll(), locales.FilterNotQueued())
					if tag == "en" && scale == 1.5 {
						search, _ := library.Find(locales.SearchLibrary())
						if search.W < 150 {
							t.Errorf("English placeholder squeezed to %.0f", search.W)
						}
					}
					a.section = sectionSetting
					settings := check(760, 520, a.view, locales.Language(), locales.FollowSystem(), locales.Dark(), locales.LiquidGlassChoice(locales.LookStandard()))
					trigger, _ := settings.AccessByRole(ui.RolePopUpButton, locales.Language())
					b := trigger.Bounds
					settings.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})

					for _, option := range []string{locales.FollowSystem(), "简体中文", "English"} {
						row, ok := settings.AccessByRole(ui.RoleListItem, option)
						r := row.Bounds
						left, right := r.X-b.X, b.X+b.W-r.X-r.W
						if !ok || row.Offscreen || left <= 0 || absf(left-right) > 1 ||
							r.Y < b.Y+b.H || r.Y+r.H > 520 {
							t.Errorf("%q does not fit the aligned language popup: row=%+v trigger=%+v", option, r, b)
						}
					}
					a.section = sectionPlay
					playback := check(760, 520, a.view, locales.WallpaperSettings(), locales.PlayingPlaylist())
					subtitle, ok := playback.Find(locales.PlaybackDetail())
					themes, found := playback.Find(locales.PlaylistThemes())
					if !ok || !found || subtitle.Y+subtitle.H >= themes.Y {
						t.Errorf("subtitle overlaps first section: %+v, %+v", subtitle, themes)
					}
					playback.Scroll(ui.Point{X: 570, Y: 400}, 0, 350)
					if node, ok := playback.AccessNamed(locales.Timed()); !ok || node.Offscreen || !node.Checked || !node.Focusable {
						t.Errorf("duration control can't be reached by scrolling: %+v", node)
					}
					a.section = sectionNearby
					check(760, 520, a.view, locales.PairingCode(), locales.Paste(), locales.Pair())
					s := &previewSession{media: a.config.Media[0], ctrl: &fakePreviewPlayer{ready: true}}
					check(440, 320, s.view, locales.PlaybackProgress(), locales.Play())
				})
			}
		}
	}
}

func TestLocaleChangeRelabelsTrayAndErrors(t *testing.T) {
	set := useTestLocale(t, "zh-Hans")
	a := &application{}
	zh, before := a.buildTrayMenu()
	set("en")
	en, after := a.buildTrayMenu()
	if before == after || zh.ItemByID("open-library").Label != "打开资料库" {
		t.Fatal("switching languages must rebuild the tray, even with no displays")
	}
	item := en.ItemByID("open-library")
	if item == nil || item.Label != "Open Library" || item.Click == nil {
		t.Fatalf("English tray lost its library action: %+v", item)
	}

	for _, tc := range []struct{ got, want string }{
		{problemText(&native.Error{Domain: "Loopwall", Number: 1, Message: "文件没有视频轨道"}), "The file has no video track."},
		{browseProblem(platform.SharingStatus{Browsing: "waiting", BrowseError: "本地网络权限未开启"}), "Local network access is off"},
		{friendly(fmt.Errorf("HTTP: %w", share.ErrPAKEUnsupported)), "doesn't support secure six-digit pairing"},
		{runtimeErrorText(catalog.RuntimeError{Kind: "decodeFailed", Name: "sample.mp4"}, "legacy"), "Couldn't decode “sample.mp4”: The system decoder failed."},
		{runtimeErrorText(catalog.RuntimeError{Kind: "futureKind"}, "legacy"), "legacy"},
		{locales.ImportedVideosWithSkips(1, 2), "Imported 1 video and skipped 2 non-video files"},
	} {
		if !strings.Contains(tc.got, tc.want) {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

func TestLanguageSettingMouseSelection(t *testing.T) {
	set := useTestLocale(t, "en")
	chosen := ""
	var selections []string
	a := &application{}
	tt := ui.NewTester(func() {
		pageFrame(locales.Settings(), "", func() {
			languageSetting(chosen, func(tag string) {
				chosen = tag
				selections = append(selections, tag)
				if tag == "" {
					tag = "en"
				}
				set(tag)
			})
		}, func(top func() float32) {
			a.scrollBody(top, 720, func() { ui.Text(locales.Appearance()) })
		})
	}, 760, 520)
	click := func(role ui.AccessRole, title string) {
		t.Helper()
		entry, ok := tt.AccessByRole(role, title)
		if !ok || entry.Offscreen {
			t.Fatalf("%q is not visible", title)
		}
		b := entry.Bounds
		tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	}
	defer tt.SetLocale("")
	for _, tag := range []string{"zh-Hans", "en", ""} {
		click(ui.RolePopUpButton, locales.Language())
		label := i18n.Autonym(tag)
		if tag == "" {
			label = locales.FollowSystem()
		}
		click(ui.RoleListItem, label)
		tt.SetLocale(*testLocale.Load())
		if chosen != tag {
			t.Fatalf("clicked %q, selected %q, want %q", label, chosen, tag)
		}
		trigger, ok := tt.AccessByRole(ui.RolePopUpButton, locales.Language())
		if !ok || trigger.Expanded || trigger.Value != label || !tt.HasText(locales.Appearance()) {
			t.Fatalf("selection should close the menu and refresh the settings: %+v", trigger)
		}
	}
	if strings.Join(selections, ",") != "zh-Hans,en," {
		t.Fatalf("unexpected selection callbacks: %q", selections)
	}
}
