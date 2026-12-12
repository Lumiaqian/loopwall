package main

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Lumiaqian/loopwall/internal/share"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// nearbyBadge counts the Macs found, once looking for them.
func (a *application) nearbyBadge() string {
	if a.share == nil || len(a.share.peers) == 0 {
		return ""
	}
	return fmt.Sprint(len(a.share.peers))
}

// nearbyView lists the Macs sharing their libraries on the network: a
// pairing to make with each new one, and what the paired ones share, to
// pull copies of. Showing it starts looking for them.
func (a *application) nearbyView() {
	a.browse()
	pageFrame(locales.NearbyMacs(), locales.NearbyDetail(), nil, func(top func() float32) {
		a.scrollBody(top, 0, func() {
			s := a.share
			switch {
			case s == nil:
				emptyState(iconNearby, locales.SharingUnavailable(), locales.SharingUnavailableDetail())
			case len(s.peers) == 0 && browseProblem(s.status) != "":
				detail := locales.NearbySearchErrorDetail(browseProblem(s.status))
				var action func()
				if s.status.Denied {
					detail = locales.NetworkPermissionDetail()
					action = func() { localNetworkButton() }
				}
				emptyState(iconAlert, locales.NearbySearchFailed(), detail, action)
			case len(s.peers) == 0:
				detail := locales.NearbySearchDetail()
				if a.prefs.Share && s.status.Advertised {
					detail = locales.NearbySearchWhileSharing(detail, s.name)
				}
				emptyState(iconNearby, locales.NearbySearching(), detail, func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.TextColor(style.Palette.TextMuted)).Children(func() {
						ui.Spinner().Label(locales.ScanningNetworkLabel())
						ui.Text(locales.ScanningNetwork()).Style(style.FontSize(tahoe.TextSize(12)))
					})
				})
			default:
				for _, p := range s.peers {
					a.peerSection(p)
				}
			}
		})
	})
}

// codeFont is the font pairing codes are shown and typed in.
const codeFont = "SF Mono, Menlo, monospace"

// warnRow is a line of warning on its own.
func warnRow(text string) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(8, 14), style.Width(style.Fill), style.TextColor(style.Palette.Warning)).Children(func() {
		drawIcon(iconAlert, t.FontSize, style.Palette.Warning)
		ui.Text(text).Style(style.FontSize(tahoe.TextSize(12)), style.Grow(1))
	})
}

// The server can change codes and grants independently of discovery.
func (a *application) watchSharing() {
	if a.live != nil {
		a.live.Get()
	}
}

func (s *sharing) watch(key string, render func()) {
	if s.updates == nil {
		s.updates = make(map[string]*ui.Signal[int])
	}
	signal := ui.NewSignal(0)
	s.updates[key] = signal
	ui.OnCleanup(func() {
		if s.updates[key] == signal {
			delete(s.updates, key)
		}
	})
	ui.Dynamic(func() { signal.Get(); render() })
}

func (a *application) peerSection(p share.Peer) {
	s := a.share
	type access struct{ paired, verified bool }
	ui.DynamicOn(func() access {
		a.watchSharing()
		pairing, paired := s.store.Paired(p.Device)
		return access{paired, pairing.Verified}
	}, func(state access) {
		s.watch(p.Device, func() { a.peerContent(p, state.paired, state.verified) })
	})
}

