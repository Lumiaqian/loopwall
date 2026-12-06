package main

import (
	"errors"
	"fmt"
	"time"

	"github.com/Lumiaqian/loopwall/internal/share"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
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
func (a *application) nearbyView(c *ui.Context) {
	a.browse()
	pageFrame(c, locales.NearbyMacs(), locales.NearbyDetail(), nil, func(top float32) {
		scrollBody(c, top, 0, func() {
			s := a.share
			switch {
			case s == nil:
				emptyState(c, iconNearby, locales.SharingUnavailable(), locales.SharingUnavailableDetail())
			case len(s.peers) == 0 && browseProblem(s.status) != "":
				detail := locales.NearbySearchErrorDetail(browseProblem(s.status))
				var action func()
				if s.status.Denied {
					detail = locales.NetworkPermissionDetail()
					action = func() { localNetworkButton(c) }
				}
				emptyState(c, iconAlert, locales.NearbySearchFailed(), detail, action)
			case len(s.peers) == 0:
				detail := locales.NearbySearchDetail()
				if a.prefs.Share && s.status.Advertised {
					detail = locales.NearbySearchWhileSharing(detail, s.name)
				}
				emptyState(c, iconNearby, locales.NearbySearching(), detail, func() {
					t := c.Theme()
					ui.Row(c).Gap(6).AlignItems(ui.Center).TextColor(t.TextMuted).Children(func() {
						ui.Spinner(c).Label(locales.ScanningNetworkLabel())
						ui.Text(c, locales.ScanningNetwork()).FontSize(tahoe.TextSize(c, 12))
					})
				})
			default:
				for _, p := range s.peers {
					a.peerSection(c, p)
				}
			}
		})
	})
}

// codeFont is the font pairing codes are shown and typed in.
const codeFont = "SF Mono, Menlo, monospace"

// warnRow is a line of warning on its own.
func warnRow(c *ui.Context, text string) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 14).FillWidth().TextColor(t.Warning).Children(func() {
		drawIcon(c, iconAlert, t.FontSize, t.Warning)
		ui.Text(c, text).FontSize(tahoe.TextSize(c, 12)).Grow(1)
	})
}

