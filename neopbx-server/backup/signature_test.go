package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
)

// Every field of the manifest is signed, also one that is added later.
func TestTheSignatureCoversTheWholeManifest(t *testing.T) {
	t.Parallel()
	const secret = "a secret of the test"
	full := func() *Manifest {
		return &Manifest{Contents: []string{"database"}, LeftOut: []LeftOut{{Group: "keys", Reason: "passphrase"}}}
	}
	want := signature(secret, full())
	var walk func(name string, get func(m *Manifest) reflect.Value)
	walk = func(name string, get func(m *Manifest) reflect.Value) {
		m := full()
		v := get(m)
		switch {
		case v.Type() == reflect.TypeFor[time.Time]():
			v.Set(reflect.ValueOf(time.Unix(1, 0)))
		case v.Kind() == reflect.Struct:
			for i := range v.NumField() {
				walk(name+"."+v.Type().Field(i).Name, func(m *Manifest) reflect.Value { return get(m).Field(i) })
			}
			return
		case v.Kind() == reflect.Slice:
			v.Set(v.Slice(0, 0))
		case v.Kind() == reflect.String:
			v.SetString("changed")
		case v.Kind() == reflect.Bool:
			v.SetBool(true)
		default:
			v.SetInt(7)
		}
		if got := signature(secret, m); (got == want) != (name == ".Signature") {
			t.Errorf("a changed %s: the signature is the same: %v", name, got == want)
		}
	}
	walk("", func(m *Manifest) reflect.Value { return reflect.ValueOf(m).Elem() })
	if signature("another secret", full()) == want {
		t.Error("another secret signs the same")
	}
}

// A passphrase protects what is in the payload, not the manifest beside
// it: an encrypted backup whose manifest was changed is refused, with its
// signature and without, also by a server that did not know its secret.
func TestAnEncryptedBackupWithAChangedManifestIsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	here, other := newInstall(t, "sqlite"), newInstall(t, "sqlite")
	writeFile(t, filepath.Join(other.dir, "etc/custom/extra.conf"), "from the other\n")
	made := other.made(testPassphrase)
	later := made.Manifest.CreatedAt.Add(24 * time.Hour)
	newer := func(m *Manifest) {
		m.ID, m.CreatedAt = newID(KindManual, later, m.ID[len(m.ID)-6:]), later
	}
	less := func(m *Manifest) { m.Contents = []string{ContentDatabase, ContentKeys} }
	for what, change := range map[string]func(m *Manifest){
		"a name nobody gave it":           func(m *Manifest) { m.Name = "Newest" },
		"a later time":                    newer,
		"a later time, no signature":      func(m *Manifest) { newer(m); m.Signature = "" },
		"parts left out":                  less,
		"parts left out and no signature": func(m *Manifest) { less(m); m.Signature = "" },
	} {
		if _, err := Stage(ctx, here.env, rewriteManifest(t, made.Path, change), StageOptions{Passphrase: testPassphrase}); !errors.Is(err, ErrCorrupt) {
			t.Errorf("%s: %v", what, err)
		}
	}
	// One from before the signatures still restores
	old := rewriteManifest(t, made.Path, func(m *Manifest) { m.Signature = "" })
	if _, err := Stage(ctx, here.env, old, StageOptions{Passphrase: testPassphrase}); err != nil {
		t.Errorf("without a signature: %v", err)
	}
	if _, err := ReadManifest(rewriteManifest(t, made.Path, func(m *Manifest) { m.CreatedAt = later })); !errors.Is(err, ErrNotBackup) {
		t.Errorf("an id of another time: %v", err)
	}
}

// The list says when the newest signed backup was made when an unsigned
// one is on the page, and a restore of an unsigned one keeps that it was,
// for the audit entry in the restored database.
func TestAnUnsignedBackupNamesTheSignedOnesAndIsWrittenDown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	here := newRemoteInstall(t)
	dir := t.TempDir()
	signed := here.made("")
	at := signed.Manifest.CreatedAt.Add(-24 * time.Hour)
	// A payload of that time, as an old server made it
	older := here.env
	older.Now = func() time.Time { return at }
	old, err := Create(ctx, older, CreateOptions{Dir: t.TempDir(), Name: "Before the update"})
	if err != nil {
		t.Fatal(err)
	}
	unsigned := rewriteManifest(t, old.Path, func(m *Manifest) { m.Signature = "" })
	put(t, dir, signed.Path, unsigned)
	id := here.target(target.Settings{Kind: target.KindFolder, Path: dir})
	for _, page := range [][2]int{{20, 0}, {1, 1}} {
		list, err := here.s.RemoteBackups(ctx, id, page[0], page[1])
		if err != nil || !list.NewestSigned.Equal(signed.Manifest.CreatedAt) {
			t.Errorf("page %v: newest signed %s %v, want %s", page, list.NewestSigned, err, signed.Manifest.CreatedAt)
		}
	}
	if _, err := here.s.StartRemoteRestore(ctx, RemoteRestoreRequest{TargetID: id, ID: old.Manifest.ID, Confirm: " Before the update "}, auditlog.Actor{Name: "olivia"}); err != nil {
		t.Fatal(err)
	}
	if op := here.ended(); op.State != "restarting" || !op.Unsigned {
		t.Fatalf("operation %+v", op)
	}
	<-here.restarts
	here.close()
	res, err := Apply(ctx, here.env)
	here.open()
	if err != nil || !res.Unsigned {
		t.Errorf("restored %+v %v", res, err)
	}
}

