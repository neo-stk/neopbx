//go:build calls

package calls_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	neopbx "github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// silentCallerPerl calls from the carrier's address and sends no audio at
// all, neither RTP nor RTCP. Its arguments are host, called number, Call-ID,
// the methods it allows and the direction its audio has once the call is
// answered. It answers every request of the call until the file
// /tmp/gone-<Call-ID> is there, then nothing any more; with /tmp/forgot-<...>
// it answers that it knows no such call. It prints how often it was asked.
const silentCallerPerl = `use strict; use IO::Socket::INET; use IO::Select;
sub now { open(my $f, "<", "/proc/uptime") or die; return (split / /, <$f>)[0]; } # the image has no Time::HiRes
my ($host, $to, $cid, $allow, $dir) = @ARGV;
my $s = IO::Socket::INET->new(PeerAddr=>$host, PeerPort=>5060, Proto=>"udp") or die "sock $!";
my $ip = $s->sockhost; my $me = "$ip:".$s->sockport; my $sel = IO::Select->new($s);
my ($cseq, $tag, $asked, $until, $first) = (1, "", 0, now() + 170, "From: <sip:+493023125703\@$ip>;tag=1\r\n");
sub sdp { my $d = shift; return "v=0\r\no=- 1 $cseq IN IP4 $ip\r\ns=-\r\nc=IN IP4 $ip\r\nt=0 0\r\nm=audio 40000 RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\na=$d\r\n"; }
sub body { my $b = shift; return ($b ? "Content-Type: application/sdp\r\n" : "")."Content-Length: ".length($b)."\r\n\r\n$b"; }
sub req { my ($m, $c, $b) = @_;
  $s->send("$m sip:$to\@$host SIP/2.0\r\nVia: SIP/2.0/UDP $me;branch=z9hG4bK$cid-$c-$m;rport\r\nMax-Forwards: 70\r\n${first}To: <sip:$to\@$host>$tag\r\nCall-ID: $cid\r\nCSeq: $c $m\r\nContact: <sip:x\@$me>\r\nAllow: $allow\r\n".body($b)); }
req("INVITE", 1, sdp("sendrecv"));
while (now() < $until) {
  if (-e "/tmp/end-$cid") { req("BYE", ++$cseq, ""); last; }
  next unless $sel->can_read(0.1);
  my $m; $s->recv($m, 65535);
  last if -e "/tmp/gone-$cid";
  if ($m =~ /^SIP\/2\.0 (\d+)/) {
    my $code = $1; my ($c, $of) = $m =~ /^CSeq: (\d+) (\w+)/mi;
    if (!$tag && $code > 100 && $m =~ /^To:[^\r\n]*(;tag=[^\r\n;]+)/mi) { $tag = $1; }
    next if $code < 200 || $of ne "INVITE";
    req("ACK", $c, "");
    last if $code >= 300;
    if ($c == 1 && $cseq == 1 && $dir ne "sendrecv") { $cseq = 2; req("INVITE", 2, sdp($dir)); }
    next;
  }
  my ($m0) = $m =~ /^(\w+) /; next if $m0 eq "ACK";
  my ($via) = $m =~ /^((?:Via:[^\r\n]*\r\n)+)/mi; my ($f) = $m =~ /^(From:[^\r\n]*\r\n)/mi; my ($t) = $m =~ /^(To:[^\r\n]*\r\n)/mi; my ($cs) = $m =~ /^(CSeq:[^\r\n]*\r\n)/mi;
  my $line = -e "/tmp/forgot-$cid" && $m0 ne "BYE" ? "481 Call/Transaction Does Not Exist" : "200 OK";
  $s->send("SIP/2.0 $line\r\n$via$f$t${cs}Call-ID: $cid\r\nContact: <sip:x\@$me>\r\nAllow: $allow\r\n".body($m0 eq "INVITE" && $line =~ /^2/ ? sdp($dir) : ""));
  last if $m0 eq "BYE"; $asked++;
}
print "asked $asked\n";
`

// silentCaller is a call over a line that sends nothing once it is answered.
type silentCaller struct {
	id   string
	done chan string
}

