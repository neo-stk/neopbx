package calls

import (
	"context"
	"net"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ami"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// amiPort is the manager interface's port of a test's Asterisk with
// Setup.FaxSessions.
const amiPort = 5038

// faxSessions connects to Asterisk's manager interface as the server's
// manager user, once per test, and reads running faxes through it.
func (p *PBX) faxSessions() engine.FaxSessionReader {
	p.amiOnce.Do(func() {
		client := ami.New(ami.Config{Addr: net.JoinHostPort(p.ip, strconv.Itoa(amiPort)), Username: astconf.AMIUser,
			Secret: p.Config.System.AMI.Secret})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); client.Run(ctx, func(ami.Event) {}) }()
		p.t.Cleanup(func() { cancel(); <-done })
		p.ami = &amiReader{s: &ami.FaxSessions{C: client}, c: client}
	})
	return p.ami
}

// AMIConnected reports whether the manager interface of Setup.FaxSessions
// is logged in.
func (p *PBX) AMIConnected() bool { return p.ami != nil && p.ami.c.Connected() }

type amiReader struct {
	s *ami.FaxSessions
	c *ami.Client
}

func (a *amiReader) FaxSession(ctx context.Context, channel string) (engine.FaxSessionState, error) {
	st, err := a.s.Session(ctx, channel)
	if err != nil {
		return engine.FaxSessionState{}, err
	}
	done := st.PagesSent
	if st.Operation == "receive" {
		done = st.PagesRecv
	}
	return engine.FaxSessionState{Page: st.Page, PagesDone: done, RateBPS: st.RateBPS, Negotiated: st.Negotiated, ECM: st.ECM}, nil
}
