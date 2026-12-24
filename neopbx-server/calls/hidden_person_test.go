//go:build calls

package calls_test

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// farSide reads what the Asterisk on the other end of a line or a bridge
// receives from NeoPBX.
type farSide struct {
	a    *sandbox.Asterisk
	from string
	seen int
}

func watchFarSide(t *testing.T, ctx context.Context, a *sandbox.Asterisk, from string) *farSide {
	t.Helper()
	_, err := a.CLI(ctx, "pjsip set logger host "+from)
	must(t, err)
	return &farSide{a: a, from: from}
}

// sipMessage is one message, its start line and its headers.
type sipMessage struct{ start, headers string }

var sipCSeq = regexp.MustCompile(`(?mi)^CSeq: *\d+ (\w+)`)

func (m sipMessage) method() string {
	if f := sipCSeq.FindStringSubmatch(m.headers); f != nil {
		return f[1]
	}
	return ""
}

func (m sipMessage) request() bool { return !strings.HasPrefix(m.start, "SIP/2.0") }

// header returns every value of a header, one per line.
func (m sipMessage) header(name string) string {
	var out []string
	for _, l := range strings.Split(m.headers, "\n") {
		if k, v, ok := strings.Cut(l, ":"); ok && strings.EqualFold(strings.TrimSpace(k), name) {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return strings.Join(out, "\n")
}

// received returns the messages of the calls since the last time.
func (f *farSide) received(t *testing.T, ctx context.Context) []sipMessage {
	t.Helper()
	log, err := f.a.ReadFile(ctx, sandbox.LogDir+"/carrier.log")
	if err != nil {
		log, err = f.a.ReadFile(ctx, sandbox.LogDir+"/full.log")
	}
	must(t, err)
	var out []sipMessage
	for _, b := range strings.Split(log, "<--- ")[1:] {
		head, body, _ := strings.Cut(b, "\n")
		if !strings.HasPrefix(head, "Received SIP") || !strings.Contains(head, ":"+f.from+":") {
			continue
		}
		body = strings.ReplaceAll(body, "\r", "")
		start, rest, _ := strings.Cut(strings.TrimLeft(body, "\n"), "\n")
		headers, _, _ := strings.Cut(rest, "\n\n")
		m := sipMessage{start, headers}
		if k := m.method(); k != "REGISTER" && k != "OPTIONS" && k != "SUBSCRIBE" && k != "NOTIFY" {
			out = append(out, m)
		}
	}
	all := out
	out = out[f.seen:]
	f.seen = len(all)
	return out
}

// later drops the first INVITE and its repeats and returns the rest, with
// how many of them may carry an identity: INVITE, UPDATE and the answers.
func later(t *testing.T, all []sipMessage) (first sipMessage, rest []sipMessage, carry int) {
	t.Helper()
	i := slices.IndexFunc(all, func(m sipMessage) bool { return m.request() && m.method() == "INVITE" })
	if i < 0 {
		t.Fatal("the far side got no INVITE")
	}
	first = all[i]
	for _, m := range all[i+1:] {
		if m.request() && m.method() == "INVITE" && m.header("CSeq") == first.header("CSeq") {
			continue
		}
		if m.method() == "INVITE" && m.start != first.start || m.method() == "UPDATE" {
			carry++
		}
		rest = append(rest, m)
	}
	return first, rest, carry
}

// identityHeaders can say who is on a call beside From and To.
var identityHeaders = []string{"P-Asserted-Identity", "P-Preferred-Identity", "Remote-Party-ID", "Diversion", "Referred-By", "History-Info"}

// hidingSetup is alice, bob and carol and a line whose provider takes a
// hidden call as change says.
func hidingSetup(change func(*engine.Trunk)) calls.Setup {
	setup := outsideSetup(func(r *engine.Routing) {
		for id, tr := range r.Trunks {
			if change != nil {
				change(&tr)
			}
			r.Trunks[id] = tr
		}
	})
	setup.Extensions = append(setup.Extensions, calls.Extension{ID: "carol", Number: "203", Name: "Carol Example", DepartmentID: "d1",
		Devices: []calls.Device{{ID: "c1"}}})
	setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
		var pai bool
		for _, tr := range setup.Routing(p).Trunks {
			pai = tr.NetworkHeader == "pai"
		}
		for i := range cfg.Trunks {
			cfg.Trunks[i].SendPAI = pai
		}
		return nil
	}
	setup.PhoneTimeout = 60 * time.Second
	return setup
}

// throughAll takes an answered call of alice's to the outside through all
// that can happen to it on this side: held, resumed, passed on blind to bob
// and by him with a consultation to carol, who hangs up.
func throughAll(t *testing.T, ctx context.Context, pbx *calls.PBX, alice *phonefarm.Call) {
	t.Helper()
	time.Sleep(time.Second)
	must(t, alice.Hold(ctx))
	time.Sleep(500 * time.Millisecond)
	must(t, alice.Resume(ctx))
	time.Sleep(500 * time.Millisecond)
	must(t, alice.Transfer(ctx, "202"))
	bob, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, bob.Answer(ctx))
	time.Sleep(time.Second)
	must(t, bob.Hold(ctx))
	consult, err := pbx.Phone("b1").Dial(ctx, "203")
	must(t, err)
	carol, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, carol.Answer(ctx))
	must(t, consult.WaitAnswered(ctx))
	must(t, bob.AttendedTransfer(ctx, consult))
	time.Sleep(3 * time.Second)
	must(t, carol.Hangup(ctx))
}

