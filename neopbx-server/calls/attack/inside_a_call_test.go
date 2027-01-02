//go:build calls

package attack_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// TestWhatIsSentInsideACallHasAnAllowance: of forty transfer requests a phone
// sends at once ten are answered at most and two more each second; over TLS
// the phone is told to wait. A number dialled key by key with INFO and a caller who is
// put on hold again and again have room, the call goes on after all of it,
// and it ends as soon as the phone hangs up.
func TestWhatIsSentInsideACallHasAnAllowance(t *testing.T) {
	for _, tls := range []bool{false, true} {
		name := "UDP"
		if tls {
			name = "TLS"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := calls.Start(t, calls.Setup{PhoneTimeout: time.Minute, Extensions: []calls.Extension{
				{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
				{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1", SRTP: tls,
					Configure: func(c *phonefarm.Config) { c.DTMF = phonefarm.DTMFInfo }}}},
			}})
			ctx := p.Context()
			ok := func(what string, err error) {
				t.Helper()
				if err != nil {
					t.Fatalf("%s: %v", what, err)
				}
			}
			out, err := p.Phone("a1").Dial(ctx, "202")
			ok("the call", err)
			in, err := p.Phone("b1").WaitCall(ctx)
			ok("the call at bob's phone", err)
			ok("the answer", in.Answer(ctx))
			ok("alice hears bob", out.HearsOnly(ctx, p.Phone("b1").Tone()))

			begin := time.Now()
			ok("sixty keys", in.SendDTMF(ctx, strings.Repeat("123456", 10)))
			for range 10 {
				ok("hold", in.Hold(ctx))
				ok("resume", in.Resume(ctx))
			}
			if took := time.Since(begin); took > 15*time.Second {
				t.Errorf("sixty keys and ten holds took %s", took)
			}

			var mu sync.Mutex
			var wg sync.WaitGroup
			answered, told := 0, 0
			short, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			begin = time.Now()
			for i := range 40 {
				wg.Go(func() {
					err := in.Transfer(short, strconv.Itoa(700+i)) // numbers nobody has
					var status *phonefarm.StatusError
					mu.Lock()
					defer mu.Unlock()
					switch {
					case err == nil:
						answered++
					case errors.As(err, &status) && status.Code == 503:
						told++
					}
				})
			}
			wg.Wait()
			// One that has to give the password again counts twice
			if most := 10 + 2*(int(time.Since(begin).Seconds())+1); answered < 1 || answered > most {
				t.Errorf("%d of 40 transfer requests answered, want 1 to %d", answered, most)
			}
			if tls != (told > 0) {
				t.Errorf("%d requests were told to wait", told)
			}

			ok("alice hears bob after it", out.HearsOnly(ctx, p.Phone("b1").Tone()))
			ok("bob hears alice after it", in.HearsOnly(ctx, p.Phone("a1").Tone()))
			begin = time.Now()
			ok("the hang-up", in.Hangup(ctx))
			ok("the end at alice's phone", out.WaitEnded(ctx))
			if took := time.Since(begin); took > 3*time.Second {
				t.Errorf("the hang-up took %s", took)
			}
		})
	}
}

// inside sends count requests of a method a phone would send inside its call,
// each sent once, twenty at a time, and counts the answers by their status;
// took is how long the sending took. change may write the Request-URI's
// number, the To number, the Call-ID and Asterisk's tag differently, and says
// whether a new port sends.
func inside(t *testing.T, p *calls.PBX, c *phonefarm.Call, method string, count int, change func(i int, r *insideRequest)) (answers map[int]int, took time.Duration) {
	t.Helper()
	ip, _, err := net.SplitHostPort(p.Phone("b1").Addr())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	answers = map[int]int{}
	began := time.Now()
	var conn *net.UDPConn
	for i := range count {
		callID, ours, theirs := c.Dialog()
		r := insideRequest{number: "201", to: "201", callID: callID, tag: theirs, newPort: i == 0}
		change(i, &r)
		if r.newPort {
			conn, err = net.DialUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip)}, mustUDP(t, p.Asterisk.IP+":5060"))
			if err != nil {
				t.Fatal(err)
			}
			from := conn
			_ = from.SetReadDeadline(time.Now().Add(4 * time.Second))
			wg.Go(func() {
				defer from.Close()
				buf := make([]byte, 65535)
				for {
					n, err := from.Read(buf)
					if err != nil {
						return
					}
					if status, ok := strings.CutPrefix(string(buf[:n]), "SIP/2.0 "); ok {
						code, _ := strconv.Atoi(status[:3])
						mu.Lock()
						answers[code]++
						mu.Unlock()
					}
				}
			})
		}
		local := conn.LocalAddr().String()
		fmt.Fprintf(conn, "%s sip:%s@%s SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=z9hG4bKin%d%d;rport\r\nMax-Forwards: 70\r\n"+
			"From: <sip:dev-b1@%s>;tag=%s\r\nTo: <sip:%s@%s>;tag=%s\r\nCall-ID: %s\r\nCSeq: %d %s\r\nContact: <sip:dev-b1@%s>\r\n"+
			"Refer-To: <sip:%d@%s>\r\nContent-Length: 0\r\n\r\n",
			method, r.number, p.Asterisk.IP, local, time.Now().UnixNano(), i, p.Asterisk.IP, ours, r.to, p.Asterisk.IP, r.tag, r.callID, 1000+i, method, local,
			700+i%100, p.Asterisk.IP)
		if i%20 == 19 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	took = time.Since(began)
	wg.Wait()
	return answers, took
}

