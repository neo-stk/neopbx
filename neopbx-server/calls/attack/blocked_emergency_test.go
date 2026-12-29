//go:build calls

package attack_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/icholy/digest"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ami"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// The section [blocked] of neopbx_limits.conf (docker/asterisk/res_pjsip_neopbx_limits.c):
// from a network it names Asterisk takes calls to emergency numbers and nothing else.

// emergencyNumbers are the lines of the section that name every way to
// dial the country's emergency numbers, also behind outside lines.
func emergencyNumbers(t *testing.T, country string, outside ...numbering.OutsideLine) []string {
	t.Helper()
	plan, err := numbering.Get(country)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for f := range plan.EmergencyForms() {
		out = append(out, "number = "+f)
		for _, l := range outside {
			pre := l.Prefix + strings.Repeat("X", l.Digits)
			out = append(out, "number = "+pre+f)
			if rest, ok := strings.CutPrefix(f, l.Prepend); ok && rest != "" {
				out = append(out, "number = "+pre+rest)
			}
		}
	}
	for _, c := range plan.PresentationCodes() {
		out = append(out, "code = "+c)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// setBlocked writes the section into the running Asterisk's file, in place
// of one that is there, and loads it.
func setBlocked(t *testing.T, p *calls.PBX, lines ...string) {
	t.Helper()
	if err := loadBlocked(p.Context(), p, lines...); err != nil {
		t.Fatal(err)
	}
}

func loadBlocked(ctx context.Context, p *calls.PBX, lines ...string) error {
	conf, err := p.Asterisk.ReadFile(ctx, sandbox.ConfigDir+"/"+astconf.FileLimits)
	if err != nil {
		return err
	}
	conf, _, _ = strings.Cut(conf, "\n[blocked]\n")
	conf += "\n[blocked]\n" + strings.Join(lines, "\n") + "\n"
	if err := p.Asterisk.Put(ctx, sandbox.Upload{Dir: sandbox.ConfigDir, Files: map[string][]byte{astconf.FileLimits: []byte(conf)}}); err != nil {
		return err
	}
	out, err := p.Asterisk.CLI(ctx, "module reload "+astconf.ModuleLimits)
	if err == nil && !strings.Contains(out, "reloaded") {
		err = errors.New(out)
	}
	return err
}

// rawPhone sends single requests as user from a socket of its own.
type rawPhone struct {
	conn            net.Conn
	registrar, user string
	seq             int
}

// dialRaw makes one that speaks UDP ("udp4") or TCP ("tcp4").
func dialRaw(network, ip, registrar, user string) (*rawPhone, error) {
	d := net.Dialer{LocalAddr: &net.UDPAddr{IP: net.ParseIP(ip)}, Timeout: 5 * time.Second}
	if network == "tcp4" {
		d.LocalAddr = &net.TCPAddr{IP: net.ParseIP(ip)}
	}
	conn, err := d.Dial(network, registrar)
	if err != nil {
		return nil, err
	}
	return &rawPhone{conn: conn, registrar: registrar, user: user}, nil
}

func newRawPhone(t *testing.T, ip, registrar, user string) *rawPhone {
	t.Helper()
	r, err := dialRaw("udp4", ip, registrar, user)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.conn.Close() })
	return r
}

// send sends one request to number, "" for the server itself, with the
// further header lines.
func (r *rawPhone) send(method, number string, headers ...string) {
	r.seq++
	at := r.registrar
	if number != "" {
		at = number + "@" + at
	}
	local := r.conn.LocalAddr().String()
	fmt.Fprintf(r.conn, "%s sip:%s SIP/2.0\r\nVia: SIP/2.0/%s %s;branch=z9hG4bKraw%d;rport\r\nMax-Forwards: 70\r\nFrom: <sip:%s@%s>;tag=r%d\r\n"+
		"To: <sip:%s>\r\nCall-ID: raw-%d-%s\r\nCSeq: 1 %s\r\nContact: <sip:%s@%s>\r\n%sContent-Length: 0\r\n\r\n",
		method, at, strings.ToUpper(r.conn.LocalAddr().Network()), local, r.seq, r.user, r.registrar, r.seq, at, r.seq, local, method, r.user, local, strings.Join(append(headers, ""), "\r\n"))
}

