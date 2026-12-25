//go:build calls

package calls_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/engine/hiddencases"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// lineInvitesPerl sends the INVITEs it is given, each one argument, from
// the carrier's address to host:5060.
const lineInvitesPerl = `use IO::Socket::INET;
my $host = shift @ARGV;
my $s = IO::Socket::INET->new(PeerAddr=>$host, PeerPort=>5060, Proto=>"udp") or die "sock $!";
for my $m (@ARGV) { $s->send($m); select(undef, undef, undef, 0.05); }
`

// The line entry of the dial plan hides exactly the callers the engine
// reads as hidden, before the call is in Stasis (#2909).
func TestTheLineEntryHidesTheCallersTheEngineHides(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: aliceBobCarol(),
		Carrier:    &carriersim.Options{},
		Routing:    func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, nil) },
	})
	ctx := pbx.WaitRegistered()
	neo := pbx.Asterisk.IP
	args := []string{"perl", "-e", lineInvitesPerl, neo}
	number := func(i int) string { return fmt.Sprintf("493023125%03d", 900+i) }
	for i, tc := range hiddencases.All {
		var headers strings.Builder
		for name, value := range tc.Headers {
			fmt.Fprintf(&headers, "%s: %s\r\n", name, value)
		}
		sdp := "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40000 RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\n"
		args = append(args, fmt.Sprintf("INVITE sip:%s@%s SIP/2.0\r\nVia: SIP/2.0/UDP 0.0.0.0:5073;branch=z9hG4bKhidden%d;rport\r\nMax-Forwards: 70\r\n"+
			"%sTo: <sip:%s@%s>\r\nCall-ID: hidden-%d@x\r\nCSeq: 1 INVITE\r\nContact: <sip:x@%s:5073>\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s",
			number(i), neo, i, headers.String(), number(i), neo, i, neo, len(sdp), sdp))
	}
	if out, errOut, err := pbx.Carrier.Asterisk().Exec(ctx, args...); err != nil {
		t.Fatal(err, out, errOut)
	}
	time.Sleep(3 * time.Second)
	full, err := pbx.Asterisk.ReadFile(ctx, sandbox.LogDir+"/full.log")
	must(t, err)
	for i, tc := range hiddencases.All {
		at := "[" + number(i) + "@neopbx-trunks:"
		hidden, stays, entered, first := false, false, false, true
		for _, l := range strings.Split(string(full), "\n") {
			switch {
			case !strings.Contains(l, at):
			case strings.Contains(l, `"CALLERID(pres)=prohib"`):
				hidden, first = true, !entered
			case strings.Contains(l, `"NPBX_CALLER_HIDDEN=1"`):
				// Until the call ends (#2933)
				stays = !entered
			case strings.Contains(l, "] Stasis("):
				entered = true
			}
		}
		if !entered || hidden != tc.Hidden || stays != tc.Hidden || !first {
			t.Errorf("%s: in Stasis %v, hidden %v (before it: %v), until the call ends %v, want hidden %v", tc.What, entered, hidden, first, stays, tc.Hidden)
		}
	}
}

// saysWho lists the lines of a phone's SIP trace that name the caller. The
// lines of a sign-in are left out: they name only the phone itself, and their
// random values may begin like a number.
func saysWho(log string, who ...string) []string {
	var lines []string
	for _, l := range strings.Split(log, "\n") {
		if strings.Contains(l, ": Digest ") {
			continue
		}
		for _, w := range who {
			if strings.Contains(l, w) {
				lines = append(lines, strings.TrimSpace(l))
				break
			}
		}
	}
	return lines
}

