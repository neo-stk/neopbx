package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// A restore of the server's own backup puts the backup's files back and
// keeps those made after it, also when it stops while it moves them. The
// files of another server's install, and a folder that is not one of these,
// are the backup's alone (#2755).
func TestARestoreKeepsTheFilesMadeAfterItsBackup(t *testing.T) {
	ctx := context.Background()
	Register(Item{Name: "messages_test", Group: "messages", Dir: true, Optional: true, KeepNewer: true,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, "messages") }})
	t.Cleanup(func() { unregister("messages_test") })
	fill := func(in *install, from string) {
		writeFile(t, filepath.Join(in.dir, "data/messages/1/both.wav"), from)
		writeFile(t, filepath.Join(in.dir, "etc/custom/both.conf"), from)
	}
	later := func(in *install) {
		fill(in, "later")
		writeFile(t, filepath.Join(in.dir, "data/messages/1/new.wav"), "later")
		writeFile(t, filepath.Join(in.dir, "data/messages/2/new.wav"), "later")
		writeFile(t, filepath.Join(in.dir, "data/messages/.neopbx-files"), "later")
		writeFile(t, filepath.Join(in.dir, "etc/custom/new.conf"), "later")
	}
	has := func(in *install, rel string) bool {
		_, err := os.Stat(filepath.Join(in.dir, rel))
		return err == nil
	}
	check := func(what string, in *install, kept bool) {
		t.Helper()
		if in.read("data/messages/1/both.wav") != "backup" || in.read("etc/custom/both.conf") != "backup" || has(in, "etc/custom/new.conf") {
			t.Errorf("%s: the restore did not put the backup's files back", what)
		}
		if has(in, "data/messages/1/new.wav") != kept || has(in, "data/messages/2/new.wav") != kept || has(in, "data/messages/.neopbx-files") {
			t.Errorf("%s: files made after the backup are there: %v and %v, want %v", what, has(in, "data/messages/1/new.wav"), has(in, "data/messages/2/new.wav"), kept)
		}
		if has(in, "data/messages"+oldSuffix) {
			t.Errorf("%s: the old folder is left", what)
		}
	}
	a := newInstall(t, "sqlite")
	fill(a, "backup")
	info, err := Create(ctx, a.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	later(a)
	if _, err := a.restore(info.Path, StageOptions{Passphrase: testPassphrase}); err != nil {
		t.Fatal(err)
	}
	check("the server's own backup", a, true)

	later(a)
	s, err := Stage(ctx, a.env, info.Path, StageOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(ctx, a.env, s, "", Request{}); err != nil {
		t.Fatal(err)
	}
	a.close()
	failpoint = func(step string) error {
		if step == "keep messages_test" {
			panic("crash")
		}
		return nil
	}
	func() {
		defer func() { _ = recover() }()
		_, _ = Apply(ctx, a.env)
	}()
	failpoint = nil
	if has(a, "data/messages/2/new.wav") {
		t.Fatal("the test did not stop before the files were moved")
	}
	if res, err := Apply(ctx, a.env); err != nil || res == nil {
		t.Fatalf("the start after the crash: %v, %v", res, err)
	}
	a.open()
	check("after a crash", a, true)

	// What the last restore could not move is not the next one's to delete
	later(a)
	left := filepath.Join(a.dir, "data/messages"+oldSuffix)
	writeFile(t, filepath.Join(left, "1/stuck.wav"), "later")
	if _, err := a.restore(info.Path, StageOptions{Passphrase: testPassphrase}); err != nil {
		t.Fatal(err)
	}
	check("after files that could not be moved", a, true)
	if kept, _ := filepath.Glob(filepath.Join(a.dir, "data/messages"+keptSuffix+"*/1/stuck.wav")); len(kept) != 1 {
		t.Errorf("the files the last restore could not move are gone: %v", kept)
	}

	b := newInstall(t, "sqlite")
	later(b)
	if _, err := b.restore(info.Path, StageOptions{Passphrase: testPassphrase}); err != nil {
		t.Fatal(err)
	}
	check("another server's backup", b, false)
}
