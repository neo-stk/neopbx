package faxprinter

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The administrator's step for the Windows printer (P146c (1)): a
// subcommand of this program, `admin-step add|remove --sid S-1-… [--queue
// NAME]`, run with raised rights. Its arguments are typed and checked here,
// never taken as script text: the account by its SID, the queue name only
// if it is one of the printer's two names, the account's folders from
// Windows' own list of profiles. The printer work goes through the
// spooler's API (spooler_windows.go).

// The step's exit codes: one per cause, so the app can say each in its own
// words (P146c (3)).
const (
	StepOK              = 0
	StepProfileMismatch = 2
	StepNameTaken       = 3
	StepDenied          = 4
	StepFailed          = 5
	StepRefused         = 6

	// stepCancelled is no exit code: the person closed Windows' prompt
	stepCancelled = -1
)

// AdminStep is one run of the administrator's step.
type AdminStep struct {
	// Action is "add" (set up, move or repair) or "remove".
	Action string
	// SID is the account the printer is for.
	SID string
	// Queue is the name the app asks for (add only): the plain name or the
	// account's, nothing else.
	Queue string
}

// Args are the step's arguments on the command line, after the program.
func (s AdminStep) Args() []string {
	args := []string{"admin-step", s.Action, "--sid", s.SID}
	if s.Action == "add" {
		args = append(args, "--queue", s.Queue)
	}
	return args
}

var errStepArgs = errors.New("faxprinter: the administrator's step takes add|remove --sid S-1-… [--queue NAME] [--report PIPE]")

// reportPipeRE is the only kind of path the step writes its words to: a pipe
// of this program's own naming, never a file.
var reportPipeRE = regexp.MustCompile(`^\\\\\.\\pipe\\neopbx-step-[0-9a-f]{32}$`)

// ParseAdminStep reads the step's arguments (after "admin-step"): the
// action, a SID, a queue name for add, and the pipe it says its words on.
func ParseAdminStep(args []string) (AdminStep, string, error) {
	if len(args) == 0 || (args[0] != "add" && args[0] != "remove") {
		return AdminStep{}, "", errStepArgs
	}
	s := AdminStep{Action: args[0]}
	report := ""
	rest := args[1:]
	for len(rest) > 0 {
		if len(rest) < 2 {
			return AdminStep{}, "", errStepArgs
		}
		switch rest[0] {
		case "--sid":
			s.SID = rest[1]
		case "--queue":
			s.Queue = rest[1]
		case "--report":
			report = rest[1]
		default:
			return AdminStep{}, "", errStepArgs
		}
		rest = rest[2:]
	}
	if !sidRE.MatchString(s.SID) || (s.Action == "add") != (s.Queue != "") {
		return AdminStep{}, "", errStepArgs
	}
	if report != "" && !reportPipeRE.MatchString(report) {
		return AdminStep{}, "", errStepArgs
	}
	return s, report, nil
}

// asker is what Windows says of the process that started the raised step.
type asker struct {
	// Known is false when the starting process could not be read (it ended, or refused): the step refuses.
	Known bool
	// SID is the starting process's account.
	SID string
	// Admin is true when its token has the Administrators group enabled.
	Admin bool
}

// parentAsker is the asker read from the process that started the step,
// with both processes' start times. A parent that started after the step is
// not the one that started it: that one ended and another process got its
// number. It counts as unknown, as does a start time that was not read.
func parentAsker(parentStart, selfStart time.Time, sid string, admin bool) asker {
	if parentStart.IsZero() || selfStart.IsZero() || parentStart.After(selfStart) || sid == "" {
		return asker{}
	}
	return asker{Known: true, SID: sid, Admin: admin}
}

// askerMayAct reports whether the raised step may act for sid (P146c
// follow-up): through the prompt only for the account that asked; for
// another account only when an administrator's own program asked (an
// administrator who runs add --account).
func askerMayAct(a asker, sid string) error {
	switch {
	case !a.Known:
		return errors.New("the program that asked for the step is not known")
	case a.SID == sid || a.Admin:
		return nil
	}
	return errors.New("the step acts only for the account that asked, or for an administrator")
}

// QueueNames are the two names the account's printer may have: the plain
// one, or the account's when another account's printer has that one.
func QueueNames(user string) [2]string {
	return [2]string{PrinterName, fmt.Sprintf("%s (%s)", PrinterName, user)}
}

// stepPrinter is a printer as the spooler lists it.
type stepPrinter struct{ Name, Port string }

// stepJob is a job in a printer's queue: its id and the account that sent it.
type stepJob struct {
	ID   uint32
	User string
}

