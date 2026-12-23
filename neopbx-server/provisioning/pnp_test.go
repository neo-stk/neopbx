package provisioning

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// snomPnPSubscribe is the SUBSCRIBE of Snom's page "Overview SIP Plug &
// Play", with CRLF line ends as on the wire.
const snomPnPSubscribe = "SUBSCRIBE sip:MAC%3a00135E874B49@intern.snom.de SIP/2.0\r\n" +
	"Via: SIP/2.0/UDP 192.168.10.67:5060;rport\r\n" +
	"From: <sip:MAC%3a00135E874B49@intern.snom.de>;tag=658512961\r\n" +
	"To: <sip:MAC%3a00135E874B49@intern.snom.de>\r\n" +
	"Call-ID: 1930770594@192.168.10.67\r\n" +
	"CSeq: 1 SUBSCRIBE\r\n" +
	"Event: ua-profile;profile-type=\"device\";vendor=\"OEM\";model=\"OEM\";version=\"7.1.19\"\r\n" +
	"Expires: 0\r\n" +
	"Accept: application/url\r\n" +
	"Contact: <sip:192.168.10.67:5060>\r\n" +
	"Content-Length: 0\r\n\r\n"

type sent struct {
	body string
	to   string
}

func TestPnPAnswersASubscribeWithTheURL(t *testing.T) {
	p := &PnP{URL: func(context.Context) string { return "https://pbx.example.com/provisioning/mac/" },
		Now: func() time.Time { return time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) }}
	var out []sent
	send := func(b []byte, to *net.UDPAddr) error { out = append(out, sent{string(b), to.String()}); return nil }
	from := &net.UDPAddr{IP: net.ParseIP("192.168.10.67"), Port: 5060}
	local := &net.UDPAddr{IP: net.ParseIP("192.168.10.2"), Port: 40000}
	if err := p.Handle(context.Background(), []byte(snomPnPSubscribe), from, local, send); err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Fatalf("%d packets, want the 200 OK and the NOTIFY", len(out))
	}
	ok, notify := out[0], out[1]
	for _, want := range []string{"SIP/2.0 200 OK\r\n", "Via: SIP/2.0/UDP 192.168.10.67:5060;rport=5060;received=192.168.10.67\r\n",
		"Call-ID: 1930770594@192.168.10.67\r\n", "CSeq: 1 SUBSCRIBE\r\n", "To: <sip:MAC%3a00135E874B49@intern.snom.de>;tag="} {
		if !strings.Contains(ok.body, want) {
			t.Errorf("the 200 OK lacks %q:\n%s", want, ok.body)
		}
	}
	if ok.to != "192.168.10.67:5060" || notify.to != "192.168.10.67:5060" {
		t.Errorf("sent to %s and %s", ok.to, notify.to)
	}
	for _, want := range []string{"NOTIFY sip:192.168.10.67:5060 SIP/2.0\r\n", "Via: SIP/2.0/UDP 192.168.10.2:40000;branch=z9hG4bK",
		"Event: ua-profile;profile-type=\"device\"", "Subscription-State: terminated;reason=timeout\r\n",
		"Content-Type: application/url\r\n", "Content-Length: 41\r\n\r\nhttps://pbx.example.com/provisioning/mac/"} {
		if !strings.Contains(notify.body, want) {
			t.Errorf("the NOTIFY lacks %q:\n%s", want, notify.body)
		}
	}
	// The NOTIFY's From carries the tag of the 200 OK's To, in one dialog
	toLine := ok.body[strings.Index(ok.body, "\r\nTo: ")+2:]
	toLine = toLine[:strings.Index(toLine, "\r\n")]
	tag := toLine[strings.Index(toLine, ";tag=")+5:]
	if !strings.Contains(notify.body, "From: <sip:MAC%3a00135E874B49@intern.snom.de>;tag="+tag+"\r\n") {
		t.Errorf("the NOTIFY is not in the dialog of tag %s:\n%s", tag, notify.body)
	}
	seen := p.Seen()
	if len(seen) != 1 || seen[0].MAC != "00135e874b49" || seen[0].Firmware != "7.1.19" || seen[0].Address != "192.168.10.67" {
		t.Errorf("seen: %+v", seen)
	}
}

func TestPnPIgnoresOtherPackets(t *testing.T) {
	p := &PnP{URL: func(context.Context) string { return "https://pbx.example.com/provisioning/mac/" }}
	from := &net.UDPAddr{IP: net.ParseIP("192.0.2.1"), Port: 5060}
	for name, pkt := range map[string]string{
		"another event": strings.Replace(snomPnPSubscribe, "Event: ua-profile", "Event: presence", 1),
		"an INVITE":     strings.Replace(snomPnPSubscribe, "SUBSCRIBE sip:", "INVITE sip:", 1),
		"no MAC":        strings.ReplaceAll(snomPnPSubscribe, "MAC%3a00135E874B49", "alice"),
		"garbage":       "hello",
	} {
		n := 0
		_ = p.Handle(context.Background(), []byte(pkt), from, from, func([]byte, *net.UDPAddr) error { n++; return nil })
		if n != 0 {
			t.Errorf("%s got %d answers", name, n)
		}
	}
	// Without a URL the phone gets the 200 OK, and no address
	p.URL = func(context.Context) string { return "" }
	n := 0
	_ = p.Handle(context.Background(), []byte(snomPnPSubscribe), from, from, func([]byte, *net.UDPAddr) error { n++; return nil })
	if n != 1 {
		t.Errorf("without a URL: %d packets, want only the 200 OK", n)
	}
}

