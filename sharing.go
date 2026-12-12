package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/Lumiaqian/loopwall/internal/platform"
	"github.com/Lumiaqian/loopwall/internal/share"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// sharing is the app's side of sharing libraries on the local network
// (internal/share): this Mac's server, while prefs.Share is on, and the
// Macs it finds and pulls copies of videos from. Its fields change on the
// main thread only.
type sharing struct {
	// Mounted peer sections and video cards, keyed by device and device/id.
	updates map[string]*ui.Signal[int]
	store   *share.Store
	server  *share.Server
	client  *share.Client
	name    string // this Mac's name on the network
	err     error  // why sharing could not start, if it could not

	// browsing is read by the ticker, off the main thread.
	browsing atomic.Bool
	peers    []share.Peer             // the Macs found, this one left out
	seen     map[string]time.Time     // when each was last found, by device
	remotes  map[string]*remote       // what each peer shares, by its device
	pulls    map[string]*pull         // downloads, by "device/id"
	codes    map[string]*string       // pairing codes being typed, by device
	pairing  map[string]bool          // pairings under way, by device
	thumbs   *lru[string, *ui.Bitmap] // peers' thumbnails, by "device/id"
	// copiedCode and copiedUntil keep transient in-place copy feedback.
	copiedCode     string
	copiedUntil    time.Time
	showManualCode bool
	manualPeer     string
	legacyPeer     string

	// showLegacyPairing expands the legacy 6-digit pairing controls when toggled.
	showLegacyPairing bool
	// status is how publishing and browsing fare, as the ticker last read it.
	status platform.SharingStatus
}

// localNetworkSettings opens Privacy & Security's Local Network list,
// where Loopwall is allowed to publish and browse.
const localNetworkSettings = "x-apple.systempreferences:com.apple.preference.security?Privacy_LocalNetwork"

// publishNote says in a line how publishing this Mac fares, and whether
// that is a problem: Bonjour fails silently but for what it reports.
func publishNote(st platform.SharingStatus, name string) (string, bool) {
	switch {
	case st.AdvertiseError != "":
		return locales.ShareAnnounceFailed(bonjourProblem(st.AdvertiseError)), true
	case st.Advertised:
		return locales.ShareAnnounced(name), false
	default:
		return locales.PublishingShare(), false
	}
}

// browseProblem is why looking for Macs fails, empty while it does not.
func browseProblem(st platform.SharingStatus) string {
	if st.Browsing == "waiting" || st.Browsing == "failed" {
		if st.BrowseError == "" {
			return locales.WaitingForNetwork()
		}
		return bonjourProblem(st.BrowseError)
	}
	return ""
}

// remote is what a peer shares, as last listed.
type remote struct {
	items   []share.Item
	err     error
	loading bool
}

// pull is a video being downloaded from a peer.
type pull struct {
	done, total int64
	err         error
	cancel      context.CancelFunc
}

// setupSharing opens sharing's state beside the settings and starts
// sharing if it was on. Without it, the app works as before.
func (a *application) setupSharing() {
	path, err := prefsPath()
	var st *share.Store
	if err == nil {
		st, err = share.OpenStore(filepath.Dir(path))
	}
	if err != nil {
		a.status = locales.ShareSetupFailed(problemText(err))
		return
	}
	name, _ := a.host.ComputerName()
	if strings.TrimSpace(name) == "" {
		name = "Mac"
	}
	a.share = &sharing{store: st, server: share.NewServer(a.root, st), client: share.NewClient(st, name), name: name,
		remotes: map[string]*remote{}, pulls: map[string]*pull{}, codes: map[string]*string{}, seen: map[string]time.Time{}, pairing: map[string]bool{},
		thumbs: newLRU[string, *ui.Bitmap](thumbCacheSize)}
	a.share.server.SetLegacy(a.prefs.ShareLegacy)
	if a.prefs.Share {
		a.startSharing()
	}
}

// startSharing serves the library and advertises it.
func (a *application) startSharing() {
	s := a.share
	if s == nil || s.server.Port() != 0 {
		return
	}
	s.err = nil
	port, err := s.server.Start(":0")
	if err == nil {
		if err = a.host.Advertise(s.name, int64(port), s.store.Device()); err != nil {
			_ = s.server.Stop()
		}
	}
	if err != nil {
		s.err = err
	}
}