// ask is send that returns the status of the answer, 0 for none, and the
// answer.
func (r *rawPhone) ask(method, number string, headers ...string) (int, string) {
	r.send(method, number, headers...)
	_ = r.conn.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 8192)
	for {
		n, err := r.conn.Read(buf)
		if err != nil {
			return 0, ""
		}
		// An answer to an earlier request may still come
		if a := string(buf[:n]); strings.Contains(a, fmt.Sprintf("raw-%d-", r.seq)) {
			code, _ := strconv.Atoi(strings.Fields(a)[1])
			return code, a
		}
	}
}

func (r *rawPhone) status(method, number string, headers ...string) int {
	code, _ := r.ask(method, number, headers...)
	return code
}

// login answers a challenge for a call to number with password.
func (r *rawPhone) login(t *testing.T, challenge, number, password string) string {
	t.Helper()
	h := http.Header{}
	for line := range strings.SplitSeq(challenge, "\r\n") {
		if v, ok := strings.CutPrefix(line, "WWW-Authenticate: "); ok {
			h.Add("WWW-Authenticate", v)
		}
	}
	chal, err := digest.FindChallenge(h)
	if err != nil {
		t.Fatalf("no challenge: %v in %s", err, challenge)
	}
	cred, err := digest.Digest(chal, digest.Options{Method: "INVITE", URI: "sip:" + number + "@" + r.registrar, Username: r.user, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	return "Authorization: " + cred.String()
}

// startBlockable starts a PBX with the simulated carrier, whose emergency
// numbers lead nowhere else, and returns the address its phones share.
func startBlockable(t *testing.T, carrier carriersim.Options) (p *calls.PBX, ip, registrar string) {
	t.Helper()
	p = calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		},
		Carrier:           &carrier,
		EmergencyCallerID: carriersim.AddressDID(1),
		Routing:           func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, nil) },
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.System.AMI = astconf.AMIServer{Port: 5038, Secret: amiSecret}
			cfg.RequestLimit = astconf.RequestLimit{AddressPerSecond: 100, PhonePerSecond: 30}
			return nil
		},
	})
	ip, _, err := net.SplitHostPort(p.Phone("a1").Addr())
	if err != nil {
		t.Fatal(err)
	}
	return p, ip, p.Asterisk.IP + ":5060"
}

// newPhone is a phone that never registered.
func newPhone(t *testing.T, ip, registrar, user, password string, transport phonefarm.Transport) *phonefarm.Phone {
	t.Helper()
	ph, err := phonefarm.NewPhone(phonefarm.Config{User: user, Password: password, Registrar: registrar, IP: ip, Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ph.Close() })
	return ph
}

// callsEmergency calls 112 and waits until the call has audio.
func callsEmergency(ctx context.Context, t *testing.T, ph *phonefarm.Phone) *phonefarm.Call {
	t.Helper()
	call, err := ph.Dial(ctx, "112")
	if err != nil {
		t.Fatal(err)
	}
	if err := call.WaitAnswered(ctx); err != nil {
		t.Fatalf("the emergency call was not answered: %v", err)
	}
	if err := call.HearsOnly(ctx, carriersim.EmergencyTone); err != nil {
		t.Fatal(err)
	}
	return call
}

