package backup

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// Item is a file or folder of the install a backup holds besides the
// database. A feature that keeps files on disk (prompts, recordings,
// voicemail) registers its folder with Register, and backups hold it from
// then on.
type Item struct {
	// Name is the item's name in the payload: keys/<name> for a key,
	// files/<name> for everything else. Lower case letters, digits and
	// underscores.
	Name string
	// Group is the content group the manifest lists it under. Items of
	// one group are in a backup or left out together.
	Group string
	// Path is where the item is on this server, "" when the server has
	// none (Asterisk off, a feature not in use).
	Path func(cfg *config.Config) string
	// Dir marks a folder; else the item is one file.
	Dir bool
	// Key marks a secret: only in a backup with a passphrase.
	Key bool
	// Optional marks a group an admin may leave out to keep backups
	// small (recordings, voicemail). Other groups are always in.
	Optional bool
	// RestoreOnlyIfMissing keeps the install's own copy when it has one:
	// the item binds this install to something outside the backup (the
	// ARI password to the running Asterisk).
	RestoreOnlyIfMissing bool
	// KeepNewer keeps, in a restore of a backup this server made, the files
	// the folder has and the backup does not: they came after it, and the
	// restored database does not know them (package found, #2755).
	KeepNewer bool
	// Settled leaves out files that changed within this time: something else
	// still writes them, and the half of one would replace the whole one in a
	// restore.
	Settled time.Duration
}

// The items every install has.
var builtinItems = []Item{
	{
		Name: "secret", Group: ContentKeys, Key: true,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, config.SecretFile) },
	},
	{
		Name: "ari-password", Group: ContentKeys, Key: true, RestoreOnlyIfMissing: true,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, "ari-password") },
	},
	{
		Name: "certs", Group: ContentKeys, Key: true, Dir: true,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, certs.Dir) },
	},
	{
		Name: "asterisk_custom", Group: "asterisk_custom", Dir: true,
		Path: func(cfg *config.Config) string {
			if !cfg.Asterisk && !cfg.AsteriskWaits || cfg.AsteriskConfigDir == "" {
				return ""
			}
			return filepath.Join(cfg.AsteriskConfigDir, "custom")
		},
	},
}

var (
	itemsMu    sync.Mutex
	registered []Item
)

// Register adds an item to every backup made from now on. It panics on a
// name that is taken, so two features cannot share one.
func Register(it Item) {
	itemsMu.Lock()
	defer itemsMu.Unlock()
	for _, have := range append(append([]Item{}, builtinItems...), registered...) {
		if have.Name == it.Name {
			panic("backup: item " + it.Name + " twice")
		}
	}
	registered = append(registered, it)
}

// unregister removes an item Register added (tests).
func unregister(name string) {
	itemsMu.Lock()
	defer itemsMu.Unlock()
	for i, it := range registered {
		if it.Name == name {
			registered = append(registered[:i], registered[i+1:]...)
			return
		}
	}
}

// Items lists every item: the built-in ones, then the registered ones.
func Items() []Item {
	itemsMu.Lock()
	defer itemsMu.Unlock()
	return append(append([]Item{}, builtinItems...), registered...)
}

// payloadPath is where an item is in the payload.
func (it Item) payloadPath() string {
	if it.Key {
		return "keys/" + it.Name
	}
	return "files/" + it.Name
}

// GroupSize is a content group with what it would take in a backup now.
type GroupSize struct {
	Group     string `json:"group"`
	SizeBytes int64  `json:"size_bytes"`
	Optional  bool   `json:"optional"`
	// Key says the group goes in only with a passphrase.
	Key bool `json:"key"`
}

// SettingsFilePath is the settings file a backup holds: the one
// NEOPBX_ENV_FILE names, else the one NEOPBX_SETTINGS_FILE names for
// backups only (backupOnly), "" for none. Create and Sizes both use it.
func SettingsFilePath(cfg *config.Config) (file string, backupOnly bool) {
	if cfg.EnvFile != "" {
		return cfg.EnvFile, false
	}
	return cfg.SettingsFile, cfg.SettingsFile != ""
}

// Sizes measures the groups a backup would hold on this server, sorted by
// name, so the console can say what leaving one out saves. The database's
// size is its file on SQLite and -1 (unknown) on PostgreSQL.
func Sizes(cfg *config.Config) []GroupSize {
	by := map[string]*GroupSize{}
	add := func(group string, size int64, optional, key bool) {
		g, ok := by[group]
		if !ok {
			g = &GroupSize{Group: group, Optional: optional, Key: key}
			by[group] = g
		}
		if size < 0 || g.SizeBytes < 0 {
			g.SizeBytes = -1
			return
		}
		g.SizeBytes += size
	}
	dbSize := int64(-1)
	if !cfg.Database.Postgres {
		dbSize = 0
		path := cfg.DatabasePath
		if cfg.Database.DSN != "" {
			path = cfg.Database.DSN
		}
		for _, suffix := range []string{"", "-wal"} {
			if info, err := os.Stat(path + suffix); err == nil {
				dbSize += info.Size()
			}
		}
	}
	add(ContentDatabase, dbSize, false, false)
	if file, _ := SettingsFilePath(cfg); file != "" {
		if info, err := os.Stat(file); err == nil {
			add(ContentSettings, info.Size(), false, true)
		}
	}
	for _, it := range Items() {
		path := it.Path(cfg)
		if path == "" {
			continue
		}
		size, ok := diskSize(path)
		if !ok {
			continue
		}
		add(it.Group, size, it.Optional, it.Key)
	}
	out := make([]GroupSize, 0, len(by))
	for _, g := range by {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out
}

// diskSize is the size of a file or of every regular file in a folder;
// ok is false when nothing is there.
func diskSize(path string) (int64, bool) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, false
	}
	if !info.IsDir() {
		return info.Size(), info.Mode().IsRegular()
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
	return total, true
}
