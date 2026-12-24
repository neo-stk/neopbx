//go:build calls

package calls_test

import (
	"context"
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

// lineAsks is the time without audio after which Asterisk asks the line in
// these tests (astconf.LineSilenceVar), so a call the outside phone keeps
// silent has later messages from this side.
const lineAsks = 2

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
			cfg.Trunks[i].SilenceSeconds = lineAsks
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

// keepsCallerID checks that the first INVITE shows number, and that every
// later message that says who is on the call says exactly the same. It returns
// how many of the later ones do.
func keepsCallerID(t *testing.T, what, number string, first sipMessage, rest []sipMessage) (repeated int) {
	t.Helper()
	pai := first.header("P-Asserted-Identity")
	if !strings.Contains(first.header("From"), number) || !strings.Contains(pai, number) {
		t.Errorf("%s: From %q, P-Asserted-Identity %q, want %s", what, first.header("From"), pai, number)
	}
	for _, m := range append([]sipMessage{first}, rest...) {
		named := saysWho(m.headers, everybody...)
		if strings.Contains(strings.ToLower(m.headers), "anonymous") || m.header("Privacy") != "" {
			t.Errorf("%s: a message hides the caller:\n%s\n%s", what, m.start, m.headers)
		}
		for _, h := range identityHeaders {
			if v := m.header(h); v != "" && (h != "P-Asserted-Identity" || v != pai) {
				named = append(named, h+": "+v)
			}
		}
		if m.header("P-Asserted-Identity") != "" {
			repeated++
		}
		if len(named) > 0 {
			t.Errorf("%s: %s (%s) names\n%s", what, m.start, m.header("CSeq"), strings.Join(named, "\n"))
		}
	}
	return repeated - 1
}

// A person here who hides their number stays anonymous to the other side
// until the call ends: no message the line gets after the first INVITE
// names them or anybody the call goes on to, for each way a provider takes
// a hidden call (#2936). An ordinary call and an emergency call go on
// showing the number they went out with, and nobody else (#2950).
func TestAPersonWhoHidesTheirNumberStaysHiddenUntilTheCallEnds(t *testing.T) {
	t.Parallel()
	mine := strings.TrimPrefix(carriersim.AddressDID(1), "+49")
	for _, tc := range []struct {
		name   string
		change func(*engine.Trunk)
		// numberInFrom: the provider wants the real number in From, and
		// Privacy: id with it
		numberInFrom bool
	}{
		{"P-Asserted-Identity, anonymous From", nil, false},
		{"P-Preferred-Identity, anonymous From", func(tr *engine.Trunk) { tr.NetworkHeader, tr.HidesOnPrivacy = "ppi", true }, false},
		{"P-Asserted-Identity, real From with Privacy", func(tr *engine.Trunk) { tr.HideMode = engine.HidePrivacy }, true},
		{"no identity header, real From with Privacy", func(tr *engine.Trunk) { tr.NetworkHeader, tr.HideMode = "", engine.HidePrivacy }, true},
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
			in.PauseRTP(true)
			throughAll(t, ctx, pbx, alice)
			must(t, in.WaitEnded(ctx))

			first, rest, carry := later(t, far.received(t, ctx))
			if named := saysWho(first.start+"\n"+first.headers, everybody...); len(named) > 0 {
				t.Errorf("the first INVITE names\n%s", strings.Join(named, "\n"))
			}
			if hidden := strings.Contains(first.header("From"), "anonymous.invalid"); hidden == tc.numberInFrom {
				t.Errorf("the first INVITE has From %q", first.header("From"))
			}
			if carry < 2 {
				t.Errorf("the line got %d later messages that can name somebody, want 2 or more", carry)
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
			if repeated := keepsCallerID(t, what, number, first, rest); repeated < 2 {
				t.Errorf("%s: %d of %d later messages that can name somebody repeat the caller ID, want 2 or more", what, repeated, carry)
			}
		}
		alice, err := pbx.Phone("a1").Dial(ctx, carriersim.National(pbx.Carrier.Phones()[0].Number))
		must(t, err)
		in, err := outside.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, alice.WaitAnswered(ctx))
		in.PauseRTP(true)
		throughAll(t, ctx, pbx, alice)
		must(t, in.WaitEnded(ctx))
		shows("an ordinary call", mine)

		help, err := pbx.Phone("a1").Dial(ctx, "#31#112")
		must(t, err)
		must(t, help.WaitAnswered(ctx))
		must(t, help.Hold(ctx))
		time.Sleep(time.Second)
		must(t, help.Resume(ctx))
		time.Sleep(time.Second)
		must(t, help.Hangup(ctx))
		time.Sleep(500 * time.Millisecond)
		sim, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Emergency() })
		must(t, err)
		first, rest, _ := later(t, far.received(t, ctx))
		keepsCallerID(t, "an emergency call", strings.TrimPrefix(sim.CallerNumber, "+49"), first, rest)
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

