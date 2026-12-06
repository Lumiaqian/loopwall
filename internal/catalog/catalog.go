// Package catalog owns the versioned configuration exchanged with the extension.
package catalog

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const SchemaVersion = 1
const ExtensionID = "local.lumiaqian.loopwall.extension"
const DefaultThemeName = "默认主题"

var (
	ErrInvalidAdvance    = errors.New("invalid advance mode")
	ErrInvalidInterval   = errors.New("interval must be a positive integer")
	ErrInvalidMedia      = errors.New("invalid media identity or filename")
	ErrInvalidDimensions = errors.New("invalid media dimensions or duration")
	ErrInvalidTheme      = errors.New("主题名称为空或重复")
	ErrInvalidPlaylist   = errors.New("playlist contains missing or duplicate media")
	ErrInvalidPin        = errors.New("a display is pinned to missing media")
	ErrUnsupportedVideo  = errors.New("仅支持 MP4、MOV 和 M4V")
)

type UnsupportedSchemaError int

func (e UnsupportedSchemaError) Error() string {
	return fmt.Sprintf("unsupported schema version: %d", int(e))
}

type MediaEntry struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Filename        string  `json:"filename"`
	Width           int64   `json:"width"`
	Height          int64   `json:"height"`
	DurationSeconds float64 `json:"durationSeconds"`
	FrameRate       float64 `json:"frameRate"`
	AddedAtUnix     float64 `json:"addedAtUnix"`
}
type PlaylistSpec struct {
	VideoIDs                []string `json:"videoIDs"`
	AdvanceMode             string   `json:"advanceMode"`
	IntervalSeconds         int      `json:"intervalSeconds"`
	KeepAwakeWhenLockedOnAC bool     `json:"keepAwakeWhenLockedOnAC"`
	// Pins maps a display's UUID to the one video it plays instead of the
	// playlist. Optional, so configurations written before it read unchanged.
	Pins map[string]string `json:"pins,omitempty"`
	// PowerSaving pauses the wallpaper on battery, in Low Power Mode or under
	// serious thermal pressure. Optional and off when absent.
	PowerSaving bool `json:"powerSaving,omitempty"`
}
type Theme struct {
	Name     string   `json:"name"`
	VideoIDs []string `json:"videoIDs"`
}

// The active theme uses Playlist.VideoIDs, the queue consumed by the extension.
type Config struct {
	ActiveTheme string  `json:"activeTheme,omitempty"`
	OtherThemes []Theme `json:"otherThemes,omitempty"`
	// RemovedMediaIDs records explicit deletions. Unpublished imports are never cleanup candidates.
	RemovedMediaIDs []string     `json:"removedMediaIDs,omitempty"`
	SchemaVersion   int          `json:"schemaVersion"`
	Revision        int64        `json:"revision"`
	Media           []MediaEntry `json:"media"`
	Playlist        PlaylistSpec `json:"playlist"`
}
type DisplayProgress struct {
	DisplayKey         string  `json:"displayKey"`
	VideoID            string  `json:"videoID"`
	PositionSeconds    float64 `json:"positionSeconds"`
	ItemElapsedSeconds float64 `json:"itemElapsedSeconds"`
	// LastSeenUnix is when the display last presented; the extension drops sessions
	// unseen for 30 days. Absent in files written before it existed.
	LastSeenUnix float64 `json:"lastSeenUnix,omitempty"`
}
type Runtime struct {
	SchemaVersion     int               `json:"schemaVersion"`
	AppliedRevision   int64             `json:"appliedRevision"`
	UpdatedAtUnix     float64           `json:"updatedAtUnix"`
	Displays          []DisplayProgress `json:"displays"`
	ActiveDisplayKeys []string          `json:"activeDisplayKeys"`
	OpenVideoIDs      []string          `json:"openVideoIDs"`
	KeepAwakeActive   bool              `json:"keepAwakeActive"`
	DisplaysAsleep    bool              `json:"displaysAsleep,omitempty"`
	ScreenLocked      bool              `json:"screenLocked,omitempty"`
	// PowerSavingActive is set while the power-saving setting holds playback,
	// so an empty ActiveDisplayKeys is deliberate rather than a stall.
	PowerSavingActive bool     `json:"powerSavingActive,omitempty"`
	Errors            []string `json:"errors"`
	// ErrorDetails parallels Errors when present. Older hosts still show Errors.
	ErrorDetails []RuntimeError `json:"errorDetails,omitempty"`
}

