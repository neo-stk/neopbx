package ami

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
)

// FaxSession is the state of a fax res_fax runs on a channel, as its
// FAXSession action reports it (docs/fax.md, What Asterisk reports while a
// fax runs). Asterisk 24 with res_fax_spandsp answers it while the fax
// runs: PageNumber is the page going over now and PagesTransmitted or
// PagesReceived the pages that went over whole. DataRate is the speed the
// modems trained at once the machines negotiated, and before that the
// highest speed allowed; ImageResolution stays "0x0" until the machines
// agreed, which is how a caller tells negotiating from sending.
type FaxSession struct {
	Number int
	// Type is "G.711" (audio) or "T.38".
	Type string
	// Operation is "send" or "receive".
	Operation string
	State     string
	Page      int
	PagesSent int
	PagesRecv int
	RateBPS   int
	// Negotiated is set once the machines agreed (the image resolution
	// is known).
	Negotiated bool
	ECM        bool
}

// ErrNoFaxSession is a channel res_fax runs no fax on.
var ErrNoFaxSession = errors.New("ami: no fax session on the channel")

// FaxSessions reads the fax sessions of channels through a Client. It
// remembers each channel's session number, so a poll of a running fax is
// one action.
type FaxSessions struct {
	C *Client

	mu      sync.Mutex
	numbers map[string]int
}

// Session returns the fax session running on the channel with the given
// name ("PJSIP/trk-addr-00000007").
func (f *FaxSessions) Session(ctx context.Context, channel string) (FaxSession, error) {
	f.mu.Lock()
	n, known := f.numbers[channel]
	f.mu.Unlock()
	if known {
		s, err := f.session(ctx, n)
		if err == nil && s.Operation != "" {
			return s, nil
		}
		f.forget(channel)
	}
	n, err := f.find(ctx, channel)
	if err != nil {
		return FaxSession{}, err
	}
	return f.session(ctx, n)
}

// Running reports whether a fax session runs on the file: the file a fax
// is sent from or received into.
func (f *FaxSessions) Running(ctx context.Context, file string) (bool, error) {
	_, runs, err := f.onFile(ctx, file)
	return runs, err
}

// OnFile returns the fax session that runs on the file, and false when none
// does.
func (f *FaxSessions) OnFile(ctx context.Context, file string) (FaxSession, bool, error) {
	n, runs, err := f.onFile(ctx, file)
	if err != nil || !runs {
		return FaxSession{}, false, err
	}
	s, err := f.session(ctx, n)
	if errors.Is(err, ErrNoFaxSession) {
		// It ended between the two questions
		return FaxSession{}, false, nil
	}
	return s, err == nil, err
}

// onFile lists the sessions (FAXSessions) and returns the number of the one
// on the file.
func (f *FaxSessions) onFile(ctx context.Context, file string) (int, bool, error) {
	msgs, err := f.C.Action(ctx, "FAXSessions", func(m Event) bool { return m["EventList"] == "Complete" })
	if err != nil {
		return 0, false, err
	}
	for _, m := range msgs {
		if m.Name() != "FAXSessionsEntry" {
			continue
		}
		for _, name := range strings.Split(m["Files"], ",") {
			if strings.TrimSpace(name) != file {
				continue
			}
			n, err := strconv.Atoi(m["SessionNumber"])
			return n, true, err
		}
	}
	return 0, false, nil
}

// Forget drops what Session remembers of a channel, once its fax ended.
func (f *FaxSessions) Forget(channel string) { f.forget(channel) }

func (f *FaxSessions) forget(channel string) {
	f.mu.Lock()
	delete(f.numbers, channel)
	f.mu.Unlock()
}

// find lists the sessions (FAXSessions) and returns the channel's number.
func (f *FaxSessions) find(ctx context.Context, channel string) (int, error) {
	msgs, err := f.C.Action(ctx, "FAXSessions", func(m Event) bool { return m["EventList"] == "Complete" })
	if err != nil {
		return 0, err
	}
	for _, m := range msgs {
		if m.Name() != "FAXSessionsEntry" || m["Channel"] != channel {
			continue
		}
		n, err := strconv.Atoi(m["SessionNumber"])
		if err != nil {
			continue
		}
		f.mu.Lock()
		if f.numbers == nil {
			f.numbers = map[string]int{}
		}
		f.numbers[channel] = n
		f.mu.Unlock()
		return n, nil
	}
	return 0, ErrNoFaxSession
}

// session reads one session (FAXSession).
func (f *FaxSessions) session(ctx context.Context, n int) (FaxSession, error) {
	msgs, err := f.C.Action(ctx, "FAXSession", func(m Event) bool { return m.Name() == "FAXSession" },
		"SessionNumber: "+strconv.Itoa(n))
	if err != nil {
		return FaxSession{}, err
	}
	for _, m := range msgs {
		if m.Name() == "FAXSession" {
			return parseFaxSession(m), nil
		}
	}
	return FaxSession{}, ErrNoFaxSession
}

func parseFaxSession(m Event) FaxSession {
	num := func(k string) int {
		v, _ := strconv.Atoi(strings.TrimSpace(m[k]))
		return v
	}
	res := strings.TrimSpace(m["ImageResolution"])
	return FaxSession{
		Number: num("SessionNumber"), Type: m["SessionType"], Operation: m["Operation"], State: m["State"],
		Page: num("PageNumber"), PagesSent: num("PagesTransmitted"), PagesRecv: num("PagesReceived"), RateBPS: num("DataRate"),
		Negotiated: res != "" && res != "0x0", ECM: strings.EqualFold(m["ErrorCorrectionMode"], "yes"),
	}
}
