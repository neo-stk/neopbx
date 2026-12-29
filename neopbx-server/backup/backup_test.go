package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
)

func init() { UseTestCost() }

const testPassphrase = "correct horse battery"

// install is a server's data on disk for a test: its folders, settings
// and open store.
type install struct {
	t   *testing.T
	env Env
	dir string
}

func (in *install) cfg() *config.Config { return in.env.Config }

// newInstall makes an install with its own folders, a secret, an ARI
// password and a migrated database: SQLite, or a fresh schema of the test
// PostgreSQL server.
func newInstall(t *testing.T, dialect string) *install {
	t.Helper()
	dsn := ""
	if dialect == "postgres" {
		dsn = migratedSchemaDSN(t)
	}
	return newInstallAt(t, dsn)
}

// newInstallAt is newInstall on the PostgreSQL database at dsn, on SQLite
// for "".
func newInstallAt(t *testing.T, dsn string) *install {
	t.Helper()
	dir := t.TempDir()
	vars := map[string]string{
		"NEOPBX_DATA_DIR":            filepath.Join(dir, "data"),
		"NEOPBX_ASTERISK_CONFIG_DIR": filepath.Join(dir, "etc"),
		"NEOPBX_POSTGRES_BIN_DIR":    os.Getenv("NEOPBX_TEST_POSTGRES_BIN_DIR"),
	}
	if dsn != "" {
		vars["NEOPBX_DATABASE_URL"] = dsn
	}
	cfg, err := config.Load(func(k string) string { return vars[k] }, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{cfg.DataDir, filepath.Join(cfg.AsteriskConfigDir, "custom")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := cfg.LoadSecret(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(cfg.DataDir, "ari-password"), randomHex(t))
	if dsn == "" {
		storetest.CopyMigrated(t, cfg.DatabasePath)
	}
	in := &install{t: t, dir: dir, env: Env{Config: cfg, Version: "1.2.3"}}
	in.open()
	return in
}

func (in *install) open() {
	in.t.Helper()
	db, err := store.Open(context.Background(), in.cfg().Database, in.cfg().DatabasePath)
	if err != nil {
		in.t.Fatal(err)
	}
	if _, err := db.Migrate(context.Background()); err != nil {
		in.t.Fatal(err)
	}
	in.env.Store = db
	in.t.Cleanup(func() { _ = db.Close() })
}

func (in *install) close() {
	_ = in.env.Store.Close()
	in.env.Store = nil
}

func (in *install) setConfig(key, value string) {
	in.t.Helper()
	if err := in.env.Store.SetConfig(context.Background(), key, value); err != nil {
		in.t.Fatal(err)
	}
}

func (in *install) config(key string) string {
	in.t.Helper()
	v, _, err := in.env.Store.GetConfig(context.Background(), key)
	if err != nil {
		in.t.Fatal(err)
	}
	return v
}

func (in *install) read(rel string) string {
	b, err := os.ReadFile(filepath.Join(in.dir, rel))
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

// freshSchemaDSN makes a schema on the test server and returns an address
// whose connections use it, for pgx and the client tools alike.
// The tests run in parallel, but at most four of them use the test
// PostgreSQL server at a time: each restores whole schemas, and more at once
// ran it out of lock memory on CI ("out of shared memory", SQLSTATE 53200).
// One restore alone holds over 3,000 locks, so four need a server started
// with -c max_locks_per_transaction=1024 as CI's is. A test takes its slot
// once, for all its schemas, and gives it back when it ends.
var (
	postgresSlots = make(chan struct{}, 4)
	postgresHeld  sync.Map
)

func postgresSlot(t *testing.T) {
	if _, held := postgresHeld.LoadOrStore(t, true); held {
		return
	}
	postgresSlots <- struct{}{}
	t.Cleanup(func() {
		postgresHeld.Delete(t)
		<-postgresSlots
	})
}

func freshSchemaDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv(storetest.PostgresEnv)
	if dsn == "" {
		t.Skipf("%s is not set", storetest.PostgresEnv)
	}
	postgresSlot(t)
	schema := "t_" + randomHex(t)[:12]
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		admin.Close()
	})
	return withSchema(t, dsn, schema)
}

// migratedSchemaDSN is freshSchemaDSN with every migration applied.
func migratedSchemaDSN(t *testing.T) string {
	t.Helper()
	if os.Getenv(storetest.PostgresEnv) != "" {
		postgresSlot(t)
	}
	dsn, schema := storetest.PostgresMigratedSchema(t)
	return withSchema(t, dsn, schema)
}

func withSchema(t *testing.T, dsn, schema string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("options", "-c search_path="+schema)
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20") // libpq reads %20, not +
	return u.String()
}

func randomHex(t *testing.T) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// eachDialect runs fn on SQLite and, with a test server, PostgreSQL.
func eachDialect(t *testing.T, fn func(t *testing.T, dialect string)) {
	for _, d := range []string{"sqlite", "postgres"} {
		t.Run(d, func(t *testing.T) { fn(t, d) })
	}
}

// restore runs a whole restore into in: stage, prepare, the store
// closed, apply, the store opened again.
func (in *install) restore(path string, o StageOptions) (*Result, error) {
	in.t.Helper()
	ctx := context.Background()
	s, err := Stage(ctx, in.env, path, o)
	if err != nil {
		return nil, err
	}
	if _, err := Prepare(ctx, in.env, s, "", Request{}); err != nil {
		return nil, err
	}
	in.close()
	res, err := Apply(ctx, in.env)
	in.open()
	return res, err
}