// The methods a silent caller allows: Asterisk asks with UPDATE where the
// other side takes it, else with a re-INVITE.
const (
	takesUpdate   = "INVITE, ACK, BYE, CANCEL, UPDATE"
	takesNoUpdate = "INVITE, ACK, BYE, CANCEL"
)

func callInSilence(ctx context.Context, pbx *calls.PBX, id, to, allow, direction string) *silentCaller {
	c := &silentCaller{id: id, done: make(chan string, 1)}
	go func() {
		out, _, err := pbx.Carrier.Asterisk().Exec(ctx, "perl", "-e", silentCallerPerl, pbx.Asterisk.IP, to, id, allow, direction)
		if err != nil {
			out += err.Error()
		}
		c.done <- out
	}()
	return c
}

// becomes makes the caller "gone", or one that "forgot" the call, or "end"s it.
func (c *silentCaller) becomes(t *testing.T, ctx context.Context, pbx *calls.PBX, what string) {
	t.Helper()
	_, _, err := pbx.Carrier.Asterisk().Exec(ctx, "touch", "/tmp/"+what+"-"+c.id)
	must(t, err)
}

var askedTimes = regexp.MustCompile(`asked (\d+)`)

func (c *silentCaller) asked(t *testing.T, ctx context.Context, want int) {
	t.Helper()
	select {
	case out := <-c.done:
		m := askedTimes.FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("%s: the caller says %q", c.id, out)
		}
		n, _ := strconv.Atoi(m[1])
		if n < want {
			t.Errorf("%s: the line was asked %d times, want %d or more", c.id, n, want)
		}
		t.Logf("%s: asked %d times", c.id, n)
	case <-ctx.Done():
		t.Fatalf("%s: the caller did not end", c.id)
	}
}

// testSilence is the time without audio in these tests, and noAnswerTime how
// long a call stays up after a question nobody answers: 32 seconds until
// Asterisk gives the question up (SIP's timer F) and as long for its BYE, with
// room for a slow runner.
const (
	testSilence  = 3
	noAnswerTime = 2*32*time.Second + 15*time.Second
)

// silenceSetup is changesSetup with a short silence, more numbers and the
// first line of a department that calls 112.
func silenceSetup() calls.Setup {
	setup := changesSetup()
	setup.Routing = func(p *calls.PBX) *engine.Routing {
		r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(1): "alice", carriersim.AddressDID(2): "bob",
			carriersim.AddressDID(3): "bob", carriersim.AddressDID(4): "carol"})
		d := r.DIDs[carriersim.AddressDID(3)]
		d.Destination = engine.Ref{Kind: engine.DestinationConferenceRoom, ID: "r1"}
		r.DIDs[d.Number] = d
		return r
	}
	setup.Configure = func(_ *calls.PBX, cfg *astconf.Config) error {
		for i := range cfg.Trunks {
			cfg.Trunks[i].SilenceSeconds = testSilence
		}
		cfg.InboundFallback = astconf.InboundFallback{DeviceIDs: []string{"b1"}, RingSeconds: 20}
		return nil
	}
	setup.PhoneTimeout = 170 * time.Second
	return setup
}

// lostLine checks a record: the line's leg says that the line was gone, and
// nobody on the call is said to have ended it.
func lostLine(t *testing.T, what string, rec engine.CallRecord) {
	t.Helper()
	lost := slices.ContainsFunc(rec.Legs, func(l engine.LegRecord) bool { return l.TrunkID != "" && l.Result == engine.LegLineLost })
	if !lost || rec.Outcome != engine.OutcomeAnswered || rec.EndedBy != engine.EndedBySystem {
		t.Errorf("%s: outcome %s, ended by %s, legs %+v", what, rec.Outcome, rec.EndedBy, rec.Legs)
	}
}

