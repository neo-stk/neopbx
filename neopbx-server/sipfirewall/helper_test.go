package sipfirewall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// procNet writes socket tables in which uid 5060 has UDP bound on 5060
// (0x13C4) and TCP listening on 5061 (0x13C5), and another user TCP on
// 5060 and UDP on 53 (0x0035); uid 5060's TCP connection from 5062
// (0x13C6) listens on nothing.
func procNet(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	head := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	files := map[string]string{
		"udp": head +
			"   1: 00000000:13C4 00000000:0000 07 00000000:00000000 00:00000000 00000000  5060        0 1 2 0\n" +
			"   2: 00000000:0035 00000000:0000 07 00000000:00000000 00:00000000 00000000   101        0 1 2 0\n",
		"tcp": head +
			"   1: 00000000:13C5 00000000:0000 0A 00000000:00000000 00:00000000 00000000  5060        0 1 2 0\n" +
			"   2: 00000000:13C4 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 1 2 0\n" +
			"   3: 00000000:13C6 0100007F:9C40 01 00000000:00000000 00:00000000 00000000  5060        0 1 2 0\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func newHelper(t *testing.T) (*Helper, *[]string) {
	t.Helper()
	var scripts []string
	h := &Helper{Instance: "fernhill", PeerUID: os.Getuid(), AsteriskUID: 5060, ProcNet: procNet(t),
		LocalAddrs: func() ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("2001:db8::10")}, nil
		},
		Run: func(_ context.Context, s string) error { scripts = append(scripts, s); return nil },
		List: func(context.Context) ([]byte, error) {
			return []byte("table inet filter\ntable inet neopbx_sip_fernhill\n"), nil
		},
	}
	return h, &scripts
}

