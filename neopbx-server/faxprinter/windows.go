package faxprinter

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
)

// Windows puts the printer on Windows' own "Microsoft Print To PDF"
// driver, with no driver to download, writing each printout as a PDF into
// a file in the account's own folder (a local port named by that file),
// and lets only the account print to it (its security descriptor). The
// program takes the file and has Windows' own PDF renderer draw the pages
// (spool_windows.go).
//
// Windows' IPP class driver (Add-Printer -IppURL against the IPP printer
// of this program) was the first choice: Windows adds the printer and
// renders a printout, but its IPP port reads the printer's attributes and
// never sends the job, with nothing in the print logs (tried on the
// GitHub Windows runners, see docs/desktop-fax.md).
//
// Windows adds local printers only for administrators: the one action
// asks for elevation (UAC) once. PowerShell gets its scripts as an encoded
// command (reading a script from standard input it runs it line by line
// and leaves blocks of several lines unfinished).
type Windows struct {
	// Spool is the file the printer writes printouts to now.
	Spool string
	// Target is the spool file in the local AppData (P140): when the printer
	// still writes into the earlier folder, an administrator's step points it
	// there (P140b). "" or Spool when there is nothing to move.
	Target string

	// lister and step stand in for the spooler in the tests: the printer
	// list, and the set-up or remove step with the account's rights or the
	// administrators'
	lister func() []winPrinter
	step   func(s AdminStep, admin bool) stepOutcome
	// profile stands in for Windows' list of profiles: the account's
	// profile folder by its SID
	profile func(sid string) (string, error)
	// descriptor stands in for reading a printer's access list
	descriptor func(name string) (string, error)
	// deleter stands in for deleting a printer with the account's rights
	deleter func(name, sid string) error
}

// MovePending reports a printer that still writes into the earlier folder.
func (w Windows) MovePending() bool {
	return w.Target != "" && !strings.EqualFold(w.Target, w.Spool)
}

// Moved is the set-up once the printer writes into the local folder.
func (w Windows) Moved() Setup {
	return Windows{Spool: w.target(), lister: w.lister, step: w.step, profile: w.profile, descriptor: w.descriptor}
}

// target is the spool file a set-up points the printer at: the local one,
// also while the printer still writes into the earlier folder. The
// elevated step accepts no other (P140).
func (w Windows) target() string {
	if w.Target != "" {
		return w.Target
	}
	return w.Spool
}

// OnTarget reports a pending move that happened elsewhere (an
// administrator's step for the account, its app in another session): the
// account's printer already writes into the local file.
func (w Windows) OnTarget(r Registration) bool {
	return w.MovePending() && Windows{Spool: w.Target}.mine(w.rows(), r) != nil
}

// Move points the account's printer at the local folder, with the
// account's own rights or, with admin, in the elevated step (asking once).
// The printer itself stays, with its queue and whatever waits in it.
func (w Windows) Move(r Registration, admin bool) error {
	to := Windows{Spool: w.Target, lister: w.lister, step: w.step, profile: w.profile, descriptor: w.descriptor}
	if err := to.addStep(r, admin); err != nil {
		return err
	}
	if to.mine(to.rows(), r) == nil {
		return errors.New("faxprinter: the printer did not move")
	}
	return nil
}

// rows is the printer list.
func (w Windows) rows() []winPrinter {
	if w.lister != nil {
		return w.lister()
	}
	return listPrinters()
}

// own finds the account's printer: on its spool file, or on the local one
// when a move is pending and was made elsewhere.
func (w Windows) own(rows []winPrinter, r Registration) *winPrinter {
	if p := w.mine(rows, r); p != nil {
		return p
	}
	if w.MovePending() {
		return Windows{Spool: w.Target}.mine(rows, r)
	}
	return nil
}

