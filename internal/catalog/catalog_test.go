package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func fixture(t *testing.T) Config {
	t.Helper()
	b, e := os.ReadFile("testdata/catalog.json")
	if e != nil {
		t.Fatal(e)
	}
	var c Config
	if e = json.Unmarshal(b, &c); e != nil {
		t.Fatal(e)
	}
	return c
}
func TestContracts(t *testing.T) {
	c := fixture(t)
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
	if path := os.Getenv("GO_CONTRACT_OUTPUT"); path != "" {
		if e := AtomicJSON(path, c); e != nil {
			t.Fatal(e)
		}
		r := Runtime{SchemaVersion: 1, AppliedRevision: 7, ActiveDisplayKeys: []string{}, OpenVideoIDs: []string{}, Errors: []string{}, PowerSavingActive: true, Displays: []DisplayProgress{{DisplayKey: "display-A", VideoID: c.Media[1].ID, PositionSeconds: 61.5, ItemElapsedSeconds: 61.5, LastSeenUnix: 1_700_000_000}}}
		if e := AtomicJSON(filepath.Join(filepath.Dir(path), "go-runtime.json"), r); e != nil {
			t.Fatal(e)
		}
	}
	if path := os.Getenv("SWIFT_CONTRACT_OUTPUT"); path != "" {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		var got Config
		if e = json.Unmarshal(b, &got); e != nil {
			t.Fatal(e)
		}
		if e = got.Validate(); e != nil {
			t.Fatal(e)
		}
		if got.Media[0].Name != c.Media[0].Name || got.Media[1].FrameRate != 29.97 || got.Playlist.IntervalSeconds != 60 || !got.Playlist.PowerSaving ||
			len(got.Playlist.Pins) != 1 || got.Playlist.Pins["display-A"] != c.Media[2].ID {
			t.Fatal("Swift round trip changed data")
		}
	}
	if path := os.Getenv("SWIFT_CONTRACT_OUTPUT"); path != "" {
		r, e := ReadRuntime(filepath.Dir(path))
		if e != nil {
			t.Fatal(e)
		}
		if len(r.Displays) != 1 || r.Displays[0].DisplayKey != "display-B" || r.Displays[0].PositionSeconds != 61.5 || r.Displays[0].LastSeenUnix != 1_700_000_123 || !r.PowerSavingActive {
			t.Fatal("Swift progress changed", r)
		}
		want := RuntimeError{Kind: "decodeFailed", Name: "sample.mov", Detail: "diagnostic"}
		if !slices.Equal(r.ErrorDetails, []RuntimeError{want}) || len(r.Errors) != 1 || r.Errors[0] == "" {
			t.Fatalf("Swift report did not preserve errors for both host versions: %+v", r)
		}
	}

	for _, change := range []func(*Config){func(c *Config) { c.SchemaVersion = 2 }, func(c *Config) { c.Playlist.IntervalSeconds = 0 }, func(c *Config) { c.Playlist.AdvanceMode = "random" }, func(c *Config) { c.Media[0].Filename = "../escape.mp4" }, func(c *Config) { c.Media[0].ID = "not-a-uuid" }, func(c *Config) { c.Playlist.VideoIDs = append(c.Playlist.VideoIDs, "missing") }, func(c *Config) { c.Media[0].DurationSeconds = 0 }, func(c *Config) { c.Playlist.Pins["display-B"] = "missing" }, func(c *Config) { c.Playlist.Pins[""] = c.Media[0].ID }} {
		bad := fixture(t)
		change(&bad)
		if bad.Validate() == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
}
func TestAtomicSaveAndInvalidImport(t *testing.T) {
	root := t.TempDir()
	c := fixture(t)
	if e := Save(root, &c); e != nil {
		t.Fatal(e)
	}
	saved, e := Load(root)
	if e != nil || saved.Revision != 8 {
		t.Fatal(saved, e)
	}
	source := filepath.Join(t.TempDir(), "broken.mp4")
	os.WriteFile(source, []byte("broken"), 0600)
	_, e = Import(context.Background(), root, source, func(context.Context, string, string) (MediaEntry, error) {
		return MediaEntry{}, errors.New("decode failed")
	})
	if e == nil {
		t.Fatal("bad video accepted")
	}
	dirs, _ := os.ReadDir(filepath.Join(root, "videos"))
	if len(dirs) != 0 {
		t.Fatal("partially imported video exposed")
	}
	b, _ := os.ReadFile(source)
	if string(b) != "broken" {
		t.Fatal("source changed")
	}
}
func TestDeleteWaitsForNativeReadersAndUsesLatestCatalog(t *testing.T) {
	root := t.TempDir()
	c := fixture(t)
	Save(root, &c)
	removed := c.Media[0]
	dir := filepath.Dir(VideoPath(root, removed))
	os.MkdirAll(dir, 0700)
	c.RemovedMediaIDs = append(c.RemovedMediaIDs, removed.ID)
	c.Media = c.Media[1:]
	c.Playlist.VideoIDs = c.Playlist.VideoIDs[1:]
	Save(root, &c)
	r := Runtime{SchemaVersion: 1, AppliedRevision: c.Revision, UpdatedAtUnix: float64(time.Now().Unix()), OpenVideoIDs: []string{removed.ID}}
	AtomicJSON(filepath.Join(root, "runtime.json"), r)
	if e := Reap(root); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(dir); e != nil {
		t.Fatal("deleted file with active reader")
	}
	r.OpenVideoIDs = []string{}
	AtomicJSON(filepath.Join(root, "runtime.json"), r)
	// A stale delayed cleanup must not erase a subsequent import.
	latest := c
	latest.Media = append(latest.Media, removed)
	Save(root, &latest)
	r.AppliedRevision = latest.Revision
	AtomicJSON(filepath.Join(root, "runtime.json"), r)
	Reap(root)
	if _, e := os.Stat(dir); e != nil {
		t.Fatal("stale cleanup deleted newly imported media")
	}
	Save(root, &c)
	r.AppliedRevision = c.Revision
	AtomicJSON(filepath.Join(root, "runtime.json"), r)
	Reap(root)
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatal("unused copy not cleaned")
	}
}

