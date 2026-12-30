//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// wordlessProvider is a provider inside the sandbox that sends nothing back until from, and
// from then on answers everything after takes: checks, and calls with 200.
type wordlessProvider struct {
	t     *testing.T
	conn  net.PacketConn
	takes time.Duration
	start time.Time

	mu    sync.Mutex
	from  time.Time
	seen  []string // the calls' requests, each once, with the address dialled
	taken map[string]bool
}

func newWordlessProvider(t *testing.T, ip string, takes time.Duration) *wordlessProvider {
	t.Helper()
	conn, err := net.ListenPacket("udp4", net.JoinHostPort(ip, "0"))
	must(t, err)
	t.Cleanup(func() { conn.Close() })
	p := &wordlessProvider{t: t, conn: conn, takes: takes, start: time.Now(), taken: map[string]bool{}}
	go p.serve()
	return p
}

func (p *wordlessProvider) port() int { return p.conn.LocalAddr().(*net.UDPAddr).Port }

// comesBack has it answer from after d on.
func (p *wordlessProvider) comesBack(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.from = time.Now().Add(d)
}

func (p *wordlessProvider) requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.seen...)
}

func (p *wordlessProvider) serve() {
	b := make([]byte, 65535)
	for {
		n, from, err := p.conn.ReadFrom(b)
		if err != nil {
			return
		}
		m, err := sbc.ParseMessage(append([]byte(nil), b[:n]...))
		if err != nil || !m.Request {
			continue
		}
		p.mu.Lock()
		up := !p.from.IsZero() && time.Now().After(p.from)
		once := m.Method + " " + m.CallID()
		if m.Method != "OPTIONS" && !p.taken[once] {
			p.seen = append(p.seen, fmt.Sprintf("%.0f %s", time.Since(p.start).Seconds(), m.Method))
		}
		if up {
			p.taken[once] = true
		}
		p.mu.Unlock()
		if !up || m.Method == "ACK" {
			continue
		}
		answer := sbc.Response(m, 200, "OK")
		if m.Method == "INVITE" {
			host, _, _ := net.SplitHostPort(p.conn.LocalAddr().String())
			sdp := fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 %s\r\ns=-\r\nc=IN IP4 %s\r\nt=0 0\r\nm=audio 9 RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\n", host, host)
			answer = sbc.ResponseWith(m, 200, "OK", []string{fmt.Sprintf("Contact: <sip:p@%s>", p.conn.LocalAddr()), "Content-Type: application/sdp"}, []byte(sdp))
		}
		time.AfterFunc(p.takes, func() { _, _ = p.conn.WriteTo(answer, from) })
	}
}