func TestTheHelperBuildsItsOwnTableFromTypedValues(t *testing.T) {
	h, scripts := newHelper(t)
	resp := h.Handle(t.Context(), Request{Op: OpApply, Instance: "fernhill",
		Networks: []string{"203.0.113.0/24", "198.51.100.7/32", "2001:db8:bad::/48"},
		Ports:    []Port{{"udp", 5060}, {"tcp", 5061}}})
	if !resp.OK {
		t.Fatalf("a valid request: %+v", resp)
	}
	s := (*scripts)[len(*scripts)-1]
	for _, want := range []string{"table inet neopbx_sip_fernhill {", "203.0.113.0/24", "198.51.100.7/32", "2001:db8:bad::/48",
		"udp dport { 5060 } drop", "tcp dport { 5061 } drop"} {
		if !strings.Contains(s, want) {
			t.Errorf("the script lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "tcp dport { 5060") || strings.Count(s, "table inet ") != 3 {
		t.Errorf("the script does more than its own table on each listener's protocol:\n%s", s)
	}
	if r := h.Handle(t.Context(), Request{Op: OpPresent, Instance: "fernhill"}); !r.OK || !r.Present {
		t.Errorf("present: %+v", r)
	}
	if r := h.Handle(t.Context(), Request{Op: OpRemove, Instance: "fernhill"}); !r.OK || strings.Contains((*scripts)[len(*scripts)-1], "chain") {
		t.Errorf("remove: %+v %q", r, (*scripts)[len(*scripts)-1])
	}
}

// The helper refuses what it does not do: another table, a port Asterisk
// does not listen on with that protocol, and anything it cannot read. It
// writes nothing for a refused request.
func TestTheHelperRefusesWhatItDoesNotDo(t *testing.T) {
	for name, req := range map[string]Request{
		"another table":          {Op: OpApply, Instance: "other", Networks: []string{"203.0.113.0/24"}, Ports: []Port{{"udp", 5060}}},
		"another table, removal": {Op: OpRemove, Instance: "fernhill2"},
		"a table name of words":  {Op: OpApply, Instance: "fernhill; flush ruleset", Networks: []string{"203.0.113.0/24"}, Ports: []Port{{"udp", 5060}}},
		"a port without Asterisk": {Op: OpApply, Instance: "fernhill", Networks: []string{"203.0.113.0/24"},
			Ports: []Port{{"udp", 5070}}},
		"the TCP port as UDP": {Op: OpApply, Instance: "fernhill", Networks: []string{"203.0.113.0/24"},
			Ports: []Port{{"udp", 5061}}},
		"a connection, not a listener": {Op: OpApply, Instance: "fernhill", Networks: []string{"203.0.113.0/24"},
			Ports: []Port{{"tcp", 5062}}},
		"another user's port": {Op: OpApply, Instance: "fernhill", Networks: []string{"203.0.113.0/24"},
			Ports: []Port{{"udp", 53}}},
		"a protocol nft knows otherwise": {Op: OpApply, Instance: "fernhill", Networks: []string{"203.0.113.0/24"},
			Ports: []Port{{"sctp", 5060}}},
		"nft text":           {Op: OpApply, Instance: "fernhill", Networks: []string{"203.0.113.0/24 } ; flush ruleset ; {"}, Ports: []Port{{"udp", 5060}}},
		"an address alone":   {Op: OpApply, Instance: "fernhill", Networks: []string{"203.0.113.7"}, Ports: []Port{{"udp", 5060}}},
		"a mapped network":   {Op: OpApply, Instance: "fernhill", Networks: []string{"::ffff:203.0.113.0/120"}, Ports: []Port{{"udp", 5060}}},
		"an unknown request": {Op: "flush", Instance: "fernhill"},
	} {
		h, scripts := newHelper(t)
		resp := h.Handle(t.Context(), req)
		if resp.OK || resp.Code != CodeRefused {
			t.Errorf("%s: %+v", name, resp)
		}
		if len(*scripts) != 0 {
			t.Errorf("%s: wrote %q", name, *scripts)
		}
	}
}

// Over the socket the helper answers the server's user alone (SO_PEERCRED),
// one typed request a connection, and refuses unknown fields.
func TestTheHelperAnswersOnlyTheServersUser(t *testing.T) {
	for _, own := range []bool{true, false} {
		h, scripts := newHelper(t)
		if !own {
			h.PeerUID = os.Getuid() + 1
		}
		sock := filepath.Join(t.TempDir(), "sock")
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- h.Serve(ctx, ln) }()
		c := Client{Socket: sock, Instance: "fernhill"}
		_, err = c.Apply(t.Context(), []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}, []Port{{"udp", 5060}})
		var refusal *Error
		if own && err != nil {
			t.Errorf("the server's user: %v", err)
		}
		if !own && (!errors.As(err, &refusal) || refusal.Code != CodeRefused) {
			t.Errorf("another user: %v", err)
		}
		applied := len(*scripts)
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		// The helper keeps its table when it stops (P154c)
		if len(*scripts) != applied {
			t.Errorf("the stop wrote %q", (*scripts)[applied:])
		}
		if own && applied != 1 || !own && applied != 0 {
			t.Errorf("own %v: %d tables written", own, applied)
		}
	}
	// A request with a field the helper does not know is refused
	h, scripts := newHelper(t)
	sock := filepath.Join(t.TempDir(), "sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go h.Serve(ctx, ln)
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.Write([]byte(`{"op":"apply","instance":"fernhill","script":"flush ruleset","networks":["203.0.113.0/24"],"ports":[{"proto":"udp","port":5060}]}` + "\n"))
	buf := make([]byte, 512)
	n, _ := conn.Read(buf)
	if !strings.Contains(string(buf[:n]), `"refused"`) || len(*scripts) != 0 {
		t.Errorf("a request with a script field: %s, %d scripts", buf[:n], len(*scripts))
	}
}

// A network that holds an address that is never blocked (loopback, the
// unspecified address, one of the host's own) is left out alone: the
// others of the request go in, and the answer names the one left out.
func TestTheHelperLeavesOutOnlyANetworkItMayNotBlock(t *testing.T) {
	for name, never := range map[string]string{
		"loopback": "127.0.0.0/8", "everything": "0.0.0.0/0", "the host's address": "192.0.2.0/24", "the host's IPv6": "2001:db8::/64",
	} {
		h, scripts := newHelper(t)
		resp := h.Handle(t.Context(), Request{Op: OpApply, Instance: "fernhill", Networks: []string{never, "203.0.113.0/24"},
			Ports: []Port{{"udp", 5060}}})
		if !resp.OK || len(resp.Left) != 1 || resp.Left[0] != never {
			t.Errorf("%s: %+v", name, resp)
			continue
		}
		s := (*scripts)[len(*scripts)-1]
		if !strings.Contains(s, "203.0.113.0/24") || strings.Contains(s, never) {
			t.Errorf("%s: the table is not the other network alone:\n%s", name, s)
		}
	}
}

// One request a line: a second one after it refuses the line.
func TestTheHelperRefusesASecondRequestOnTheLine(t *testing.T) {
	h, _ := newHelper(t)
	h.PeerUID = os.Getuid()
	sock := filepath.Join(t.TempDir(), "sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { _ = h.Serve(ctx, ln) }()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, `{"op":"present","instance":"fernhill"}{"op":"remove","instance":"fernhill"}`+"\n")
	var resp Response
	if err := json.NewDecoder(c).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.OK || resp.Code != CodeRefused {
		t.Errorf("two requests on one line: %+v", resp)
	}
}

// The client reads the helper's refusal even when the helper closed before
// it read the request: a request larger than the socket's buffer cannot
// be written then, and the answer is there all the same.
func TestTheClientReadsARefusalAfterItsWriteFailed(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		_ = json.NewEncoder(c).Encode(refused("only the server's user may use this socket"))
		c.Close()
	}()
	networks := make([]netip.Prefix, 0, 50000)
	for i := range 50000 {
		networks = append(networks, netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}), 32))
	}
	_, err = Client{Socket: sock, Instance: "fernhill"}.Apply(t.Context(), networks, []Port{{"udp", 5060}})
	var refusal *Error
	if !errors.As(err, &refusal) || refusal.Code != CodeRefused {
		t.Fatalf("the refusal was lost: %v", err)
	}
}

