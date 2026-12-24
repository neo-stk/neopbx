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

// unreportedExten goes to the application without the entry's checks, in
// this test's own dialplan only (Setup.CustomFiles). The test's call to it
// enters the application without the engine hearing of it (#1933, details
// with the lead).
const unreportedExten = "999123"

// On the real Asterisk the orphan scan ends a channel that sits in the
// application without being reported, once two scans in a row found it and
// the first was more than 30 s before (#1942). An answered call through
// the same lines is left alone.
func TestTheOrphanScanEndsAnUnreportedChannelOnTheRealAsterisk(t *testing.T) {
	t.Parallel()
	setup := outsideSetup(nil)
	setup.Carrier = &carriersim.Options{}
	setup.CustomFiles = map[string]string{
		"extensions_unreported.conf": fmt.Sprintf("[neopbx-trunks]\nexten => %s,1,Stasis(neopbx,trunk)\n same => n,Hangup()\n", unreportedExten),
	}
	setup.Engine = func(_ *calls.PBX, c *engine.Config) { c.OrphanScan = 5 * time.Second }
	pbx := calls.Start(t, setup)
	pbx.WaitRegistered()
	// The test runs longer than WaitRegistered's context lasts
	ctx := context.Background()
	a1 := pbx.Phone("a1")
	inStasis := func() int {
		st, err := pbx.Asterisk.CLI(ctx, "core show channels concise")
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(st, "!Stasis!")
	}

	// The control: an answered call, up for the whole test.
	if _, err := pbx.Carrier.Call(ctx, carriersim.CallRequest{Trunk: carriersim.Registration, To: carriersim.RegistrationDID(1),
		From: carriersim.National(carriersim.PhoneNumber(42)), Tone: phonefarm.Tones[3]}); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	in, err := a1.WaitCall(wctx)
	cancel()
	if err != nil {
		t.Fatalf("alice did not ring: %v", err)
	}
	must(t, in.Answer(ctx))
	time.Sleep(2 * time.Second)
	control := inStasis()

	neo := pbx.Asterisk.IP
	perl := fmt.Sprintf(`use IO::Socket::INET;
my $s = IO::Socket::INET->new(PeerAddr=>"%s", PeerPort=>5060, Proto=>"udp") or die "sock $!";
my $me = $s->sockhost;
my $sdp = "v=0\r\no=- 1 1 IN IP4 $me\r\ns=-\r\nc=IN IP4 $me\r\nt=0 0\r\nm=audio 40000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n";
my $cid = "unrep-\xe2\x80x\xff\@$me";
my $msg = "INVITE sip:%s\@%s SIP/2.0\r\nVia: SIP/2.0/UDP $me:5079;branch=z9hG4bKunrep;rport\r\nMax-Forwards: 70\r\nFrom: <sip:+493023125043\@$me>;tag=unrep\r\nTo: <sip:%s\@%s>\r\nCall-ID: $cid\r\nCSeq: 1 INVITE\r\nContact: <sip:unrep\@$me:5079>\r\nContent-Type: application/sdp\r\nContent-Length: " . length($sdp) . "\r\n\r\n" . $sdp;
$s->send($msg);
`, neo, unreportedExten, neo, unreportedExten, neo)
	if _, _, err := pbx.Carrier.Asterisk().Exec(ctx, "perl", "-e", perl); err != nil {
		t.Fatal(err)
	}
	sent := time.Now()
	time.Sleep(3 * time.Second)
	if n := inStasis(); n != control+1 {
		t.Fatalf("%d channels in the application, want the control's %d and the unreported one", n, control)
	}
	// Not ended before two scans 30 s apart can have found it
	time.Sleep(25*time.Second - time.Since(sent))
	if n := inStasis(); n != control+1 {
		t.Fatalf("after 25 s %d channels in the application, want the unreported one still there", n)
	}
	deadline := sent.Add(60 * time.Second)
	for inStasis() != control && time.Now().Before(deadline) {
		time.Sleep(time.Second)
	}
	if n := inStasis(); n != control {
		t.Fatalf("the unreported channel was not ended within 60 s: %d channels in the application, want %d", n, control)
	}
	t.Logf("the unreported channel was ended %v after the INVITE", time.Since(sent).Round(time.Second))
	if in.State() != phonefarm.Established {
		t.Errorf("the answered call is %v, want it still up", in.State())
	}
	must(t, in.Hangup(ctx))
	pbx.AssertIdle(ctx)
}