// A call over a line whose other side sends nothing goes on as long as that
// side answers: one that is silent, one it holds, one it holds without any
// audio, one held here and one in a conference room. Once it is gone, or knows
// no such call any more, the call ends by itself and the record says why
// (#2959).
func TestASilentLineKeepsItsCallsUntilItIsGone(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, silenceSetup())
	ctx := pbx.WaitRegistered()
	silent := callInSilence(ctx, pbx, "silent", carriersim.AddressDID(2), takesUpdate, "sendrecv")
	bob, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, bob.Answer(ctx))
	holds := callInSilence(ctx, pbx, "holds", carriersim.AddressDID(4), takesNoUpdate, "sendonly")
	carol, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, carol.Answer(ctx))
	inactive := callInSilence(ctx, pbx, "inactive", carriersim.AddressDID(1), takesNoUpdate, "inactive")
	alice, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, alice.Answer(ctx))
	member := callInSilence(ctx, pbx, "member", carriersim.AddressDID(3), takesUpdate, "sendrecv")
	time.Sleep(4 * time.Second)
	must(t, bob.Hold(ctx))

	// Longer than any of them would have if an answer did not count
	time.Sleep(testSilence*time.Second + 45*time.Second)
	ids := map[string]string{}
	for _, id := range []string{"c1", "c2", "c3", "c4"} {
		rec, ok := pbx.Journal.Get(id)
		if !ok || rec.Ended() || rec.AnsweredAt.IsZero() {
			t.Fatalf("a call that is only silent ended: %s %+v", id, rec)
		}
		ids[rec.DID] = id
	}
	must(t, bob.Resume(ctx))

	silent.becomes(t, ctx, pbx, "gone")
	inactive.becomes(t, ctx, pbx, "gone")
	holds.becomes(t, ctx, pbx, "forgot")
	member.becomes(t, ctx, pbx, "forgot")
	start := time.Now()
	for _, c := range []struct {
		what, did string
		within    time.Duration
	}{
		{"held by the line, which knows no such call", carriersim.AddressDID(4), 15 * time.Second},
		{"in a room, the line knows no such call", carriersim.AddressDID(3), 15 * time.Second},
		{"silent, the line is gone", carriersim.AddressDID(2), testSilence*time.Second + noAnswerTime},
		{"held without audio, the line is gone", carriersim.AddressDID(1), testSilence*time.Second + noAnswerTime},
	} {
		rec, err := pbx.WaitEnded(ctx, ids[c.did])
		must(t, err)
		if took := time.Since(start); took > c.within {
			t.Errorf("%s: ended after %s", c.what, took)
		} else {
			t.Logf("%s: ended after %s", c.what, took)
		}
		lostLine(t, c.what, rec)
	}
	must(t, bob.WaitEnded(ctx))
	must(t, alice.WaitEnded(ctx))
	must(t, carol.WaitEnded(ctx))
	for c, want := range map[*silentCaller]int{silent: 5, holds: 5, inactive: 5, member: 5} {
		c.asked(t, ctx, want)
	}
	pbx.AssertIdle(ctx)
}

// freeze stops the carrier as a provider that is gone from one moment to the
// next: it says nothing any more, not even goodbye.
func freeze(t *testing.T, ctx context.Context, pbx *calls.PBX) {
	t.Helper()
	docker, id := sandbox.Get(t).Docker, pbx.Carrier.Asterisk().ID
	must(t, docker.PauseContainer(ctx, id))
	t.Cleanup(func() { _ = docker.UnpauseContainer(context.Background(), id) })
}