func TestARestoreBringsBackTheDatabaseKeysAndFiles(t *testing.T) {
	t.Parallel()
	eachDialect(t, func(t *testing.T, dialect string) {
		ctx := context.Background()
		a := newInstall(t, dialect)
		a.setConfig("timezone", "Europe/Berlin")
		writeFile(t, filepath.Join(a.dir, "etc/custom/extra.conf"), "; local addition\n")
		writeFile(t, filepath.Join(a.dir, "data/certs/acme/key.pem"), "a key")
		info, err := Create(ctx, a.env, CreateOptions{Name: "Before the move", Passphrase: testPassphrase})
		if err != nil {
			t.Fatal(err)
		}
		m := info.Manifest
		if !m.Encrypted || m.Payload.File != payloadEncrypted || m.Name != "Before the move" || m.Kind != KindManual {
			t.Fatalf("manifest %+v", m)
		}
		for _, g := range []string{ContentDatabase, ContentKeys, "asterisk_custom"} {
			if !m.Has(g) {
				t.Errorf("the backup lacks %s: %v", g, m.Contents)
			}
		}

		b := newInstall(t, dialect)
		b.setConfig("timezone", "UTC")
		writeFile(t, filepath.Join(b.dir, "etc/custom/other.conf"), "; b's own\n")
		bARI := b.read("data/ari-password")
		res, err := b.restore(info.Path, StageOptions{Passphrase: testPassphrase})
		if err != nil {
			t.Fatal(err)
		}
		if res.Backup.ID != m.ID {
			t.Errorf("result %+v", res)
		}
		if got := b.config("timezone"); got != "Europe/Berlin" {
			t.Errorf("timezone after the restore = %q, want the backup's", got)
		}
		if got, want := b.read("data/secret"), a.read("data/secret"); got != want {
			t.Errorf("the secret was not restored")
		}
		if got := b.read("data/ari-password"); got != bARI {
			t.Errorf("the install's ARI password was replaced")
		}
		if got := b.read("data/certs/acme/key.pem"); got != "a key" {
			t.Errorf("certificate key = %q", got)
		}
		if got := b.read("etc/custom/extra.conf"); got != "; local addition\n" {
			t.Errorf("custom/extra.conf = %q", got)
		}
		if got := b.read("etc/custom/other.conf"); got != "<missing>" {
			t.Errorf("custom/ still has the install's own file: %q", got)
		}
		if _, err := os.Stat(filepath.Join(b.dir, "data", restoreDirName, planFile)); !os.IsNotExist(err) {
			t.Errorf("the plan is still there: %v", err)
		}
		leftovers, _ := filepath.Glob(filepath.Join(b.dir, "*", "*"+oldSuffix))
		more, _ := filepath.Glob(filepath.Join(b.dir, "*", "*", "*"+stagedSuffix))
		if len(leftovers)+len(more) > 0 {
			t.Errorf("copies left behind: %v %v", leftovers, more)
		}
		if a := LastResult(b.cfg().DataDir); a == nil || a.Backup.ID != m.ID {
			t.Errorf("the last result is %+v", a)
		}
	})
}

func TestBackupProtectsExistingRecordingSpeechBeforeCopying(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{KindManual, KindScheduled, KindSafety} {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			in := newInstall(t, "sqlite")
			const now = "2026-12-05T08:00:00.000Z"
			if _, err := in.env.Store.Exec(ctx, `INSERT INTO recordings
				(id, call_id, reason, started_at, created_at, state, encrypted, transcript)
				VALUES ('legacy', 'call', 'rule', ?, ?, 'ready', 1, 'invoice requested')`, now, now); err != nil {
				t.Fatal(err)
			}
			if _, err := in.env.Store.Exec(ctx, `INSERT INTO speech_results
				(recording_id, segments, summary, created_at, updated_at)
				VALUES ('legacy', '[{"text":"invoice"}]', 'send invoice', ?, ?)`, now, now); err != nil {
				t.Fatal(err)
			}
			in.close()
			in.open()
			info, err := Create(ctx, in.env, CreateOptions{Kind: kind})
			if err != nil {
				t.Fatal(err)
			}
			staged, err := Stage(ctx, in.env, info.Path, StageOptions{})
			if err != nil {
				t.Fatal(err)
			}
			db, err := store.Open(ctx, in.cfg().Database, filepath.Join(staged.Dir, sqliteFile))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var text, segments, summary string
			if err := db.QueryRow(ctx, `SELECT r.transcript, s.segments, s.summary FROM recordings r
				JOIN speech_results s ON s.recording_id = r.id WHERE r.id = 'legacy'`).Scan(&text, &segments, &summary); err != nil {
				t.Fatal(err)
			}
			key, err := storage.NewSpeechKey(installSecret(in.env))
			if err != nil {
				t.Fatal(err)
			}
			for field, value := range map[string]string{"transcript": text, "segments": segments, "summary": summary} {
				plain, err := key.OpenSpeech("legacy", field, value)
				if err != nil || !strings.Contains(plain, "invoice") || strings.Contains(value, "invoice") {
					t.Errorf("%s is missing, unreadable or plain in the staged database: %v", field, err)
				}
			}
		})
	}
}