// everybody are the names and internal numbers of the people here, as a
// message would hold them.
var everybody = []string{"Alice", "Bob", "Carol", "sip:201", "sip:202", "sip:203", `"201`, `"202`, `"203`}

// A person here who hides their number stays anonymous to the other side
// until the call ends: no message the line gets after the first INVITE
// names them or anybody the call goes on to, for each way a provider takes
// a hidden call (#2936). An ordinary call and an emergency call go on
// showing the number.
func TestAPersonWhoHidesTheirNumberStaysHiddenUntilTheCallEnds(t *testing.T) {
	t.Parallel()
	mine := strings.TrimPrefix(carriersim.AddressDID(1), "+49")
	for _, tc := range []struct {
		name   string
		change func(*engine.Trunk)
		// sendsPAI: Asterisk writes P-Asserted-Identity on the line
		sendsPAI bool
		// numberInFrom: the provider wants the real number in From, and
		// Privacy: id with it
		numberInFrom bool
	}{
		{"P-Asserted-Identity, anonymous From", nil, true, false},
		{"P-Preferred-Identity, anonymous From", func(tr *engine.Trunk) { tr.NetworkHeader, tr.HidesOnPrivacy = "ppi", true }, false, false},
		{"P-Asserted-Identity, real From with Privacy", func(tr *engine.Trunk) { tr.HideMode = engine.HidePrivacy }, true, true},
		{"no identity header, real From with Privacy", func(tr *engine.Trunk) { tr.NetworkHeader, tr.HideMode = "", engine.HidePrivacy }, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, hidingSetup(tc.change))
			ctx := pbx.WaitRegistered()
			outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
			must(t, err)
			far := watchFarSide(t, ctx, pbx.Carrier.Asterisk(), pbx.Asterisk.IP)
			alice, err := pbx.Phone("a1").Dial(ctx, "#31#"+carriersim.National(pbx.Carrier.Phones()[0].Number))
			must(t, err)
			in, err := outside.WaitCall(ctx)
			must(t, err)
			must(t, in.Ring(ctx))
			time.Sleep(time.Second)
			must(t, in.Answer(ctx))
			must(t, alice.WaitAnswered(ctx))
			throughAll(t, ctx, pbx, alice)
			must(t, in.WaitEnded(ctx))

			first, rest, carry := later(t, far.received(t, ctx))
			if named := saysWho(first.start+"\n"+first.headers, everybody...); len(named) > 0 {
				t.Errorf("the first INVITE names\n%s", strings.Join(named, "\n"))
			}
			if hidden := strings.Contains(first.header("From"), "anonymous.invalid"); hidden == tc.numberInFrom {
				t.Errorf("the first INVITE has From %q", first.header("From"))
			}
			if tc.sendsPAI && carry < 4 {
				// On another line Asterisk has nothing to say later on
				t.Errorf("the line got %d later messages that can name somebody, want 4 or more", carry)
			}
			t.Logf("%d messages after the first INVITE, %d of them can name somebody", len(rest), carry)
			who := append([]string{mine}, everybody...)
			for _, m := range rest {
				text := m.headers
				if tc.numberInFrom {
					// Every message of a call repeats From as the first had it
					text = regexp.MustCompile(`(?m)^(From|To):.*$`).ReplaceAllString(text, "")
					if m.request() && (m.method() == "INVITE" || m.method() == "UPDATE") && m.header("Privacy") != "id" {
						t.Errorf("a later message with the number in From has Privacy %q:\n%s\n%s", m.header("Privacy"), m.start, m.headers)
					}
				}
				named := saysWho(text, who...)
				for _, h := range identityHeaders {
					if v := m.header(h); v != "" {
						named = append(named, h+": "+v)
					}
				}
				if len(named) > 0 {
					t.Errorf("%s (%s) names\n%s", m.start, m.header("CSeq"), strings.Join(named, "\n"))
				}
			}
			pbx.AssertIdle(ctx)
		})
	}

	t.Run("a call that hides nothing and an emergency call", func(t *testing.T) {
		t.Parallel()
		pbx := calls.Start(t, hidingSetup(nil))
		ctx := pbx.WaitRegistered()
		outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
		must(t, err)
		far := watchFarSide(t, ctx, pbx.Carrier.Asterisk(), pbx.Asterisk.IP)
		shows := func(what, number string) {
			t.Helper()
			first, rest, carry := later(t, far.received(t, ctx))
			if !strings.Contains(first.header("From"), number) || !strings.Contains(first.header("P-Asserted-Identity"), number) {
				t.Errorf("%s: From %q, P-Asserted-Identity %q, want %s", what, first.header("From"), first.header("P-Asserted-Identity"), number)
			}
			identified := 0
			for _, m := range append([]sipMessage{first}, rest...) {
				if strings.Contains(strings.ToLower(m.headers), "anonymous") || m.header("Privacy") != "" {
					t.Errorf("%s: a message hides the caller:\n%s\n%s", what, m.start, m.headers)
				}
				if m.header("P-Asserted-Identity") != "" {
					identified++
				}
			}
			if carry == 0 || identified < 2 {
				t.Errorf("%s: %d of %d messages say who is on the call, want the later ones too", what, identified, carry+1)
			}
		}
		alice, err := pbx.Phone("a1").Dial(ctx, carriersim.National(pbx.Carrier.Phones()[0].Number))
		must(t, err)
		in, err := outside.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, alice.WaitAnswered(ctx))
		throughAll(t, ctx, pbx, alice)
		must(t, in.WaitEnded(ctx))
		shows("an ordinary call", mine)

		help, err := pbx.Phone("a1").Dial(ctx, "#31#112")
		must(t, err)
		must(t, help.WaitAnswered(ctx))
		must(t, help.Hold(ctx))
		must(t, help.Resume(ctx))
		time.Sleep(time.Second)
		must(t, help.Hangup(ctx))
		time.Sleep(500 * time.Millisecond)
		sim, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Emergency() })
		must(t, err)
		shows("an emergency call", strings.TrimPrefix(sim.CallerNumber, "+49"))
		pbx.AssertIdle(ctx)
	})
}

