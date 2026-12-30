package sites

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// free reports whether another program could have the UDP port.
func free(t *testing.T, port int) bool {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func keep(t *testing.T, f *fixture, port int) (*Service, context.CancelFunc) {
	t.Helper()
	cert, _, _ := testCert(t, "pbx.test", false, nil, nil)
	s := New(Options{DB: f.db})
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	s.KeepQUIC(ctx, fmt.Sprintf("127.0.0.1:%d", port), port, &tls.Config{Certificates: []tls.Certificate{cert}})
	return s, stop
}

// The tunnel's port is another program's to take until there is a site. It opens with
// the first one at once, is open again as soon as a server with sites starts, and closes
// after the last one is gone.
func TestTheTunnelsPortIsOpenWhileThereIsASite(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		port := freePort(t, "127.0.0.1")
		s, stop := keep(t, f, port)
		if !free(t, port) || s.PortProblem() != nil {
			t.Fatal("a server without a site has the port")
		}
		site, second := f.site("Hamburg office", nil), f.site("Munich branch", nil)
		if s.SiteMade(t.Context()); free(t, port) {
			t.Fatal("the port is not open with the first site")
		}
		// The next run of the server finds them
		stop()
		waitFor(t, "the port is free", func() bool { return free(t, port) })
		s, _ = keep(t, f, port)
		if free(t, port) {
			t.Fatal("a server with sites started without the port")
		}
		gone := func(id int64) {
			if err := f.tx(func(tx *store.Tx) error { return Delete(f.ctx, tx, id) }); err != nil {
				t.Fatal(err)
			}
		}
		gone(second.ID)
		s.port.look(t.Context(), true)
		if s.port.look(t.Context(), true); free(t, port) {
			t.Fatal("it closed although there is a site")
		}
		// The last gateway hears that its site is gone before the port closes
		gone(site.ID)
		if s.port.look(t.Context(), true); free(t, port) {
			t.Fatal("it closed at once")
		}
		if s.port.look(t.Context(), true); !free(t, port) {
			t.Fatal("it is open without a site")
		}
		f.site("Bremen office", nil)
		if s.SiteMade(t.Context()); free(t, port) {
			t.Fatal("it does not open again")
		}
	})
}

// A database that does not answer closes no tunnel, and does not keep a server that
// starts from opening one: emergency calls may come through it.
func TestADatabaseThatIsAwayClosesNoPort(t *testing.T) {
	var is bool
	var err error
	opened, closed := 0, 0
	newPort := func() *quicPort {
		opened, closed = 0, 0
		return &quicPort{addr: "x", port: 1, used: func() bool { return false }, any: func(context.Context) (bool, error) { return is, err },
			open: func() (net.Addr, func(), error) { opened++; return &net.UDPAddr{}, func() { closed++ }, nil }}
	}
	away := errors.New("the database is away")
	p := newPort()
	err = away
	if p.look(t.Context(), true); opened != 1 {
		t.Error("a server that cannot count its sites leaves the port closed")
	}
	is, err = true, nil
	p.look(t.Context(), true)
	err = away
	for range 3 {
		p.look(t.Context(), true)
	}
	if opened != 1 || closed != 0 {
		t.Errorf("opened %d times, closed %d", opened, closed)
	}
	// The look for a new site closes nothing, however often it finds none: another site
	// may just be going, whose gateway still has to hear it
	is, err = false, nil
	for range 3 {
		p.look(t.Context(), false)
	}
	if closed != 0 {
		t.Error("the look for a new site closed the port")
	}
	if p.look(t.Context(), true); closed != 1 {
		t.Error("the port stays open without a site")
	}
	// Without a site it opens none for that either
	p = newPort()
	is, err = false, nil
	p.look(t.Context(), true)
	err = away
	if p.look(t.Context(), true); opened != 0 {
		t.Error("it opened the port without a site")
	}
	// A look of a server that stops says nothing
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p = newPort()
	if p.look(ctx, true); opened != 0 || p.seen {
		t.Error("a server that stops opened the port")
	}
}

// The log says once that the sites could not be counted, and the programs of the machine
// are searched for the one that has the port only from time to time.
func TestAPortThatStaysTakenIsNoNoise(t *testing.T) {
	var text bytes.Buffer
	log.SetOutput(&text)
	defer log.SetOutput(os.Stderr)
	asked, who := 0, "caddy"
	p := &quicPort{addr: "x", port: 1, any: func(context.Context) (bool, error) { return false, errors.New("the database is away") },
		used: func() bool { return false }, by: func(int) string { asked++; return who },
		open: func() (net.Addr, func(), error) { return nil, nil, syscall.EADDRINUSE }}
	for range 20 {
		p.look(t.Context(), true)
	}
	if n := strings.Count(text.String(), "the database is away"); n != 1 || asked != 1 || strings.Count(text.String(), "\n") != 2 {
		t.Errorf("the database %d times, the holder %d times:\n%s", n, asked, text.String())
	}
	// Another program may have it by then
	who, p.heldAt = "nginx", time.Now().Add(-holderEvery)
	if p.look(t.Context(), true); asked != 2 || p.problem.Load().By != "nginx" {
		t.Errorf("asked %d times, %+v", asked, p.problem.Load())
	}
}