func (a *application) peerContent(p share.Peer, paired, verified bool) {
	c := ui.Current()
	s := a.share
	ui.Column().Key("peer-"+p.Device).Style(style.Gap(10), style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			sectionTitle(iconMonitor, p.Name)
			ui.Box().Style(style.Grow(1))
			if paired {
				r := s.remotes[p.Device]
				glassButton("refresh-peer", iconRepeat, locales.Refresh(), false).Disabled(r != nil && r.loading).OnClick(func() { a.listRemote(p) })
				glassButton("unpair-peer", nil, locales.Unpair(), false).OnClick(func() { a.unpairDevice(p.Device) })
			}
		})
		if sameNameDevices(s.peers)[p.Device] {
			warnRow(locales.DuplicatePeerName())
		}
		if paired && !verified {
			warnRow(locales.UnverifiedPairingNotice())
		}
		if !paired {
			glassButton("show-legacy-peer", nil, locales.LegacyPairingOptions(), false).OnClick(func() {
				defer a.invalidate()
				s.legacyPeer = ""
				if s.manualPeer == p.Device {
					s.manualPeer = ""
				} else {
					s.manualPeer = p.Device
				}
			})
			if s.manualPeer == p.Device {
				warnRow(locales.LegacyPairingWarning())
				glassButton("allow-legacy-once", nil, locales.UseLegacyCodeOnce(), false).OnClick(func() { s.legacyPeer = p.Device; a.invalidate() })
				if s.legacyPeer == p.Device {
					warnRow(locales.UsingLegacyCode())
				}
			}
			group(func() {
				code := s.code(p.Device)
				if clean := sanitizePairingLive(*code); clean != *code {
					*code = clean
				}
				t := ui.Untrack(c.Theme)
				value := ui.NewSignal(*code)
				onChange(value.Get, func(v, _ string) {
					*code = sanitizePairingLive(v)
					if v != *code {
						value.Set(*code)
					}
				})
				ui.Column().Style(style.Gap(10), style.Padding(12, 14), style.Width(style.Fill)).Children(func() {
					ui.Column().Style(style.Gap(3), style.Width(style.Fill)).Children(func() {
						ui.Text(locales.PasteOrTypeCode())
						ui.Text(locales.PeerPairingInstructions(p.Name)).
							Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(style.Palette.TextMuted))
					})
					ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
						in := ui.TextInput(value)
						in.
							Placeholder(locales.EnterPeerCode()).
							OnPaste(func(text string) bool {
								if text == "" {
									return false
								}
								cleaned := cleanPairingInput(text)
								if cleaned == text {
									return false
								}
								start, end := in.TextSelection()
								in.ReplaceText(start, end, cleaned)
								return true
							}).
							OnSubmit(func() {
								if _, _, ok := pairingInputFeedback(*code); ok {
									a.pair(p)
								}
							}).Key("pairing-code").Style(style.Grow(1), style.MinWidth(0), style.Radius(999), style.Font(codeFont)).Label(locales.PairingCode())

						glassButton("paste-code", iconClipboard, locales.Paste(), false).Disabled(s.pairing[p.Device]).OnClick(func() {
							pasted := cleanPairingInput(c.Clipboard().Text())
							if pasted == "" {
								a.status = locales.ClipboardEmpty()
								a.invalidate()
								return
							}
							value.Set(pasted)
						})
						label := locales.Pair()
						if s.pairing[p.Device] {
							label = locales.Pairing()
						}
						glassButton("pair-"+p.Device, iconLink, label, true).
							Disabled(func() bool { _, _, ok := pairingInputFeedback(value.Get()); return s.pairing[p.Device] || !ok }).OnClick(func() { a.pair(p) })
					})
				})
				ui.Dynamic(func() {
					fbKind, fbText, _ := pairingInputFeedback(value.Get())
					switch fbKind {
					case pairingHintWarning:
						ui.Divider()
						warnRow(fbText)
					case pairingHintValid:
						ui.Divider()
						ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(8, 14), style.Width(style.Fill), style.TextColor(style.Palette.Success)).Children(func() {
							drawIcon(iconCheck, t.FontSize, style.Palette.Success)
							ui.Text(fbText).Style(style.FontSize(tahoe.TextSize(12)), style.Grow(1))
						})
					case pairingHintProgress:
						ui.Divider()
						ui.Text(fbText).Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(style.Palette.TextMuted), style.Padding(8, 14))
					}
				})
			})
			return
		}
		r := s.remotes[p.Device]
		switch {
		case r == nil || (r.err == nil && r.items == nil):
			current.onBackdrop(ui.Text(locales.LoadingPeerLibrary()).Style(style.FontSize(tahoe.TextSize(12))), true)
		case r.err != nil:
			group(func() {
				groupRow(locales.PeerLibraryFailed(), friendly(r.err), func() {
					if errors.Is(r.err, share.ErrNotPaired) || errors.Is(r.err, share.ErrChangedCertificate) {
						glassButton("pair-again", iconLink, locales.PairAgain(), true).OnClick(func() { a.unpairDevice(p.Device) })
					} else {
						glassButton("retry-peer", iconRepeat, locales.Retry(), false).OnClick(func() { a.listRemote(p) })
					}
				})
			})
		case len(r.items) == 0:
			current.onBackdrop(ui.Text(locales.PeerLibraryEmpty()).Style(style.FontSize(tahoe.TextSize(12))), true)
		default:
			ui.Row().Style(style.Wrap(true), style.Gap(18), style.Width(style.Fill), style.Align(style.Start)).Children(func() {
				for _, it := range r.items {
					key := p.Device + "/" + it.ID
					s.watch(key, func() { a.remoteCard(p, it, key) })
				}
			})
		}
	})
}