type RuntimeError struct {
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	Detail string `json:"detail,omitempty"`
	Count  int    `json:"count,omitempty"`
}

const (
	// RuntimeHeartbeat is how often the extension rewrites runtime.json when nothing
	// but playback positions changed (PlaylistCadence.runtimeHeartbeat in Swift).
	RuntimeHeartbeat = 10 * time.Second
	// RuntimeStaleAfter is how old a report may be and still count as the extension's
	// current state: three heartbeats, so one late write never reads as silence.
	RuntimeStaleAfter = 3 * RuntimeHeartbeat
)

// Fresh reports whether the extension has written runtime.json recently enough to trust.
func (r Runtime) Fresh(now time.Time) bool {
	return now.Sub(time.Unix(int64(r.UpdatedAtUnix), 0)) <= RuntimeStaleAfter
}

func Default() Config {
	return Config{ActiveTheme: DefaultThemeName, SchemaVersion: 1, Media: []MediaEntry{}, Playlist: PlaylistSpec{VideoIDs: []string{}, AdvanceMode: "end", IntervalSeconds: 60, KeepAwakeWhenLockedOnAC: true}}
}
func Root() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Containers", ExtensionID, "Data", "Documents")
}
func safeID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, c := range id {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}
func (c Config) Validate() error {
	if c.SchemaVersion != SchemaVersion {
		return UnsupportedSchemaError(c.SchemaVersion)
	}
	if c.Playlist.AdvanceMode != "end" && c.Playlist.AdvanceMode != "duration" {
		return ErrInvalidAdvance
	}
	if c.Playlist.IntervalSeconds <= 0 {
		return ErrInvalidInterval
	}
	ids := map[string]bool{}
	for _, m := range c.Media {
		if !safeID(m.ID) || ids[m.ID] || filepath.Base(m.Filename) != m.Filename || m.Filename == "." || m.Filename == ".." || strings.ContainsAny(m.Filename, "/\\") {
			return ErrInvalidMedia
		}
		if m.Width <= 0 || m.Height <= 0 || m.DurationSeconds <= 0 || math.IsNaN(m.DurationSeconds) || math.IsInf(m.DurationSeconds, 0) || m.FrameRate <= 0 {
			return ErrInvalidDimensions
		}
		ids[m.ID] = true
	}
	names := map[string]bool{}
	for _, theme := range append([]Theme{{Name: c.ActiveTheme, VideoIDs: c.Playlist.VideoIDs}}, c.OtherThemes...) {
		if names[theme.Name] || (strings.TrimSpace(theme.Name) == "" && (len(c.OtherThemes) > 0 || theme.Name != "")) {
			return ErrInvalidTheme
		}
		names[theme.Name] = true
		seen := map[string]bool{}
		for _, id := range theme.VideoIDs {
			if !ids[id] || seen[id] {
				return ErrInvalidPlaylist
			}
			seen[id] = true
		}
	}
	for display, id := range c.Playlist.Pins {
		if display == "" || !ids[id] {
			return ErrInvalidPin
		}
	}
	return nil
}
func Load(root string) (Config, error) {
	c, err := LoadExisting(root)
	if os.IsNotExist(err) {
		return Default(), nil
	}
	return c, err
}

func LoadExisting(root string) (Config, error) {
	c := Default()
	b, e := os.ReadFile(filepath.Join(root, "catalog.json"))
	if e != nil {
		return c, e
	}
	if e = json.Unmarshal(b, &c); e != nil {
		return c, e
	}
	return c, c.Validate()
}
func AtomicJSON(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".write-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
func Save(root string, c *Config) error {
	if e := c.Validate(); e != nil {
		return e
	}
	next := *c
	next.Revision++
	next.RemovedMediaIDs = pruneRemoved(root, next.RemovedMediaIDs)
	if e := AtomicJSON(filepath.Join(root, "catalog.json"), next); e != nil {
		return e
	}
	*c = next
	return nil
}

// pruneRemoved keeps the deleted IDs whose videos/<id> still exists: once
// Reap has removed the directory, the ID has nothing left to clean up, and
// the list would otherwise only grow.
func pruneRemoved(root string, ids []string) []string {
	if len(ids) == 0 {
		return ids
	}
	kept := make([]string, 0, len(ids))
	for _, id := range ids {
		if !safeID(id) {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, "videos", id)); err == nil || !errors.Is(err, os.ErrNotExist) {
			kept = append(kept, id)
		}
	}
	return kept
}
func ReadRuntime(root string) (Runtime, error) {
	var r Runtime
	b, e := os.ReadFile(filepath.Join(root, "runtime.json"))
	if e != nil {
		return r, e
	}
	if e = json.Unmarshal(b, &r); e != nil {
		return r, e
	}
	if r.SchemaVersion != 1 {
		return r, errors.New("unsupported runtime schema")
	}
	return r, nil
}
func VideoPath(root string, m MediaEntry) string {
	return filepath.Join(root, "videos", m.ID, m.Filename)
}
func ThumbnailPath(root string, m MediaEntry) string {
	return filepath.Join(root, "videos", m.ID, "thumbnail.jpg")
}

