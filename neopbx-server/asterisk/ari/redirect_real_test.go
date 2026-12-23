//go:build asterisk

package ari

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// redirectSide is a real or a fake Asterisk with the phones dev-a1 and
// dev-b1.
type redirectSide struct {
	port asterisk.Port
	// dial makes dev-a1 call and returns the channel in the application.
	dial func() asterisk.ChannelID
	// wait is how long events may take.
	wait time.Duration
}

// play runs the redirects the fake models and writes down each answer and
// what became of the channel.
func (s redirectSide) play(t *testing.T, ctx context.Context) []string {
	t.Helper()
	var out []string
	redirect := func(what string, id asterisk.ChannelID, endpoint string) {
		t.Helper()
		for len(s.port.Events()) > 0 {
			<-s.port.Events()
		}
		err := s.port.Redirect(ctx, id, endpoint)
		status := 0
		var e *asterisk.Error
		if errors.As(err, &e) {
			status = e.Status
		}
		// The channel's end, or nothing within the time
		line := fmt.Sprintf("%s %q: status %d", what, endpoint, status)
		after := time.After(s.wait)
		for {
			select {
			case ev := <-s.port.Events():
				ch, ok := asterisk.ChannelOf(ev)
				if !ok || ch.ID != id {
					continue
				}
				switch ev := ev.(type) {
				case asterisk.StasisEnd:
					line += ", left the application"
				case asterisk.ChannelDestroyed:
					out = append(out, fmt.Sprintf("%s, ended with %d", line, ev.Cause))
					return
				}
				continue
			case <-after:
			}
			break
		}
		out = append(out, line)
	}
	id := s.dial()
	for _, ep := range []string{"", "dev-b1", "/dev-b1", "PJSIP/", "IAX2/dev-b1", "PJSIP/dev-nobody", "pjsip/dev-b1"} {
		redirect("ring", id, ep)
	}
	redirect("gone", id, "PJSIP/dev-b1")
	redirect("sip address", s.dial(), "PJSIP/sip:202@203.0.113.9")
	id = s.dial()
	if err := s.port.Ring(ctx, id); err != nil {
		t.Fatal(err)
	}
	redirect("hears ringing", id, "PJSIP/dev-b1")
	id = s.dial()
	if err := s.port.Answer(ctx, id); err != nil {
		t.Fatal(err)
	}
	redirect("answered", id, "PJSIP/dev-b1")
	if err := s.port.Hangup(ctx, id, asterisk.CauseNormal); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestRealRedirectIsWhatTheFakeDoes plays the same redirects on the real
// Asterisk and on the fake: the same answers, and the same end of the call.
func TestRealRedirectIsWhatTheFakeDoes(t *testing.T) {
	if sandboxAsteriskIP == "" {
		return // an Asterisk of one's own has no phones for the test
	}
	ctx := t.Context()
	// The dialplan of the phones names the application neopbx.
	c := realClientFor(t, asterisk.AppName)
	s, err := sandbox.Current()
	if err != nil {
		t.Fatal(err)
	}
	farm := phonefarm.New(t, phonefarm.WithRegistrar(sandboxAsteriskIP+":5060"), phonefarm.WithIP(s.IP))
	a, b := farm.Phone("dev-a1", phonefarm.Password(redirectPassword)), farm.Phone("dev-b1", phonefarm.Password(redirectPassword))
	for _, p := range []*phonefarm.Phone{a, b} {
		if err := p.Register(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var calls []*phonefarm.Call
	real := redirectSide{port: c, wait: time.Second, dial: func() asterisk.ChannelID {
		call, err := a.Dial(ctx, "202")
		if err != nil {
			t.Fatal(err)
		}
		calls = append(calls, call)
		evs := waitFor(t, c, "StasisStart", func(ev asterisk.Event) bool { return ev.Kind() == "StasisStart" })
		return evs[len(evs)-1].(asterisk.StasisStart).Channel.ID
	}}.play(t, ctx)
	for i, call := range calls[:3] {
		if call.Status() != 302 {
			t.Errorf("the phone's call %d got status %d, want 302", i+1, call.Status())
		}
	}

	f := fake.New(clock.NewManual(time.Now()), fake.Options{})
	phone := f.AddPhone("dev-a1", asterisk.Party{}, fake.Behaviour{})
	f.AddPhone("dev-b1", asterisk.Party{}, fake.Behaviour{})
	faked := redirectSide{port: f, dial: func() asterisk.ChannelID { return phone.Dial("202") }, wait: 10 * time.Millisecond}.play(t, ctx)
	if !slices.Equal(real, faked) {
		t.Errorf("the fake differs from Asterisk\nAsterisk %q\nfake     %q", real, faked)
	}
	t.Logf("%q", real)
}
