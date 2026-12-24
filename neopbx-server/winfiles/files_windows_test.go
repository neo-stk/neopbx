//go:build windows

package winfiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func setList(t *testing.T, path, sddl string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		t.Fatal(err)
	}
	list, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, list, nil); err != nil {
		t.Fatal(err)
	}
}

// The log's folder and its files end up the account's alone, whatever was there; another file in the
// folder is not touched.
func TestOwnerOnlyTakesEverybodyElseOut(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	log, other := filepath.Join(dir, "neopbx.log"), filepath.Join(dir, "other.txt")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{log, other} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		setList(t, f, "D:P(A;;FA;;;WD)")
	}
	if why := OwnerOnly(dir, []string{log, filepath.Join(dir, "neopbx.log.1")}); why != "" {
		t.Fatal(why)
	}
	sid, err := me()
	if err != nil {
		t.Fatal(err)
	}
	for path, protected := range map[string]bool{dir: true, log: false} {
		a, err := readAccess(path)
		if err != nil {
			t.Fatal(err)
		}
		if why := onlyMine(a, sid.String(), protected); why != "" {
			t.Errorf("%s: %s", path, why)
		}
	}
	if a, err := readAccess(other); err != nil || len(a.entries) != 1 || a.entries[0].sid != "S-1-1-0" {
		t.Errorf("another file's list changed: %+v %v", a, err)
	}
	if b, err := os.ReadFile(log); err != nil || string(b) != "x" {
		t.Errorf("the log cannot be read any more: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "folder.log"), 0o700); err != nil {
		t.Fatal(err)
	}
	if why := OwnerOnly(dir, []string{filepath.Join(dir, "folder.log")}); why != "file_not_plain" {
		t.Errorf("a folder for a log: %q", why)
	}
}

func TestThePolicyIsReadOnlyWhenAdministratorsWroteIt(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "NeoPBX", "policy.json")
	t.Cleanup(func() {
		setList(t, filepath.Dir(path), "D:P(A;OICI;FA;;;WD)")
		setList(t, path, "D:P(A;;FA;;;WD)")
	})
	if why, _ := readPolicy(root, path, 100); why != "none" {
		t.Fatalf("without a file: %q", why)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"updates": false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	const good = "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;BU)"
	setList(t, path, good)
	setList(t, filepath.Dir(path), "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)(A;CI;0x116;;;BU)")
	sid, err := me()
	if err != nil {
		t.Fatal(err)
	}
	if !Administrator() {
		if why, _ := readPolicy(root, path, 100); why != "file_owner" {
			t.Fatalf("written by %s: %q", sid, why)
		}
		return
	}
	if why, b := readPolicy(root, path, 100); why != "" || string(b) != `{"updates": false}` {
		t.Fatalf("an administrator's file: %q %q", why, b)
	}
	if why, _ := readPolicy(root, path, 5); why != "file_too_large" {
		t.Errorf("a large one: %q", why)
	}
	setList(t, path, good+"(A;;0x2;;;BU)")
	if why, _ := readPolicy(root, path, 100); why != "file_writable" {
		t.Errorf("one everybody may write: %q", why)
	}
	setList(t, path, "D:P(A;;FA;;;WD)")
	if err := os.Link(path, filepath.Join(root, "second.json")); err != nil {
		t.Fatal(err)
	}
	setList(t, path, good)
	if why, _ := readPolicy(root, path, 100); why != "file_link" {
		t.Errorf("one with a second name: %q", why)
	}
	for _, m := range administrators() {
		if !strings.HasPrefix(m, "S-1-") {
			t.Errorf("a member that is no account: %q", m)
		}
	}
}

// Somebody may put a file where they can and keep everybody from reading it, or hold an
// administrator's open. The first counts for nothing, the second is an administrator's policy that
// cannot be read.
func TestAnUnreadablePolicyIsJudgedByWhoCouldHavePutItThere(t *testing.T) {
	if !Administrator() {
		t.Skip("needs files that belong to an administrator")
	}
	const (
		locked = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)"
		usual  = locked + "(A;CI;0x116;;;BU)" // as a folder in ProgramData gets it: everybody may add files
		good   = "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;BU)"
		hidden = "D:P(D;;FA;;;WD)"
	)
	for name, c := range map[string]struct {
		folder, file string
		hold         bool
		want         string
	}{
		"hidden, where anybody may add files":         {usual, hidden, false, "file_owner"},
		"hidden, where only administrators may":       {locked, hidden, false, "file_unreadable"},
		"an administrator's, held open by somebody":   {usual, good, true, "file_unreadable"},
		"one everybody may write, held by somebody":   {usual, good + "(A;;0x2;;;BU)", true, "file_writable"},
		"an administrator's nobody holds, to compare": {usual, good, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "NeoPBX", "policy.json")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			setList(t, filepath.Dir(path), c.folder)
			setList(t, path, c.file)
			t.Cleanup(func() {
				setList(t, filepath.Dir(path), "D:P(A;OICI;FA;;;WD)")
				setList(t, path, "D:P(A;;FA;;;WD)")
			})
			if c.hold {
				h, err := openAt(path, windows.GENERIC_READ, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = windows.CloseHandle(h) }()
			}
			why, _ := readPolicy(root, path, 100)
			// Windows lets nobody lock the others out of a file they may only read themselves: held by such an
			// account (the tests without raised rights), it stays readable
			if why != c.want && !(c.hold && c.file == good && why == "") {
				t.Errorf("%q, want %q", why, c.want)
			}
		})
	}
}
