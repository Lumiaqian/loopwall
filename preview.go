package main

import (
	"fmt"
	"time"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/Lumiaqian/mygo-ui-sdk/tahoe"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

// Offer a retry if the decoder has not delivered a first frame in time.
const previewFirstFrame = 15 * time.Second

// previewPlayer is the playback surface previewSession drives; *ui.VideoPlayer
// implements it, and tests supply a fake.
type previewPlayer interface {
	Ready() bool
	Buffering() bool
	IsPlaying() bool
	Play()
	Pause()
	Seek(d time.Duration)
	Position() time.Duration
	Duration() time.Duration
	Err() error
	Close()
}

// openPreviewVideo opens path for preview playback; tests replace it.
var openPreviewVideo = func(path string) (previewPlayer, *ui.VideoPlayer, error) {
	p, err := video.Open(path)
	if err != nil {
		return nil, nil, err
	}
	p.SetLoop(true).SetMuted(true)
	return p, p, nil
}

type previewSession struct {
	app       *application
	media     catalog.MediaEntry
	player    *ui.VideoPlayer
	ctrl      previewPlayer
	thumb     *ui.Bitmap
	openErr   error
	scrubbing bool
	sliderRef ui.Element
	source    *ui.Signal[int]
	closeWin  func()
	setTitle  func(string)
}

func (s *previewSession) open(m catalog.MediaEntry) {
	if s.source != nil {
		defer s.source.Notify()
	}
	if s.ctrl != nil {
		s.ctrl.Close()
		s.ctrl = nil
	}
	s.player = nil
	if s.app != nil {
		s.app.preview = nil
	}
	s.media = m
	s.openErr = nil
	s.scrubbing = false
	if s.app != nil {
		s.thumb = s.app.thumb(m.ID)
	}
	s.refreshTitle()
	ctrl, player, err := openPreviewVideo(catalog.VideoPath(s.appRoot(), m))
	if err != nil {
		s.openErr = err
		return
	}
	s.ctrl = ctrl
	s.player = player
	if s.app != nil {
		s.app.preview = player
	}
}

func (s *previewSession) refreshTitle() {
	if s.setTitle != nil {
		s.setTitle(locales.PreviewTitle(s.media.Name))
	}
}

func (s *previewSession) appRoot() string {
	if s.app == nil {
		return ""
	}
	return s.app.root
}

func (s *previewSession) mediaList() []catalog.MediaEntry {
	if s.app == nil {
		return nil
	}
	return s.app.config.Media
}

func (s *previewSession) step(delta int) {
	next, _, _, ok := previewNeighbor(s.mediaList(), s.media.ID, delta)
	if !ok {
		return
	}
	s.open(next)
}

func (s *previewSession) togglePlay() {
	if s.ctrl == nil || !s.ctrl.Ready() || s.openErr != nil || s.ctrl.Err() != nil {
		return
	}

	if s.ctrl.IsPlaying() {
		s.ctrl.Pause()
	} else {
		s.ctrl.Play()
	}
}

func (s *previewSession) close() {
	if s.closeWin != nil {
		s.closeWin()
	}
}

var previewStarter = (*application).startPreview

// previewMedia opens a window playing m, looped and muted. It shows the
// thumbnail at once, and the video from its first picture on.
func (a *application) previewMedia(m catalog.MediaEntry) {
	previewStarter(a, m)
}

func (a *application) startPreview(m catalog.MediaEntry) {
	if a.previewWindow != nil {
		a.previewWindow.Close()
	}
	sess := &previewSession{app: a}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:   locales.PreviewTitle(m.Name),
		Width:   960,
		Height:  580,
		Content: ui.View(sess.view),
	})
	sess.closeWin = w.Close
	sess.setTitle = w.SetTitle
	a.previewWindow = w
	sess.open(m)
	stopLocaleListener := mygo.App.OnLocaleChanged(func(string) {
		if !w.IsDestroyed() {
			sess.refreshTitle()
		}
	})
	w.OnClosed(func() {
		stopLocaleListener()
		if sess.ctrl != nil {
			sess.ctrl.Close()
			sess.ctrl = nil
		}
		sess.player = nil
		if a.previewWindow == w {
			a.previewWindow = nil
			a.preview = nil
		}
	})
}

func (s *previewSession) view() {
	ui.Shortcut(0, ui.KeyEscape, s.close)
	ui.Shortcut(0, ui.KeySpace, s.togglePlay)
	ui.Shortcut(0, ui.KeyLeft, func() {
		if !s.sliderRef.Focused() {
			s.step(-1)
		}
	})
	ui.Shortcut(0, ui.KeyRight, func() {
		if !s.sliderRef.Focused() {
			s.step(1)
		}
	})
	if s.app != nil {
		list := ui.NewSignal(0)
		s.app.previewList = list
		ui.OnCleanup(func() {
			if s.app.previewList == list {
				s.app.previewList = nil
			}
		})
	}
	s.source = ui.NewSignal(0)
	ui.OnCleanup(func() { s.source = nil })
	root := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.RGB(0, 0, 0)))
	hover := ui.NewSignal(false)
	root.OnHover(hover.Set)
	root.Children(func() {
		ui.Dynamic(func() {
			s.source.Get()
			s.previewContent(root, hover)
		})
	})
}