func (a *application) peerSection(c *ui.Context, p share.Peer) {
	s := a.share
	pairing, paired := s.store.Paired(p.Device)
	ui.Column(c.Key("peer-" + p.Device)).Gap(10).FillWidth().Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
			sectionTitle(c, iconMonitor, p.Name)
			ui.Box(c).Grow(1)
			if paired {
				r := s.remotes[p.Device]
				glassButton(c, "refresh-peer", iconRepeat, locales.Refresh(), false).Disabled(r != nil && r.loading).OnClick(func() { a.listRemote(p) })
				glassButton(c, "unpair-peer", nil, locales.Unpair(), false).OnClick(func() { a.unpairDevice(p.Device) })
			}
		})
		if sameNameDevices(s.peers)[p.Device] {
			warnRow(c, locales.DuplicatePeerName())
		}
		if paired && !pairing.Verified {
			warnRow(c, locales.UnverifiedPairingNotice())
		}
		if !paired {
			glassButton(c, "show-legacy-peer", nil, locales.LegacyPairingOptions(), false).OnClick(func() {
				s.legacyPeer = ""
				if s.manualPeer == p.Device {
					s.manualPeer = ""
				} else {
					s.manualPeer = p.Device
				}
			})
			if s.manualPeer == p.Device {
				warnRow(c, locales.LegacyPairingWarning())
				glassButton(c, "allow-legacy-once", nil, locales.UseLegacyCodeOnce(), false).OnClick(func() { s.legacyPeer = p.Device })
				if s.legacyPeer == p.Device {
					warnRow(c, locales.UsingLegacyCode())
				}
			}
			group(c, func() {
				code := s.code(p.Device)
				if clean := sanitizePairingLive(*code); clean != *code {
					*code = clean
				}
				t := c.Theme()
				var fbKind pairingHintKind
				var fbText string
				ui.Column(c).Gap(10).Padding(12, 14).FillWidth().Children(func() {
					ui.Column(c).Gap(3).FillWidth().Children(func() {
						ui.Text(c, locales.PasteOrTypeCode())
						ui.Text(c, locales.PeerPairingInstructions(p.Name)).
							FontSize(tahoe.TextSize(c, 11)).TextColor(t.TextMuted)
					})
					ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
						in := ui.TextInput(c.Key("pairing-code"), code).Grow(1).MinWidth(0).Radius(999).Font(codeFont).Label(locales.PairingCode()).
							Placeholder(locales.EnterPeerCode()).
							OnPaste(func(text string) bool {
								if text == "" {
									return false
								}
								cleaned := cleanPairingInput(text)
								if cleaned == text {
									return false
								}
								if s.pasted == nil {
									s.pasted = map[string]string{}
								}
								s.pasted[p.Device] = cleaned
								return true
							}).
							OnSubmit(func() {
								if _, _, ok := pairingInputFeedback(*code); ok {
									a.pair(p)
								}
							})
						if v := s.pasted[p.Device]; v != "" {
							start, end := in.TextSelection()
							in.ReplaceText(start, end, v)
							delete(s.pasted, p.Device)
						}
						if clean := sanitizePairingLive(*code); clean != *code {
							*code = clean
						}
						glassButton(c, "paste-code", iconClipboard, locales.Paste(), false).Disabled(s.pairing[p.Device]).OnClick(func() {
							pasted := cleanPairingInput(c.ReadClipboard())
							if pasted == "" {
								a.status = locales.ClipboardEmpty()
								return
							}
							*code = pasted
						})
						var canSubmit bool
						fbKind, fbText, canSubmit = pairingInputFeedback(*code)
						label := locales.Pair()
						if s.pairing[p.Device] {
							label = locales.Pairing()
						}
						glassButton(c, "pair-"+p.Device, iconLink, label, true).
							Disabled(s.pairing[p.Device] || !canSubmit).OnClick(func() { a.pair(p) })
					})
				})
				switch fbKind {
				case pairingHintWarning:
					ui.Divider(c)
					warnRow(c, fbText)
				case pairingHintValid:
					ui.Divider(c)
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 14).FillWidth().TextColor(t.Success).Children(func() {
						drawIcon(c, iconCheck, t.FontSize, t.Success)
						ui.Text(c, fbText).FontSize(tahoe.TextSize(c, 12)).Grow(1)
					})
				case pairingHintProgress:
					ui.Divider(c)
					ui.Text(c, fbText).FontSize(tahoe.TextSize(c, 11)).TextColor(t.TextMuted).Padding(8, 14)
				}
			})
			return
		}
		r := s.remotes[p.Device]
		switch {
		case r == nil || (r.err == nil && r.items == nil):
			current.onBackdrop(c, ui.Text(c, locales.LoadingPeerLibrary()).FontSize(tahoe.TextSize(c, 12)), true)
		case r.err != nil:
			group(c, func() {
				groupRow(c, locales.PeerLibraryFailed(), friendly(r.err), func() {
					if errors.Is(r.err, share.ErrNotPaired) || errors.Is(r.err, share.ErrChangedCertificate) {
						glassButton(c, "pair-again", iconLink, locales.PairAgain(), true).OnClick(func() { a.unpairDevice(p.Device) })
					} else {
						glassButton(c, "retry-peer", iconRepeat, locales.Retry(), false).OnClick(func() { a.listRemote(p) })
					}
				})
			})
		case len(r.items) == 0:
			current.onBackdrop(c, ui.Text(c, locales.PeerLibraryEmpty()).FontSize(tahoe.TextSize(c, 12)), true)
		default:
			ui.Row(c).Wrap().Gap(18).FillWidth().AlignItems(ui.Start).Children(func() {
				for _, it := range r.items {
					a.remoteCard(c, p, it)
				}
			})
		}
	})
}