// A gateway that pairs learns the port also while another program has it, or it would never
// look for the tunnel there.
func TestAGatewayLearnsThePortWhileItIsTaken(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	other, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	port := other.LocalAddr().(*net.UDPAddr).Port
	site := f.site("Hamburg office", nil)
	s, _ := keep(t, f, port)
	if s.PortProblem() == nil {
		t.Fatal("the port is not taken")
	}
	var code string
	if err := f.tx(func(tx *store.Tx) (err error) { code, _, err = NewCode(f.ctx, tx, site.ID, time.Now()); return err }); err != nil {
		t.Fatal(err)
	}
	if a, _, err := s.Pair(f.ctx, sbc.PairRequest{Code: code, Host: "gw"}, "192.0.2.9:5000"); err != nil || a.TunnelPort != port {
		t.Errorf("the gateway learns the port %d, %v; want %d", a.TunnelPort, err, port)
	}
}

// While another program has the port the server names it and tries again. A gateway that
// pairs meanwhile comes over the WebSocket, and moves to the port by itself once the
// server has it.
func TestAGatewayMovesToThePortOnceItIsFree(t *testing.T) {
	st := newStack(t, false)
	port := st.svc.TunnelPort()
	other, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	st.svc.KeepQUIC(ctx, fmt.Sprintf("127.0.0.1:%d", port), port, &tls.Config{Certificates: []tls.Certificate{st.cert}})
	if p := st.svc.PortProblem(); p != nil {
		t.Fatalf("without a site: %+v", p)
	}
	o := st.office(t)
	st.svc.SiteMade(t.Context())
	me, _ := os.ReadFile("/proc/self/comm")
	if p := st.svc.PortProblem(); p == nil || *p != (PortProblem{Port: port, Code: PortTaken, By: strings.TrimSpace(string(me))}) {
		t.Fatalf("the problem: %+v, want it taken by %s", p, me)
	}
	if l := st.svc.State(o.site.ID); l.Transport != "websocket" {
		t.Fatalf("the tunnel took %q", l.Transport)
	}
	other.Close()
	if st.svc.port.look(t.Context(), true); st.svc.PortProblem() != nil {
		t.Fatalf("the port is free: %+v", st.svc.PortProblem())
	}
	for end := time.Now().Add(40 * time.Second); st.svc.State(o.site.ID).Transport != "quic"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the gateway stays on the WebSocket")
		}
	}
	// It never closes under a gateway, whatever the database says
	p := st.svc.port
	p.mu.Lock()
	p.any = func(context.Context) (bool, error) { return false, nil }
	p.mu.Unlock()
	for range 3 {
		p.look(t.Context(), true)
	}
	if free(t, port) || !st.svc.State(o.site.ID).Connected {
		t.Fatal("the port closed under a connected gateway")
	}
}

// The user a program runs as stands in for its name, but not root, who runs everything,
// and not in a container, which knows other users.
func TestWhoHasThePort(t *testing.T) {
	const head = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops\n"
	for uid, want := range map[string]string{"0": "", "1": "daemon", "4294967294": ""} {
		proc := t.TempDir()
		if err := os.MkdirAll(filepath.Join(proc, "net"), 0o755); err != nil {
			t.Fatal(err)
		}
		row := head + "  1: 00000000:0035 00000000:0000 07 00000000:00000000 00:00000000 00000000   2        0 11 2 0 0\n" +
			"  2: 00000000000000000000000000000000:01BB 00000000000000000000000000000000:0000 07 00000000:00000000 00:00000000 00000000 " + uid + " 0 12 2 0 0\n"
		if err := os.WriteFile(filepath.Join(proc, "net", "udp6"), []byte(row), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := portHolderIn(proc, 443, true); got != want {
			t.Errorf("user %s: %q, want %q", uid, got, want)
		}
		if got := portHolderIn(proc, 443, false); got != "" {
			t.Errorf("user %s in a container: %q", uid, got)
		}
		if got := portHolderIn(proc, 444, true); got != "" {
			t.Errorf("a port nobody has: %q", got)
		}
	}
}
