//go:build calls

package calls_test

import (
	"context"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/onsite"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// locationProviderPerl is a provider on a TCP port that takes every call. What it
// does with the ones with a location its first argument says, a digit for each:
// 1 answers after seven seconds without a word before, 2 says after six that it
// tries, 3 works on the call for eight seconds, which it says at once, 4 refuses
// it with 403, 5 says only that it tries, and 6 says nothing at all. A call with
// a location has the first tone, one without the second. It
// writes what comes in to /tmp/location.log: the seconds, the call's number, with
// or without its location, and the request.
const locationProviderPerl = `use strict; use IO::Socket::INET; use IO::Select;
sub now { open(my $f, "<", "/proc/uptime") or die; return (split / /, <$f>)[0]; }
my ($order, $ip, $port, @tones) = @ARGV; @tones = map { pack("H*", $_) } @tones;
my $l = IO::Socket::INET->new(LocalAddr=>$ip, LocalPort=>$port, Listen=>5, ReuseAddr=>1, Proto=>"tcp") or die "listen $!";
open(my $log, ">", "/tmp/location.log") or die; $log->autoflush(1);
my ($n, $located, $start, $s, %buf, %d, @later) = (0, 0, now(), IO::Select->new($l));
sub note { my ($d, $what) = @_; printf $log "%.1f %d %s %s\n", now() - $start, $d->{n}, $d->{loc} ? "with" : "without", $what; }
sub answer { my ($d, $m, $code, $body) = @_; my ($via) = $m =~ /^((?:Via:[^\r\n]*\r\n)+)/mi; my ($f) = $m =~ /^(From:[^\r\n]*\r\n)/mi; my ($t) = $m =~ /^(To:[^\r\n]*)\r\n/mi; my ($cs) = $m =~ /^(CSeq:[^\r\n]*\r\n)/mi;
  $t .= ";tag=p$d->{n}" unless $t =~ /;tag=/ || $code =~ /^100/; $body //= "";
  syswrite($d->{sock}, "SIP/2.0 $code\r\n$via$f$t\r\n${cs}Call-ID: $d->{id}\r\nContact: <sip:p\@$ip:$port;transport=tcp>\r\n".($body ? "Content-Type: application/sdp\r\n" : "")."Content-Length: ".length($body)."\r\n\r\n$body"); }
sub take { my ($d) = @_; $d->{rtp} = IO::Socket::INET->new(LocalAddr=>$ip, Proto=>"udp") or die; note($d, "answers");
  answer($d, $d->{invite}, "200 OK", "v=0\r\no=- 1 1 IN IP4 $ip\r\ns=-\r\nc=IN IP4 $ip\r\nt=0 0\r\nm=audio ".$d->{rtp}->sockport." RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\na=sendrecv\r\n"); }
sub took { my ($sock, $m) = @_; my ($id) = $m =~ /^Call-ID:\s*([^\r\n]+)/mi; my ($what) = $m =~ /^(\w+) /; return if $m =~ /^SIP/;
  my $d = $d{$id};
  if ($what eq "OPTIONS") { answer({ sock => $sock, id => $id, n => 0 }, $m, "200 OK"); return; }
  if ($what eq "INVITE" && !$d) { my $loc = $m =~ /^Geolocation:/mi && $m =~ /Fifth Avenue/;
    $d = $d{$id} = { sock => $sock, id => $id, n => ++$n, loc => $loc, invite => $m, open => 1 }; note($d, "INVITE");
    ($d->{host}) = $m =~ /^c=IN IP4 (\S+)/m; ($d->{media}) = $m =~ /^m=audio (\d+)/m;
    if (!$loc) { answer($d, $m, "100 Trying"); take($d); return; }
    my $does = substr($order, $located++, 1);
    if ($does == 1) { push @later, [now() + 7, sub { take($d) }]; }
    elsif ($does == 2) { push @later, [now() + 6, sub { note($d, "tries"); answer($d, $m, "100 Trying"); }]; }
    elsif ($does == 4) { answer($d, $m, "403 Forbidden"); }
    elsif ($does == 5) { answer($d, $m, "100 Trying"); }
    elsif ($does == 6) { }
    else { answer($d, $m, "100 Trying"); push @later, [now() + 8, sub { take($d) }]; }
    return; }
  return if !$d; note($d, $what);
  if ($what eq "CANCEL") { answer($d, $m, "200 OK"); answer($d, $d->{invite}, "487 Request Terminated"); }
  elsif ($what eq "BYE") { answer($d, $m, "200 OK"); $d->{rtp} = undef; } }
my $next = now();
while (now() - $start < 170) {
  for my $r ($s->can_read(0.004)) {
    if ($r == $l) { $s->add(scalar $l->accept); next; }
    if (!sysread($r, $buf{$r}, 65535, length($buf{$r} // ""))) { $s->remove($r); next; }
    while ($buf{$r} =~ /^\s*(\S.*?\r\n\r\n)/s) { my $h = $1; $buf{$r} =~ s/^\s+//; my ($len) = $h =~ /^(?:Content-Length|l):\s*(\d+)/mi; $len ||= 0;
      last if length($buf{$r}) < length($h) + $len; took($r, substr($buf{$r}, 0, length($h) + $len, "")); } }
  my @due = grep { $_->[0] <= now() } @later; @later = grep { my $x = $_; !grep { $_ == $x } @due } @later; $_->[1]->() for @due;
  while ($next <= now()) { $next += 0.02;
    for my $d (values %d) { next if !$d->{rtp}; my $q = $d->{seq}++; my $at = $q * 160 % 8000;
      send($d->{rtp}, pack("CCnNN", 128, 8, $q & 65535, $q * 160, $d->{n}).substr($tones[$d->{loc} ? 0 : 1], $at, 160), 0, sockaddr_in($d->{media}, inet_aton($d->{host}))); } }
}
`

// aLawSecond is a second of a tone in A-law, in hex.
func aLawSecond(hz float64) string {
	b := make([]byte, 8000)
	for i := range b {
		b[i] = audio.ALaw(int16(8000 * math.Sin(2*math.Pi*hz*float64(i)/8000)))
	}
	return hex.EncodeToString(b)
}

// locationProvider starts the phone system with a line that sends locations to
// locationProviderPerl. what is the provider's log of one call, without the times,
// and waitFor waits until it is as wanted.
func locationProvider(t *testing.T, order string, change func(*engine.Config)) (pbx *calls.PBX, ctx context.Context, what func(call int) []string, waitFor func(call int, want ...string)) {
	t.Helper()
	const port = 5070
	office := onsite.Location{HouseNumber: "350", Street: "Fifth Avenue", City: "New York", State: "NY", PostalCode: "10118", Country: "US", Floor: "3"}
	setup := outsideSetup(func(r *engine.Routing) {
		line := r.Trunks[calls.TrunkAddress]
		line.SendsLocation = true
		r.Trunks[line.ID] = line
		r.EmergencyRing = 10 * time.Second
	})
	setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
		for i := range cfg.Trunks {
			if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
				tr.Host, tr.Port, tr.Transport, tr.QualifySeconds, tr.SendsLocation = p.Carrier.IP(), port, astconf.TransportTCP, -1, true
			}
		}
		return nil
	}
	setup.Engine = func(_ *calls.PBX, cfg *engine.Config) {
		cfg.EmergencyLocation = func(string) string { return office.CivicAddress() }
		if change != nil {
			change(cfg)
		}
	}
	pbx = calls.Start(t, setup)
	pbx.WaitRegistered()
	var cancel context.CancelFunc
	ctx, cancel = context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	provider := pbx.Carrier.Asterisk()
	done := make(chan string, 1)
	go func() {
		out, errOut, err := provider.Exec(ctx, "perl", "-e", locationProviderPerl, order, pbx.Carrier.IP(), fmt.Sprint(port),
			aLawSecond(phonefarm.Tones[0]), aLawSecond(phonefarm.Tones[1]))
		done <- fmt.Sprint(out, errOut, err)
	}()
	what = func(call int) []string {
		text, err := provider.ReadFile(ctx, "/tmp/location.log")
		must(t, err)
		var out []string
		for _, l := range strings.Split(text, "\n") {
			var at float64
			var n int
			var loc, w string
			if _, err := fmt.Sscan(l, &at, &n, &loc, &w); err == nil && n == call {
				out = append(out, loc+" "+w)
			}
		}
		return out
	}
	waitFor = func(call int, want ...string) {
		t.Helper()
		var got []string
		for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if got = what(call); strings.Join(got, ", ") == strings.Join(want, ", ") {
				return
			}
		}
		text, _ := provider.ReadFile(ctx, "/tmp/location.log")
		t.Fatalf("the provider's call %d: %q, want %q; its log:\n%s", call, got, want, text)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if _, err := provider.ReadFile(ctx, "/tmp/location.log"); err == nil {
			break
		} else if time.Now().After(end) {
			select {
			case out := <-done:
				t.Fatalf("the provider ended: %s", out)
			default:
				t.Fatal(err)
			}
		}
	}
	return pbx, ctx, what, waitFor
}

