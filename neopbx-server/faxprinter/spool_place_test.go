package faxprinter

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTheSpoolFileIsInTheLocalAppDataForTheAppsOwnFolder(t *testing.T) {
	roaming, local := filepath.Join("C", "Users", "clara", "AppData", "Roaming"), filepath.Join("C", "Users", "clara", "AppData", "Local")
	own := filepath.Join(roaming, "NeoPBX", "fax-printer")
	if got, want := LocalSpoolFile(own, roaming, local), filepath.Join(local, "NeoPBX", "fax-printer", "spool", "printout.pdf"); got != want {
		t.Fatalf("app's folder: %s, want %s", got, want)
	}
	// An app started with --profile keeps its spool in its own folder, which the elevated step refuses
	profile := filepath.Join("D", "test", "fax-printer")
	if got := LocalSpoolFile(profile, roaming, local); got != SpoolFile(profile) {
		t.Fatalf("--profile: %s", got)
	}
	// Folders not known: a folder in a profile's roaming AppData still has that profile's local one
	if got, want := LocalSpoolFile(own, "", ""), filepath.Join(local, "NeoPBX", "fax-printer", "spool", "printout.pdf"); got != want {
		t.Fatalf("unknown AppData: %s, want %s", got, want)
	}
	// Another account's folder in its profile (an administrator acting for it): that profile's local folder
	other := filepath.Join("C", "Users", "sam", "AppData", "Roaming", "NeoPBX", "fax-printer")
	if got, want := LocalSpoolFile(other, roaming, local), filepath.Join("C", "Users", "sam", "AppData", "Local", "NeoPBX", "fax-printer", "spool", "printout.pdf"); got != want {
		t.Fatalf("another account's folder: %s, want %s", got, want)
	}
	if got := SpoolTaken(LocalSpoolFile(own, roaming, local)); got != filepath.Join(local, "NeoPBX", "fax-printer", "taken") {
		t.Fatalf("taken: %s", got)
	}
}

type moveFixture struct {
	dir, newFile string
	printers     []WinPrinter
	jobs         int
	jobsErr      error
	deleteErr    error
	deleted      []string
}

func (f *moveFixture) move() SpoolMove {
	return SpoolMove{Dir: f.dir, New: f.newFile,
		Printers: func() []WinPrinter { return f.printers },
		Jobs:     func(string) (int, error) { return f.jobs, f.jobsErr },
		Delete: func(name string) error {
			if f.deleteErr != nil {
				return f.deleteErr
			}
			f.deleted = append(f.deleted, name)
			return nil
		}}
}

func newMoveFixture(t *testing.T, oldPrinter, oldFile bool) *moveFixture {
	t.Helper()
	root := t.TempDir()
	f := &moveFixture{dir: filepath.Join(root, "roaming", "fax-printer"), newFile: filepath.Join(root, "local", "fax-printer", "spool", "printout.pdf")}
	if err := os.MkdirAll(filepath.Join(f.dir, "spool"), 0o700); err != nil {
		t.Fatal(err)
	}
	if oldFile {
		if err := os.WriteFile(SpoolFile(f.dir), []byte("%PDF waiting"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if oldPrinter {
		f.printers = []WinPrinter{{Name: PrinterName, Port: SpoolFile(f.dir)}}
	}
	return f
}

// P140a: the old printer goes only while nothing waits in it; meanwhile the
// program keeps using it, and nothing printed is dropped.
func TestAPrinterFromBeforeMovesOnlyWhileNothingWaitsInIt(t *testing.T) {
	cases := []struct {
		name            string
		file            bool
		jobs            int
		jobsErr, delErr error
		keep            bool
	}{
		{name: "empty queue", keep: false},
		{name: "a printout in the old folder", file: true, keep: true},
		{name: "jobs held in its queue", jobs: 2, keep: true},
		{name: "queue unreadable", jobsErr: errors.New("spooler away"), keep: true},
		{name: "not the account's to delete", delErr: ErrNeedsAdmin, keep: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newMoveFixture(t, true, c.file)
			f.jobs, f.jobsErr, f.deleteErr = c.jobs, c.jobsErr, c.delErr
			got := f.move().Choose(true)
			if c.keep {
				if got != SpoolFile(f.dir) || len(f.deleted) != 0 {
					t.Fatalf("kept: %s, deleted %v", got, f.deleted)
				}
				if c.file {
					if _, err := os.Stat(SpoolFile(f.dir)); err != nil {
						t.Fatalf("the waiting printout went: %v", err)
					}
				}
				return
			}
			if got != f.newFile || len(f.deleted) != 1 || f.deleted[0] != PrinterName {
				t.Fatalf("moved: %s, deleted %v", got, f.deleted)
			}
			if _, err := os.Stat(filepath.Join(f.dir, "spool")); !os.IsNotExist(err) {
				t.Fatalf("the old folder stayed: %v", err)
			}
		})
	}
}

func TestAPrintoutLeftInTheOldFolderComesFirst(t *testing.T) {
	f := newMoveFixture(t, false, true)
	if got := f.move().Choose(true); got != f.newFile {
		t.Fatalf("spool: %s", got)
	}
	if b, err := os.ReadFile(f.newFile); err != nil || string(b) != "%PDF waiting" {
		t.Fatalf("the printout in the new folder: %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "spool")); !os.IsNotExist(err) {
		t.Fatalf("the old folder stayed: %v", err)
	}
	// Never over a printout that waits in the new folder already
	g := newMoveFixture(t, false, true)
	if err := os.MkdirAll(filepath.Dir(g.newFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(g.newFile, []byte("%PDF new"), 0o600); err != nil {
		t.Fatal(err)
	}
	g.move().Choose(true)
	if b, _ := os.ReadFile(g.newFile); string(b) != "%PDF new" {
		t.Fatalf("overwrote the new printout: %q", b)
	}
	if _, err := os.Stat(SpoolFile(g.dir)); err != nil {
		t.Fatalf("dropped the old printout: %v", err)
	}
}

// Set-up and removal only look: the account's printer is the old one until
// the program at start has moved it.
func TestSetUpAndRemovalDoNotMoveThePrinter(t *testing.T) {
	// Nothing waits in the old printer: still only the program at start moves it
	f := newMoveFixture(t, true, false)
	if got := f.move().Choose(false); got != SpoolFile(f.dir) || len(f.deleted) != 0 {
		t.Fatalf("with the old printer: %s, deleted %v", got, f.deleted)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "spool")); err != nil {
		t.Fatalf("the old folder went: %v", err)
	}
	g := newMoveFixture(t, false, false)
	if got := g.move().Choose(false); got != g.newFile {
		t.Fatalf("without: %s", got)
	}
}