func TestCleanupCannotDeleteUnpublishedImport(t *testing.T) {
	root := t.TempDir()
	c := Default()
	if e := Save(root, &c); e != nil {
		t.Fatal(e)
	}
	id := "44444444-4444-4444-8444-444444444444"
	dir := filepath.Join(root, "videos", id)
	os.MkdirAll(dir, 0700)
	// A batch importer finished copying this item but is probing its next file.
	r := Runtime{SchemaVersion: 1, AppliedRevision: c.Revision, UpdatedAtUnix: float64(time.Now().Unix())}
	AtomicJSON(filepath.Join(root, "runtime.json"), r)
	if e := Reap(root); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(dir); e != nil {
		t.Fatal("cleanup deleted an unpublished import")
	}
}

// TestImportFrom checks that a video written into the import, as a
// download is, is published under the name given once it probes as valid,
// and that a failed write or probe leaves nothing behind.
func TestImportFrom(t *testing.T) {
	root := t.TempDir()
	write := func(w io.Writer) error { _, err := w.Write([]byte("video")); return err }
	probe := func(_ context.Context, path, thumb string) (MediaEntry, error) {
		if b, err := os.ReadFile(path); err != nil || string(b) != "video" {
			t.Errorf("probed %q: %v", b, err)
		}
		return MediaEntry{Width: 1920, Height: 1080, DurationSeconds: 8, FrameRate: 30}, os.WriteFile(thumb, []byte("jpeg"), 0600)
	}
	m, err := ImportFrom(context.Background(), root, "远方的海", ".MOV", write, probe)
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "远方的海" || m.Filename != "video.mov" {
		t.Errorf("imported %+v", m)
	}
	if b, err := os.ReadFile(VideoPath(root, m)); err != nil || string(b) != "video" {
		t.Errorf("published %q: %v", b, err)
	}

	failed := errors.New("connection reset")
	if _, err = ImportFrom(context.Background(), root, "x", ".mp4", func(io.Writer) error { return failed }, probe); !errors.Is(err, failed) {
		t.Errorf("a failed write: %v", err)
	}
	bad := func(context.Context, string, string) (MediaEntry, error) {
		return MediaEntry{}, errors.New("not a video")
	}
	if _, err = ImportFrom(context.Background(), root, "x", ".mp4", write, bad); err == nil {
		t.Error("an invalid video was imported")
	}
	if _, err = ImportFrom(context.Background(), root, "x", ".exe", write, probe); err == nil {
		t.Error("an .exe was imported")
	}
	entries, _ := os.ReadDir(filepath.Join(root, "videos"))
	if len(entries) != 1 || entries[0].Name() != m.ID {
		t.Errorf("left in videos: %v", entries)
	}
}

// A filename is one plain name: the Swift side rejects "." and ".." too.
func TestValidateRejectsDotFilenames(t *testing.T) {
	for _, name := range []string{"", ".", "..", "a/b.mp4", `a\b.mp4`, "../x.mp4"} {
		c := fixture(t)
		c.Media[0].Filename = name
		if c.Validate() == nil {
			t.Errorf("filename %q accepted", name)
		}
	}
	c := fixture(t)
	c.Media[0].Filename = "a..b.mp4"
	if err := c.Validate(); err != nil {
		t.Errorf("a plain name with dots rejected: %v", err)
	}
}

