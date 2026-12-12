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
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *application) settingsView() {
	pageFrame(locales.Settings(), "", func() {
		chosen := ""
		if mygo.App.IsReady() {
			chosen = mygo.App.ChosenLocale()
		}
		languageSetting(chosen, mygo.App.SetLocale)
	}, func(top func() float32) {
		a.scrollBody(top, 720, func() {
			ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				sectionTitle(iconPalette, locales.Appearance())
				group(func() {
					groupRow(locales.AppearanceMode(), "", func() {
						mode := max(0, slices.Index(appearances, a.prefs.Appearance))
						onChange(glassSegmented("appearance", &mode, locales.Appearance(), locales.FollowSystem(), locales.Light(), locales.Dark()).Get, func(mode, _ int) {
							a.prefs.Appearance = appearances[mode]
							a.savePrefs()
						})
					})
					ui.Divider()
					groupRow(locales.AccentColor(), locales.AccentDetail(), func() { a.accentSwatches() })
				})
			})
			ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				sectionTitle(iconDrop, locales.LiquidGlass())
				group(func() {
					ui.Row().Style(s.Gap(12), s.Padding(12), s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
						for i := range looks {
							a.lookCard(&looks[i])
						}
					})
				})
			})
			ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				sectionTitle(iconSettings, locales.General())
				group(func() {
					switchRow(locales.KeepAwakeDetail(), func() {
						keepAwake := a.config.Playlist.KeepAwakeWhenLockedOnAC
						glassSwitch("keep-awake", &keepAwake, locales.KeepAwake(), func() {
							a.commit(func(cfg *catalog.Config) { cfg.Playlist.KeepAwakeWhenLockedOnAC = keepAwake })
						})
					})
					ui.Divider()
					switchRow(locales.PowerSavingDetail(), func() {
						powerSaving := a.config.Playlist.PowerSaving
						glassSwitch("power-saving", &powerSaving, locales.PowerSaving(), func() {
							a.commit(func(cfg *catalog.Config) { cfg.Playlist.PowerSaving = powerSaving })
						})
					})
					ui.Divider()
					switchRow(locales.OpenAtLoginDetail(), func() {
						glassSwitch("open-at-login", &a.login, locales.OpenAtLogin(), func() {
							if e := mygo.App.SetOpenAtLogin(a.login); e != nil {
								a.status = locales.LoginItemFailed(problemText(e))
								a.login = mygo.App.OpenAtLogin()
								a.invalidate()
							}
						})
					})
					ui.Divider()
					groupRow(locales.SoftwareUpdate(), updateDetail(), func() {
						glassButton("check-updates", nil, locales.CheckForUpdates(), false).Disabled(!updatesUsed).OnClick(func() {
							if updatesUsed {
								updater.CheckForUpdates()
							}
						})
					})
				})
			})
			a.shareSettings()
			ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				sectionTitle(iconFolder, locales.SetupAndLibrary())
				group(func() {
					groupRow(locales.SystemWallpaper(), locales.SystemWallpaperSetup(), func() {
						glassButton("open-wallpaper-settings", iconExternal, locales.Open(), false).OnClick(openWallpaperSettings)
					})
					ui.Divider()
					groupRow(locales.LibraryLocation(), shortPath(a.root), func() {
						glassButton("reveal-library", iconFolder, locales.RevealInFinder(), false).OnClick(func() { _ = mygo.Shell.OpenPath(a.root) })
					})
				})
			})
			current.onBackdrop(ui.Text(locales.AppCredits(strings.TrimSpace("Loopwall "+mygo.App.Version()))).Style(s.FontSize(tahoe.TextSize(11))), true)
		})
	})
}

// accentSwatches lets the user pick the accent: a dot per color, the
// desktop's shown as a rainbow, the chosen one ringed.
func (a *application) accentSwatches() {
	for i, ac := range accents {
		chosen := ac.key == a.prefs.Accent || (a.prefs.Accent == "" && i == 0)
		name := ac.label()
		dot := ui.ButtonBase().Key("accent-"+ac.key).Style(s.Width(22), s.Height(22), s.Radius(11)).Label(locales.AccentChoice(name)).Tooltip(name)
		if ac.color.A > 0 {
			dot.Style(s.Background(ac.color))
		} else {
			dot.Style(ui.GradientFill(ui.ConicGradient{Oklab: true, Stops: []ui.GradientStop{
				{Color: s.Oklch(0.7, 0.2, 25), At: 0}, {Color: s.Oklch(0.8, 0.17, 90), At: 0.25}, {Color: s.Oklch(0.7, 0.17, 160), At: 0.5},
				{Color: s.Oklch(0.6, 0.2, 270), At: 0.75}, {Color: s.Oklch(0.7, 0.2, 25), At: 1},
			}}))
		}
		if chosen {
			dot.Style(s.Shadow(s.BoxShadow{Spread: 2, Color: s.Palette.Background}, s.BoxShadow{Spread: 4, Color: s.Palette.Text.Alpha(0.6)}))
		}
		if !chosen {
			dot.OnClick(func() {
				a.prefs.Accent = ac.key
				a.savePrefs()
			})
		}
	}
}

// lookCard offers a look, as System Settings offers its appearances: a
// preview over the wallpaper now playing, its name, and what it does; the
// one chosen is ringed in the accent and checked.
func (a *application) lookCard(l *look) {
	chosen := l == current
	label := l.label()
	card := ui.ButtonBase().Key("look-"+l.key).Style(s.Grow(1), s.Width(0), s.Padding(6, 6, 10, 6), s.Radius(14), s.Gap(8)).
		Label(locales.LiquidGlassChoice(label))
	card.Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start))
	if !chosen {
		card.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
	}
	card.Children(func() {
		preview := a.lookPreview(l)
		if chosen {
			preview.Style(s.Shadow(s.BoxShadow{Spread: 2, Color: s.Palette.Accent}))
		}
		ui.Column().Style(s.Gap(2), s.Padding(0, 4)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				name := ui.Text(label).Style(s.FontWeight(600))
				if chosen {
					name.Style(s.TextColor(s.Palette.Accent))
					drawIcon(iconCheck, 13, s.Palette.Accent)
				}
			})
			ui.Text(l.about()).Style(s.FontSize(tahoe.TextSize(11)), s.TextColor(s.Palette.TextMuted))
		})
	})
	if !chosen {
		card.OnClick(func() {
			a.prefs.Glass = l.key
			a.savePrefs()
		})
	}
}

// lookPreview draws a small window in look l, over the wallpaper now
// playing: a sidebar, two panes and a button in the accent.
func (a *application) lookPreview(l *look) ui.Element {
	return ui.Box().Style(s.Width(s.Fill), s.Height(96), s.Radius(10), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(0.12))).Children(func() {
		a.backdrop(l, 0.25)
		l.fillPane(ui.Box().Style(s.Position(s.Absolute), s.Top(5), s.Left(5), s.Bottom(5), s.Width(34), s.Radius(9)))
		l.fillContent(ui.Box().Style(s.Position(s.Absolute), s.Top(14), s.Left(46), s.Right(7), s.Height(30), s.Radius(8)))
		l.fillContent(ui.Box().Style(s.Position(s.Absolute), s.Top(52), s.Left(46), s.Right(7), s.Height(30), s.Radius(8)))
		l.fillControl(ui.Box().Style(s.Position(s.Absolute), s.Top(24), s.Right(16), s.Width(20), s.Height(9), s.Radius(5)), glass.Glass{Tint: s.Palette.Accent})
	})
}
