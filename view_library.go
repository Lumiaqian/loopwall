package main

import (
	"slices"
	"strings"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	libraryFilterAll = iota
	libraryFilterInPlaylist
	libraryFilterNotInPlaylist
)

// The catalog changes only when a configuration becomes current. Reuse its
// playlist order and the current search result across rebuilds of the view.
type libraryViewData struct {
	order    map[string]int
	filtered []catalog.MediaEntry
	query    string
	filter   int
}

func (a *application) libraryData() libraryViewData {
	data := &a.library
	if data.order == nil {
		data.order = make(map[string]int, len(a.config.Playlist.VideoIDs))
		for i, id := range a.config.Playlist.VideoIDs {
			data.order[id] = i + 1
		}
	} else if data.query == a.libraryQuery && data.filter == a.libraryFilter {
		return *data
	}
	data.query = a.libraryQuery
	data.filter = a.libraryFilter
	data.filtered = filterLibraryMedia(a.config.Media, data.order, data.query, data.filter)
	return *data
}

func filterLibraryMedia(media []catalog.MediaEntry, playlistOrder map[string]int, query string, filter int) []catalog.MediaEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" && filter == libraryFilterAll {
		return media
	}
	var out []catalog.MediaEntry
	for _, m := range media {
		switch filter {
		case libraryFilterInPlaylist:
			if playlistOrder[m.ID] == 0 {
				continue
			}
		case libraryFilterNotInPlaylist:
			if playlistOrder[m.ID] != 0 {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(m.Name), q) &&
			!strings.Contains(strings.ToLower(resolution(m.Width, m.Height)), q) {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (a *application) libraryView() {
	data := a.libraryData()
	inList := len(data.order)
	var totalBytes int64
	for _, m := range a.config.Media {
		totalBytes += a.mediaSize(m)
	}
	theme := themeDisplayName(a.config.ActiveTheme)
	subtitle := locales.LibrarySummary(len(a.config.Media), inList, theme)
	if totalBytes > 0 {
		subtitle = locales.LibrarySummaryWithSize(len(a.config.Media), inList, sizeText(totalBytes), theme)
	}
	importLabel := locales.ImportVideos()
	if a.importing {
		importLabel = locales.ScanningVideos()
		if a.importTotal > 0 {
			importLabel = locales.Importing()
		}
	}
	importAction := func() {
		glassButton("import", iconImport, importLabel, true).Disabled(a.choosingImport || a.importing).OnClick(a.chooseImport)
	}
	pageFrame(locales.Library(), subtitle, func() {
		if len(a.config.Media) == 0 {
			return
		}
		importAction()
	}, func(top func() float32) {
		padding := s.Dynamic(func() s.Attr { return s.Padding(top()+10, 24, 6, 24) })
		showImport := a.importing && a.importTotal > 0

		if len(a.config.Media) == 0 {
			empty := func() {
				emptyState(iconFilm, locales.LibraryEmpty(), locales.LibraryEmptyDetail(), func() {
					importAction()
				})
			}
			if showImport {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					ui.Box().Style(padding, s.Width(s.Fill)).Children(func() { a.importProgressBanner() })
					empty()
				})
				return
			}
			empty()
			return
		}

		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			var query *ui.Signal[string]
			var filter *ui.Signal[int]
			ui.Column().Style(padding, s.Gap(8), s.Width(s.Fill)).Children(func() {
				if showImport {
					a.importProgressBanner()
				}
				ui.Show(func() bool {
					a.live.Get()
					return len(a.displays) > 0 && !a.anyDisplayActive()
				}, a.wallpaperEnableBanner)
				query, filter = a.libraryToolbar()
			})
			ui.Dynamic(func() {
				query.Get()
				filter.Get()
				filtered := a.libraryData().filtered
				if len(filtered) == 0 {
					emptyState(iconSearch, locales.NoMatchingVideos(), locales.NoMatchingVideosDetail(), func() {
						glassButton("reset-filters", nil, locales.ResetFilters(), false).OnClick(func() { query.Set(""); filter.Set(libraryFilterAll) })
					})
					return
				}
				ui.GridView(filtered, func(m catalog.MediaEntry) string { return m.ID }, func(m catalog.MediaEntry, _ ui.ListRow) {
					a.mediaCard(m, data.order[m.ID])
				}).CellSize(220, 214).ItemLabel(func(m catalog.MediaEntry) string { return m.Name }).Style(s.Gap(18), s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(8, 24, 24, 24))
			})
		})
	})
}

