//go:build !windows

package faxprinter

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os/user"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/paper"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
)

// localCUPS prints through the CUPS of this computer, with the client the
// server prints with.
type localCUPS struct {
	dial func(ctx context.Context) (net.Conn, error)
	as   string
}

var errNoCUPS = errors.New("faxprinter: this computer has no CUPS")

func newLocalSystem() localSystem {
	c := localCUPS{dial: func(ctx context.Context) (net.Conn, error) {
		socket := FindCUPSSocket()
		if socket == "" {
			return nil, errNoCUPS
		}
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}}
	if u, err := user.Current(); err == nil {
		c.as = u.Username
	}
	return c
}

func (c localCUPS) client(printer string) *ipp.Client {
	return &ipp.Client{Address: ipp.Address{Host: "localhost", Port: 631, Path: "/printers/" + url.PathEscape(printer)}, Dial: c.dial, As: c.as}
}

// cupsFax is the printer-type bit of a queue that sends faxes.
const cupsFax = 0x40000

func (c localCUPS) Printers(ctx context.Context) ([]LocalPrinter, error) {
	list, err := (&ipp.Client{Address: ipp.Address{Host: "localhost", Port: 631, Path: "/"}, Dial: c.dial, As: c.as}).Queues(ctx)
	if err != nil {
		return nil, err
	}
	out := []LocalPrinter{}
	for _, q := range list {
		// Not our own printer, which would send the fax out again, and no
		// queue that writes files or faxes
		if q.Name == "NeoPBX_Fax" || strings.HasPrefix(q.Name, "NeoPBX_Fax_") || q.Type&cupsFax != 0 || strings.HasPrefix(q.Device, "cups-pdf:") {
			continue
		}
		label := q.Info
		if label == "" {
			label = q.Name
		}
		out = append(out, LocalPrinter{Name: q.Name, Label: ipp.Clean(label, 80), Model: q.Model})
	}
	return out, nil
}

func (c localCUPS) Ready(ctx context.Context, printer string) string {
	info, err := c.client(printer).Info(ctx)
	switch {
	case ipp.IsStatus(err, statusNotFound):
		return "missing"
	case err != nil:
		return "stopped"
	case info.Stopped || !info.Accepting:
		return localReason(info.Reasons)
	}
	return ""
}

func localReason(reasons []string) string {
	if r := ipp.ReasonOf(reasons); r != "" {
		return r
	}
	return "stopped"
}

func (c localCUPS) Give(ctx context.Context, j LocalJob, name string, number func(uint32, bool) error) (bool, error) {
	pages, err := localPages(j)
	if err != nil {
		return false, err
	}
	p := c.client(j.Printer)
	info, err := p.Info(ctx)
	if err != nil {
		return true, err
	}
	job, err := paper.Lay(pages, info, paper.Options{TwoSided: j.TwoSided, Copies: j.Copies})
	if err != nil {
		return true, err
	}
	job.Name = name
	id, err := p.Create(ctx, job)
	if err != nil {
		return true, err
	}
	if err := number(uint32(id), false); err != nil {
		_ = p.Cancel(ctx, id)
		return true, err
	}
	err = p.Send(ctx, id, job)
	var refused *ipp.StatusError
	if errors.As(err, &refused) || errors.Is(err, ipp.ErrDocument) || err != nil && !errors.Is(err, ipp.ErrMaybe) {
		// CUPS prints nothing of a document it has not got whole, and nothing
		// where no byte of it left
		_ = p.Cancel(ctx, id)
		return true, err
	}
	return false, err
}

func (c localCUPS) Cancel(ctx context.Context, e localEntry) (bool, error) {
	if e.Job == 0 {
		return true, nil // its document never left
	}
	p := c.client(e.Printer)
	st, err := p.Status(ctx, int32(e.Job))
	if err != nil || st.State == ipp.StateGone {
		return false, err
	}
	if st.State != ipp.StateWaiting && st.State != ipp.StateEmpty {
		return st.Untouched, nil
	}
	if err := p.Cancel(ctx, int32(e.Job)); err != nil {
		return false, err
	}
	// Asked after it ended: it may have begun until then
	after, err := p.Status(ctx, int32(e.Job))
	return err == nil && after.State == ipp.StateStopped && after.Untouched, nil
}

func (c localCUPS) Follow(ctx context.Context, e localEntry) (LocalState, bool, error) {
	if e.Job == 0 {
		// Made without an answer: its document never left
		return LocalState{}, true, nil
	}
	p := c.client(e.Printer)
	st, err := p.Status(ctx, int32(e.Job))
	if err != nil {
		return LocalState{}, false, err
	}
	switch st.State {
	case ipp.StateDone:
		return LocalState{localPrinted, ""}, false, nil
	case ipp.StateEmpty:
		if !e.Taken {
			_ = p.Cancel(ctx, int32(e.Job))
			return LocalState{}, true, nil
		}
	case ipp.StateStopped:
		if st.Cancelled {
			return LocalState{localFailed, "cancelled_there"}, false, nil
		}
		return LocalState{localUnsure, ""}, false, nil
	case ipp.StateGone:
		// CUPS keeps its finished jobs; one it dropped came out unless it was
		// lost with the document
		if e.Taken && time.Since(e.At) > time.Minute {
			return LocalState{localPrinted, ""}, false, nil
		}
		return LocalState{localUnsure, ""}, false, nil
	}
	info, err := p.Info(ctx)
	if err != nil {
		return LocalState{}, false, err
	}
	if info.Stopped || slices.ContainsFunc(info.Reasons, func(r string) bool { return strings.HasSuffix(r, "-error") }) {
		return LocalState{localPrinting, localReason(info.Reasons)}, false, nil
	}
	return LocalState{localPrinting, ""}, false, nil
}
