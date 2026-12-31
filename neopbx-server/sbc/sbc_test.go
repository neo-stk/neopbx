package sbc

import (
	"bytes"
	"net/netip"
	"strings"
	"testing"
)

func TestFramesRoundTripAndRefuseOversizedBodies(t *testing.T) {
	var buf bytes.Buffer
	in := SIPFrame("192.168.1.20:5060", []byte("OPTIONS sip:x SIP/2.0\r\n\r\n"))
	if err := WriteFrame(&buf, in); err != nil {
		t.Fatal(err)
	}
	raw := append([]byte(nil), buf.Bytes()...)
	out, err := ReadFrame(&buf, MaxFrame)
	if err != nil || out.Type != FrameSIP || !bytes.Equal(out.Body, in.Body) {
		t.Fatalf("got %v %v", out, err)
	}
	flow, msg, err := ParseSIPFrame(out.Body)
	if err != nil || flow != "192.168.1.20:5060" || !strings.HasPrefix(string(msg), "OPTIONS") {
		t.Fatalf("flow %q msg %q err %v", flow, msg, err)
	}
	if _, err := ReadFrame(bytes.NewReader(raw), 10); err != ErrFrameTooLarge {
		t.Fatalf("a frame over the limit: %v", err)
	}
	ws, err := DecodeFrame(EncodeFrame(in))
	if err != nil || !bytes.Equal(ws.Body, in.Body) {
		t.Fatalf("websocket form: %v", err)
	}
	if _, err := DecodeFrame(EncodeFrame(in)[:10]); err == nil {
		t.Fatal("a cut message was read")
	}
	id, rtcp, pkt, err := ParseDatagram(Datagram(7, true, []byte{1, 2}))
	if err != nil || id != 7 || !rtcp || !bytes.Equal(pkt, []byte{1, 2}) {
		t.Fatal("datagram round trip")
	}
}

func TestCodesNormalizeAndPinsRead(t *testing.T) {
	c := NewCode()
	if len(c) != 24 || strings.Count(c, "-") != 4 {
		t.Fatalf("code %q", c)
	}
	n, ok := NormalizeCode(strings.ToLower(strings.ReplaceAll(c, "-", " ")))
	if !ok || n != strings.ReplaceAll(c, "-", "") {
		t.Fatalf("normalize %q: %q %v", c, n, ok)
	}
	for _, bad := range []string{"", "ABCD", strings.Repeat("O", 20), strings.Repeat("2", 21)} {
		if _, ok := NormalizeCode(bad); ok {
			t.Errorf("%q passed as a code", bad)
		}
	}
	if NewCode() == c {
		t.Fatal("two codes alike")
	}
	if _, ok := NormalizePin("sha256:" + strings.Repeat("Ab", 32)); !ok {
		t.Fatal("pin refused")
	}
	if _, ok := NormalizePin("sha256:abcd"); ok {
		t.Fatal("short pin passed")
	}
}

const invite = "INVITE sip:203@pbx.example.com SIP/2.0\r\n" +
	"v: SIP/2.0/UDP 192.168.1.20:5060;branch=z9hG4bK1;rport\r\n" +
	"f: \"Anna\" <sip:dev-12@pbx.example.com>;tag=a1\r\n" +
	"t: <sip:203@pbx.example.com>\r\n" +
	"i: call-1@192.168.1.20\r\n" +
	"CSeq: 2 INVITE\r\n" +
	"Proxy-Authorization: Digest username=\"dev-12\", realm=\"neopbx\", nonce=\"n, with comma\", response=\"secretresponse\"\r\n" +
	"c: application/sdp\r\n" +
	"l: 160\r\n\r\n" +
	"v=0\r\no=- 1 1 IN IP4 192.168.1.20\r\ns=-\r\nc=IN IP4 192.168.1.20\r\nt=0 0\r\n" +
	"m=audio 11780 RTP/AVP 8 101\r\na=rtpmap:8 PCMA/8000\r\na=rtcp:11791\r\nm=video 0 RTP/AVP 96\r\n"