// When the whole provider is gone, the calls that went out on it end, also
// with the server down. An emergency call never does, nor one that may be the
// emergency service calling back: people there may hold a line that seems
// dead, and only they end it (#2959, #2976).
func TestALineThatIsGoneEndsNoEmergencyCall(t *testing.T) {
	t.Parallel()
	stays := testSilence*time.Second + noAnswerTime + 5*time.Second
	t.Run("with the server", func(t *testing.T) {
		t.Parallel()
		pbx := calls.Start(t, silenceSetup())
		ctx := pbx.WaitRegistered()
		help, err := pbx.Phone("b1").Dial(ctx, "112")
		must(t, err)
		must(t, help.WaitAnswered(ctx))
		out, err := pbx.Phone("a1").Dial(ctx, carriersim.National(carriersim.ToneNumber(phonefarm.Tones[5])))
		must(t, err)
		must(t, out.WaitAnswered(ctx))
		_, err = pbx.Carrier.Call(ctx, carriersim.CallRequest{Trunk: carriersim.Address, To: carriersim.AddressDID(4),
			From: "+493023125704", Tone: phonefarm.Tones[4]})
		must(t, err)
		back, err := pbx.Phone("c1").WaitCall(ctx)
		must(t, err)
		must(t, back.Answer(ctx))
		time.Sleep(2 * time.Second)
		freeze(t, ctx, pbx)
		start := time.Now()
		rec, err := pbx.WaitEnded(ctx, "c2")
		must(t, err)
		t.Logf("the ordinary call ended after %s", time.Since(start))
		lostLine(t, "the ordinary call", rec)
		must(t, out.WaitEnded(ctx))
		time.Sleep(time.Until(start.Add(stays)))
		for id, what := range map[string]string{"c1": "the emergency call", "c3": "the call that may be a call back"} {
			if rec, ok := pbx.Journal.Get(id); !ok || rec.Ended() || rec.AnsweredAt.IsZero() {
				t.Errorf("%s ended: %+v", what, rec)
			}
		}
		must(t, help.Hangup(ctx))
		must(t, back.Hangup(ctx))
		for _, id := range []string{"c1", "c3"} {
			_, err = pbx.WaitEnded(ctx, id)
			must(t, err)
		}
	})
	t.Run("without the server", func(t *testing.T) {
		t.Parallel()
		setup := silenceSetup()
		configure := setup.Configure
		setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
			err := configure(p, cfg)
			cfg.InboundFallback.DeviceIDs = []string{"b1", "c1"}
			return err
		}
		pbx := calls.Start(t, setup)
		ctx := pbx.WaitRegistered()
		pbx.StopEngine()
		// Before the emergency call, so nobody can be calling back
		callInSilence(ctx, pbx, "ordinary", carriersim.AddressDID(2), takesUpdate, "sendrecv")
		bob, err := pbx.Phone("b1").WaitCall(ctx)
		must(t, err)
		elsewhere, err := pbx.Phone("c1").WaitCall(ctx)
		must(t, err)
		must(t, bob.Answer(ctx))
		must(t, elsewhere.WaitEnded(ctx))
		help, err := pbx.Phone("a1").Dial(ctx, "112")
		must(t, err)
		must(t, help.WaitAnswered(ctx))
		callInSilence(ctx, pbx, "back", carriersim.AddressDID(2), takesUpdate, "sendrecv")
		back, err := pbx.Phone("c1").WaitCall(ctx)
		must(t, err)
		must(t, back.Answer(ctx))
		time.Sleep(5 * time.Second)
		freeze(t, ctx, pbx)
		start := time.Now()
		must(t, bob.WaitEnded(ctx))
		t.Logf("the ordinary call ended after %s", time.Since(start))
		time.Sleep(time.Until(start.Add(stays)))
		channels, err := pbx.Asterisk.CLI(ctx, "core show channels concise")
		must(t, err)
		if up := regexp.MustCompile(`(?m)^PJSIP/trk-\S*!Up!`).FindAllString(upChannels(channels), -1); help.EndedByRemote() || back.EndedByRemote() || len(up) != 2 {
			t.Errorf("the emergency call or the call that may be a call back ended (%v, %v):\n%s", help.EndedByRemote(), back.EndedByRemote(), channels)
		}
		must(t, help.Hangup(ctx))
		must(t, back.Hangup(ctx))
	})
}

