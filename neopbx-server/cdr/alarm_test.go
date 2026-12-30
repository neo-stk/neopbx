package cdr

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
)

// dns is a name server that gives every name the address in at.
func dns(t *testing.T, at *atomic.Pointer[netip.Addr]) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		b := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			end := 12
			for end < n && b[end] != 0 {
				end += int(b[end]) + 1
			}
			end += 5
			q := slices.Clone(b[:end])
			binary.BigEndian.PutUint16(q[2:], 0x8180)
			copy(q[6:], []byte{0, 0, 0, 0, 0, 0})
			if q[end-3] == 1 { // an A record is asked for
				q[7] = 1
				a := at.Load().As4()
				q = append(q, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4, a[0], a[1], a[2], a[3])
			}
			_, _ = pc.WriteTo(q, from)
		}
	}()
	resolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", pc.LocalAddr().String())
	}}
	t.Cleanup(func() { resolver = nil })
}

// Records go to the office network and to this server, and never to a cloud's
// metadata service, a link-local or a multicast address: not by number, and not
// by a name, also when it leads there only later.
func TestWhereRecordsNeverGo(t *testing.T) {
	for host, ok := range map[string]bool{"169.254.169.254": false, "100.100.100.200": false, "fd00:ec2::254": false, "::ffff:169.254.169.254": false,
		"169.254.7.7": false, "fe80::1": false, "224.0.0.9": false, "ff02::1": false, "0.0.0.0": false, "255.255.255.255": false, "::": false,
		"64:ff9b::a9fe:a9fe": false, "64:ff9b:1::a9fe:101": false, "64:ff9b:1:a9fe:1:100::": false, "64:ff9b:1::e000:9": false, "64:ff9b:1::": false,
		"2002:a9fe:101::1": false, "64:ff9b:1::a01:203": true, "64:ff9b:1:a01:2:300::": true, "127.0.0.1": true, "::1": true, "10.1.2.3": true, "172.16.0.9": true, "192.168.7.7": true, "100.64.0.9": true,
		"fd12::9": true, "192.0.2.10": true, "2001:db8::9": true} {
		set := on(ModeSocket, FormatCSV)
		set.Host, set.Port = host, 5000
		if err := set.Check(); errors.Is(err, ErrAddress) == ok || ok && err != nil {
			t.Errorf("%s: %v", host, err)
		}
		// One that is saved already can be switched off
		if set.Enabled = false; set.Check() != nil {
			t.Errorf("%s cannot be switched off: %v", host, set.Check())
		}
		if !ok {
			if got := New(nil, t.TempDir()).Test(t.Context(), set); got != ErrRefused {
				t.Errorf("a connection to %s: %q", host, got)
			}
		}
	}
	l := listen(t, nil)
	here, metadata := netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("169.254.169.254")
	var at atomic.Pointer[netip.Addr]
	at.Store(&here)
	dns(t, &at)
	set := on(ModeSocket, FormatCSV)
	set.Host, set.Port, set.TLS, set.AllowPlain = "billing.example", l.port, false, true
	s := New(nil, t.TempDir())
	if got := s.Test(t.Context(), set); got != "" {
		t.Errorf("a name of this server: %q", got)
	}
	at.Store(&metadata)
	if got := s.Test(t.Context(), set); got != ErrRefused {
		t.Errorf("the same name later: %q", got)
	}
}

// outage is an output to a TCP address with nobody there.
type outage struct {
	*fixture
	now  time.Time
	addr string
	n    int
}

func newOutage(t *testing.T, db *store.DB) *outage {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	set := on(ModeSocket, FormatCSV, "id")
	set.Host, set.Port, set.TLS = "127.0.0.1", l.Addr().(*net.TCPAddr).Port, false
	o := &outage{fixture: newFixture(t, db, set), now: start.Add(time.Hour), addr: l.Addr().String()}
	o.s.now = func() time.Time { return o.now }
	return o
}

// pass lets time pass in steps of a minute, with a call in each.
func (o *outage) pass(d time.Duration) {
	o.t.Helper()
	for end := o.now.Add(d); o.now.Before(end); {
		o.now = o.now.Add(time.Minute)
		o.n++
		o.calls(outgoing(fmt.Sprintf("c%d", o.n), "+493023125123"))
		o.step()
		if err := o.s.alarm(o.t.Context()); err != nil {
			o.t.Fatal(err)
		}
	}
}

// up is the target while f runs.
func (o *outage) up(f func()) {
	o.t.Helper()
	l, err := net.Listen("tcp", o.addr)
	if err != nil {
		o.t.Fatal(err)
	}
	serve(o.t, l, nil)
	f()
	l.Close()
	o.s.closeSink() // the other side is gone
}

func (o *outage) told(what string, want ...string) {
	o.t.Helper()
	list, _, err := eventlog.List(o.t.Context(), o.db, eventlog.Filter{}, 100, 0)
	if err != nil {
		o.t.Fatal(err)
	}
	var got []string
	for _, e := range slices.Backward(list) {
		got = append(got, e.Code)
	}
	if !slices.Equal(got, want) {
		o.t.Errorf("%s: %v, want %v", what, got, want)
	}
}

const (
	failing = eventlog.CodeCallRecordsFailing
	dropped = eventlog.CodeCallRecordsDropped
	works   = eventlog.CodeCallRecordsOK
)

