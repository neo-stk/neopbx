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

// A blocked number in P-Asserted-Identity, which a line trusts for the
// caller's number, stays blocked with something after it: a byte that is
// not valid UTF-8 (percent-encoded, as SIP carries it), the extension of a
// written number, or a tab inside it (#1944). The next number up still rings, and the
// cut of the caller number writes no warning or error.
func TestABlockedCallerNumberStaysBlockedWithSomethingAfterIt(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		PhoneTimeout: 40 * time.Second,
		Extensions:   failsafeUsers(),
		Carrier:      &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(0): "bob"})
			r.Blocked = append(r.Blocked, engine.Block{Pattern: "+493023125150", Direction: "inbound"})
			return r
		},
	})
	ctx := pbx.WaitRegistered()
	b1 := pbx.Phone("b1")
	neo := pbx.Asterisk.IP
	did := carriersim.AddressDID(0)
	send := func(pai, tag string) {
		t.Helper()
		perl := fmt.Sprintf(`use IO::Socket::INET;
my $s = IO::Socket::INET->new(PeerAddr=>"%s", PeerPort=>5060, Proto=>"udp") or die "sock $!";
my $sdp = "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n";
my $msg = "INVITE sip:%s\@%s SIP/2.0\r\nVia: SIP/2.0/UDP 0.0.0.0:5074;branch=z9hG4bK%s;rport\r\nMax-Forwards: 70\r\nFrom: <sip:+493023125199\@%s>;tag=%s\r\nTo: <sip:%s\@%s>\r\nCall-ID: %s\@%s\r\nCSeq: 1 INVITE\r\nContact: <sip:x\@%s:5074>\r\nP-Asserted-Identity: <sip:%s\@x>\r\nContent-Type: application/sdp\r\nContent-Length: " . length($sdp) . "\r\n\r\n" . $sdp;
$s->send($msg);
`, neo, did, neo, tag, neo, tag, did, neo, tag, neo, neo, pai)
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
	problems := func() []string {
		out, _ := pbx.Asterisk.Output(ctx)
		var lines []string
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, "WARNING[") || strings.Contains(l, "ERROR[") {
				lines = append(lines, l)
			}
		}
		return lines
	}
	before := len(problems())
	// The last one has its digits past byte 64, then a byte that is not
	// ASCII: the trunk entry cuts at that byte, which it finds up to byte 79
	long := "+49" + strings.Repeat("-", 60) + "3023125150%E2%80"
	for i, pai := range []string{"+493023125150", "+493023125150%E2%80", "+493023125150%FF", "+493023125150x5", "+49302312%095150", long} {
		send(pai, fmt.Sprintf("blk%d", i))
		if rings() {
			t.Errorf("%s rang bob past its block", pai)
		}
	}
	send("+493023125151%E2%80", "open")
	if !rings() {
		t.Error("a number that is not blocked did not ring")
	}
	if p := problems(); len(p) != before {
		t.Errorf("%d warnings and errors:\n%s", len(p)-before, strings.Join(p[before:], "\n"))
	}
}
