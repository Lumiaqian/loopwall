package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Lumiaqian/loopwall/internal/platform"
	"github.com/Lumiaqian/loopwall/internal/share"
	"github.com/Lumiaqian/loopwall/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestShareViewsShowThePairingCode renders the sharing settings and the
// Nearby section headless, to check that the long code, the legacy toggle,
// the same-name warning and the legacy hint are in the views.
func TestShareViewsShowThePairingCode(t *testing.T) {
	st, err := share.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := share.NewServer(t.TempDir(), st)
	a := &application{prefs: prefs{Share: true}}
	a.share = &sharing{store: st, server: srv, client: share.NewClient(st, "本机"), name: "本机",
		remotes: map[string]*remote{}, pulls: map[string]*pull{}, codes: map[string]*string{}, seen: map[string]time.Time{}, pairing: map[string]bool{},
		status: platform.SharingStatus{Advertised: true}}
	a.share.peers = []share.Peer{{Name: "书房", Device: "x", Addr: "10.0.0.1:1"}, {Name: "书房", Device: "y", Addr: "10.0.0.2:1"}}
	*a.share.code("x") = "123456"

	tt := ui.NewTester(func() {
		a.revision = ui.NewSignal(0)
		ui.Column().Style(s.Padding(20), s.Gap(10)).Children(func() {
			ui.Dynamic(func() {
				a.revision.Get()
				a.shareSettings()
				for _, p := range a.share.peers {
					a.peerSection(p)
				}
			})
		})
	}, 900, 1800)
	code := srv.PairingCode()
	first, second := codeLines(code)
	if _, ok := tt.Find(first); ok {
		t.Fatal("manual code visible before disclosure")
	}
	if err := tt.Click("显示完整配对码"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{first, second, "复制", "换一个", "旧版兼容选项", "附近有同名的 Mac，请核对配对码后再配对", "六位安全配对码"} {
		if _, ok := tt.Find(want); !ok {
			t.Errorf("the views do not show %q", want)
		}
	}
	if _, ok := tt.Find("允许旧版 Loopwall 配对（不安全）"); ok {
		t.Error("the legacy toggle is expanded by default while ShareLegacy is off")
	}
	if _, ok := tt.Find("旧版配对码"); ok {
		t.Error("the legacy code is shown while legacy pairing is off")
	}
	// Clicking the disclosure reveals the legacy toggle without turning it on.
	if err := tt.Click("旧版兼容选项"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("允许旧版 Loopwall 配对（不安全）"); !ok {
		t.Error("clicking 旧版兼容选项 did not expand the legacy toggle")
	}
	// Allowed, the section stays expanded automatically with its warning and code.
	a.prefs.ShareLegacy = true
	a.share.showLegacyPairing = false
	tt = ui.NewTester(func() { a.shareSettings() }, 900, 1200)
	if _, ok := tt.Find("已开启（不安全）"); !ok {
		t.Error("the enabled legacy state label is not shown")
	}
	if _, ok := tt.Find("允许旧版 Loopwall 配对（不安全）"); !ok {
		t.Error("the legacy toggle did not auto-expand while ShareLegacy is on")
	}
	if _, ok := tt.Find("旧版配对码  " + srv.Code()[:3] + " " + srv.Code()[3:]); !ok {
		t.Error("the legacy code is not shown while legacy pairing is on")
	}
	if _, ok := tt.Find("6 位数字无法识别冒充者：同一网络里的恶意设备可以冒充这台 Mac，骗走输入的数字并拿到资料库的读取权限。"); !ok {
		t.Error("the legacy warning is not shown")
	}
}

func TestPairingInputHelpers(t *testing.T) {
	if got := cleanPairingInput("  ABCD-EFGH-IJKL-MNOP\r\nQRST-UVWX-2345-6723  "); got != "ABCD-EFGH-IJKL-MNOP-QRST-UVWX-2345-6723" {
		t.Fatalf("cleanPairingInput multiline = %q", got)
	}
	if got := cleanPairingInput("  596 355 \n"); got != "596 355" {
		t.Fatalf("cleanPairingInput single line = %q", got)
	}
	if got := sanitizePairingLive("  596 355 "); got != "596 355 " {
		t.Fatalf("sanitizePairingLive kept trailing space? got %q", got)
	}

	valid, err := share.EncodePairCode("0123456789abcdef0123456789abcdef", "596355")
	if err != nil {
		t.Fatal(err)
	}
	typo := "X" + valid[1:]
	if typo == valid {
		typo = "Y" + valid[1:]
	}
	cases := []struct {
		name      string
		raw       string
		wantKind  pairingHintKind
		wantSub   bool
		wantSubst string
	}{
		{"empty", "   ", pairingHintNone, false, ""},
		{"legacy", "596 355", pairingHintValid, true, "六位安全配对码"},
		{"valid v2", valid, pairingHintValid, true, "配对码格式正确"},
		{"typo v2", typo, pairingHintWarning, false, share.ErrCodeTypo.Error()},
		{"bad char", "ABCD@1234", pairingHintWarning, false, "只能包含字母"},
		{"too long", valid + "AAAA", pairingHintWarning, false, "超出 32 位"},
		{"digits progress", "1234", pairingHintProgress, false, "4 / 6"},
		{"alpha progress", "ABCD-EFGH", pairingHintProgress, false, "8 / 32"},
	}
	for _, tc := range cases {
		kind, text, can := pairingInputFeedback(tc.raw)
		if kind != tc.wantKind || can != tc.wantSub || (tc.wantSubst != "" && !strings.Contains(text, tc.wantSubst)) {
			t.Errorf("%s: got (%v, %q, %v), want (%v, *%q*, %v)", tc.name, kind, text, can, tc.wantKind, tc.wantSubst, tc.wantSub)
		}
	}
}

func TestPairingNarrowLayoutPasteTypoAndCopyFeedback(t *testing.T) {
	st, err := share.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := share.NewServer(t.TempDir(), st)
	a := &application{prefs: prefs{Share: true}}
	a.share = &sharing{
		store:   st,
		server:  srv,
		client:  share.NewClient(st, "本机"),
		name:    "本机",
		remotes: map[string]*remote{},
		pulls:   map[string]*pull{},
		codes:   map[string]*string{},
		seen:    map[string]time.Time{},
		pairing: map[string]bool{},
		status:  platform.SharingStatus{Advertised: true},
	}
	p := share.Peer{Name: "客厅 Mac", Device: "peer-1", Addr: "10.0.0.2:9000"}
	a.share.peers = []share.Peer{p}

	tt := ui.NewTester(func() {
		a.revision = ui.NewSignal(0)
		ui.Column().Style(s.Padding(20), s.Gap(10)).Children(func() {
			ui.Dynamic(func() {
				a.revision.Get()
				a.shareSettings()
				a.peerSection(p)
			})
		})
	}, 760, 1200)

	// Narrow window check: input and buttons stay within the 760px viewport.
	if r, ok := tt.Find("配对"); !ok || r.X+r.W > 760 {
		t.Fatalf("pair button out of 760px bounds: ok=%v rect=%+v", ok, r)
	}

	if err := tt.Click("显示完整配对码"); err != nil {
		t.Fatal(err)
	}
	// Copy button flips to "已复制" in-place and reverts after 2 seconds.
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("已复制"); !ok {
		t.Fatal("copy button did not show transient 已复制")
	}
	if tt.Clipboard() != srv.PairingCode() {
		t.Fatalf("clipboard = %q, want %q", tt.Clipboard(), srv.PairingCode())
	}
	tt.Advance(2*time.Second + 50*time.Millisecond)
	if _, ok := tt.Find("复制"); !ok {
		t.Fatal("copy button did not revert to 复制 after 2s")
	}

	// Paste cleans multiline code from clipboard and validates live.
	first, second := codeLines(srv.PairingCode())
	tt.SetClipboard("  " + first + "\n" + second + "  ")
	if err := tt.Click("粘贴"); err != nil {
		t.Fatal(err)
	}
	if *a.share.code(p.Device) != srv.PairingCode() {
		t.Fatalf("pasted code = %q, want %q", *a.share.code(p.Device), srv.PairingCode())
	}
	if _, ok := tt.Find("配对码格式正确"); !ok {
		t.Fatal("valid pasted code did not show 配对码格式正确")
	}
	if info, ok := tt.AccessNamed("配对"); !ok || info.Disabled {
		t.Fatalf("pair button should be enabled for valid code: ok=%v info=%+v", ok, info)
	}

	// Mistyped code shows live warning and disables submit.
	*a.share.code(p.Device) = "X" + srv.PairingCode()[1:]
	if *a.share.code(p.Device) == srv.PairingCode() {
		*a.share.code(p.Device) = "Y" + srv.PairingCode()[1:]
	}
	a.invalidate()
	tt.Frame()
	if _, ok := tt.Find(share.ErrCodeTypo.Error()); !ok {
		t.Fatal("typo code did not show ErrCodeTypo hint live")
	}
	if info, ok := tt.AccessNamed("配对"); !ok || !info.Disabled {
		t.Fatalf("pair button should be disabled for typo code: ok=%v info=%+v", ok, info)
	}
}

func TestPassivePairingChanges(t *testing.T) {
	st, err := share.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := share.NewServer(t.TempDir(), st)
	p := share.Peer{Device: "peer", Name: "Nearby Mac"}
	a := &application{prefs: prefs{Share: true}, share: &sharing{store: st, server: srv, showManualCode: true, codes: map[string]*string{}}}
	tt := ui.NewTester(func() {
		a.live = ui.NewSignal(0)
		ui.Column().Children(func() { a.shareSettings(); a.peerSection(p) })
	}, 900, 1400)
	defer tt.Close()
	srv.NewCode()
	if err := tt.Click(locales.Copy()); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != srv.PairingCode() {
		t.Fatal("copied a rotated code")
	}
	if err := st.Grant(p.Device, "Authorized Mac", "token", ""); err != nil {
		t.Fatal(err)
	}
	if err := st.Pair(p.Device, share.Paired{Name: p.Name}); err != nil {
		t.Fatal(err)
	}
	a.live.Notify()
	tt.Frame()
	first, second := codeLines(srv.PairingCode())
	if !tt.HasText(first) || !tt.HasText(second) || !tt.HasText("Authorized Mac") || !tt.HasText(locales.Refresh()) {
		t.Fatal("passive pairing did not refresh both views")
	}
	if err := st.Revoke(p.Device); err != nil {
		t.Fatal(err)
	}
	if err := st.Unpair(p.Device); err != nil {
		t.Fatal(err)
	}
	a.share.server = &share.Server{} // Empty secret, as after exhausting the attempt limit.
	a.live.Notify()
	tt.Frame()
	if tt.HasText("Authorized Mac") || tt.HasText(locales.Refresh()) || !tt.HasText(locales.Pair()) || !tt.HasText(locales.PairingCodeExpired()) || tt.HasText(second) {
		t.Fatal("stale authorization or code")
	}
}

func TestPeerUpdatesKeepPairingFocus(t *testing.T) {
	st, err := share.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Pair("a", share.Paired{Verified: true}); err != nil {
		t.Fatal(err)
	}
	r := &remote{items: []share.Item{{ID: "video", Name: "Movie"}}}
	sh := &sharing{store: st, remotes: map[string]*remote{"a": r}, codes: map[string]*string{}, thumbs: newLRU[string, *ui.Bitmap](1), pulls: map[string]*pull{}}
	a := &application{share: sh}
	tt := ui.NewTester(func() {
		a.live = ui.NewSignal(0)
		ui.Column().Children(func() {
			a.peerSection(share.Peer{Device: "a", Name: "A"})
			a.peerSection(share.Peer{Device: "b", Name: "B"})
		})
	}, 900, 1200)
	defer tt.Close()
	if err := tt.Focus(locales.PairingCode()); err != nil {
		t.Fatal(err)
	}
	tt.Type("12")
	r.loading = true
	sh.refresh("a")
	tt.Frame()
	if node, ok := tt.AccessNamed(locales.Refresh()); !ok || !node.Disabled {
		t.Fatal("refresh stayed enabled while loading")
	}
	sh.pulls["a/video"] = &pull{done: 5, total: 10, cancel: func() {}}
	sh.refresh("a/video")
	a.live.Notify()
	tt.Frame()
	tt.Type("34")
	if !tt.HasText("50%") || *sh.code("b") != "1234" {
		t.Fatalf("lost download or input state, code=%q", *sh.code("b"))
	}
}
