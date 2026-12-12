package main

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var intervalPresets = []int{30, 60, 300, 900}

func (a *application) playlistView() {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	pageFrame(locales.PlaybackDisplays(), locales.PlaybackDetail(), func() {
		glassButton("open-wallpaper-settings", iconExternal, locales.WallpaperSettings(), false).OnClick(openWallpaperSettings)
	}, func(top func() float32) {
		a.scrollBody(top, 0, func() {
			ui.Show(func() bool { a.live.Get(); return a.wallpaperStalled(time.Now()) }, a.repairBanner)
			a.themeControls()
			// Displays.
			ui.Column().Style(style.Gap(10), style.Width(style.Fill)).Children(func() {
				sectionTitle(iconMonitor, locales.Displays())
				if len(a.displays) == 0 {
					ui.Text(locales.NoDisplays()).Style(style.TextColor(style.Palette.TextMuted))
				}
				ui.Row().Style(style.Wrap(true), style.Gap(14), style.Width(style.Fill)).Children(func() {
					for _, d := range a.displays {
						a.displayCard(d.Identifier, d.Name, d.BuiltIn)
					}
				})
				ui.Dynamic(func() {
					a.live.Get()
					if a.runtimeFresh() {
						for i, fallback := range a.runtime.Errors {
							message := fallback
							if i < len(a.runtime.ErrorDetails) {
								message = runtimeErrorText(a.runtime.ErrorDetails[i], fallback)
							}
							ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(8, 12), style.Radius(8), style.Width(style.Fill), style.Background(style.Palette.Warning.Alpha(0.12)), style.TextColor(style.Palette.Warning)).Children(func() {
								drawIcon(iconAlert, t.FontSize, style.Palette.Warning)
								ui.Text(message).Style(style.FontSize(tahoe.TextSize(12)), style.Grow(1), style.MinWidth(0))
							})
						}
					}
				})
			})
			// Advance rule.
			ui.Column().Style(style.Gap(10), style.Width(style.Fill)).Children(func() {
				sectionTitle(iconRepeat, locales.AdvanceRule())
				group(func() {
					groupRow(locales.AdvanceTiming(), "", func() {
						mode := 0
						if a.config.Playlist.AdvanceMode == "duration" {
							mode = 1
						}
						onChange(glassSegmented("advance-timing", &mode, locales.AdvanceTiming(), locales.PlayToEnd(), locales.Timed()).Get, func(mode, _ int) {
							a.commit(func(cfg *catalog.Config) { cfg.Playlist.AdvanceMode = []string{"end", "duration"}[mode] })
						})
					})
					if a.config.Playlist.AdvanceMode == "duration" {
						ui.Divider()
						groupRow(locales.TimePerVideo(), locales.TimePerVideoDetail(), func() {
							interval := bound(&a.interval)
							ui.TextInput(interval).OnSubmit(a.applyInterval).Key("playback-interval").Style(style.Width(72), style.Radius(999)).Label(locales.IntervalSeconds())
							ui.Text(locales.SecondsUnit()).Style(style.TextColor(style.Palette.TextMuted))
							glassButton("apply-interval", nil, locales.Apply(), false).Disabled(func() bool {
								return strings.TrimSpace(interval.Get()) == strconv.Itoa(a.config.Playlist.IntervalSeconds)
							}).OnClick(a.applyInterval)
						})
						ui.Divider()
						groupRow(locales.DurationPresets(), "", func() {
							for _, seconds := range intervalPresets {
								label := locales.PresetSeconds(seconds)
								if seconds%60 == 0 {
									label = locales.PresetMinutes(seconds / 60)
								}
								active := a.config.Playlist.IntervalSeconds == seconds
								b := ui.ButtonBase().Key("preset-"+strconv.Itoa(seconds)).
									Style(style.Padding(5, 12), style.Radius(999)).Label(label)
								if active {
									b.Style(style.Background(style.Palette.Accent.Alpha(0.16)), style.TextColor(style.Palette.Accent))
								} else {
									b.Style(style.Background(style.Palette.Surface), style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)), style.Pressed(style.Background(style.Palette.SurfacePressed), style.TextColor(style.Palette.Text)))
								}
								b.OnClick(func() {
									a.interval = strconv.Itoa(seconds)
									a.applyInterval()
								})
								b.Children(func() {
									ui.Text(label).Style(style.FontSize(tahoe.TextSize(12)), style.FontWeight(600), style.SingleLine(true))
								})
							}
						})
					}
				})
			})
			// Order.
			ui.Column().Style(style.Gap(10), style.Width(style.Fill)).Children(func() {
				hasMissing := len(a.missingPlaylistIDs()) > 0
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
					sectionTitle(iconList, locales.PlaybackOrder(len(a.config.Playlist.VideoIDs)))
					ui.Box().Style(style.Grow(1))
					if len(a.config.Playlist.VideoIDs) > 0 && hasMissing {
						glassButton("add-all", iconPlus, locales.AddAllToPlaylist(), false).OnClick(a.addAllToPlaylist)
					}
					if len(a.config.Playlist.VideoIDs) > 0 {
						glassButton("clear-playlist", nil, locales.ClearPlaylist(), false).OnClick(a.clearPlaylist)
					}
				})
				if len(a.config.Playlist.VideoIDs) == 0 {
					group(func() {
						ui.Column().Style(style.Padding(22), style.Gap(8), style.Align(style.Center), style.Justify(style.Center), style.Width(style.Fill)).Children(func() {
							ui.Text(locales.EmptyPlaylist()).Style(style.FontWeight(600))
							ui.Text(locales.EmptyPlaylistDetail()).Style(style.FontSize(tahoe.TextSize(12)), style.TextColor(style.Palette.TextMuted))
							ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.Center), style.Margin(4, 0, 0, 0)).Children(func() {
								if len(a.config.Media) > 0 {
									glassButton("add-all", iconPlus, locales.AddAllToPlaylist(), false).OnClick(a.addAllToPlaylist)
								}
								glassButton("go-to-library", iconLibrary, locales.GoToLibrary(), false).OnClick(func() { a.navigate(sectionLibrary) })
							})
						})
					})
					return
				}
				group(func() {
					ids := a.config.Playlist.VideoIDs
					for i, id := range ids {
						m, ok := a.entry(id)
						if !ok {
							continue
						}
						if i > 0 {
							ui.Divider()
						}
						a.orderRow(i, len(ids), m)
					}
				})
			})
		})
	})
}

