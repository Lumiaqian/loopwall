package main

import (
	"slices"
	"strings"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
)

func (a *application) settingsView(c *ui.Context) {
	pageFrame(c, locales.Settings(), "", func() {
		chosen := ""
		if mygo.App.IsReady() {
			chosen = mygo.App.ChosenLocale()
		}
		languageSetting(c, chosen, mygo.App.SetLocale)
	}, func(top float32) {
		scrollBody(c, top, 720, func() {
			ui.Column(c).Gap(10).FillWidth().Children(func() {
				sectionTitle(c, iconPalette, locales.Appearance())
				group(c, func() {
					groupRow(c, locales.AppearanceMode(), "", func() {
						mode := max(0, slices.Index(appearances, a.prefs.Appearance))
						if glassSegmented(c, "appearance", &mode, locales.Appearance(), locales.FollowSystem(), locales.Light(), locales.Dark()) {
							a.prefs.Appearance = appearances[mode]
							a.savePrefs()
						}
					})
					ui.Divider(c)
					groupRow(c, locales.AccentColor(), locales.AccentDetail(), func() { a.accentSwatches(c) })
				})
			})
			ui.Column(c).Gap(10).FillWidth().Children(func() {
				sectionTitle(c, iconDrop, locales.LiquidGlass())
				group(c, func() {
					ui.Row(c).Gap(12).Padding(12).FillWidth().AlignItems(ui.Stretch).Children(func() {
						for i := range looks {
							a.lookCard(c, &looks[i])
						}
					})
				})
			})
			ui.Column(c).Gap(10).FillWidth().Children(func() {
				sectionTitle(c, iconSettings, locales.General())
				group(c, func() {
					switchRow(c, locales.KeepAwakeDetail(), func() {
						keepAwake := a.config.Playlist.KeepAwakeWhenLockedOnAC
						if glassSwitch(c, "keep-awake", &keepAwake, locales.KeepAwake()) {
							a.commit(func(cfg *catalog.Config) { cfg.Playlist.KeepAwakeWhenLockedOnAC = keepAwake })
						}
					})
					ui.Divider(c)
					switchRow(c, locales.PowerSavingDetail(), func() {
						powerSaving := a.config.Playlist.PowerSaving
						if glassSwitch(c, "power-saving", &powerSaving, locales.PowerSaving()) {
							a.commit(func(cfg *catalog.Config) { cfg.Playlist.PowerSaving = powerSaving })
						}
					})
					ui.Divider(c)
					switchRow(c, locales.OpenAtLoginDetail(), func() {
						if glassSwitch(c, "open-at-login", &a.login, locales.OpenAtLogin()) {
							if e := mygo.App.SetOpenAtLogin(a.login); e != nil {
								a.status = locales.LoginItemFailed(problemText(e))
								a.login = mygo.App.OpenAtLogin()
							}
						}
					})
					ui.Divider(c)
					groupRow(c, locales.SoftwareUpdate(), updateDetail(), func() {
						glassButton(c, "check-updates", nil, locales.CheckForUpdates(), false).Disabled(!updatesUsed).OnClick(func() {
							if updatesUsed {
								updater.CheckForUpdates()
							}
						})
					})
				})
			})
			a.shareSettings(c)
			ui.Column(c).Gap(10).FillWidth().Children(func() {
				sectionTitle(c, iconFolder, locales.SetupAndLibrary())
				group(c, func() {
					groupRow(c, locales.SystemWallpaper(), locales.SystemWallpaperSetup(), func() {
						glassButton(c, "open-wallpaper-settings", iconExternal, locales.Open(), false).OnClick(openWallpaperSettings)
					})
					ui.Divider(c)
					groupRow(c, locales.LibraryLocation(), shortPath(a.root), func() {
						glassButton(c, "reveal-library", iconFolder, locales.RevealInFinder(), false).OnClick(func() { _ = mygo.Shell.OpenPath(a.root) })
					})
				})
			})
			current.onBackdrop(c, ui.Text(c, locales.AppCredits(strings.TrimSpace("Loopwall "+mygo.App.Version()))).FontSize(tahoe.TextSize(c, 11)), true)
		})
	})
}

