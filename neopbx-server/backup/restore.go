package backup

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The restore's folder in the data folder and its files.
const (
	restoreDirName = "restore"
	planFile       = "plan.json"
	// rolledBackFile is the plan of a restore that is rolled back, until
	// its copies are gone.
	rolledBackFile = "rolled-back.json"
	lastFile       = "last.json"
	attemptFile    = "attempt.json"
	stagedDirName  = "staged"
	// RestoredEnvFile is where a restore puts the backup's settings file:
	// it is never swapped in, since it holds this machine's addresses and
	// paths. The admin compares it with their own.
	RestoredEnvFile = "restored-settings.env"
)

// Suffixes of the copies a restore keeps next to each part.
const (
	stagedSuffix = ".neopbx-restore"
	oldSuffix    = ".neopbx-before-restore"
	// keptSuffix and a time name an old folder whose files could not all be
	// moved, once the next restore needs its place.
	keptSuffix = ".neopbx-kept-"
)

// Errors of a backup a restore refuses.
var (
	// ErrNewer: the backup was made by a newer NeoPBX.
	ErrNewer = errors.New("the backup was made by a newer NeoPBX; update this server first")
	// ErrDialect: SQLite into PostgreSQL or the other way round, where that
	// does not go (StageOptions.OwnKind, MoveError).
	ErrDialect = errors.New("the backup's database is of another kind than this server's")
	// ErrSecret: a backup without keys from a server with another secret.
	ErrSecret = errors.New("the backup has no keys and was made by a server with another secret")
	// ErrSecretEnv: NEOPBX_SECRET is set to another secret than the
	// backup's.
	ErrSecretEnv = errors.New("NEOPBX_SECRET is set to another secret than the backup's")
	// ErrPending: a restore is staged or half done.
	ErrPending = errors.New("a restore is waiting for the server's restart")
	// ErrNotEmpty: the install has accounts and the caller did not say to
	// replace it.
	ErrNotEmpty = errors.New("this server has accounts; replacing them needs a safety backup first")
	// ErrInterrupted: the start found a restore a crash interrupted and
	// rolled it back.
	ErrInterrupted   = errors.New("a restore was interrupted and rolled back; the server runs on its data from before")
	errCommitUnknown = errors.New("cannot confirm whether PostgreSQL committed the restore; the plan and both sets of files are kept. Check the database connection and restart the server to finish recovery")
)

func restoreDir(dataDir string) string { return filepath.Join(dataDir, restoreDirName) }

// StageOptions are what a restore needs besides the file.
type StageOptions struct {
	Passphrase string
	// Secret is the old server's secret, for a backup without keys made
	// by another server; "" for none.
	Secret string
	// File is the backup file, open already, for a caller who may not open
	// it by its path any more; nil opens the path.
	File *os.File
	// OwnKind refuses a backup from the other kind of database (ErrDialect),
	// which else moves into this server's (move.go).
	OwnKind bool
}

// Staged is a checked backup unpacked in the restore folder.
type Staged struct {
	Manifest *Manifest
	Dir      string
	// secret is the secret the restore writes, "" to keep the install's.
	secret string
	// db is the database to restore, of this server's kind: the backup's, or
	// the one made of it (move).
	db     Database
	schema string
}