func (a *application) themeControls() {
	sectionTitle(iconPlaylist, locales.PlaylistThemes())
	ui.Row().Style(style.Wrap(true), style.Gap(8), style.Width(style.Fill)).Children(func() {
		glassButton("choose-theme", nil, locales.ActiveTheme(themeDisplayName(a.config.ActiveTheme)), false).Menu(func(menu *ui.Menu) {
			menu.Item(themeDisplayName(a.config.ActiveTheme)).ID("active-theme").Radio(true)
			for i, t := range a.config.OtherThemes {
				menu.Item(themeDisplayName(t.Name)).ID("theme-" + t.Name).OnClick(func() {
					a.commit(func(cfg *catalog.Config) { cfg.SwitchTheme(i) })
				})
			}
		})
		draft := bound(&a.themeName)
		ui.TextInput(draft).Placeholder(locales.EnterThemeName()).Key("theme-name").Style(style.Width(tahoe.TextSize(150))).Label(locales.ThemeName())
		unavailable := func() bool {
			name := strings.TrimSpace(draft.Get())
			return name == "" || name == a.config.ActiveTheme || slices.ContainsFunc(a.config.OtherThemes, func(t catalog.Theme) bool { return t.Name == name })
		}
		glassButton("create-theme", iconPlus, locales.CreateAndSwitch(), false).Disabled(unavailable).OnClick(func() {
			name := strings.TrimSpace(draft.Peek())
			if a.commit(func(cfg *catalog.Config) {
				cfg.OtherThemes = append(cfg.OtherThemes, catalog.Theme{Name: name, VideoIDs: []string{}})
				cfg.SwitchTheme(len(cfg.OtherThemes) - 1)
			}) {
				a.themeName = ""
			}
		})
		glassButton("rename-theme", nil, locales.RenameActiveTheme(), false).Disabled(unavailable).OnClick(func() {
			name := strings.TrimSpace(draft.Peek())
			if a.commit(func(cfg *catalog.Config) { cfg.ActiveTheme = name }) {
				a.themeName = ""
			}
		})
		glassButton("delete-theme", nil, locales.DeleteActiveTheme(), false).Disabled(len(a.config.OtherThemes) == 0).OnClick(func() {
			a.commit(func(cfg *catalog.Config) {
				cfg.SwitchTheme(0)
				cfg.OtherThemes = slices.Delete(cfg.OtherThemes, 0, 1)
			})
		})
	})
}

