//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
)

// rawInvitePerl sends one INVITE from inside the carrier's container and
// prints the status line of every answer. Its arguments: Asterisk's
// address, the local port, the Request-URI user, the Call-ID, and for a
// device the endpoint and its password, which answer a 401 with digest
// authentication. Bytes above 0x7F come as \xHH text and are decoded
// here: Docker's exec API is JSON and would turn raw bytes into U+FFFD.
const rawInvitePerl = `use strict; use IO::Socket::INET;
sub md5_hex { my $x = shift; my $f = "/tmp/rawinv.$$"; open(my $o, ">", $f) or die; print $o $x; close $o; my $h = qx(md5sum $f); unlink $f; return substr($h, 0, 32); }
my ($host, $lport, $ruser, $cid, $au, $ap) = @ARGV;
for ($ruser, $cid) { s/\\x([0-9a-fA-F]{2})/chr(hex($1))/ge; }
my $s = IO::Socket::INET->new(PeerAddr=>$host, PeerPort=>5060, Proto=>"udp", LocalPort=>$lport) or die "sock $!";
my $me = $s->sockhost;
my $from = $au ? "<sip:$au\@$host>" : "<sip:+493023125043\@$me>";
my $sdp = "v=0\r\no=- 1 1 IN IP4 $me\r\ns=-\r\nc=IN IP4 $me\r\nt=0 0\r\nm=audio 40000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n";
my $uri = "sip:$ruser\@$host";
sub inv { my ($cseq, $auth, $br) = @_;
  return "INVITE $uri SIP/2.0\r\nVia: SIP/2.0/UDP $me:$lport;branch=z9hG4bK$br;rport\r\nMax-Forwards: 70\r\nFrom: $from;tag=raw\r\nTo: <$uri>\r\nCall-ID: $cid\r\nCSeq: $cseq INVITE\r\nContact: <sip:raw\@$me:$lport>\r\n$auth" . "Content-Type: application/sdp\r\nContent-Length: " . length($sdp) . "\r\n\r\n" . $sdp; }
$s->send(inv(1, "", "rawa$lport"));
my $rin = ""; vec($rin, fileno($s), 1) = 1; my $buf;
for (1..8) { my $r = $rin; last unless select($r, undef, undef, 1); $s->recv($buf, 65535);
  my ($l) = $buf =~ /^(SIP\/2\.0 [^\r\n]*)/; print "$l\n";
  if ($l =~ / 401 / && $au) {
    my ($realm) = $buf =~ /realm="([^"]*)"/; my ($nonce) = $buf =~ /nonce="([^"]*)"/;
    my ($totag) = $buf =~ /^To:[^\r\n]*;tag=([^;\r\n]*)/mi;
    $s->send("ACK $uri SIP/2.0\r\nVia: SIP/2.0/UDP $me:$lport;branch=z9hG4bKrawa$lport;rport\r\nMax-Forwards: 70\r\nFrom: $from;tag=raw\r\nTo: <$uri>;tag=$totag\r\nCall-ID: $cid\r\nCSeq: 1 ACK\r\nContent-Length: 0\r\n\r\n");
    my $ha1 = md5_hex("$au:$realm:$ap"); my $ha2 = md5_hex("INVITE:$uri"); my $cn = "abcd1234";
    my $resp = md5_hex("$ha1:$nonce:00000001:$cn:auth:$ha2");
    $s->send(inv(2, "Authorization: Digest username=\"$au\", realm=\"$realm\", nonce=\"$nonce\", uri=\"$uri\", response=\"$resp\", algorithm=MD5, qop=auth, nc=00000001, cnonce=\"$cn\"\r\n", "rawb$lport")); next; }
  last if $l =~ / [2-6]\d\d / && $l !~ / 401 /; }
`

// escapeHigh writes every byte above 0x7F as \xHH text for rawInvitePerl.
func escapeHigh(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			fmt.Fprintf(&b, `\x%02x`, s[i])
		} else {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// rawInvite sends an INVITE for ruser with the Call-ID cid (raw bytes
// allowed in both) from the carrier's address, the line side, or with
// device set, as that device after digest authentication. It returns the
// status lines of the answers.
func rawInvite(t *testing.T, ctx context.Context, pbx *calls.PBX, port int, ruser, cid, device string) []string {
	t.Helper()
	args := []string{"perl", "-e", rawInvitePerl, pbx.Asterisk.IP, fmt.Sprint(port), escapeHigh(ruser), escapeHigh(cid)}
	if device != "" {
		args = append(args, astconf.DeviceEndpoint(device), pbx.DevicePassword(device))
	}
	out, _, err := pbx.Carrier.Asterisk().Exec(ctx, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(out), "\n")
}

// asteriskCounts are counts in Asterisk's output and its channels.
type asteriskCounts struct{ warnings, errors, ours, inStasis int }

// refusalLine is the line the entry writes for each call it refuses.
const refusalLine = "Refused a call whose number is not valid UTF-8 or whose Call-ID is not ASCII"

func countAsterisk(t *testing.T, ctx context.Context, pbx *calls.PBX) asteriskCounts {
	t.Helper()
	out, err := pbx.Asterisk.Output(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st, err := pbx.Asterisk.CLI(ctx, "core show channels concise")
	if err != nil {
		t.Fatal(err)
	}
	return asteriskCounts{strings.Count(out, "WARNING["), strings.Count(out, "ERROR["), strings.Count(out, refusalLine),
		strings.Count(st, "!Stasis!")}
}