// remoteCard is a video a peer shares: its thumbnail and facts, and
// whether this Mac has it, is pulling it, or may.
func (a *application) remoteCard(p share.Peer, it share.Item, key string) {
	s := a.share
	pl := s.pulls[key]
	local, have := a.pulled(p, it.ID)
	ui.Column().Key(key).Style(style.Width(236), style.Gap(8)).Children(func() {
		ui.Box().Style(style.Width(236), style.Height(133), style.Radius(10), style.Overflow(style.Clip), style.Background(style.Palette.Surface), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: style.RGBA(0, 0, 0, 0.12)})).Children(func() {
			if bm, _ := s.thumbs.Get(key); bm != nil {
				ui.Image(bm).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
			} else {
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.TextColor(style.Palette.TextMuted)).Children(func() { drawIcon(iconFilm, 28, style.Palette.TextMuted) })
			}
			mediaPill(clock(it.DurationSeconds)).Style(style.Position(style.Absolute), style.Bottom(8), style.Right(8))
			if pl != nil && pl.err == nil {
				var f float64
				if pl.total > 0 {
					f = float64(pl.done) / float64(pl.total)
				}
				mediaPill(fmt.Sprintf("%.0f%%", f*100)).Style(style.Position(style.Absolute), style.Bottom(8), style.Left(8))
				ui.ProgressBar(f).Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0)).Label(locales.DownloadProgress())
			}
		})
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0)).Children(func() {
				current.onBackdrop(ui.Text(it.Name).Style(style.FontSize(tahoe.TextSize(13)), style.FontWeight(600), style.SingleLine(true)), false)
				meta := locales.VideoFactsWithSize(resolution(it.Width, it.Height), trimFloat(it.FrameRate), sizeText(it.Size))
				current.onBackdrop(ui.Text(meta).Style(style.FontSize(tahoe.TextSize(11)), style.SingleLine(true)), true)
			})
			switch {
			case have:
				ui.Row().Style(style.Gap(4), style.Align(style.Center), style.TextColor(style.Palette.Accent)).Tooltip(locales.ImportedAs(local.Name)).Children(func() {
					drawIcon(iconCheck, 13, style.Palette.Accent)
					ui.Text(locales.ImportedLabel()).Style(style.FontSize(tahoe.TextSize(12)), style.FontWeight(600))
				})
			case pl != nil && pl.err == nil:
				iconButton("cancel-download", iconX, locales.CancelDownload()).OnClick(pl.cancel)
			default:
				label := locales.Import()
				if pl != nil {
					label = locales.Retry()
				}
				glassButton("pull-video", iconImport, label, false).OnClick(func() { a.pullVideo(p, it) })
			}
		})
		if pl != nil && pl.err != nil {
			ui.Text(friendly(pl.err)).Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(style.Palette.Warning), style.MaxLines(2))
		}
	})
}