func (a *application) stopSharing() {
	s := a.share
	if s == nil {
		return
	}
	_ = a.host.StopAdvertising()
	_ = s.server.Stop()
	s.err = nil
}

// setSharing turns sharing this library on or off, and remembers it.
func (a *application) setSharing(on bool) {
	a.prefs.Share = on
	if on {
		a.share.copiedCode = ""
		a.share.server.NewCode()
		a.startSharing()
	} else {
		a.stopSharing()
	}
	a.saveShareSettings()
}

// setLegacyPairing allows or refuses pairing by six digits, and remembers it.
func (a *application) setLegacyPairing(on bool) {
	a.prefs.ShareLegacy = on
	a.share.server.SetLegacy(on)
	a.saveShareSettings()
}

func (a *application) saveShareSettings() {
	a.shareSaveError = writePrefs(a.prefs)
	a.invalidate()
}

// copyPairingCode puts the code this Mac shows on the clipboard and arms
// transient in-place confirmation for 2 seconds.
func (a *application) copyPairingCode() {
	code := a.share.server.PairingCode()
	c := ui.Current()
	if code == "" {
		return
	}
	c.WriteClipboard(code)
	a.share.copiedCode = code
	a.share.copiedUntil = c.Now().Add(2 * time.Second)
}

// findPeers is the ticker's: while browsing, the Macs found, without this
// one. Off the main thread: it reads only what is safe there.
func (a *application) findPeers() ([]share.Peer, bool) {
	if a.share == nil || !a.share.browsing.Load() {
		return nil, false
	}
	self := a.share.store.Device()
	found, err := a.host.Peers()
	if err != nil {
		return nil, false
	}
	var peers []share.Peer
	for _, p := range found {
		if p.Device != "" && p.Device != self {
			peers = append(peers, share.Peer{Name: p.Name, Device: p.Device, Addr: share.Addr(p.Host, p.Port)})
		}
	}
	return peers, true
}

// peerGrace is how long a Mac that Bonjour stopped reporting stays in the
// list: a resolve that fails once, or a lost packet, would make it flicker
// away and back.
const peerGrace = 30 * time.Second

// mergePeers is the list to show: the Macs found now, and those found
// within peerGrace before, as last seen, by name. seen keeps when each was
// last found, by device.
func mergePeers(shown, found []share.Peer, seen map[string]time.Time, now time.Time) []share.Peer {
	byDevice := map[string]share.Peer{}
	for _, p := range shown {
		if now.Sub(seen[p.Device]) < peerGrace {
			byDevice[p.Device] = p
		}
	}
	for _, p := range found {
		seen[p.Device] = now
		byDevice[p.Device] = p
	}
	for d, at := range seen {
		if now.Sub(at) >= peerGrace {
			delete(seen, d)
		}
	}
	peers := make([]share.Peer, 0, len(byDevice))
	for _, p := range byDevice {
		peers = append(peers, p)
	}
	slices.SortFunc(peers, func(x, y share.Peer) int { return strings.Compare(x.Name, y.Name) })
	return peers
}

// sameNameDevices is the devices, of the Macs listed, whose name another of
// them has: a second Mac that advertises a name may be an impostor, so the
// user is told to check the code, not the name. Names are compared as
// typed, but for case and the space around them.
func sameNameDevices(peers []share.Peer) map[string]bool {
	key := func(p share.Peer) string { return strings.ToLower(strings.TrimSpace(p.Name)) }
	count := map[string]int{}
	for _, p := range peers {
		count[key(p)]++
	}
	same := map[string]bool{}
	for _, p := range peers {
		if count[key(p)] > 1 {
			same[p.Device] = true
		}
	}
	return same
}

// codeLines is a pairing code, as the sharing Mac shows it, in two lines of
// four groups each.
func codeLines(code string) (string, string) {
	groups := strings.Split(code, "-")
	if len(groups) != 8 {
		return code, ""
	}
	return strings.Join(groups[:4], "-"), strings.Join(groups[4:], "-")
}

