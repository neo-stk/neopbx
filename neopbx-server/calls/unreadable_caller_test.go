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
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// A caller number the engine cannot read reaches the phone as anonymous,
// not as the string the line sent (#1944): a readable number in it would
// be one no block could see.
func TestAnUnreadableCallerNumberReachesThePhoneAsAnonymous(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		PhoneTimeout: 40 * time.Second,
		Extensions:   failsafeUsers(),
		Carrier:      &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.AddressDID(0): "bob"})
		},
	})
	ctx := pbx.WaitRegistered()
	b1 := pbx.Phone("b1")
	neo := pbx.Asterisk.IP
	did := carriersim.AddressDID(0)
	for i, pai := range []string{"x+493023125150", "+49302312_5150"} {
		perl := fmt.Sprintf(`use IO::Socket::INET;
my $s = IO::Socket::INET->new(PeerAddr=>"%s", PeerPort=>5060, Proto=>"udp") or die "sock $!";
my $me = $s->sockhost;
my $sdp = "v=0\r\no=- 1 1 IN IP4 $me\r\ns=-\r\nc=IN IP4 $me\r\nt=0 0\r\nm=audio 40000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n";
my $msg = "INVITE sip:%s\@%s SIP/2.0\r\nVia: SIP/2.0/UDP $me:%d;branch=z9hG4bKunread%d;rport\r\nMax-Forwards: 70\r\nFrom: <sip:%s\@$me>;tag=unread%d\r\nTo: <sip:%s\@%s>\r\nCall-ID: unread%d\@$me\r\nCSeq: 1 INVITE\r\nContact: <sip:x\@$me:%d>\r\nP-Asserted-Identity: <sip:%s\@$me>\r\nContent-Type: application/sdp\r\nContent-Length: " . length($sdp) . "\r\n\r\n" . $sdp;
$s->send($msg);
`, neo, did, neo, 5240+i, i, pai, i, did, neo, i, 5240+i, pai)
		if _, _, err := pbx.Carrier.Asterisk().Exec(ctx, "perl", "-e", perl); err != nil {
			t.Fatal(err)
		}
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		in, err := b1.WaitCall(wctx)
		cancel()
		if err != nil {
			t.Fatalf("%s: bob did not ring: %v", pai, err)
		}
		remote := in.Remote()
		if strings.Contains(remote.User+remote.URI+remote.DisplayName, "5150") || !strings.Contains(strings.ToLower(remote.User+remote.URI), "anonymous") {
			t.Errorf("%s: bob sees %+v, want anonymous", pai, remote)
		}
		_ = in.Hangup(ctx)
		time.Sleep(time.Second)
	}
}

// A caller whose line sends a short number shows with it on a real phone. One
// that sends the number of an extension here or an emergency number shows by
// name, and the phone gets no number to call back (#3580).
func TestAShortCallerNumberReachesThePhone(t *testing.T) {
	pbx := calls.Start(t, calls.Setup{
		PhoneTimeout: 40 * time.Second,
		Extensions:   failsafeUsers(),
		Carrier:      &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.AddressDID(0): "bob"})
		},
	})
	ctx := pbx.WaitRegistered()
	b1 := pbx.Phone("b1")
	own := failsafeUsers()[0].Number
	for _, tc := range []struct{ sent, user, name string }{
		{"4502", "4502", ""}, {own, "anonymous", own + " (addr)"}, {"112", "anonymous", "112 (addr)"},
	} {
		key, err := pbx.Carrier.Call(ctx, carriersim.CallRequest{Trunk: carriersim.Address, To: carriersim.AddressDID(0), From: tc.sent, Tone: phonefarm.Tones[0]})
		if err != nil {
			t.Fatal(err)
		}
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		in, err := b1.WaitCall(wctx)
		cancel()
		if err != nil {
			t.Fatalf("%s: bob did not ring: %v", tc.sent, err)
		}
		remote := in.Remote()
		if remote.User != tc.user || remote.DisplayName != tc.name {
			t.Errorf("%s: bob sees %+v", tc.sent, remote)
		}
		_ = pbx.Carrier.Hangup(ctx, key)
		wctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		_ = in.WaitEnded(wctx)
		cancel()
	}
}
