package sites

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

// signIn registers a phone and returns the address Asterisk has it at.
func (st *stack) signIn(t *testing.T, p *phone) netip.AddrPort {
	t.Helper()
	p.send(p.register("reg-" + p.user + "-" + fmt.Sprint(time.Now().UnixNano())))
	req, at := st.asteriskRead(t)
	if req.Method != "REGISTER" || req.FromUser() != p.user {
		t.Fatalf("Asterisk got %s %s", req.Method, req.FromUser())
	}
	st.asterisk.WriteToUDPAddrPort([]byte(reply(req, 200, "Contact: <sip:"+p.user+"@127.0.0.1>;expires=300\r\n", "")), at)
	if m := p.read(); m.Status != 200 {
		t.Fatalf("the phone got %d", m.Status)
	}
	return at
}

// rings has Asterisk call the address it has a phone at.
func (st *stack) rings(t *testing.T, p *phone, at netip.AddrPort, callID string) {
	t.Helper()
	msg := invite(st.asterisk.LocalAddr().String(), "202", p.user, callID, 1, sdp("127.0.0.1", 40000))
	if _, err := st.asterisk.WriteToUDPAddrPort([]byte(msg), at); err != nil {
		t.Fatal(err)
	}
	if m := p.read(); m.Method != "INVITE" || m.CallID() != callID {
		t.Fatalf("the phone got %s %s", m.Method, m.CallID())
	}
}

func (st *stack) savedPorts(t *testing.T) string {
	t.Helper()
	row, _, err := st.db.GetConfig(st.ctx, KeyPorts)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

// Asterisk calls a phone where it registered from. After a restart of the
// server the phone is there again before it registers anew.
func TestAPhoneRingsRightAfterARestart(t *testing.T) {
	for _, how := range []string{"stopped", "killed"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			st, o, w := wired(t)
			asked := make(chan []string, 4)
			st.check = func(_ context.Context, users []string) { asked <- users }
			ph := newPhone(t, o, o.mine)
			at := st.signIn(t, ph)
			if how == "stopped" {
				st.svc.Stop()
			} else {
				waitFor(t, "the port is written", func() bool { return strings.Contains(st.savedPorts(t), ph.user) })
				w.set(func(w *wire) { w.cut = true })
				st.svc.Drop(o.site.ID)
			}
			st.down()
			st.https.CloseClientConnections()
			st.https.Close()
			w.set(func(w *wire) { w.cut = false })
			st.again(t, w)
			st.back(t, o, 15*time.Second)

			st.rings(t, ph, at, "after-"+how)
			if users := <-asked; !slices.Equal(users, []string{ph.user}) {
				t.Errorf("Asterisk is to ask %v whether they are there", users)
			}
			if again := st.signIn(t, ph); again != at {
				t.Errorf("the phone registered from %v, before from %v", again, at)
			}
		})
	}
}

// The same after a gateway was away for longer than the grace time.
func TestAPhoneRingsAfterALongBreakOfItsGateway(t *testing.T) {
	st, o, w := wired(t)
	ph := newPhone(t, o, o.mine)
	at := st.signIn(t, ph)
	st.svc.mu.Lock()
	st.svc.o.Grace = 50 * time.Millisecond
	sc := st.svc.live[o.site.ID]
	st.svc.mu.Unlock()
	st.noSockets.Store(true)
	w.set(func(w *wire) { w.cut = true })
	sc.current().Close("")
	select {
	case <-sc.ctx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the grace time does not end")
	}
	w.set(func(w *wire) { w.cut = false })
	st.back(t, o, 15*time.Second)
	st.rings(t, ph, at, "after-the-break")
}

// A port that another program took goes back to nobody: the phone gets a new
// one and registers from there.
func TestAPhoneWhosePortIsTakenGetsAnother(t *testing.T) {
	st, o, w := wired(t)
	ph := newPhone(t, o, o.mine)
	at := st.signIn(t, ph)
	st.svc.Stop()
	st.down()
	st.https.CloseClientConnections()
	st.https.Close()
	other, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(at))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	st.again(t, w)
	st.back(t, o, 15*time.Second)
	if now := st.signIn(t, ph); now == at {
		t.Fatalf("the phone is at %v, which another program has", now)
	} else {
		st.rings(t, ph, now, "new-port")
	}
}

type portsRow struct {
	text   string
	writes int
	err    error
}

func (r *portsRow) write(_ context.Context, text string) error {
	if r.err != nil {
		return r.err
	}
	r.text, r.writes = text, r.writes+1
	return nil
}