type insideRequest struct {
	number, to, callID, tag string
	newPort                 bool
}

// TestARequestCountsForItsCallHoweverItIsWritten: the allowance is the call's,
// whatever the case of its tag. A request that names no call that is there
// gets 481. Calls to emergency numbers have one allowance more for the whole
// server, and a phone's 112 call beside it is held and resumed. A lamp's
// subscription is renewed.
func TestARequestCountsForItsCallHoweverItIsWritten(t *testing.T) {
	p := calls.Start(t, calls.Setup{PhoneTimeout: 2 * time.Minute, Carrier: &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, nil) },
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			// Wide limits: Asterisk has the emergency numbers only with some
			cfg.RequestLimit = astconf.RequestLimit{AddressPerSecond: 1000, PhonePerSecond: 1000}
			return nil
		},
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1", Mailbox: true}}},
			{ID: "carol", Number: "203", Name: "Carol Example", Devices: []calls.Device{{ID: "c1"}}},
		}})
	ctx := p.Context()
	ok := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	lamp, err := p.Phone("b1").SubscribeMWI(ctx)
	ok("the lamp's subscription", err)
	out, err := p.Phone("a1").Dial(ctx, "202")
	ok("the call", err)
	in, err := p.Phone("b1").WaitCall(ctx)
	ok("the call at bob's phone", err)
	ok("the answer", in.Answer(ctx))
	ok("alice hears bob", out.HearsOnly(ctx, p.Phone("b1").Tone()))
	total := func(answers map[int]int) (n int) {
		for _, k := range answers {
			n += k
		}
		return n
	}

	// Another Call-ID, first: these don't count for the call
	for _, method := range []string{"REFER", "INFO", "INVITE", "MESSAGE"} {
		got, _ := inside(t, p, in, method, 5, func(i int, r *insideRequest) { r.number, r.callID = "112", fmt.Sprintf("other-%d", i) })
		if got[481] != 5 || total(got) != 5 {
			t.Errorf("%s with another Call-ID: answers %v, want 481 for each of 5", method, got)
		}
	}

	// The tag in forty spellings
	got, took := inside(t, p, in, "REFER", 40, func(i int, r *insideRequest) {
		tag, letter := []byte(r.tag), 0
		for k, b := range tag {
			if b >= 'a' && b <= 'z' {
				if i>>(letter%6)&1 == 1 {
					tag[k] = b - 'a' + 'A'
				}
				letter++
			}
		}
		r.tag = string(tag)
	})
	if n, most := total(got), 10+2*(int(took.Seconds())+1); n < 5 || n > most {
		t.Errorf("forty spellings of one tag: answers %v, want 5 to %d", got, most)
	}

	help, err := p.Phone("c1").Dial(ctx, "112")
	ok("the emergency call", err)
	ok("its answer", help.WaitAnswered(ctx))
	ok("carol hears the service", help.HearsOnly(ctx, carriersim.EmergencyTone))
	done := make(chan struct{})
	go func() {
		defer close(done)
		got, took = inside(t, p, in, "INFO", 1200, func(i int, r *insideRequest) { r.to, r.newPort = "112", i%20 == 0 })
	}()
	for i := range 10 {
		one, cancel := context.WithTimeout(ctx, 3*time.Second)
		ok(fmt.Sprintf("hold %d of the emergency call", i+1), help.Hold(one))
		ok(fmt.Sprintf("resume %d of the emergency call", i+1), help.Resume(one))
		cancel()
	}
	<-done
	t.Logf("requests that say 112: answers %v, sent in %s", got, took)
	if n, most := total(got), 150+300+120*(int(took.Seconds())+1); n < 400 || n > most {
		t.Errorf("1200 requests that say 112, from 60 ports: answers %v, want 400 to %d", got, most)
	}

	// Texts have a limit of their own, but only under their name
	got, took = inside(t, p, in, "message", 300, func(int, *insideRequest) {})
	if n, most := total(got), 150+20*(int(took.Seconds())+1); n > most {
		t.Errorf("300 requests that are nearly texts: answers %v, want at most %d", got, most)
	}
	ok("carol hears the service after it", help.HearsOnly(ctx, carriersim.EmergencyTone))
	ok("alice hears bob after it", out.HearsOnly(ctx, p.Phone("b1").Tone()))
	ok("the lamp's subscription is renewed", lamp.Refresh(ctx))
	ok("the end of the emergency call", help.Hangup(ctx))
	// Alice hangs up: Bob's phone doesn't take part any more
	ok("the hang-up", out.Hangup(ctx))
	_, err = p.WaitEnded(ctx, "c1")
	ok("the end of the call", err)
}