func (a *application) libraryToolbar() (*ui.Signal[string], *ui.Signal[int]) {
	query := bound(&a.libraryQuery)
	var filter *ui.Signal[int]
	ui.Row().Key("library-toolbar").Style(s.Wrap(true), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
		current.fillContent(ui.Row().Style(s.Grow(1), s.MinWidth(tahoe.TextSize(158)), s.Height(tahoe.TextSize(segmentTrackHeight)), s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.Radius(999))).
			Children(func() {
				drawIcon(iconSearch, 14, s.Palette.TextMuted)
				ui.TextInputBase(query).Search().
					Placeholder(locales.SearchVideos()).Key("library-search").Style(s.Grow(1), s.MinWidth(0)).
					Label(locales.SearchLibrary()).FocusBind(a.focus, focusSearch).OnShortcut(0, ui.KeyEscape, func() { query.Set("") })
				ui.Dynamic(func() {
					if query.Get() != "" {
						iconButton("clear-search", iconX, locales.ClearSearch()).OnClick(func() { query.Set("") })
					}
				})
			})
		filter = glassSegmented("library-filter", &a.libraryFilter, locales.FilterLibrary(), locales.FilterAll(), locales.FilterQueued(), locales.FilterNotQueued())
	})
	return query, filter
}

func (a *application) wallpaperEnableBanner() {
	current.fillContent(ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(10, 14), s.Radius(14), s.Width(s.Fill))).Children(func() {
		drawIcon(iconMonitor, 16, s.Palette.Accent)
		ui.Text(locales.EnableWallpaperNotice()).Style(s.FontSize(tahoe.TextSize(12)), s.Grow(1), s.MinWidth(0))
		glassButton("open-wallpaper-settings", iconExternal, locales.WallpaperSettings(), false).OnClick(openWallpaperSettings)
	})
}

func (a *application) importProgressBanner() {
	n := min(a.importDone+1, a.importTotal)
	frac := float64(a.importDone) / float64(a.importTotal)
	current.fillContent(ui.Column().Style(s.Gap(8), s.Padding(12, 14), s.Radius(14), s.Width(s.Fill))).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Spinner().Label(locales.ImportingLabel())
			ui.Text(locales.ImportingVideo(n, a.importTotal)).Style(s.FontWeight(600))
			if a.importCurrent != "" {
				ui.Text(a.importCurrent).Style(s.FontSize(tahoe.TextSize(12)), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			}
		})
		ui.ProgressBar(frac).Style(s.Width(s.Fill)).Label(locales.ImportProgress())
	})
}

func (a *application) mediaCard(m catalog.MediaEntry, order int) {
	inPlaylist := order != 0
	card := ui.Column().Style(s.Grow(1), s.Gap(8)).ContextMenu(func(menu *ui.Menu) {
		a.mediaMenu(menu, m, inPlaylist)
	})
	card.Children(func() {
		// Thumbnail with playlist order, live playing badge, and duration.
		thumb := ui.ButtonBase().Key("preview-"+m.ID).Style(s.Grow(1), s.MinHeight(0), s.Radius(10), s.Overflow(s.Clip), s.Background(s.Palette.Surface), s.Cursor(s.CursorPointer), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: s.RGBA(0, 0, 0, 0.12)})).Label(locales.PreviewVideo(m.Name))
		thumb.OnClick(func() {
			a.previewMedia(m)
		})
		hover := ui.NewSignal[float32](0)
		thumb.OnHover(func(in bool) {
			if in {
				hover.Set(1)
			} else {
				hover.Set(0)
			}
		})
		playK := ui.AnimateTo(hover.Get, ui.Smooth)
		thumb.Children(func() {
			if bm := a.thumb(m.ID); bm != nil {
				ui.Image(bm).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
			} else {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted)).Children(func() { drawIcon(iconFilm, 28, s.Palette.TextMuted) })
			}
			ui.Dynamic(func() {
				if playK.Get() > 0.01 {
					overlay(ui.Box()).PassThrough(true).Style(s.Align(s.Center), s.Justify(s.Center), s.Opacity(playK.Get()), s.Scale(0.86+0.14*playK.Get())).Children(func() {
						mediaSurface(ui.Box().Style(s.Width(56), s.Height(56), s.Radius(28), s.Align(s.Center), s.Justify(s.Center))).Style(s.TextColor(s.RGB(255, 255, 255))).Children(func() {
							drawIcon(iconPlay, 20, s.RGB(255, 255, 255))
						})
					})
				}
			})
			if inPlaylist {
				playlistBadge(locales.PlaylistPosition(order)).Style(s.Position(s.Absolute), s.Top(8), s.Left(8))
			}
			ui.Dynamic(func() {
				a.live.Get()
				if playing := a.playingOn(m.ID); len(playing) > 0 {
					mediaSurface(ui.Row().PassThrough(true).Style(s.Gap(5), s.Align(s.Center), s.Padding(3, 9), s.Radius(999))).
						Style(s.Position(s.Absolute), s.Bottom(8), s.Left(8)).Tooltip(locales.PlayingOnDisplays(strings.Join(playing, locales.ListSeparator()))).
						Children(func() {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Success))
							ui.Text(locales.Playing()).Style(s.FontSize(tahoe.TextSize(11)), s.FontWeight(600), s.TextColor(s.RGB(255, 255, 255)))
						})
				}
			})
			mediaPill(clock(m.DurationSeconds)).Style(s.Position(s.Absolute), s.Bottom(8), s.Right(8))
		})
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			if a.selected == m.ID {
				name := bound(&a.rename)
				in := ui.TextInput(name).OnSubmit(func() { a.commitRename(m.ID) })
				in.Key("rename-video").Style(s.Grow(1), s.Radius(999)).Label(locales.VideoName()).FocusBind(a.focus, focusRename).OnShortcut(0, ui.KeyEscape, a.cancelRename)
				in.SetTextSelection(0, len(a.rename))
				iconButton("save-name", iconCheck, locales.SaveName()).Disabled(func() bool { return strings.TrimSpace(name.Get()) == "" }).OnClick(func() { a.commitRename(m.ID) })
				iconButton("cancel-rename", iconX, locales.Cancel()).OnClick(a.cancelRename)
				return
			}
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
				nameEl := current.onBackdrop(ui.Text(m.Name).Style(s.FontSize(tahoe.TextSize(13)), s.FontWeight(600), s.SingleLine(true)), false).Tooltip(locales.DoubleClickRename())
				nameEl.OnPointer(func(ev ui.PointerEvent) {
					if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
						a.startRename(m)
					}
				})
				res, rate := resolution(m.Width, m.Height), trimFloat(m.FrameRate)
				meta := locales.VideoFacts(res, rate)
				if sz := a.mediaSize(m); sz > 0 {
					meta = locales.VideoFactsWithSize(res, rate, sizeText(sz))
				}
				if on := a.pinnedOn(m.ID); len(on) > 0 {
					meta = locales.PinnedToDisplays(meta, strings.Join(on, locales.ListSeparator()))
				}
				current.onBackdrop(ui.Text(meta).Style(s.FontSize(tahoe.TextSize(11)), s.SingleLine(true)), true)
			})
			if inPlaylist {
				iconButton("toggle-playlist", iconCheck, locales.RemoveFromPlaylist()).Style(s.TextColor(s.Palette.Accent)).OnClick(func() { a.togglePlaylist(m.ID) })
			} else {
				iconButton("toggle-playlist", iconPlus, locales.AddToPlaylist()).OnClick(func() { a.togglePlaylist(m.ID) })
			}
			iconButton("media-menu", iconMore, locales.More()).Menu(func(menu *ui.Menu) {
				a.mediaMenu(menu, m, inPlaylist)
			})
		})
	})
}