// accentSwatches lets the user pick the accent: a dot per color, the
// desktop's shown as a rainbow, the chosen one ringed.
func (a *application) accentSwatches(c *ui.Context) {
	t := c.Theme()
	for i, ac := range accents {
		chosen := ac.key == a.prefs.Accent || (a.prefs.Accent == "" && i == 0)
		name := ac.label()
		dot := ui.ButtonBase(c.Key("accent-"+ac.key)).Size(22, 22).Radius(11).Label(locales.AccentChoice(name)).Tooltip(name)
		if ac.color.A > 0 {
			dot.Background(ac.color)
		} else {
			dot.ConicGradient(ui.ConicGradient{Oklab: true, Stops: []ui.GradientStop{
				{Color: ui.Oklch(0.7, 0.2, 25), At: 0}, {Color: ui.Oklch(0.8, 0.17, 90), At: 0.25}, {Color: ui.Oklch(0.7, 0.17, 160), At: 0.5},
				{Color: ui.Oklch(0.6, 0.2, 270), At: 0.75}, {Color: ui.Oklch(0.7, 0.2, 25), At: 1},
			}})
		}
		if chosen {
			dot.Shadow(0, 0, 0, 2, t.Background).Shadow(0, 0, 0, 4, t.Text.Alpha(0.6))
		}
		if dot.Clicked() && !chosen {
			a.prefs.Accent = ac.key
			a.savePrefs()
		}
	}
}

// lookCard offers a look, as System Settings offers its appearances: a
// preview over the wallpaper now playing, its name, and what it does; the
// one chosen is ringed in the accent and checked.
func (a *application) lookCard(c *ui.Context, l *look) {
	t := c.Theme()
	chosen := l == current
	label := l.label()
	card := ui.ButtonBase(c.Key("look-"+l.key)).Grow(1).Width(0).Padding(6, 6, 10, 6).Radius(14).Gap(8).
		Label(locales.LiquidGlassChoice(label))
	card.Column().AlignItems(ui.Stretch).Justify(ui.Start)
	if card.Hovered() && !chosen {
		card.Background(t.SurfaceHover)
	}
	card.Children(func() {
		preview := a.lookPreview(c, l)
		if chosen {
			preview.Shadow(0, 0, 0, 2, t.Accent)
		}
		ui.Column(c).Gap(2).Padding(0, 4).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				name := ui.Text(c, label).FontWeight(600)
				if chosen {
					name.TextColor(t.Accent)
					drawIcon(c, iconCheck, 13, t.Accent)
				}
			})
			ui.Text(c, l.about()).FontSize(tahoe.TextSize(c, 11)).TextColor(t.TextMuted).MaxLines(2)
		})
	})
	if card.Clicked() && !chosen {
		a.prefs.Glass = l.key
		a.savePrefs()
	}
}

// lookPreview draws a small window in look l, over the wallpaper now
// playing: a sidebar, two panes and a button in the accent.
func (a *application) lookPreview(c *ui.Context, l *look) ui.Element {
	t := c.Theme()
	return ui.Box(c).FillWidth().Height(96).Radius(10).Clip().Border(1, t.Text.Alpha(0.12)).Children(func() {
		a.backdrop(c, l, 0.25)
		l.fillPane(c, ui.Box(c).Absolute().Top(5).Left(5).Bottom(5).Width(34).Radius(9))
		l.fillContent(c, ui.Box(c).Absolute().Top(14).Left(46).Right(7).Height(30).Radius(8))
		l.fillContent(c, ui.Box(c).Absolute().Top(52).Left(46).Right(7).Height(30).Radius(8))
		l.fillControl(c, ui.Box(c).Absolute().Top(24).Right(16).Size(20, 9).Radius(5), glass.Glass{Tint: t.Accent})
	})
}