// With the server down the failsafe marks a call that may be the emergency
// service calling back, so its line is never asked: within the hour after an
// emergency call, of the server's or its own, also while that is up and after
// Asterisk forgot its variables, and no other call (#2976, #3018).
func TestTheFailsafeKnowsACallThatMayBeACallBack(t *testing.T) {
	t.Parallel()
	setup := silenceSetup()
	was := setup.Engine
	setup.Engine = func(p *calls.PBX, cfg *engine.Config) {
		if was != nil {
			was(p, cfg)
		}
		cfg.KeepEmergencyAt = neopbx.KeepEmergencyAt(cliControl{ast: p.Asterisk})
	}
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	cli := func(command string) string {
		t.Helper()
		out, err := pbx.Asterisk.CLI(ctx, command)
		must(t, err)
		return out
	}
	marked := func(what string, want bool) {
		t.Helper()
		id := "m" + strconv.Itoa(int(time.Now().UnixNano()))
		c := callInSilence(ctx, pbx, id, carriersim.AddressDID(2), takesUpdate, "sendrecv")
		bob, err := pbx.Phone("b1").WaitCall(ctx)
		must(t, err)
		must(t, bob.Answer(ctx))
		var got bool
		for _, l := range regexp.MustCompile(`(?m)^PJSIP/trk-[^!]*!neopbx-failsafe-inbound!`).FindAllString(cli("core show channels concise"), -1) {
			got = regexp.MustCompile(`(?m)^\s*_?NPBX_LINE_STAYS=1\s*$`).MatchString(cli("core show channel " + l[:len(l)-len("!neopbx-failsafe-inbound!")]))
		}
		if got != want {
			t.Errorf("%s: marked %v, want %v\n%s", what, got, want, cli("core show channels concise"))
		}
		must(t, bob.Hangup(ctx))
		c.asked(t, ctx, 0)
	}
	ago := func(d time.Duration) string { return strconv.FormatInt(time.Now().Add(-d).Unix(), 10) }

	help, err := pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, help.WaitAnswered(ctx))
	must(t, help.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.StopEngine()
	marked("after an emergency call the server placed", true)
	cli("dialplan set global " + astconf.EmergencyAtVar + " " + ago(time.Hour+time.Minute))
	marked("after it, when Asterisk started again since", true)
	cli("database put neopbx-failsafe server-emergency " + ago(time.Hour+time.Minute))
	marked("an hour after it", false)

	help, err = pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, help.WaitAnswered(ctx))
	marked("while an emergency call of the failsafe is up", true)
	must(t, help.Hangup(ctx))
	for !regexp.MustCompile(`Value: \d+`).MatchString(cli("database get neopbx-failsafe emergency")) {
		time.Sleep(100 * time.Millisecond)
	}
	cli("dialplan set global NPBX_FS_EMERGENCY_AT " + ago(2*time.Hour))
	marked("after it, when only the database knows", true)
	cli("database put neopbx-failsafe emergency " + ago(time.Hour+time.Minute))
	marked("an hour after that", false)
}

// upChannels keeps the name and the state of "core show channels concise".
func upChannels(concise string) string {
	var out string
	for _, l := range regexp.MustCompile(`(?m)^([^!\n]+)!(?:[^!\n]*!){3}([^!\n]*)!`).FindAllStringSubmatch(concise, -1) {
		out += fmt.Sprintf("%s!%s!\n", l[1], l[2])
	}
	return out
}

