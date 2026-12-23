//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// changingCallerPerl calls from the carrier's address and then says again
// and again who the caller is, one change after the other, until the call
// ends: with a request of its own (UPDATE, from the first ringing on, or
// INVITE, once the call is answered) and in its answers to what NeoPBX
// sends. Its arguments are host, called number, Call-ID, method, the
// identity headers of the first INVITE and those of each change. It prints
// how many changes NeoPBX took and how many requests it answered.
const changingCallerPerl = `use strict; use IO::Socket::INET; use IO::Select;
sub now { open(my $f, "<", "/proc/uptime") or die; return (split / /, <$f>)[0]; } # the image has no Time::HiRes
my ($host, $to, $cid, $method, $first, @changes) = @ARGV;
for ($first, @changes) { s/\|/\r\n/g }
my $s = IO::Socket::INET->new(PeerAddr=>$host, PeerPort=>5060, Proto=>"udp") or die "sock $!";
my $ip = $s->sockhost; my $me = "$ip:".$s->sockport; my $sel = IO::Select->new($s);
my $sdp = "v=0\r\no=- 1 1 IN IP4 $ip\r\ns=-\r\nc=IN IP4 $ip\r\nt=0 0\r\nm=audio 40000 RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\n";
my ($cseq, $tag, $up, $n, $taken, $answered, $waiting, $next) = (1, "", 0, 0, 0, 0, 0, 0);
my $until = now() + 100;
sub body { my $b = shift; return ($b ? "Content-Type: application/sdp\r\n" : "")."Content-Length: ".length($b)."\r\n\r\n$b"; }
sub req { my ($m, $c, $h, $b) = @_;
  $s->send("$m sip:$to\@$host SIP/2.0\r\nVia: SIP/2.0/UDP $me;branch=z9hG4bK$cid-$c-$m;rport\r\nMax-Forwards: 70\r\n${h}To: <sip:$to\@$host>$tag\r\nCall-ID: $cid\r\nCSeq: $c $m\r\nContact: <sip:x\@$me>\r\nAllow: INVITE, ACK, BYE, CANCEL, UPDATE\r\n".body($b)); }
req("INVITE", 1, $first, $sdp);
while (now() < $until) {
  if (!$waiting && $tag && now() >= $next && ($up || $method eq "UPDATE")) {
    $cseq++; $waiting = now(); req($method, $cseq, $changes[$n % @changes], $method eq "INVITE" ? $sdp : "");
  }
  if (-e "/tmp/end-$cid") { req("BYE", ++$cseq, $first, ""); last; }
  $waiting = 0 if $waiting && now() - $waiting > 3;
  next unless $sel->can_read(0.1);
  my $m; $s->recv($m, 65535);
  if ($m =~ /^SIP\/2\.0 (\d+)/) {
    my $code = $1; my ($c, $of) = $m =~ /^CSeq: (\d+) (\w+)/mi;
    if (!$tag && $code > 100 && $m =~ /^To:[^\r\n]*(;tag=[^\r\n;]+)/mi) { $tag = $1; $next = now() + 0.3; }
    if ($code >= 200 && $of eq "INVITE") { req("ACK", $c, $first, ""); }
    next if $code < 200;
    if ($c == 1) { last if $code >= 300; $up = 1; $next = now() + 0.3; }
    elsif ($c == $cseq) { $waiting = 0; $next = now() + 0.3; if ($code == 200) { $taken++; $n++; } }
    next;
  }
  my ($m0) = $m =~ /^(\w+) /; next if $m0 eq "ACK";
  my ($via) = $m =~ /^((?:Via:[^\r\n]*\r\n)+)/mi; my ($f) = $m =~ /^(From:[^\r\n]*\r\n)/mi; my ($t) = $m =~ /^(To:[^\r\n]*\r\n)/mi; my ($cs) = $m =~ /^(CSeq:[^\r\n]*\r\n)/mi;
  my $h = $changes[$n % @changes]; $h =~ s/^From:[^\r\n]*\r\n//mg;
  $s->send("SIP/2.0 200 OK\r\n$via$f$t${cs}Call-ID: $cid\r\nContact: <sip:x\@$me>\r\nAllow: INVITE, ACK, BYE, CANCEL, UPDATE\r\n$h".body($m0 eq "INVITE" ? $sdp : ""));
  last if $m0 eq "BYE"; $answered++;
}
print "taken $taken answered $answered\n";
`

// changingCaller is a call whose line says again and again who calls.
type changingCaller struct {
	id   string
	done chan string
}

