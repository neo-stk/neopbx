package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
)

// Env is the install a backup is made of or restored into.
type Env struct {
	Config *config.Config
	// Store is the open database. Create needs it; a restore at the start
	// runs before the store is open and opens its own.
	Store *store.DB
	// Version is the server's product version.
	Version string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e Env) tools() PostgresTools { return PostgresTools{BinDir: e.Config.PostgresBinDir} }

// CreateOptions say what goes into a backup.
type CreateOptions struct {
	Kind string
	Name string
	// Passphrase encrypts the backup; "" makes one without keys and
	// without the settings file.
	Passphrase string
	// LeaveOut are optional groups (GroupSize.Optional) to leave out.
	LeaveOut []string
	// EnvFile overrides the settings file: its content, for a server that
	// cannot read the file itself (the Docker install hands it in).
	EnvFile []byte
	// Dir is where the file goes; "" is the backup folder.
	Dir string
	// Into are open files the backup goes into, for a caller whose folder
	// this process may not write to: Dir is not used, only the database's
	// copy goes into the backup folder, and Place names the finished file.
	Into *Files
	// Speech is told how far the conversion of recording transcripts got,
	// when the backup waits for it before it copies the database; nil
	// for none.
	Speech func(storage.Converted)
}

// Files are empty files, open for reading and writing: the payload, which is
// of no use afterwards, and the archive.
type Files struct{ Payload, Archive *os.File }

// NewFiles makes the two files in dir, which must be empty; the archive is
// its file ArchiveFile. The caller closes them.
func NewFiles(dir string) (*Files, error) {
	payload, err := newFile(filepath.Join(dir, "payload"))
	if err != nil {
		return nil, err
	}
	archive, err := newFile(filepath.Join(dir, ArchiveFile))
	if err != nil {
		payload.Close()
		return nil, err
	}
	return &Files{Payload: payload, Archive: archive}, nil
}

// ArchiveFile is a new archive's name until Place.
const ArchiveFile = "archive.tar"

func newFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
}

// Place gives a finished archive its name in dir, which is on the same disk.
func Place(archive, dir string) (*Info, error) {
	m, err := ReadManifest(archive)
	if err != nil {
		return nil, err
	}
	final := filepath.Join(dir, FileName(m.ID))
	if err := os.Rename(archive, final); err != nil {
		return nil, err
	}
	syncDir(dir)
	info, err := os.Stat(final)
	if err != nil {
		return nil, err
	}
	return &Info{Manifest: m, Path: final, SizeBytes: info.Size()}, nil
}

// ErrLeaveOut is the error of a group that cannot be left out.
var ErrLeaveOut = errors.New("only recordings and other optional groups can be left out")

// Info is a backup file: its manifest, where it is and its size.
type Info struct {
	Manifest  *Manifest
	Path      string
	SizeBytes int64
}

