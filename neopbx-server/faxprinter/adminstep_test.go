package faxprinter

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// stepSpoolerFake is the spooler as the administrator's step sees it; ops
// records every change in order.
type stepSpoolerFake struct {
	printers map[string]*fakeQueue
	order    []string
	ports    map[string]bool
	ops      []string
	// refuse makes the named operation fail with access denied
	refuse string
}

type fakeQueue struct {
	port, sddl string
	jobs       []stepJob
}

func newStepSpoolerFake() *stepSpoolerFake {
	return &stepSpoolerFake{printers: map[string]*fakeQueue{}, ports: map[string]bool{}}
}

func (f *stepSpoolerFake) with(name, port, sddl string, jobs ...stepJob) *stepSpoolerFake {
	f.printers[name] = &fakeQueue{port: port, sddl: sddl, jobs: jobs}
	f.order = append(f.order, name)
	f.ports[strings.ToLower(port)] = true
	return f
}

func (f *stepSpoolerFake) do(op string) error {
	f.ops = append(f.ops, op)
	if f.refuse != "" && strings.HasPrefix(op, f.refuse) {
		return fmt.Errorf("%w: refused", errStepDenied)
	}
	return nil
}

func (f *stepSpoolerFake) Printers() ([]stepPrinter, error) {
	var out []stepPrinter
	for _, n := range f.order {
		if q, ok := f.printers[n]; ok {
			out = append(out, stepPrinter{n, q.port})
		}
	}
	return out, nil
}

func (f *stepSpoolerFake) Descriptor(name string) (string, error) {
	if q, ok := f.printers[name]; ok {
		return q.sddl, nil
	}
	return "", errors.New("no printer")
}

func (f *stepSpoolerFake) SetDescriptor(name, sddl string) error {
	if err := f.do("setdesc " + name + " " + sddl); err != nil {
		return err
	}
	f.printers[name].sddl = sddl
	return nil
}

func (f *stepSpoolerFake) PortExists(port string) (bool, error) {
	return f.ports[strings.ToLower(port)], nil
}

func (f *stepSpoolerFake) AddPort(port string) error {
	if err := f.do("addport " + port); err != nil {
		return err
	}
	f.ports[strings.ToLower(port)] = true
	return nil
}

func (f *stepSpoolerFake) DeletePort(port string) error {
	if err := f.do("delport " + port); err != nil {
		return err
	}
	delete(f.ports, strings.ToLower(port))
	return nil
}

func (f *stepSpoolerFake) AddPrinter(name, port, sddl string) error {
	if _, ok := f.printers[name]; ok {
		return errors.New("the printer already exists")
	}
	if err := f.do("addprinter " + name + " " + port + " " + sddl); err != nil {
		return err
	}
	f.with(name, port, sddl)
	return nil
}

func (f *stepSpoolerFake) SetPort(name, port string) error {
	if err := f.do("setport " + name + " " + port); err != nil {
		return err
	}
	f.printers[name].port = port
	return nil
}

func (f *stepSpoolerFake) Jobs(name string) ([]stepJob, error) {
	return slices.Clone(f.printers[name].jobs), nil
}

func (f *stepSpoolerFake) DeleteJob(name string, id uint32) error {
	if err := f.do(fmt.Sprintf("deljob %s %d", name, id)); err != nil {
		return err
	}
	q := f.printers[name]
	q.jobs = slices.DeleteFunc(q.jobs, func(j stepJob) bool { return j.ID == id })
	return nil
}

func (f *stepSpoolerFake) DeletePrinter(name string) error {
	if err := f.do("delprinter " + name); err != nil {
		return err
	}
	delete(f.printers, name)
	return nil
}

type fakeAccount struct {
	profile, user string
	plain         error
}

func (a fakeAccount) Profile(string) (string, error) { return a.profile, nil }
func (a fakeAccount) User(string) (string, error)    { return a.user, nil }
func (a fakeAccount) PlainFolders(string, []string) error {
	return a.plain
}