// An emergency call with the caller's location over a line that sends nothing
// back goes out again without it after four seconds, over the same line, and
// the first is given up: when its answer comes after all it ends at once, and
// the caller keeps the one call that has sound. Asterisk may cancel a call only
// once the provider said something, so it does with its first word. A provider
// that says it works on the call keeps it, also for longer, and one that refuses
// it gets it without the location (#2696).
func TestASilentLineCostsAnEmergencyCallItsLocationOnly(t *testing.T) {
	t.Parallel()
	pbx, ctx, what, waitFor := locationProvider(t, "12345", nil)
	located, plain := phonefarm.Tones[0], phonefarm.Tones[1]

	// The provider answers the call it was silent on after all
	start := time.Now()
	out, err := pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	if took := time.Since(start); took < 3500*time.Millisecond || took > 7*time.Second {
		t.Errorf("answered after %s, want about four seconds", took)
	}
	must(t, out.HearsOnly(ctx, plain))
	waitFor(1, "with INVITE", "with answers", "with ACK", "with BYE")
	must(t, out.HearsOnly(ctx, plain))
	waitFor(2, "without INVITE", "without answers", "without ACK")
	must(t, out.Hangup(ctx))
	waitFor(2, "without INVITE", "without answers", "without ACK", "without BYE")

	// It says that it tries, once nobody waits for it any more
	out, err = pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	waitFor(3, "with INVITE", "with tries", "with CANCEL", "with ACK")
	must(t, out.HearsOnly(ctx, plain))
	must(t, out.Hangup(ctx))
	waitFor(4, "without INVITE", "without answers", "without ACK", "without BYE")

	// It works on the call for longer than four seconds
	out, err = pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, located))
	must(t, out.Hangup(ctx))
	waitFor(5, "with INVITE", "with answers", "with ACK", "with BYE")
	if got := what(6); len(got) > 0 {
		t.Errorf("a line that works on the call got it once more: %q", got)
	}

	// It refuses the call outright: the same line gets it without the location
	start = time.Now()
	out, err = pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("answered %s after a refusal", took)
	}
	must(t, out.HearsOnly(ctx, plain))
	must(t, out.Hangup(ctx))
	waitFor(6, "with INVITE", "with ACK")
	waitFor(7, "without INVITE", "without answers", "without ACK", "without BYE")

	// It says that it tries and nothing more: when its time is over, the call
	// goes to the next line and not to this one again
	out, err = pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	waitFor(8, "with INVITE", "with CANCEL", "with ACK")
	if got := what(9); len(got) > 0 {
		t.Errorf("the line whose time was over got the call again: %q", got)
	}
	must(t, out.Hangup(ctx))
	for i, id := range []string{"c1", "c2", "c3", "c4", "c5"} {
		rec, err := pbx.WaitEnded(ctx, id)
		must(t, err)
		line := calls.TrunkAddress
		if i == 4 {
			line = calls.TrunkRegistration
		}
		if !rec.Emergency || rec.TrunkID != line || rec.Outcome != engine.OutcomeAnswered {
			t.Errorf("%s: emergency %v, line %q, %s", id, rec.Emergency, rec.TrunkID, rec.Outcome)
		}
	}
	pbx.AssertIdle(ctx)
}