var changesTaken = regexp.MustCompile(`taken (\d+) answered (\d+)`)

// callWithChanges places such a call; first and changes are identity headers,
// each line ended by "|".
func callWithChanges(ctx context.Context, pbx *calls.PBX, id, to, method, first string, changes ...string) *changingCaller {
	c := &changingCaller{id: id, done: make(chan string, 1)}
	go func() {
		out, _, err := pbx.Carrier.Asterisk().Exec(ctx, append([]string{"perl", "-e", changingCallerPerl, pbx.Asterisk.IP, to, id, method, first}, changes...)...)
		if err != nil {
			out += err.Error()
		}
		c.done <- out
	}()
	return c
}

// hangup ends the call from the caller's side.
func (c *changingCaller) hangup(t *testing.T, ctx context.Context, pbx *calls.PBX) {
	t.Helper()
	_, _, err := pbx.Carrier.Asterisk().Exec(ctx, "touch", "/tmp/end-"+c.id)
	must(t, err)
}

// took waits for the call's end and checks that NeoPBX took at least want
// changes, so a test cannot pass without any.
func (c *changingCaller) took(t *testing.T, ctx context.Context, want int) {
	t.Helper()
	select {
	case out := <-c.done:
		m := changesTaken.FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("the caller says %q", out)
		}
		if n, _ := strconv.Atoi(m[1]); n < want {
			t.Errorf("NeoPBX took %d changes of who calls, want %d or more", n, want)
		}
		t.Logf("changes: %s", strings.TrimSpace(out))
	case <-ctx.Done():
		t.Fatal("the caller did not end")
	}
}

const (
	anonymousFrom = `From: "Anonymous" <sip:anonymous@anonymous.invalid>;tag=1|`
	privacyID     = "Privacy: id|"
)

func assertedAs(name, number string) string {
	return fmt.Sprintf(`P-Asserted-Identity: "%s" <sip:%s@carrier.example>|`, name, number)
}

// keptCallers lists who Asterisk keeps as the caller and the far side of
// each of its channels.
func keptCallers(t *testing.T, ctx context.Context, a *sandbox.Asterisk) string {
	t.Helper()
	list, err := a.CLI(ctx, "core show channels concise")
	must(t, err)
	var out strings.Builder
	for _, l := range strings.Split(list, "\n") {
		name, _, ok := strings.Cut(l, "!")
		if !ok {
			continue
		}
		ch, err := a.CLI(ctx, "core show channel "+name)
		must(t, err)
		for _, f := range strings.Split(ch, "\n") {
			f = strings.TrimSpace(f)
			for _, k := range []string{"Caller ID", "Connected Line ID", "Eff. Connected Line ID"} {
				if strings.HasPrefix(f, k) || strings.Contains(f, "CALLERID") {
					fmt.Fprintf(&out, "%s: %s\n", name, f)
				}
			}
		}
	}
	return out.String()
}

// changesSetup is alice, bob and carol with the slot 700, the room 800,
// pickup by code, a line that rings bob or the room and a phone outside.
func changesSetup() calls.Setup {
	src := &roomSource{room: engine.ConferenceRoom{ID: "r1", Number: "800", Name: "Weekly call", DepartmentID: "d1", Announce: engine.AnnounceNone}}
	setup, park := conferenceSetup(src), parkSetup(time.Minute)
	rooms := setup.Engine
	resolve := setup.Resolve
	setup.Resolve = func(n string) (engine.Destination, bool) {
		if d, ok := resolve(n); ok {
			return d, ok
		}
		return park.Resolve(n)
	}
	setup.Engine = func(p *calls.PBX, c *engine.Config) {
		rooms(p, c)
		park.Engine(p, c)
	}
	for i := range setup.Extensions {
		setup.Extensions[i].DepartmentID = "d1"
		setup.Extensions[i].Devices[0].Configure = func(c *phonefarm.Config) { c.Updates = true }
	}
	setup.Pickup = engine.Pickup{Code: presence.PickupCode}
	setup.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}}
	setup.Routing = func(p *calls.PBX) *engine.Routing {
		r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(2): "bob", carriersim.AddressDID(3): "bob"})
		d := r.DIDs[carriersim.AddressDID(3)]
		d.Destination = engine.Ref{Kind: engine.DestinationConferenceRoom, ID: "r1"}
		r.DIDs[d.Number] = d
		return r
	}
	setup.Configure = func(_ *calls.PBX, cfg *astconf.Config) error {
		cfg.InboundFallback = astconf.InboundFallback{DeviceIDs: []string{"b1"}, RingSeconds: 20}
		return nil
	}
	setup.PhoneTimeout = 90 * time.Second
	return setup
}

