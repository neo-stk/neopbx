//go:build !windows

package faxprinter

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeTool is a key store tool that keeps the secret in a file and writes
// every argument list it was called with into a log.
func fakeTool(t *testing.T, name string) (dir, log string) {
	t.Helper()
	dir = t.TempDir()
	log = filepath.Join(dir, "args")
	kept := filepath.Join(dir, "kept")
	var script string
	switch name {
	case "secret-tool":
		script = `#!/bin/sh
echo "$@" >> ` + log + `
case "$1" in
store) cat > ` + kept + ` ;;
lookup) [ -f ` + kept + ` ] && cat ` + kept + ` || exit 1 ;;
clear) [ -f ` + kept + ` ] && rm ` + kept + ` || exit 1 ;;
esac
`
	case "security":
		script = `#!/bin/sh
echo "$@" >> ` + log + `
case "$1" in
-i) read -r line; echo "$line" | sed 's/.* -w //' > ` + kept + ` ;;
find-generic-password) [ -f ` + kept + ` ] && cat ` + kept + ` || exit 44 ;;
delete-generic-password) [ -f ` + kept + ` ] && rm ` + kept + ` || exit 44 ;;
esac
`
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir, log
}

func TestTheSecretIsKeptInTheKeyStoreAndNeverInAnArgument(t *testing.T) {
	for _, name := range []string{"secret-tool", "security"} {
		tools, log := fakeTool(t, name)
		k := &KeyStore{Dir: t.TempDir(), Account: "clara", Darwin: name == "security",
			LookPath: func(n string) (string, error) { return filepath.Join(tools, n), nil }}
		// A copy from a time without a key store goes once the store has it
		if err := WriteOwnFile(filepath.Join(k.Dir, "secret"), []byte(NewSecret()+"\n")); err != nil {
			t.Fatal(err)
		}
		if err := k.Save(testSecret); err != nil {
			t.Fatal(err)
		}
		if got := k.Load(); got != testSecret {
			t.Fatalf("%s: loaded %q", name, got)
		}
		if _, err := os.Stat(filepath.Join(k.Dir, "secret")); !os.IsNotExist(err) {
			t.Fatalf("%s: a file besides the key store", name)
		}
		args, _ := os.ReadFile(log)
		if strings.Contains(string(args), testSecret) {
			t.Fatalf("%s: the secret was an argument: %s", name, args)
		}
		k.Delete()
		if got := k.Load(); got != "" {
			t.Fatalf("%s: %q after delete", name, got)
		}
	}
}

func TestWithoutAKeyStoreTheSecretIsAFileOfTheAccountsOnly(t *testing.T) {
	k := &KeyStore{Dir: t.TempDir(), Account: "clara", LookPath: func(string) (string, error) { return "", os.ErrNotExist }}
	if err := k.Save(testSecret); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(k.Dir, "secret"))
	if err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", fi, err)
	}
	if k.Load() != testSecret {
		t.Fatal("not loaded")
	}
	if k.Save("") == nil {
		t.Error("an empty secret was kept")
	}
	k.Delete()
	if k.Load() != "" {
		t.Error("still there")
	}
}

func TestSavingToTheKeyStoreMustReadBackFromThatStore(t *testing.T) {
	store := &KeyStore{Dir: t.TempDir(), LookPath: func(string) (string, error) { return "/bin/true", nil }}
	if err := os.WriteFile(store.file(), []byte(testSecret), 0o600); err != nil {
		t.Fatal(err)
	}
	if store.Save(testSecret) == nil {
		t.Fatal("an old file hid a failed key store write")
	}
	if value, err := os.ReadFile(store.file()); err != nil || string(value) != testSecret {
		t.Fatal("lost the only saved copy")
	}
}

func TestRemovingAnAlreadyClearedQueueDoesNotBlockSignOut(t *testing.T) {
	for _, name := range []string{"secret-tool", "security"} {
		tools, _ := fakeTool(t, name)
		store := &KeyStore{Dir: t.TempDir(), Darwin: name == "security", LookPath: func(string) (string, error) { return filepath.Join(tools, name), nil }}
		if err := store.Save(testSecret); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := store.Delete(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	}
}

func TestRefusedKeyStoreNeverFallsBackToAnUnsealedCopy(t *testing.T) {
	tool := filepath.Join(t.TempDir(), "secret-tool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\necho 'no service' >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	store := &KeyStore{Dir: t.TempDir(), LookPath: func(string) (string, error) { return tool, nil }}
	if store.Save(testSecret) == nil || store.Delete() == nil {
		t.Fatal("the store refused the operation")
	}
	if _, err := os.Stat(store.file()); !os.IsNotExist(err) {
		t.Fatal("wrote a copy outside the key store")
	}
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n[ \"$1\" = lookup ] && echo still-present || exit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if store.Delete() == nil {
		t.Fatal("the entry was still there after a failed clear")
	}
}