// The extension writes runtime.json every RuntimeHeartbeat when nothing changed, so
// a report that old must still authorize cleanup and show as fresh.
func TestRuntimeHeartbeatIsNeverStale(t *testing.T) {
	now := time.Now()
	at := func(age time.Duration) Runtime { return Runtime{UpdatedAtUnix: float64(now.Add(-age).Unix())} }
	if !at(RuntimeHeartbeat + 2*time.Second).Fresh(now) {
		t.Fatal("a report one heartbeat plus jitter old is stale")
	}
	if at(RuntimeStaleAfter + 2*time.Second).Fresh(now) {
		t.Fatal("a report older than the stale limit is fresh")
	}
}

func TestReapAcceptsHeartbeatAgedRuntime(t *testing.T) {
	root := t.TempDir()
	c := fixture(t)
	removed := c.Media[0]
	c.RemovedMediaIDs = append(c.RemovedMediaIDs, removed.ID)
	c.Media, c.Playlist.VideoIDs = c.Media[1:], c.Playlist.VideoIDs[1:]
	// The copy exists before the deletion is saved, as in the app.
	dir := filepath.Dir(VideoPath(root, removed))
	os.MkdirAll(dir, 0700)
	Save(root, &c)
	age := func(d time.Duration) {
		r := Runtime{SchemaVersion: 1, AppliedRevision: c.Revision, UpdatedAtUnix: float64(time.Now().Add(-d).Unix())}
		AtomicJSON(filepath.Join(root, "runtime.json"), r)
	}
	age(RuntimeStaleAfter + 10*time.Second)
	Reap(root)
	if _, e := os.Stat(dir); e != nil {
		t.Fatal("a stale extension authorized deletion")
	}
	age(RuntimeHeartbeat + 8*time.Second)
	Reap(root)
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatal("a heartbeat-aged report did not authorize deletion")
	}
}

// TestSaveDropsReapedRemovals checks that a deleted ID leaves
// RemovedMediaIDs once its directory is gone, and stays while it is not.
func TestSaveDropsReapedRemovals(t *testing.T) {
	root := t.TempDir()
	const gone, pending = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	if e := os.MkdirAll(filepath.Join(root, "videos", pending), 0o700); e != nil {
		t.Fatal(e)
	}
	c := Default()
	c.RemovedMediaIDs = []string{gone, pending}
	if e := Save(root, &c); e != nil {
		t.Fatal(e)
	}
	if len(c.RemovedMediaIDs) != 1 || c.RemovedMediaIDs[0] != pending {
		t.Fatalf("in memory: %v", c.RemovedMediaIDs)
	}
	loaded, e := Load(root)
	if e != nil {
		t.Fatal(e)
	}
	if len(loaded.RemovedMediaIDs) != 1 || loaded.RemovedMediaIDs[0] != pending {
		t.Fatalf("on disk: %v", loaded.RemovedMediaIDs)
	}
}

func TestThemeSwitchAndRestart(t *testing.T) {
	root := t.TempDir()
	legacy := fixture(t)
	if err := AtomicJSON(filepath.Join(root, "catalog.json"), legacy); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(root)
	if err != nil || cfg.ActiveTheme != "默认主题" || !slices.Equal(cfg.Playlist.VideoIDs, legacy.Playlist.VideoIDs) {
		t.Fatal(cfg, err)
	}
	alternate := []string{cfg.Media[1].ID, cfg.Media[0].ID}
	cfg.OtherThemes = []Theme{{Name: "夜景", VideoIDs: alternate}}
	for i, name := range []string{"夜景", "默认主题", "夜景"} {
		cfg.SwitchTheme(0)
		if err := Save(root, &cfg); err != nil {
			t.Fatal(err)
		}
		cfg, err = Load(root)
		want := alternate
		if i == 1 {
			want = legacy.Playlist.VideoIDs
		}
		if err != nil || cfg.ActiveTheme != name || !slices.Equal(cfg.Playlist.VideoIDs, want) || cfg.Playlist.Pins["display-A"] != legacy.Media[2].ID {
			t.Fatal(cfg, err)
		}
		if path := os.Getenv("GO_CONTRACT_OUTPUT"); path != "" {
			if err := AtomicJSON(filepath.Join(filepath.Dir(path), fmt.Sprintf("theme-%d.json", i)), cfg); err != nil {
				t.Fatal(err)
			}
		}
	}
}