// streamCallerPerl is silentCallerPerl over a connection, "tcp" or "tls". Its
// arguments are host, protocol, called number, Call-ID, the methods it allows
// and its own port. Once /tmp/gone-<Call-ID> is there it closes the
// connection, and nothing listens on its port, so a new one is refused. With
// /tmp/back-<...> it listens there again (TCP only) and answers, and with
// /tmp/audio-<...> it sends audio. With /tmp/cert-<...> a TLS server takes
// connections there whose certificate nobody accepts, or the one in
// /tmp/c-<Call-ID>.
const streamCallerPerl = `use strict; use IO::Socket::INET; use IO::Select; use IPC::Open2;
sub now { open(my $f, "<", "/proc/uptime") or die; return (split / /, <$f>)[0]; }
my ($host, $proto, $to, $cid, $allow, $port) = @ARGV; $| = 1;
my $rtp = IO::Socket::INET->new(PeerAddr=>$host, PeerPort=>9, Proto=>"udp") or die "udp $!"; my $ip = $rtp->sockhost;
my ($in, $out, $pid, $listen, $other);
if ($proto eq "tls") { $pid = open2($in, $out, "openssl", "s_client", "-quiet", "-verify_quiet", "-bind", "$ip:$port", "-connect", "$host:5061") or die "tls $!"; }
else { $in = $out = IO::Socket::INET->new(PeerAddr=>$host, PeerPort=>5060, LocalAddr=>$ip, LocalPort=>$port, ReuseAddr=>1, Proto=>"tcp") or die "tcp $!"; }
my ($up, $me, $tag, $asked, $until, $buf, $media, $seq) = (uc $proto, "$ip:$port", "", 0, now() + 170, "", 0, 0);
my $first = "From: <sip:+493023125703\@$ip>;tag=1\r\n"; my $contact = "Contact: <sip:x\@$me;transport=$proto>\r\n";
sub sdp { return "v=0\r\no=- 1 1 IN IP4 $ip\r\ns=-\r\nc=IN IP4 $ip\r\nt=0 0\r\nm=audio 40000 RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\na=sendrecv\r\n"; }
sub body { my $b = shift; return ($b ? "Content-Type: application/sdp\r\n" : "")."Content-Length: ".length($b)."\r\n\r\n$b"; }
sub out { syswrite($out, $_[0]); }
sub req { my ($m, $c, $b) = @_; out("$m sip:$to\@$host;transport=$proto SIP/2.0\r\nVia: SIP/2.0/$up $me;branch=z9hG4bK$cid-$c-$m\r\nMax-Forwards: 70\r\n${first}To: <sip:$to\@$host>$tag\r\nCall-ID: $cid\r\nCSeq: $c $m\r\n${contact}Allow: $allow\r\n".body($b)); }
sub took { my $m = shift;
  if ($m =~ /^SIP\/2\.0 (\d+)/) { my $code = $1; my ($c, $of) = $m =~ /^CSeq: (\d+) (\w+)/mi;
    if (!$tag && $code > 100 && $m =~ /^To:[^\r\n]*(;tag=[^\r\n;]+)/mi) { $tag = $1; }
    $media = $1 if $m =~ /^m=audio (\d+)/m; req("ACK", $c, "") if $code >= 200 && $of eq "INVITE"; return 1; }
  my ($m0) = $m =~ /^(\w+) /; return 1 if $m0 eq "ACK";
  my ($via) = $m =~ /^((?:Via:[^\r\n]*\r\n)+)/mi; my ($f) = $m =~ /^(From:[^\r\n]*\r\n)/mi; my ($t) = $m =~ /^(To:[^\r\n]*\r\n)/mi; my ($cs) = $m =~ /^(CSeq:[^\r\n]*\r\n)/mi;
  out("SIP/2.0 200 OK\r\n$via$f$t${cs}Call-ID: $cid\r\n${contact}Allow: $allow\r\n".body($m0 eq "INVITE" ? sdp() : ""));
  $asked++; return $m0 ne "BYE"; }
req("INVITE", 1, sdp());
while (now() < $until) {
  last if -e "/tmp/end-$cid";
  if ($in && !$listen && -e "/tmp/gone-$cid") { if ($pid) { kill 9, $pid; waitpid $pid, 0; } close $in; close $out if $out != $in; $in = $out = undef; print "closed\n"; }
  if (!$other && -e "/tmp/cert-$cid") { -e "/tmp/c-$cid" or system("openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=other.example -keyout /tmp/k-$cid -out /tmp/c-$cid 2>/dev/null");
    $other = fork; if (!$other) { open(STDIN, "<", "/dev/zero"); open(STDOUT, ">", "/tmp/s-$cid"); open(STDERR, ">&", \*STDOUT); exec("openssl", "s_server", "-quiet", "-accept", "$ip:$port", "-cert", "/tmp/c-$cid", "-key", "/tmp/k-$cid"); } }
  if (!$listen && -e "/tmp/back-$cid") { $listen = IO::Socket::INET->new(LocalAddr=>$ip, LocalPort=>$port, Listen=>5, ReuseAddr=>1, Proto=>"tcp") or die "listen $!"; print "back\n"; }
  if ($media && -e "/tmp/audio-$cid") { send($rtp, pack("CCnNN", 128, 8, ++$seq & 65535, $seq * 160, 7).("\xd5" x 160), 0, sockaddr_in($media, inet_aton($host))) for 1; }
  my $s = IO::Select->new(grep { $_ } $in, $listen); if (!$s->count) { select(undef, undef, undef, 0.02); next; }
  for my $r ($s->can_read(0.02)) {
    if ($listen && $r == $listen) { $in = $out = $listen->accept; $buf = ""; next; }
    if (!sysread($r, $buf, 65535, length $buf)) { $in = $out = undef; next; }
    while ($buf =~ /^(.*?\r\n\r\n)/s) { my $h = $1; my ($l) = $h =~ /^(?:Content-Length|l):\s*(\d+)/mi; $l ||= 0;
      last if length($buf) < length($h) + $l; took(substr($buf, 0, length($h) + $l, "")) or $until = 0; }
  }
}
kill 9, $pid if $pid; kill 9, $other if $other; print "asked $asked\n";
`