type Probe func(context.Context, string, string) (MediaEntry, error)

// Import copies first, then probes the copy. Only a fully validated file becomes visible.
func Import(ctx context.Context, root, source string, probe Probe) (MediaEntry, error) {
	ext := strings.ToLower(filepath.Ext(source))
	name := strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
	return importVideo(ctx, root, name, ext, func(path string) error {
		in, err := os.Open(source)
		if err != nil {
			return err
		}
		defer in.Close()
		return copyLocal(in, path, cloneLocal)
	}, probe)
}

// ImportFrom imports the video that write writes, as a file of extension
// ext named name, as Import does a file: written in a staging directory,
// probed there, and published only once valid. A download writes into it
// directly rather than into a copy of its own.
func ImportFrom(ctx context.Context, root, name, ext string, write func(io.Writer) error, probe Probe) (entry MediaEntry, err error) {
	return importVideo(ctx, root, name, ext, func(path string) error { return writeVideo(path, write) }, probe)
}

func writeVideo(path string, write func(io.Writer) error) error {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = write(out)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func importVideo(ctx context.Context, root, name, ext string, write func(string) error, probe Probe) (entry MediaEntry, err error) {
	ext = strings.ToLower(ext)
	if !slices.Contains([]string{".mp4", ".mov", ".m4v"}, ext) {
		return entry, ErrUnsupportedVideo
	}
	base := filepath.Join(root, "videos")
	if err = os.MkdirAll(base, 0700); err != nil {
		return
	}
	stage, err := os.MkdirTemp(base, ".import-*")
	if err != nil {
		return entry, err
	}
	defer os.RemoveAll(stage)
	video := filepath.Join(stage, "video"+ext)
	if err = write(video); err != nil {
		return
	}
	entry, err = probe(ctx, video, filepath.Join(stage, "thumbnail.jpg"))
	if err != nil {
		return
	}
	id := make([]byte, 16)
	if _, err = rand.Read(id); err != nil {
		return
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	entry.ID = fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
	entry.Name = name
	entry.Filename = "video" + ext
	entry.AddedAtUnix = float64(time.Now().Unix())
	check := Default()
	check.Media = []MediaEntry{entry}
	if err = check.Validate(); err != nil {
		return
	}
	err = publishVideo(ctx, base, stage, entry)
	return
}

// Reap removes only explicitly deleted media after the extension acknowledges the new
// configuration and closes its readers. A stopped/stale extension cannot authorize deletion.
func Reap(root string) error {
	// A delayed cleanup may race a later import. Always use the latest committed catalog.
	c, loadErr := Load(root)
	if loadErr != nil {
		return loadErr
	}

	r, e := ReadRuntime(root)
	if e != nil || r.AppliedRevision < c.Revision || !r.Fresh(time.Now()) {
		return nil
	}
	for _, id := range c.RemovedMediaIDs {
		if !safeID(id) || slices.ContainsFunc(c.Media, func(m MediaEntry) bool { return m.ID == id }) || slices.Contains(r.OpenVideoIDs, id) {
			continue
		}
		if e = os.RemoveAll(filepath.Join(root, "videos", id)); e != nil {
			return e
		}
	}
	return nil
}

// SwitchTheme exchanges the selected stored list with the active playback queue.
func (c *Config) SwitchTheme(i int) {
	next := c.OtherThemes[i]
	c.OtherThemes[i] = Theme{Name: c.ActiveTheme, VideoIDs: c.Playlist.VideoIDs}
	c.ActiveTheme, c.Playlist.VideoIDs = next.Name, next.VideoIDs
}