// Over a bridge the other server and its phones never learn who called
// either, also when they pass the call on over there (#2936).
func TestAPersonWhoHidesTheirNumberStaysHiddenOverABridge(t *testing.T) {
	t.Parallel()
	hamburg, berlin := startBridgedAs(t, nil,
		func(s *calls.Setup) {
			s.PhoneTimeout = 60 * time.Second
			s.Extensions = append(s.Extensions, calls.Extension{ID: "hugo", Number: "202", Name: "Hugo Hamburg", Devices: []calls.Device{{ID: "h2"}}})
		},
		func(s *calls.Setup) {
			s.PhoneTimeout = 60 * time.Second
			s.Extensions[0].Devices[0].Configure = func(c *phonefarm.Config) { c.Updates = true }
			s.Extensions = append(s.Extensions, calls.Extension{ID: "berta", Number: "302", Name: "Berta Berlin",
				Devices: []calls.Device{{ID: "b2", Configure: func(c *phonefarm.Config) { c.Updates = true }}}})
		})
	ctx := hamburg.Context()
	far := watchFarSide(t, ctx, berlin.Asterisk, hamburg.Asterisk.IP)
	who := []string{"Hanna", "Hugo", "sip:201", "sip:202", "sip:9201", "sip:9202", `"201`, `"202`, `"9201`, `"9202`}
	for _, hides := range []bool{true, false} {
		dialled := "8301"
		if hides {
			dialled = "#31#8301"
		}
		hanna, err := hamburg.Phone("h1").Dial(ctx, dialled)
		must(t, err)
		bernd, err := berlin.Phone("b1").WaitCall(ctx)
		must(t, err)
		must(t, bernd.Answer(ctx))
		must(t, hanna.WaitAnswered(ctx))
		time.Sleep(time.Second)
		must(t, hanna.Hold(ctx))
		must(t, hanna.Resume(ctx))
		must(t, hanna.Transfer(ctx, "202"))
		hugo, err := hamburg.Phone("h2").WaitCall(ctx)
		must(t, err)
		must(t, hugo.Answer(ctx))
		time.Sleep(time.Second)
		must(t, bernd.Transfer(ctx, "302"))
		berta, err := berlin.Phone("b2").WaitCall(ctx)
		must(t, err)
		must(t, berta.Answer(ctx))
		time.Sleep(time.Second)
		kept := keptCallers(t, ctx, berlin.Asterisk)
		must(t, hugo.Hangup(ctx))
		must(t, berta.WaitEnded(ctx))

		first, rest, carry := later(t, far.received(t, ctx))
		told := append(saysWho(berlin.Phone("b1").Log(), who...), saysWho(berlin.Phone("b2").Log(), who...)...)
		told = append(told, saysWho(kept, "Hanna", "Hugo", "201", "202")...)
		for _, m := range rest {
			for _, l := range saysWho(m.headers, who...) {
				// The first INVITE carries the number marked private, for
				// the other server's blocks
				told = append(told, m.start+": "+l)
			}
		}
		answers := slices.ContainsFunc(rest, func(m sipMessage) bool { return !m.request() && m.method() == "UPDATE" })
		if carry < 2 || !answers {
			t.Errorf("hides %v: %d later messages can name somebody, an answer to the other server among them: %v", hides, carry, answers)
		}
		if hides && (len(told) > 0 || first.header("Privacy") != "id" || !strings.Contains(kept, "anonymous")) {
			t.Errorf("the other server was told\n%s\nand keeps\n%s\nthe first INVITE:\n%s", strings.Join(told, "\n"), kept, first.headers)
		}
		if !hides && len(told) == 0 {
			t.Error("the other server never learned who calls although nobody hides")
		}
	}
	hamburg.AssertIdle(ctx)
	berlin.AssertIdle(ctx)
}