// A caller who withholds their number stays anonymous on every phone, in
// what Asterisk keeps and towards a line their call goes on to, until the
// call ends, whatever the provider says about them meanwhile. It holds with
// the server up and down, for either request a provider can send and for its
// answers, with and without a Privacy header and with the number in another
// form (#2933).
func TestAHiddenCallerStaysHiddenUntilTheCallEnds(t *testing.T) {
	t.Parallel()
	from, other := carriersim.PhoneNumber(3), carriersim.PhoneNumber(4)
	who := []string{from[len(from)-9:], other[len(other)-9:], "Weber"}
	plus, zeros, national := from, "00"+strings.TrimPrefix(from, "+"), carriersim.National(from)
	for _, method := range []string{"INVITE", "UPDATE"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, changesSetup())
			ctx := pbx.WaitRegistered()
			carrier := pbx.Carrier.Asterisk()
			_, err := carrier.CLI(ctx, "pjsip set logger host "+pbx.Asterisk.IP)
			must(t, err)
			outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
			must(t, err)
			seen := map[string]int{}
			check := func(what string) {
				t.Helper()
				var said []string
				for _, id := range []string{"a1", "b1", "c1"} {
					log := pbx.Phone(id).Log()
					for _, l := range saysWho(log[seen[id]:], who...) {
						said = append(said, id+": "+l)
					}
					seen[id] = len(log)
				}
				kept := keptCallers(t, ctx, pbx.Asterisk)
				if len(said) > 0 || len(saysWho(kept, who...)) > 0 || !strings.Contains(kept, "anonymous") {
					t.Errorf("%s: the phones were told\n%s\nAsterisk keeps\n%s", what, strings.Join(said, "\n"), kept)
				}
			}
			n := 0
			call := func(to, first string, changes ...string) *changingCaller {
				n++
				return callWithChanges(ctx, pbx, fmt.Sprintf("hides-%s-%d", method, n), to, method, first, changes...)
			}

			for _, first := range []struct{ what, headers string }{
				{"no number at first", anonymousFrom},
				{"a number with Privacy at first", anonymousFrom + assertedAs("Max Weber", plus) + privacyID},
			} {
				for _, change := range []struct{ what, headers string }{
					{"the number with Privacy", anonymousFrom + assertedAs("Max Weber", plus) + privacyID},
					{"the number without Privacy", anonymousFrom + assertedAs("Max Weber", plus)},
					{"another form with Privacy", anonymousFrom + assertedAs("Max Weber", zeros) + privacyID},
					{"another form without Privacy", anonymousFrom + assertedAs("Max Weber", zeros)},
					{"another form in Remote-Party-ID", anonymousFrom + `Remote-Party-ID: "Max Weber" <sip:` + national + `@carrier.example>;privacy=off|`},
				} {
					line := call(carriersim.AddressDID(2), first.headers, change.headers)
					in, err := pbx.Phone("b1").WaitCall(ctx)
					must(t, err)
					must(t, in.Answer(ctx))
					time.Sleep(1200 * time.Millisecond)
					check(first.what + ", then " + change.what)
					must(t, in.Hangup(ctx))
					line.took(t, ctx, 1)
				}
			}

			// One call through all that can happen to it, with changes all along
			all := []string{anonymousFrom + assertedAs("Max Weber", plus), anonymousFrom + assertedAs("Erika Weber", other),
				anonymousFrom + assertedAs("Max Weber", zeros) + privacyID, anonymousFrom + assertedAs("Max Weber", national)}
			line := call(carriersim.AddressDID(2), anonymousFrom, all...)
			bob, err := pbx.Phone("b1").WaitCall(ctx)
			must(t, err)
			must(t, bob.Ring(ctx))
			time.Sleep(1500 * time.Millisecond)
			check("ringing")
			carol, err := pbx.Phone("c1").Dial(ctx, presence.PickupCode+"202")
			must(t, err)
			must(t, carol.WaitAnswered(ctx))
			time.Sleep(2 * time.Second)
			check("picked up")
			must(t, carol.Hold(ctx))
			time.Sleep(time.Second)
			must(t, carol.Resume(ctx))
			must(t, carol.Transfer(ctx, "202"))
			bob, err = pbx.Phone("b1").WaitCall(ctx)
			must(t, err)
			must(t, bob.Answer(ctx))
			time.Sleep(1500 * time.Millisecond)
			check("transferred")
			must(t, bob.Transfer(ctx, "700"))
			must(t, bob.WaitEnded(ctx))
			time.Sleep(1500 * time.Millisecond)
			check("parked")
			alice, err := pbx.Phone("a1").Dial(ctx, "700")
			must(t, err)
			must(t, alice.WaitAnswered(ctx))
			time.Sleep(1500 * time.Millisecond)
			check("taken from the slot")
			must(t, alice.Transfer(ctx, carriersim.National(pbx.Carrier.Phones()[0].Number)))
			out, err := outside.WaitCall(ctx)
			must(t, err)
			must(t, out.Answer(ctx))
			time.Sleep(2 * time.Second)
			check("sent on to a line")
			sent, err := carrier.ReadFile(ctx, sandbox.LogDir+"/carrier.log")
			must(t, err)
			if !strings.Contains(sent, "INVITE sip:"+carriersim.National(pbx.Carrier.Phones()[0].Number)+"@") {
				t.Error("the carrier's log does not hold the call sent on to it")
			}
			if told := append(saysWho(sent, who...), saysWho(outside.Log(), who...)...); len(told) > 0 {
				t.Errorf("the line the call went on to was told\n%s", strings.Join(told, "\n"))
			}
			must(t, out.Hangup(ctx))
			line.took(t, ctx, 8)

			// The last two of a room
			line = call(carriersim.AddressDID(3), anonymousFrom, all...)
			time.Sleep(time.Second)
			alice, err = pbx.Phone("a1").Dial(ctx, "800")
			must(t, err)
			must(t, alice.WaitAnswered(ctx))
			bob, err = pbx.Phone("b1").Dial(ctx, "800")
			must(t, err)
			must(t, bob.WaitAnswered(ctx))
			time.Sleep(1500 * time.Millisecond)
			must(t, bob.Hangup(ctx))
			time.Sleep(1500 * time.Millisecond)
			check("the last two of a room")
			line.hangup(t, ctx, pbx)
			line.took(t, ctx, 4)
			must(t, alice.Hangup(ctx))
			pbx.AssertIdle(ctx)

			// With the server down the failsafe rings bob
			pbx.StopEngine()
			line = call(carriersim.AddressDID(2), anonymousFrom, all...)
			bob, err = pbx.Phone("b1").WaitCall(ctx)
			must(t, err)
			must(t, bob.Answer(ctx))
			time.Sleep(1500 * time.Millisecond)
			check("without the server")
			must(t, bob.Hangup(ctx))
			line.took(t, ctx, 1)
			pbx.StartEngine()
			pbx.AssertIdle(ctx)
		})
	}
}