const (
	clara      = "S-1-5-21-1"
	claraLocal = `C:\Users\clara\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	claraOld   = `C:\Users\clara\AppData\Roaming\NeoPBX\fax-printer\spool\printout.pdf`
)

var claraAccount = fakeAccount{profile: `C:\Users\clara`, user: "clara"}

func claraSDDL(t *testing.T) string {
	t.Helper()
	sddl, err := PrinterSDDL(clara)
	if err != nil {
		t.Fatal(err)
	}
	return sddl
}

// P149a: a new printer has the account's descriptor from its first moment,
// on the account's local spool file from its profile; and the descriptor is
// set once more as the step's last thing.
func TestTheStepAddsThePrinterWithTheAccountsDescriptorFromItsFirstMoment(t *testing.T) {
	sddl := claraSDDL(t)
	sp := newStepSpoolerFake()
	if o := runAdminStep(sp, claraAccount, AdminStep{Action: "add", SID: clara, Queue: PrinterName}); o.Code != StepOK {
		t.Fatalf("%+v", o)
	}
	want := []string{"addport " + claraLocal, "addprinter NeoPBX Fax " + claraLocal + " " + sddl, "setdesc NeoPBX Fax " + sddl}
	if !slices.Equal(sp.ops, want) {
		t.Fatalf("ops %q", sp.ops)
	}
	// A printer just added whose rights could not be set does not stay
	sp = newStepSpoolerFake()
	sp.refuse = "setdesc"
	if o := runAdminStep(sp, claraAccount, AdminStep{Action: "add", SID: clara, Queue: PrinterName}); o.Code != StepDenied {
		t.Fatalf("%+v", o)
	}
	if _, ok := sp.printers[PrinterName]; ok || sp.ops[len(sp.ops)-1] != "delprinter NeoPBX Fax" {
		t.Fatalf("the half-made printer stayed: %q", sp.ops)
	}
}

// P146b (1), P146c (2): a printer of the account from before (also one
// others may print to) is repaired in place, with its queue: every other
// account is cut off first, then their jobs go, the printer is pointed at
// the local file, and the account's descriptor is the last thing. It is
// never removed and added again.
func TestTheRepairCutsOtherAccountsOffBeforeTheirJobsGo(t *testing.T) {
	sddl := claraSDDL(t)
	shared := sddl + "(A;;SWRC;;;BU)"
	sp := newStepSpoolerFake().with(PrinterName, claraOld, shared, stepJob{1, "clara"}, stepJob{2, "bob"}, stepJob{3, `DESKTOP\Clara`})
	if o := runAdminStep(sp, claraAccount, AdminStep{Action: "add", SID: clara, Queue: PrinterName}); o.Code != StepOK {
		t.Fatalf("%+v", o)
	}
	want := []string{
		"setdesc NeoPBX Fax " + sddl + adminsFull,
		"deljob NeoPBX Fax 2",
		"addport " + claraLocal,
		"setport NeoPBX Fax " + claraLocal,
		"delport " + claraOld,
		"setdesc NeoPBX Fax " + sddl,
	}
	if !slices.Equal(sp.ops, want) {
		t.Fatalf("ops %q", sp.ops)
	}
	if q := sp.printers[PrinterName]; q == nil || len(q.jobs) != 2 || q.port != claraLocal {
		t.Fatalf("the account's queue: %+v", q)
	}
	// No print of another account can come in between: the first change takes away their right to print
	if strings.Contains(sp.ops[0], "(A;;SWRC;;;BU)") {
		t.Fatalf("the first change still lets others print: %s", sp.ops[0])
	}
}

// One on a redirected AppData's file is the account's only with the
// account's descriptor; another account's printer of either name is never
// touched, and when both names are taken the step says so with its own code.
func TestAnotherAccountsPrinterIsNeverTouched(t *testing.T) {
	sddl := claraSDDL(t)
	redirected := `\\files\home\clara\NeoPBX\fax-printer\spool\printout.pdf`
	sp := newStepSpoolerFake().with(PrinterName, redirected, sddl)
	if o := runAdminStep(sp, claraAccount, AdminStep{Action: "add", SID: clara, Queue: PrinterName}); o.Code != StepOK || sp.printers[PrinterName].port != claraLocal {
		t.Fatalf("the account's printer on a redirected file: %+v %q", o, sp.ops)
	}
	bobs, _ := PrinterSDDL("S-1-5-21-2")
	sp = newStepSpoolerFake().with(PrinterName, redirected, bobs)
	if o := runAdminStep(sp, claraAccount, AdminStep{Action: "add", SID: clara, Queue: PrinterName}); o.Code != StepOK {
		t.Fatalf("%+v", o)
	}
	if sp.printers[PrinterName].port != redirected || sp.printers["NeoPBX Fax (clara)"] == nil {
		t.Fatalf("another account's printer was taken: %q", sp.ops)
	}
	sp = newStepSpoolerFake().with(PrinterName, `C:\Users\bob\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`, bobs).
		with("NeoPBX Fax (clara)", `C:\elsewhere\printout.pdf`, bobs)
	if o := runAdminStep(sp, claraAccount, AdminStep{Action: "add", SID: clara, Queue: PrinterName}); o.Code != StepNameTaken {
		t.Fatalf("both names taken: %+v", o)
	}
	for _, op := range sp.ops {
		if !strings.HasPrefix(op, "delport") {
			t.Fatalf("a change with both names taken: %q", sp.ops)
		}
	}
}

// P146c (1): the queue name is one of the printer's two names or the step
// refuses, whatever characters the account's own state holds.
func TestTheStepTakesOnlyThePrintersTwoNames(t *testing.T) {
	for _, queue := range []string{
		"NeoPBX Fax'; x; '",
		"NeoPBX Fax\u2018; x; \u2018",
		"NeoPBX Fax\u2019; x; \u2019",
		"NeoPBX Fax\u201a; x; \u201a",
		"NeoPBX Fax\u201b; x; \u201b",
		"NeoPBX Fax\nx",
		"NeoPBX Fax; x",
		"NeoPBX Fax $(x)",
		"NeoPBX Fax `x`",
		"Office printer",
		"NeoPBX Fax (bob)",
	} {
		sp := newStepSpoolerFake()
		o := runAdminStep(sp, claraAccount, AdminStep{Action: "add", SID: clara, Queue: queue})
		if o.Code != StepRefused || len(sp.ops) != 0 {
			t.Errorf("%q: %+v %q", queue, o, sp.ops)
		}
		// On the command line it arrives whole, as one argument, and is refused there
		s, _, err := ParseAdminStep(AdminStep{Action: "add", SID: clara, Queue: queue}.Args()[1:])
		if err != nil || s.Queue != queue {
			t.Errorf("%q: %+v %v", queue, s, err)
		}
	}
	for _, queue := range QueueNames("clara") {
		if o := runAdminStep(newStepSpoolerFake(), claraAccount, AdminStep{Action: "add", SID: clara, Queue: queue}); o.Code != StepOK {
			t.Errorf("%q: %+v", queue, o)
		}
	}
}

// The step's arguments are typed: an action, a SID, a queue name for add,
// and a pipe of the program's own naming to say its words on, never a file.
func TestTheStepsArgumentsAreChecked(t *testing.T) {
	good := []string{"add", "--sid", clara, "--queue", PrinterName, "--report", `\\.\pipe\neopbx-step-0123456789abcdef0123456789abcdef`}
	if s, report, err := ParseAdminStep(good); err != nil || s.Action != "add" || s.SID != clara || s.Queue != PrinterName || report != good[6] {
		t.Fatalf("%+v %q %v", s, report, err)
	}
	if s, _, err := ParseAdminStep([]string{"remove", "--sid", clara}); err != nil || s.Action != "remove" {
		t.Fatalf("remove: %+v %v", s, err)
	}
	for _, bad := range [][]string{
		nil,
		{"delete", "--sid", clara},
		{"add", "--sid", clara},
		{"remove", "--sid", clara, "--queue", PrinterName},
		{"add", "--sid", "S-1-5-21; x", "--queue", PrinterName},
		{"add", "--sid", clara, "--queue", PrinterName, "--report", `C:\Windows\System32\drivers\etc\hosts`},
		{"add", "--sid", clara, "--queue", PrinterName, "--report", `\\.\pipe\other`},
		{"add", "--sid", clara, "--queue", PrinterName, "--dir", `C:\elsewhere`},
		{"add", "--sid"},
	} {
		if _, _, err := ParseAdminStep(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

// The step finds the account's folders itself (P146c (1)): a link or a
// junction on the way stops it before any change.
func TestTheStepStopsAtALinkOnTheWayToTheSpoolFolder(t *testing.T) {
	sp := newStepSpoolerFake()
	acct := claraAccount
	acct.plain = errors.New(`not a plain folder of the account: C:\Users\clara\AppData\Local\NeoPBX`)
	o := runAdminStep(sp, acct, AdminStep{Action: "add", SID: clara, Queue: PrinterName})
	if o.Code != StepFailed || !strings.Contains(o.Words, "not a plain folder") || len(sp.ops) != 0 {
		t.Fatalf("%+v %q", o, sp.ops)
	}
}

// P146b (4): the remove takes the account's printers by their ports, also
// one others may print to and one without the administrators' right to
// delete it, and never another account's of the same name.
func TestTheRemoveTakesTheAccountsPrintersByTheirPorts(t *testing.T) {
	sddl := claraSDDL(t)
	bobs, _ := PrinterSDDL("S-1-5-21-2")
	sp := newStepSpoolerFake().
		with(PrinterName, `C:\Users\bob\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`, bobs).
		with("NeoPBX Fax (clara)", claraLocal, sddl+"(A;;SWRC;;;BU)").
		with("NeoPBX Fax (clara old)", claraOld, sddl)
	if o := runAdminStep(sp, claraAccount, AdminStep{Action: "remove", SID: clara}); o.Code != StepOK {
		t.Fatalf("%+v", o)
	}
	if sp.printers[PrinterName] == nil || len(sp.printers) != 1 || sp.ports[strings.ToLower(claraLocal)] || sp.ports[strings.ToLower(claraOld)] {
		t.Fatalf("after the remove: %v %v %q", sp.printers, sp.ports, sp.ops)
	}
	// A delete Windows refuses: the step takes the rights first, then deletes. The printer's owner is the
	// account; the step makes it the administrators, the one owner Windows lets it set
	owned := sddlWithOwner(sddl, clara)
	sp = newStepSpoolerFake().with("NeoPBX Fax (clara)", claraLocal, owned)
	refused := true
	sp.refuse = "delprinter"
	o := runAdminStep(&refusingOnce{sp, &refused}, claraAccount, AdminStep{Action: "remove", SID: clara})
	if o.Code != StepOK || len(sp.printers) != 0 || !slices.Contains(sp.ops, "setdesc NeoPBX Fax (clara) "+sddlWithOwner(owned, "BA")+adminsFull) {
		t.Fatalf("%+v %q", o, sp.ops)
	}
}

func TestADescriptorGetsAnotherOwner(t *testing.T) {
	for in, want := range map[string]string{
		"O:S-1-5-21-1-2-3-1001G:SYD:(A;;LCSWSDRCWDWO;;;BA)": "O:BAG:SYD:(A;;LCSWSDRCWDWO;;;BA)",
		"O:SYD:P(A;;SWRC;;;S-1-5-21-1)":                     "O:BAD:P(A;;SWRC;;;S-1-5-21-1)",
		"D:(A;;SWRC;;;BU)":                                  "O:BAD:(A;;SWRC;;;BU)",
	} {
		if got := sddlWithOwner(in, "BA"); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// refusingOnce refuses the first delete only.
type refusingOnce struct {
	*stepSpoolerFake
	first *bool
}

func (r *refusingOnce) DeletePrinter(name string) error {
	if *r.first {
		*r.first = false
		r.ops = append(r.ops, "delprinter "+name+" refused")
		return fmt.Errorf("%w: refused", errStepDenied)
	}
	r.refuse = ""
	return r.stepSpoolerFake.DeletePrinter(name)
}

// An app whose spool file is not the one in the account's profile (started
// with --profile) is told so before any step runs: no step sets a printer
// up on a folder the account named.
func TestAnotherProfileIsSaidBeforeAnyStep(t *testing.T) {
	f := &fakePrinters{}
	w := f.windows(`D:\elsewhere\spool\printout.pdf`, "")
	w.profile = func(string) (string, error) { return `C:\Users\clara`, nil }
	err := w.AddAsAdmin(Registration{SID: clara, User: "clara", Queue: PrinterName})
	if st := statusOf(err); st.Message != "profile_mismatch" || len(f.steps) != 0 {
		t.Fatalf("%+v %d steps", st, len(f.steps))
	}
}

// A printer found through another account's folder is not the step's to
// remove: the step goes by the account's own spool files, so it would take
// the asking account's printer instead.
func TestTheRemoveRefusesAPrinterOutsideTheAccountsProfile(t *testing.T) {
	bob := `C:\Users\bob\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	f := &fakePrinters{rows: []winPrinter{{"NeoPBX Fax (bob)", bob}}}
	w := f.windows(bob, "")
	w.profile = func(string) (string, error) { return `C:\Users\clara`, nil }
	err := w.RemoveAsAdmin(Registration{SID: clara, User: "clara"})
	if st := statusOf(err); st.Message != "profile_mismatch" || len(f.steps) != 0 {
		t.Fatalf("%+v %d steps", st, len(f.steps))
	}
	// The account's own printer, local or from before, is
	for _, port := range []string{claraLocal, claraOld} {
		f := &fakePrinters{rows: []winPrinter{{PrinterName, port}}, apply: func(f *fakePrinters, _ AdminStep, _ bool) stepOutcome {
			f.rows = nil
			return stepOutcome{}
		}}
		w := f.windows(port, "")
		w.profile = func(string) (string, error) { return `C:\Users\clara`, nil }
		if err := w.RemoveAsAdmin(Registration{SID: clara, User: "clara"}); err != nil || len(f.steps) != 1 || f.steps[0].Action != "remove" {
			t.Fatalf("%s: %v %+v", port, err, f.steps)
		}
	}
}

