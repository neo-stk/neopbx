package faxprinter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// PrinterName is the printer's name in print dialogs.
const PrinterName = "NeoPBX Fax"

// Registration is what the system needs to know of the printer.
type Registration struct {
	// User is the account: CUPS's user, Windows' account name.
	User string
	// SID is the account's security identifier on Windows.
	SID    string
	Port   int
	Secret string
	// Queue is the printer's name in the system once it was put there:
	// CUPS's queue, Windows' printer. Empty before the first time.
	Queue string
}

// Setup puts the printer into the system and takes it out.
type Setup interface {
	// Pick chooses the printer's name in the system the first time: the
	// plain name, or with the account's name when another account has it.
	Pick(Registration) string
	// Taken reports whether the name the account had (Registration.Queue)
	// is now another account's printer: the account then picks again and
	// never changes or removes that printer.
	Taken(Registration) bool
	// DisplayName is the printer's name in the system's dialogs.
	DisplayName(Registration) string
	// State says whether this account's printer is there with this address.
	State(Registration) (string, error)
	// Add adds it with the account's own rights.
	Add(Registration) error
	// AddAsAdmin is the one action when those rights are not enough: the
	// system's admin prompt, then Add.
	AddAsAdmin(Registration) error
	// Remove takes it out with the account's own rights.
	Remove(Registration) error
	// RemoveAsAdmin takes it out through the system's admin prompt, for
	// when the account's rights were not enough.
	RemoveAsAdmin(Registration) error
}

// The states of the printer in the system.
const (
	StateReady      = "ready"
	StateMissing    = "missing"
	StateNeedsAdmin = "needs-admin"
	StateNoSpooler  = "no-spooler"
	StateOff        = "off"
	StateFailed     = "failed"
	StateCancelled  = "cancelled"
	// StateStuck is a printer that should be out of the system and could
	// not be taken out: the app says so, with the admin prompt as the action.
	StateStuck = "stuck"
	// StateKept is a printer that stays in the system while the person is
	// signed out, because the account may not take it out itself (an
	// administrator added it): what they print waits there.
	StateKept = "kept"
	// StatePortTaken: another program listens on the port the queue sends
	// to, and only the set-up step with the admin prompt points the queue at
	// the port this program moved to (Linux, macOS). Nothing is released
	// until then (P149).
	StatePortTaken = "port-taken"
	// StateSetUpAgain: the account's queue was made before every print was
	// held by default, and only the set-up step with the admin prompt gives
	// it that default (P149a). The gate holds each print until then.
	StateSetUpAgain = "set-up-again"
)

// The errors a Setup answers with.
var (
	ErrNeedsAdmin = errors.New("faxprinter: the account may not add printers")
	ErrNoSpooler  = errors.New("faxprinter: the computer has no print system")
	ErrCancelled  = errors.New("faxprinter: the admin prompt was closed")
)

// Status is the printer's state for the app: one of the states, its name
// when it is there, the reason when it failed.
type Status struct {
	Pending int      `json:"pending"`
	State   string   `json:"state"`
	Name    string   `json:"name,omitempty"`
	Message string   `json:"message,omitempty"`
	Waiting *Waiting `json:"waiting,omitempty"`
	// Lost: printouts the program before this one held when it ended (#1566), until the app took the count
	Lost int `json:"lost,omitempty"`
	// Move: the printer works, and still writes into the earlier folder in the roaming AppData until an
	// administrator points it at the local one (P140b): Settings offers Set up the printer
	Move bool `json:"move,omitempty"`
}

// StampLayout is how the program writes every time: UTC, RFC 3339, with
// milliseconds, also when the source has whole seconds only (CUPS).
const StampLayout = "2006-01-02T15:04:05.000Z"

type Waiting struct {
	Count int    `json:"count"`
	Since string `json:"since,omitempty"`
}

type Delivery struct {
	OfferOnly bool   `json:"offer_only"`
	QueuedAt  string `json:"queued_at,omitempty"`
}