// A database from before the speech results table (a backup can be made
// of one only by hand or in a test) has no pass to run: the backup goes
// through while it holds no plain transcript of an encrypted recording,
// and is refused, with nothing marked as done, while it does.
func TestBackupOfADatabaseFromBeforeSpeechResults(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	in := newInstall(t, "sqlite")
	if _, err := in.env.Store.Exec(ctx, `DROP TABLE speech_results`); err != nil {
		t.Fatal(err)
	}
	const now = "2026-12-05T08:00:00.000Z"
	insert := func(id string, encrypted int, transcript string) {
		t.Helper()
		if _, err := in.env.Store.Exec(ctx, `INSERT INTO recordings
			(id, call_id, reason, started_at, created_at, state, encrypted, transcript)
			VALUES (?, 'call', 'rule', ?, ?, 'ready', ?, ?)`, id, now, now, encrypted, transcript); err != nil {
			t.Fatal(err)
		}
	}
	insert("plain", 0, "invoice requested")
	insert("silent", 1, "")
	if _, err := Create(ctx, in.env, CreateOptions{}); err != nil {
		t.Fatalf("a database without transcripts of encrypted recordings: %v", err)
	}
	insert("legacy", 1, "invoice requested")
	if _, err := Create(ctx, in.env, CreateOptions{}); !errors.Is(err, errSpeechNeedsUpgrade) {
		t.Fatalf("a plain transcript of an encrypted recording went into the backup: %v", err)
	}
	if progress, err := storage.ReadProgress(ctx, in.env.Store); err != nil || progress != "" {
		t.Errorf("the pass is marked %q on a schema it cannot run on: %v", progress, err)
	}
}