// P146c (1): nothing that runs with raised rights builds a script or a
// command line for a shell: the step's files call no PowerShell, cmd or
// other program.
func TestTheRaisedStepRunsNoScript(t *testing.T) {
	for _, file := range []string{"adminstep.go", "spooler_windows.go", "elevate_windows.go"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := strings.ToLower(string(b))
		for _, word := range []string{"powershell(", "psquote(", "exec.command", "cmd.exe", "encodedcommand(", "\"run(", " run(\""} {
			if strings.Contains(src, word) {
				t.Errorf("%s holds %q", file, word)
			}
		}
	}
}

// The words a step says come back over a pipe of the program's own naming;
// the code alone decides what the app says.
func TestTheStepsCodesAreDistinct(t *testing.T) {
	codes := []int{StepOK, StepProfileMismatch, StepNameTaken, StepDenied, StepFailed, StepRefused, stepCancelled}
	seen := map[int]bool{}
	for _, c := range codes {
		if seen[c] {
			t.Fatalf("code %d twice", c)
		}
		seen[c] = true
	}
}

// The raised step acts for the account that asked, or for any account when
// an administrator's own program asked; a starting program it cannot read
// is refused.
func TestTheStepActsOnlyForTheAccountThatAsked(t *testing.T) {
	for _, c := range []struct {
		a  asker
		ok bool
	}{
		{asker{Known: true, SID: clara}, true},
		{asker{Known: true, SID: "S-1-5-21-2"}, false},
		{asker{Known: true, SID: "S-1-5-21-2", Admin: true}, true},
		{asker{}, false},
		{asker{SID: clara, Admin: true}, false},
	} {
		if err := askerMayAct(c.a, clara); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.a, err)
		}
	}
}

