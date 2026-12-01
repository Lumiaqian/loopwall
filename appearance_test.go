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
		for name, prefs := range map[string]ui.Preferences{"standard": {}, "opaque": {ReduceTransparency: true}, "contrast": {HighContrast: true}, "large": {TextScale: 1.5}} {
			t.Run(section+"/"+name, func(t *testing.T) {
				a := &application{root: t.TempDir(), section: section, config: catalog.Default(), host: &fakeHost{}, displays: []platform.DisplayInfo{{Identifier: "A", Name: "内建显示器"}}}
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
					case sectionSetting:
						label = "外观：跟随系统"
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