// scriptedProviderPerl takes one call on port 5099 of the carrier. It sends
// an UPDATE and a re-INVITE of its own, wants the session refreshed every 45
// seconds by NeoPBX, and prints every message it gets. Its argument says
// whether it takes UPDATE.
const scriptedProviderPerl = `use strict; use IO::Socket::INET; use IO::Select;
my $allow = "INVITE, ACK, BYE, CANCEL".($ARGV[0] ? ", UPDATE" : "");
my $s = IO::Socket::INET->new(LocalPort=>5099, Proto=>"udp") or die "sock $!"; my $sel = IO::Select->new($s);
my ($ip, $peer, $cid, $from, $to, $target, $start, $c, %done) = ("", "", "", "", "", "", 0, 0);
sub now { open(my $f, "<", "/proc/uptime") or die; return (split / /, <$f>)[0]; }
sub sdp { return "v=0\r\no=- 1 ".int(now())." IN IP4 $ip\r\ns=-\r\nc=IN IP4 $ip\r\nt=0 0\r\nm=audio 40000 RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\n"; }
sub body { my $b = shift; return ($b ? "Content-Type: application/sdp\r\n" : "")."Content-Length: ".length($b)."\r\n\r\n$b"; }
sub req { my ($m, $n, $b) = @_;
  send($s, "$m $target SIP/2.0\r\nVia: SIP/2.0/UDP $ip:5099;branch=z9hG4bKown$n$m;rport\r\nMax-Forwards: 70\r\nFrom: $to\r\nTo: $from\r\nCall-ID: $cid\r\nCSeq: $n $m\r\nContact: <sip:x\@$ip:5099>\r\nAllow: $allow\r\n".body($b), 0, $peer); }
my $until = now() + 75;
while (now() < $until) {
  if ($start && now() - $start > 2 && !$done{u}) { $done{u} = 1; req("UPDATE", ++$c, ""); }
  if ($start && now() - $start > 4 && !$done{i}) { $done{i} = 1; req("INVITE", ++$c, sdp()); }
  next unless $sel->can_read(0.1);
  my $m; my $p = recv($s, $m, 65535, 0);
  my ($via) = $m =~ /^((?:Via:[^\r\n]*\r\n)+)/mi; my ($f) = $m =~ /^From: ?([^\r\n]*)/mi; my ($t) = $m =~ /^To: ?([^\r\n]*)/mi; my ($cs) = $m =~ /^(CSeq:[^\r\n]*\r\n)/mi; my ($id) = $m =~ /^Call-ID: ?([^\r\n]*)/mi;
  if ($m !~ /^OPTIONS/) { my $h = $m; $h =~ s/\r//g; $h =~ s/\n\n.*//s; printf "@@ %d %s\n", $start ? now()-$start : 0, $h; }
  if ($m =~ /^SIP\/2\.0 (\d+)/) { if ($1 >= 200 && $cs =~ /INVITE/) { my ($n) = $cs =~ /(\d+)/; req("ACK", $n, ""); } next; }
  next if $m =~ /^ACK/;
  $t .= ";tag=own" unless $t =~ /tag=/;
  if ($m =~ /^INVITE/ && !$start) { ($ip) = $m =~ /^INVITE sip:[^@]*@([0-9.]+)/; ($cid, $from, $to, $peer) = ($id, $f, $t, $p); ($target) = $m =~ /^Contact: ?<([^>]*)>/mi; $start = now(); }
  my $inv = $m =~ /^INVITE/;
  my $x = ($inv || $m =~ /^UPDATE/) ? "Require: timer\r\nSession-Expires: 90;refresher=uac\r\n" : "";
  send($s, "SIP/2.0 200 OK\r\n${via}From: $f\r\nTo: $t\r\n${cs}Call-ID: $id\r\nContact: <sip:x\@$ip:5099>\r\nAllow: $allow\r\nSupported: timer\r\n$x".body($inv ? sdp() : ""), 0, $p);
  last if $m =~ /^BYE/;
}
`