func TestSIPMessagesAreReadAndWrittenBack(t *testing.T) {
	m, err := ParseMessage([]byte(invite))
	if err != nil {
		t.Fatal(err)
	}
	if !m.Request || m.Method != "INVITE" || m.CallID() != "call-1@192.168.1.20" || m.CSeqMethod() != "INVITE" {
		t.Fatalf("read %+v", m)
	}
	if m.FromUser() != "dev-12" {
		t.Fatalf("from user %q", m.FromUser())
	}
	if u := m.AuthUsers(); len(u) != 1 || u[0] != "dev-12" {
		t.Fatalf("auth users %v", u)
	}
	if !m.HasSDP() {
		t.Fatal("no SDP")
	}
	if r := m.Redacted(); strings.Contains(r, "secretresponse") || strings.Contains(r, "nonce") {
		t.Fatalf("the log line holds the digest: %s", r)
	}
	m.Body = []byte("v=0\r\n")
	out := string(m.Bytes())
	if !strings.Contains(out, "Content-Length: 5\r\n\r\nv=0\r\n") || strings.Contains(out, "l: 160") {
		t.Fatalf("written back: %q", out)
	}
	resp, err := ParseMessage(Response(m, 403, "Forbidden"))
	if err != nil || resp.Status != 403 || resp.CallID() != m.CallID() || !strings.Contains(resp.Header("To"), ";tag=") ||
		resp.Header("Via") != m.Header("Via") {
		t.Fatalf("response %+v %v", resp, err)
	}
	for _, v := range []string{"<sip:dev-3:pw@h>", "sip:dev-3@h", "\"x\" <sips:dev-3@h;transport=tls>;tag=1",
		"\"a <sip:dev-9@h> \\\" b\" <sip:dev-3@h>;tag=1"} {
		if u := URIUser(v); u != "dev-3" {
			t.Errorf("URIUser(%q) = %q", v, u)
		}
	}
	if URIUser("<sip:pbx.example.com>") != "" || URIUser("<tel:+493023125000>") != "" {
		t.Error("a URI without user has one")
	}
	if _, err := ParseMessage([]byte("HELLO\r\n\r\n")); err == nil {
		t.Error("garbage read as SIP")
	}
}