// TestABlockedAddressCallsEmergencyNumbersAlone: a phone with its password
// calls 112 from a blocked address, one that never registered too. Every
// other request from there gets the address list's 403, whoever sends it,
// but for those of a call that was up before the block, and an address left
// out of the blocked network is answered as before.
func TestABlockedAddressCallsEmergencyNumbersAlone(t *testing.T) {
	t.Parallel()
	p, ip, registrar := startBlockable(t, carriersim.Options{})
	net24 := netip.PrefixFrom(netip.MustParseAddr(ip), 24).Masked().String()
	numbers := emergencyNumbers(t, "DE", numbering.OutsideLine{Prefix: "9"}, numbering.OutsideLine{Prefix: "7", Digits: 2, Prepend: "11"})
	block := func(more ...string) {
		t.Helper()
		setBlocked(t, p, slices.Concat([]string{"network = 192.0.2.0/24", "network = " + net24, "network = 2001:db8::/32"}, more, numbers)...)
	}
	raw := 0
	from := func() *rawPhone { raw++; return newRawPhone(t, ip, registrar, fmt.Sprintf("x%d", raw)) }

	for _, method := range []string{"REGISTER", "OPTIONS"} {
		if got := from().status(method, ""); got == 403 || got == 0 {
			t.Fatalf("%s before the block: %d", method, got)
		}
	}
	before := p.Context()
	up, err := p.Phone("a1").Dial(before, "202")
	if err != nil {
		t.Fatal(err)
	}
	in, err := p.Phone("b1").WaitCall(before)
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Answer(before); err != nil {
		t.Fatal(err)
	}
	if err := up.WaitAnswered(before); err != nil {
		t.Fatal(err)
	}
	block()
	if err := up.Hangup(before); err != nil {
		t.Errorf("hang up a call from before the block: %v", err)
	}
	if _, err := p.WaitEnded(before, "c1"); err != nil {
		t.Errorf("the call from before the block goes on: %v", err)
	}
	for _, r := range []struct{ method, number string }{
		{"REGISTER", ""}, {"OPTIONS", ""}, {"SUBSCRIBE", "201"}, {"MESSAGE", "112"}, {"BYE", "112"}, {"REFER", "112"}, {"INVITE", "202"}, {"INVITE", ""},
	} {
		if got := from().status(r.method, r.number); got != 403 {
			t.Errorf("%s %s: %d, want 403", r.method, r.number, got)
		}
	}
	for _, number := range []string{"112", "110", "0112", "+49112", "0049112", "+49-112", "+49%C2%A0112", "1%E2%80%931%E2%80%932", "112%23", "112,1", "112;phone-context=+49",
		"112ext5", "#31#112", "*31#%2331%23112", "*67110", "*67#31#*31#112", "9112", "9#31#110", "7422", "742112"} {
		number = strings.ReplaceAll(number, "#", "%23")
		if got := from().status("INVITE", number); got != 401 {
			t.Errorf("a call to %s: %d, want 401", number, got)
		}
	}
	for _, number := range []string{"2112", "0302112", "+4930112", "112112", "1120", "11", "9202", "202%00112", "202;112", "a112", "4a2", "%2331%23202", "%2331%23", "*67*67*67*67112", "99112", "742", "7203",
		strings.Repeat("0", 90) + "112"} {
		if got := from().status("INVITE", number); got != 403 {
			t.Errorf("a call to %s: %d, want 403", number, got)
		}
	}
	if got := from().status("INVITE", "112", "Replaces: abc;to-tag=1;from-tag=2"); got != 403 {
		t.Errorf("a call to 112 that replaces another: %d, want 403", got)
	}

	// The right password is no way around it, also for a phone that registered before
	ctx := p.Context()
	call, err := p.Phone("a1").Dial(ctx, "202")
	if err != nil {
		t.Fatal(err)
	}
	if code, err := call.WaitFailed(ctx); err != nil || code != 403 {
		t.Errorf("a call to another number: %d %v, want 403", code, err)
	}
	var se *phonefarm.StatusError
	fresh := newPhone(t, ip, registrar, "dev-a1", p.DevicePassword("a1"), phonefarm.UDP)
	if err := fresh.Register(ctx); !errors.As(err, &se) || se.Code != 403 {
		t.Errorf("a registration: %v, want 403", err)
	}

	// The call has audio, can be held, and leads nowhere else
	call = callsEmergency(ctx, t, fresh)
	if err := call.Hold(ctx); err != nil {
		t.Errorf("hold: %v", err)
	}
	if err := call.Resume(ctx); err != nil {
		t.Errorf("resume: %v", err)
	}
	if err := call.Transfer(ctx, "202"); err == nil {
		t.Error("the emergency call was transferred")
	}
	if err := call.HearsOnly(ctx, carriersim.EmergencyTone); err != nil {
		t.Fatal(err)
	}
	if err := call.Hangup(ctx); err != nil {
		t.Fatal(err)
	}
	if rec, err := p.WaitEnded(ctx, "c2"); err != nil || !rec.Emergency || rec.AnsweredAt.IsZero() {
		t.Fatalf("emergency call: %+v, %v", rec, err)
	}

	block("except = " + ip + "/32")
	if got := from().status("REGISTER", ""); got != 401 {
		t.Errorf("an address left out of the block: %d, want 401", got)
	}

	// A line is found by its address and asked for no password
	if _, err := p.Reconfigure(p.Context(), func(c *astconf.Config) { c.Trunks[0].Match = []string{ip} }); err != nil {
		t.Fatal(err)
	}
	block()
	if got := from().status("INVITE", "112"); got != 403 {
		t.Errorf("a call of a line: %d, want 403", got)
	}
	known := from()
	known.user = "dev-a1"
	if got := known.status("INVITE", "112"); got != 401 {
		t.Errorf("a phone's call from the address of a line: %d, want 401", got)
	}
	p.AssertIdle(p.Context())
}

