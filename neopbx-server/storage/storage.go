// Package storage says what the server keeps on disk and in its database,
// how long each kind is kept, and how full the disks are (docs/system.md).
//
// Each area is a kind of data with its folder, its rows or both, and the
// retention setting of the part that owns it; the part keeps that setting,
// this package only reads it. A Watcher looks at the free space of the
// data folder's and the media folder's disks every minute and writes
// storage.low, storage.full and storage.ok to the event log when the state
// changes; the system notifications mail them.
package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// The states of a disk.
const (
	StateOK   = "ok"
	StateLow  = "low"
	StateFull = "full"
)

// Disk is the space of the file system a folder is on.
type Disk struct {
	Path       string `json:"path"`
	TotalBytes int64  `json:"total_bytes"`
	FreeBytes  int64  `json:"free_bytes"`
	// FreePercent is the free share, 0 to 100, rounded down.
	FreePercent int    `json:"free_percent"`
	State       string `json:"state"`
	device      uint64
}

// Retention is how long an area keeps its data: Days (0 keeps everything)
// and, for backups, Count (0: any number).
type Retention struct {
	Days  int  `json:"days"`
	Count int  `json:"count"`
	Known bool `json:"-"`
}

// Area is one kind of data.
type Area struct {
	Key string
	// Folder is the area's folder on this server, "" for none.
	Folder func(cfg *config.Config) string
	// Table is the table whose rows the area counts, "" for none.
	Table string
	// Retention reads the owner's setting; nil when the area has none.
	Retention func(ctx context.Context, db *store.DB) (Retention, error)
}

// Areas are the kinds of data, in the order the page lists them.
var Areas = []Area{
	{Key: "database"},
	{Key: "recordings", Table: "recordings",
		Folder: func(cfg *config.Config) string { return filepath.Join(cfg.MediaDir, recording.Dir) },
		Retention: func(ctx context.Context, db *store.DB) (Retention, error) {
			s, err := recording.LoadSettings(ctx, db)
			return Retention{Days: s.RetentionDays, Known: true}, err
		}},
	{Key: "voicemail", Table: "voicemail_messages",
		Folder: func(cfg *config.Config) string { return filepath.Join(cfg.MediaDir, voicemail.Folder) },
		Retention: func(ctx context.Context, db *store.DB) (Retention, error) {
			s, err := voicemail.LoadSettings(ctx, db)
			return Retention{Days: s.RetentionDays, Known: true}, err
		}},
	{Key: "fax", Table: "faxes",
		Folder: func(cfg *config.Config) string { return filepath.Join(cfg.MediaDir, fax.Dir) },
		Retention: func(ctx context.Context, db *store.DB) (Retention, error) {
			s, err := fax.LoadSettings(ctx, db)
			return Retention{Days: s.RetentionDays, Known: true}, err
		}},
	{Key: "chat_files", Table: "chat_files",
		Folder: func(cfg *config.Config) string { return filepath.Join(cfg.MediaDir, chat.FilesFolder) },
		Retention: func(ctx context.Context, db *store.DB) (Retention, error) {
			s, err := chat.ReadSettings(ctx, db)
			return Retention{Days: s.RetentionDays, Known: true}, err
		}},
	{Key: "backups",
		Folder: func(cfg *config.Config) string { return cfg.BackupDir },
		Retention: func(ctx context.Context, db *store.DB) (Retention, error) {
			s, err := backupSchedule(ctx, db)
			return Retention{Days: s.KeepDays, Count: s.KeepCount, Known: true}, err
		}},
	{Key: "prompts",
		Folder: func(cfg *config.Config) string { return filepath.Join(cfg.MediaDir, media.CustomDir) }},
	{Key: "call_journal", Table: "calls",
		Retention: func(ctx context.Context, db *store.DB) (Retention, error) {
			days, err := calling.RetentionDays(ctx, db)
			return Retention{Days: days, Known: true}, err
		}},
	{Key: "event_log", Table: "event_log",
		Retention: func(ctx context.Context, db *store.DB) (Retention, error) {
			s, err := eventlog.ReadSettings(ctx, db)
			return Retention{Days: s.EventDays, Known: true}, err
		}},
}

// backupSchedule reads the backup schedule's keep rules (the backup
// part's setting backup.schedule).
func backupSchedule(ctx context.Context, db *store.DB) (backup.Schedule, error) {
	sch := backup.DefaultSchedule()
	raw, ok, err := db.GetConfig(ctx, "backup.schedule")
	if err != nil || !ok {
		return sch, err
	}
	if err := json.Unmarshal([]byte(raw), &sch); err != nil {
		return backup.DefaultSchedule(), nil
	}
	return sch, nil
}

