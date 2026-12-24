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
	t.Parallel()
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

// The trunk entry refuses at once a call to an ordinary DID whose Call-ID
// has a byte above 0x7F, which SIP does not allow there, valid UTF-8 or
// not, and one whose dialled string is not valid UTF-8, also when it is
// longer than Asterisk keeps (#1933, #1935 recheck). Nothing is left in the
// application. Strings whose only high byte is 0x80 are among them, so a
// check that took 0x80 for ASCII would fail here.
func TestABadCallIDOrDialledStringIsRefused(t *testing.T) {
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
	_ = pbx.Phone("b1")
	did := carriersim.AddressDID(0)
	long := strings.Repeat("a", 254)
	cases := []struct{ name, ruser, cid string }{
		{"Call-ID not valid UTF-8", did, "cid\xe2\x80x\xff@x"},
		{"Call-ID with a lone 0x80", did, "cid\x80@x"},
		{"Call-ID valid UTF-8, é", did, "cid-\xc3\xa9@x"},
		{"Call-ID valid UTF-8, 山田", did, "cid-\xe5\xb1\xb1\xe7\x94\xb0@x"},
		{"Call-ID valid UTF-8, long, é", did, long + "\xc3\xa9@x"},
		{"Call-ID valid UTF-8, long, €", did, long[:253] + "\xe2\x82\xac@x"},
		{"dialled string with a lone 0x80", did + "%80", ""},
		// Asterisk keeps 79 bytes of a dialled string; this one's last
		// character starts at byte 79, so the kept string ends in half of it
		{"dialled string, é cut at byte 79", strings.Repeat("1", 78) + "%C3%A9", ""},
	}
	before := countAsterisk(t, ctx, pbx)
	for i, tc := range cases {
		cid := tc.cid
		if cid == "" {
			cid = fmt.Sprintf("refused-%d@x", i)
		}
		answers := rawInvite(t, ctx, pbx, 5200+i, tc.ruser, cid, "")
		t.Logf("%s: %v", tc.name, answers)
	}
	time.Sleep(6 * time.Second)
	after := countAsterisk(t, ctx, pbx)
	if after.inStasis != 0 {
		t.Errorf("%d channels left in the application", after.inStasis)
	}
	if n := after.ours - before.ours; n != len(cases) {
		t.Errorf("%d refusal lines for %d calls, want one each", n, len(cases))
	}
}