// standsAfterAsked freezes Asterisk as soon as it said that nothing came back from
// a line, for the next time in stands. goesOn gets the moment it goes on: Docker may
// take seconds to freeze it on a busy machine.
type standsAfterAsked struct {
	asterisk.Port
	t      *testing.T
	pbx    func() *calls.PBX
	stands chan time.Duration
	goesOn chan time.Time
}

func (p standsAfterAsked) Variable(ctx context.Context, id asterisk.ChannelID, name string) (string, error) {
	v, err := p.Port.Variable(ctx, id, name)
	if name != "HANGUPCAUSE_KEYS()" || err != nil || v != "" {
		return v, err
	}
	select {
	case stands := <-p.stands:
		docker, box := p.pbx().Sandbox.Docker, p.pbx().Asterisk.ID
		if err := docker.PauseContainer(context.Background(), box); err != nil {
			p.t.Error(err)
		}
		time.AfterFunc(stands, func() {
			now := time.Now()
			if err := docker.UnpauseContainer(context.Background(), box); err != nil {
				p.t.Error(err)
			}
			p.goesOn <- now
		})
	default:
	}
	return v, err
}

// Asterisk says after four seconds that nothing came back from the line, and then
// stands still for longer than the server waits for its answers. A provider that
// answers meanwhile has the caller once Asterisk goes on, with the location and in
// the one call it got: the line is not hung up because Asterisk did not say
// whether it is up. One that stays silent gets the call without the location then,
// once.
func TestAsteriskStandsStillAsASilentLineIsAskedAboutTheLocation(t *testing.T) {
	t.Parallel()
	var pbx *calls.PBX
	stands, goesOn := make(chan time.Duration, 1), make(chan time.Time, 1)
	pbx, ctx, what, waitFor := locationProvider(t, "16", func(cfg *engine.Config) {
		cfg.CommandTimeout = 1500 * time.Millisecond
		cfg.Asterisk = standsAfterAsked{cfg.Asterisk, t, func() *calls.PBX { return pbx }, stands, goesOn}
		// Not over while Asterisk stands still
		cfg.Routing.(engine.StaticRouting).R.EmergencyRing = time.Minute
	})
	dial := func(d time.Duration) (*phonefarm.Call, time.Duration) {
		t.Helper()
		stands <- d
		out, err := pbx.Phone("a1").Dial(ctx, "112")
		must(t, err)
		must(t, out.WaitAnswered(ctx))
		if len(stands) != 0 {
			t.Fatal("Asterisk did not stand still")
		}
		answered := time.Now()
		return out, answered.Sub(<-goesOn)
	}

	out, took := dial(4500 * time.Millisecond)
	must(t, out.HearsOnly(ctx, phonefarm.Tones[0]))
	waitFor(1, "with INVITE", "with answers", "with ACK")
	time.Sleep(3 * time.Second)
	must(t, out.HearsOnly(ctx, phonefarm.Tones[0]))
	if got := what(2); len(got) > 0 || took > 5*time.Second {
		t.Errorf("answered %s after Asterisk went on; a second call: %q", took, got)
	}
	must(t, out.Hangup(ctx))
	waitFor(1, "with INVITE", "with answers", "with ACK", "with BYE")

	out, took = dial(2500 * time.Millisecond)
	must(t, out.HearsOnly(ctx, phonefarm.Tones[1]))
	waitFor(2, "with INVITE")
	waitFor(3, "without INVITE", "without answers", "without ACK")
	if got := what(4); len(got) > 0 || took > 5*time.Second {
		t.Errorf("answered %s after Asterisk went on; one more call: %q", took, got)
	}
	must(t, out.Hangup(ctx))
	for _, id := range []string{"c1", "c2"} {
		rec, err := pbx.WaitEnded(ctx, id)
		must(t, err)
		if !rec.Emergency || rec.TrunkID != calls.TrunkAddress || rec.Outcome != engine.OutcomeAnswered {
			t.Errorf("%s: emergency %v, line %q, %s", id, rec.Emergency, rec.TrunkID, rec.Outcome)
		}
	}
}