// setPeers takes the Macs found, listing what the paired ones share the
// first time they show up.
func (a *application) setPeers(found []share.Peer) {
	s := a.share
	next := mergePeers(s.peers, found, s.seen, time.Now())
	if !slices.Equal(next, s.peers) {
		s.peers = next
		a.invalidate()
	}
	for _, p := range s.peers {
		if _, paired := s.store.Paired(p.Device); paired && s.remotes[p.Device] == nil {
			a.listRemote(p)
		}
	}
}

// browse starts looking for Macs, which asks for the local network the
// first time.
func (a *application) browse() {
	s := a.share
	if s == nil || s.browsing.Load() {
		return
	}
	s.browsing.Store(true)
	go func() {
		peers, ok := a.findPeers()
		mygo.RunOnMain(func() {
			if ok {
				a.setPeers(peers)
			}
			a.invalidate()
		})
	}()
}

// listRemote lists what peer shares, then fetches the thumbnails missing.
func (a *application) listRemote(p share.Peer) {
	s := a.share
	r := s.remotes[p.Device]
	if r == nil {
		r = &remote{}
		s.remotes[p.Device] = r
	}
	if r.loading {
		return
	}
	r.loading = true
	s.refresh(p.Device)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		items, err := s.client.Library(ctx, p)
		mygo.RunOnMain(func() {
			r.items, r.err, r.loading = items, err, false
			s.refresh(p.Device)
			a.fetchThumbnails(p, items)
		})
	}()
}

// thumbnailTimeout bounds each thumbnail's fetch, apart from the list's.
const thumbnailTimeout = 15 * time.Second

// missingThumbnails is the items of p whose thumbnails are not cached.
func (s *sharing) missingThumbnails(p share.Peer, items []share.Item) []share.Item {
	var missing []share.Item
	for _, it := range items {
		if !s.thumbs.Has(p.Device + "/" + it.ID) {
			missing = append(missing, it)
		}
	}
	return missing
}

// fetchThumbnails fetches the thumbnails of items that are not cached, one
// after another in the background, each within its own timeout. On the
// main thread.
func (a *application) fetchThumbnails(p share.Peer, items []share.Item) {
	s := a.share
	missing := s.missingThumbnails(p, items)
	if len(missing) == 0 {
		return
	}
	go func() {
		for _, it := range missing {
			ctx, cancel := context.WithTimeout(context.Background(), thumbnailTimeout)
			b, err := s.client.Thumbnail(ctx, p, it.ID)
			cancel()
			if err != nil {
				continue
			}
			bm, err := ui.DecodeBitmap(b)
			if err != nil {
				continue
			}
			key := p.Device + "/" + it.ID
			mygo.RunOnMain(func() {
				s.thumbs.Put(key, bm)
				s.refresh(key)
			})
		}
	}()
}

// pair pairs with p by the code typed for it.
func (a *application) pair(p share.Peer) {
	s := a.share
	code := cleanPairingInput(*s.code(p.Device))
	*s.code(p.Device) = code
	if code == "" || s.pairing[p.Device] {
		return
	}
	s.pairing[p.Device] = true
	a.invalidate()
	legacy := s.legacyPeer == p.Device && s.manualPeer == p.Device && share.IsLegacyCode(code)
	s.legacyPeer = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		pair := s.client.Pair
		if legacy {
			pair = s.client.PairLegacy
		}
		err := pair(ctx, p, code)
		mygo.RunOnMain(func() {
			s.pairing[p.Device] = false
			if err != nil {
				a.status = locales.PairingFailed(friendly(err))
			} else {
				*s.code(p.Device) = ""
				a.status = locales.PairedWith(p.Name)
				delete(s.remotes, p.Device)
				a.listRemote(p)
			}
			a.invalidate()
		})
	}()
}

// cleanPairingInput trims surrounding whitespace and joins multiline pairing
// codes (such as copying the two displayed rows) cleanly.
func cleanPairingInput(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if !strings.Contains(s, "\n") {
		return strings.TrimSpace(s)
	}
	var lines []string
	hasDash := false
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.Contains(line, "-") {
			hasDash = true
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	if len(lines) == 1 {
		return lines[0]
	}
	sep := ""
	if hasDash {
		sep = "-"
	}
	out := strings.Join(lines, sep)
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}
	return strings.Trim(out, "-")
}

