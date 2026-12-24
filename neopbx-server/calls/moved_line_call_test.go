//go:build calls

package calls_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
)

// movingCallerPerl calls from the carrier's address and, once the test says
// so, asks for the call on a new connection (INVITE with Replaces) and then
// to hand it on (REFER). Its arguments are host, called number, Call-ID and
// the identity headers of the call and of the new connection. It prints the
// answers to both and ends the call when the test says so.
const movingCallerPerl = `use strict; use IO::Socket::INET; use IO::Select;
my ($host, $to, $cid, $first, $new) = @ARGV; for ($first, $new) { s/\|/\r\n/g }
my $s = IO::Socket::INET->new(PeerAddr=>$host, PeerPort=>5060, Proto=>"udp") or die "sock $!";
my $ip = $s->sockhost; my $me = "$ip:".$s->sockport; my $sel = IO::Select->new($s);
my $sdp = "v=0\r\no=- 1 1 IN IP4 $ip\r\ns=-\r\nc=IN IP4 $ip\r\nt=0 0\r\nm=audio 40000 RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\n";
my ($tag, $replaced, $referred, $moved, $handed, $bye) = ("", 0, 0, "none", "none", "no");
sub req { my ($m, $id, $c, $h, $t, $b) = @_;
  $s->send("$m sip:$to\@$host SIP/2.0\r\nVia: SIP/2.0/UDP $me;branch=z9hG4bK$id-$c-$m;rport\r\nMax-Forwards: 70\r\n${h}To: <sip:$to\@$host>$t\r\nCall-ID: $id\r\nCSeq: $c $m\r\nContact: <sip:x\@$me>\r\nAllow: INVITE, ACK, BYE, CANCEL, UPDATE, NOTIFY\r\n".($b ? "Content-Type: application/sdp\r\n" : "")."Content-Length: ".length($b)."\r\n\r\n$b"); }
req("INVITE", $cid, 1, $first, "", $sdp);
my $until = time + 100;
while (time < $until) {
  if ($tag && !$replaced && -e "/tmp/move-$cid") { $replaced = 1; req("INVITE", "$cid-new", 1, "${new}Require: replaces\r\nReplaces: $cid;to-tag=$tag;from-tag=1\r\n", "", $sdp); }
  if ($moved ne "none" && !$referred) { $referred = 1; req("REFER", $cid, 2, "${first}Refer-To: <sip:0\@$host>\r\n", ";tag=$tag", ""); }
  if (-e "/tmp/end-$cid") { req("BYE", $cid, 3, $first, ";tag=$tag", ""); last; }
  next unless $sel->can_read(0.1);
  my $m; $s->recv($m, 65535);
  if ($m =~ /^SIP\/2\.0 (\d+)/) {
    my $code = $1; next if $code < 200;
    my ($c, $of) = $m =~ /^CSeq: (\d+) (\w+)/mi; my ($id) = $m =~ /^Call-ID: (\S+)/mi; my ($t) = $m =~ /^To:[^\r\n]*;tag=([^\r\n;]+)/mi;
    if ($of eq "INVITE") { req("ACK", $id, $c, $id eq $cid ? $first : $new, ";tag=$t", ""); }
    if ($id ne $cid) { $moved = $code } elsif ($of eq "INVITE") { last if $code >= 300; $tag = $t } elsif ($of eq "REFER") { $handed = $code }
    next;
  }
  my ($m0) = $m =~ /^(\w+) /; next if $m0 eq "ACK";
  my ($via) = $m =~ /^((?:Via:[^\r\n]*\r\n)+)/mi; my ($f) = $m =~ /^(From:[^\r\n]*\r\n)/mi; my ($t) = $m =~ /^(To:[^\r\n]*\r\n)/mi; my ($cs) = $m =~ /^(CSeq:[^\r\n]*\r\n)/mi; my ($id) = $m =~ /^(Call-ID:[^\r\n]*\r\n)/mi;
  my $b = $m0 eq "INVITE" ? $sdp : "";
  $s->send("SIP/2.0 200 OK\r\n$via$f$t$cs${id}Contact: <sip:x\@$me>\r\n".($b ? "Content-Type: application/sdp\r\n" : "")."Content-Length: ".length($b)."\r\n\r\n$b");
  if ($m0 eq "BYE") { $bye = "yes"; last; }
}
print "moved $moved handed $handed ended $bye\n";
`