type playlistDrag struct {
	id   string
	from int
}

// moveVideoID returns a copy of ids with element from moved to index to.
func moveVideoID(ids []string, from, to int) []string {
	out := slices.Clone(ids)
	if from < 0 || from >= len(out) || to < 0 || to >= len(out) || from == to {
		return out
	}
	item := out[from]
	out = slices.Delete(out, from, from+1)
	out = slices.Insert(out, to, item)
	return out
}

func (a *application) reorderPlaylist(from, to int) {
	if from < 0 || from >= len(a.config.Playlist.VideoIDs) || to < 0 || to >= len(a.config.Playlist.VideoIDs) || from == to {
		return
	}
	a.commitQuiet(func(c *catalog.Config) {
		c.Playlist.VideoIDs = moveVideoID(c.Playlist.VideoIDs, from, to)
	})
}

func (a *application) missingPlaylistIDs() []string {
	var missing []string
	for _, m := range a.config.Media {
		if !slices.Contains(a.config.Playlist.VideoIDs, m.ID) {
			missing = append(missing, m.ID)
		}
	}
	return missing
}

func (a *application) addAllToPlaylist() {
	missing := a.missingPlaylistIDs()
	if len(missing) == 0 {
		return
	}
	if a.commit(func(c *catalog.Config) {
		for _, id := range missing {
			if !slices.Contains(c.Playlist.VideoIDs, id) {
				c.Playlist.VideoIDs = append(c.Playlist.VideoIDs, id)
			}
		}
	}) {
		a.status = locales.AddedToPlaylist(len(missing))
	}
}

func (a *application) clearPlaylist() {
	if len(a.config.Playlist.VideoIDs) == 0 {
		return
	}
	if a.commit(func(c *catalog.Config) { c.Playlist.VideoIDs = []string{} }) {
		a.status = locales.PlaylistCleared()
	}
}

