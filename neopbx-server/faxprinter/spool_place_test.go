package faxprinter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	// Another account's folder in its profile (an administrator acting for it): that profile's local folder,
	// from the profile when known, else from the folder's own path
	other := filepath.Join("C", "Users", "sam", "AppData", "Roaming", "NeoPBX", "fax-printer")
	samLocal := filepath.Join("C", "Users", "sam", "AppData", "Local")
	for _, local := range []string{samLocal, ""} {
		if got, want := LocalSpoolFile(other, filepath.Join("C", "Users", "sam", "AppData", "Roaming"), local), filepath.Join(samLocal, "NeoPBX", "fax-printer", "spool", "printout.pdf"); got != want {
			t.Fatalf("another account's folder (profile's local %q): %s, want %s", local, got, want)
		}
	}
	// An administrator naming another account's folder without the account: that folder's profile, never
	// the administrator's own local folder (which would point the step at the administrator's printer)
	adminLocal := filepath.Join("C", "Users", "admin", "AppData", "Local")
	if got, want := LocalSpoolFile(other, filepath.Join("C", "Users", "admin", "AppData", "Roaming"), adminLocal), filepath.Join(samLocal, "NeoPBX", "fax-printer", "spool", "printout.pdf"); got != want {
		t.Fatalf("another account's folder named by an administrator: %s, want %s", got, want)
	}
	// #1765: a roaming folder on a share, named for another account by an administrator: the account's
	// local folder in its profile, the one the elevated step takes, never one on the share
	shared := filepath.Join("server", "homes", "bob", "AppData", "Roaming", "NeoPBX", "fax-printer")
	bobLocal := filepath.Join("C", "Users", "bob", "AppData", "Local")
	if got, want := LocalSpoolFile(shared, filepath.Join("C", "Users", "bob", "AppData", "Roaming"), bobLocal), filepath.Join(bobLocal, "NeoPBX", "fax-printer", "spool", "printout.pdf"); got != want {
		t.Fatalf("a shared roaming folder: %s, want %s", got, want)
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
	// Marked as released when it was written: the next start takes it, never deletes it (P149a)
	if !(&Spool{File: place.New}).leftByRelease() {
		t.Fatal("the printout that came along would not be taken at the next start")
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

func (m fakeMover) MovePending() bool          { return m.pending }
func (m fakeMover) OnTarget(Registration) bool { return false }
func (m fakeMover) Moved() Setup               { return fakeMover{fakeSetup: m.fakeSetup, calls: m.calls} }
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
	// The app's refreshes: the account's own attempt is not repeated in this run (A4)
	c.Apply(true, false)
	c.Apply(true, false)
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

// fakePrinters is Windows' printer list and the set-up script's run, for
// the Windows set-up without PowerShell.
type fakePrinters struct {
	rows  []winPrinter
	steps []AdminStep
	admin []bool
	// apply is what a run of the administrator's step does to the list
	apply func(f *fakePrinters, s AdminStep, admin bool) stepOutcome
}

// profileOf is the profile a Windows spool file lies in (the tests' accounts).
func profileOf(spool string) string {
	if i := strings.Index(strings.ToLower(spool), `\appdata\`); i > 0 {
		return spool[:i]
	}
	return `C:\Users\clara`
}

func (f *fakePrinters) windows(spool, target string) Windows {
	at := target
	if at == "" {
		at = spool
	}
	return Windows{Spool: spool, Target: target, lister: func() []winPrinter { return append([]winPrinter(nil), f.rows...) },
		// Every printer has the descriptor of the tests' account, S-1-5-21-1
		descriptor: func(string) (string, error) { return PrinterSDDL("S-1-5-21-1") },
		profile:    func(string) (string, error) { return profileOf(at), nil },
		step: func(s AdminStep, admin bool) stepOutcome {
			f.steps = append(f.steps, s)
			f.admin = append(f.admin, admin)
			if f.apply == nil {
				return stepOutcome{}
			}
			return f.apply(f, s, admin)
		}}
}

// #1722 A1: with a pending move a running program follows a move another
// step made (an administrator's add for the account), and a set-up while
// the move is pending builds for the local file and then follows it. The
// Roaming file is never sent to the elevated step, which would refuse it.
func TestAPendingMoveFollowsAMoveMadeElsewhereAndSetsUpForTheLocalFile(t *testing.T) {
	old, local := `C:\Users\clara\AppData\Roaming\NeoPBX\fax-printer\spool\printout.pdf`, `C:\Users\clara\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	reg := Registration{SID: "S-1-5-21-1", User: "clara", Queue: PrinterName}

	// Moved elsewhere: the printer is on the local file already
	f := &fakePrinters{rows: []winPrinter{{PrinterName, local}}}
	var told Setup
	c := &Control{Manage: true, Reg: reg, Setup: f.windows(old, local), OnMoved: func(s Setup) { told = s }}
	if st := c.Apply(true, false); st.State != StateReady || st.Move {
		t.Fatalf("after a move elsewhere: %+v", st)
	}
	if w, ok := told.(Windows); !ok || w.Spool != local || w.MovePending() {
		t.Fatalf("the spool was told %#v", told)
	}
	if len(f.steps) != 0 {
		t.Fatalf("a set-up ran: %d", len(f.steps))
	}

	// Turned off and on with the move pending: the set-up is for the local file, and the spool follows
	g := &fakePrinters{apply: func(f *fakePrinters, _ AdminStep, _ bool) stepOutcome {
		f.rows = []winPrinter{{PrinterName, local}}
		return stepOutcome{}
	}}
	told = nil
	c = &Control{Manage: true, Reg: reg, Setup: g.windows(old, local), OnMoved: func(s Setup) { told = s }}
	if st := c.Apply(true, true); st.State != StateReady || st.Move {
		t.Fatalf("set up with a move pending: %+v", st)
	}
	// The step works out the local file from the account's profile; the app checked it is the one it writes to
	if len(g.steps) != 1 || g.steps[0].Action != "add" || g.steps[0].SID != reg.SID {
		t.Fatalf("the set-up was not the account's: %+v", g.steps)
	}
	if w, ok := told.(Windows); !ok || w.Spool != local {
		t.Fatalf("the spool was told %#v", told)
	}
}

// #1722 A6: the move with the account's own rights never asks for
// elevation, and counts only when the printer is on the local file
// afterwards.
func TestTheMoveNeverPromptsUnaskedAndChecksThePrinterMoved(t *testing.T) {
	old, local := `C:\p\AppData\Roaming\NeoPBX\fax-printer\spool\printout.pdf`, `C:\p\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	reg := Registration{SID: "S-1-5-21-1", User: "clara"}
	// The script says OK but nothing moved
	f := &fakePrinters{rows: []winPrinter{{PrinterName, old}}}
	w := f.windows(old, local)
	if err := w.Move(reg, false); err == nil {
		t.Fatal("a move that left the printer on the old file counted")
	}
	if len(f.admin) != 1 || f.admin[0] {
		t.Fatalf("the account's own attempt ran elevated: %v", f.admin)
	}
	f.apply = func(f *fakePrinters, _ AdminStep, _ bool) stepOutcome {
		f.rows = []winPrinter{{PrinterName, local}}
		return stepOutcome{}
	}
	if err := w.Move(reg, true); err != nil || !f.admin[1] {
		t.Fatalf("the administrator's move: %v %v", err, f.admin)
	}
}