// An emergency call and a line whose server sends nothing back, on a real Asterisk
// (#3262): it goes on after four seconds, comes back to the line while the other one only
// rings, and in the end goes to the address of a line Asterisk refuses, whose provider
// needs longer than Asterisk waits for a check.
func TestAnEmergencyCallAndALineThatSaysNothing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		rings    carriersim.Trunk // the other line only rings
		only     bool             // there is no other line
		back     time.Duration    // after the call began, 0 for never
		takes    time.Duration
		line     string
		from, to time.Duration // when the call is answered
	}{
		"the other line answers":           {line: calls.TrunkRegistration, from: 4 * time.Second, to: 9 * time.Second},
		"it is back while the other rings": {rings: carriersim.Registration, back: 20 * time.Second, line: calls.TrunkAddress, from: 20 * time.Second, to: 75 * time.Second},
		"its provider is slow":             {only: true, back: time.Nanosecond, takes: 3500 * time.Millisecond, line: calls.TrunkAddress, from: 7 * time.Second, to: 14 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var routing *engine.Routing
			pbx := calls.Start(t, checksLines(calls.Setup{
				Extensions: failsafeUsers(),
				Carrier:    &carriersim.Options{RingEmergency: tc.rings},
				Routing: func(p *calls.PBX) *engine.Routing {
					routing = calls.SimRouting(p, nil)
					routing.EmergencyRing = 15 * time.Second
					if tc.only {
						delete(routing.Trunks, calls.TrunkRegistration)
					}
					return routing
				},
			}))
			rctx := pbx.WaitRegistered()
			provider := newWordlessProvider(t, pbx.Sandbox.IP, tc.takes)
			line := routing.Trunks[calls.TrunkAddress]
			line.Address = fmt.Sprintf("sip:%s:%d", pbx.Sandbox.IP, provider.port())
			routing.Trunks[calls.TrunkAddress] = line
			if !tc.only {
				provider.comesBack(0) // for the first check
			} else {
				provider.comesBack(tc.back)
			}
			_, err := pbx.Reconfigure(rctx, func(cfg *astconf.Config) {
				for i := range cfg.Trunks {
					if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
						tr.Host, tr.Port, tr.QualifySeconds = pbx.Sandbox.IP, provider.port(), 600
					}
				}
			})
			must(t, err)
			must(t, calls.CheckTrunkHosts(pbx.Config, []string{pbx.Sandbox.IP, pbx.Carrier.IP()}))
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
			defer cancel()
			want := map[bool]string{true: "Unavail", false: "Avail"}[tc.only] // its check runs out when it is slow
			waitContact(ctx, t, pbx, calls.TrunkAddress, want)
			if !tc.only {
				provider.comesBack(time.Hour)
				if tc.back > 0 {
					provider.comesBack(tc.back)
				}
			}
			began := time.Now()
			out, err := pbx.Phone("b1").Dial(ctx, "112")
			must(t, err)
			must(t, out.WaitAnswered(ctx))
			took := time.Since(began)
			t.Logf("answered after %s; the silent provider saw %q", took, provider.requests())
			if took < tc.from || took > tc.to {
				t.Errorf("answered after %s, want between %s and %s", took, tc.from, tc.to)
			}
			must(t, out.Hangup(ctx))
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			if rec.Outcome != engine.OutcomeAnswered || rec.TrunkID != tc.line {
				t.Errorf("the record says %s on line %q, want answered on %q", rec.Outcome, rec.TrunkID, tc.line)
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}

// Both servers of the only line say nothing, and the second one is back after 20 seconds, as
// the first has its turn with a ring time of a minute: Asterisk's check finds it, and it has
// the call within seconds, not after that minute.
func TestAServerThatIsBackHasTheCallWhileAnotherSaysNothing(t *testing.T) {
	t.Parallel()
	const back = 20 * time.Second
	var routing *engine.Routing
	pbx := calls.Start(t, checksLines(calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			routing = calls.SimRouting(p, nil)
			routing.EmergencyRing = time.Minute
			delete(routing.Trunks, calls.TrunkRegistration)
			line := routing.Trunks[calls.TrunkAddress]
			line.Second = true
			routing.Trunks[calls.TrunkAddress] = line
			return routing
		},
	}))
	rctx := pbx.WaitRegistered()
	first, second := newWordlessProvider(t, pbx.Sandbox.IP, 0), newWordlessProvider(t, pbx.Sandbox.IP, 0)
	first.comesBack(0) // for their first check
	second.comesBack(0)
	_, err := pbx.Reconfigure(rctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
				tr.Host, tr.Port, tr.QualifySeconds = pbx.Sandbox.IP, first.port(), 600
				tr.Second = &astconf.TrunkServer{Host: pbx.Sandbox.IP, Port: second.port()}
			}
		}
	})
	must(t, err)
	must(t, calls.CheckTrunkHosts(pbx.Config, []string{pbx.Sandbox.IP, pbx.Carrier.IP()}))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	waitContact(ctx, t, pbx, calls.TrunkAddress, "Avail")
	waitContact(ctx, t, pbx, calls.TrunkAddress+engine.SecondServerSuffix, "Avail")
	first.comesBack(time.Hour)
	second.comesBack(back)
	began := time.Now()
	out, err := pbx.Phone("b1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	took := time.Since(began)
	t.Logf("answered after %s; the first server saw %q, the second %q", took, first.requests(), second.requests())
	if took < back-time.Second || took > back+15*time.Second {
		t.Errorf("answered after %s, want it within 15 seconds after the server was back at %s", took, back)
	}
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("the record says %s", rec.Outcome)
	}
	pbx.AssertIdle(pbx.Context())
}

// A provider needs 12 seconds for its first word, to a check too, so Asterisk refuses its line. The
// very last dial of an emergency call, by the line's address, waits for it: as the only line, and
// as the last of two when the other one refuses the call.
func TestTheVeryLastDialWaitsForASlowProvider(t *testing.T) {
	t.Parallel()
	for name, only := range map[string]bool{"the only line": true, "the last of two": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var routing *engine.Routing
			carrier := &carriersim.Options{}
			if !only {
				carrier.RefuseEmergency = carriersim.Registration
			}
			pbx := calls.Start(t, checksLines(calls.Setup{
				Extensions: failsafeUsers(),
				Carrier:    carrier,
				Routing: func(p *calls.PBX) *engine.Routing {
					routing = calls.SimRouting(p, nil)
					if only {
						delete(routing.Trunks, calls.TrunkRegistration)
					}
					return routing
				},
			}))
			rctx := pbx.WaitRegistered()
			provider := newWordlessProvider(t, pbx.Sandbox.IP, 12*time.Second)
			provider.comesBack(0)
			line := routing.Trunks[calls.TrunkAddress]
			line.Address = fmt.Sprintf("sip:%s:%d", pbx.Sandbox.IP, provider.port())
			routing.Trunks[calls.TrunkAddress] = line
			_, err := pbx.Reconfigure(rctx, func(cfg *astconf.Config) {
				for i := range cfg.Trunks {
					if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
						tr.Host, tr.Port, tr.QualifySeconds = pbx.Sandbox.IP, provider.port(), 600
					}
				}
			})
			must(t, err)
			must(t, calls.CheckTrunkHosts(pbx.Config, []string{pbx.Sandbox.IP, pbx.Carrier.IP()}))
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
			defer cancel()
			waitContact(ctx, t, pbx, calls.TrunkAddress, "Unavail")
			began := time.Now()
			out, err := pbx.Phone("b1").Dial(ctx, "112")
			must(t, err)
			must(t, out.WaitRinging(ctx))
			must(t, out.WaitAnswered(ctx))
			t.Logf("answered after %s; the slow provider saw %q", time.Since(began), provider.requests())
			must(t, out.Hangup(ctx))
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			if rec.Outcome != engine.OutcomeAnswered || rec.TrunkID != calls.TrunkAddress {
				t.Errorf("the record says %s on line %q, want answered on the slow one", rec.Outcome, rec.TrunkID)
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}