// A call over a line that takes no new connection ends like one whose line
// gives no answer: after 32 seconds and several questions, not after one. It
// stays when the line takes connections again or sends audio meanwhile, when
// somebody takes the connection whose certificate Asterisk does not accept,
// or which is good but names somebody else (#3017), and when Asterisk cannot ask at all, because the call came over a
// connection the line is not set to (#2975).
func TestALineThatRefusesConnectionsLosesItsCalls(t *testing.T) {
	t.Parallel()
	type caller struct {
		name, proto, allow, then string
		ends                     bool
	}
	for _, line := range []struct {
		transport astconf.Transport
		callers   []caller
	}{
		{astconf.TransportTCP, []caller{{"update", "tcp", takesUpdate, "", true}, {"invite", "tcp", takesNoUpdate, "", true},
			{"back", "tcp", takesUpdate, "back", false}, {"audio", "tcp", takesUpdate, "audio", false}}},
		{astconf.TransportTLS, []caller{{"update", "tls", takesUpdate, "", true}, {"invite", "tls", takesNoUpdate, "", true},
			{"update2", "tls", takesUpdate, "", true}, {"invite2", "tls", takesNoUpdate, "", true}, {"cert", "tls", takesUpdate, "", false},
			{"name", "tls", takesUpdate, "", false}}},
		{astconf.TransportUDP, []caller{{"unaskable", "tcp", takesUpdate, "", false}}},
	} {
		t.Run(string(line.transport), func(t *testing.T) {
			t.Parallel()
			setup := silenceSetup()
			// A phone over TLS, so Asterisk listens there
			setup.Extensions[0].Devices = append(setup.Extensions[0].Devices, calls.Device{ID: "a9", SRTP: true})
			configure := setup.Configure
			setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
				for i := range cfg.Trunks {
					if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
						tr.Transport, tr.QualifySeconds = line.transport, -1
					}
				}
				if line.transport == astconf.TransportTLS {
					cfg.System.TLSCAFile = calls.TLSCertPath
				}
				return configure(p, cfg)
			}
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			callers := map[string]*silentCaller{}
			for i, tc := range line.callers {
				c := &silentCaller{id: tc.name, done: make(chan string, 1)}
				callers[tc.name] = c
				go func() {
					out, errOut, err := pbx.Carrier.Asterisk().Exec(ctx, "perl", "-e", streamCallerPerl, pbx.Asterisk.IP, tc.proto,
						carriersim.AddressDID(3), tc.name, tc.allow, strconv.Itoa(45000+i))
					c.done <- fmt.Sprint(out, errOut, err)
				}()
				// One after the other, so the call's id says which one it is
				must(t, waitAnswered(ctx, pbx, fmt.Sprintf("c%d", i+1)))
			}
			if callers["name"] != nil {
				certificateForAnother(t, ctx, pbx, "name")
			}
			time.Sleep(2*testSilence*time.Second + time.Second)
			for name, c := range callers {
				c.becomes(t, ctx, pbx, "gone")
				if name == "cert" || name == "name" {
					c.becomes(t, ctx, pbx, "cert")
				}
			}
			start := time.Now()
			time.Sleep(testSilence*time.Second + 12*time.Second) // two questions at least could not be sent
			for _, tc := range line.callers {
				if tc.then != "" {
					callers[tc.name].becomes(t, ctx, pbx, tc.then)
				}
			}
			for i, tc := range line.callers {
				if !tc.ends {
					continue
				}
				rec, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", i+1))
				must(t, err)
				took := rec.EndedAt.Sub(start)
				// Over TLS Asterisk may miss that the connection was refused. The last
				// question, after 32 seconds, and the BYE then wait like ones without
				// an answer.
				if took < 30*time.Second || took > testSilence*time.Second+32*time.Second+noAnswerTime {
					t.Errorf("%s: ended after %s", tc.name, took)
				}
				t.Logf("%s: ended after %s", tc.name, took)
				lostLine(t, tc.name, rec)
			}
			if line.transport != astconf.TransportUDP {
				// Over TLS a question may pass for one without an answer, which ends the
				// call too: that the refusal was heard is only in the log
				log, err := pbx.Asterisk.Output(ctx)
				must(t, err)
				if !strings.Contains(log, "the line takes no connection, the call ends if") {
					t.Error("Asterisk heard of no refused connection")
				}
			}
			time.Sleep(time.Until(start.Add(65 * time.Second)))
			for i, tc := range line.callers {
				if rec, ok := pbx.Journal.Get(fmt.Sprintf("c%d", i+1)); !tc.ends && (!ok || rec.Ended()) {
					t.Errorf("%s: the call ended: %+v", tc.name, rec)
				}
				callers[tc.name].becomes(t, ctx, pbx, "end")
				if want := map[string]int{"update": 1, "invite": 1, "back": 5}[tc.name]; want > 0 {
					callers[tc.name].asked(t, ctx, want)
				}
			}
		})
	}
}