// sanitizePairingLive cleans leading whitespace and line breaks while keeping
// mid-string spaces as the user types.
func sanitizePairingLive(s string) string {
	if strings.ContainsAny(s, "\r\n") {
		return cleanPairingInput(s)
	}
	return strings.TrimLeft(s, " \t")
}

type pairingHintKind uint8

const (
	pairingHintNone pairingHintKind = iota
	pairingHintProgress
	pairingHintValid
	pairingHintWarning
)

// pairingInputFeedback validates raw pairing input live so typos and format
// errors are shown before pressing Pair.
func pairingInputFeedback(raw string) (kind pairingHintKind, text string, canSubmit bool) {
	cleaned := cleanPairingInput(raw)
	if cleaned == "" {
		return pairingHintNone, "", false
	}
	if share.IsLegacyCode(cleaned) {
		return pairingHintValid, locales.SixDigitCodeValid(), true
	}
	compact := strings.NewReplacer(" ", "", "-", "", "\t", "").Replace(cleaned)
	if compact == "" {
		return pairingHintNone, "", false
	}
	allDigits := true
	for i := 0; i < len(compact); i++ {
		ch := compact[i]
		isDigit := ch >= '0' && ch <= '9'
		isLetter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		if !isDigit && !isLetter {
			return pairingHintWarning, locales.PairCodeCharacters(), false
		}
		if !isDigit {
			allDigits = false
		}
	}
	n := len(compact)
	switch {
	case n == 32:
		_, err := share.ParsePairCode(cleaned)
		switch {
		case err == nil:
			return pairingHintValid, locales.PairCodeValid(), true
		case errors.Is(err, share.ErrCodeTypo):
			return pairingHintWarning, locales.PairCodeTypo(), false
		default:
			return pairingHintWarning, locales.PairCodeFormat(), false
		}
	case n > 32:
		return pairingHintWarning, locales.PairCodeTooLong(n), false
	case allDigits && n < 6:
		return pairingHintProgress, locales.ShortCodeProgress(n), false
	default:
		return pairingHintProgress, locales.FullCodeProgress(n), false
	}
}

// code is the pairing code being typed for device, which a text input
// edits in place.
func (s *sharing) code(device string) *string {
	if s.codes[device] == nil {
		s.codes[device] = new(string)
	}
	return s.codes[device]
}