// The refreshes of the session say what every other message of the call says:
// a hidden call is marked private where From holds the number (#2958), and any
// other shows the caller ID it went out with (#2950). So do the answers to
// what the provider sends itself, by either SIP method. Asterisk takes no
// session shorter than 90 seconds, so its first refresh comes 45 seconds after
// the last message of either side: the test runs in CI's part "slow".
func TestSessionRefreshesSayWhatTheFirstInviteSaid(t *testing.T) {
	t.Parallel()
	mine := strings.TrimPrefix(carriersim.AddressDID(1), "+49")
	for _, tc := range []struct{ name, dial, updates string }{
		{"hidden, UPDATE", "#31#", "1"},
		{"hidden, re-INVITE", "#31#", ""},
		{"shown, UPDATE", "", "1"},
		{"shown, re-INVITE", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			setup := hidingSetup(func(tr *engine.Trunk) { tr.HideMode = engine.HidePrivacy })
			routing, configure := setup.Routing, setup.Configure
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := routing(p)
				r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{calls.TrunkAddress}}}
				return r
			}
			setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
				if err := configure(p, cfg); err != nil {
					return err
				}
				for i := range cfg.Trunks {
					if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
						// Only the session timer speaks up on its own here
						tr.Port, tr.SilenceSeconds = 5099, 600
						tr.SessionTimers, tr.SessionMinSeconds, tr.SessionExpiresSeconds = "always", 90, 90
						// The provider starts after Asterisk, whose first OPTIONS
						// would find the line gone
						tr.QualifySeconds = -1
					}
				}
				return nil
			}
			setup.PhoneTimeout = 90 * time.Second
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			done := make(chan string, 1)
			go func() {
				out, _, err := pbx.Carrier.Asterisk().Exec(ctx, "perl", "-e", scriptedProviderPerl, tc.updates)
				if err != nil {
					out += err.Error()
				}
				done <- out
			}()
			time.Sleep(time.Second)
			alice, err := pbx.Phone("a1").Dial(ctx, tc.dial+"03023125110")
			must(t, err)
			must(t, alice.WaitAnswered(ctx))
			time.Sleep(55 * time.Second)
			must(t, alice.Hangup(ctx))
			out := <-done
			var all []sipMessage
			refreshes, answers := 0, 0
			for _, b := range strings.Split(out, "@@ ")[1:] {
				at, msg, _ := strings.Cut(b, " ")
				start, headers, _ := strings.Cut(strings.TrimSpace(msg), "\n")
				m := sipMessage{start, headers}
				all = append(all, m)
				after, _ := strconv.Atoi(at)
				switch k := m.method(); {
				case m.request() && after >= 40 && (k == "INVITE" || k == "UPDATE"):
					refreshes++
				case strings.HasPrefix(m.start, "SIP/2.0 200"):
					answers++
				}
			}
			if refreshes == 0 || answers < 2 {
				t.Fatalf("%d refreshes and %d answers, want 1 and 2 or more:\n%s", refreshes, answers, out)
			}
			first, rest, _ := later(t, all)
			if tc.dial == "" {
				// The refresh itself has From only; the answers repeat it all
				if repeated := keepsCallerID(t, tc.name, mine, first, rest); repeated < 2 {
					t.Errorf("%d later messages repeat the caller ID, want 2 or more", repeated)
				}
				return
			}
			for _, m := range rest {
				k := m.method()
				if (k == "INVITE" || k == "UPDATE") && (m.request() || strings.HasPrefix(m.start, "SIP/2.0 200")) && m.header("Privacy") != "id" {
					t.Errorf("Privacy %q in\n%s\n%s", m.header("Privacy"), m.start, m.headers)
				}
				for _, h := range identityHeaders {
					if v := m.header(h); v != "" {
						t.Errorf("%s names %s: %s", m.start, h, v)
					}
				}
			}
		})
	}
}

// A call that came in on a line tells its provider nobody's name or internal
// number, whoever takes it here and wherever it goes on to (#2950).
func TestACallFromALineIsToldNobodyHere(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, hidingSetup(nil))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	far := watchFarSide(t, ctx, pbx.Carrier.Asterisk(), pbx.Asterisk.IP)
	call, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	bob, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, bob.Answer(ctx))
	must(t, call.WaitAnswered(ctx))
	call.PauseRTP(true)
	time.Sleep(3 * time.Second)
	must(t, bob.Transfer(ctx, "203"))
	carol, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, carol.Answer(ctx))
	time.Sleep(4 * time.Second)
	must(t, carol.Hangup(ctx))
	must(t, call.WaitEnded(ctx))
	asked := 0
	for _, m := range far.received(t, ctx) {
		named := saysWho(m.headers, everybody...)
		for _, h := range identityHeaders {
			if v := m.header(h); v != "" {
				named = append(named, h+": "+v)
			}
		}
		if len(named) > 0 {
			t.Errorf("%s (%s) names\n%s", m.start, m.header("CSeq"), strings.Join(named, "\n"))
		}
		if m.request() && m.method() == "UPDATE" {
			asked++
		}
	}
	if asked == 0 {
		t.Error("the line got no request after the answer")
	}
	pbx.AssertIdle(ctx)
}
