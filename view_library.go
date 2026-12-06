package main

import (
	"slices"
	"strings"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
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

func (a *application) libraryView(c *ui.Context) {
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
	importAction := func(c *ui.Context) {
		glassButton(c, "import", iconImport, importLabel, true).Disabled(a.choosingImport || a.importing).OnClick(a.chooseImport)
	}
	pageFrame(c, locales.Library(), subtitle, func() {
		if len(a.config.Media) == 0 {
			return
		}
		importAction(c)
	}, func(top float32) {
		showImport := a.importing && a.importTotal > 0
		showGuide := len(a.config.Media) > 0 && len(a.displays) > 0 && !a.anyDisplayActive()
		filtered := data.filtered
		if len(a.config.Media) == 0 {
			empty := func() {
				emptyState(c, iconFilm, locales.LibraryEmpty(), locales.LibraryEmptyDetail(), func() {
					importAction(c)
				})
			}
			if showImport {
				ui.Column(c).Fill().Children(func() {
					ui.Box(c).Padding(top+10, 24, 6, 24).FillWidth().Children(func() { a.importProgressBanner(c) })
					empty()
				})
				return
			}
			empty()
			return
		}

		ui.Column(c).Fill().Children(func() {
			ui.Column(c).Padding(top+10, 24, 6, 24).Gap(8).FillWidth().Children(func() {
				if showImport {
					a.importProgressBanner(c)
				}
				if showGuide {
					a.wallpaperEnableBanner(c)
				}
				a.libraryToolbar(c)
			})
			if len(filtered) == 0 {
				emptyState(c, iconSearch, locales.NoMatchingVideos(), locales.NoMatchingVideosDetail(), func() {
					glassButton(c, "reset-filters", nil, locales.ResetFilters(), false).OnClick(func() {
						a.libraryQuery = ""
						a.libraryFilter = libraryFilterAll
					})
				})
				return
			}
			a.grid.Key = func(i int) any { return filtered[i].ID }
			a.grid.Label = func(i int) string { return filtered[i].Name }
			ui.GridView(c, &a.grid, len(filtered), 220, 214, func(i int) {
				m := filtered[i]
				a.mediaCard(c, m, data.order[m.ID])
			}).Gap(18).Grow(1).MinHeight(0).FillWidth().Padding(8, 24, 24, 24)
		})
	})
}

func (a *application) libraryToolbar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c.Key("library-toolbar")).Gap(12).AlignItems(ui.Center).FillWidth().Children(func() {
		current.fillContent(c, ui.Row(c).Grow(1).MinWidth(140).Height(tahoe.TextSize(c, segmentTrackHeight)).Padding(0, 12).Gap(8).AlignItems(ui.Center).Radius(999)).
			Children(func() {
				drawIcon(c, iconSearch, 14, t.TextMuted)
				in := ui.TextInputBase(c.Key("library-search"), &a.libraryQuery).Search().Grow(1).MinWidth(0).
					Placeholder(locales.SearchVideos()).Label(locales.SearchLibrary()).FocusBind(&a.focus, focusSearch)
				if in.Shortcut(0, ui.KeyEscape) && a.libraryQuery != "" {
					a.libraryQuery = ""
				}
				if a.libraryQuery != "" {
					iconButton(c, "clear-search", iconX, locales.ClearSearch()).OnClick(func() { a.libraryQuery = "" })
				}
			})
		glassSegmented(c, "library-filter", &a.libraryFilter, locales.FilterLibrary(), locales.FilterAll(), locales.FilterQueued(), locales.FilterNotQueued())
	})
}

func (a *application) wallpaperEnableBanner(c *ui.Context) {
	t := c.Theme()
	current.fillContent(c, ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(10, 14).Radius(14).FillWidth()).Children(func() {
		drawIcon(c, iconMonitor, 16, t.Accent)
		ui.Text(c, locales.EnableWallpaperNotice()).FontSize(tahoe.TextSize(c, 12)).Grow(1).MinWidth(0)
		glassButton(c, "open-wallpaper-settings", iconExternal, locales.WallpaperSettings(), false).OnClick(openWallpaperSettings)
	})
}

func (a *application) importProgressBanner(c *ui.Context) {
	t := c.Theme()
	n := min(a.importDone+1, a.importTotal)
	frac := float64(a.importDone) / float64(a.importTotal)
	current.fillContent(c, ui.Column(c).Gap(8).Padding(12, 14).Radius(14).FillWidth()).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
			ui.Spinner(c).Label(locales.ImportingLabel())
			ui.Text(c, locales.ImportingVideo(n, a.importTotal)).FontWeight(600)
			if a.importCurrent != "" {
				ui.Text(c, a.importCurrent).FontSize(tahoe.TextSize(c, 12)).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
			}
		})
		ui.Progress(c, frac).FillWidth().Label(locales.ImportProgress())
	})
}