// shareSettings turns sharing this library on and off, shows the code to
// pair with it, and the devices paired.
func (a *application) shareSettings() {
	c := ui.Current()
	s := a.share
	if s == nil {
		return
	}
	t := ui.Untrack(c.Theme)
	ui.Column().Style(style.Gap(10), style.Width(style.Fill)).Children(func() {
		sectionTitle(iconNearby, locales.LocalNetworkSharing())
		group(func() {
			switchRow(locales.ShareLibraryDetail(), func() {
				glassSwitch("share-library", &a.prefs.Share, locales.ShareLibrary(), func() {
					a.setSharing(a.prefs.Share)
				})
			})
			if a.shareSaveError != nil {
				groupRow(locales.ShareSettingsNotSaved(), locales.ShareSaveFailed(problemText(a.shareSaveError)), func() { glassButton("save-sharing", nil, locales.RetrySave(), false).OnClick(a.saveShareSettings) })
			}
			if s.err != nil {
				ui.Divider()
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(10, 14), style.Width(style.Fill), style.TextColor(style.Palette.Warning)).Children(func() {
					drawIcon(iconAlert, t.FontSize, style.Palette.Warning)
					ui.Text(locales.CannotShare(problemText(s.err))).Style(style.FontSize(tahoe.TextSize(12)), style.Grow(1))
				})
			}
			if a.prefs.Share && s.err == nil {
				ui.Divider()
				note, problem := publishNote(s.status, s.name)
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(10, 14), style.Width(style.Fill)).Children(func() {
					dot := ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.NoShrink(true), style.Background(style.Palette.Success))
					text := ui.Text(note).Style(style.FontSize(tahoe.TextSize(12)), style.Grow(1))
					switch {
					case problem:
						dot.Style(style.Background(style.Palette.Warning))
						text.Style(style.TextColor(style.Palette.Warning))
					case !s.status.Advertised:
						dot.Style(style.Background(style.Palette.TextMuted))
						text.Style(style.TextColor(style.Palette.TextMuted))
					}
					if s.status.Denied {
						localNetworkButton()
					}
				})
				ui.Divider()
				ui.DynamicOn(func() string {
					a.watchSharing()
					return s.server.PairingCode()
				}, a.pairingControls)
			}
			devices := ui.NewMemoFunc(func() []grantedDevice {
				a.watchSharing()
				return s.grantedDevices()
			}, slices.Equal[[]grantedDevice])
			ui.Dynamic(func() {
				for _, g := range devices.Get() {
					ui.Divider()
					detail := locales.PairingMutualAccess()
					if !g.mutual {
						detail = locales.PairingOneWayAccess()
					}
					date := time.Unix(g.pairedAt, 0)
					pairedDetail := locales.PairedDeviceDetail(detail, date)
					if g.legacy {
						pairedDetail = locales.PairedLegacyDeviceDetail(detail, date)
					}
					groupRow(g.name, pairedDetail, func() {
						glassButton("unpair-peer", nil, locales.Unpair(), false).OnClick(func() { a.unpairDevice(g.device) })
					})
				}
			})
		})
	})
}