// Control keeps the printer in the system as the app asks: in while the
// app wants it (a person signed in who may send faxes), out otherwise.
type Control struct {
	Setup Setup
	Reg   Registration
	// Manage false only reports: the printer is never added or removed
	// (the conformance tests and runs with a profile of their own).
	Manage bool
	// OnRegistered is told whether the printer is now in the system, and its name there.
	OnRegistered func(in bool, queue string) error
	Fresh        func() string
	SetSecret    func(string)
	// OnMoved is told that the printer now writes into the local folder (P140b), with the set-up from now on.
	OnMoved func(Setup)
	// Log is told why a printer that is there is set up again, once while the reason lasts.
	Log func(line string)

	mu          sync.Mutex
	toldWhy     string
	status      Status
	attempted   bool
	apply       sync.Mutex
	activatedAt time.Time
	// offerIDs are the CUPS jobs taken as waiting ones, by number, with the
	// time each was made: a number CUPS gives out again is another job
	offerIDs map[int32]int32
	// Rotate: the program before this one ended without its cleanup (a crash, a kill): the queue
	// gets a new secret at the next set-up where the account may change it itself (P149a)
	Rotate bool
	// woke is the CUPS job that opened the app, when (the gate, P149)
	woke        int64
	wokeAt      time.Time
	spool       *Spool
	spoolOffers map[uint32]time.Time
	// spoolKnown: the spooler's jobs at the last activation are known
	spoolKnown bool
	clock      func() time.Time
	// moveTried: this run tried the move with the account's own rights once (P140b)
	moveTried bool
}

func (c *Control) AttachSpool(spool *Spool) {
	if !c.Manage {
		return
	}
	spool.Jobs.pause(true, false)
	c.spool = spool
	spool.control = c
}

func (c *Control) now() time.Time {
	if c.clock != nil {
		return c.clock()
	}
	return time.Now()
}