// PSQuote quotes a string for PowerShell the way PowerShell's own escaping
// does, for scripts that run with the account's own rights only (the
// printout's render). Nothing raised runs a script (P146c (1)).
func PSQuote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		b.WriteRune(r)
		switch r {
		case '\'', '\u2018', '\u2019', '\u201a', '\u201b':
			b.WriteRune(r)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

var sidRE = regexp.MustCompile(`^S-1-[0-9-]+$`)

// PrinterSDDL is the security descriptor of the account's printer
// (P146a): the account prints to it (SW, PRINTER_ACCESS_USE), and so does
// the system, without which Windows does not create the printer. The
// account may manage every document on it (an inheriting ACE for documents
// with RP, JOB_ACCESS_ADMINISTER), so the program can take out the
// system's print. The administrators keep only the rights to read and
// change the descriptor and to manage documents (LC, SD, WD, WO without
// SW): Windows' own tools refuse them, and the program's elevated steps
// add full rights for them first (TakeRights). The account may also
// delete the printer (SD), so turning the printer off, signing out and
// uninstalling take it out without an administrator; it may not change
// it. App containers of the account (AC) print with it, as Windows'
// default descriptor lets them.
func PrinterSDDL(sid string) (string, error) {
	if !sidRE.MatchString(sid) {
		return "", errors.New("faxprinter: not a security identifier")
	}
	return "O:BAG:SYD:" +
		"(A;;LCSWSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)" +
		"(A;;LCSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)" +
		"(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)" +
		"(A;;SWRCSD;;;" + sid + ")(A;CIIO;GX;;;" + sid + ")(A;OIIO;RPWPSDRC;;;" + sid + ")" +
		"(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)", nil
}

func powershell(script string, timeout time.Duration) (string, string, int) {
	return run("", timeout, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encodedCommand(script))
}

type winPrinter struct{ Name, Port string }

// listPrinters lists the NeoPBX Fax printers the account can see, from the spooler.
func listPrinters() []winPrinter {
	all, err := newSpooler().Printers()
	if err != nil {
		return nil
	}
	var rows []winPrinter
	for _, p := range all {
		if isOurs(p.Name) {
			rows = append(rows, winPrinter{p.Name, p.Port})
		}
	}
	return rows
}

// Printers lists the NeoPBX Fax printers and their ports.
func (w Windows) Printers() []WinPrinter {
	var out []WinPrinter
	for _, p := range w.rows() {
		out = append(out, WinPrinter(p))
	}
	return out
}

// mine finds the account's printer: the one whose port is the account's spool file.
func (w Windows) mine(rows []winPrinter, _ Registration) *winPrinter {
	for i := range rows {
		if strings.EqualFold(rows[i].Port, w.Spool) {
			return &rows[i]
		}
	}
	return nil
}

// Pick is "NeoPBX Fax". Windows adds a printer only in an administrator's
// step, and that step, which sees every printer, names the account's
// "NeoPBX Fax (<account>)" when another account's printer has the plain
// name (addStep): an account may not see a printer it has no
// rights on. The program reads the name back by the port (Actual).
func (w Windows) Pick(Registration) string { return PrinterName }

// Taken reports whether a printer of the account's printer's name writes elsewhere: another account's.
func (w Windows) Taken(r Registration) bool {
	for _, p := range w.rows() {
		if p.Name == r.Queue && !strings.EqualFold(p.Port, w.Spool) && !strings.EqualFold(p.Port, w.target()) {
			return true
		}
	}
	return false
}

// DisplayName is the account's printer's name, or the one it will get.
func (w Windows) DisplayName(r Registration) string {
	if r.Queue != "" {
		return r.Queue
	}
	rows := w.rows()
	if p := w.own(rows, r); p != nil {
		return p.Name
	}
	for _, p := range rows {
		if p.Name == PrinterName {
			return fmt.Sprintf("%s (%s)", PrinterName, r.User)
		}
	}
	return PrinterName
}

// State says whether the account's printer is there.
func (w Windows) State(r Registration) (string, error) {
	rows := w.rows()
	p := w.own(rows, r)
	// Get-Printer leaves out a printer it cannot read at the moment (as while the spooler starts a
	// job): the list is read again before the printer counts as gone, which sets it up anew without its queue
	for i := 0; p == nil && i < 4; i++ {
		time.Sleep(descriptorRetry)
		rows = w.rows()
		p = w.own(rows, r)
	}
	if p == nil {
		var listed []string
		for _, row := range rows {
			listed = append(listed, row.Name+" on "+row.Port)
		}
		return StateMissing, fmt.Errorf("%w: no printer writes into %s (listed: %s)", ErrNotAccounts, w.Spool, strings.Join(listed, "; "))
	}
	// Ready only with a descriptor that can be read and lets nobody but the account, the system and the
	// account's app containers print (P149a), also a printer from before on its earlier port: anything
	// else (Windows' default after a cut-off step, the administrators left with their rights, the
	// descriptor from before) is set up again, which sets the account's descriptor (and makes the move
	// of P140b)
	read := w.descriptor
	if read == nil {
		read = printerDescriptor
	}
	// The spooler refuses a read now and then while it starts a job: a set-up again would take the
	// printer out with its queue, so a read is tried a few times before it counts as unreadable
	sddl, err := read(p.Name)
	for i := 0; err != nil && i < 4; i++ {
		time.Sleep(descriptorRetry)
		sddl, err = read(p.Name)
	}
	if err != nil {
		return StateSetUpAgain, fmt.Errorf("%w: the descriptor of %q cannot be read: %v", ErrNotAccounts, p.Name, err)
	}
	if !OnlyAccountPrints(sddl, r.SID) {
		return StateSetUpAgain, fmt.Errorf("%w: the descriptor of %q is not only %s's: %s", ErrNotAccounts, p.Name, r.SID, sddl)
	}
	return StateReady, nil
}

// descriptorRetry is the wait between reads of a printer's descriptor.
var descriptorRetry = 250 * time.Millisecond

// ErrNotAccounts is why the account's printer is set up: it is not in
// the list, or its descriptor cannot be read or is not the account's.
var ErrNotAccounts = errors.New("faxprinter: the printer is set up again")

// prepare makes the spool folder as the account itself, before any
// elevated step (Windows adds a port only where its folder is), and only
// for the account the program runs as: an administrator setting the
// printer up for another account finds the folder that account's app made.
func (w Windows) prepare(r Registration) {
	if r.SID != "" && r.SID == WindowsSID() {
		_ = os.MkdirAll(filepath.Dir(w.target()), 0o700)
	}
}

// Actual is the name of the account's printer in the system, found by its
// port: the elevated step may have chosen it (a printer of another account
// the account cannot see may have the plain name).
func (w Windows) Actual(r Registration) string {
	if p := w.own(w.rows(), r); p != nil {
		return p.Name
	}
	return ""
}

func encodedCommand(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// runStep runs the administrator's step: with the account's own rights, or
// with the administrators' (asking Windows once, or here when the program
// runs elevated already).
func (w Windows) runStep(s AdminStep, admin bool) stepOutcome {
	if w.step != nil {
		return w.step(s, admin)
	}
	// NEOPBX_FAX_PRINTER_ASK_WINDOWS=1 asks Windows even when the program has the rights already: it adds a
	// prompt, nothing else (the Windows runner's tests take the prompt's way with it)
	// Through the prompt the step acts for the account that asks; for another account (add --account) the
	// administrator runs the program raised
	if admin && !runsElevated() && s.SID != WindowsSID() {
		return stepOutcome{Code: StepRefused, Words: "a step for another account needs a program an administrator started with the rights"}
	}
	if admin && (!runsElevated() || os.Getenv("NEOPBX_FAX_PRINTER_ASK_WINDOWS") == "1") {
		fmt.Fprintln(os.Stderr, "printer: asking Windows for an administrator's rights for the step")
		return elevatedStep(s)
	}
	if admin {
		fmt.Fprintln(os.Stderr, "printer: the administrator's step runs in this program, which has the rights")
	}
	return runAdminStep(newSpooler(), newStepAccount(), s)
}

// addStep points the account's printer at its local spool file, repairs it
// or adds it. A spool file that is not the one in the account's profile (an
// app started with --profile) is said before any step: no step sets a
// printer up on a folder the account named.
func (w Windows) addStep(r Registration, admin bool) error {
	w.prepare(r)
	profile := w.profile
	if profile == nil {
		profile = newStepAccount().Profile
	}
	home, err := profile(r.SID)
	if err != nil {
		return StepError{Code: "step", Detail: "the account's profile: " + err.Error()}
	}
	if local, _ := spoolFiles(home); !strings.EqualFold(local, w.target()) {
		return StepError{Code: "profile_mismatch", Detail: w.target() + " is not " + local}
	}
	return stepError(w.runStep(AdminStep{Action: "add", SID: r.SID, Queue: w.DisplayName(r)}, admin))
}

// Add adds the printer with the account's rights.
func (w Windows) Add(r Registration) error {
	return w.addStep(r, false)
}

// AddAsAdmin adds the printer in the administrator's step, asking Windows
// once.
func (w Windows) AddAsAdmin(r Registration) error {
	if err := w.addStep(r, true); err != nil {
		return err
	}
	if st, _ := w.State(r); st != StateReady {
		return errors.New("faxprinter: the printer did not appear")
	}
	return nil
}

// Remove deletes the account's printer with the account's right to delete
// it (PrinterSDDL). The port stays: only an administrator may delete ports,
// and the next set-up takes it again.
func (w Windows) Remove(r Registration) error {
	p := w.own(w.rows(), r)
	if p == nil {
		return nil
	}
	del := deletePrinter
	if w.deleter != nil {
		del = w.deleter
	}
	if err := del(p.Name, r.SID); err != nil {
		return err
	}
	if w.own(w.rows(), r) != nil {
		return errors.New("faxprinter: the printer is still there")
	}
	return nil
}

// RemoveAsAdmin removes the printer and its port in the administrator's
// step, asking Windows once.
func (w Windows) RemoveAsAdmin(r Registration) error {
	p := w.own(w.rows(), r)
	if p == nil {
		return nil
	}
	// The step removes the account's printers by the account's own spool files: a printer found through
	// a folder that is not the account's is not the step's to remove
	profile := w.profile
	if profile == nil {
		profile = newStepAccount().Profile
	}
	home, err := profile(r.SID)
	if err != nil {
		return StepError{Code: "step", Detail: "the account's profile: " + err.Error()}
	}
	if local, old := spoolFiles(home); !strings.EqualFold(p.Port, local) && !strings.EqualFold(p.Port, old) {
		return StepError{Code: "profile_mismatch", Detail: p.Port + " is not the account's"}
	}
	if err := stepError(w.runStep(AdminStep{Action: "remove", SID: r.SID}, true)); err != nil {
		return err
	}
	if w.own(w.rows(), r) != nil {
		return errors.New("faxprinter: the printer is still there")
	}
	return nil
}

// WindowsSID is the account's security identifier: on Windows Go's user id is the SID.
func WindowsSID() string {
	u, err := user.Current()
	if err != nil || !sidRE.MatchString(u.Uid) {
		return ""
	}
	return u.Uid
}