// Usage is one area measured.
type Usage struct {
	Key string `json:"key"`
	// SizeBytes is what its folder (or the database) takes; -1 when it
	// cannot be told.
	SizeBytes int64 `json:"size_bytes"`
	// Rows counts the rows of its table, -1 for an area without one.
	Rows      int64      `json:"rows"`
	Retention *Retention `json:"retention"`
}

// Report is a measurement of everything.
type Report struct {
	MeasuredAt time.Time `json:"measured_at"`
	Disks      []Disk    `json:"disks"`
	Areas      []Usage   `json:"areas"`
}

// Thresholds say when a disk is low and when it is full, as free percent.
type Thresholds struct {
	LowFreePercent  int `json:"low_free_percent"`
	FullFreePercent int `json:"full_free_percent"`
}

// The settings keys and their defaults.
const (
	KeyLowFreePercent      = "storage.low_free_percent"
	KeyFullFreePercent     = "storage.full_free_percent"
	DefaultLowFreePercent  = 15
	DefaultFullFreePercent = 5
)

// ErrThresholds is the error of thresholds out of their range.
var ErrThresholds = errors.New("storage: the thresholds do not check")

// Check reports whether the thresholds are in range: full from 1 to 49,
// low above full and at most 50.
func (t Thresholds) Check() error {
	if t.FullFreePercent < 1 || t.LowFreePercent > 50 || t.FullFreePercent >= t.LowFreePercent {
		return ErrThresholds
	}
	return nil
}

// ReadThresholds reads the saved thresholds, the defaults where none is.
func ReadThresholds(ctx context.Context, db *store.DB) Thresholds {
	t := Thresholds{LowFreePercent: DefaultLowFreePercent, FullFreePercent: DefaultFullFreePercent}
	for key, to := range map[string]*int{KeyLowFreePercent: &t.LowFreePercent, KeyFullFreePercent: &t.FullFreePercent} {
		if v, ok, err := db.GetConfig(ctx, key); err == nil && ok {
			if n, err := strconv.Atoi(v); err == nil {
				*to = n
			}
		}
	}
	if t.Check() != nil {
		return Thresholds{LowFreePercent: DefaultLowFreePercent, FullFreePercent: DefaultFullFreePercent}
	}
	return t
}

// StateOf is a disk's state under the thresholds.
func StateOf(freePercent int, t Thresholds) string {
	switch {
	case freePercent < t.FullFreePercent:
		return StateFull
	case freePercent < t.LowFreePercent:
		return StateLow
	}
	return StateOK
}

// statDisk measures the disk a folder is on; tests replace it.
var statDisk = func(path string) (total, free int64, device uint64, err error) {
	return diskSpace(path)
}

// Disks measures the data folder's disk and, when it is another one, the
// media folder's and the backup folder's.
func Disks(cfg *config.Config, t Thresholds) []Disk {
	var out []Disk
	seen := map[uint64]bool{}
	for _, p := range []string{cfg.DataDir, cfg.MediaDir, cfg.BackupDir} {
		if p == "" {
			continue
		}
		p = existing(p)
		total, free, dev, err := statDisk(p)
		if err != nil || total <= 0 || seen[dev] {
			continue
		}
		seen[dev] = true
		pct := int(free * 100 / total)
		out = append(out, Disk{Path: p, TotalBytes: total, FreeBytes: free, FreePercent: pct, State: StateOf(pct, t), device: dev})
	}
	return out
}

// FullWith reports whether the disk of dir would be full with more bytes on
// it; false when it cannot be measured.
func FullWith(dir string, more int64, t Thresholds) bool {
	total, free, _, err := statDisk(existing(dir))
	return err == nil && total > 0 && StateOf(int(max(0, free-more)*100/total), t) == StateFull
}

// Full is FullWith for the server's data folder with the saved thresholds, for
// what waits there while its drive is away.
func Full(cfg *config.Config, db *store.DB) func(ctx context.Context, more int64) bool {
	return func(ctx context.Context, more int64) bool {
		return FullWith(cfg.DataDir, more, ReadThresholds(ctx, db))
	}
}

