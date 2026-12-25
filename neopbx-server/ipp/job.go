package ipp

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"
)

// Job is a document to print.
type Job struct {
	// Name is unique to the job, so it is found again after a lost answer.
	Name   string
	Format string
	Media  string
	// TwoSided turns the sheet over its long edge.
	TwoSided bool
	Copies   int
	// Write writes the document. It may run more than once, and writes the
	// same each time.
	Write func(w io.Writer) error
	// Sheets is how many sides the document has, for how long it may take.
	Sheets int
}

// State is how far a job got at the printer.
type State int

// The states of a job.
const (
	// StateWaiting is a job the printer has and has not finished.
	StateWaiting State = iota
	// StateEmpty is a job made whose document never arrived.
	StateEmpty
	// StateDone is a job printed.
	StateDone
	// StateStopped is a job somebody cancelled at the printer or the printer
	// gave up.
	StateStopped
	// StateGone is a job the printer does not know (any more).
	StateGone
)

// Status is a job as the printer reports it.
type Status struct {
	State State
	// Cancelled tells a job somebody cancelled from one the printer gave up.
	Cancelled bool
	// Printed is whether any sheet came out; false also when the printer does
	// not say and Known is false.
	Printed, Known bool
	// Started is whether the printer works on it already.
	Started bool
	// Untouched is whether the printer says for certain that it never began with
	// it; false also when it does not say.
	Untouched bool
	Reasons   []string
}

func (j Job) template() []Attr {
	a := []Attr{AKw("media", j.Media)}
	if j.TwoSided {
		a = append(a, AKw("sides", "two-sided-long-edge"))
	} else {
		a = append(a, AKw("sides", "one-sided"))
	}
	if j.Copies > 1 {
		a = append(a, AInt("copies", int32(j.Copies)))
	}
	// The pages are laid out for the paper already
	return append(a, AKw("print-scaling", "none"))
}

func (c *Client) user() string {
	if c.As != "" {
		return c.As
	}
	return "NeoPBX"
}

// Create makes a job without its document and answers its number. Nothing is
// printed yet, so a lost answer costs an empty job at most.
func (c *Client) Create(ctx context.Context, j Job) (int32, error) {
	m := c.request(OpCreateJob, AName("requesting-user-name", c.user()), AName("job-name", j.Name))
	m.Groups = append(m.Groups, Group{Tag: TagJob, Attrs: j.template()})
	a, _, err := c.do(ctx, m, nil)
	if IsStatus(err, statusAttributes) {
		// A printer that refuses what it could ignore takes the job plain
		m = c.request(OpCreateJob, AName("requesting-user-name", c.user()), AName("job-name", j.Name))
		m.Groups = append(m.Groups, Group{Tag: TagJob, Attrs: []Attr{AKw("media", j.Media)}})
		a, _, err = c.do(ctx, m, nil)
	}
	if err != nil {
		return 0, err
	}
	return jobID(a)
}

func jobID(a *Message) (int32, error) {
	id := ToInt32(a.Find(TagJob, "job-id").First())
	if id <= 0 {
		return 0, ErrNotPrinter
	}
	return id, nil
}

// ErrMaybe is a document of which something left without an answer: the printer
// may have it, or printed some of it.
var ErrMaybe = errors.New("ipp: the printer may have the document")

// Send gives a job made by Create its document.
func (c *Client) Send(ctx context.Context, id int32, j Job) error {
	m := c.request(OpSendDocument, AInt("job-id", id), AName("requesting-user-name", c.user()), AMime("document-format", j.Format), ABool("last-document", true))
	_, sent, err := c.do(ctx, m, &j)
	return maybe(sent, err)
}

// Print sends a job in one request, for a printer without Create-Job, and
// answers its number.
func (c *Client) Print(ctx context.Context, j Job) (int32, error) {
	m := c.request(OpPrintJob, AName("requesting-user-name", c.user()), AName("job-name", j.Name), AMime("document-format", j.Format))
	m.Groups = append(m.Groups, Group{Tag: TagJob, Attrs: j.template()})
	a, sent, err := c.do(ctx, m, &j)
	if err != nil {
		return 0, maybe(sent, err)
	}
	return jobID(a)
}