// stepSpooler is the spooler's API as the step uses it.
type stepSpooler interface {
	Printers() ([]stepPrinter, error)
	Descriptor(name string) (string, error)
	SetDescriptor(name, sddl string) error
	PortExists(port string) (bool, error)
	AddPort(port string) error
	DeletePort(port string) error
	AddPrinter(name, port, sddl string) error
	SetPort(name, port string) error
	Jobs(name string) ([]stepJob, error)
	DeleteJob(name string, id uint32) error
	DeletePrinter(name string) error
}

// stepAccount is what Windows says about an account, by its SID.
type stepAccount interface {
	// Profile is the account's profile folder from Windows' list of profiles.
	Profile(sid string) (string, error)
	// User is the account's name without its domain.
	User(sid string) (string, error)
	// PlainFolders checks that each folder from the profile down is a plain
	// folder, with no link or junction on the way.
	PlainFolders(profile string, parts []string) error
}

var (
	localSpoolParts = []string{"AppData", "Local", "NeoPBX", "fax-printer", "spool"}
	oldSpoolParts   = []string{"AppData", "Roaming", "NeoPBX", "fax-printer", "spool"}
)

// spoolFiles are the account's spool file and the one from before the move
// (P140), from its profile (Windows paths, whatever system the tests run on).
func spoolFiles(profile string) (local, old string) {
	profile = strings.TrimRight(profile, `\`)
	return profile + `\` + strings.Join(localSpoolParts, `\`) + `\printout.pdf`,
		profile + `\` + strings.Join(oldSpoolParts, `\`) + `\printout.pdf`
}

// adminsFull gives the administrators every right on the printer while the
// step works on it (the account's descriptor leaves them only to read and
// change it, P146a).
const adminsFull = "(A;;LCSWSDRCWDWO;;;BA)"

// stepWait is the pause between tries to remove a port the spooler still holds.
var stepWait = 500 * time.Millisecond

// stepOutcome is the step's exit code and, for a failure, Windows' words.
type stepOutcome struct {
	Code  int
	Words string
}

func failed(err error) stepOutcome {
	if errors.Is(err, errStepDenied) {
		return stepOutcome{StepDenied, err.Error()}
	}
	return stepOutcome{StepFailed, err.Error()}
}

// errStepDenied marks a refusal by Windows (access denied).
var errStepDenied = errors.New("access denied")

// runAdminStep does the step with the spooler and the account's facts.
func runAdminStep(sp stepSpooler, acct stepAccount, s AdminStep) stepOutcome {
	profile, err := acct.Profile(s.SID)
	if err != nil {
		return failed(fmt.Errorf("the account's profile: %w", err))
	}
	local, old := spoolFiles(profile)
	if s.Action == "remove" {
		return removeStep(sp, local, old)
	}
	user, err := acct.User(s.SID)
	if err != nil {
		return failed(fmt.Errorf("the account's name: %w", err))
	}
	names := QueueNames(user)
	if s.Queue != names[0] && s.Queue != names[1] {
		return stepOutcome{StepRefused, "the queue name is not one of the printer's two names"}
	}
	if err := acct.PlainFolders(profile, localSpoolParts); err != nil {
		return failed(err)
	}
	return addStep(sp, s.SID, user, s.Queue, names, local, old)
}

func isOurs(name string) bool { return strings.HasPrefix(name, PrinterName) }

// addStep sets the account's printer up on its local spool file: a printer
// from before is repaired in place with its queue (P140b, P146b), else one
// is added under the asked name, or the account's when that is taken.
func addStep(sp stepSpooler, sid, user, queue string, names [2]string, local, old string) stepOutcome {
	sddl, err := PrinterSDDL(sid)
	if err != nil {
		return failed(err)
	}
	printers, err := sp.Printers()
	if err != nil {
		return failed(err)
	}
	var own *stepPrinter
	for i, p := range printers {
		if isOurs(p.Name) && (strings.EqualFold(p.Port, local) || strings.EqualFold(p.Port, old)) {
			own = &printers[i]
			break
		}
	}
	if own == nil {
		// One from before on a redirected AppData's file: only if its descriptor is the account's
		for i, p := range printers {
			port := strings.ToLower(p.Port)
			if !isOurs(p.Name) || strings.HasSuffix(port, `\appdata\local\neopbx\fax-printer\spool\printout.pdf`) ||
				!strings.HasSuffix(port, `\neopbx\fax-printer\spool\printout.pdf`) {
				continue
			}
			if d, err := sp.Descriptor(p.Name); err == nil && OnlyAccountPrints(d, sid) {
				own = &printers[i]
				break
			}
		}
	}
	name, added := "", false
	if own != nil {
		name = own.Name
		// Every other account cut off first, with the rights the step needs (P146c (2)); only then their
		// jobs go, so no print of theirs can arrive after
		if err := sp.SetDescriptor(name, sddl+adminsFull); err != nil {
			return failed(err)
		}
		jobs, err := sp.Jobs(name)
		if err != nil {
			return failed(err)
		}
		for _, j := range jobs {
			if !sameAccount(j.User, user) {
				if err := sp.DeleteJob(name, j.ID); err != nil {
					return failed(err)
				}
			}
		}
		if !strings.EqualFold(own.Port, local) {
			if err := ensurePort(sp, local); err != nil {
				return failed(err)
			}
			if err := sp.SetPort(name, local); err != nil {
				return failed(err)
			}
		}
	} else {
		taken := func(n string) bool {
			for _, p := range printers {
				if strings.EqualFold(p.Name, n) {
					return true
				}
			}
			return false
		}
		// Another account's printer of either name is never touched
		name = queue
		if taken(name) {
			name = names[1]
		}
		if taken(name) {
			return stepOutcome{StepNameTaken, "both of the printer's names are taken"}
		}
		if err := ensurePort(sp, local); err != nil {
			return failed(err)
		}
		// With the account's descriptor from its first moment (P149a)
		if err := sp.AddPrinter(name, local, sddl); err != nil {
			return failed(err)
		}
		added = true
	}
	// The port of the account's printer from before the move goes once no printer uses it
	removeUnusedPort(sp, old)
	// Last: the account's descriptor (P146a). A printer just added whose rights could not be set does not stay
	if err := sp.SetDescriptor(name, sddl); err != nil {
		if added {
			_ = sp.DeletePrinter(name)
		}
		return failed(err)
	}
	return stepOutcome{Code: StepOK}
}

// removeStep removes the account's printers, on its spool file or the one
// from before, whatever their descriptor lets others do (P146b (4)), and
// their ports once the spooler lets go of them.
func removeStep(sp stepSpooler, local, old string) stepOutcome {
	printers, err := sp.Printers()
	if err != nil {
		return failed(err)
	}
	for _, p := range printers {
		if !isOurs(p.Name) || (!strings.EqualFold(p.Port, local) && !strings.EqualFold(p.Port, old)) {
			continue
		}
		if err := sp.DeletePrinter(p.Name); err != nil {
			// A descriptor without the administrators' delete right: take it, then delete. The administrators
			// become the owner: Windows lets the step set no other owner, also not the one there was
			d, derr := sp.Descriptor(p.Name)
			if derr != nil || sp.SetDescriptor(p.Name, sddlWithOwner(d, "BA")+adminsFull) != nil || sp.DeletePrinter(p.Name) != nil {
				return failed(err)
			}
		}
	}
	removeUnusedPort(sp, local)
	removeUnusedPort(sp, old)
	return stepOutcome{Code: StepOK}
}

func ensurePort(sp stepSpooler, port string) error {
	ok, err := sp.PortExists(port)
	if err != nil || ok {
		return err
	}
	return sp.AddPort(port)
}

// removeUnusedPort removes a port no printer uses, trying for a few seconds
// while the spooler still holds it; one left behind is taken again later.
func removeUnusedPort(sp stepSpooler, port string) {
	for i := 0; i < 10; i++ {
		if ok, err := sp.PortExists(port); err != nil || !ok {
			return
		}
		printers, err := sp.Printers()
		if err != nil {
			return
		}
		for _, p := range printers {
			if strings.EqualFold(p.Port, port) {
				return
			}
		}
		if sp.DeletePort(port) == nil {
			return
		}
		time.Sleep(stepWait)
	}
}

// sameAccount compares a job's user with the account's name, as Windows
// names it (case does not matter; a domain prefix is left out).
func sameAccount(jobUser, user string) bool {
	if i := strings.LastIndexByte(jobUser, '\\'); i >= 0 {
		jobUser = jobUser[i+1:]
	}
	return strings.EqualFold(jobUser, user)
}

// stepError is what the app makes of the step's exit code and words: one
// code per cause (P146c (3)); Windows' words go into the log only.
func stepError(o stepOutcome) error {
	switch o.Code {
	case StepOK:
		return nil
	case StepProfileMismatch:
		return StepError{Code: "profile_mismatch", Detail: o.Words}
	case StepNameTaken:
		return StepError{Code: "name_taken", Detail: o.Words}
	case StepDenied:
		return fmt.Errorf("%w: %s", ErrNeedsAdmin, o.Words)
	case stepCancelled:
		return fmt.Errorf("%w (%s)", ErrCancelled, o.Words)
	}
	words := o.Words
	if words == "" {
		words = fmt.Sprintf("the administrator's step ended with %d", o.Code)
	}
	return StepError{Code: "step", Detail: words}
}