// TestPnPOverUDP runs the listener loop on loopback sockets: a phone sends
// its SUBSCRIBE and reads the 200 OK and the NOTIFY.
func TestPnPOverUDP(t *testing.T) {
	in, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	out, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	p := &PnP{URL: func(context.Context) string { return "https://pbx.example.com/provisioning/mac/" }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Serve(ctx, in, out) }()
	phone, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	port := phone.LocalAddr().(*net.UDPAddr).Port
	pkt := strings.ReplaceAll(snomPnPSubscribe, "192.168.10.67:5060", "127.0.0.1:"+strconv.Itoa(port))
	if _, err := phone.WriteToUDP([]byte(pkt), in.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	_ = phone.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 4096)
	var got []string
	for len(got) < 2 {
		n, _, err := phone.ReadFromUDP(buf)
		if err != nil {
			t.Fatalf("after %d packets: %v", len(got), err)
		}
		got = append(got, string(buf[:n]))
	}
	if !strings.HasPrefix(got[0], "SIP/2.0 200 OK") || !strings.HasPrefix(got[1], "NOTIFY ") || !strings.HasSuffix(got[1], "https://pbx.example.com/provisioning/mac/") {
		t.Errorf("packets:\n%s\n---\n%s", got[0], got[1])
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("Serve: %v", err)
	}
}

// TestPnPAnswersOnlyTheSender: a Contact that names another host does not
// make the server send packets there.
func TestPnPAnswersOnlyTheSender(t *testing.T) {
	p := &PnP{URL: func(context.Context) string { return "https://pbx.example.com/provisioning/mac/" }}
	from := &net.UDPAddr{IP: net.ParseIP("192.168.10.67"), Port: 5060}
	pkt := strings.Replace(snomPnPSubscribe, "Contact: <sip:192.168.10.67:5060>", "Contact: <sip:203.0.113.9:5070>", 1)
	var to []string
	_ = p.Handle(context.Background(), []byte(pkt), from, from, func(_ []byte, a *net.UDPAddr) error { to = append(to, a.String()); return nil })
	if len(to) != 2 || to[0] != "192.168.10.67:5060" || to[1] != "192.168.10.67:5060" {
		t.Errorf("sent to %v, want only the sender", to)
	}
}

// TestAPhoneThatAnsweredStaysListed: while made-up senders fill the list, a
// phone that answered the NOTIFY stays for ten minutes, also when others
// announce it or send in its name (#2766).
func TestAPhoneThatAnsweredStaysListed(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	p := &PnP{URL: func(context.Context) string { return "https://pbx.example.com/provisioning/mac/" }, Now: func() time.Time { return now }}
	announce := func(mac, ip string) string {
		var notify string
		pkt := strings.ReplaceAll(strings.ReplaceAll(snomPnPSubscribe, "192.168.10.67", ip), "00135E874B49", mac)
		if err := p.Handle(t.Context(), []byte(pkt), &net.UDPAddr{IP: net.ParseIP(ip), Port: 5060}, &net.UDPAddr{IP: net.ParseIP("192.168.10.2"), Port: 40000},
			func(b []byte, _ *net.UDPAddr) error { notify = string(b); return nil }); err != nil {
			t.Fatal(err)
		}
		return notify
	}
	answer := func(notify, ip string) {
		_, headers, _ := strings.Cut(notify, "\r\n")
		p.Answered([]byte("SIP/2.0 200 OK\r\n"+headers), &net.UDPAddr{IP: net.ParseIP(ip), Port: 5060})
	}
	const phone, home = "00135e874b49", "192.168.10.67"
	listed := func(mac string) string {
		for _, x := range p.Seen() {
			if x.MAC == mac {
				return x.Address
			}
		}
		return ""
	}
	n := 0
	flood := func(minutes int) {
		for i := range minutes {
			now = now.Add(time.Minute)
			made := 40
			if i == 0 {
				made = pnpMax + 100
			}
			for range made {
				n++
				announce(fmt.Sprintf("0A%010X", n), fmt.Sprintf("10.%d.%d.%d", n>>16&255, n>>8&255, n&255))
			}
			// In the phone's own name and from its address
			for i := range 18 {
				announce(fmt.Sprintf("0B%010X", n+i), home)
			}
			announce(phone, "10.200.0.1")
		}
	}
	answer(announce(phone, home), home)
	flood(9)
	if at := listed(phone); at != home {
		t.Errorf("the phone is listed at %q nine minutes later, want %s", at, home)
	}
	if got := len(p.Seen()); got != pnpMax {
		t.Errorf("%d phones listed, want %d", got, pnpMax)
	}
	// An answer from elsewhere proves nothing
	notify := announce("00135E000001", "192.168.10.68")
	answer(notify, "192.168.10.99")
	flood(1)
	if listed("00135e000001") != "" {
		t.Error("a phone somebody else answered for stays listed")
	}
}