// Deliver makes a job at the printer and sends its document, in the way the
// printer knows.
func (c *Client) Deliver(ctx context.Context, j Job, i Info) (int32, error) {
	if !i.Does(OpCreateJob) || !i.Does(OpSendDocument) {
		return c.Print(ctx, j)
	}
	id, err := c.Create(ctx, j)
	if err != nil {
		return 0, err
	}
	return id, c.Send(ctx, id, j)
}

func maybe(sent bool, err error) error {
	var refused *StatusError
	if err == nil || !sent || errors.As(err, &refused) || errors.Is(err, ErrLogin) || errors.Is(err, ErrPlainLogin) {
		return err
	}
	return errors.Join(ErrMaybe, err)
}

var jobAttributes = []string{"job-id", "job-name", "job-state", "job-state-reasons", "job-impressions-completed", "job-media-sheets-completed", "time-at-processing"}

// Status asks how far a job is. A printer that does not know it answers
// StateGone.
func (c *Client) Status(ctx context.Context, id int32) (Status, error) {
	a, _, err := c.do(ctx, c.request(OpGetJobAttributes, AInt("job-id", id), AName("requesting-user-name", c.user()), AKw("requested-attributes", jobAttributes...)), nil)
	if IsStatus(err, statusNotFound, statusGone) {
		return Status{State: StateGone}, nil
	}
	if err != nil {
		return Status{}, err
	}
	for _, g := range a.Groups {
		if g.Tag == TagJob {
			return statusOf(g), nil
		}
	}
	return Status{}, ErrNotPrinter
}

func statusOf(g Group) Status {
	find := func(n string) *Attr {
		for i := range g.Attrs {
			if g.Attrs[i].Name == n {
				return &g.Attrs[i]
			}
		}
		return nil
	}
	s := Status{Reasons: reasons(find("job-state-reasons"))}
	for _, n := range []string{"job-impressions-completed", "job-media-sheets-completed"} {
		if v, ok := find(n).First().(int32); ok {
			s.Known, s.Printed = true, s.Printed || v > 0
		}
	}
	if at := find("time-at-processing"); at != nil {
		s.Untouched = at.Tag == TagNoValue && !s.Printed
	}
	state := ToInt32(find("job-state").First())
	s.Started = state == 5 || state == 6
	switch state {
	case 7:
		s.State, s.Cancelled = StateStopped, true
	case 8:
		s.State = StateStopped
	case 9:
		s.State = StateDone
	default:
		if slices.Contains(s.Reasons, "job-incoming") || slices.Contains(s.Reasons, "job-data-insufficient") {
			s.State = StateEmpty
		}
	}
	return s
}

// FindJob looks for a job by its name among those the printer still knows.
func (c *Client) FindJob(ctx context.Context, name string) (id int32, found bool, err error) {
	for _, which := range []string{"not-completed", "completed"} {
		a, _, err := c.do(ctx, c.request(OpGetJobs, AName("requesting-user-name", c.user()), AInt("limit", 200), AKw("which-jobs", which), AKw("requested-attributes", "job-id", "job-name")), nil)
		if err != nil {
			return 0, false, err
		}
		for _, g := range a.Groups {
			if g.Tag != TagJob {
				continue
			}
			one := &Message{Groups: []Group{g}}
			if one.Find(TagJob, "job-name").Str() == name {
				if id := ToInt32(one.Find(TagJob, "job-id").First()); id > 0 {
					return id, true, nil
				}
			}
		}
	}
	return 0, false, nil
}

// Cancel takes a job back.
func (c *Client) Cancel(ctx context.Context, id int32) error {
	_, _, err := c.do(ctx, c.request(OpCancelJob, AInt("job-id", id), AName("requesting-user-name", c.user())), nil)
	return err
}

// Later reports a refusal that passes: the printer is busy or takes no jobs
// right now.
func Later(err error) bool {
	return errors.Is(err, ErrUnreachable) || IsStatus(err, statusBusy, statusNotAccepting, 0x0500, 0x0502, 0x0504, 0x0505)
}

// WrongFormat reports a document the printer does not take in its format.
func WrongFormat(err error) bool { return IsStatus(err, statusFormat, 0x0411, 0x0412) }

// RanSince reports whether the printer has been on without a restart for d. A
// printer that does not say how long it runs answers false.
func (i Info) RanSince(d time.Duration) bool { return i.UpTime > 0 && i.UpTime > d }