// unpairDevice forgets device both ways, telling it when it is found.
func (a *application) unpairDevice(device string) {
	s := a.share
	addr := ""
	for _, p := range s.peers {
		if p.Device == device {
			addr = p.Addr
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := s.client.Unpair(ctx, device, addr)
		mygo.RunOnMain(func() {
			delete(s.remotes, device)
			if err != nil {
				a.status = locales.UnpairNotifyFailed(friendly(err))
			}
			a.invalidate()
		})
	}()
}

// pulled is the local copy of p's video id, if one was pulled and is
// still in the library.
func (a *application) pulled(p share.Peer, id string) (catalog.MediaEntry, bool) {
	local, ok := a.share.store.Imported(p.Device, id)
	if !ok {
		return catalog.MediaEntry{}, false
	}
	return a.entry(local)
}

// pullVideo downloads p's video it into the library, as an import does a
// file, and adds it to the end of the playlist.
func (a *application) pullVideo(p share.Peer, it share.Item) {
	s := a.share
	key := p.Device + "/" + it.ID
	if pl := s.pulls[key]; pl != nil && pl.err == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	pl := &pull{total: it.Size, cancel: cancel}
	s.pulls[key] = pl
	s.refresh(key)
	go func() {
		defer cancel()
		var shown time.Time
		m, err := catalog.ImportFrom(ctx, a.root, it.Name, it.Ext, func(w io.Writer) error {
			return s.client.Download(ctx, p, it.ID, it.Size, w, func(done, total int64) {
				if time.Since(shown) < 150*time.Millisecond && done != total {
					return
				}
				shown = time.Now()
				mygo.RunOnMain(func() {
					pl.done, pl.total = done, total
					s.refresh(key)
				})
			})
		}, a.probe)
		// Read before the deferred cancel: a failure is not a cancellation.
		outcome := pullOutcome(err, ctx.Err())
		mygo.RunOnMain(func() {
			switch outcome {
			case pullCancelled:
				delete(s.pulls, key)
				s.refresh(key)
				return
			case pullFailed:
				pl.err = err
				s.refresh(key)
				return
			}
			delete(s.pulls, key)
			defer a.invalidate()
			if !a.finish(a.addImported([]catalog.MediaEntry{m})) {
				return
			}
			if err := s.store.RecordImport(p.Device, it.ID, m.ID); err != nil {
				a.status = locales.ShareRecordImportFailed(problemText(err))
				return
			}
			a.status = locales.ImportedAndQueued(m.Name)
		})
	}()
}

// pullOutcome is how a pull ended: err is the import's, ctxErr the pull's
// context's, read before it is cancelled for good. A failure that is not
// the user's cancelling stays listed, with its reason; a cancel leaves
// nothing; a pull that finished before the cancel arrived is done.
func pullOutcome(err, ctxErr error) pullState {
	switch {
	case err == nil:
		return pullDone
	case errors.Is(ctxErr, context.Canceled):
		return pullCancelled
	}
	return pullFailed
}

type pullState int

const (
	pullDone pullState = iota
	pullCancelled
	pullFailed
)

// friendly words an error of sharing for the user: the network's own,
// as a refused or timed out connection, say what likely happened.
func friendly(err error) string {
	var netErr net.Error
	var response share.ResponseError
	switch {
	case errors.Is(err, share.ErrNotPaired):
		return locales.NotPaired()
	case errors.Is(err, share.ErrWrongCode):
		return locales.WrongPairCode()
	case errors.Is(err, share.ErrChangedCertificate):
		return locales.ChangedPeerCertificate()
	case errors.Is(err, share.ErrChangedFile):
		return locales.PeerFileChanged()
	case errors.Is(err, share.ErrStalled):
		return locales.DownloadStalled()
	case errors.Is(err, share.ErrFingerprintMismatch):
		return locales.PeerIdentityMismatch()
	case errors.Is(err, share.ErrLegacyDenied):
		return locales.LegacyPairingDenied()
	case errors.Is(err, share.ErrCodeTypo):
		return locales.PairCodeTypo()
	case errors.Is(err, share.ErrCodeFormat):
		return locales.PairCodeFormat()
	case errors.Is(err, share.ErrPAKEUnsupported):
		return locales.SecureShortPairingUnsupported()
	case errors.Is(err, share.ErrInvalidPairResponse):
		return locales.InvalidPairResponse()
	case errors.Is(err, share.ErrMissingPeerCertificate):
		return locales.MissingPeerCertificate()
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return locales.ConnectionTimedOut()
	case errors.Is(err, syscall.ECONNREFUSED):
		return locales.ConnectionRefused()
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET):
		return locales.ConnectionInterrupted()
	case errors.As(err, &response):
		return locales.PeerResponse(response.Status)
	case errors.As(err, &netErr):
		return locales.PeerUnreachable(problemText(err))
	}
	return problemText(err)
}

func (a *application) invalidate() {
	if a.revision != nil {
		a.revision.Notify()
	}
}

// sizeText is a file's size, as Finder writes it.
func sizeText(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.0f MB", float64(n)/1e6)
	default:
		return fmt.Sprintf("%.0f KB", float64(n)/1e3)
	}
}

func (s *sharing) refresh(key string) {
	if changed := s.updates[key]; changed != nil {
		changed.Notify()
	}
}

type grantedDevice struct {
	device, name   string
	pairedAt       int64
	mutual, legacy bool
}

func (s *sharing) grantedDevices() []grantedDevice {
	granted := s.store.Granted()
	devices := make([]grantedDevice, 0, len(granted))
	for d, g := range granted {
		_, both := s.store.Paired(d)
		devices = append(devices, grantedDevice{d, g.Name, g.PairedAt, both, g.ClientFingerprint == ""})
	}
	slices.SortFunc(devices, func(x, y grantedDevice) int {
		if x.pairedAt == y.pairedAt {
			return strings.Compare(x.device, y.device)
		}
		return int(x.pairedAt - y.pairedAt)
	})
	return devices
}
