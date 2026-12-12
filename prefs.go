package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/Lumiaqian/loopwall/internal/catalog"
	"github.com/Lumiaqian/loopwall/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// prefs are the manager's own settings, kept apart from the library the
// extension reads: how its window looks, and whether it shares the library.
type prefs struct {
	Appearance string `json:"appearance,omitempty"` // "light" or "dark"; empty follows the system
	Accent     string `json:"accent,omitempty"`     // a key of accents; empty is the first
	Glass      string `json:"glass,omitempty"`      // a key of looks; empty is the standard
	Share      bool   `json:"share,omitempty"`      // share the library on the local network
	// ShareLegacy lets Macs of versions before the long code pair by six digits, which cannot
	// tell this Mac from an impersonator (internal/share).
	ShareLegacy bool `json:"shareLegacy,omitempty"`
	// LastVersion is the version the app last launched as (update.go).
	LastVersion string `json:"lastVersion,omitempty"`
}

// appearances are the choices of prefs.Appearance, in the order the
// settings show them.
var appearances = []string{"", "light", "dark"}

// accents are the choices of prefs.Accent. The last, with no color, keeps
// the desktop's accent.
var accents = []struct {
	key   string
	label func() string
	color s.Color
}{
	{"violet", locales.AccentViolet, s.Oklch(0.6, 0.2, 290)},
	{"blue", locales.AccentBlue, s.Oklch(0.62, 0.17, 255)},
	{"pink", locales.AccentPink, s.Oklch(0.66, 0.2, 355)},
	{"orange", locales.AccentOrange, s.Oklch(0.65, 0.17, 50)},
	{"green", locales.AccentGreen, s.Oklch(0.62, 0.15, 155)},
	{"system", locales.FollowSystem, s.Color{}},
}

func prefsPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// legacyUserData is the directory Phosphene Go, as the app was named,
// kept its settings in, beside the one Loopwall keeps them in.
const legacyUserData = "Phosphene Go"

// userDataFiles are the files the app keeps in its user data directory:
// its settings, and sharing's identity, pairings and certificate.
var userDataFiles = []string{"settings.json", "share.json", "share-cert.pem", "share-key.pem"}

// migrateUserData moves the files the app kept as Phosphene Go into its
// directory, each unless there is one there already.
func migrateUserData() error {
	path, err := prefsPath()
	if err != nil {
		return err
	}
	return migrateUserDataTo(filepath.Dir(path))
}

// migrateUserDataTo is migrateUserData into dir, the app's user data
// directory, from its sibling the legacy one.
func migrateUserDataTo(dir string) error {
	return moveFiles(filepath.Join(filepath.Dir(dir), legacyUserData), dir, userDataFiles...)
}

// moveFiles moves the files names from one directory to another, each
// only if it is in the first and not in the second.
func moveFiles(from, to string, names ...string) error {
	for _, name := range names {
		src, dst := filepath.Join(from, name), filepath.Join(to, name)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := os.MkdirAll(to, 0o700); err != nil {
			return err
		}
		if err := os.Rename(src, dst); err != nil {
			return err
		}
	}
	return nil
}

// loadPrefs reads the saved settings; missing or unreadable ones are the
// defaults.
func loadPrefs() prefs {
	var p prefs
	if path, err := prefsPath(); err == nil {
		if b, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(b, &p)
		}
	}
	return p
}

// savePrefs writes the settings and applies the appearance to the app's
// windows, menus and dialogs.
func (a *application) savePrefs() {
	defer a.invalidate()
	mygo.Theme.SetSource(a.prefs.themeSource())
	if err := writePrefs(a.prefs); err != nil {
		a.status = locales.SavingSettingsFailed(problemText(err))
	}
}

// writePrefs writes the settings to settings.json; tests replace it.
var writePrefs = func(p prefs) error {
	path, err := prefsPath()
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			err = catalog.AtomicJSON(path, p)
		}
	}
	return err
}

func (p prefs) themeSource() mygo.ThemeSource {
	switch p.Appearance {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	}
	return mygo.ThemeSystem
}

// theme is the window's theme under these settings: def, the window's own,
// follows the system and the desktop's accent.
func (p prefs) theme(def *ui.Theme, desktop ui.Preferences) ui.Theme {
	base := def
	switch {
	case p.Appearance == "light" && def.Dark:
		base = ui.LightTheme().WithPreferences(desktop)
	case p.Appearance == "dark" && !def.Dark:
		base = ui.DarkTheme().WithPreferences(desktop)
	}
	t := *base
	for i, ac := range accents {
		if ac.key == p.Accent || (p.Accent == "" && i == 0) {
			if ac.color.A > 0 {
				t = *t.WithAccent(ac.color)
			}
			break
		}
	}
	return t
}