func TestABackupWithoutPassphraseHoldsNoKeys(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	writeFile(t, filepath.Join(a.dir, "data/certs/acme/key.pem"), "a key")
	info, err := Create(ctx, a.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m := info.Manifest
	if m.Encrypted || m.Has(ContentKeys) {
		t.Fatalf("contents %v, encrypted %v", m.Contents, m.Encrypted)
	}
	found := false
	for _, l := range m.LeftOut {
		if l.Group == ContentKeys && l.Reason == "passphrase" {
			found = true
		}
	}
	if !found {
		t.Errorf("left out %+v does not name the keys", m.LeftOut)
	}
	names := payloadNames(t, info.Path)
	for _, n := range names {
		if strings.HasPrefix(n, "keys/") {
			t.Errorf("the payload holds %s", n)
		}
	}

	// On the same server it restores; on another one it needs the old
	// secret.
	if _, err := a.restore(info.Path, StageOptions{}); err != nil {
		t.Fatalf("restore on the same server: %v", err)
	}
	b := newInstall(t, "sqlite")
	if _, err := Stage(ctx, b.env, info.Path, StageOptions{}); !errors.Is(err, ErrSecret) {
		t.Fatalf("restore on another server: %v, want ErrSecret", err)
	}
	if _, err := b.restore(info.Path, StageOptions{Secret: a.read("data/secret")}); err != nil {
		t.Fatalf("restore with the old secret: %v", err)
	}
	if b.read("data/secret") != a.read("data/secret") {
		t.Errorf("the given secret was not written")
	}
}

// Root opens a backup file that only it may read, then gives its rights up:
// the path does not open any more.
func TestRestoreFromAnOpenFile(t *testing.T) {
	t.Parallel()
	in := newInstall(t, "sqlite")
	info, err := Create(context.Background(), in.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(info.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := os.Remove(info.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := in.restore(info.Path, StageOptions{Passphrase: testPassphrase, File: f}); err != nil {
		t.Fatal(err)
	}
}

// extractPath is extract of an unencrypted backup by its path.
func extractPath(path, dir string) (*Manifest, []FileEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	return extract(f, "", dir)
}

// payloadNames lists the entries of an unencrypted backup's payload.
func payloadNames(t *testing.T, path string) []string {
	t.Helper()
	dir := t.TempDir()
	_, list, err := extractPath(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range list {
		out = append(out, e.Path)
	}
	return out
}

func TestRestoreRefusesAWrongPassphraseADamagedFileAndANewerVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	info, err := Create(ctx, a.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, "sqlite")
	b.setConfig("timezone", "UTC")

	if _, err := Stage(ctx, b.env, info.Path, StageOptions{Passphrase: "another passphrase"}); !errors.Is(err, ErrPassphrase) {
		t.Errorf("wrong passphrase: %v", err)
	}
	if _, err := Stage(ctx, b.env, info.Path, StageOptions{}); !errors.Is(err, ErrPassphrase) {
		t.Errorf("no passphrase: %v", err)
	}

	damaged := filepath.Join(t.TempDir(), "damaged.tar")
	raw, _ := os.ReadFile(info.Path)
	raw[len(raw)-2048] ^= 0x40 // inside the payload
	writeFile(t, damaged, string(raw))
	if _, err := Stage(ctx, b.env, damaged, StageOptions{Passphrase: testPassphrase}); !errors.Is(err, ErrCorrupt) {
		t.Errorf("damaged file: %v", err)
	}
	cut := filepath.Join(t.TempDir(), "cut.tar")
	writeFile(t, cut, string(raw[:len(raw)/2]))
	if _, err := Stage(ctx, b.env, cut, StageOptions{Passphrase: testPassphrase}); !errors.Is(err, ErrCorrupt) {
		t.Errorf("cut file: %v", err)
	}
	notBackup := filepath.Join(t.TempDir(), "notes.tar")
	writeFile(t, notBackup, "hello")
	if _, err := Stage(ctx, b.env, notBackup, StageOptions{}); !errors.Is(err, ErrNotBackup) {
		t.Errorf("not a backup: %v", err)
	}

	newer := rewriteManifest(t, info.Path, func(m *Manifest) { m.SchemaVersion += 50 })
	if _, err := Stage(ctx, b.env, newer, StageOptions{Passphrase: testPassphrase}); !errors.Is(err, ErrNewer) {
		t.Errorf("newer schema: %v", err)
	}
	newerProduct := rewriteManifest(t, info.Path, func(m *Manifest) { m.ProductVersion = "1.3.0" })
	if _, err := Stage(ctx, b.env, newerProduct, StageOptions{Passphrase: testPassphrase}); !errors.Is(err, ErrNewer) {
		t.Errorf("newer product: %v", err)
	}
	pg := rewriteManifest(t, info.Path, func(m *Manifest) { m.Database.Dialect = "postgres"; m.Database.File = postgresFile })
	if _, err := Stage(ctx, b.env, pg, StageOptions{Passphrase: testPassphrase}); !errors.Is(err, ErrDialect) {
		t.Errorf("other database kind: %v", err)
	}
	if got := b.config("timezone"); got != "UTC" {
		t.Errorf("a refused restore changed the install: timezone %q", got)
	}
	if entries, _ := os.ReadDir(filepath.Join(b.cfg().DataDir, restoreDirName, stagedDirName)); len(entries) > 0 {
		t.Errorf("a refused restore left files: %v", entries)
	}
}

// rewriteManifest copies a backup with a changed manifest.
func rewriteManifest(t *testing.T, path string, change func(m *Manifest)) string {
	t.Helper()
	m, err := ReadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	change(m)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tr := tar.NewReader(f)
	if _, err := tr.Next(); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Next(); err != nil {
		t.Fatal(err)
	}
	payload := filepath.Join(t.TempDir(), "payload")
	out, _ := os.Create(payload)
	if _, err := io.Copy(out, tr); err != nil {
		t.Fatal(err)
	}
	out.Close()
	dst := filepath.Join(t.TempDir(), FileName(m.ID))
	if err := archiveAt(dst, m, payload); err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestAnInterruptedRestoreLeavesTheInstallAsItWas(t *testing.T) {
	eachDialect(t, func(t *testing.T, dialect string) {
		ctx := context.Background()
		a := newInstall(t, dialect)
		a.setConfig("timezone", "Europe/Berlin")
		writeFile(t, filepath.Join(a.dir, "etc/custom/extra.conf"), "from a\n")
		info, err := Create(ctx, a.env, CreateOptions{Passphrase: testPassphrase})
		if err != nil {
			t.Fatal(err)
		}

		b := newInstall(t, dialect)
		b.setConfig("timezone", "UTC")
		writeFile(t, filepath.Join(b.dir, "etc/custom/extra.conf"), "from b\n")
		secretB := b.read("data/secret")

		// A crash in the middle of the swap: the secret is swapped, the
		// custom folder is not.
		s, err := Stage(ctx, b.env, info.Path, StageOptions{Passphrase: testPassphrase})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Prepare(ctx, b.env, s, "", Request{}); err != nil {
			t.Fatal(err)
		}
		b.close()
		failpoint = func(step string) error {
			if step == "swap asterisk_custom" {
				panic("crash")
			}
			return nil
		}
		func() {
			defer func() { _ = recover() }()
			_, _ = Apply(ctx, b.env)
		}()
		failpoint = nil
		if b.read("data/secret") == secretB {
			t.Fatal("the test did not stop after the secret was swapped")
		}
		// The next start rolls it back
		if _, err := Apply(ctx, b.env); !errors.Is(err, ErrInterrupted) {
			t.Fatalf("apply after the crash: %v", err)
		}
		b.open()
		if b.read("data/secret") != secretB || b.read("etc/custom/extra.conf") != "from b\n" || b.config("timezone") != "UTC" {
			t.Errorf("after the rollback: secret %v, custom %q, timezone %q",
				b.read("data/secret") == secretB, b.read("etc/custom/extra.conf"), b.config("timezone"))
		}
		if p, _ := Pending(b.cfg().DataDir); p != nil {
			t.Errorf("a plan is left: %+v", p)
		}

		// An error in the middle rolls back at once.
		s, err = Stage(ctx, b.env, info.Path, StageOptions{Passphrase: testPassphrase})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Prepare(ctx, b.env, s, "", Request{}); err != nil {
			t.Fatal(err)
		}
		b.close()
		boom := errors.New("disk full")
		failpoint = func(step string) error {
			if step == "swap asterisk_custom" || step == "before database" {
				return boom
			}
			return nil
		}
		_, err = Apply(ctx, b.env)
		failpoint = nil
		if !errors.Is(err, boom) {
			t.Fatalf("apply = %v", err)
		}
		b.open()
		if b.read("data/secret") != secretB || b.read("etc/custom/extra.conf") != "from b\n" || b.config("timezone") != "UTC" {
			t.Errorf("after the failed swap the install changed")
		}
	})
}

func TestARestoreInterruptedAfterThePostgresCommitIsFinished(t *testing.T) {
	ctx := context.Background()
	a := newInstall(t, "postgres")
	a.setConfig("timezone", "Europe/Berlin")
	writeFile(t, filepath.Join(a.dir, "etc/custom/extra.conf"), "from a\n")
	info, err := Create(ctx, a.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, "postgres")
	s, err := Stage(ctx, b.env, info.Path, StageOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(ctx, b.env, s, "", Request{}); err != nil {
		t.Fatal(err)
	}
	b.close()
	failpoint = func(step string) error {
		if step == "after database" {
			panic("crash")
		}
		return nil
	}
	func() {
		defer func() { _ = recover() }()
		_, _ = Apply(ctx, b.env)
	}()
	failpoint = nil
	res, err := Apply(ctx, b.env)
	if err != nil || res == nil {
		t.Fatalf("apply after the crash: %v %v", res, err)
	}
	b.open()
	if b.config("timezone") != "Europe/Berlin" || b.read("etc/custom/extra.conf") != "from a\n" || b.read("data/secret") != a.read("data/secret") {
		t.Errorf("the restore was not finished")
	}
}

func TestAPsqlCommandInADumpIsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := newInstall(t, "postgres")
	a.setConfig("timezone", "Europe/Berlin")
	info, err := Create(ctx, a.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, "postgres")
	b.setConfig("timezone", "UTC")
	for name, cmd := range map[string]string{
		"a line":        "\\! true\n",
		"inside a line": "SELECT 1 \\! true\n",
	} {
		evil := rewritePayload(t, info.Path, func(dir string) {
			dump := filepath.Join(dir, filepath.FromSlash(postgresFile))
			raw, err := os.ReadFile(dump)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dump, append(raw, []byte(cmd)...), 0o600); err != nil {
				t.Fatal(err)
			}
		})
		res, err := b.restore(evil, StageOptions{Secret: a.read("data/secret")})
		if err == nil || res != nil {
			t.Errorf("%s: a dump with a psql command was restored", name)
		}
		if got := b.config("timezone"); got != "UTC" {
			t.Errorf("%s: the refused restore changed the install: timezone %q", name, got)
		}
	}
	// The same dump without the command restores
	if _, err := b.restore(info.Path, StageOptions{Secret: a.read("data/secret")}); err != nil {
		t.Fatalf("the clean dump: %v", err)
	}
	if got := b.config("timezone"); got != "Europe/Berlin" {
		t.Errorf("timezone after the restore %q", got)
	}
}

// archiveAt writes the archive of a payload to dst.
func archiveAt(dst string, m *Manifest, payloadPath string) error {
	payload, err := os.Open(payloadPath)
	if err != nil {
		return err
	}
	defer payload.Close()
	f, err := os.OpenFile(dst, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	return writeArchive(f, m, payload)
}

// rewritePayload copies an unencrypted backup with its payload changed by
// change, the checksums made to fit, as someone who crafts a file would.
func rewritePayload(t *testing.T, path string, change func(dir string)) string {
	t.Helper()
	m, err := ReadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, _, err := extractPath(path, dir); err != nil {
		t.Fatal(err)
	}
	change(dir)
	payload := filepath.Join(t.TempDir(), payloadPlain)
	file, err := os.OpenFile(payload, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	pw, err := newPayloadWriter(context.Background(), file, "", m.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := pw.addTree("database", filepath.Join(dir, "database"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "files")); err == nil {
		if err := pw.addTree("files", filepath.Join(dir, "files"), 0); err != nil {
			t.Fatal(err)
		}
	}
	blob, err := pw.close()
	if err != nil {
		t.Fatal(err)
	}
	blob.File = payloadPlain
	m.Payload = blob
	dst := filepath.Join(t.TempDir(), FileName(m.ID))
	if err := archiveAt(dst, m, payload); err != nil {
		t.Fatal(err)
	}
	return dst
}

// A crafted payload whose entries point outside the restore folder, or
// are links, is refused before anything lands outside it.
func TestAPayloadThatLeavesItsFolderIsRefused(t *testing.T) {
	t.Parallel()
	cases := map[string]tar.Header{
		"a parent path":    {Name: "files/../../escaped", Typeflag: tar.TypeReg, Size: 2, Mode: 0o600},
		"an absolute path": {Name: "/tmp/escaped", Typeflag: tar.TypeReg, Size: 2, Mode: 0o600},
		"another folder":   {Name: "elsewhere/escaped", Typeflag: tar.TypeReg, Size: 2, Mode: 0o600},
		"a link":           {Name: "files/asterisk_custom/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd", Mode: 0o777},
	}
	for name, hdr := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			payload := filepath.Join(root, payloadPlain)
			f, err := os.Create(payload)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.New()
			gz := gzip.NewWriter(io.MultiWriter(f, sum))
			tw := tar.NewWriter(gz)
			// Right but for the path, so that nothing else refuses it
			at := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
			h := hdr
			h.ModTime = at
			if err := tw.WriteHeader(&h); err != nil {
				t.Fatal(err)
			}
			if h.Typeflag == tar.TypeReg {
				_, _ = tw.Write([]byte("x\n"))
			}
			list := []byte(`[{"path":"` + h.Name + `","size_bytes":2,"sha256":"","mode":384}]`)
			_ = tw.WriteHeader(&tar.Header{Name: filesFile, Typeflag: tar.TypeReg, Size: int64(len(list)), Mode: 0o600, ModTime: at})
			_, _ = tw.Write(list)
			_ = tw.Close()
			_ = gz.Close()
			info, _ := f.Stat()
			f.Close()
			m := &Manifest{Format: Format, FormatVersion: FormatVersion, ID: "neopbx-20261205-120000-manual-abcdef", Kind: KindManual,
				CreatedAt: at, SchemaVersion: 1, FilesBytes: 2,
				Database: Database{Dialect: "sqlite", File: sqliteFile},
				Payload:  Blob{File: payloadPlain, SizeBytes: info.Size(), SHA256: hex.EncodeToString(sum.Sum(nil))}}
			archive := filepath.Join(root, FileName(m.ID))
			if err := archiveAt(archive, m, payload); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "a", "b", "staged")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if _, _, err := extractPath(archive, dir); !errors.Is(err, ErrCorrupt) {
				t.Errorf("extract = %v, want ErrCorrupt", err)
			}
			for _, p := range []string{filepath.Join(root, "a", "b", "escaped"), filepath.Join(dir, "elsewhere"), filepath.Join(dir, "files", "asterisk_custom", "link")} {
				if _, err := os.Lstat(p); err == nil {
					t.Errorf("%s was written", p)
				}
			}
		})
	}
}

func TestBackupsAreListedNewestFirstAndRetentionPicksTheOldOnes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	at := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	a.env.Now = func() time.Time { return at }
	var ids []string
	for i := range 4 {
		at = at.Add(24 * time.Hour)
		kind := KindScheduled
		if i == 1 {
			kind = KindManual
		}
		info, err := Create(ctx, a.env, CreateOptions{Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, info.Manifest.ID)
	}
	list, err := List(a.cfg().BackupDir)
	if err != nil || len(list) != 4 {
		t.Fatalf("list: %d %v", len(list), err)
	}
	if list[0].Manifest.ID != ids[3] || list[3].Manifest.ID != ids[0] {
		t.Errorf("order %v", []string{list[0].Manifest.ID, list[3].Manifest.ID})
	}
	gone := Expired(list, KindScheduled, 2, 0, at)
	if len(gone) != 1 || gone[0].Manifest.ID != ids[0] {
		t.Errorf("keep 2: %v", gone)
	}
	gone = Expired(list, KindScheduled, 0, 36*time.Hour, at)
	if len(gone) != 1 || gone[0].Manifest.ID != ids[0] {
		t.Errorf("keep 36 hours: %d", len(gone))
	}
	if err := Delete(a.cfg().BackupDir, ids[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := Get(a.cfg().BackupDir, ids[1]); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted backup: %v", err)
	}
	if _, err := Get(a.cfg().BackupDir, "../secret"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a path as id: %v", err)
	}
}

func TestAnUploadIsCheckedAndKeptUnderItsID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	info, err := Create(ctx, a.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, "sqlite")
	f, _ := os.Open(info.Path)
	got, err := Import(b.cfg().BackupDir, f, 1<<30)
	f.Close()
	if err != nil || got.Manifest.ID != info.Manifest.ID {
		t.Fatalf("import: %v %v", got, err)
	}
	f, _ = os.Open(info.Path)
	if _, err := Import(b.cfg().BackupDir, f, 100); !errors.Is(err, ErrTooLarge) {
		t.Errorf("over the limit: %v", err)
	}
	f.Close()
	if _, err := Import(b.cfg().BackupDir, strings.NewReader("not a backup"), 1<<20); !errors.Is(err, ErrNotBackup) {
		t.Errorf("not a backup: %v", err)
	}
	entries, _ := os.ReadDir(b.cfg().BackupDir)
	if len(entries) != 1 {
		t.Errorf("the folder holds %d files", len(entries))
	}
}

func TestLeavingOutAGroupOnlyWorksForOptionalOnes(t *testing.T) {
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	Register(Item{Name: "recordings_test", Group: "recordings", Dir: true, Optional: true,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, "recordings") }})
	t.Cleanup(func() { unregister("recordings_test") })
	writeFile(t, filepath.Join(a.dir, "data/recordings/call-1.wav"), strings.Repeat("x", 5000))

	if _, err := Create(ctx, a.env, CreateOptions{LeaveOut: []string{ContentDatabase}}); !errors.Is(err, ErrLeaveOut) {
		t.Errorf("leave out the database: %v", err)
	}
	with, err := Create(ctx, a.env, CreateOptions{})
	if err != nil || !with.Manifest.Has("recordings") {
		t.Fatalf("with recordings: %v %v", with.Manifest.Contents, err)
	}
	without, err := Create(ctx, a.env, CreateOptions{LeaveOut: []string{"recordings"}})
	if err != nil || without.Manifest.Has("recordings") {
		t.Fatalf("without recordings: %v %v", without.Manifest.Contents, err)
	}
	if without.Manifest.FilesBytes >= with.Manifest.FilesBytes {
		t.Errorf("leaving the recordings out saved nothing: %d and %d", without.Manifest.FilesBytes, with.Manifest.FilesBytes)
	}
	var sizes = map[string]GroupSize{}
	for _, g := range Sizes(a.cfg()) {
		sizes[g.Group] = g
	}
	if g := sizes["recordings"]; !g.Optional || g.SizeBytes != 5000 {
		t.Errorf("recordings size %+v", g)
	}
}

// The VM image's backups before an update stay the newest few, whatever
// else the folder holds (#840).
func TestOnlyTheNewestBackupsOfANameStay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	at := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	a.env.Now = func() time.Time { return at }
	made := map[string]string{}
	for i, name := range []string{"before-update-from-1.0.0", "mine", "before-update-from-1.1.0", "before-update-from-1.2.0", "", "before-update-from-1.3.0"} {
		at = at.Add(time.Hour)
		info, err := Create(ctx, a.env, CreateOptions{Kind: KindManual, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		made[info.Manifest.ID] = fmt.Sprintf("%d %s", i, name)
	}
	gone, err := KeepNamed(a.cfg().BackupDir, "before-update-from-", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(gone) != 1 || made[gone[0]] != "0 before-update-from-1.0.0" {
		t.Errorf("removed %v, want the oldest before an update only", gone)
	}
	list, err := List(a.cfg().BackupDir)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, in := range list {
		left = append(left, made[in.Manifest.ID])
	}
	if want := "5 before-update-from-1.3.0, 4 , 3 before-update-from-1.2.0, 2 before-update-from-1.1.0, 1 mine"; strings.Join(left, ", ") != want {
		t.Errorf("left %q, want %q", strings.Join(left, ", "), want)
	}
}

// The settings file a restore puts beside is always 0600, whatever was
// there before, and a later restore without one removes it (review 85).
func TestTheRestoredSettingsFileIsPrivateAndBelongsToItsRestore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	own := filepath.Join(t.TempDir(), "neopbx.env")
	writeFile(t, own, "NEOPBX_PORT=4000\n")
	a.env.Config.EnvFile = own
	withSettings, err := Create(ctx, a.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	a.env.Config.EnvFile = ""
	withoutSettings, err := Create(ctx, a.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}

	b := newInstall(t, "sqlite")
	restored := filepath.Join(b.env.Config.DataDir, RestoredEnvFile)
	// A file left from an interrupted restore, readable by all
	writeFile(t, restored+".tmp", "old\n")
	if err := os.Chmod(restored+".tmp", 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := b.restore(withSettings.Path, StageOptions{Passphrase: testPassphrase}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(restored)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the restored settings file: %v %v", info, err)
	}
	// A restore that fails, and one staged but never prepared, leave the
	// file of the restore that finished
	if _, err := b.restore(withoutSettings.Path, StageOptions{Passphrase: "not the passphrase"}); err == nil {
		t.Fatal("a restore with the wrong passphrase went through")
	}
	if _, err := Stage(ctx, b.env, withoutSettings.Path, StageOptions{Passphrase: testPassphrase}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(restored); err != nil {
		t.Errorf("a failed or only staged restore took the earlier settings file: %v", err)
	}
	if _, err := b.restore(withoutSettings.Path, StageOptions{Passphrase: testPassphrase}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(restored); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a restore without a settings file left the earlier one: %v", err)
	}
}

// A backup whose file list gives the settings file 0644 still puts it
// beside the data as 0600 (review 87 of #2268).
func TestTheRestoredSettingsFileIsAlways0600(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	own := filepath.Join(t.TempDir(), "neopbx.env")
	writeFile(t, own, "NEOPBX_PORT=4000\n")
	a.env.Config.EnvFile = own
	bk, err := Create(ctx, a.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, "sqlite")
	s, err := Stage(ctx, b.env, bk.Path, StageOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	// Extraction gives each file the mode the backup's file list names:
	// this is the file as a list saying 0644 leaves it
	staged := filepath.Join(s.Dir, "settings", "neopbx.env")
	if err := os.Chmod(staged, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(ctx, b.env, s, "", Request{}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(b.env.Config.DataDir, RestoredEnvFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the restored settings file: %v %v", info, err)
	}
}

// A leftover .tmp that cannot be removed stops the restore with that
// error instead of being written through.
func TestALeftoverTmpThatStaysStopsTheSettingsFile(t *testing.T) {
	t.Parallel()
	src := filepath.Join(t.TempDir(), "neopbx.env")
	writeFile(t, src, "NEOPBX_PORT=4000\n")
	data := t.TempDir()
	writeFile(t, filepath.Join(data, RestoredEnvFile+".tmp", "inside"), "x\n")
	err := putRestoredEnv(src, data)
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Op != "remove" {
		t.Fatalf("putRestoredEnv with a .tmp folder in the way: %v", err)
	}
}

// A server that gets its settings another way (the Docker install's .env,
// mounted read-only) names the file NEOPBX_SETTINGS_FILE; a backup with a
// passphrase holds it and a restore puts it beside the data. NEOPBX_ENV_FILE
// wins when both are set (#254).
func TestABackupHoldsTheSettingsFileTheServerNamesForBackups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	settings := filepath.Join(t.TempDir(), "docker.env")
	writeFile(t, settings, "NEOPBX_PORT=3376\nSERVER_TAG=dev\n")
	a.env.Config.SettingsFile = settings
	info, err := Create(ctx, a.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	if !info.Manifest.Has(ContentSettings) {
		t.Fatalf("the backup lacks the settings file: %v, left out %+v", info.Manifest.Contents, info.Manifest.LeftOut)
	}
	b := newInstall(t, "sqlite")
	if _, err := b.restore(info.Path, StageOptions{Passphrase: testPassphrase}); err != nil {
		t.Fatal(err)
	}
	if got := b.read("data/" + RestoredEnvFile); got != "NEOPBX_PORT=3376\nSERVER_TAG=dev\n" {
		t.Errorf("the restored settings file: %q", got)
	}

	own := filepath.Join(t.TempDir(), "neopbx.env")
	writeFile(t, own, "NEOPBX_PORT=4000\n")
	a.env.Config.EnvFile = own
	info, err = Create(ctx, a.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	c := newInstall(t, "sqlite")
	if _, err := c.restore(info.Path, StageOptions{Passphrase: testPassphrase}); err != nil {
		t.Fatal(err)
	}
	if got := c.read("data/" + RestoredEnvFile); got != "NEOPBX_PORT=4000\n" {
		t.Errorf("NEOPBX_ENV_FILE does not win: %q", got)
	}
}

// The settings file a server names only for its backups never fails a
// backup: without a passphrase it is not even read, and when it does not
// read it is left out as unreadable, the rest of the backup made (#254).
// Sizes lists it, so the backup sheet names it.
func TestAnUnreadableSettingsFileIsLeftOutNotFatal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	settings := filepath.Join(t.TempDir(), "docker.env")
	writeFile(t, settings, "X=1\n")
	a.env.Config.SettingsFile = settings
	listed := false
	for _, g := range Sizes(a.env.Config) {
		listed = listed || g.Group == ContentSettings
	}
	if !listed {
		t.Errorf("Sizes does not list the settings file: %+v", Sizes(a.env.Config))
	}
	if err := os.Chmod(settings, 0); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(settings); err == nil {
		f.Close()
		t.Skip("the file still reads (root)")
	}
	reason := func(m *Manifest) string {
		for _, l := range m.LeftOut {
			if l.Group == ContentSettings {
				return l.Reason
			}
		}
		return ""
	}
	for _, pass := range []string{"", testPassphrase} {
		info, err := Create(ctx, a.env, CreateOptions{Passphrase: pass})
		if err != nil {
			t.Fatalf("passphrase %q: the backup failed: %v", pass, err)
		}
		want := "unreadable"
		if pass == "" {
			want = "passphrase"
		}
		if got := reason(info.Manifest); got != want || info.Manifest.Has(ContentSettings) || !info.Manifest.Has(ContentDatabase) {
			t.Errorf("passphrase %q: left out %q (want %q), contents %v", pass, got, want, info.Manifest.Contents)
		}
	}
}

// A restore stopped while it checks the staged database (the server
// stopping) is not a damaged backup.
func TestAStoppedStageDoesNotCallTheBackupDamaged(t *testing.T) {
	t.Parallel()
	a := newInstall(t, "sqlite")
	info, err := Create(context.Background(), a.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, "sqlite")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Stage(ctx, b.env, info.Path, StageOptions{Passphrase: testPassphrase})
	if errors.Is(err, ErrCorrupt) || !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped stage: %v", err)
	}
}

// hookWriter runs do once, when what is written names a file.
type hookWriter struct {
	name string
	do   func()
}

func (w *hookWriter) Write(p []byte) (int, error) {
	if w.do != nil && strings.Contains(string(p), w.name) {
		do := w.do
		w.do = nil
		do()
	}
	return len(p), nil
}

// What somebody deletes while a backup runs is not in it, and the backup goes
// on; a folder that is another one by then, such as the empty mount point of a
// drive that went away, fails it (#2911).
func TestFilesDeletedDuringABackupDoNotFailIt(t *testing.T) {
	for _, away := range []bool{false, true} {
		dir := filepath.Join(t.TempDir(), "sounds")
		for _, f := range []string{"a.wav", "b.wav", "c/d.wav", "e.wav"} {
			writeFile(t, filepath.Join(dir, f), "tone")
		}
		p := &payloadWriter{tw: tar.NewWriter(&hookWriter{name: "a.wav", do: func() {
			if away {
				if err := errors.Join(os.Rename(dir, dir+"-away"), os.Mkdir(dir, 0o700)); err != nil {
					t.Error(err)
				}
				return
			}
			if err := errors.Join(os.Remove(filepath.Join(dir, "b.wav")), os.RemoveAll(filepath.Join(dir, "c"))); err != nil {
				t.Error(err)
			}
		}})}
		err := p.addTree("files/sounds", dir, 0)
		if away {
			if err == nil {
				t.Error("a folder that went away passed for deleted files")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range p.files {
			got = append(got, f.Path)
		}
		if want := []string{"files/sounds", "files/sounds/a.wav", "files/sounds/e.wav"}; !slices.Equal(got, want) {
			t.Errorf("the backup holds %v, want %v", got, want)
		}
	}
}