// installSecret is the install's secret without making one: NEOPBX_SECRET
// or DATA_DIR/secret, "" for none.
func installSecret(env Env) string {
	if env.Config.Secret != "" {
		return env.Config.Secret
	}
	b, err := os.ReadFile(filepath.Join(env.Config.DataDir, "secret"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// KeptSecretsDir is the folder in the data folder with the secrets that
// restores replaced, one file per secret named by its fingerprint.
const KeptSecretsDir = "kept-secrets"

// keepSecret keeps secret under its fingerprint, mode 0600 in a folder
// of mode 0700, as the data folder keeps its own secret.
func keepSecret(dataDir, secret string) error {
	if secret == "" {
		return nil
	}
	dir := filepath.Join(dataDir, KeptSecretsDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, Fingerprint(secret)), []byte(secret+"\n"))
}

// keptSecret is the kept secret with the fingerprint, "" for none.
func keptSecret(dataDir, fingerprint string) string {
	if fingerprint == "" || strings.ContainsAny(fingerprint, `/\.`) {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(dataDir, KeptSecretsDir, fingerprint))
	if err != nil {
		return ""
	}
	secret := strings.TrimSpace(string(b))
	if Fingerprint(secret) != fingerprint {
		return ""
	}
	return secret
}

// Stage checks a backup file and unpacks it into the restore folder: the
// manifest and its version against this server, the checksums, the
// passphrase, the database's kind and integrity, and the server secret.
// Nothing outside the restore folder changes. A staged backup that was
// not prepared is replaced by the next Stage.
func Stage(ctx context.Context, env Env, path string, o StageOptions) (*Staged, error) {
	cfg := env.Config
	if p, err := readPlan(cfg.DataDir); err != nil {
		return nil, err
	} else if p != nil {
		return nil, ErrPending
	}
	if _, err := finishRollback(cfg.DataDir); err != nil {
		return nil, err
	}
	if err := CheckRestoreTarget(ctx, env); err != nil {
		return nil, err
	}
	dir := filepath.Join(restoreDir(cfg.DataDir), stagedDirName)
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s, err := stage(ctx, env, path, o, dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return s, nil
}

// ownKind reports whether the backup's database is of this server's kind.
func ownKind(env Env, m *Manifest) bool {
	return m.Database.Dialect == dialectOf(env).String()
}

func dialectOf(env Env) store.Dialect {
	if env.Config.Database.Postgres {
		return store.Postgres
	}
	return store.SQLite
}

// checkVersion refuses a backup of a newer NeoPBX.
func checkVersion(env Env, head *Manifest) error {
	known, err := store.Migrations(dialectOf(env))
	if err != nil {
		return err
	}
	if head.SchemaVersion > len(known) {
		return ErrNewer
	}
	if c, ok := compareVersions(head.ProductVersion, env.Version); ok && c > 0 {
		return ErrNewer
	}
	return nil
}

func stage(ctx context.Context, env Env, path string, o StageOptions, dir string) (*Staged, error) {
	cfg := env.Config
	file := o.File
	if file == nil {
		var err error
		if file, err = os.Open(path); err != nil {
			return nil, err
		}
		defer file.Close()
	}
	head, err := manifestOf(file)
	if err != nil {
		return nil, err
	}
	// The version and the signature before anything is unpacked
	if err := checkVersion(env, head); err != nil {
		return nil, err
	}
	if o.OwnKind && !ownKind(env, head) {
		return nil, ErrDialect
	}
	if err := checkSignature(secretFor(env, head), head); err != nil {
		return nil, err
	}
	m, _, err := extract(file, o.Passphrase, dir)
	if err != nil {
		return nil, err
	}
	// No server writes keys into a backup without a passphrase
	for _, secrets := range []string{"keys", "settings"} {
		if !m.Encrypted && present(filepath.Join(dir, secrets)) {
			return nil, fmt.Errorf("%w: it has no passphrase and holds keys", ErrCorrupt)
		}
	}
	s := &Staged{Manifest: m, Dir: dir, db: m.Database}
	var dump *postgresData
	dbFile := filepath.Join(dir, filepath.FromSlash(m.Database.File))
	if _, err := os.Stat(dbFile); err != nil {
		return nil, fmt.Errorf("%w: the database is missing", ErrCorrupt)
	}
	if m.Database.Dialect == "sqlite" {
		v, err := checkSQLiteCopy(ctx, dbFile)
		if err != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
		}
		if v != m.SchemaVersion {
			return nil, fmt.Errorf("%w: the database is at migration %d and the manifest says %d", ErrCorrupt, v, m.SchemaVersion)
		}
	} else {
		b, err := os.ReadFile(filepath.Join(dir, "database", "schema"))
		if err != nil || strings.TrimSpace(string(b)) == "" {
			return nil, fmt.Errorf("%w: the database's schema name is missing", ErrCorrupt)
		}
		s.schema = strings.TrimSpace(string(b))
		file, err := os.Open(dbFile)
		if err != nil {
			return nil, err
		}
		dump, err = readPostgresData(ctx, file, s.schema)
		file.Close()
		if err != nil {
			return nil, err
		}
		// The table has a row for each migration, from the first on
		if v := dump.tables["schema_migrations"].rows; v != m.SchemaVersion {
			return nil, fmt.Errorf("%w: the database is at migration %d and the manifest says %d", ErrCorrupt, v, m.SchemaVersion)
		}
	}

	// The group of everything in the payload is in the manifest, or a restore
	// would leave parts of the backup out without a word
	for _, it := range Items() {
		if present(filepath.Join(dir, filepath.FromSlash(it.payloadPath()))) && !m.Has(it.Group) {
			return nil, fmt.Errorf("%w: the manifest does not name %s", ErrCorrupt, it.Group)
		}
	}
	have := installSecret(env)
	// used is the secret the backup was made with
	used := have
	stagedSecret := filepath.Join(dir, "keys", "secret")
	if b, err := os.ReadFile(stagedSecret); err == nil {
		secret := strings.TrimSpace(string(b))
		if Fingerprint(secret) != m.SecretFingerprint {
			return nil, fmt.Errorf("%w: the secret does not match the manifest", ErrCorrupt)
		}
		if cfg.Secret != "" && cfg.Secret != secret {
			return nil, ErrSecretEnv
		}
		used = secret
	} else {
		kept := keptSecret(cfg.DataDir, m.SecretFingerprint)
		switch {
		case Fingerprint(have) == m.SecretFingerprint:
		case o.Secret != "" && Fingerprint(strings.TrimSpace(o.Secret)) == m.SecretFingerprint:
			if cfg.Secret != "" {
				return nil, ErrSecretEnv
			}
			s.secret = strings.TrimSpace(o.Secret)
		case kept != "":
			// A secret an earlier restore replaced: the safety backup
			// it made, and this server's backups from before, need it
			if cfg.Secret != "" {
				return nil, ErrSecretEnv
			}
			s.secret = kept
		default:
			return nil, ErrSecret
		}
		if s.secret != "" {
			used = s.secret
		}
	}
	// Now also for a backup whose secret this server did not have before
	if err := checkSignature(used, m); err != nil {
		return nil, err
	}
	if !ownKind(env, m) {
		if err := s.move(ctx, env, dump); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// part is one thing a restore swaps in.
type part struct {
	// Name is the item's name, or "database".
	Name   string `json:"name"`
	Target string `json:"target"`
	// Companions are files that go with the target and are moved aside
	// with it (SQLite's -wal and -shm).
	Companions []string `json:"companions,omitempty"`
	// HadTarget says the target existed and was moved to Target+oldSuffix.
	HadTarget bool `json:"had_target"`
	// KeepNewer moves what the old folder has and the backup does not into
	// the new one (Item.KeepNewer).
	KeepNewer bool `json:"keep_newer,omitempty"`
	// Inside says the target is where a drive is mounted, which cannot be
	// renamed: the backup's files are staged in stagedInside of the folder and
	// move into it once the restore is committed (moveInside). What the folder
	// has besides stays.
	Inside bool `json:"inside,omitempty"`
	// keepOld leaves the old folder, or the staged one of Inside: not all of
	// it could be moved.
	keepOld bool
	Swapped bool `json:"swapped"`
}

// stagedInside is the staged folder of a part that is Inside.
const stagedInside = ".neopbx-restore"

// staged is where the backup's copy waits for the swap.
func (pt part) staged() string {
	if pt.Inside {
		return filepath.Join(pt.Target, stagedInside)
	}
	return pt.Target + stagedSuffix
}

// mountPoint reports whether a drive is mounted at the folder. A variable for
// the tests.
var mountPoint = func(dir string) bool {
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	// A space, tab, line break or backslash in the path is an octal escape
	real = strings.NewReplacer(`\`, `\134`, " ", `\040`, "\t", `\011`, "\n", `\012`).Replace(real)
	for line := range strings.Lines(string(raw)) {
		if f := strings.Fields(line); len(f) > 4 && f[4] == real {
			return true
		}
	}
	return false
}

// planRevision marks a plan that was written once, with its request, and
// whose rollback leaves the staged copies alone until it is done, so that a
// missing one says the swap moved it in.
const planRevision = 1

// Plan is a prepared restore and how far its swap went. It lives in
// DATA_DIR/restore/plan.json from Prepare until the swap is done or rolled
// back.
type Plan struct {
	AttemptID string `json:"attempt_id"`
	// State is "prepared", "swapping" or "committed".
	State string `json:"state"`
	// Revision is planRevision, 0 in a plan of 1.3.0 or older.
	Revision int              `json:"revision,omitempty"`
	Backup   RestoredBackup   `json:"backup"`
	Parts    []part           `json:"parts"`
	Postgres *postgresRestore `json:"postgres,omitempty"`
	// SafetyBackup is the id of the backup made of the install before,
	// "" for none (an empty install).
	SafetyBackup string    `json:"safety_backup"`
	PreparedAt   time.Time `json:"prepared_at"`
	Request
}

// Request is who asked for a restore, and what for.
type Request struct {
	// RequestedBy and RequestedByID name who asked for the restore, for
	// the audit entry the server writes once it is done.
	RequestedBy   string `json:"requested_by"`
	RequestedByID int64  `json:"requested_by_id"`
	// FromTarget is the name of the target the backup was fetched from, ""
	// for one that was on the server.
	FromTarget string `json:"from_target,omitempty"`
	// Unsigned says nothing vouched for the backup and the person restored
	// it all the same.
	Unsigned bool `json:"unsigned,omitempty"`
	// TakeOver is the standby's takeover this restore carries out, nil
	// for a plain restore.
	TakeOver *TakeOverNote `json:"take_over,omitempty"`
}

// TakeOverNote is a standby's takeover that its restore carries through
// the restart: the database it is written in is replaced, so the start
// that swaps the backup in writes the takeover's audit entry into the
// restored one.
type TakeOverNote struct {
	// Why is "manual" or "automatic". Who asked is kept by name: the
	// account's id belongs to the standby's database, not the restored one.
	Why       string `json:"why"`
	ActorName string `json:"actor_name"`
	Via       string `json:"via"`
	IP        string `json:"ip"`
}

type postgresRestore struct {
	Dump      string `json:"dump"`
	Schema    string `json:"schema"`
	Committed bool   `json:"committed"`
}

// RestoredBackup describes the backup a restore brought back.
type RestoredBackup struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	CreatedAt      time.Time `json:"created_at"`
	ProductVersion string    `json:"product_version"`
	SchemaVersion  int       `json:"schema_version"`
	// ServerID is the server that made it. Elsewhere says that its data is no
	// earlier state of this server's (earlier).
	ServerID string `json:"server_id,omitempty"`
	// MovedFrom is the kind of database the backup had when it was not this
	// server's.
	MovedFrom                 string         `json:"moved_from,omitempty"`
	Elsewhere                 bool           `json:"elsewhere,omitempty"`
	Contents                  []string       `json:"contents"`
	SkippedPostgresLines      map[string]int `json:"skipped_postgres_lines,omitempty"`
	AdjustedPostgresSequences []string       `json:"adjusted_postgres_sequences,omitempty"`
}

// Prepare puts every staged part next to its place on disk and writes the
// plan; the swap is Apply's. safetyBackup is the id of the backup of the
// install made before ("" for none). The plan is written once and whole: from
// then on the next start swaps the backup in, and after an error it never does.
func Prepare(ctx context.Context, env Env, s *Staged, safetyBackup string, by Request) (*Plan, error) {
	cfg := env.Config
	m := s.Manifest
	p := &Plan{
		AttemptID: rand.Text(), State: "prepared", Revision: planRevision, Request: by, SafetyBackup: safetyBackup, PreparedAt: env.now().UTC(),
		Backup: RestoredBackup{ID: m.ID, Name: m.Name, CreatedAt: m.CreatedAt, ProductVersion: m.ProductVersion,
			SchemaVersion: m.SchemaVersion, Contents: append([]string{}, m.Contents...), ServerID: m.ServerID, Elsewhere: !earlier(env, m)},
	}
	if s.db.Dialect != m.Database.Dialect {
		p.Backup.MovedFrom = m.Database.Dialect
	}
	fail := func(err error) (*Plan, error) {
		for _, pt := range p.Parts {
			_ = os.RemoveAll(pt.staged())
		}
		return nil, noRoom(err)
	}
	stagePart := func(name, src, target string, companions ...string) error {
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return err
		}
		dst := target + stagedSuffix
		_ = os.RemoveAll(dst)
		_ = os.RemoveAll(target + oldSuffix)
		for _, c := range companions {
			_ = os.RemoveAll(c + oldSuffix)
		}
		// Before the copy: fail removes what a copy that stops leaves
		p.Parts = append(p.Parts, part{Name: name, Target: target, Companions: companions})
		if err := copyTree(src, dst); err != nil {
			return fmt.Errorf("put %s in place: %w", name, err)
		}
		return nil
	}

	if s.db.Dialect == "sqlite" {
		target := cfg.DatabasePath
		if cfg.Database.DSN != "" {
			target = cfg.Database.DSN
		}
		if err := stagePart("database", filepath.Join(s.Dir, filepath.FromSlash(s.db.File)), target, target+"-wal", target+"-shm"); err != nil {
			return fail(err)
		}
	} else {
		p.Postgres = &postgresRestore{Dump: filepath.Join(s.Dir, filepath.FromSlash(s.db.File)), Schema: s.schema}
	}
	if err := keepReplaced(env, m); err != nil {
		return fail(err)
	}
	if s.secret != "" {
		src := filepath.Join(s.Dir, "secret.given")
		if err := os.WriteFile(src, []byte(s.secret+"\n"), 0o600); err != nil {
			return fail(err)
		}
		if err := stagePart("secret", src, filepath.Join(cfg.DataDir, "secret")); err != nil {
			return fail(err)
		}
	}
	list, err := places(env, s)
	if err != nil {
		return fail(err)
	}
	for _, pl := range list {
		it, src, target := pl.item, pl.src, pl.target
		if left := target + oldSuffix; it.KeepNewer && present(left) {
			// The last restore could not move all of it (keepNewer)
			if err := os.Rename(left, target+keptSuffix+p.PreparedAt.Format("20060102-150405")); err != nil {
				return fail(fmt.Errorf("keep %s: %w", left, err))
			}
		}
		if it.KeepNewer && mountPoint(target) {
			pt := part{Name: it.Name, Target: target, Inside: true}
			_ = os.RemoveAll(pt.staged())
			p.Parts = append(p.Parts, pt)
			if err := copyTree(src, pt.staged()); err != nil {
				return fail(fmt.Errorf("put %s in place: %w", it.Name, err))
			}
			continue
		}
		if err := stagePart(it.Name, src, target); err != nil {
			return fail(err)
		}
		// In another server's data nobody knows them: they belong to other
		// people, or were deleted there after a takeover
		p.Parts[len(p.Parts)-1].KeepNewer = it.KeepNewer && !p.Backup.Elsewhere
	}
	// The settings file beside the data belongs to the restore prepared
	// last: this one's, else none. A Stage, a failed restore or a
	// standby's sync leaves an earlier one where it is.
	if envFile := filepath.Join(s.Dir, "settings", "neopbx.env"); fileExists(envFile) {
		if err := putRestoredEnv(envFile, cfg.DataDir); err != nil {
			return fail(err)
		}
	} else if err := os.Remove(filepath.Join(cfg.DataDir, RestoredEnvFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fail(err)
	}
	if err := writePlan(cfg.DataDir, p); err != nil {
		return fail(err)
	}
	return p, nil
}

// keepReplaced keeps the secret a restore of m replaces, by the backup's or by
// one given for it: it opens this server's backups without keys, the safety
// backup among them.
func keepReplaced(env Env, m *Manifest) error {
	have := installSecret(env)
	if Fingerprint(have) == m.SecretFingerprint {
		return nil
	}
	return keepSecret(env.Config.DataDir, have)
}

// place is an item of a staged backup and where it goes on this server.
type place struct {
	item        Item
	src, target string
}

// places lists the items of the backup that a restore puts in place here.
func places(env Env, s *Staged) ([]place, error) {
	var out []place
	for _, it := range Items() {
		if !s.Manifest.Has(it.Group) {
			continue
		}
		src := filepath.Join(s.Dir, filepath.FromSlash(it.payloadPath()))
		info, err := os.Stat(src)
		if errors.Is(err, fs.ErrNotExist) {
			// The group is in the backup, this item of it was not on
			// the old server: the install's own stays.
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.IsDir() != it.Dir {
			return nil, fmt.Errorf("%w: %s has the wrong type", ErrCorrupt, it.Name)
		}
		target := it.Path(env.Config)
		if target == "" {
			continue
		}
		if it.RestoreOnlyIfMissing {
			if _, err := os.Stat(target); err == nil {
				continue
			}
		}
		out = append(out, place{it, src, target})
	}
	return out, nil
}

// CheckPrepare finds what would stop Prepare, and the swap at the start, for a
// caller who has something to do in between that is not taken back: a folder
// that takes no files or is a mounted drive the swap cannot rename, and a disk
// without room for the copies. It leaves nothing behind but the secret Prepare
// keeps too.
func CheckPrepare(env Env, s *Staged) error {
	cfg := env.Config
	if err := keepReplaced(env, s.Manifest); err != nil {
		return fmt.Errorf("keep this server's secret: %w", err)
	}
	// The plan and the settings file of the backup go into the data folder
	need := map[string]int64{cfg.DataDir: 0}
	if s.db.Dialect == "sqlite" {
		target := cfg.DatabasePath
		if cfg.Database.DSN != "" {
			target = cfg.Database.DSN
		}
		size, err := treeSize(filepath.Join(s.Dir, filepath.FromSlash(s.db.File)))
		if err != nil {
			return err
		}
		need[filepath.Dir(target)] += size
	}
	list, err := places(env, s)
	if err != nil {
		return err
	}
	for _, pl := range list {
		dir := filepath.Dir(pl.target)
		if pl.item.Dir && mountPoint(pl.target) {
			if !pl.item.KeepNewer {
				return fmt.Errorf("put %s in place: a drive is mounted at %s, so the folder cannot be replaced", pl.item.Name, pl.target)
			}
			dir = pl.target
		}
		size, err := treeSize(pl.src)
		if err != nil {
			return err
		}
		need[dir] += size
	}
	disks := map[uint64]int64{}
	for dir, size := range need {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		try, err := os.MkdirTemp(dir, ".neopbx-check-")
		if err != nil {
			return err
		}
		if err := os.Remove(try); err != nil {
			return err
		}
		d := diskOf(dir)
		if d == nil {
			continue
		}
		if disks[d.dev] += size; disks[d.dev] > d.free {
			return fmt.Errorf("%w: the disk of %s", ErrNoSpace, dir)
		}
	}
	return nil
}

// treeSize is the size of a file, or of the files in a folder.
func treeSize(path string) (int64, error) {
	var n int64
	err := filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			n += info.Size()
		}
		return err
	})
	return n, err
}

// Cancel drops a prepared restore that has not started its swap.
func Cancel(dataDir string) error {
	p, err := readPlan(dataDir)
	if err != nil {
		return err
	}
	if p == nil {
		// Staged but not prepared
		return os.RemoveAll(filepath.Join(restoreDir(dataDir), stagedDirName))
	}
	if p.State != "prepared" {
		return ErrPending
	}
	for _, pt := range p.Parts {
		_ = os.RemoveAll(pt.staged())
	}
	forgetEnded(dataDir, p)
	// The plan alone goes: a restore before this one may wait for its start
	dir := restoreDir(dataDir)
	return errors.Join(os.Remove(filepath.Join(dir, planFile)), os.RemoveAll(filepath.Join(dir, stagedDirName)))
}

// Pending is the prepared restore, nil for none.
func Pending(dataDir string) (*Plan, error) { return readPlan(dataDir) }

// failpoint lets tests stop a swap after a step: an error rolls back, a
// panic stands for a crash.
var failpoint func(step string) error

func hit(step string) error {
	if failpoint != nil {
		return failpoint(step)
	}
	return nil
}

// Result is what Apply did.
type Result struct {
	Backup        RestoredBackup `json:"backup"`
	SafetyBackup  string         `json:"safety_backup"`
	RestoredAt    time.Time      `json:"restored_at"`
	RequestedBy   string         `json:"requested_by"`
	RequestedByID int64          `json:"requested_by_id"`
	FromTarget    string         `json:"from_target,omitempty"`
	Unsigned      bool           `json:"unsigned,omitempty"`
	TakeOver      *TakeOverNote  `json:"take_over,omitempty"`
	// NotCompared are PartTokens, PartAccounts and PartPasskeys where nothing
	// tells what of them had ended on this server (NoteNotCompared).
	NotCompared []string `json:"not_compared,omitempty"`
}

// Attempt is how the latest restore a start or the local command tried
// to swap in ended. It names the backup and a code, never the backup's
// data or the database's address.
type Attempt struct {
	BackupID        string    `json:"backup_id"`
	BackupCreatedAt time.Time `json:"backup_created_at"`
	At              time.Time `json:"at"`
	RequestedBy     string    `json:"requested_by"`
	RequestedByID   int64     `json:"requested_by_id"`
	// Outcome is "restored"; "rolled_back" when the server runs on its
	// data from before; "stopped" when the plan and both sets of files are
	// kept and the server does not start until the cause is fixed.
	Outcome string `json:"outcome"`
	// Code says why a restore did not go through: restore_interrupted,
	// restore_failed, restore_commit_unknown, restore_stopped; "" when it
	// went through.
	Code                      string         `json:"code"`
	SkippedPostgresLines      map[string]int `json:"skipped_postgres_lines,omitempty"`
	AdjustedPostgresSequences []string       `json:"adjusted_postgres_sequences,omitempty"`
}

// Status is LastAttempt and Pending for a reader who may be root: it follows
// no link in the data folder, reads plain files alone, and says when it may
// not look.
func Status(dataDir string) (*Attempt, *Plan, error) {
	data, err := os.Open(dataDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	defer data.Close()
	dir, err := openPlain(data, restoreDirName, unix.O_DIRECTORY)
	if dir == nil {
		return nil, nil, err
	}
	defer dir.Close()
	var a *Attempt
	var p *Plan
	if err := readPlain(dir, attemptFile, &a); err != nil {
		return nil, nil, err
	}
	if err := readPlain(dir, planFile, &p); err != nil {
		return nil, nil, err
	}
	return a, p, nil
}

// openPlain opens an entry of dir that is no link; nil when it is not there.
func openPlain(dir *os.File, name string, flags int) (*os.File, error) {
	path := filepath.Join(dir.Name(), name)
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC|flags, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil, nil
	}
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}

// readPlain reads a small JSON file of dir into v, which stays as it is when
// there is none.
func readPlain(dir *os.File, name string, v any) error {
	f, err := openPlain(dir, name, 0)
	if f == nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is no file", f.Name())
	}
	raw, err := io.ReadAll(io.LimitReader(f, 16<<20))
	if err != nil {
		return err
	}
	if json.Unmarshal(raw, v) != nil {
		return fmt.Errorf("%s does not read", f.Name())
	}
	return nil
}

// LastAttempt is the latest restore a start tried to swap in, nil for
// none.
func LastAttempt(dataDir string) *Attempt {
	raw, err := os.ReadFile(filepath.Join(restoreDir(dataDir), attemptFile))
	if err != nil {
		return nil
	}
	var a Attempt
	if json.Unmarshal(raw, &a) != nil {
		return nil
	}
	return &a
}

// recordAttempt keeps how the swap of p ended.
func recordAttempt(env Env, p *Plan, res *Result, err error) {
	a := Attempt{BackupID: p.Backup.ID, BackupCreatedAt: p.Backup.CreatedAt, At: env.now().UTC(), RequestedBy: p.RequestedBy,
		RequestedByID: p.RequestedByID}
	pending, _ := readPlan(env.Config.DataDir)
	switch {
	case err == nil:
		a.Outcome = "restored"
		if res != nil {
			a.SkippedPostgresLines, a.AdjustedPostgresSequences = res.Backup.SkippedPostgresLines, res.Backup.AdjustedPostgresSequences
		}
	case errors.Is(err, ErrInterrupted):
		a.Outcome, a.Code = "rolled_back", "restore_interrupted"
	case errors.Is(err, errCommitUnknown):
		a.Outcome, a.Code = "stopped", "restore_commit_unknown"
	case pending != nil:
		a.Outcome, a.Code = "stopped", "restore_stopped"
	default:
		a.Outcome, a.Code = "rolled_back", "restore_failed"
	}
	raw, mErr := json.Marshal(a)
	if mErr != nil {
		return
	}
	if err := os.MkdirAll(restoreDir(env.Config.DataDir), 0o700); err == nil {
		_ = writeFileAtomic(filepath.Join(restoreDir(env.Config.DataDir), attemptFile), raw)
		if a.Outcome == "rolled_back" {
			// The server starts on its data from before: it reports the
			// failure once its store is open (TakeFailedAttempt)
			_ = writeFileAtomic(filepath.Join(restoreDir(env.Config.DataDir), attemptFile+".pending"), raw)
		}
	}
}

// TakeFailedAttempt returns a restore that a start rolled back and that
// the server has not reported yet, and forgets it, so the audit entry and
// the notification come once. nil when there is none.
func TakeFailedAttempt(dataDir string) (*Attempt, error) {
	path := filepath.Join(restoreDir(dataDir), attemptFile+".pending")
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil {
		return nil, err
	}
	var a Attempt
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// Apply runs the plan's swap: it must run while no server uses the data
// folder (the caller holds the exclusive lock) and before the store is
// opened. Without a plan it returns nil, nil. A plan whose swap a crash
// interrupted is finished when the database part committed and rolled
// back when it did not. How it ended is kept for LastAttempt.
func Apply(ctx context.Context, env Env) (*Result, error) {
	p, err := readPlan(env.Config.DataDir)
	if err != nil {
		return nil, err
	}
	if p == nil {
		// Rolled back, and stopped before that was kept for LastAttempt
		if p, err = finishRollback(env.Config.DataDir); err != nil || p == nil {
			return nil, err
		}
		recordAttempt(env, p, nil, ErrInterrupted)
		return nil, ErrInterrupted
	}
	res, err := apply(ctx, env)
	recordAttempt(env, p, res, err)
	return res, err
}

// ApplyNow is Apply for a command that prepared the restore itself and says
// how it ended. One whose swap could not begin, such as on a full disk, is
// dropped: reported as failed, it must not run at the server's next start.
func ApplyNow(ctx context.Context, env Env) (*Result, error) {
	res, err := Apply(ctx, env)
	if err == nil {
		return res, nil
	}
	p, readErr := readPlan(env.Config.DataDir)
	if readErr != nil || p == nil || p.State != "prepared" {
		return nil, err
	}
	if cErr := Cancel(env.Config.DataDir); cErr != nil {
		return nil, fmt.Errorf("%w. The prepared restore could not be dropped either (%v): the server's next start runs it", err, cErr)
	}
	recordAttempt(env, p, nil, err)
	return nil, err
}

func apply(ctx context.Context, env Env) (*Result, error) {
	cfg := env.Config
	p, err := readPlan(cfg.DataDir)
	if err != nil || p == nil {
		return nil, err
	}
	if p.Postgres != nil && (p.AttemptID == "" || p.AttemptID == p.Backup.ID) {
		return nil, errors.New("cannot confirm whether PostgreSQL committed the restore: the plan has no unique attempt ID. The plan and both sets of files are kept. Keep the server stopped and recover the database and files together from a known good backup on a separate installation")
	}
	switch p.State {
	case "swapping":
		// Interrupted. Files alone can always be rolled back: every part
		// not renamed yet still has its staged copy and every renamed one
		// its old copy. Once the PostgreSQL transaction committed, the
		// database is the backup's, so the files go forward instead.
		committed := false
		if p.Postgres != nil {
			committed = p.Postgres.Committed
			if !committed {
				if committed, err = postgresCommitted(ctx, env, p.AttemptID); err != nil {
					return nil, errCommitUnknown
				}
			}
		}
		if !committed {
			return nil, undo(cfg.DataDir, p, ErrInterrupted)
		}
		p.Postgres.Committed = true
		if err := swapFiles(p, cfg.DataDir); err != nil {
			return nil, fmt.Errorf("finish the interrupted restore: %w", err)
		}
	case "prepared":
		if p.Revision == 0 && p.RequestedBy == "" {
			// Up to 1.3.0 a second write added who asked. Without it the
			// restore was reported as failed, or the server stopped before
			// it was prepared
			return nil, undo(cfg.DataDir, p, ErrInterrupted)
		}
		keepEnded(ctx, env, p)
		p.State, p.Revision = "swapping", planRevision
		if err := writePlan(cfg.DataDir, p); err != nil {
			forgetEnded(cfg.DataDir, p)
			return nil, err
		}
		if err := swapFiles(p, cfg.DataDir); err != nil {
			return nil, undo(cfg.DataDir, p, err)
		}
		if p.Postgres != nil {
			if err := hit("before database"); err != nil {
				return nil, undo(cfg.DataDir, p, err)
			}
			if err := restorePostgres(ctx, env, p); err != nil {
				if errors.Is(err, errCommitUnknown) {
					return nil, err
				}
				return nil, undo(cfg.DataDir, p, fmt.Errorf("restore the database: %w", err))
			}
			if err := hit("after database"); err != nil {
				return nil, err
			}
			p.Postgres.Committed = true
			if err := writePlan(cfg.DataDir, p); err != nil {
				return nil, err
			}
		}
	case "committed":
	default:
		return nil, fmt.Errorf("the restore plan has the state %q", p.State)
	}
	p.State = "committed"
	if err := writePlan(cfg.DataDir, p); err != nil {
		return nil, err
	}
	noteCarried(env, p.Backup)
	res := &Result{Backup: p.Backup, SafetyBackup: p.SafetyBackup, RestoredAt: env.now().UTC(),
		RequestedBy: p.RequestedBy, RequestedByID: p.RequestedByID, FromTarget: p.FromTarget, Unsigned: p.Unsigned, TakeOver: p.TakeOver}
	if raw, err := json.Marshal(res); err == nil {
		_ = writeFileAtomic(filepath.Join(restoreDir(cfg.DataDir), lastFile+".pending"), raw)
	}
	if err := keepNewer(p); err != nil {
		return nil, err
	}
	if err := moveInside(p); err != nil {
		return nil, err
	}
	cleanup(cfg.DataDir, p)
	if p.Postgres != nil {
		DropOldSchemas(ctx, cfg)
	}
	return res, nil
}

// TakeResult returns the result of the restore the last start applied and
// forgets it, so the server reports it once (audit entry, sessions). One that
// does not read comes empty, with the error.
func TakeResult(dataDir string) (*Result, error) {
	path := filepath.Join(restoreDir(dataDir), lastFile+".pending")
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var res Result
	if err := json.Unmarshal(raw, &res); err != nil {
		// It happened all the same: the sign-ins end, whatever it was
		_ = os.Remove(path)
		return &Result{}, err
	}
	if err := os.Rename(path, filepath.Join(restoreDir(dataDir), lastFile)); err != nil {
		return nil, err
	}
	return &res, nil
}

// NoteNotCompared adds to the last restore's result what the start could not
// compare with the database from before.
func NoteNotCompared(dataDir string, parts []string) error {
	res := readResult(dataDir, lastFile)
	if res == nil {
		return errors.New("the restore left no result")
	}
	res.NotCompared = parts
	raw, err := json.Marshal(res)
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(restoreDir(dataDir), lastFile), raw)
}

// LastResult is the last restore the server applied, nil for none.
func LastResult(dataDir string) *Result {
	return readResult(dataDir, lastFile+".pending", lastFile)
}

// PendingResult is the restore the last start applied and TakeResult has
// not taken yet, nil for none.
func PendingResult(dataDir string) *Result { return readResult(dataDir, lastFile+".pending") }

func readResult(dataDir string, names ...string) *Result {
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(restoreDir(dataDir), name))
		if err != nil {
			continue
		}
		var res Result
		if json.Unmarshal(raw, &res) == nil {
			return &res
		}
	}
	return nil
}

// swapFiles renames each part that is not swapped yet into place,
// recording each step in the plan.
func swapFiles(p *Plan, dataDir string) error {
	for i := range p.Parts {
		pt := &p.Parts[i]
		if pt.Swapped || pt.Inside {
			continue
		}
		if err := hit("swap " + pt.Name); err != nil {
			return err
		}
		if !pt.HadTarget {
			if _, err := os.Lstat(pt.Target); err == nil {
				pt.HadTarget = true
				if err := writePlan(dataDir, p); err != nil {
					return err
				}
				if err := os.Rename(pt.Target, pt.Target+oldSuffix); err != nil {
					return err
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		for _, c := range pt.Companions {
			if _, err := os.Lstat(c); err == nil {
				if err := os.Rename(c, c+oldSuffix); err != nil {
					return err
				}
			}
		}
		if err := os.Rename(pt.Target+stagedSuffix, pt.Target); err != nil {
			return err
		}
		if err := hit("moved " + pt.Name); err != nil {
			return err
		}
		pt.Swapped = true
		if err := writePlan(dataDir, p); err != nil {
			return err
		}
		syncDir(filepath.Dir(pt.Target))
	}
	return nil
}

// keepNewer moves the files the backup does not have from the old folders of
// a committed restore into the new ones, where they are listed as files
// without an entry (package found). Stopped in between, it goes on at the
// next start. A folder whose files cannot all be moved stays where it is, with
// its name in the log, and the server starts all the same.
func keepNewer(p *Plan) error {
	for i := range p.Parts {
		pt := &p.Parts[i]
		if !pt.KeepNewer || !present(pt.Target+oldSuffix) {
			continue
		}
		if err := hit("keep " + pt.Name); err != nil {
			return err
		}
		if err := moveMissing(pt.Target+oldSuffix, pt.Target); err != nil {
			pt.keepOld = true
			log.Printf("ERROR: files made after the backup stay in %s: %v. Move those that %s does not have there by hand", pt.Target+oldSuffix, err, pt.Target)
		}
	}
	return nil
}

// moveInside moves the backup's files of a committed restore into the folders
// where a drive is mounted. Stopped in between, it goes on at the next start,
// and what cannot be moved stays in the staged folder, as in keepNewer.
func moveInside(p *Plan) error {
	for i := range p.Parts {
		pt := &p.Parts[i]
		if !pt.Inside || !present(pt.staged()) {
			continue
		}
		if err := hit("inside " + pt.Name); err != nil {
			return err
		}
		if err := moveOver(pt.staged(), pt.Target); err != nil {
			pt.keepOld = true
			log.Printf("ERROR: files of the backup stay in %s: %v. Move them to %s by hand", pt.staged(), err, pt.Target)
		}
	}
	return nil
}

// moveOver moves everything in the folder from into the folder to, over files
// of the same name. One that cannot be moved does not keep the others back.
func moveOver(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		src, dst := filepath.Join(from, e.Name()), filepath.Join(to, e.Name())
		if info, err := os.Lstat(dst); err == nil && e.IsDir() && info.IsDir() {
			errs = append(errs, moveOver(src, dst))
			continue
		}
		errs = append(errs, os.Rename(src, dst))
	}
	return errors.Join(errs...)
}

// moveMissing moves what the folder from has and the folder to does not,
// but for hidden files: markers, and files that were being written. One that
// cannot be moved does not keep the others back.
func moveMissing(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		src, dst := filepath.Join(from, e.Name()), filepath.Join(to, e.Name())
		switch info, err := os.Lstat(dst); {
		case errors.Is(err, fs.ErrNotExist):
			errs = append(errs, os.Rename(src, dst))
		case err != nil:
			errs = append(errs, err)
		case e.IsDir() && info.IsDir():
			errs = append(errs, moveMissing(src, dst))
		}
	}
	return errors.Join(errs...)
}

// rollback puts back what a swap moved, in reverse order. It goes by the
// files on disk rather than by the plan alone, so a rollback that a crash
// interrupts runs again safely at the next start: a part's old copy exists
// until it is back in place, and its staged copy until the swap moved it
// in. The staged copies the swap did not reach stay for that next start. It
// reports the first step that failed; the caller then keeps the plan and
// both sets of files.
func rollback(p *Plan) error {
	var errs []error
	keep := func(err error) {
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	// The swap goes part by part: the first one the plan does not call
	// swapped may be in place all the same, those after it never are
	next := 0
	for next < len(p.Parts) && (p.Parts[next].Swapped || p.Parts[next].Inside) {
		next++
	}
	for i := len(p.Parts) - 1; i >= 0; i-- {
		pt := p.Parts[i]
		if pt.Inside {
			// Nothing of it moved before the restore was committed
			keep(os.RemoveAll(pt.staged()))
			continue
		}
		old := pt.Target + oldSuffix
		created := !pt.HadTarget && (pt.Swapped || i == next && !present(pt.staged()))
		switch {
		case present(old):
			// The install's copy waits beside the backup's: it goes back
			keep(os.RemoveAll(pt.Target))
			keep(os.Rename(old, pt.Target))
			_ = hit("rolled back " + pt.Name)
		case created && !pt.Swapped && p.Revision == 0:
			// Up to 1.3.0 a rollback removed the staged copies as it went:
			// this may as well be the install's own, which the swap never
			// reached
			log.Printf("WARN: %s stays as it is: the interrupted restore does not say whether it is the backup's", pt.Target)
		case created:
			// Nothing was there before the swap, and the staged copy was
			// moved in (also when a crash came before the plan said so):
			// what is there is the backup's
			keep(os.RemoveAll(pt.Target))
		}
		for _, c := range pt.Companions {
			if present(c + oldSuffix) {
				keep(os.RemoveAll(c))
				keep(os.Rename(c+oldSuffix, c))
			}
		}
		syncDir(filepath.Dir(pt.Target))
	}
	return errors.Join(errs...)
}

// undo rolls a swap back and removes the plan, and answers cause. When
// the rollback cannot finish, it keeps the plan and both sets of files, so
// the next start tries again, and says so.
func undo(dataDir string, p *Plan, cause error) error {
	err := rollback(p)
	if err == nil {
		// The plan goes before the staged copies do: a rollback that runs
		// again without them would take the install's files for the backup's
		err = os.Rename(filepath.Join(restoreDir(dataDir), planFile), filepath.Join(restoreDir(dataDir), rolledBackFile))
	}
	if err != nil {
		// Not wrapping cause: the start must stop, not run on half the
		// files (ErrInterrupted lets it run)
		return fmt.Errorf("%v; rolling the restore back failed too (%w). The plan and both sets of files are kept: fix the cause and start the server again, which tries again", cause, err)
	}
	syncDir(restoreDir(dataDir))
	_ = hit("rolled back")
	forgetEnded(dataDir, p)
	cleanup(dataDir, p)
	return cause
}

// finishRollback removes the copies of a restore that was rolled back when
// the server stopped before they were gone, and returns its plan, nil for
// none.
func finishRollback(dataDir string) (*Plan, error) {
	p, err := readPlanFile(dataDir, rolledBackFile)
	if p != nil {
		forgetEnded(dataDir, p)
		cleanup(dataDir, p)
	}
	return p, err
}

// cleanup removes the copies a restore left and its folder, but the
// result of the last restore.
func cleanup(dataDir string, p *Plan) {
	for _, pt := range p.Parts {
		if !pt.Inside || !pt.keepOld {
			_ = os.RemoveAll(pt.staged())
		}
		_ = hit("cleaned " + pt.Name)
		if !pt.keepOld {
			_ = os.RemoveAll(pt.Target + oldSuffix)
		}
		for _, c := range pt.Companions {
			_ = os.RemoveAll(c + oldSuffix)
		}
	}
	dir := restoreDir(dataDir)
	_ = os.RemoveAll(filepath.Join(dir, stagedDirName))
	_ = os.Remove(filepath.Join(dir, planFile))
	_ = os.Remove(filepath.Join(dir, rolledBackFile))
}

func postgresCommitted(ctx context.Context, env Env, id string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	db, err := store.OpenPostgres(ctx, env.Config.Database.DSN)
	if err != nil {
		return false, err
	}
	defer db.Close()
	if _, err := db.Exec(ctx, `SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended(?, 0))`, restoreMarker(id)); err != nil {
		return false, err
	}
	return postgresRestored(ctx, db, id)
}

func readPlan(dataDir string) (*Plan, error) { return readPlanFile(dataDir, planFile) }

func readPlanFile(dataDir, name string) (*Plan, error) {
	raw, err := os.ReadFile(filepath.Join(restoreDir(dataDir), name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("the restore plan %s does not read: %w", filepath.Join(restoreDir(dataDir), name), err)
	}
	return &p, nil
}

func writePlan(dataDir string, p *Plan) error {
	if err := hit("write " + p.State + " plan"); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(restoreDir(dataDir), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(restoreDir(dataDir), planFile), raw)
}

// writeFileAtomic writes through a temporary file that is synced and
// renamed into place.
func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	syncDir(filepath.Dir(path))
	return nil
}

// present reports whether a file or a folder is there.
func present(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// copyTree copies a file or a folder with its regular files and modes.
func copyTree(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return copyFile(src, dst, info.Mode().Perm())
	}
	return filepath.WalkDir(src, func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, at)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		fi, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return makeFolder(to, fi.Mode().Perm())
		case d.Type().IsRegular():
			return copyFile(at, to, fi.Mode().Perm())
		}
		return nil
	})
}

// makeFolder makes a folder with the permissions perm. One made below a folder
// of the media folder hands Asterisk's group on to what is made in it (setgid).
// A chmod takes that away, and the native server's sandbox refuses to give it
// back, so there is none unless the permissions ask for it: callers would hear
// no restored greeting else.
func makeFolder(dir string, perm fs.FileMode) error {
	if err := os.MkdirAll(dir, perm|0o700); err != nil {
		return err
	}
	st, err := os.Stat(dir)
	if err != nil || st.Mode().Perm() == perm {
		return err
	}
	return os.Chmod(dir, perm)
}

// putRestoredEnv puts the backup's settings file beside the data, always
// 0600 whatever the backup's file list says: it holds the passwords and
// keys of the server it came from.
func putRestoredEnv(src, dataDir string) error {
	dst := filepath.Join(dataDir, RestoredEnvFile)
	tmp := dst + ".tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	// O_EXCL: a file or link someone put there in between is not written
	// through
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Chmod(0o600)
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func copyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, mode)
}