func TestSDPMediaLinesAreReadAndPointedAtTheRelay(t *testing.T) {
	m, _ := ParseMessage([]byte(invite))
	lines := MediaLines(m.Body)
	if len(lines) != 2 || lines[0].Port != 11780 || lines[0].RTCPPort != 11791 ||
		lines[0].Addr != netip.MustParseAddr("192.168.1.20") || lines[1].Port != 0 {
		t.Fatalf("lines %+v", lines)
	}
	out := string(RewriteSDP(m.Body, func(i int) (Local, bool) {
		return Local{Addr: netip.MustParseAddr("127.77.0.3"), Port: 40000 + i*2, RTCPPort: 40001 + i*2}, true
	}))
	for _, want := range []string{"o=- 1 1 IN IP4 127.77.0.3", "c=IN IP4 127.77.0.3", "m=audio 40000 RTP/AVP 8 101", "a=rtcp:40001", "m=video 0 RTP/AVP 96"} {
		if !strings.Contains(out, want) {
			t.Errorf("rewritten SDP lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "192.168.1.20") {
		t.Errorf("the phone's address is left:\n%s", out)
	}
	off := string(RewriteSDP(m.Body, func(int) (Local, bool) { return Local{}, false }))
	if !strings.Contains(off, "m=audio 0 ") {
		t.Errorf("a line without a socket was not turned off:\n%s", off)
	}
	if SessionID("a", 0) == SessionID("a", 1) || SessionID("a", 0) != SessionID("a", 0) {
		t.Error("session ids")
	}
}

func TestContactsPointAtTheGateway(t *testing.T) {
	m, err := ParseMessage([]byte("SIP/2.0 200 OK\r\nCSeq: 2 INVITE\r\nContact: <sip:192.0.2.10:5060>\r\n" +
		"m: \"PBX\" <sip:dev-1@192.0.2.10:5060;transport=udp>;expires=60\r\nContact: sips:s@[2001:db8::1]:5061;q=0.5\r\n" +
		"Contact: *\r\nContent-Length: 0\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	m.PointContactsAt("192.168.1.2:5060")
	want := []string{
		"<sip:192.168.1.2:5060>",
		`"PBX" <sip:dev-1@192.168.1.2:5060;transport=udp>;expires=60`,
		"sips:s@192.168.1.2:5060;q=0.5",
		"*",
	}
	got := m.Headers("Contact")
	if len(got) != len(want) {
		t.Fatalf("contacts %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("contact %d: %q, want %q", i, got[i], want[i])
		}
	}
}

func TestAMessageChangesItsTransportForAPhoneOnTCP(t *testing.T) {
	m, err := ParseMessage([]byte("INVITE sip:dev-5@192.0.2.9 SIP/2.0\r\nVia: SIP/2.0/UDP 10.0.0.1:5060;rport;branch=z9hG4bK1\r\n" +
		"Via: SIP/2.0/UDP 10.0.0.2;branch=z9hG4bK2\r\nContact: <sip:asterisk@10.0.0.1:5060;transport=udp;x=1>;q=1\r\nm: sip:a@10.0.0.1;expires=5\r\nm: *\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	m.SetViaTransport("TCP")
	m.SetContactTransport("tcp")
	if got := m.Headers("Via"); got[0] != "SIP/2.0/TCP 10.0.0.1:5060;rport;branch=z9hG4bK1" || got[1] != "SIP/2.0/UDP 10.0.0.2;branch=z9hG4bK2" {
		t.Errorf("Via: %q", got)
	}
	want := []string{"<sip:asterisk@10.0.0.1:5060;x=1;transport=tcp>;q=1", "<sip:a@10.0.0.1;transport=tcp>;expires=5", "*"}
	for i, got := range m.Headers("Contact") {
		if got != want[i] {
			t.Errorf("Contact %d: %q, want %q", i, got, want[i])
		}
	}
}

func TestURIReadsContactsWithInstanceParam(t *testing.T) {
	for in, want := range map[string]string{
		`<sip:dev-1@192.0.2.10:5060>`:                                  "sip:dev-1@192.0.2.10:5060",
		`"Alice" <sip:dev-1@192.0.2.10:5060;transport=udp>;expires=60`: "sip:dev-1@192.0.2.10:5060;transport=udp",
		`sip:dev-1@192.0.2.10:5060;expires=60`:                         "sip:dev-1@192.0.2.10:5060",
		`<sip:dev-1@192.0.2.10:5060;transport=tcp>;+sip.instance="<urn:uuid:11111111-1111-1111-1111-111111111111>";reg-id=1`: "sip:dev-1@192.0.2.10:5060;transport=tcp",
		`"Alice <x>" <sip:dev-1@192.0.2.10:5060>;+sip.instance="<urn:uuid:11111111-1111-1111-1111-111111111111>"`:            "sip:dev-1@192.0.2.10:5060",
		`sips:dev-1@192.0.2.10:5061;expires=60`: "sips:dev-1@192.0.2.10:5061",
		`<tel:+49112>`:                          "",
	} {
		if got := URI(in); got != want {
			t.Errorf("URI(%q) = %q, want %q", in, got, want)
		}
	}
}

// A phone may write a header's name in any way the server reads as the same.
func TestDropTakesAHeaderOutHoweverItIsWritten(t *testing.T) {
	m, err := ParseMessage([]byte("CANCEL sip:112@pbx.test SIP/2.0\r\nx-neopbx-given-up: yes\r\nCall-ID: a\r\nX-NEOPBX-GIVEN-UP \t:\r\n yes\r\n" +
		" X-Folded: into the line before\r\n\u00a0X-NeoPBX-Given-Up: yes\r\nX-NeoPBX-Given-Up-Not: stays\r\nCSeq: 1 CANCEL\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	m.Drop(GivenUpHeader)
	again, err := ParseMessage(m.Bytes())
	if err != nil || again.Header(GivenUpHeader) != "" || again.CallID() != "a" || again.CSeqMethod() != "CANCEL" || again.Header("X-NeoPBX-Given-Up-Not") != "stays" {
		t.Errorf("%v, left:\n%s", err, m.Bytes())
	}
}