// The event log says once per outage that the target fails, not before five
// minutes, not again after a restart, and at most once an hour for a target that
// goes up and down.
func TestTheEventLogSaysOncePerOutage(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOutage(t, db)
		o.pass(4 * time.Minute)
		o.told("within five minutes")
		o.pass(3 * time.Minute)
		o.told("after them", failing)
		o.pass(3 * time.Hour)
		o.told("hours later", failing)
		again := New(db, o.s.dir)
		again.now = o.s.now
		o.s = again
		o.pass(20 * time.Minute)
		o.told("after a restart", failing)
		o.up(func() { o.pass(3 * time.Minute) })
		o.told("once it is back", failing, works)
		o.pass(10 * time.Minute)
		o.told("the next outage, hours after the first", failing, works, failing)
		for range 3 {
			o.up(func() { o.pass(2 * time.Minute) })
			o.pass(8 * time.Minute)
		}
		o.told("up and down within the hour", failing, works, failing, works)
		o.pass(time.Hour)
		o.told("and it stays down", failing, works, failing, works, failing)
	})
}

// When too many calls wait, the event log says once that the oldest are given up.
func TestTheEventLogSaysThatCallsAreGivenUp(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOutage(t, db)
		o.s.maxWaiting = 10
		o.pass(10 * time.Minute)
		o.told("while there is room", failing)
		o.pass(2 * time.Hour)
		o.told("when it is full", failing, dropped)
		list, _, err := eventlog.List(t.Context(), db, eventlog.Filter{}, 1, 0)
		if err != nil || len(list) != 1 || list[0].Details["waiting"] != "10" {
			t.Errorf("%+v, %v", list, err)
		}
		o.up(func() { o.pass(3 * time.Minute) })
		o.told("once it is back", failing, dropped, works)
	})
}

// slowSink takes every record, and does something meanwhile.
type slowSink func()

func (f slowSink) write(context.Context, calling.Call, []byte) error { f(); return nil }
func (slowSink) close()                                              {}

// A target that works and takes records more slowly than calls end fills the
// queue too. The queue keeps its limit, and the event log says so once.
func TestTheEventLogSaysThatASlowTargetLosesCalls(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOutage(t, db)
		o.s.maxWaiting = 300
		set, err := Load(t.Context(), db)
		if err != nil {
			t.Fatal(err)
		}
		end := func(n int) {
			for range n {
				o.n++
				o.calls(outgoing(fmt.Sprintf("c%d", o.n), "+493023125123"))
			}
		}
		end(250) // more than one batch
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		written := 0
		o.s.outFor = set
		o.s.out = slowSink(func() {
			o.now = o.now.Add(4 * time.Second)
			end(3)
			if written++; written == 60 {
				cancel()
			}
		})
		if err := o.s.step(ctx); err != nil && ctx.Err() == nil {
			t.Fatal(err)
		}
		st, err := o.s.Status(t.Context())
		if err != nil || st.LastError != "" || st.Dropped < 50 || st.Waiting > 320 {
			t.Errorf("after %d records: %+v, %v", written, st, err)
		}
		o.told("while it is too slow", dropped)
	})
}

// An address that is refused does not wait five minutes, and an output that is
// switched off ends the outage without a word.
func TestARefusedAddressIsToldAtOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOutage(t, db)
		set := on(ModeSocket, FormatCSV, "id")
		set.Host, set.Port, set.Enabled = "169.254.169.254", 80, false
		o.save(set)
		// As one saved before such an address was refused
		if err := db.SetConfig(t.Context(), calling.OutputKey, "1"); err != nil {
			t.Fatal(err)
		}
		o.pass(time.Minute)
		o.told("at once", failing)
		if st := o.fixture.step(); st.LastError != ErrRefused || !st.Failing(o.now) {
			t.Errorf("status: %+v", st)
		}
		o.save(set)
		o.pass(5 * time.Minute)
		o.told("switched off", failing)
	})
}

// A target that takes the connection and says nothing holds up no call: the
// journal writes on while the output waits for it.
func TestATargetThatHangsHoldsUpNoCall(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		taken := make(chan net.Conn, 1)
		go func() {
			if c, err := l.Accept(); err == nil {
				taken <- c
			}
		}()
		set := on(ModeSocket, FormatCSV, "id")
		set.Host, set.Port, set.TLS = "127.0.0.1", l.Addr().(*net.TCPAddr).Port, true
		f := newFixture(t, db, set)
		f.calls(outgoing("c0", "+493023125123"))
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); _ = f.s.step(ctx) }()
		c := <-taken // the output waits for the TLS handshake now
		defer c.Close()
		j, begun := calling.NewJournal(db), time.Now()
		for i := range 20 {
			_ = j.Save(t.Context(), outgoing(fmt.Sprintf("d%d", i), "+493023125123"))
		}
		if err := j.Flush(t.Context()); err != nil {
			t.Fatal(err)
		}
		took := time.Since(begun)
		select {
		case <-done:
			t.Error("the output did not wait, the test shows nothing")
		default:
		}
		if took > 2*time.Second {
			t.Errorf("20 ended calls took %s", took)
		}
		cancel()
		<-done
	})
}