func (a *application) orderRow(i, n int, m catalog.MediaEntry) {
	row := ui.Row().Key(m.ID).Style(style.Gap(12), style.Align(style.Center), style.Padding(8, 12), style.Width(style.Fill)).
		Drag(playlistDrag{id: m.ID, from: i})
	over := ui.NewSignal(-1)
	hovered, dragging := ui.NewSignal(false), ui.NewSignal(false)
	row.OnHover(hovered.Set).OnDragging(dragging.Set).OnDrop(func(d playlistDrag, _ ui.Point) { a.reorderPlaylist(d.from, i) }).OnDragOver(func(d playlistDrag, in bool) {
		if in && d.from != i {
			over.Set(d.from)
		} else {
			over.Set(-1)
		}
	})
	row.Style(style.Opacity(func() float32 {
		if dragging.Get() {
			return .45
		}
		return 1
	}), style.Background(func() style.Color {
		if over.Get() >= 0 {
			return style.Palette.Accent.Alpha(.06)
		}
		return style.Transparent
	}))
	row.Children(func() {
		ui.Dynamic(func() {
			if from := over.Get(); from >= 0 {
				line := ui.Box().Style(style.Position(style.Absolute), style.Left(12), style.Right(12), style.Height(2), style.Background(style.Palette.Accent)).PassThrough(true)
				if from > i {
					line.Style(style.Top(0))
				} else {
					line.Style(style.Bottom(0))
				}
			}
		})
		drawIcon(iconGrip, 14, style.Palette.TextMuted).Style(style.Cursor(style.CursorGrab))
		ui.Textf("%02d", i+1).Style(style.FontSize(tahoe.TextSize(12)), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.Width(tahoe.TextSize(22)), style.SingleLine(true))
		thumbBox(a.thumb(m.ID), 64, 36, 5)
		ui.Column().Style(style.Gap(1), style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Text(m.Name).Style(style.FontWeight(600), style.SingleLine(true))
			ui.Textf("%s · %s", clock(m.DurationSeconds), resolution(m.Width, m.Height)).Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(style.Palette.TextMuted))
		})
		controls := ui.Row().Style(style.Gap(2), style.Opacity(func() float32 {
			if hovered.Get() {
				return 1
			}
			return .55
		}))
		controls.Children(func() {
			iconButton("move-up", iconUp, locales.MoveUp()).Disabled(i == 0).OnClick(func() { a.reorderPlaylist(i, i-1) })
			iconButton("move-down", iconDown, locales.MoveDown()).Disabled(i == n-1).OnClick(func() { a.reorderPlaylist(i, i+1) })
			iconButton("remove-from-playlist", iconX, locales.RemoveFromPlaylist()).OnClick(func() { a.togglePlaylist(m.ID) })
		})
	})
}

func (a *application) displayCard(key, name string, builtIn bool) {
	c := ui.Current()
	state := a.liveDisplay(key)
	ui.Dynamic(func() {
		t := c.Theme()
		s := state.Get()
		current.fillContent(ui.Row().Key("disp-"+key).Style(style.Gap(14), style.Padding(12), style.Radius(16), style.Width(340), style.MaxWidth(480), style.Grow(1))).Children(func() {
			if s.ok {
				bm := a.thumb(s.media.ID)
				th := ui.ButtonBase().Key("disp-preview-"+key).Style(style.Width(128), style.Height(72), style.NoShrink(true), style.Radius(7), style.Overflow(style.Clip), style.Cursor(style.CursorPointer)).Label(locales.PreviewVideo(s.media.Name)).Tooltip(locales.PreviewVideo(s.media.Name))
				th.Children(func() {
					thumbBox(bm, 128, 72, 7)
				})
				th.OnClick(func() {
					a.previewMedia(s.media)
				})
			} else {
				thumbBox(nil, 128, 72, 7)
			}
			ui.Column().Style(style.Gap(5), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					drawIcon(iconMonitor, t.FontSize, style.Palette.TextMuted)
					ui.Text(name).Style(style.FontWeight(600), style.SingleLine(true), style.Shrink(1))
					if builtIn {
						ui.Badge(locales.BuiltInDisplay())
					}
				})
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.NoShrink(true), style.Background(s.color(t)))
					ui.Text(s.title()).Style(style.FontSize(tahoe.TextSize(12)), style.SingleLine(true), style.Shrink(1))
				})
				if s.ok && s.held {
					ui.Text(locales.PowerSavingHoldingFrame()).Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(style.Palette.TextMuted))
				}
				if s.ok && s.media.DurationSeconds > 0 {
					a.displayProgress(key, s)
				} else {
					ui.Text(s.detail()).Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(style.Palette.TextMuted))
				}
				a.pinButton(key)
			})
		})
	})
}

