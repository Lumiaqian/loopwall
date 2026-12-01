package main

import (
	"os"
	"testing"
	"time"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/Lumiaqian/loopwall/internal/platform"
	"github.com/Lumiaqian/loopwall/internal/share"
	"github.com/Lumiaqian/mygo-ui-sdk/uitest"
	"github.com/egoist/mygo/ui"
)

func TestAppearance(t *testing.T) {
	for _, section := range []string{sectionLibrary, sectionPlay, sectionSetting, sectionNearby} {
		for name, prefs := range map[string]ui.Preferences{"standard": {}, "opaque": {ReduceTransparency: true}, "contrast": {HighContrast: true}, "large": {TextScale: 1.5}, "none": {}} {
			t.Run(section+"/"+name, func(t *testing.T) {
				a := &application{root: t.TempDir(), section: section, config: catalog.Default(), host: &fakeHost{}, displays: []platform.DisplayInfo{{Identifier: "A", Name: "内建显示器"}}}
				if name == "none" {
					a.prefs.Glass = "none"
				}
				if section == sectionNearby {
					store, err := share.OpenStore(t.TempDir())
					if err != nil {
						t.Fatal(err)
					}
					a.share = &sharing{store: store, codes: map[string]*string{}, peers: []share.Peer{{Name: "书房 Mac", Device: "fixture-peer"}}}
					a.share.browsing.Store(true)
				}
				m := media(idOne)
				m.Name = "极光夜空"
				a.config.Media = []catalog.MediaEntry{m}
				a.config.Playlist.VideoIDs = []string{m.ID}
				tt := ui.NewTester(a.view, 960, 720)
				tt.SetPreferences(prefs)
				full := ui.NewTester(a.view, 960, 1440)
				full.SetPreferences(prefs)
				for _, dark := range []bool{false, true} {
					for _, tester := range []*ui.Tester{tt, full} {
						tester.SetDark(dark)
						tester.Advance(time.Second)
						tester.Frame()
					}
					role := ui.RoleButton
					label := "导入视频"
					switch section {
					case sectionPlay:
						label = "系统墙纸设置"
						if name == "large" {
							first, ok := tt.Find("播完一遍")
							second, found := tt.Find("按时长")
							if !ok || !found {
								t.Fatal("missing playback timing labels")
							}

							if second.X < first.X+first.W || first.W < 4*11.5*1.5+22 || second.X+second.W > 960 {
								t.Fatalf("timing option bounds: first=%+v second=%+v", first, second)
							}
						}
					case sectionSetting:
						role = ui.RoleRadio
						label = "跟随系统"
					case sectionNearby:
						label = "粘贴"
					}
					if err := uitest.CheckFirstScreen(tt, full, ui.Rect{W: 960, H: 720}, role, label); err != nil {
						t.Error(err)
					}
				}
				if dir := os.Getenv("LOOPWALL_SNAPSHOTS"); dir != "" {
					if err := uitest.SaveThemeSnapshots(tt, dir, section+"-"+name, true); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}