// No message to a phone holds the number or the name of a caller who hides
// them: not the call that rings, not what Asterisk sends once it is
// answered, passed on or left by a third person, and not what it tells the
// last two of a conference room about each other. It holds without the
// engine's own command to Asterisk too (remembers, #2909).
func TestNoMessageToAPhoneNamesAHiddenCaller(t *testing.T) {
	t.Parallel()
	from := carriersim.PhoneNumber(3)
	who := []string{from[len(from)-9:], "Weber"}
	ways := []struct {
		what   string
		req    carriersim.CallRequest
		hidden bool
	}{
		{"an anonymous From", carriersim.CallRequest{AnonymousFrom: true}, true},
		{"P-Asserted-Identity with Privacy: id", carriersim.CallRequest{Anonymous: true, PAI: true}, true},
		{"From with Privacy: id", carriersim.CallRequest{Privacy: "id"}, true},
		{"nothing hidden", carriersim.CallRequest{PAI: true}, false},
	}
	for _, forgets := range []bool{true, false} {
		t.Run(fmt.Sprintf("the engine's command works %v", forgets), func(t *testing.T) {
			t.Parallel()
			src := &roomSource{room: engine.ConferenceRoom{ID: "r1", Number: "800", Name: "Weekly call", DepartmentID: "d1", Announce: engine.AnnounceNone}}
			setup := conferenceSetup(src)
			rooms := setup.Engine
			for i := range setup.Extensions {
				setup.Extensions[i].Devices[0].Configure = func(c *phonefarm.Config) { c.Updates = true }
			}
			setup.Carrier = &carriersim.Options{}
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(2): "bob", carriersim.AddressDID(3): "bob"})
				d := r.DIDs[carriersim.AddressDID(3)]
				d.Destination = engine.Ref{Kind: engine.DestinationConferenceRoom, ID: "r1"}
				r.DIDs[d.Number] = d
				return r
			}
			setup.Engine = func(p *calls.PBX, c *engine.Config) {
				rooms(p, c)
				if !forgets {
					c.Asterisk = remembers{c.Asterisk}
				}
			}
			setup.PhoneTimeout = 60 * time.Second
			pbx := calls.Start(t, setup)
			pbx.WaitRegistered()
			phones := []string{"a1", "b1", "c1"}
			seen := map[string]int{}
			// said is what the phones' traces say about the caller since the last call
			said := func() []string {
				var out []string
				for _, id := range phones {
					log := pbx.Phone(id).Log()
					for _, l := range saysWho(log[seen[id]:], who...) {
						out = append(out, id+": "+l)
					}
					seen[id] = len(log)
				}
				return out
			}
			check := func(what string, hidden bool) {
				t.Helper()
				if got := said(); hidden && len(got) > 0 || !hidden && len(got) == 0 {
					t.Errorf("%s: %d lines to the phones name the caller:\n%s", what, len(got), strings.Join(got, "\n"))
				}
			}
			for _, w := range ways {
				ctx := pbx.Context()
				w.req.Trunk, w.req.From, w.req.Name, w.req.Tone = carriersim.Address, from, "Max Weber", carriersim.EmergencyTone

				// Bob answers and passes the caller on to carol
				w.req.To = carriersim.AddressDID(2)
				key, err := pbx.Carrier.Call(ctx, w.req)
				must(t, err)
				bob, err := pbx.Phone("b1").WaitCall(ctx)
				must(t, err)
				must(t, bob.Answer(ctx))
				must(t, bob.HearsOnly(ctx, carriersim.EmergencyTone))
				check(w.what+", bob", w.hidden)
				must(t, bob.Transfer(ctx, "203"))
				carol, err := pbx.Phone("c1").WaitCall(ctx)
				must(t, err)
				must(t, carol.Answer(ctx))
				must(t, carol.HearsOnly(ctx, carriersim.EmergencyTone))
				time.Sleep(500 * time.Millisecond)
				check(w.what+", passed on to carol", w.hidden)
				must(t, pbx.Carrier.Hangup(ctx, key))
				must(t, carol.WaitEnded(ctx))

				// The caller in a room with alice and bob; bob leaves
				w.req.To = carriersim.AddressDID(3)
				alice, err := pbx.Phone("a1").Dial(ctx, "800")
				must(t, err)
				must(t, alice.WaitAnswered(ctx))
				bob, err = pbx.Phone("b1").Dial(ctx, "800")
				must(t, err)
				must(t, bob.WaitAnswered(ctx))
				key, err = pbx.Carrier.Call(ctx, w.req)
				must(t, err)
				must(t, alice.Hears(ctx, carriersim.EmergencyTone))
				must(t, bob.Hangup(ctx))
				must(t, alice.StopsHearing(ctx, pbx.Phone("b1").Tone()))
				time.Sleep(time.Second)
				if got := alice.Identity(); w.hidden && forgets && (got.User != "anonymous" || got.DisplayName != "") {
					t.Errorf("%s: the last one in the room sees %+v", w.what, got)
				}
				check(w.what+", the last two of a room", w.hidden)
				must(t, pbx.Carrier.Hangup(ctx, key))
				must(t, alice.Hangup(ctx))
				pbx.AssertIdle(ctx)
			}
		})
	}
}