// While Asterisk may have a phone at a port, no other phone gets that port.
func TestAKeptPortGoesToNoOtherPhone(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	row := &portsRow{}
	p := newPorts("", row.write, func() time.Time { return now })
	p.registered(1, 40001, "192.168.1.20:5060", "dev-5", time.Hour)
	p.registered(1, 40002, "192.168.1.20:5060", "dev-5", 2*time.Hour)
	p.save(t.Context())
	p = newPorts(row.text, row.write, func() time.Time { return now })
	for _, port := range []uint16{40001, 40002} {
		if flow, user := p.holder(1, port); flow != "192.168.1.20:5060" || user != "dev-5" {
			t.Errorf("%d is kept for %q, %q", port, flow, user)
		}
	}
	if got := p.of(1); len(got) != 1 || got["192.168.1.20:5060"] != 40002 {
		t.Errorf("the phone gets %v, want the port it registered from last", got)
	}
	if flow, _ := p.holder(2, 40001); flow != "" {
		t.Error("a port is kept at another site too")
	}

	sc := &siteConn{s: &Service{ports: p}, id: 1, bind: netip.MustParseAddr("127.0.0.1")}
	conn, err := sc.listen("192.168.1.21:5060")
	if err != nil {
		t.Fatal(err)
	}
	port := portOf(conn)
	conn.Close()
	p.registered(1, port, "192.168.1.22:5060", "dev-6", time.Hour)
	if conn, err = sc.listen("192.168.1.22:5060"); err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if portOf(conn) != port {
		t.Errorf("a phone comes back at %d, it was at %d", portOf(conn), port)
	}
	if !p.held(1, port, "192.168.1.22:5060") || p.held(1, port, "192.168.1.21:5060") {
		t.Error("the port counts as another phone's")
	}

	// Every second port is kept for a phone, and the system picks at random
	for port := 1025; port < 65536; port += 2 {
		p.sites[1][uint16(port)] = keptPort{Flow: "192.168.1.20:5060", User: "dev-5", Until: now.Unix() + 60}
	}
	for i := range 24 {
		conn, err := sc.listen(fmt.Sprintf("192.168.1.%d:5060", 100+i))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if portOf(conn)%2 == 1 {
			t.Fatalf("a new phone got %d, which Asterisk has another phone at", portOf(conn))
		}
	}
}

// The row is written when a phone is new and then rarely, and forgets phones
// that are gone however often the server restarts.
func TestTheRowOfThePortsStaysSmallAndQuiet(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	row := &portsRow{}
	clock := func() time.Time { return now }
	p := newPorts("", row.write, clock)
	const hour = time.Hour
	for range 8 * 60 { // eight hours, a refresh every minute
		p.registered(1, 40001, "192.168.1.20:5060", "dev-5", hour)
		p.flush(t.Context())
		now = now.Add(time.Minute)
	}
	if row.writes < 2 || row.writes > 6 {
		t.Errorf("%d writes in eight hours", row.writes)
	}
	// It is gone now; the server restarts every half hour
	for range 8 {
		p = newPorts(row.text, row.write, clock)
		p.registered(1, 40002, "192.168.1.30:5060", "dev-6", hour)
		p.flush(t.Context())
		now = now.Add(hour / 2)
	}
	if strings.Contains(row.text, "dev-5") {
		t.Errorf("the row still has the phone that is gone: %s", row.text)
	}

	// A phone on TCP that connects again and again
	for i := range 500 {
		p.registered(1, uint16(30000+i), fmt.Sprintf("192.168.1.40:%d/tcp", 30000+i), "dev-7", hour+time.Duration(i)*time.Second)
	}
	p.save(t.Context())
	var saved map[int64]map[uint16]keptPort
	if err := json.Unmarshal([]byte(row.text), &saved); err != nil {
		t.Fatal(err)
	}
	if n := len(saved[1]); n > userFlows+1 {
		t.Errorf("%d ports kept for two phones", n)
	}
	if _, ok := saved[1][30499]; !ok {
		t.Error("the newest port is not among them")
	}

	// A write that fails is tried again
	p.registered(1, 40009, "192.168.1.50:5060", "dev-9", hour)
	row.err = errors.New("the database is away")
	p.flush(t.Context())
	row.err = nil
	p.flush(t.Context())
	if !strings.Contains(row.text, "dev-9") {
		t.Error("a port is lost after a write that failed")
	}
	if p = newPorts("{broken", row.write, clock); len(p.of(1)) != 0 {
		t.Error("ports out of a broken row")
	}
}