// existing is p, or its closest parent that exists.
func existing(p string) string {
	for !exists(p) && filepath.Dir(p) != p {
		p = filepath.Dir(p)
	}
	return p
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Measure measures every area: folder sizes, row counts, retention.
func Measure(ctx context.Context, cfg *config.Config, db *store.DB, now time.Time) (Report, error) {
	r := Report{MeasuredAt: now.UTC(), Disks: Disks(cfg, ReadThresholds(ctx, db))}
	for _, a := range Areas {
		u := Usage{Key: a.Key, SizeBytes: -1, Rows: -1}
		switch {
		case a.Key == "database":
			u.SizeBytes = databaseSize(ctx, cfg, db)
		case a.Folder != nil:
			u.SizeBytes = folderSize(a.Folder(cfg))
		}
		if a.Table != "" {
			var n int64
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM `+a.Table).Scan(&n); err != nil {
				return r, fmt.Errorf("count %s: %w", a.Table, err)
			}
			u.Rows = n
		}
		if a.Retention != nil {
			ret, err := a.Retention(ctx, db)
			if err != nil {
				return r, fmt.Errorf("retention of %s: %w", a.Key, err)
			}
			u.Retention = &ret
		}
		r.Areas = append(r.Areas, u)
	}
	return r, nil
}

// databaseSize is the SQLite file with its journal, or PostgreSQL's size
// of the database.
func databaseSize(ctx context.Context, cfg *config.Config, db *store.DB) int64 {
	if cfg.Database.Postgres {
		var n int64
		if err := db.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&n); err != nil {
			return -1
		}
		return n
	}
	path := cfg.DatabasePath
	if cfg.Database.DSN != "" {
		path = cfg.Database.DSN
	}
	var total int64
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if info, err := os.Stat(path + suffix); err == nil {
			total += info.Size()
		}
	}
	return total
}

// folderSize adds up the regular files in a folder; 0 for a folder that
// does not exist yet.
func folderSize(path string) int64 {
	if path == "" {
		return -1
	}
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			total += fi.Size()
		}
		return nil
	})
	return total
}

// Watcher follows the disks and keeps the last measurement.
type Watcher struct {
	Config *config.Config
	DB     *store.DB
	Now    func() time.Time
	// Every is how often the disks are looked at; zero is a minute.
	// MeasureEvery how often the areas are measured; zero is 30 minutes.
	Every, MeasureEvery time.Duration

	mu     sync.Mutex
	last   *Report
	states map[string]string
}

func (w *Watcher) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// Last is the last measurement, nil before the first. It is never changed.
func (w *Watcher) Last() *Report {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last
}

// MeasureNow measures every area and keeps the report.
func (w *Watcher) MeasureNow(ctx context.Context) (Report, error) {
	r, err := Measure(ctx, w.Config, w.DB, w.now())
	if err != nil {
		return r, err
	}
	w.mu.Lock()
	w.last = &r
	w.mu.Unlock()
	return r, nil
}

// CheckDisks looks at the disks and writes a change of state to the event
// log, unless NEOPBX_DISK_EVENTS is off. The first look writes only a disk
// that is not ok.
func (w *Watcher) CheckDisks(ctx context.Context) []Disk {
	disks := Disks(w.Config, ReadThresholds(ctx, w.DB))
	w.mu.Lock()
	if w.states == nil {
		w.states = map[string]string{}
	}
	var changed []Disk
	for _, d := range disks {
		prev, known := w.states[d.Path]
		w.states[d.Path] = d.State
		if prev == d.State || (!known && d.State == StateOK) {
			continue
		}
		changed = append(changed, d)
	}
	if w.last != nil {
		// A new one: who got the last report still reads it
		r := *w.last
		r.Disks = disks
		w.last = &r
	}
	w.mu.Unlock()
	if w.Config != nil && !w.Config.DiskEvents {
		return disks
	}
	for _, d := range changed {
		code := eventlog.CodeStorageOK
		switch d.State {
		case StateLow:
			code = eventlog.CodeStorageLow
		case StateFull:
			code = eventlog.CodeStorageFull
		}
		details := map[string]string{"path": d.Path, "free_percent": strconv.Itoa(d.FreePercent),
			"free_bytes": strconv.FormatInt(d.FreeBytes, 10)}
		_ = eventlog.Write(ctx, w.DB, code, details, w.now())
	}
	return disks
}

// Run looks at the disks every minute and measures the areas every 30
// minutes until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	every, measure := w.Every, w.MeasureEvery
	if every <= 0 {
		every = time.Minute
	}
	if measure <= 0 {
		measure = 30 * time.Minute
	}
	w.CheckDisks(ctx)
	_, _ = w.MeasureNow(ctx)
	disks := time.NewTicker(every)
	defer disks.Stop()
	areas := time.NewTicker(measure)
	defer areas.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-disks.C:
			w.CheckDisks(ctx)
		case <-areas.C:
			_, _ = w.MeasureNow(ctx)
		}
	}
}