// Only the progress indicator and time label follow the playback clock.
func (a *application) displayProgress(key string, state displayState) {
	c := ui.Current()
	tick := ui.NewSignal(0)
	if !state.held && !state.waiting {
		ui.Effect(func() {
			tick.Get()
			ui.OnCleanup(c.After(time.Second, tick.Notify))
		})
	}
	position := ui.NewMemo(func() float64 {
		a.live.Get()
		tick.Get()
		return a.displayStateAt(key, c.Now()).position
	})
	duration := state.media.DurationSeconds
	ui.ProgressBar(func() float64 { return math.Min(1, position.Get()/duration) }).Label(locales.PlaybackProgress())
	ui.Text(func() string { return locales.DisplayTime(clock(position.Get()), clock(duration)) }).Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(style.Palette.TextMuted))
}

// pinButton chooses what display key plays: the playlist, or one video of
// the library, looped.
func (a *application) pinButton(key string) {
	pinned := a.config.Playlist.Pins[key]
	label := locales.PlayingPlaylist()
	if m, ok := a.entry(pinned); ok {
		label = locales.PinnedVideo(shorten(m.Name, 14))
	}
	ui.Row().Style(style.Margin(4, 0, 0, 0)).Children(func() {
		glassButton("pin-display", iconPlaylist, label, false).Menu(func(menu *ui.Menu) {
			menu.Item(locales.PlaylistChoice()).ID("display-playlist").Radio(pinned == "").OnClick(func() {
				a.pinDisplay(key, "")
			})
			menu.Separator()
			for _, m := range a.config.Media {
				menu.Item(m.Name).ID("pin-" + m.ID).Radio(pinned == m.ID).OnClick(func() {
					a.pinDisplay(key, m.ID)
				})
			}
		})
	})
}

// pinDisplay makes display key loop video id alone, or play the playlist
// when id is empty.
func (a *application) pinDisplay(key, id string) {
	if a.config.Playlist.Pins[key] == id {
		return
	}
	a.commit(func(c *catalog.Config) {
		if id == "" {
			delete(c.Playlist.Pins, key)
			return
		}
		if c.Playlist.Pins == nil {
			c.Playlist.Pins = map[string]string{}
		}
		c.Playlist.Pins[key] = id
	})
}

// pinAll makes every display loop video id alone, saving once.
func (a *application) pinAll(id string) {
	if len(a.displays) == 0 {
		return
	}
	a.commit(func(c *catalog.Config) {
		if c.Playlist.Pins == nil {
			c.Playlist.Pins = map[string]string{}
		}
		for _, d := range a.displays {
			c.Playlist.Pins[d.Identifier] = id
		}
	})
}

// pinnedOn names the displays that loop video id alone.
func (a *application) pinnedOn(id string) []string {
	var names []string
	for _, d := range a.displays {
		if a.config.Playlist.Pins[d.Identifier] == id {
			names = append(names, d.Name)
		}
	}
	return names
}

func (a *application) applyInterval() {
	n, e := strconv.Atoi(strings.TrimSpace(a.interval))
	if e != nil || n < 1 {
		a.status = locales.InvalidInterval()
		a.invalidate()
		return
	}
	a.commit(func(c *catalog.Config) { c.Playlist.IntervalSeconds = n })
}

// repairBanner offers to rebuild WallpaperAgent while the wallpaper looks
// stuck (recovery.go).
func (a *application) repairBanner() {

	current.fillContent(ui.Box().Style(style.Radius(14), style.Overflow(style.Clip), style.Width(style.Fill))).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Warning.Alpha(0.35))).Children(func() {
		ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(12, 14), style.Width(style.Fill), style.Background(style.Palette.Warning.Alpha(0.14))).Children(func() {
			drawIcon(iconAlert, 18, style.Palette.Warning)
			ui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Text(locales.WallpaperStalled()).Style(style.FontWeight(600))
				ui.Text(locales.WallpaperStalledDetail()).Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(style.Palette.TextMuted))
			})
			glassButton("repair-wallpaper", nil, locales.RepairWallpaper(), true).OnClick(func() { a.startWallpaperRepair() })
		})
	})
}