// Status is the last known state.
func (c *Control) Status() Status {
	if c == nil {
		return Status{State: StateOff}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.State == "" {
		return Status{State: StateOff}
	}
	return c.status
}

func (c *Control) Waiting() *Waiting {
	if c == nil {
		return nil
	}
	c.apply.Lock()
	defer c.apply.Unlock()
	return c.waiting()
}

// QueueGone reports whether CUPS answers that the account's queue is no
// longer there (a package's removal took every NeoPBX queue out, #2494):
// nothing can wait in it then. False where that cannot be told: no CUPS,
// no queue name, or CUPS does not answer.
func (c *Control) QueueGone() bool {
	if c == nil {
		return false
	}
	cups, ok := c.Setup.(*CUPS)
	if !ok || cups.Socket == "" || c.Reg.Queue == "" {
		return false
	}
	qs, err := cups.Queues(c.Reg.User)
	if err != nil {
		return false
	}
	for _, q := range qs {
		if q.Name == c.Reg.Queue {
			return false
		}
	}
	return true
}

func (c *Control) waiting() *Waiting {
	if c.spool != nil {
		return c.spoolWaiting()
	}
	cups, ok := c.Setup.(*CUPS)
	if !ok || cups.Socket == "" || c.Reg.Queue == "" {
		return nil
	}
	jobs := c.snapshot(cups)
	if jobs == nil {
		return nil
	}
	count, since, err := waitingSummary(jobs)
	if err != nil {
		return nil
	}
	waiting := &Waiting{Count: count}
	if waiting.Count > 0 {
		waiting.Since = since.UTC().Format(StampLayout)
	}
	return waiting
}

func (c *Control) snapshot(cups *CUPS) map[int32]queuedJob {
	jobs, err := cups.waitingJobs(c.Reg)
	if err != nil {
		return nil
	}
	paused := c.Status().State != StateReady
	now := c.now().Unix()
	for id, job := range jobs {
		if paused || job.created <= 0 || int64(job.created) > now {
			c.markOffer(id, job.created)
		}
	}
	return jobs
}

// offerMax bounds the jobs taken as waiting ones that the program keeps in mind.
const offerMax = 1024

// markOffer notes a job as one that waited; past offerMax the oldest note goes.
func (c *Control) markOffer(id, created int32) {
	if c.offerIDs == nil {
		c.offerIDs = make(map[int32]int32)
	}
	c.offerIDs[id] = created
	if len(c.offerIDs) <= offerMax {
		return
	}
	oldest, first := int32(0), true
	for other, at := range c.offerIDs {
		if other != id && (first || at < c.offerIDs[oldest] || at == c.offerIDs[oldest] && other < oldest) {
			oldest, first = other, false
		}
	}
	delete(c.offerIDs, oldest)
}

func (c *Control) accepting() bool {
	if c == nil || !c.Manage {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.State == StateReady {
		return true
	}
	c.attempted = true
	return false
}

func (c *Control) activate(name string, resuming bool) Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	if resuming {
		c.status = Status{State: StateOff}
	}
	var waiting *Waiting
	for attempt := 0; attempt < 2; attempt++ {
		c.attempted = false
		c.mu.Unlock()
		waiting = c.waiting()
		c.mu.Lock()
		if !c.attempted || waiting == nil {
			break
		}
		waiting = nil
	}
	if c.status.State != StateReady {
		c.activatedAt = c.now()
	}
	c.status = Status{State: StateReady, Name: name, Waiting: waiting}
	return c.status
}

func (c *Control) delivery() *Delivery {
	if c == nil || !c.Manage {
		return nil
	}
	c.apply.Lock()
	defer c.apply.Unlock()
	cups, ok := c.Setup.(*CUPS)
	if !ok {
		return nil
	}
	id, created := processingJob(c.snapshot(cups))
	if created.IsZero() || c.activatedAt.IsZero() {
		return &Delivery{OfferOnly: true}
	}
	marked, known := c.offerIDs[id]
	offer := known && int64(marked) == created.Unix() || !created.After(c.activatedAt) || created.After(c.now())
	// The print that opened the app opens the fax window, though it was printed before the app came (P149)
	if c.wokeByJob(int64(id)) && !created.After(c.now()) {
		offer = false
	}
	return &Delivery{OfferOnly: offer, QueuedAt: created.UTC().Format(StampLayout)}
}

// wokeBy notes the job whose print opened the app. The caller holds no lock of the Control's.
func (c *Control) wokeBy(id int64) {
	if c == nil {
		return
	}
	c.apply.Lock()
	defer c.apply.Unlock()
	c.woke, c.wokeAt = id, c.now()
}

// wokeByJob reports whether a job opened the app a moment ago; the caller holds c.apply.
func (c *Control) wokeByJob(id int64) bool {
	return id != 0 && id == c.woke && c.now().Sub(c.wokeAt) < wokeFor
}

func (c *Control) set(s Status) Status {
	// A system's message can quote the printer's address: the secret stays out of it
	s.Message = redact(s.Message, c.Reg.Secret)
	c.mu.Lock()
	c.status = s
	c.mu.Unlock()
	return s
}

// StepError is a set-up or removal step that failed: Code is what the app
// says in the person's language (P146b (3)): name_taken (another printer
// has the name), profile_mismatch, step (anything else; Detail, Windows'
// own words, goes into the log only).
type StepError struct {
	Code, Detail string
}

func (e StepError) Error() string {
	if e.Detail == "" {
		return "faxprinter: " + e.Code
	}
	return "faxprinter: " + e.Code + ": " + e.Detail
}

func statusOf(err error) Status {
	var step StepError
	if errors.As(err, &step) {
		return Status{State: StateFailed, Message: step.Code}
	}
	switch {
	case errors.Is(err, ErrNeedsAdmin):
		return Status{State: StateNeedsAdmin}
	case errors.Is(err, ErrNoSpooler):
		return Status{State: StateNoSpooler}
	case errors.Is(err, ErrCancelled):
		return Status{State: StateCancelled}
	}
	msg := err.Error()
	if len(msg) > 300 {
		msg = strings.ToValidUTF8(msg[:300], "")
	}
	return Status{State: StateFailed, Message: strings.TrimPrefix(msg, "faxprinter: ")}
}

// Apply puts the printer in (want) or takes it out; admin uses the system's admin prompt.
func (c *Control) Apply(want, admin bool) Status {
	return c.applyPrinter(want, admin, false)
}

func (c *Control) applyPrinter(want, admin, resuming bool) Status {
	if c == nil {
		return Status{State: StateOff}
	}
	// Told once the set-up lock is free: the spool it restarts takes that lock
	var moved Setup
	defer func() {
		if moved != nil && c.OnMoved != nil {
			c.OnMoved(moved)
		}
	}()
	c.apply.Lock()
	defer c.apply.Unlock()
	if !c.Manage {
		if want {
			return c.set(Status{State: StateReady, Name: PrinterName})
		}
		return c.set(Status{State: StateOff})
	}
	if cups, ok := c.Setup.(*CUPS); ok && cups.Socket == "" && cups.Dir != "" {
		cups.Socket = FindCUPSSocket()
	}
	// A name from an earlier time that another account's printer has since:
	// that printer is not this account's to change or remove
	if c.Reg.Queue != "" && c.Setup.Taken(c.Reg) {
		c.Reg.Queue = ""
	}
	if !want {
		// The account's own rights first; the admin prompt only when they are not enough
		err := c.Setup.Remove(c.Reg)
		if admin && errors.Is(err, ErrNeedsAdmin) {
			err = c.Setup.RemoveAsAdmin(c.Reg)
		}
		if err != nil {
			// Windows' own words of a step that failed are for the log, as at the set-up
			var step StepError
			if errors.As(err, &step) && step.Detail != "" {
				c.logf("printer: the remove step failed: %s", redact(step.Detail, c.Reg.Secret))
			} else {
				c.logf("printer: the remove failed: %s", redact(err.Error(), c.Reg.Secret))
			}
			st := statusOf(err)
			// Never quietly: the printer is still there and the app says so
			return c.set(Status{State: StateStuck, Name: c.Setup.DisplayName(c.Reg), Message: st.Message})
		}
		if c.OnRegistered != nil && c.OnRegistered(false, c.Reg.Queue) != nil {
			return c.set(Status{State: StateFailed, Message: "registration_not_saved"})
		}
		if c.SetSecret != nil {
			c.SetSecret("")
			c.Reg.Secret = ""
		}
		return c.set(Status{State: StateOff})
	}
	if c.Reg.Queue == "" {
		c.Reg.Queue = c.Setup.Pick(c.Reg)
	}
	state, err := c.Setup.State(c.Reg)
	// A Windows printer of the account that other accounts may print to (P146b): set up again, and said
	// so while only an administrator's step can do it
	again := state == StateSetUpAgain
	if err != nil && !errors.Is(err, ErrNoSpooler) || again {
		state = StateMissing
	}
	if why := ""; c.Log != nil {
		if errors.Is(err, ErrNotAccounts) {
			why = err.Error()
		}
		if why != "" && why != c.toldWhy {
			c.Log(why)
		}
		c.toldWhy = why
	}
	if errors.Is(err, ErrNoSpooler) {
		return c.set(Status{State: StateNoSpooler})
	}
	move, pending := c.Setup.(mover)
	cups, isCUPS := c.Setup.(*CUPS)
	// A queue made before every print was held by default gets the default (P149a); after an unclean
	// end the queue gets a new secret, where the account may change its queue itself
	if state == StateReady && isCUPS {
		switch {
		case cups.HoldMissing(c.Reg):
			state, again = StateMissing, true
		case c.Rotate && cups.mayAdd(c.Reg.User):
			state = StateMissing
		}
	}
	c.Rotate = false
	// The queue's address takes a new secret each time it goes in, and when
	// the secret was lost the queue there gets the new one
	if state != StateReady || c.Fresh != nil && c.Reg.Secret == "" {
		candidate := c.Reg
		if c.Fresh != nil {
			candidate.Secret = c.Fresh()
		}
		c.logf("printer: setting up (%s, admin %v, %s)", state, admin, setupOf(c.Setup))
		if admin {
			err = c.Setup.AddAsAdmin(candidate)
		} else {
			err = c.Setup.Add(candidate)
		}
		if err != nil {
			var step StepError
			if errors.As(err, &step) && step.Detail != "" {
				c.logf("printer: the set-up step failed: %s", redact(step.Detail, candidate.Secret))
			}
			status := statusOf(err)
			status.Message = redact(status.Message, candidate.Secret)
			// The queue still sends to the port another program took: the set-up step with the
			// admin prompt points it at this program's. A queue from before the hold default, or a
			// Windows printer others may print to, needs the same step once
			if status.State == StateNeedsAdmin {
				switch {
				case isCUPS && cups.Moved(c.Reg):
					status.State = StatePortTaken
				case again:
					status.State = StateSetUpAgain
				}
			}
			return c.set(status)
		}
		c.Reg = candidate
		if c.SetSecret != nil {
			c.SetSecret(candidate.Secret)
		}
		// A set-up while a move was pending put the printer onto the local file: the spool follows
		if pending && move.MovePending() {
			c.Setup = move.Moved()
			moved = c.Setup
		}
	}
	// A printer still writing into the earlier folder is pointed at the local one (P140b): with the
	// account's own rights once a run, in the elevated step whenever asked; until then it works as before
	if pending && move.MovePending() && state == StateReady {
		switch {
		case move.OnTarget(c.Reg):
			// Moved elsewhere meanwhile (an administrator's step, the app in another session): follow it
			c.Setup = move.Moved()
			moved = c.Setup
		case admin || !c.moveTried:
			c.moveTried = c.moveTried || !admin
			c.logf("printer: pointing it at the local folder (admin %v, %s)", admin, setupOf(c.Setup))
			// Refused or cancelled, the printer goes on as it was, and Settings still offers the step
			if move.Move(c.Reg, admin) == nil {
				c.Setup = move.Moved()
				moved = c.Setup
			}
		}
	}
	// Windows' elevated step may have named the printer itself
	if a, ok := c.Setup.(interface{ Actual(Registration) string }); ok {
		if name := a.Actual(c.Reg); name != "" {
			c.Reg.Queue = name
		}
	}
	if c.OnRegistered != nil && c.OnRegistered(true, c.Reg.Queue) != nil {
		return c.set(Status{State: StateFailed, Message: "registration_not_saved"})
	}
	st := c.activate(c.Setup.DisplayName(c.Reg), resuming)
	if move, ok := c.Setup.(mover); ok && move.MovePending() {
		c.mu.Lock()
		c.status.Move = true
		st = c.status
		c.mu.Unlock()
	}
	return st
}

func (c *Control) logf(format string, a ...any) {
	if c.Log != nil {
		c.Log(fmt.Sprintf(format, a...))
	}
}

// setupOf names a set-up for the log: Windows' by the spool file it writes into, and the one it moves to.
func setupOf(s Setup) string {
	if w, ok := s.(Windows); ok {
		if w.MovePending() {
			return "from " + w.Spool + " to " + w.Target
		}
		return "on " + w.Spool
	}
	return fmt.Sprintf("%T", s)
}

// mover is a set-up whose printer may still write into an earlier folder (Windows, P140b).
type mover interface {
	MovePending() bool
	// OnTarget: the account's printer already writes into the local file, moved by another step
	OnTarget(r Registration) bool
	Move(r Registration, admin bool) error
	Moved() Setup
}

// Leave is the person signing out of every phone system: the printer goes
// when the account may take it out, and stays otherwise (an administrator
// added it for the account), with what is printed waiting in the system.
// Either way the program takes no printout until the person is back.
func (c *Control) Leave(admin bool) Status {
	if c == nil {
		return Status{State: StateOff}
	}
	// A queue with prints waiting in it stays, whoever may take it out: they are offered at the next
	// sign-in. Only the person's own Discard or removing the printer in Settings drops them. A queue
	// that cannot be read (a printer Windows is still deleting) goes as before.
	if c.Manage {
		c.apply.Lock()
		in, err := c.Setup.State(c.Reg)
		var waiting *Waiting
		// A queue whose port another program took is still the account's, with its prints
		cups, isCUPS := c.Setup.(*CUPS)
		kept := err == nil && (in == StateReady || in == StateMissing && isCUPS && cups.Moved(c.Reg))
		if kept {
			waiting = c.waiting()
		}
		c.apply.Unlock()
		if kept && waiting != nil && waiting.Count > 0 {
			return c.set(Status{State: StateKept, Name: c.Setup.DisplayName(c.Reg)})
		}
	}
	st := c.Apply(false, admin)
	if st.State != StateStuck || admin {
		return st
	}
	c.apply.Lock()
	defer c.apply.Unlock()
	if s, _ := c.Setup.State(c.Reg); s != StateReady {
		return st
	}
	return c.set(Status{State: StateKept, Name: c.Setup.DisplayName(c.Reg)})
}

// run starts a program with input on standard input, never in its arguments.
func run(input string, timeout time.Duration, name string, args ...string) (string, string, int) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(input)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	hideWindow(cmd)
	err := cmd.Run()
	code := 0
	if err != nil {
		code = -1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			errb.WriteString(err.Error())
		}
	}
	return out.String(), errb.String(), code
}

var safeName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
