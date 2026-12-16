//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// An inbound call whose number is not valid UTF-8 is refused at the trunk
// entry, with the engine up and every inbound call blocked by the engine's
// rules: it does not reach the ringing failsafe, so the check is no way
// round the engine's rules (#1935 review finding 1).
func TestTheTrunkEntryRefusesABadInboundNumber(t *testing.T) {
	setup := outsideSetup(func(r *engine.Routing) {
		r.Blocked = append(r.Blocked, engine.Block{Pattern: "*", Direction: "inbound"})
	})
	setup.Carrier = &carriersim.Options{}
	setup.Fallback = []string{"a1"}
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	a1 := pbx.Phone("a1")
	// The plain DID is blocked by the engine; the bad forms must be refused
	// too, not rung through the failsafe.
	for _, to := range []string{carriersim.RegistrationDID(1), carriersim.RegistrationDID(1) + "%E2%80", "0000%FF"} {
		if _, err := pbx.Carrier.Call(ctx, carriersim.CallRequest{Trunk: carriersim.Registration, To: to,
			From: carriersim.National(carriersim.PhoneNumber(42)), Tone: carriersim.EmergencyTone, RingTime: 8 * time.Second}); err != nil {
			t.Fatal(err)
		}
		wctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		_, err := a1.WaitCall(wctx)
		cancel()
		if err == nil {
			t.Errorf("to %q: the fallback phone rang; the call was not refused", to)
		}
	}
	pbx.AssertIdle(ctx)
}

// A raw INVITE to an ordinary DID with a Call-ID that is not valid UTF-8,
// from the carrier's address with the engine up: the trunk entry refuses it
// (the Call-ID would hang the start message, #1933), and no channel is left
// in the application.
func TestABadCallIDIsRefused(t *testing.T) {
	pbx := calls.Start(t, calls.Setup{
		PhoneTimeout: 40 * time.Second,
		Extensions:   failsafeUsers(),
		Carrier:      &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.AddressDID(0): "bob"})
		},
	})
	ctx := pbx.WaitRegistered()
	_ = pbx.Phone("b1")
	neo := pbx.Asterisk.IP
	did := carriersim.AddressDID(0)
	perl := fmt.Sprintf(`use IO::Socket::INET;
my $s = IO::Socket::INET->new(PeerAddr=>"%s", PeerPort=>5060, Proto=>"udp") or die "sock $!";
my $sdp = "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n";
my $cid = "r38-cid\xe2\x80x\xff\@%s";
my $msg = "INVITE sip:%s\@%s SIP/2.0\r\nVia: SIP/2.0/UDP 0.0.0.0:5072;branch=z9hG4bKr38cid;rport\r\nMax-Forwards: 70\r\nFrom: <sip:%s\@%s>;tag=tc\r\nTo: <sip:%s\@%s>\r\nCall-ID: $cid\r\nCSeq: 1 INVITE\r\nContact: <sip:r38\@%s:5072>\r\nContent-Type: application/sdp\r\nContent-Length: " . length($sdp) . "\r\n\r\n" . $sdp;
$s->send($msg);
`, neo, neo, did, neo, did, neo, did, neo, neo)
	if _, _, err := pbx.Carrier.Asterisk().Exec(ctx, "perl", "-e", perl); err != nil {
		t.Fatal(err)
	}
	time.Sleep(6 * time.Second)
	st, _ := pbx.Asterisk.CLI(ctx, "core show channels concise")
	out, _ := pbx.Asterisk.Output(ctx)
	if n := strings.Count(st, "!Stasis!"); n != 0 {
		t.Errorf("%d channels left in the application; the bad Call-ID was not refused", n)
	}
	if n := strings.Count(out, "stasis_start_to_json"); n != 0 {
		t.Errorf("the start message failed to serialise %d times; the Call-ID reached the engine", n)
	}
}

// A caller name that is not valid UTF-8 does not block or hang the call:
// it still reaches the extension and the start message serialises. (The
// From display name is one Asterisk itself cleans for the engine; the
// entry's clear covers the fields it does not, so none hangs.)
func TestABadCallerNameDoesNotHangTheCall(t *testing.T) {
	pbx := calls.Start(t, calls.Setup{
		PhoneTimeout: 40 * time.Second,
		Extensions:   failsafeUsers(),
		Carrier:      &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.AddressDID(0): "bob"})
		},
	})
	ctx := pbx.WaitRegistered()
	_ = pbx.Phone("b1")
	neo := pbx.Asterisk.IP
	did := carriersim.AddressDID(0)
	// A From display name with raw bad bytes.
	perl := fmt.Sprintf(`use IO::Socket::INET;
my $s = IO::Socket::INET->new(PeerAddr=>"%s", PeerPort=>5060, Proto=>"udp") or die "sock $!";
my $sdp = "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n";
my $msg = "INVITE sip:%s\@%s SIP/2.0\r\nVia: SIP/2.0/UDP 0.0.0.0:5073;branch=z9hG4bKr38nm;rport\r\nMax-Forwards: 70\r\nFrom: \"Bad\xe2\x80Name\" <sip:r38\@%s>;tag=tn\r\nTo: <sip:%s\@%s>\r\nCall-ID: r38name\@%s\r\nCSeq: 1 INVITE\r\nContact: <sip:r38\@%s:5073>\r\nContent-Type: application/sdp\r\nContent-Length: " . length($sdp) . "\r\n\r\n" . $sdp;
$s->send($msg);
`, neo, did, neo, neo, did, neo, neo, neo)
	if _, _, err := pbx.Carrier.Asterisk().Exec(ctx, "perl", "-e", perl); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	in, err := pbx.Phone("b1").WaitCall(wctx)
	cancel()
	out, _ := pbx.Asterisk.Output(ctx)
	if err != nil {
		t.Fatalf("bob did not ring: %v (stasis_start_to_json=%d)", err, strings.Count(out, "stasis_start_to_json"))
	}
	if n := strings.Count(out, "stasis_start_to_json"); n != 0 {
		t.Errorf("the start message failed to serialise %d times with a bad caller name", n)
	}
	_ = in.Hangup(ctx)
}