// waitAnswered waits until the call's record says it was answered.
func waitAnswered(ctx context.Context, pbx *calls.PBX, id string) error {
	for {
		if rec, ok := pbx.Journal.Get(id); ok && !rec.AnsweredAt.IsZero() {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s was not answered: %w", id, ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Only the line itself ends its call, never the time without media: also not
// when the call was marked meanwhile, or lost the seconds it is asked after
// (#3016).
func TestTheTimeWithoutMediaNeverEndsALinesCall(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, silenceSetup())
	ctx := pbx.WaitRegistered()
	var silent []*silentCaller
	for i, c := range []struct{ id, did, phone, set string }{
		{"marked", carriersim.AddressDID(1), "a1", `NPBX_LINE_STAYS 1`},
		{"unusable", carriersim.AddressDID(2), "b1", `NPBX_LINE_SILENCE_SECONDS none`},
		{"lost", carriersim.AddressDID(4), "c1", `NPBX_LINE_SILENCE_SECONDS ""`},
	} {
		silent = append(silent, callInSilence(ctx, pbx, c.id, c.did, takesUpdate, "sendrecv"))
		phone, err := pbx.Phone(c.phone).WaitCall(ctx)
		must(t, err)
		must(t, phone.Answer(ctx))
		_, err = pbx.Asterisk.CLI(ctx, fmt.Sprintf("dialplan set chanvar PJSIP/trk-addr-%08x %s", 2*i, c.set))
		must(t, err)
	}
	time.Sleep(5 * testSilence * time.Second)
	for i, c := range silent {
		if rec, ok := pbx.Journal.Get(fmt.Sprintf("c%d", i+1)); !ok || rec.Ended() || rec.AnsweredAt.IsZero() {
			t.Errorf("%s: the call ended: %+v", c.id, rec)
		}
	}
	for _, c := range silent {
		c.becomes(t, ctx, pbx, "end")
		c.asked(t, ctx, 0)
	}
	pbx.AssertIdle(ctx)
}

// certificateForAnother gives a caller a certificate of the authority Asterisk
// trusts, for a name that is not the caller's address.
func certificateForAnother(t *testing.T, ctx context.Context, pbx *calls.PBX, id string) {
	t.Helper()
	keyPEM, err := pbx.Asterisk.ReadFile(ctx, calls.TLSKeyPath)
	must(t, err)
	authority, err := tls.X509KeyPair(pbx.TLSCertificate(), []byte(keyPEM))
	must(t, err)
	parent, err := x509.ParseCertificate(authority.Certificate[0])
	must(t, err)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "somebody else"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"other.invalid"}}, parent, &key.PublicKey, authority.PrivateKey)
	must(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	must(t, err)
	_, _, err = pbx.Carrier.Asterisk().Exec(ctx, "sh", "-c", `printf %s "$1" > /tmp/c-$0; printf %s "$2" > /tmp/k-$0`, id,
		string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})))
	must(t, err)
}