// Create makes a backup file and returns it. The file appears under its
// final name only when it is complete; a failed backup leaves nothing. With
// Into the Info has no path.
func Create(ctx context.Context, env Env, o CreateOptions) (*Info, error) {
	cfg := env.Config
	if o.Passphrase != "" && len([]rune(o.Passphrase)) < MinPassphraseLength {
		return nil, ErrPassphraseShort
	}
	optional := map[string]bool{}
	for _, it := range Items() {
		if it.Optional {
			optional[it.Group] = true
		}
	}
	for _, g := range o.LeaveOut {
		if !optional[g] {
			return nil, fmt.Errorf("%w: %s", ErrLeaveOut, g)
		}
	}
	dir := o.Dir
	if dir == "" || o.Into != nil {
		dir = cfg.BackupDir
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("make the backup folder: %w", err)
	}
	kind := o.Kind
	if kind == "" {
		kind = KindManual
	}
	now := env.now().UTC().Truncate(time.Millisecond)
	random := make([]byte, 3)
	if _, err := rand.Read(random); err != nil {
		return nil, err
	}
	m := &Manifest{
		Format: Format, FormatVersion: FormatVersion,
		ID: newID(kind, now, hex.EncodeToString(random)), Name: o.Name, Kind: kind, CreatedAt: now,
		ProductVersion: env.Version, Encrypted: o.Passphrase != "",
		Contents: []string{}, LeftOut: []LeftOut{},
	}
	work, err := os.MkdirTemp(dir, ".work-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)

	applied, err := env.Store.AppliedMigrations(ctx)
	if err != nil {
		return nil, err
	}
	if len(applied) == 0 {
		return nil, errors.New("the database has no migrations")
	}
	m.SchemaVersion = applied[len(applied)-1].Version
	secret, err := cfg.LoadSecret()
	if err != nil {
		return nil, err
	}
	m.SecretFingerprint = Fingerprint(secret)
	if err := protectSpeech(ctx, env.Store, secret, o.Speech); err != nil {
		return nil, err
	}

	// The database first: its copy is the moment the backup stands for.
	dbCopy := filepath.Join(work, "database")
	schema := ""
	if env.Store.IsPostgres() {
		var tool string
		if schema, tool, err = dumpPostgres(ctx, env.Store, cfg.Database.DSN, env.tools(), dbCopy); err != nil {
			return nil, err
		}
		m.Database = Database{Dialect: "postgres", File: postgresFile, Tool: tool}
	} else {
		if err := env.Store.CopySQLiteTo(ctx, dbCopy); err != nil {
			return nil, fmt.Errorf("copy the database: %w", err)
		}
		m.Database = Database{Dialect: "sqlite", File: sqliteFile, Tool: "vacuum into"}
	}
	m.Payload.File = payloadPlain
	if m.Encrypted {
		m.Payload.File = payloadEncrypted
	}
	into := o.Into
	if into == nil {
		if into, err = NewFiles(work); err != nil {
			return nil, err
		}
		defer into.Payload.Close()
		defer into.Archive.Close()
	}
	pw, err := newPayloadWriter(ctx, into.Payload, o.Passphrase, now)
	if err != nil {
		return nil, err
	}
	contents := map[string]bool{}
	left := map[string]string{}
	if err := pw.addFile(m.Database.File, dbCopy); err != nil {
		return nil, err
	}
	contents[ContentDatabase] = true
	if schema != "" {
		// The restore matches tables and sequences in the dump by schema.
		if err := pw.addBytes("database/schema", []byte(schema), 0o600); err != nil {
			return nil, err
		}
	}

	// The settings file, with a passphrase only: without one it is not
	// even read
	envData := o.EnvFile
	envFile, backupOnly := SettingsFilePath(cfg)
	unreadable := false
	if envData == nil && envFile != "" && o.Passphrase != "" {
		if b, err := os.ReadFile(envFile); err == nil {
			envData = b
		} else if !errors.Is(err, fs.ErrNotExist) {
			if !backupOnly {
				// The server's own settings file: it could not have
				// started without it
				return nil, fmt.Errorf("read the settings file: %w", err)
			}
			// The file a server names only for its backups (Docker's
			// .env): a mode or a mount gone wrong leaves it out, it does
			// not fail the backup (#254)
			slog.Warn("backup: the settings file is left out, the server cannot read it", "file", envFile, "error", err)
			unreadable = true
		}
	}
	switch {
	case o.Passphrase == "" && (envData != nil || envFile != ""):
		left[ContentSettings] = "passphrase"
	case unreadable:
		left[ContentSettings] = "unreadable"
	case envData == nil:
		left[ContentSettings] = "not_found"
	default:
		if err := pw.addBytes("settings/neopbx.env", envData, 0o600); err != nil {
			return nil, err
		}
		contents[ContentSettings] = true
	}

	for _, it := range Items() {
		switch {
		case slices.Contains(o.LeaveOut, it.Group):
			left[it.Group] = "asked"
			continue
		case it.Key && o.Passphrase == "":
			left[it.Group] = "passphrase"
			continue
		}
		src := it.Path(cfg)
		if it.Name == "secret" && cfg.Secret != "" {
			// NEOPBX_SECRET wins over the file: the backup holds the
			// secret the server uses.
			if err := pw.addBytes(it.payloadPath(), []byte(secret+"\n"), 0o600); err != nil {
				return nil, err
			}
			contents[it.Group] = true
			continue
		}
		if src == "" {
			continue
		}
		info, err := os.Lstat(src)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if it.Dir != info.IsDir() || (!it.Dir && !info.Mode().IsRegular()) {
			return nil, fmt.Errorf("%s is not a %s", src, map[bool]string{true: "folder", false: "file"}[it.Dir])
		}
		if it.Dir {
			err = pw.addTree(it.payloadPath(), src, it.Settled)
		} else {
			err = pw.addFile(it.payloadPath(), src)
		}
		if err != nil {
			return nil, fmt.Errorf("back up %s: %w", it.Name, err)
		}
		contents[it.Group] = true
	}
	files, filesBytes := len(pw.files), pw.bytes
	blob, err := pw.close()
	if err != nil {
		return nil, err
	}
	blob.File = m.Payload.File
	m.Payload = blob
	m.FilesCount, m.FilesBytes = files, filesBytes
	for g := range contents {
		m.Contents = append(m.Contents, g)
		delete(left, g)
	}
	sort.Strings(m.Contents)
	for g, why := range left {
		m.LeftOut = append(m.LeftOut, LeftOut{Group: g, Reason: why})
	}
	sort.Slice(m.LeftOut, func(i, j int) bool { return m.LeftOut[i].Group < m.LeftOut[j].Group })
	m.Signature = signature(secret, m)

	if _, err := into.Payload.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if err := writeArchive(into.Archive, m, into.Payload); err != nil {
		return nil, err
	}
	if o.Into == nil {
		return Place(filepath.Join(work, ArchiveFile), dir)
	}
	info, err := into.Archive.Stat()
	if err != nil {
		return nil, err
	}
	return &Info{Manifest: m, SizeBytes: info.Size()}, nil
}

// syncDir makes a rename in dir durable.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// errSpeechNeedsUpgrade refuses the backup of a database from before the
// speech results table that holds plain transcripts of encrypted
// recordings: this server protects them only on the current schema.
var errSpeechNeedsUpgrade = errors.New("this database is from an older NeoPBX and holds transcripts of encrypted recordings in plain text; start the current server once so it protects them, then make the backup")

// ErrSpeechStalled ends a backup whose wait for the conversion of
// recording transcripts made no progress: the database was not copied.
var ErrSpeechStalled = errors.New("the database was not copied, as the transcripts of encrypted recordings could not be converted: the same recordings kept changing during the conversion. If a NeoPBX server of an older release still runs on this database, stop it. Then make the backup again; the conversion goes on from where it stopped")

// ErrSpeechFailed ends a backup whose wait for the conversion of
// recording transcripts failed or was stopped: the database was not
// copied, and the conversion goes on from its last checkpoint.
var ErrSpeechFailed = errors.New("the database was not copied, as the transcripts of encrypted recordings could not be converted. Make the backup again in a few minutes; the conversion goes on from where it stopped")

// protectSpeech protects the transcripts, segments and summaries of
// encrypted recordings before the database is copied, and tells report
// how far it got. A database from before recordings has none.
func protectSpeech(ctx context.Context, db *store.DB, secret string, report func(storage.Converted)) error {
	recordings, err := db.TableExists(ctx, "recordings")
	if err != nil || !recordings {
		return err
	}
	results, err := db.TableExists(ctx, "speech_results")
	if err != nil {
		return err
	}
	if !results {
		var plain int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM recordings
			WHERE encrypted = 1 AND transcript <> '' AND substr(transcript, 1, ?) <> ?`,
			len(storage.SpeechPrefix), storage.SpeechPrefix).Scan(&plain); err != nil {
			return err
		}
		if plain > 0 {
			return errSpeechNeedsUpgrade
		}
		return nil
	}
	key, err := storage.NewSpeechKey(secret)
	if err == nil {
		err = key.ProtectExistingReporting(ctx, db, slog.Default(), report)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, storage.ErrStalled):
		return fmt.Errorf("%w (%v)", ErrSpeechStalled, err)
	default:
		return fmt.Errorf("%w: %w", ErrSpeechFailed, err)
	}
}