// TestTheListTheServerWritesLetsCodesOnBothSidesOfAnOutsideLineThrough: with the
// file as astconf writes it, a phone at a blocked address dials 112 with codes
// that hide or show its number before the outside line, behind it and on both
// sides. The same codes open no other number.
func TestTheListTheServerWritesLetsCodesOnBothSidesOfAnOutsideLineThrough(t *testing.T) {
	t.Parallel()
	p, ip, registrar := startBlockable(t, carriersim.Options{})
	if _, err := p.Reconfigure(p.Context(), func(c *astconf.Config) {
		c.Emergency.OutsideLines = []numbering.OutsideLine{{Prefix: "9"}}
		c.Blocked = &astconf.Blocked{Networks: []string{netip.PrefixFrom(netip.MustParseAddr(ip), 24).Masked().String()}}
	}); err != nil {
		t.Fatal(err)
	}
	raw := 0
	for want, numbers := range map[int][]string{
		401: {"112", "9112", "9#31#112", "9#31#*31#112", "9*31##31#110", "#31#9*31#112", "#31#*31#9#31#*31#112", "9*67#31#0049112"},
		403: {"202", "9202", "9#31#*31#202", "9#31#*31#", "9#31#9112", "99112", "9#31#*31#1120", "8#31#*31#112", "9#32#*31#112"},
	} {
		for _, number := range numbers {
			raw++
			got := newRawPhone(t, ip, registrar, fmt.Sprintf("y%d", raw)).status("INVITE", strings.ReplaceAll(number, "#", "%23"))
			if got != want {
				t.Errorf("a call to %s: %d, want %d", number, got, want)
			}
		}
	}
}

// TestWrongPasswordsUseUpOnePhonesEmergencyCallsFromABlockedAddress: ten
// wrong passwords for a phone are counted as from any address, then its
// calls from there are left out, whatever is written behind its name. Another
// phone at the address still calls 112, also after a wrong password of its
// own, and so does the same phone over TCP, where no sender is forged.
func TestWrongPasswordsUseUpOnePhonesEmergencyCallsFromABlockedAddress(t *testing.T) {
	t.Parallel()
	p, ip, registrar := startBlockable(t, carriersim.Options{})
	var failed atomic.Int64
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := ami.New(ami.Config{Addr: net.JoinHostPort(p.Asterisk.IP, "5038"), Username: astconf.AMIUser, Secret: amiSecret})
	go client.Run(ctx, func(e ami.Event) {
		if e.Name() == "ChallengeResponseFailed" {
			failed.Add(1)
		}
	})
	if !waitUntil(30*time.Second, client.Connected) {
		t.Fatal("the manager interface did not connect")
	}
	setBlocked(t, p, append(emergencyNumbers(t, "DE"), "network = "+ip+"/32")...)

	guess := newRawPhone(t, ip, registrar, "dev-a1")
	code, challenge := guess.ask("INVITE", "112")
	if code != 401 {
		t.Fatalf("a call to 112: %d, want 401", code)
	}
	wrong, right := guess.login(t, challenge, "112", "guess"), guess.login(t, challenge, "112", p.DevicePassword("a1"))
	for i := range 10 {
		if got := guess.status("INVITE", "112", wrong); got != 401 {
			t.Fatalf("wrong password %d: %d, want 401", i+1, got)
		}
		time.Sleep(200 * time.Millisecond) // the limit per phone is another one
	}
	waitFor(t, "the events about ten wrong passwords", 5*time.Second, func() bool { return failed.Load() == 10 })
	time.Sleep(3 * time.Second) // room for the next requests within the limit per phone
	for _, user := range []string{"dev-a1", "dev-a1;x=1"} {
		guess.user = user
		if got := guess.status("INVITE", "112", right); got != 0 {
			t.Errorf("%s after ten wrong passwords: %d, want no answer", user, got)
		}
	}
	pctx := p.Context()
	mistyped, err := newPhone(t, ip, registrar, "dev-b1", "guess", phonefarm.UDP).Dial(pctx, "112")
	if err != nil {
		t.Fatal(err)
	}
	if code, err := mistyped.WaitFailed(pctx); err != nil || code != 401 {
		t.Errorf("a wrong password: %d %v, want 401", code, err)
	}
	for _, ph := range []*phonefarm.Phone{
		newPhone(t, ip, registrar, "dev-b1", p.DevicePassword("b1"), phonefarm.UDP),
		newPhone(t, ip, registrar, "dev-a1", p.DevicePassword("a1"), phonefarm.TCP),
	} {
		pctx = p.Context()
		if err := callsEmergency(pctx, t, ph).Hangup(pctx); err != nil {
			t.Fatal(err)
		}
	}
	p.AssertIdle(p.Context())
}

