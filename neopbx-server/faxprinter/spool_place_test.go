package faxprinter

import (
	"fmt"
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

func newPlace(t *testing.T, oldPrinter, oldFile bool) (SpoolPlace, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "roaming", "fax-printer")
	newFile := filepath.Join(root, "local", "fax-printer", "spool", "printout.pdf")
	if err := os.MkdirAll(filepath.Join(dir, "spool"), 0o700); err != nil {
		t.Fatal(err)
	}
	if oldFile {
		if err := os.WriteFile(SpoolFile(dir), []byte("%PDF waiting"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var printers []WinPrinter
	if oldPrinter {
		printers = []WinPrinter{{Name: "Office", Port: "LPT1:"}, {Name: PrinterName, Port: SpoolFile(dir)}}
	}
	return SpoolPlace{Dir: dir, New: newFile, Printers: func() []WinPrinter { return printers }}, dir
}

// P140b: a printer set up under the earlier folder goes on writing there,
// with its folder, until an administrator's step points it at the local
// one; the program deletes nothing and moves nothing itself. Only where the
// roaming AppData is redirected, where it never worked, the local folder
// is the printer's from the start.
func TestAPrinterFromBeforeKeepsItsFolderUntilAnAdministratorMovesIt(t *testing.T) {
	for _, waiting := range []bool{false, true} {
		place, dir := newPlace(t, true, waiting)
		if got := place.Current(); got != SpoolFile(dir) {
			t.Fatalf("waiting %v: writes to %s", waiting, got)
		}
		if _, err := os.Stat(filepath.Join(dir, "spool")); err != nil {
			t.Fatalf("the old folder went: %v", err)
		}
		if waiting {
			if _, err := os.Stat(SpoolFile(dir)); err != nil {
				t.Fatalf("the waiting printout went: %v", err)
			}
		}
		place.Redirected = true
		if got := place.Current(); got != place.New {
			t.Fatalf("redirected: writes to %s", got)
		}
	}
	// No printer from before: the local folder
	place, _ := newPlace(t, false, false)
	if got := place.Current(); got != place.New {
		t.Fatalf("without a printer from before: %s", got)
	}
}

// Once the printer writes into the local folder, a printout still in the
// old one moves along, never over one that waits in the new folder, and
// the old folders go.
func TestAfterTheMoveTheOldFolderSettles(t *testing.T) {
	place, dir := newPlace(t, true, true)
	if err := os.MkdirAll(filepath.Join(dir, "taken"), 0o700); err != nil {
		t.Fatal(err)
	}
	SettleSpool(dir, place.New, nil)
	if b, err := os.ReadFile(place.New); err != nil || string(b) != "%PDF waiting" {
		t.Fatalf("the printout in the new folder: %q, %v", b, err)
	}
	for _, gone := range []string{"spool", "taken"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("the old %s folder stayed: %v", gone, err)
		}
	}
	other, odir := newPlace(t, true, true)
	if err := os.MkdirAll(filepath.Dir(other.New), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other.New, []byte("%PDF new"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logged []string
	SettleSpool(odir, other.New, func(line string) { logged = append(logged, line) })
	if b, _ := os.ReadFile(other.New); string(b) != "%PDF new" {
		t.Fatalf("overwrote the new printout: %q", b)
	}
	if _, err := os.Stat(SpoolFile(odir)); err != nil || len(logged) != 1 {
		t.Fatalf("dropped the old printout: %v %v", err, logged)
	}
}

// fakeMover stands in for Windows' set-up of a printer that still writes
// into the earlier folder.
type fakeMover struct {
	*fakeSetup
	pending bool
	allow   func(admin bool) error
	calls   *[]bool
}

func (m fakeMover) MovePending() bool { return m.pending }
func (m fakeMover) Moved() Setup      { return fakeMover{fakeSetup: m.fakeSetup, calls: m.calls} }
func (m fakeMover) Move(_ Registration, admin bool) error {
	*m.calls = append(*m.calls, admin)
	return m.allow(admin)
}

// The set-up tries the move with the account's own rights each time and
// in the elevated step when asked; refused or cancelled, the printer works
// as before and says a move waits. Once moved, the program is told, after
// the set-up lock is free.
func TestTheSetUpMovesThePrinterWhenAllowedAndOtherwiseKeepsItWorking(t *testing.T) {
	var calls []bool
	standard := func(admin bool) error {
		if admin {
			return ErrCancelled
		}
		return ErrNeedsAdmin
	}
	c := &Control{Manage: true, Setup: fakeMover{fakeSetup: &fakeSetup{in: true}, pending: true, allow: standard, calls: &calls}}
	st := c.Apply(true, false)
	if st.State != StateReady || !st.Move {
		t.Fatalf("a standard account's start: %+v", st)
	}
	if st := c.Apply(true, true); st.State != StateReady || !st.Move {
		t.Fatalf("the prompt cancelled: %+v", st)
	}
	if fmt.Sprint(calls) != "[false true]" {
		t.Fatalf("move attempts %v", calls)
	}
	var told Setup
	c.OnMoved = func(s Setup) {
		// The spool's restart takes the set-up lock
		c.apply.Lock()
		c.apply.Unlock()
		told = s
	}
	c.Setup = fakeMover{fakeSetup: &fakeSetup{in: true}, pending: true, allow: func(bool) error { return nil }, calls: &calls}
	if st := c.Apply(true, true); st.State != StateReady || st.Move {
		t.Fatalf("moved: %+v", st)
	}
	if m, ok := told.(fakeMover); !ok || m.pending {
		t.Fatalf("the program was told %#v", told)
	}
	// Nothing left to move: no attempt
	calls = nil
	c.Apply(true, false)
	if len(calls) != 0 {
		t.Fatalf("moved again: %v", calls)
	}
}