// A dialled string that is valid UTF-8 and exactly as long as Asterisk
// keeps (79 bytes, ending in é) is not refused by the entry: it reaches the
// engine, which answers it as an unknown number, and nothing is left.
func TestALongValidDialledStringReachesTheEngine(t *testing.T) {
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
	before := countAsterisk(t, ctx, pbx)
	answers := rawInvite(t, ctx, pbx, 5230, strings.Repeat("1", 77)+"%C3%A9", "long-valid@x", "")
	time.Sleep(4 * time.Second)
	after := countAsterisk(t, ctx, pbx)
	t.Logf("answers %v", answers)
	if after.ours != before.ours {
		t.Errorf("the entry refused a valid string of 79 bytes")
	}
	if after.inStasis != 0 {
		t.Errorf("%d channels left in the application", after.inStasis)
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	if err != nil {
		t.Fatalf("the engine did not get the call: %v", err)
	}
	t.Logf("engine: did %q outcome %s", rec.DID, rec.Outcome)
}

// The entry checks the dialled string and the Call-ID only: a caller name
// that is not valid UTF-8 is left to Asterisk and the engine, and the call
// still rings the extension.
func TestACallWhoseCallerNameIsNotUTF8StillRings(t *testing.T) {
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
	_ = pbx.Phone("b1")
	neo := pbx.Asterisk.IP
	did := carriersim.AddressDID(0)
	perl := fmt.Sprintf(`use IO::Socket::INET;
my $s = IO::Socket::INET->new(PeerAddr=>"%s", PeerPort=>5060, Proto=>"udp") or die "sock $!";
my $sdp = "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n";
my $msg = "INVITE sip:%s\@%s SIP/2.0\r\nVia: SIP/2.0/UDP 0.0.0.0:5073;branch=z9hG4bKnm;rport\r\nMax-Forwards: 70\r\nFrom: \"Bad\xe2\x80Name\" <sip:+493023125100\@%s>;tag=tn\r\nTo: <sip:%s\@%s>\r\nCall-ID: name\@%s\r\nCSeq: 1 INVITE\r\nContact: <sip:x\@%s:5073>\r\nContent-Type: application/sdp\r\nContent-Length: " . length($sdp) . "\r\n\r\n" . $sdp;
$s->send($msg);
`, neo, did, neo, neo, did, neo, neo, neo)
	if _, _, err := pbx.Carrier.Asterisk().Exec(ctx, "perl", "-e", perl); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	in, err := pbx.Phone("b1").WaitCall(wctx)
	cancel()
	if err != nil {
		t.Fatalf("bob did not ring: %v", err)
	}
	// Ringing bob is the engine's own doing: it got the call.
	_ = in.Hangup(ctx)
}

// An ordinary call runs no step that can log: callers named Jürgen Müller
// and 山田 太郎 (valid UTF-8, the dialled string and the Call-ID ASCII) write
// no warning or error, as on main.
func TestOrdinaryCallsWithNamesWriteNoWarnings(t *testing.T) {
	t.Parallel()
	setup := outsideSetup(nil)
	setup.Carrier = &carriersim.Options{}
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	a1 := pbx.Phone("a1")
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
	for _, name := range []string{"Jürgen Müller", "山田 太郎"} {
		if _, err := pbx.Carrier.Call(ctx, carriersim.CallRequest{Trunk: carriersim.Registration, To: carriersim.RegistrationDID(1),
			From: carriersim.National(carriersim.PhoneNumber(42)), Name: name, Tone: carriersim.EmergencyTone, RingTime: 8 * time.Second}); err != nil {
			t.Fatal(err)
		}
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		in, err := a1.WaitCall(wctx)
		cancel()
		if err != nil {
			t.Fatalf("%s: alice did not ring: %v", name, err)
		}
		if in.Remote().DisplayName != name {
			t.Errorf("alice sees the caller as %q, want %q", in.Remote().DisplayName, name)
		}
		_ = in.Hangup(ctx)
		time.Sleep(2 * time.Second)
	}
	if p := problems(); len(p) != before {
		t.Errorf("ordinary calls wrote %d warnings or errors:\n%s", len(p)-before, strings.Join(p[before:], "\n"))
	}
	pbx.AssertIdle(ctx)
}

// A refused call writes one line of ours on every path, and at most the
// pinned number of Asterisk warning and error lines: every step a channel
// with such a string runs makes Asterisk log errors, so the entry keeps the
// steps between finding the string and the hang-up few, and the pins keep
// the count from growing unseen (#1935 recheck). The phone paths go through
// the failsafe, which reads emergency numbers in them and runs more steps.
func TestARefusedCallWritesOneLineAndFewAsteriskErrors(t *testing.T) {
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
	_ = pbx.Phone("a1")
	_ = pbx.Phone("b1")
	did := carriersim.AddressDID(0)
	port := 5190 // each INVITE its own port, so its own branch
	for _, tc := range []struct {
		name, ruser, cid, device string
		maxWarnings, maxErrors   int
	}{
		// A line's endpoint sets two variables on the channel (#2950, #2959):
		// 4 errors each for a dialled string, 2 each for a Call-ID
		{"line, dialled string", did + "%E2%80", "", "", 0, 36},
		{"line, Call-ID", did, "log-\xe2\x80x", "", 0, 18},
		// The failsafe's refusal starts with the check whether the call
		// waits for the server (#2357), one step: 4 errors more for a
		// dialled string, 2 for a Call-ID
		{"phone, dialled string", "1%E2%8012", "", "a1", 26, 260},
		{"phone, Call-ID", "202", "log-\xe2\x80y", "a1", 0, 152},
	} {
		const n = 3
		before := countAsterisk(t, ctx, pbx)
		for i := 0; i < n; i++ {
			cid := fmt.Sprintf("log-%d-%d@x", len(tc.name), i)
			if tc.cid != "" {
				cid = fmt.Sprintf("%s%d@x", tc.cid, i)
			}
			port++
			rawInvite(t, ctx, pbx, port, tc.ruser, cid, tc.device)
		}
		time.Sleep(4 * time.Second)
		after := countAsterisk(t, ctx, pbx)
		errs, warns := (after.errors-before.errors)/n, (after.warnings-before.warnings)/n
		t.Logf("%s: %d Asterisk errors and %d warnings per call, %d lines of ours for %d calls", tc.name, errs,
			warns, after.ours-before.ours, n)
		if after.ours-before.ours != n {
			t.Errorf("%s: %d lines of ours for %d calls, want one each", tc.name, after.ours-before.ours, n)
		}
		if warns > tc.maxWarnings {
			t.Errorf("%s: %d Asterisk warnings per call, the pin is %d", tc.name, warns, tc.maxWarnings)
		}
		if errs > tc.maxErrors {
			t.Errorf("%s: %d Asterisk errors per call, the pin is %d", tc.name, errs, tc.maxErrors)
		}
		if after.inStasis != 0 {
			t.Errorf("%s: %d channels left in the application", tc.name, after.inStasis)
		}
		if tc.device != "" {
			// The failsafe's steps of the last call, to see where the count
			// comes from
			steps, _, _ := pbx.Asterisk.Exec(ctx, "sh", "-c",
				"grep -a 'Executing' /var/log/asterisk/full.log | grep -a 'dev-"+tc.device+"' | tail -40 | cut -c1-200")
			t.Logf("%s: the last call's steps:\n%s", tc.name, steps)
		}
	}
}