// Another account's folder is read without anything written into it.
func TestReadingAnotherAccountsStateWritesNothing(t *testing.T) {
	dir := t.TempDir()
	if st := ReadState(dir); st.Port < 1024 || !uuidRE.MatchString(st.UUID) {
		t.Fatalf("%+v", st)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("written: %v", entries)
	}
	if err := SaveState(dir, State{Port: 23456, Queue: PrinterName}); err != nil {
		t.Fatal(err)
	}
	if st := ReadState(dir); st.Port != 23456 || st.Queue != PrinterName {
		t.Fatalf("%+v", st)
	}
}

// The step's asker is the process that started it: a process that started
// after the step has only taken over the number of one that ended.
func TestAProcessThatStartedAfterTheStepIsNotItsAsker(t *testing.T) {
	step := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	if a := parentAsker(step.Add(-time.Second), step, clara, false); !a.Known || a.SID != clara || a.Admin {
		t.Fatalf("the asking program: %+v", a)
	}
	for name, a := range map[string]asker{
		"a process with the ended asker's number": parentAsker(step.Add(time.Millisecond), step, "S-1-5-18", true),
		"a start time not read":                   parentAsker(time.Time{}, step, "S-1-5-18", true),
		"the step's own start not read":           parentAsker(step.Add(-time.Second), time.Time{}, "S-1-5-18", true),
	} {
		if a.Known || askerMayAct(a, clara) == nil {
			t.Errorf("%s counts as the asker: %+v", name, a)
		}
	}
}