// showsSoon waits until the phone shows the number.
func showsSoon(t *testing.T, ctx context.Context, in *phonefarm.Call, what, number string) {
	t.Helper()
	wait, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	for !strings.HasSuffix(in.Identity().User, number) {
		select {
		case <-wait.Done():
			t.Errorf("%s: the phone shows %+v, want %s", what, in.Identity(), number)
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// A caller who hides nothing goes on showing who is there after a change on
// the provider's side, and so does a call from another server over a bridge,
// also when the first caller there was hidden (#2933).
func TestAVisibleCallersChangeStillReachesThePhone(t *testing.T) {
	t.Parallel()
	from, other := carriersim.PhoneNumber(3), carriersim.PhoneNumber(4)
	last := other[len(other)-9:]
	setup := calls.Setup{
		Extensions: []calls.Extension{{ID: "bob", Number: "202", Name: "Bob Example",
			Devices: []calls.Device{{ID: "b1", Configure: func(c *phonefarm.Config) { c.Updates = true }}}}},
		Carrier:      &carriersim.Options{},
		PhoneTimeout: 60 * time.Second,
	}
	for _, bridged := range []bool{false, true} {
		t.Run(fmt.Sprintf("bridge %v", bridged), func(t *testing.T) {
			t.Parallel()
			setup := setup
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(2): "bob"})
				if bridged {
					line := r.Trunks[calls.TrunkAddress]
					line.Bridge = &engine.BridgeLink{Prefix: "8", LocalID: "here"}
					r.Trunks[calls.TrunkAddress] = line
				}
				return r
			}
			setup.Configure = func(_ *calls.PBX, cfg *astconf.Config) error {
				for i := range cfg.Trunks {
					cfg.Trunks[i].Bridge = bridged && cfg.Trunks[i].ID == calls.TrunkAddress
				}
				return nil
			}
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			to, firsts := carriersim.AddressDID(2), []string{`From: "Max Weber" <sip:` + from + `@carrier.example>;tag=1|` + assertedAs("Max Weber", from)}
			if bridged {
				to, firsts = "202", append(firsts, anonymousFrom+assertedAs("Max Weber", from)+privacyID)
			}
			for _, method := range []string{"INVITE", "UPDATE"} {
				for i, first := range firsts {
					line := callWithChanges(ctx, pbx, fmt.Sprintf("shows-%s-%d", method, i), to, method, first,
						`From: "Max Weber" <sip:`+from+`@carrier.example>;tag=1|`+assertedAs("Erika Weber", other))
					in, err := pbx.Phone("b1").WaitCall(ctx)
					must(t, err)
					must(t, in.Answer(ctx))
					showsSoon(t, ctx, in, fmt.Sprintf("%s, first caller %d", method, i), last)
					must(t, in.Hangup(ctx))
					line.took(t, ctx, 1)
				}
			}
			pbx.AssertIdle(ctx)
		})
	}
}