func (a *application) mediaMenu(menu *ui.Menu, m catalog.MediaEntry, inPlaylist bool) {
	menu.Item(locales.Preview()).ID("preview").OnClick(func() {
		a.previewMedia(m)
	})
	menu.Item(locales.Rename()).ID("rename").OnClick(func() {
		a.startRename(m)
	})
	toggleLabel := locales.AddToPlaylist()
	if inPlaylist {
		toggleLabel = locales.RemoveFromPlaylist()
	}
	menu.Item(toggleLabel).ID("toggle-playlist").OnClick(func() {
		a.togglePlaylist(m.ID)
	})
	menu.Submenu(locales.SetAsWallpaper(), func(sub *ui.Menu) {
		for _, d := range a.displays {
			on := a.config.Playlist.Pins[d.Identifier] == m.ID
			sub.Item(d.Name).ID("wall-" + d.Identifier).Checked(on).OnClick(func() {
				if on {
					a.pinDisplay(d.Identifier, "") // chosen again: back to the playlist
				} else {
					a.pinDisplay(d.Identifier, m.ID)
				}
			})
		}
		sub.Separator()
		sub.Item(locales.AllDisplays()).ID("wall-all").OnClick(func() {
			a.pinAll(m.ID)
		})
	}).ID("wallpaper-displays").Disabled(len(a.displays) == 0)
	menu.Separator()
	menu.Item(locales.DeleteFromLibrary()).ID("delete-video").Danger().OnClick(func() {
		a.deleteMedia(m)
	})
}

func (a *application) startRename(m catalog.MediaEntry) {
	a.selected = m.ID
	a.rename = m.Name
	if a.focus != nil {
		a.focus.Set(focusRename)
	}
	a.invalidate()
}

func (a *application) cancelRename() {
	a.selected = ""
	a.rename = ""
	if a.focus != nil && a.focus.Peek() == focusRename {
		a.focus.Set(focusNone)
	}
	a.invalidate()
}

func (a *application) commitRename(id string) {
	name := strings.TrimSpace(a.rename)
	if name == "" {
		return
	}
	a.cancelRename()
	a.commit(func(c *catalog.Config) {
		for i := range c.Media {
			if c.Media[i].ID == id {
				c.Media[i].Name = name
			}
		}
	})
}

func (a *application) togglePlaylist(id string) {
	a.commit(func(c *catalog.Config) {
		if slices.Contains(c.Playlist.VideoIDs, id) {
			c.Playlist.VideoIDs = slices.DeleteFunc(c.Playlist.VideoIDs, func(v string) bool { return v == id })
		} else {
			c.Playlist.VideoIDs = append(c.Playlist.VideoIDs, id)
		}
	})
}