var movedAnswer = regexp.MustCompile(`moved (\w+) handed (\w+) ended (\w+)`)

// A provider that asks for a call on a new connection is refused, and the
// call goes on over the one it has: a caller who withholds their number
// stays anonymous on the phone and in all Asterisk keeps, and one who hides
// nothing goes on showing (#2940). The same holds without the server, and
// a line cannot hand a call on either.
func TestALineCannotMoveItsCallToANewConnection(t *testing.T) {
	t.Parallel()
	from, other := carriersim.PhoneNumber(3), carriersim.PhoneNumber(4)
	last, next := from[len(from)-9:], other[len(other)-9:]
	pbx := calls.Start(t, changesSetup())
	ctx := pbx.WaitRegistered()
	carrier := pbx.Carrier.Asterisk()
	shown := `From: "Max Weber" <sip:` + from + `@carrier.example>;tag=1|` + assertedAs("Max Weber", from)
	hidden := anonymousFrom + assertedAs("Max Weber", from) + privacyID
	moved := `From: "Erika Weber" <sip:` + other + `@carrier.example>;tag=2|` + assertedAs("Erika Weber", other)
	seen, n := 0, 0
	for _, server := range []bool{true, false} {
		if !server {
			pbx.StopEngine()
		}
		for _, hides := range []bool{true, false} {
			n++
			what, id, first := fmt.Sprintf("server %v, hides %v", server, hides), fmt.Sprintf("moves-%d", n), shown
			if hides {
				first = hidden
			}
			done := make(chan string, 1)
			go func() {
				out, _, err := carrier.Exec(ctx, "perl", "-e", movingCallerPerl, pbx.Asterisk.IP, carriersim.AddressDID(2), id, first, moved)
				if err != nil {
					out += err.Error()
				}
				done <- out
			}()
			in, err := pbx.Phone("b1").WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			time.Sleep(500 * time.Millisecond)
			_, _, err = carrier.Exec(ctx, "touch", "/tmp/move-"+id)
			must(t, err)
			time.Sleep(2 * time.Second)
			// The call goes on: the phone can hold and resume it
			must(t, in.Hold(ctx))
			must(t, in.Resume(ctx))
			kept := keptCallers(t, ctx, pbx.Asterisk)
			log := pbx.Phone("b1").Log()
			told := append(saysWho(log[seen:], next, "Erika"), saysWho(kept, next, "Erika")...)
			if hides {
				told = append(told, saysWho(log[seen:], last, "Weber")...)
				if server {
					// Without it the number stays on the line's channel for
					// the blocks, marked private
					told = append(told, saysWho(kept, last, "Weber")...)
				}
			} else if !strings.HasSuffix(in.Identity().User, last) && !strings.HasSuffix(in.Remote().User, last) {
				t.Errorf("%s: the phone shows %+v, want %s", what, in.Identity(), last)
			}
			if len(told) > 0 {
				t.Errorf("%s: the phone was told or Asterisk keeps\n%s", what, strings.Join(told, "\n"))
			}
			_, _, err = carrier.Exec(ctx, "touch", "/tmp/end-"+id)
			must(t, err)
			must(t, in.WaitEnded(ctx))
			seen = len(pbx.Phone("b1").Log())
			out := <-done
			if m := movedAnswer.FindStringSubmatch(out); m == nil || m[1] != "403" || m[2] != "603" || m[3] != "no" {
				t.Errorf("%s: the line says %q, want the new connection refused with 403, the transfer with 603 and the call not ended", what, out)
			}
			if server {
				rec, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", n))
				must(t, err)
				if rec.Outcome != engine.OutcomeAnswered || rec.EndedBy != engine.EndedByCaller {
					t.Errorf("%s: record %+v", what, rec)
				}
			}
		}
	}
	pbx.StartEngine()
	pbx.AssertIdle(ctx)
}