func (a *application) mediaCard(c *ui.Context, m catalog.MediaEntry, order int) {
	t := c.Theme()
	inPlaylist := order != 0
	card := ui.Column(c).Grow(1).Gap(8).ContextMenu(func(menu *ui.Menu) {
		a.mediaMenu(menu, m, inPlaylist)
	})
	card.Children(func() {
		// Thumbnail with playlist order, live playing badge, and duration.
		thumb := ui.ButtonBase(c.Key("preview-"+m.ID)).Grow(1).MinHeight(0).Radius(10).Clip().Background(t.Surface).Cursor(ui.CursorPointer).
			Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.12)).Label(locales.PreviewVideo(m.Name))
		if thumb.Clicked() {
			a.previewMedia(m)
		}
		var playTarget float32
		if thumb.Hovered() {
			playTarget = 1
		}
		playK := thumb.AnimateTo("hover-play", playTarget, ui.Smooth)
		thumb.Children(func() {
			if bm := a.thumb(m.ID); bm != nil {
				ui.Image(c, bm).Fill().Fit(ui.Cover)
			} else {
				ui.Box(c).Fill().Center().TextColor(t.TextMuted).Children(func() { drawIcon(c, iconFilm, 28, c.Theme().TextMuted) })
			}
			if playK > 0.01 {
				scale := 0.86 + 0.14*playK
				overlay(ui.Box(c)).PassThrough().Center().Opacity(playK).Scale(scale, scale).Children(func() {
					mediaSurface(c, ui.Box(c).Size(56, 56).Radius(28).Center()).TextColor(ui.RGB(255, 255, 255)).Children(func() {
						drawIcon(c, iconPlay, 20, ui.RGB(255, 255, 255))
					})
				})
			}
			if inPlaylist {
				playlistBadge(c, locales.PlaylistPosition(order)).Absolute().Top(8).Left(8)
			}
			if playing := a.playingOn(m.ID); len(playing) > 0 {
				mediaSurface(c, ui.Row(c).PassThrough().Gap(5).AlignItems(ui.Center).Padding(3, 9).Radius(999)).
					Absolute().Bottom(8).Left(8).Tooltip(locales.PlayingOnDisplays(strings.Join(playing, locales.ListSeparator()))).
					Children(func() {
						ui.Box(c).Size(6, 6).Radius(3).Background(t.Success)
						ui.Text(c, locales.Playing()).FontSize(tahoe.TextSize(c, 11)).FontWeight(600).TextColor(ui.RGB(255, 255, 255))
					})
			}
			mediaPill(c, clock(m.DurationSeconds)).Absolute().Bottom(8).Right(8)
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if a.selected == m.ID {
				in := ui.TextInput(c.Key("rename-video"), &a.rename).Grow(1).Radius(999).Label(locales.VideoName()).
					Bind(&a.renameHandle).FocusBind(&a.focus, focusRename).OnSubmit(func() { a.commitRename(m.ID) })
				if in.Shortcut(0, ui.KeyEscape) {
					a.cancelRename()
				}
				iconButton(c, "save-name", iconCheck, locales.SaveName()).Disabled(strings.TrimSpace(a.rename) == "").OnClick(func() { a.commitRename(m.ID) })
				iconButton(c, "cancel-rename", iconX, locales.Cancel()).OnClick(a.cancelRename)
				return
			}
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				nameEl := current.onBackdrop(c, ui.Text(c, m.Name).FontSize(tahoe.TextSize(c, 13)).FontWeight(600).SingleLine(), false).Tooltip(locales.DoubleClickRename())
				if nameEl.DoubleClicked() {
					a.startRename(m)
				}
				res, rate := resolution(m.Width, m.Height), trimFloat(m.FrameRate)
				meta := locales.VideoFacts(res, rate)
				if sz := a.mediaSize(m); sz > 0 {
					meta = locales.VideoFactsWithSize(res, rate, sizeText(sz))
				}
				if on := a.pinnedOn(m.ID); len(on) > 0 {
					meta = locales.PinnedToDisplays(meta, strings.Join(on, locales.ListSeparator()))
				}
				current.onBackdrop(c, ui.Text(c, meta).FontSize(tahoe.TextSize(c, 11)).SingleLine(), true)
			})
			if inPlaylist {
				iconButton(c, "toggle-playlist", iconCheck, locales.RemoveFromPlaylist()).TextColor(t.Accent).OnClick(func() { a.togglePlaylist(m.ID) })
			} else {
				iconButton(c, "toggle-playlist", iconPlus, locales.AddToPlaylist()).OnClick(func() { a.togglePlaylist(m.ID) })
			}
			iconButton(c, "media-menu", iconMore, locales.More()).Menu(func(menu *ui.Menu) {
				a.mediaMenu(menu, m, inPlaylist)
			})
		})
	})
}

func (a *application) mediaMenu(menu *ui.Menu, m catalog.MediaEntry, inPlaylist bool) {
	if menu.Item(locales.Preview()).ID("preview").Chosen() {
		a.previewMedia(m)
	}
	if menu.Item(locales.Rename()).ID("rename").Chosen() {
		a.startRename(m)
	}
	toggleLabel := locales.AddToPlaylist()
	if inPlaylist {
		toggleLabel = locales.RemoveFromPlaylist()
	}
	if menu.Item(toggleLabel).ID("toggle-playlist").Chosen() {
		a.togglePlaylist(m.ID)
	}
	menu.Submenu(locales.SetAsWallpaper(), func(sub *ui.Menu) {
		for _, d := range a.displays {
			on := a.config.Playlist.Pins[d.Identifier] == m.ID
			if sub.Item(d.Name).ID("wall-" + d.Identifier).Checked(on).Chosen() {
				if on {
					a.pinDisplay(d.Identifier, "") // chosen again: back to the playlist
				} else {
					a.pinDisplay(d.Identifier, m.ID)
				}
			}
		}
		sub.Separator()
		if sub.Item(locales.AllDisplays()).ID("wall-all").Chosen() {
			a.pinAll(m.ID)
		}
	}).ID("wallpaper-displays").Disabled(len(a.displays) == 0)
	menu.Separator()
	if menu.Item(locales.DeleteFromLibrary()).ID("delete-video").Danger().Chosen() {
		a.deleteMedia(m)
	}
}

func (a *application) startRename(m catalog.MediaEntry) {
	a.selected = m.ID
	a.rename = m.Name
	a.focus = focusRename
	a.renameHandle.SelectAll()
}

func (a *application) cancelRename() {
	a.selected = ""
	a.rename = ""
	if a.focus == focusRename {
		a.focus = focusNone
	}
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