// Between two servers: Bernd passes his call to Hamburg on to Berta, and
// Hanna's phone in Hamburg shows Berta from then on. A caller from
// Hamburg's line who hides their number is sent on to Bernd over the bridge,
// and his phone never learns who it is, whatever the provider says
// meanwhile (#2933).
func TestABridgeShowsTheOtherPersonAndHidesAHiddenCaller(t *testing.T) {
	t.Parallel()
	updates := func(c *phonefarm.Config) { c.Updates = true }
	hamburg, berlin := startBridgedAs(t, nil,
		func(s *calls.Setup) {
			s.PhoneTimeout = 60 * time.Second
			s.Extensions[0].Devices[0].Configure = updates
			s.Carrier = &carriersim.Options{}
			own := s.Routing
			s.Routing = func(p *calls.PBX) *engine.Routing {
				r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(2): "hanna"})
				for id, t := range own(p).Trunks {
					r.Trunks[id] = t
				}
				return r
			}
		},
		func(s *calls.Setup) {
			s.PhoneTimeout = 60 * time.Second
			s.Extensions[0].Devices[0].Configure = updates
			s.Extensions = append(s.Extensions, calls.Extension{ID: "berta", Number: "302", Name: "Berta Berlin", Devices: []calls.Device{{ID: "b2"}}})
		})
	ctx := berlin.Context()
	bernd, err := berlin.Phone("b1").Dial(ctx, "9201")
	must(t, err)
	in, err := hamburg.Phone("h1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, bernd.WaitAnswered(ctx))
	showsSoon(t, ctx, in, "Bernd calls", "301")
	must(t, bernd.Transfer(ctx, "302"))
	berta, err := berlin.Phone("b2").WaitCall(ctx)
	must(t, err)
	must(t, berta.Answer(ctx))
	showsSoon(t, ctx, in, "passed on to Berta", "302")
	must(t, in.Hangup(ctx))
	must(t, berta.WaitEnded(ctx))

	from := carriersim.PhoneNumber(3)
	who := []string{from[len(from)-9:], "Weber"}
	line := callWithChanges(ctx, hamburg, "over-the-bridge", carriersim.AddressDID(2), "UPDATE", anonymousFrom+assertedAs("Max Weber", from)+privacyID,
		anonymousFrom+assertedAs("Max Weber", from), anonymousFrom+assertedAs("Max Weber", carriersim.National(from))+privacyID)
	in, err = hamburg.Phone("h1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	time.Sleep(time.Second)
	must(t, in.Transfer(ctx, "8301"))
	bernd, err = berlin.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, bernd.Answer(ctx))
	time.Sleep(2 * time.Second)
	kept := keptCallers(t, ctx, hamburg.Asterisk) + keptCallers(t, ctx, berlin.Asterisk)
	if told := append(saysWho(hamburg.Phone("h1").Log(), who...), saysWho(berlin.Phone("b1").Log(), who...)...); len(told) > 0 || len(saysWho(kept, who...)) > 0 {
		t.Errorf("the phones were told\n%s\nthe two Asterisks keep\n%s", strings.Join(told, "\n"), kept)
	}
	must(t, bernd.Hangup(ctx))
	line.took(t, ctx, 3)
	hamburg.AssertIdle(ctx)
	berlin.AssertIdle(ctx)
}