// At most one log line per refused bad call, and it is the server's own
// (#1935 review): Asterisk writes a warning for every variable set to
// invalid UTF-8, so the entry refuses before it sets any. Measured on the
// trunk entry; the device entry hands the string to its failsafe, which
// logs as it always did in failsafe mode.
func TestABadCallWritesOneLogLine(t *testing.T) {
	setup := outsideSetup(nil)
	setup.Carrier = &carriersim.Options{}
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	count := func() (replaced, ours int) {
		out, _ := pbx.Asterisk.Output(ctx)
		return strings.Count(out, "invalid UTF-8 sequences which were replaced"), strings.Count(out, "Refused a call whose number, caller number or Call-ID is not valid UTF-8")
	}
	r0, o0 := count()
	const n = 5
	for i := 0; i < n; i++ {
		if _, err := pbx.Carrier.Call(ctx, carriersim.CallRequest{Trunk: carriersim.Registration,
			To: fmt.Sprintf("%s%%E2%%80%d", carriersim.RegistrationDID(1), i), From: carriersim.National(carriersim.PhoneNumber(42)),
			Tone: carriersim.EmergencyTone, RingTime: 5 * time.Second}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(4 * time.Second)
	r1, o1 := count()
	t.Logf("%d bad inbound calls: %d Asterisk replace warnings, %d lines of ours", n, r1-r0, o1-o0)
	if r1-r0 != 0 {
		t.Errorf("Asterisk wrote %d replace warnings for %d refused calls, want none", r1-r0, n)
	}
	if o1-o0 != n {
		t.Errorf("the server wrote %d lines for %d refused calls, want one each", o1-o0, n)
	}
	pbx.AssertIdle(ctx)
}

// A caller number that is not valid UTF-8 is refused, not cleared: a
// cleared number reads as anonymous, so a blocked number with a bad byte
// added would get past its block. Raw bytes in the From user part, from
// the provider's address, to a number the engine would put through.
func TestABadCallerNumberCannotGetPastABlock(t *testing.T) {
	pbx := calls.Start(t, calls.Setup{
		PhoneTimeout: 40 * time.Second,
		Extensions:   failsafeUsers(),
		Carrier:      &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(0): "bob"})
			r.Blocked = append(r.Blocked, engine.Block{Pattern: "+4930999123", Direction: "inbound"})
			return r
		},
	})
	ctx := pbx.WaitRegistered()
	b1 := pbx.Phone("b1")
	neo := pbx.Asterisk.IP
	did := carriersim.AddressDID(0)
	send := func(user, pai, tag string) {
		t.Helper()
		perl := fmt.Sprintf(`use IO::Socket::INET;
my $s = IO::Socket::INET->new(PeerAddr=>"%s", PeerPort=>5060, Proto=>"udp") or die "sock $!";
my $sdp = "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n";
my $user = "%s";
my $msg = "INVITE sip:%s\@%s SIP/2.0\r\nVia: SIP/2.0/UDP 0.0.0.0:5074;branch=z9hG4bK%s;rport\r\nMax-Forwards: 70\r\nFrom: <sip:$user\@%s>;tag=%s\r\nTo: <sip:%s\@%s>\r\nCall-ID: %s\@%s\r\nCSeq: 1 INVITE\r\nContact: <sip:x\@%s:5074>\r\n%sContent-Type: application/sdp\r\nContent-Length: " . length($sdp) . "\r\n\r\n" . $sdp;
$s->send($msg);
`, neo, user, did, neo, tag, neo, tag, did, neo, tag, neo, neo, pai)
		if _, _, err := pbx.Carrier.Asterisk().Exec(ctx, "perl", "-e", perl); err != nil {
			t.Fatal(err)
		}
	}
	rings := func() bool {
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		in, err := b1.WaitCall(wctx)
		if err == nil {
			_ = in.Hangup(ctx)
			return true
		}
		return false
	}
	// The blocked number itself, in P-Asserted-Identity, which a line
	// trusts for the caller's number: the engine's block holds.
	send("+4930999000", `P-Asserted-Identity: <sip:+4930999123\@x>\r\n`, "blk1")
	if rings() {
		t.Fatal("the blocked number rang bob")
	}
	// The same number with a byte that is not valid UTF-8 added
	// (percent-encoded, as SIP carries it).
	send("+4930999000", `P-Asserted-Identity: <sip:+4930999123%E2%80\@x>\r\n`, "blk2")
	if rings() {
		t.Error("the blocked number with a bad byte added got past its block")
	}
	out, _ := pbx.Asterisk.Output(ctx)
	if n := strings.Count(out, "Refused a call whose number, caller number or Call-ID is not valid UTF-8"); n != 1 {
		t.Errorf("%d refusal lines, want 1 for the bad caller number", n)
	}
}