// A backup in the server's folder that nothing vouches for, such as one that
// was uploaded, needs its name typed too, and a wrong passphrase is refused
// at once, so it can be counted.
func TestAnUploadedBackupIsRefusedBeforeItStarts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	here := newRemoteInstall(t)
	dir := here.cfg().BackupDir
	made, err := Create(ctx, here.env, CreateOptions{Dir: t.TempDir(), Name: "Before the update"})
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, rewriteManifest(t, made.Path, func(m *Manifest) { m.Signature = "" }))
	id := made.Manifest.ID
	for _, typed := range []string{"", "before the update", id} {
		if _, err := here.s.StartRestore(ctx, RestoreRequest{ID: id, Confirm: typed}, auditlog.Actor{}); !errors.Is(err, ErrUnsigned) {
			t.Errorf("typed %q: %v", typed, err)
		}
	}
	locked := here.made(testPassphrase)
	put(t, dir, locked.Path)
	for _, passphrase := range []string{"", "another passphrase"} {
		if _, err := here.s.StartRestore(ctx, RestoreRequest{ID: locked.Manifest.ID, Passphrase: passphrase}, auditlog.Actor{}); !errors.Is(err, ErrPassphrase) {
			t.Errorf("passphrase %q: %v", passphrase, err)
		}
	}
	if op, _, _ := here.s.Status(); op != nil {
		t.Errorf("a refused restore runs: %+v", op)
	}
	if _, err := here.s.StartRestore(ctx, RestoreRequest{ID: id, Confirm: " Before the update "}, auditlog.Actor{Name: "olivia"}); err != nil {
		t.Fatal(err)
	}
	if op := here.ended(); op.State != "restarting" || !op.Unsigned {
		t.Errorf("operation %+v", op)
	}
}

// A link or a pipe under a backup's name in a target folder is not read.
func TestATargetFolderGivesOnlyFiles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	here := newRemoteInstall(t)
	own := here.made("")
	dir := t.TempDir()
	name := filepath.Base(own.Path)
	tg, err := target.Open(ctx, target.Settings{Kind: target.KindFolder, Path: dir}, target.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for what, place := range map[string]func(path string) error{
		"a link": func(path string) error { return os.Symlink(own.Path, path) },
		"a pipe": func(path string) error { return syscall.Mkfifo(path, 0o600) },
	} {
		if err := place(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := here.s.remoteHead(ctx, tg, name, nil); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s was read", what)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s holds the read up", what)
		}
		os.Remove(filepath.Join(dir, name))
	}
}

// A signature with a secret this server does not have says nothing about a
// backup, which may bring that secret itself: it asks for its name too.
func TestASignatureThisServerCannotCheckAsksForTheName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	here, there := newRemoteInstall(t), newRemoteInstall(t)
	made := there.made("")
	put(t, here.cfg().BackupDir, made.Path)
	if Signed(here.env, made.Manifest) || !Signed(there.env, made.Manifest) {
		t.Error("only the server that made it can check its signature")
	}
	id := made.Manifest.ID
	secret, _ := there.cfg().LoadSecret()
	if _, err := here.s.StartRestore(ctx, RestoreRequest{ID: id, Secret: secret}, auditlog.Actor{}); !errors.Is(err, ErrUnsigned) {
		t.Errorf("without its name: %v", err)
	}
	if _, err := here.s.StartRestore(ctx, RestoreRequest{ID: id, Secret: secret, Confirm: made.Manifest.ConfirmName()}, auditlog.Actor{Name: "olivia"}); err != nil {
		t.Fatal(err)
	}
	if op := here.ended(); op.State != "restarting" || !op.Unsigned {
		t.Errorf("operation %+v", op)
	}
}