// TestAnEmergencyCallFromABlockedAddressCanBeGivenUp: a caller who hangs up
// while 112 still rings ends the call.
func TestAnEmergencyCallFromABlockedAddressCanBeGivenUp(t *testing.T) {
	t.Parallel()
	p, ip, registrar := startBlockable(t, carriersim.Options{RingEmergency: carriersim.Address})
	setBlocked(t, p, append(emergencyNumbers(t, "DE"), "network = "+ip+"/32")...)
	if got := newRawPhone(t, ip, registrar, "x1").status("REGISTER", ""); got != 403 {
		t.Fatalf("a registration: %d, want 403", got)
	}
	ctx := p.Context()
	call, err := newPhone(t, ip, registrar, "dev-a1", p.DevicePassword("a1"), phonefarm.UDP).Dial(ctx, "112")
	if err != nil {
		t.Fatal(err)
	}
	if err := call.WaitRinging(ctx); err != nil {
		t.Fatal(err)
	}
	if err := call.Hangup(ctx); err != nil {
		t.Fatal(err)
	}
	p.AssertIdle(ctx)
}

// TestEmergencyCallsFromABlockedAddressAreLimited: what a blocked address
// sends to emergency numbers has a limit of its own, and one name takes a
// small part of it. A phone on a connection of its own calls meanwhile,
// whatever is sent in its name over UDP or another connection.
func TestEmergencyCallsFromABlockedAddressAreLimited(t *testing.T) {
	t.Parallel()
	const addressRate, phoneRate, burst, seconds = 20, 1, 10, 4
	p, ip, registrar := startBlockable(t, carriersim.Options{})
	setBlocked(t, p, append(emergencyNumbers(t, "DE"), "network = "+ip+"/32")...)
	for _, f := range []struct {
		what string
		rate int
		user func(i int) string
	}{
		{"one name", phoneRate, func(int) string { return "dev-a1" }},
		{"many names", addressRate, func(i int) string { return fmt.Sprintf("x%d", i) }},
	} {
		begin := time.Now()
		stop := sendTo(t, ip, registrar, "INVITE", "112@"+registrar, 300, f.user)
		other, err := dialRaw("tcp4", ip, registrar, "dev-a1")
		if err != nil {
			t.Fatal(err)
		}
		for range 20 {
			other.send("INVITE", "112")
		}
		time.Sleep(time.Second)
		pctx := p.Context()
		if err := callsEmergency(pctx, t, newPhone(t, ip, registrar, "dev-a1", p.DevicePassword("a1"), phonefarm.TCP)).Hangup(pctx); err != nil {
			t.Fatal(err)
		}
		other.conn.Close()
		time.Sleep(seconds*time.Second - time.Since(begin))
		sent, answered := stop()
		if least, most := int64(f.rate*burst/2), int64(f.rate*(burst+int(time.Since(begin).Seconds())+2)); answered < least || answered > most || sent < 2*most {
			t.Errorf("%s: %d of %d answered, want %d to %d", f.what, answered, sent, least, most)
		}
	}
}