// A request with more networks than MaxNetworks is refused whole.
func TestTheHelperRefusesTooManyNetworks(t *testing.T) {
	h, scripts := newHelper(t)
	many := make([]string, MaxNetworks+1)
	for i := range many {
		many[i] = netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}), 32).String()
	}
	resp := h.Handle(t.Context(), Request{Op: OpApply, Instance: "fernhill", Networks: many, Ports: []Port{{"udp", 5060}}})
	if resp.OK || resp.Code != CodeRefused || len(*scripts) != 0 {
		t.Errorf("%d networks: %+v, wrote %d", len(many), resp, len(*scripts))
	}
	if resp := h.Handle(t.Context(), Request{Op: OpApply, Instance: "fernhill", Networks: many[:MaxNetworks], Ports: []Port{{"udp", 5060}}}); !resp.OK {
		t.Errorf("%d networks: %+v", MaxNetworks, resp)
	}
}

// The helper keeps its table when it stops and when it starts again, as
// at an update: its check at the start and at each hello adds nothing and
// removes nothing of a table that is there (decision P154c). Without a
// table the check leaves none behind.
func TestTheHelperKeepsItsTableWhenItStopsOrStartsAgain(t *testing.T) {
	for _, there := range []bool{true, false} {
		h, scripts := newHelper(t)
		if !there {
			h.List = func(context.Context) ([]byte, error) { return []byte("table inet filter\n"), nil }
		}
		if code, err := h.Check(t.Context()); err != nil {
			t.Fatalf("check: %s %v", code, err)
		}
		if r := h.Handle(t.Context(), Request{Op: OpHello, Instance: "fernhill"}); !r.OK {
			t.Fatalf("hello: %+v", r)
		}
		for _, s := range *scripts {
			deletes := strings.Contains(s, "delete table")
			if there && (deletes || s != "add table inet neopbx_sip_fernhill\n") {
				t.Errorf("a check with the table there wrote %q", s)
			}
			if !there && !deletes {
				t.Errorf("a check without a table left one: %q", s)
			}
		}
		sock := filepath.Join(t.TempDir(), "sock")
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- h.Serve(ctx, ln) }()
		before := len(*scripts)
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if len(*scripts) != before {
			t.Errorf("the stop wrote %q", (*scripts)[before:])
		}
	}
}

// A watch holds its connection while the helper runs: the server hears
// the moment the helper stops. Another user gets no watch.
func TestAWatchEndsTheMomentTheHelperStops(t *testing.T) {
	h, _ := newHelper(t)
	sock := filepath.Join(t.TempDir(), "sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.Serve(ctx, ln) }()
	c := Client{Socket: sock, Instance: "fernhill"}
	gone, err := c.Watch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-gone:
		t.Fatal("the watch ended while the helper runs")
	case <-time.After(300 * time.Millisecond):
	}
	// Other requests go on meanwhile
	if _, err := c.Present(t.Context()); err != nil {
		t.Fatalf("a request during the watch: %v", err)
	}
	cancel()
	select {
	case <-gone:
	case <-time.After(2 * time.Second):
		t.Fatal("the watch did not end when the helper stopped")
	}
	<-done
	if _, err := c.Watch(t.Context()); err == nil {
		t.Error("a watch without a helper")
	}

	other, _ := newHelper(t)
	other.PeerUID = os.Getuid() + 1
	sock = filepath.Join(t.TempDir(), "sock")
	ln, err = net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	octx, ocancel := context.WithCancel(t.Context())
	defer ocancel()
	go func() { _ = other.Serve(octx, ln) }()
	var refusal *Error
	if _, err := (Client{Socket: sock, Instance: "fernhill"}).Watch(t.Context()); !errors.As(err, &refusal) || refusal.Code != CodeRefused {
		t.Errorf("another user's watch: %v", err)
	}
}

// The client hands on the networks the helper says it left out, so the
// server does not count them as dropped.
func TestTheClientReadsTheNetworksTheHelperLeftOut(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var req Request
		if json.NewDecoder(c).Decode(&req) == nil {
			_ = json.NewEncoder(c).Encode(Response{OK: true, Left: []string{"10.0.0.0/8"}})
		}
	}()
	left, err := Client{Socket: sock, Instance: "fernhill"}.Apply(t.Context(),
		[]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.0.2.9/32")}, []Port{{"udp", 5060}})
	if err != nil || len(left) != 1 || left[0] != netip.MustParsePrefix("10.0.0.0/8") {
		t.Errorf("left %v, %v", left, err)
	}
}

// A check that cannot list the tables leaves them alone: it never removes a
// table it did not see (decision P154d).
func TestTheHelpersCheckRemovesNoTableItCouldNotList(t *testing.T) {
	h, scripts := newHelper(t)
	h.List = func(context.Context) ([]byte, error) { return nil, errors.New("nft: netlink: Error: busy") }
	if code, err := h.Check(t.Context()); err == nil || code != CodeFailed {
		t.Errorf("check: %s %v", code, err)
	}
	if r := h.Handle(t.Context(), Request{Op: OpHello, Instance: "fernhill"}); r.OK {
		t.Errorf("hello: %+v", r)
	}
	if len(*scripts) != 0 {
		t.Errorf("a check that could not list wrote %q", *scripts)
	}
}
