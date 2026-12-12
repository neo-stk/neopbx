package faxprinter

import (
	"bytes"
	"context"
	"errors"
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
	State   string `json:"state"`
	Name    string `json:"name,omitempty"`
	Message string `json:"message,omitempty"`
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
	OnRegistered func(in bool, queue string)
	// Fresh makes, keeps and serves a new secret for the printer's address,
	// each time the printer goes into the system; nil where the system's
	// printer takes no secret (Windows). Taking the printer out drops it.
	Fresh func() string
	// Forget drops the secret once the printer is out.
	Forget func()

	mu     sync.Mutex
	status Status
	apply  sync.Mutex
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

func (c *Control) set(s Status) Status {
	// A system's message can quote the printer's address: the secret stays out of it
	s.Message = redact(s.Message, c.Reg.Secret)
	c.mu.Lock()
	c.status = s
	c.mu.Unlock()
	return s
}

func statusOf(err error) Status {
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
		msg = msg[:300]
	}
	return Status{State: StateFailed, Message: strings.TrimPrefix(msg, "faxprinter: ")}
}

// Apply puts the printer in (want) or takes it out; admin uses the system's admin prompt.
func (c *Control) Apply(want, admin bool) Status {
	if c == nil {
		return Status{State: StateOff}
	}
	c.apply.Lock()
	defer c.apply.Unlock()
	if !c.Manage {
		if want {
			return c.set(Status{State: StateReady, Name: PrinterName})
		}
		return c.set(Status{State: StateOff})
	}
	// A name from an earlier time that another account's printer has since:
	// that printer is not this account's to change or remove
	if c.Reg.Queue != "" && c.Setup.Taken(c.Reg) {
		c.Reg.Queue = ""
	}
	if !want {
		remove := c.Setup.Remove
		if admin {
			remove = c.Setup.RemoveAsAdmin
		}
		if err := remove(c.Reg); err != nil {
			st := statusOf(err)
			// Never quietly: the printer is still there and the app says so
			return c.set(Status{State: StateStuck, Name: c.Setup.DisplayName(c.Reg), Message: st.Message})
		}
		if c.OnRegistered != nil {
			c.OnRegistered(false, c.Reg.Queue)
		}
		if c.Fresh != nil && c.Forget != nil {
			c.Forget()
			c.Reg.Secret = ""
		}
		return c.set(Status{State: StateOff})
	}
	if c.Reg.Queue == "" {
		c.Reg.Queue = c.Setup.Pick(c.Reg)
	}
	state, err := c.Setup.State(c.Reg)
	if err != nil && !errors.Is(err, ErrNoSpooler) {
		state = StateMissing
	}
	if errors.Is(err, ErrNoSpooler) {
		return c.set(Status{State: StateNoSpooler})
	}
	// The queue's address takes a new secret each time it goes in, and when
	// the secret was lost the queue there gets the new one
	if state != StateReady || c.Fresh != nil && c.Reg.Secret == "" {
		if c.Fresh != nil {
			c.Reg.Secret = c.Fresh()
		}
		if admin {
			err = c.Setup.AddAsAdmin(c.Reg)
		} else {
			err = c.Setup.Add(c.Reg)
		}
		if err != nil {
			return c.set(statusOf(err))
		}
	}
	// Windows' elevated step may have named the printer itself
	if a, ok := c.Setup.(interface{ Actual(Registration) string }); ok {
		if name := a.Actual(c.Reg); name != "" {
			c.Reg.Queue = name
		}
	}
	if c.OnRegistered != nil {
		c.OnRegistered(true, c.Reg.Queue)
	}
	return c.set(Status{State: StateReady, Name: c.Setup.DisplayName(c.Reg)})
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