// Mount the video once per source. MyGo publishes decoder state and position
// independently; a progress update must not recreate the slider or seek back.
func (s *previewSession) previewContent(root ui.Element, hover *ui.Signal[bool]) {
	c := ui.Current()
	ctrl := s.ctrl
	full := style.Of(style.Width(style.Fill), style.Height(style.Fill), style.Position(style.Absolute), style.Top(0), style.Left(0))
	if s.player != nil {
		ui.Video(s.player).Fit(ui.Contain).Style(full)
	}
	position := ui.NewSignal(0.0)
	if ctrl != nil {
		ui.Watch(ctrl.Position, func(pos, _ time.Duration) {
			if !s.scrubbing {
				position.Set(pos.Seconds())
			}
		})
	}
	ready := func() bool { return ctrl != nil && ctrl.Ready() }
	playing := func() bool { return ctrl != nil && ctrl.IsPlaying() }
	timedOut := ui.NewSignal(false)
	ui.Dynamic(func() {
		if ctrl != nil && !ready() && ctrl.Err() == nil {
			ui.OnCleanup(c.After(previewFirstFrame, func() { timedOut.Set(true) }))
		}
	})
	hud := ui.AnimateTo(func() float32 {
		if hover.Get() || root.FocusWithin() || !ready() || !playing() || ctrl.Err() != nil {
			return 1
		}
		return 0
	}, ui.Smooth)
	ui.Dynamic(func() {
		previewErr := s.openErr
		if ctrl != nil {
			previewErr = ctrl.Err()
		}
		if (!ready() || s.player == nil) && s.thumb != nil {
			ui.Image(s.thumb).Fit(ui.Contain).Style(full)
		}
		switch {
		case previewErr != nil:
			s.statusCard(locales.PreviewFailed(), problemText(previewErr))
		case !ready() && timedOut.Get():
			s.statusCard(locales.PreviewTimedOut(), locales.PreviewCodecs())
		case !ready() || ctrl.Buffering():
			overlay(ui.Box()).PassThrough(true).Style(style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				mediaSurface(ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(10, 16), style.Radius(999))).
					Children(func() {
						ui.Spinner().Style(style.TextColor(style.RGB(255, 255, 255))).Label(locales.LoadingVideoLabel())
						ui.Text(locales.LoadingVideo()).Style(style.FontSize(tahoe.TextSize(12)), style.FontWeight(600), style.TextColor(style.RGB(255, 255, 255)))
					})
			})
		}

	})
	ui.Dynamic(func() {
		s.controlBar(hud, position, ready(), playing())
	})
}

func (s *previewSession) statusCard(title, detail string) {
	white := style.RGB(255, 255, 255)
	overlay(ui.Box()).Style(style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		mediaSurface(ui.Column().Style(style.Gap(10), style.Padding(20, 24), style.Radius(16), style.MaxWidth(360), style.Align(style.Center))).
			Children(func() {
				drawIcon(iconAlert, 26, white)
				ui.Text(title).Style(style.FontSize(tahoe.TextSize(15)), style.FontWeight(style.Bold), style.TextColor(white))
				if detail != "" {
					ui.Text(detail).Style(style.FontSize(tahoe.TextSize(12)), style.TextColor(style.RGBA(255, 255, 255, 0.8)), style.MaxLines(3))
				}

				b := ui.ButtonBase().Key("preview-retry").Style(style.Padding(7, 18), style.Radius(999), style.Background(style.RGBA(255, 255, 255, 0.18)), style.TextColor(white)).Label(locales.Retry())
				b.Style(style.Hover(style.Background(style.RGBA(255, 255, 255, .28))), style.Pressed(style.Background(style.RGBA(255, 255, 255, .36))))
				b.OnClick(func() { s.open(s.media) })
				b.Children(func() {
					ui.Text(locales.Retry()).Style(style.FontSize(tahoe.TextSize(12)), style.FontWeight(600), style.SingleLine(true))
				})
			})
	})
}

func previewMetadata(m catalog.MediaEntry, idx, total int) string {
	facts := ""
	if m.Width > 0 && m.Height > 0 {
		facts = resolution(m.Width, m.Height)
		if m.FrameRate > 0 {
			facts = locales.VideoFacts(facts, trimFloat(m.FrameRate))
		}
	}
	if total < 2 || idx < 0 {
		return facts
	}
	if facts == "" {
		return fmt.Sprintf("%d / %d", idx+1, total)
	}
	return locales.PreviewPosition(facts, idx+1, total)
}