// remoteCard is a video a peer shares: its thumbnail and facts, and
// whether this Mac has it, is pulling it, or may.
func (a *application) remoteCard(c *ui.Context, p share.Peer, it share.Item) {
	t := c.Theme()
	s := a.share
	key := p.Device + "/" + it.ID
	pl := s.pulls[key]
	local, have := a.pulled(p, it.ID)
	ui.Column(c.Key(key)).Width(236).Gap(8).Children(func() {
		ui.Box(c).Size(236, 133).Radius(10).Clip().Background(t.Surface).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.12)).Children(func() {
			if bm, _ := s.thumbs.Get(key); bm != nil {
				ui.Image(c, bm).Fill().Fit(ui.Cover)
			} else {
				ui.Box(c).Fill().Center().TextColor(t.TextMuted).Children(func() { drawIcon(c, iconFilm, 28, c.Theme().TextMuted) })
			}
			mediaPill(c, clock(it.DurationSeconds)).Absolute().Bottom(8).Right(8)
			if pl != nil && pl.err == nil {
				var f float64
				if pl.total > 0 {
					f = float64(pl.done) / float64(pl.total)
				}
				mediaPill(c, fmt.Sprintf("%.0f%%", f*100)).Absolute().Bottom(8).Left(8)
				ui.Progress(c, f).Absolute().Left(0).Right(0).Bottom(0).Label(locales.DownloadProgress())
			}
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				current.onBackdrop(c, ui.Text(c, it.Name).FontSize(tahoe.TextSize(c, 13)).FontWeight(600).SingleLine(), false)
				meta := locales.VideoFactsWithSize(resolution(it.Width, it.Height), trimFloat(it.FrameRate), sizeText(it.Size))
				current.onBackdrop(c, ui.Text(c, meta).FontSize(tahoe.TextSize(c, 11)).SingleLine(), true)
			})
			switch {
			case have:
				ui.Row(c).Gap(4).AlignItems(ui.Center).TextColor(t.Accent).Tooltip(locales.ImportedAs(local.Name)).Children(func() {
					drawIcon(c, iconCheck, 13, t.Accent)
					ui.Text(c, locales.ImportedLabel()).FontSize(tahoe.TextSize(c, 12)).FontWeight(600)
				})
			case pl != nil && pl.err == nil:
				iconButton(c, "cancel-download", iconX, locales.CancelDownload()).OnClick(pl.cancel)
			default:
				label := locales.Import()
				if pl != nil {
					label = locales.Retry()
				}
				glassButton(c, "pull-video", iconImport, label, false).OnClick(func() { a.pullVideo(p, it) })
			}
		})
		if pl != nil && pl.err != nil {
			ui.Text(c, friendly(pl.err)).FontSize(tahoe.TextSize(c, 11)).TextColor(t.Warning).MaxLines(2)
		}
	})
}