// Turning the setting on for a line reaches an Asterisk that runs: the modules
// load without a restart, and the line gets its second endpoint and keeps its
// own. A line that goes back to UDP loses the endpoint again (#2696).
func TestALineStartsSendingLocationsWithoutARestart(t *testing.T) {
	t.Parallel()
	const password = "test-only-trunk-password"
	s := startRealnetServer(t, password)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cli := func(args ...string) string {
		t.Helper()
		stdin := ""
		if args[1] == "create" {
			stdin = `{"mode":"address","host":"` + s.pbx.Carrier.IP() + `"}`
		}
		code, out, errOut := s.cli(stdin, args...)
		if code != 0 {
			t.Fatalf("%q: %d %s %s", args, code, out, errOut)
		}
		return strings.TrimSpace(out)
	}
	asterisk := func(command string) string {
		t.Helper()
		out, err := s.pbx.Asterisk.CLI(ctx, command)
		must(t, err)
		return out
	}
	endpoints := func(line string) (own, location bool) {
		out := asterisk("pjsip show endpoints")
		return strings.Contains(out, "trk-"+line+" ") || strings.Contains(out, "trk-"+line+"/"), strings.Contains(out, "trk-"+line+"-loc")
	}
	until := func(what, line string, want bool) {
		t.Helper()
		for {
			own, location := endpoints(line)
			if own && location == want {
				return
			}
			if ctx.Err() != nil {
				t.Fatalf("%s: the line's endpoint %v, the one for locations %v; modules %s", what, own, location, asterisk("module show like geoloc"))
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	line := cli("trunks", "create", "--name", "Provider", "--template", "generic", "--transport", "tcp", "--settings-stdin", "--value", "id")
	until("a new line", line, false)
	if out := asterisk("module show like geoloc"); !strings.Contains(out, "0 modules loaded") {
		t.Errorf("no line sends a location, and Asterisk has %s", out)
	}
	cli("trunks", "update", line, "--emergency-location")
	until("with the setting on", line, true)
	cli("trunks", "update", line, "--transport", "udp")
	until("back on UDP", line, false)
}