func (a *application) pairingControls(code string) {
	s := a.share
	c := ui.Current()
	pair, _ := share.ParsePairCode(code)
	copied := code != "" && s.copiedCode == code && c.Now().Before(s.copiedUntil)
	if copied {
		ui.OnCleanup(c.After(s.copiedUntil.Sub(c.Now()), a.invalidate))
	}
	groupRow(locales.PairingCode(), locales.PairingCodeDetail(), func() {
		if digits := pair.Secret; len(digits) == 6 {
			ui.Text(digits[:3]+" "+digits[3:]).Style(style.Font(codeFont), style.FontSize(tahoe.TextSize(20)), style.FontWeight(style.Bold))
		}
		if code != "" && s.showManualCode {
			copyLabel, copyIcon := locales.Copy(), iconCopy
			if copied {
				copyLabel, copyIcon = locales.Copied(), iconCheck
			}
			glassButton("copy-pairing-code", copyIcon, copyLabel, false).OnClick(func() {
				a.copyPairingCode()
				a.invalidate()
			})
		}
		glassButton("new-pairing-code", nil, locales.NewPairingCode(), false).OnClick(func() {
			s.copiedCode = ""
			s.server.NewCode()
			a.invalidate()
		})
	})
	if code == "" {
		ui.Text(locales.PairingCodeExpired()).Style(style.FontWeight(600), style.TextColor(style.Palette.Warning)).Style(style.Padding(0, 14, 12))
	} else {
		label := locales.ShowFullPairingCode()
		if s.showManualCode {
			label = locales.HideFullPairingCode()
		}
		glassButton("manual-pairing-code", nil, label, false).OnClick(func() {
			s.showManualCode = !s.showManualCode
			a.invalidate()
		})
	}
	if code != "" && s.showManualCode {
		first, second := codeLines(code)
		ui.Column().Style(style.Gap(4)).Style(style.Padding(0, 14, 12)).Children(func() {
			ui.Text(first).Style(style.Font(codeFont), style.FontSize(tahoe.TextSize(20)), style.FontWeight(style.Bold), style.TextColor(style.Palette.Accent)).Selectable()
			ui.Text(second).Style(style.Font(codeFont), style.FontSize(tahoe.TextSize(20)), style.FontWeight(style.Bold), style.TextColor(style.Palette.Accent)).Selectable()
		})
	}
	ui.Divider()
	expanded := s.showLegacyPairing || a.prefs.ShareLegacy
	chevron := iconRight
	if expanded {
		chevron = iconDown
	}
	legacyState := ""
	if a.prefs.ShareLegacy {
		legacyState = locales.LegacyEnabled()
	}
	toggle := ui.ButtonBase().Key("legacy-disclosure").Style(style.Width(style.Fill), style.Padding(10, 14)).Label(locales.LegacyCompatibilityOptions())
	toggle.Style(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
	if !a.prefs.ShareLegacy {
		toggle.OnClick(func() {
			s.showLegacyPairing = !s.showLegacyPairing
			a.invalidate()
		})
	}
	toggle.Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			drawIcon(chevron, 14, style.Palette.TextMuted)
			ui.Text(locales.LegacyCompatibilityOptions()).Style(style.FontSize(tahoe.TextSize(12)), style.TextColor(style.Palette.TextMuted), style.Grow(1))
			if legacyState != "" {
				ui.Text(legacyState).Style(style.FontSize(tahoe.TextSize(11)), style.FontWeight(600), style.TextColor(style.Palette.Warning))
			}
		})
	})
	if expanded {
		ui.Divider()
		switchRow(locales.AllowLegacyDetail(), func() {
			glassSwitch("share-legacy", &a.prefs.ShareLegacy, locales.AllowLegacyPairing(), func() {
				a.setLegacyPairing(a.prefs.ShareLegacy)
			})
		})
		if a.prefs.ShareLegacy {
			ui.Divider()
			warnRow(locales.LegacyImpersonationWarning())
			if legacy := pair.Secret; len(legacy) == 6 {
				ui.Text(locales.LegacyPairingCode(legacy[:3]+" "+legacy[3:])).Style(style.Font(codeFont), style.FontSize(tahoe.TextSize(16)), style.FontWeight(style.Bold), style.TextColor(style.Palette.Warning)).Style(style.Padding(0, 14, 12))
			}
		}
	}
}

// localNetworkButton opens the Local Network list of System Settings, where
// Loopwall gets the permission Bonjour needs.
func localNetworkButton() {
	ui.Row().Style(style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		glassButton("local-network-settings", iconExternal, locales.OpenLocalNetworkSettings(), true).OnClick(func() {
			_ = mygo.Shell.OpenExternal(localNetworkSettings)
		})
	})
}