func (s *previewSession) controlBar(hud *ui.Animated, position *ui.Signal[float64], ready, playing bool) {
	white := style.RGB(255, 255, 255)
	muted := style.RGBA(255, 255, 255, 0.75)

	totalSec := s.media.DurationSeconds
	if s.ctrl != nil && s.ctrl.Duration() > 0 {
		totalSec = s.ctrl.Duration().Seconds()
	}
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Padding(0, 16, 16, 16), style.Opacity(hud.Get)).Children(func() {
		bar := mediaSurface(ui.Column().Style(style.Gap(8), style.Padding(12, 16), style.Radius(16), style.Width(style.Fill)))
		bar.Children(func() {
			sliderMax := totalSec
			if sliderMax <= 0 {
				sliderMax = 1
			}
			const pad = 7
			slider := ui.SliderBase(position, 0, sliderMax).Key("preview-progress").Style(style.Width(style.Fill), style.Height(20), style.Padding(0, pad)).
				Ref(&s.sliderRef).Label(locales.PlaybackProgress()).Disabled(s.ctrl == nil || !ready || totalSec <= 0)
			slider.OnPress(func(down bool) { s.scrubbing = down })
			hover := ui.NewSignal(false)
			slider.OnHover(hover.Set)
			slider.OnChange(func() {
				sec := position.Peek()
				if s.ctrl != nil {
					s.ctrl.Seek(time.Duration(sec * float64(time.Second)))
				}
			})
			ui.Effect(func() { position.Get(); hover.Get(); slider.Repaint() })
			slider.Draw(func(p *ui.Painter, r ui.Rect) {
				frac := float32(min(1, max(0, position.Peek()/sliderMax)))
				cy := r.Y + r.H/2
				trackW := max(0, r.W-2*pad)
				track := ui.Rect{X: r.X + pad, Y: cy - 2, W: trackW, H: 4}
				p.Fill(track, style.RGBA(255, 255, 255, 0.25), 2)
				if frac > 0 {
					p.Fill(ui.Rect{X: track.X, Y: track.Y, W: trackW * frac, H: 4}, white, 2)
				}
				knobR := float32(6)
				if s.scrubbing || hover.Peek() {
					knobR = 7
				}
				kx := track.X + trackW*frac
				p.Fill(ui.Rect{X: kx - knobR, Y: cy - knobR, W: knobR * 2, H: knobR * 2}, white, knobR)
			})

			ui.Dynamic(func() {
				if s.app != nil {
					s.app.previewList.Get()
				}
				_, idx, total, canSwitch := previewNeighbor(s.mediaList(), s.media.ID, 0)
				meta := previewMetadata(s.media, idx, total)
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
					mediaButton("previous", iconPrev, locales.PreviousVideo(), !canSwitch, func() { s.step(-1) })
					playIcon, playLabel := iconPlay, locales.Play()
					if playing {
						playIcon, playLabel = iconPause, locales.Pause()
					}
					mediaButton("play-pause", playIcon, playLabel, s.ctrl == nil || !ready, s.togglePlay)
					mediaButton("next", iconNext, locales.NextVideo(), !canSwitch, func() { s.step(1) })
					ui.Text(func() string { return locales.DisplayTime(clock(position.Get()), clock(totalSec)) }).
						Style(style.FontSize(12), style.FontWeight(600), style.TextColor(white), style.Margin(0, 0, 0, 4))
					ui.Box().Style(style.Grow(1))
					ui.Text(meta).Style(style.FontSize(tahoe.TextSize(11)), style.TextColor(muted), style.SingleLine(true))
				})
			})
		})
	})
}

func mediaButton(key string, svg *ui.SVG, label string, disabled bool, onClick func()) {
	b := ui.ButtonBase().Key("preview-"+key).Style(style.Width(30), style.Height(30), style.Radius(15), style.Align(style.Center), style.Justify(style.Center), style.TextColor(style.RGB(255, 255, 255))).Label(label).Tooltip(label).Disabled(disabled)
	b.Style(style.Hover(style.Background(style.RGBA(255, 255, 255, 0.16))), style.Pressed(style.Background(style.RGBA(255, 255, 255, 0.24))))
	b.OnClick(onClick)
	b.Children(func() { drawIcon(svg, 15, style.RGB(255, 255, 255)) })
}

// previewNeighbor returns the media item delta steps away from currentID
// (wrapping at the ends of list), its index, the list length, and whether
// stepping moves to another item.
func previewNeighbor(list []catalog.MediaEntry, currentID string, delta int) (catalog.MediaEntry, int, int, bool) {
	n := len(list)
	if n == 0 {
		return catalog.MediaEntry{}, -1, 0, false
	}
	idx := -1
	for i, m := range list {
		if m.ID == currentID {
			idx = i
			break
		}
	}
	if delta == 0 {
		if idx < 0 {
			return list[0], 0, n, n > 1
		}
		return list[idx], idx, n, n > 1
	}
	if n == 1 {
		return list[0], 0, 1, false
	}
	if idx < 0 {
		idx = 0
	}
	next := ((idx+delta)%n + n) % n
	return list[next], next, n, true
}