// shareSettings turns sharing this library on and off, shows the code to
// pair with it, and the devices paired.
func (a *application) shareSettings(c *ui.Context) {
	s := a.share
	if s == nil {
		return
	}
	t := c.Theme()
	ui.Column(c).Gap(10).FillWidth().Children(func() {
		sectionTitle(c, iconNearby, locales.LocalNetworkSharing())
		group(c, func() {
			switchRow(c, locales.ShareLibraryDetail(), func() {
				if glassSwitch(c, "share-library", &a.prefs.Share, locales.ShareLibrary()) {
					a.setSharing(a.prefs.Share)
				}
			})
			if a.shareSaveError != nil {
				groupRow(c, locales.ShareSettingsNotSaved(), locales.ShareSaveFailed(problemText(a.shareSaveError)), func() { glassButton(c, "save-sharing", nil, locales.RetrySave(), false).OnClick(a.saveShareSettings) })
			}
			if s.err != nil {
				ui.Divider(c)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(10, 14).FillWidth().TextColor(t.Warning).Children(func() {
					drawIcon(c, iconAlert, t.FontSize, t.Warning)
					ui.Text(c, locales.CannotShare(problemText(s.err))).FontSize(tahoe.TextSize(c, 12)).Grow(1)
				})
			}
			if a.prefs.Share && s.err == nil {
				ui.Divider(c)
				note, problem := publishNote(s.status, s.name)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(10, 14).FillWidth().Children(func() {
					dot := ui.Box(c).Size(7, 7).Radius(4).Shrink(0).Background(t.Success)
					text := ui.Text(c, note).FontSize(tahoe.TextSize(c, 12)).Grow(1)
					switch {
					case problem:
						dot.Background(t.Warning)
						text.TextColor(t.Warning)
					case !s.status.Advertised:
						dot.Background(t.TextMuted)
						text.TextColor(t.TextMuted)
					}
					if s.status.Denied {
						localNetworkButton(c)
					}
				})
				ui.Divider(c)
				code := s.server.PairingCode()
				copied := code != "" && s.copiedCode == code && c.Now().Before(s.copiedUntil)
				if copied {
					c.After(s.copiedUntil.Sub(c.Now()))
				}
				groupRow(c, locales.PairingCode(), locales.PairingCodeDetail(), func() {
					if digits := s.server.Code(); len(digits) == 6 {
						ui.Text(c, digits[:3]+" "+digits[3:]).Font(codeFont).FontSize(tahoe.TextSize(c, 20)).Bold()
					}
					if code != "" && s.showManualCode {
						copyLabel, copyIcon := locales.Copy(), iconCopy
						if copied {
							copyLabel, copyIcon = locales.Copied(), iconCheck
						}
						glassButton(c, "copy-pairing-code", copyIcon, copyLabel, false).OnClick(func() {
							a.copyPairingCode(c, code)
						})
					}
					glassButton(c, "new-pairing-code", nil, locales.NewPairingCode(), false).OnClick(func() {
						s.copiedCode = ""
						s.server.NewCode()
					})
				})
				if code == "" {
					ui.Text(c, locales.PairingCodeExpired()).FontWeight(600).TextColor(t.Warning).Padding(0, 14, 12)
				} else {
					label := locales.ShowFullPairingCode()
					if s.showManualCode {
						label = locales.HideFullPairingCode()
					}
					glassButton(c, "manual-pairing-code", nil, label, false).OnClick(func() {
						s.showManualCode = !s.showManualCode
					})
				}
				if code != "" && s.showManualCode {
					first, second := codeLines(code)
					ui.Column(c).Gap(4).Padding(0, 14, 12).Children(func() {
						ui.Text(c, first).Font(codeFont).FontSize(tahoe.TextSize(c, 20)).Bold().TextColor(t.Accent).Selectable()
						ui.Text(c, second).Font(codeFont).FontSize(tahoe.TextSize(c, 20)).Bold().TextColor(t.Accent).Selectable()
					})
				}
				ui.Divider(c)
				expanded := s.showLegacyPairing || a.prefs.ShareLegacy
				chevron := iconRight
				if expanded {
					chevron = iconDown
				}
				legacyState := ""
				if a.prefs.ShareLegacy {
					legacyState = locales.LegacyEnabled()
				}
				toggle := ui.ButtonBase(c.Key("legacy-disclosure")).FillWidth().Padding(10, 14).Label(locales.LegacyCompatibilityOptions())
				switch {
				case toggle.Pressed():
					toggle.Background(t.SurfacePressed)
				case toggle.Hovered():
					toggle.Background(t.SurfaceHover)
				}
				if !a.prefs.ShareLegacy && toggle.Clicked() {
					s.showLegacyPairing = !s.showLegacyPairing
				}
				toggle.Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
						drawIcon(c, chevron, 14, t.TextMuted)
						ui.Text(c, locales.LegacyCompatibilityOptions()).FontSize(tahoe.TextSize(c, 12)).TextColor(t.TextMuted).Grow(1)
						if legacyState != "" {
							ui.Text(c, legacyState).FontSize(tahoe.TextSize(c, 11)).FontWeight(600).TextColor(t.Warning)
						}
					})
				})
				if expanded {
					ui.Divider(c)
					switchRow(c, locales.AllowLegacyDetail(), func() {
						if glassSwitch(c, "share-legacy", &a.prefs.ShareLegacy, locales.AllowLegacyPairing()) {
							a.setLegacyPairing(a.prefs.ShareLegacy)
						}
					})
					if a.prefs.ShareLegacy {
						ui.Divider(c)
						warnRow(c, locales.LegacyImpersonationWarning())
						if legacy := s.server.Code(); legacy != "" {
							ui.Text(c, locales.LegacyPairingCode(legacy[:3]+" "+legacy[3:])).Font(codeFont).FontSize(tahoe.TextSize(c, 16)).Bold().TextColor(t.Warning).Padding(0, 14, 12)
						}
					}
				}
			}
			granted := s.store.Granted()
			for _, d := range s.grantedDevices() {
				g := granted[d]
				ui.Divider(c)
				detail := locales.PairingMutualAccess()
				if _, both := s.store.Paired(d); !both {
					detail = locales.PairingOneWayAccess()
				}
				date := time.Unix(g.PairedAt, 0)
				pairedDetail := locales.PairedDeviceDetail(detail, date)
				if g.ClientFingerprint == "" {
					pairedDetail = locales.PairedLegacyDeviceDetail(detail, date)
				}
				groupRow(c.Key("granted-"+d), g.Name, pairedDetail, func() {
					glassButton(c, "unpair-peer", nil, locales.Unpair(), false).OnClick(func() { a.unpairDevice(d) })
				})
			}
		})
	})
}

// localNetworkButton opens the Local Network list of System Settings, where
// Loopwall gets the permission Bonjour needs.
func localNetworkButton(c *ui.Context) {
	ui.Row(c).Center().Children(func() {
		glassButton(c, "local-network-settings", iconExternal, locales.OpenLocalNetworkSettings(), true).OnClick(func() {
			_ = mygo.Shell.OpenExternal(localNetworkSettings)
		})
	})
}