// TestOneBlockedAddressTakesNoRoomFromTheCountOfAnother: tens of thousands
// of names from one blocked address leave the limits of the next one as
// they are. It runs alone: the names have to come within the 15 seconds
// Asterisk keeps them.
func TestOneBlockedAddressTakesNoRoomFromTheCountOfAnother(t *testing.T) {
	p, ip, registrar := startBlockable(t, carriersim.Options{})
	sc := startScanner(t, p.Sandbox, registrar)
	setBlocked(t, p, append(emergencyNumbers(t, "DE"), "network = "+ip+"/32", "network = "+sc.IP+"/32")...)
	stop := sendTo(t, ip, registrar, "INVITE", "112@"+registrar, 9000, func(i int) string { return fmt.Sprintf("x%d", i) })
	time.Sleep(9 * time.Second)
	sent, _ := stop()
	if codes := sc.run("emergency", "dev-a1", "-", 13); !slices.Contains(codes, 0) {
		t.Errorf("after %d names from another address none of %v was left out, want 10 at once", sent, codes)
	}
}

// TestABlockHoldsWhileALongListIsReloaded: while Asterisk reads a list of
// 20000 networks again and again, a blocked address gets no other answer
// than before, and its emergency calls are not refused.
func TestABlockHoldsWhileALongListIsReloaded(t *testing.T) {
	t.Parallel()
	p, ip, registrar := startBlockable(t, carriersim.Options{})
	lines := append(emergencyNumbers(t, "DE"), "network = "+ip+"/32")
	for i := range 20000 {
		lines = append(lines, fmt.Sprintf("network = 198.%d.%d.%d/31", 18+i/16384, i/64%256, i%64*4))
	}
	setBlocked(t, p, lines...)
	ctx, done := p.Context(), make(chan error, 1)
	go func() {
		var err error
		for i := 0; i < 8 && err == nil; i++ {
			err = loadBlocked(ctx, p, append(slices.Clip(lines), fmt.Sprintf("network = 203.0.113.%d/32", i))...)
		}
		done <- err
	}()
	for i := 0; ; i++ {
		select {
		case err := <-done:
			if err != nil || i < 5 {
				t.Errorf("reload: %v after %d requests", err, i)
			}
			return
		default:
		}
		r := newRawPhone(t, ip, registrar, fmt.Sprintf("x%d", i))
		if got := r.status("REGISTER", ""); got != 403 {
			t.Fatalf("a registration during a reload: %d, want 403", got)
		}
		if got := r.status("INVITE", "112"); got != 401 {
			t.Fatalf("an emergency call during a reload: %d, want 401", got)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestTheModuleKeepsItsListWhenAsteriskCannotOpenTheFile: a file that is there
// but does not open is a failed reload and changes nothing, and it is read once
// it opens again, though nothing in it changed. At a start the module does not
// load with such a file. Without any file it loads and limits nothing, as ever.
func TestTheModuleKeepsItsListWhenAsteriskCannotOpenTheFile(t *testing.T) {
	t.Parallel()
	p, ip, registrar := startBlockable(t, carriersim.Options{})
	ctx := p.Context()
	setBlocked(t, p, append(emergencyNumbers(t, "DE"), "network = "+ip+"/32")...)
	r := newRawPhone(t, ip, registrar, "x1")
	answers := func(when string, register, emergency int) {
		t.Helper()
		if got := [2]int{r.status("REGISTER", ""), r.status("INVITE", "112")}; got != [2]int{register, emergency} {
			t.Errorf("%s: REGISTER %d, a call to 112 %d, want %d and %d", when, got[0], got[1], register, emergency)
		}
	}
	cli := func(command, want string) {
		t.Helper()
		out, err := p.Asterisk.CLI(ctx, command)
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("%s: %q %v, want %q", command, out, err, want)
		}
	}
	file := sandbox.ConfigDir + "/" + astconf.FileLimits
	run := func(cmd ...string) {
		t.Helper()
		if out, code, err := p.Asterisk.Exec(ctx, cmd...); err != nil || code != 0 {
			t.Fatalf("%v: %d %s %v", cmd, code, out, err)
		}
	}
	reload := "module reload " + astconf.ModuleLimits
	answers("blocked", 403, 401)

	// The next file lets the address through. It and its folder belong to
	// Asterisk's user, who can't open it without its mode all the same
	conf, err := p.Asterisk.ReadFile(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Asterisk.Put(ctx, sandbox.Upload{Dir: path.Dir(sandbox.ConfigDir), UID: sandbox.AsteriskUser, GID: sandbox.AsteriskUser,
		Files: map[string][]byte{path.Base(sandbox.ConfigDir) + "/" + astconf.FileLimits: []byte(conf + "except = " + ip + "/32\n")}}); err != nil {
		t.Fatal(err)
	}
	run("chmod", "0", file)
	cli(reload, "reload failure")
	answers("with a file that does not open", 403, 401)
	run("chmod", "644", file)
	cli(reload, "reloaded successfully")
	answers("once it opens", 401, 401)

	cli("module unload "+astconf.ModuleLimits, "Unloaded")
	run("chmod", "0", file)
	cli("module load "+astconf.ModuleLimits, "Unable to load")
	if out, _ := p.Asterisk.CLI(ctx, reload); strings.Contains(out, "reloaded successfully") {
		t.Errorf("a module that did not load answers %q", out)
	}
	run("rm", "-f", file)
	cli("module load "+astconf.ModuleLimits, "Loaded")
	cli(reload, "reloaded successfully")
	answers("without any file", 401, 401)
}

// The phone of a disabled account registers and rings, and its calls reach
// emergency numbers alone: from an address that is not blocked, and from a
// blocked one, where the emergency service also calls it back.
func TestADisabledAccountsPhoneCallsForHelpAloneAlsoFromABlockedAddress(t *testing.T) {
	t.Parallel()
	const did = 2
	var atBlocked atomic.Bool
	p := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1"}}},
		},
		Carrier:           &carriersim.Options{},
		EmergencyCallerID: carriersim.AddressDID(did),
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.AddressDID(did): "alice"})
		},
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.System.AMI = astconf.AMIServer{Port: 5038, Secret: amiSecret}
			cfg.RequestLimit = astconf.RequestLimit{AddressPerSecond: 100, PhonePerSecond: 30}
			return nil
		},
		Engine: func(_ *calls.PBX, cfg *engine.Config) {
			cfg.FromBlocked = func(_ engine.Device, source string) (string, bool) {
				host, _, _ := net.SplitHostPort(source)
				return host, atBlocked.Load()
			}
		},
	})
	ctx := p.Context()
	alice, err := p.Directory.Extension(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	alice.EmergencyOnly = true
	p.Directory.AddExtension(alice)

	// A colleague still reaches it
	in, err := p.Phone("b1").Dial(ctx, "201")
	if err != nil {
		t.Fatal(err)
	}
	ring, err := p.Phone("a1").WaitCall(ctx)
	if err != nil {
		t.Fatalf("the phone does not ring: %v", err)
	}
	if err := errors.Join(in.Hangup(ctx), ring.WaitEnded(ctx)); err != nil {
		t.Fatal(err)
	}

	if _, err := p.Phone("a1").Dial(ctx, "202"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the call to a colleague to be refused", 10*time.Second, func() bool {
		all := p.Journal.All()
		return len(all) > 1 && all[len(all)-1].Outcome == engine.OutcomeBarred
	})
	if err := callsEmergency(ctx, t, p.Phone("a1")).Hangup(ctx); err != nil {
		t.Fatal(err)
	}

	ip, _, err := net.SplitHostPort(p.Phone("a1").Addr())
	if err != nil {
		t.Fatal(err)
	}
	atBlocked.Store(true)
	setBlocked(t, p, append(emergencyNumbers(t, "DE"), "network = "+ip+"/32")...)
	ctx = p.Context()
	refused, err := p.Phone("a1").Dial(ctx, "202")
	if err != nil {
		t.Fatal(err)
	}
	if code, err := refused.WaitFailed(ctx); err != nil || code != 403 {
		t.Errorf("a colleague from the blocked address: %d %v, want 403", code, err)
	}
	if err := callsEmergency(ctx, t, p.Phone("a1")).Hangup(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Carrier.Call(ctx, carriersim.CallRequest{Trunk: carriersim.Address, To: carriersim.AddressDID(did), From: "+493023125999", Tone: carriersim.EmergencyTone}); err != nil {
		t.Fatal(err)
	}
	back, err := p.Phone("a1").WaitCall(ctx)
	if err != nil {
		t.Fatalf("the call back does not ring: %v", err)
	}
	if got := back.Header(engine.CallBackHeader); got != engine.CallBackStays {
		t.Errorf("the call back is marked %q", got)
	}
	if err := back.Answer(ctx); err != nil {
		t.Fatal(err)
	}
	if err := back.HearsOnly(ctx, carriersim.EmergencyTone); err != nil {
		t.Error(err)
	}
	if err := back.Hangup(ctx); err != nil {
		t.Fatal(err)
	}
	p.AssertIdle(p.Context())
}
