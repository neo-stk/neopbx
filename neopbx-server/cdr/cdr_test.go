package cdr

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/csv"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

var start = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

// fixture is a service over a store with two departments, at a time when
// every call of the test has ended.
type fixture struct {
	t  *testing.T
	db *store.DB
	s  *Service
}

func newFixture(t *testing.T, db *store.DB, set Settings) *fixture {
	t.Helper()
	f := &fixture{t, db, New(db, filepath.Join(t.TempDir(), "call-records"))}
	f.s.now = func() time.Time { return start.Add(time.Hour) }
	ts := store.TimeValue(start)
	for _, q := range []string{`INSERT INTO departments (id, name, created_at, updated_at) VALUES (2, 'Support', ?, ?), (3, 'Sales', ?, ?)`,
		`INSERT INTO extensions (id, number, department_id, name, created_at, updated_at) VALUES (1, '201', 2, 'Alice', ?, ?), (2, '202', 3, 'Bob', ?, ?)`} {
		if _, err := db.Exec(context.Background(), q, ts, ts, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	f.save(set)
	return f
}

// newFixtureAgain is a fixture without the departments, for a store that is
// used more than once.
func newFixtureAgain(t *testing.T, db *store.DB, set Settings) *fixture {
	t.Helper()
	f := &fixture{t, db, New(db, filepath.Join(t.TempDir(), "call-records"))}
	f.s.now = func() time.Time { return start.Add(time.Hour) }
	f.save(set)
	return f
}

// setJournal sets how many days the journal keeps a call.
func setJournal(t *testing.T, db *store.DB, days int) {
	t.Helper()
	if err := store.PutConfig(context.Background(), db, calling.KeyRetentionDays, fmt.Sprint(days), start); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) save(set Settings) {
	f.t.Helper()
	if err := set.Check(); err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.InTx(context.Background(), func(tx *store.Tx) error { return Save(context.Background(), tx, set, start) }); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) calls(recs ...engine.CallRecord) {
	f.t.Helper()
	if err := f.db.InTx(context.Background(), func(tx *store.Tx) error { return calling.WriteCalls(context.Background(), tx, recs) }); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) step() Status {
	f.t.Helper()
	if err := f.s.step(context.Background()); err != nil {
		f.t.Fatal(err)
	}
	st, err := f.s.Status(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return st
}

func (f *fixture) read(name string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.s.dir, name))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

func (f *fixture) files() []string {
	f.t.Helper()
	entries, err := os.ReadDir(f.s.dir)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// outgoing is an answered call of Alice in Support to an outside number.
func outgoing(id, number string) engine.CallRecord {
	return engine.CallRecord{ID: id, Direction: engine.DirectionOutbound, DepartmentID: "2",
		From: engine.Party{ExtensionID: "1", Number: "201", Name: "Alice"}, To: engine.Party{Number: number, Name: number}, OutsideNumber: number,
		StartedAt: start, AnsweredAt: start.Add(2 * time.Second), EndedAt: start.Add(12 * time.Second), Outcome: engine.OutcomeAnswered,
		Legs: []engine.LegRecord{{Role: engine.RoleCaller, ExtensionID: "1", Number: "201", StartedAt: start}, {Role: engine.RoleCallee, Number: number, StartedAt: start}}}
}

func on(mode, format string, fields ...string) Settings {
	s := Defaults()
	s.Enabled, s.Mode, s.Format = true, mode, format
	if len(fields) > 0 {
		s.Fields = fields
	}
	return s
}

// No output, in any mode and format and with every field, holds the number
// of a help line (P86); it reads "Help line". An emergency number and any
// other stay readable.
func TestARecordNeverHoldsTheNumberOfAHelpLine(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db, on(ModeFile, FormatCSV, FieldNames()...))
		n := 0
		for _, mode := range Modes {
			for _, format := range Formats {
				n++
				set := on(mode, format, FieldNames()...)
				var lines func() string
				if mode == ModeSocket {
					set.TLS = false
					l := listen(t, nil)
					set.Host, set.Port = "127.0.0.1", l.port
					lines = func() string { return strings.Join(l.take(t, 4), "\n") }
				} else {
					f.s.dir = filepath.Join(t.TempDir(), "records")
					lines = func() string {
						var b strings.Builder
						for _, name := range f.files() {
							b.WriteString(name + "\n" + f.read(name))
						}
						return b.String()
					}
				}
				f.save(set)
				id := func(s string) string { return fmt.Sprintf("%s%d", s, n) }
				sos := outgoing(id("sos"), "112")
				sos.Emergency, sos.Direction = true, engine.DirectionEmergency
				f.calls(outgoing(id("help"), "116123"), outgoing(id("free"), "+498001110111"), sos, outgoing(id("other"), "+493023125123"))
				if st := f.step(); st.Waiting != 0 || st.LastError != "" {
					t.Fatalf("%s %s: %+v", mode, format, st)
				}
				got := lines()
				for _, secret := range []string{"116123", "116 123", "8001110111"} {
					if strings.Contains(got, secret) {
						t.Errorf("%s %s names a help line: %s", mode, format, got)
					}
				}
				if strings.Count(got, HelpLine) != 2 || !strings.Contains(got, "112") || !strings.Contains(got, "+493023125123") {
					t.Errorf("%s %s: %s", mode, format, got)
				}
			}
		}
	})
}

func TestEachEndedCallGoesOutOnceInTheChosenFields(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		off := Defaults()
		f := newFixture(t, db, off)
		f.calls(outgoing("before", "+493023125123"))
		if st := f.step(); st.Waiting != 0 {
			t.Errorf("a call that ended while the output was off waits: %+v", st)
		}
		f.save(on(ModeFile, FormatCSV, "talk_ms", "id", "to_number", "department", "from_name"))
		up := outgoing("up", "+493023125123")
		up.EndedAt, up.Outcome = time.Time{}, ""
		dialCode := outgoing("code", "*80")
		dialCode.Outcome = engine.OutcomeFeature
		listening := outgoing("listen", "202")
		listening.Segments = []engine.Segment{{Kind: "listen", StartedAt: start, EndedAt: start}}
		formula := outgoing("a", "+493023125123")
		formula.From.Name = "=1\r\n+1"
		f.calls(formula, up, dialCode, listening)
		f.step()
		// The journal writes a call again after its end, such as for its quality
		f.calls(formula)
		up.EndedAt, up.Outcome = start.Add(time.Minute), engine.OutcomeAnswered
		f.calls(up)
		f.step()
		rows, err := csv.NewReader(strings.NewReader(f.read("calls.csv"))).ReadAll()
		want := [][]string{{"talk_ms", "id", "to_number", "department", "from_name"}, {"10000", "a", "+493023125123", "Support", "'=1 +1"},
			{"58000", "up", "+493023125123", "Support", "Alice"}}
		if err != nil || !slices.EqualFunc(rows, want, slices.Equal[[]string]) {
			t.Errorf("records %q, want %q (%v)", rows, want, err)
		}

		f.save(on(ModeFilePerCall, FormatJSON, "id", "talk_ms", "help_line", "answered_at"))
		f.calls(outgoing("b", "+493023125123"))
		f.step()
		var got map[string]any
		body := f.read("20261207-090000-b.jsonl")
		if err := json.Unmarshal([]byte(body), &got); err != nil || got["talk_ms"] != 10000.0 || got["help_line"] != false ||
			!strings.HasPrefix(body, `{"id":"b","talk_ms":`) {
			t.Errorf("the file of a call: %s (%v)", body, err)
		}
	})
}

// An output for one department holds no other's calls.
func TestAnOutputForADepartmentHoldsNoOthersCalls(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		set := on(ModeFile, FormatCSV)
		set.DepartmentID = "3"
		f := newFixture(t, db, set)
		sales := outgoing("sales", "+493023125123")
		sales.DepartmentID = "3"
		f.calls(outgoing("support", "+493023125124"), sales)
		if st := f.step(); st.Waiting != 0 {
			t.Errorf("status %+v", st)
		}
		if got := f.read("calls.csv"); !strings.Contains(got, "sales") || strings.Contains(got, "support") || strings.Contains(got, "125124") {
			t.Errorf("the file of Sales: %s", got)
		}
	})
}

// No name leaves the folder, and no link in it does either.
func TestFilesStayInTheirFolder(t *testing.T) {
	for _, name := range []string{"../calls", "/etc/calls", "a/b", "..", ".hidden", "", "a.b", strings.Repeat("a", 65), "a\x00b"} {
		s := Defaults()
		s.FileName = name
		var fe *FieldError
		if err := s.Check(); !errors.As(err, &fe) || fe.Field != "file_name" {
			t.Errorf("the file name %q: %v", name, err)
		}
	}
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.csv")
	if err := os.WriteFile(outside, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "calls.csv")); err != nil {
		t.Fatal(err)
	}
	out, err := openSink(context.Background(), dir, on(ModeFile, FormatCSV))
	if err != nil {
		t.Fatal(err)
	}
	defer out.close()
	var te *targetError
	if err := out.write(context.Background(), calling.Call{}, []byte("line\n")); !errors.As(err, &te) || te.code != ErrFolder {
		t.Errorf("writing through a link out of the folder: %v", err)
	}
	if b, _ := os.ReadFile(outside); string(b) != "mine" {
		t.Errorf("the file outside now holds %q", b)
	}
	if got := safeID("../../x"); strings.ContainsAny(got, "./") {
		t.Errorf("a call's id in a file name: %q", got)
	}
}

func TestFilesRotateAndTheFolderKeepsItsSize(t *testing.T) {
	for _, mode := range []string{ModeFile, ModeFilePerCall} {
		dir := t.TempDir()
		f, err := openFolder(dir, on(mode, FormatJSON))
		if err != nil {
			t.Fatal(err)
		}
		f.maxFile, f.maxTotal = 100, 450
		clock := start
		f.now = func() time.Time { clock = clock.Add(time.Second); return clock }
		for i := range 40 {
			line := fmt.Sprintf("%-39d\n", i)
			if err := f.write(context.Background(), calling.Call{ID: fmt.Sprintf("c%02d", i)}, []byte(line)); err != nil {
				t.Fatal(err)
			}
		}
		f.close()
		var total int64
		var all strings.Builder
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			info, _ := e.Info()
			total += info.Size()
			if info.Size() > 100 {
				t.Errorf("%s: %s holds %d bytes", mode, e.Name(), info.Size())
			}
			b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			all.Write(b)
		}
		if total > 450 || total < 300 {
			t.Errorf("%s: the folder holds %d bytes of at most 450", mode, total)
		}
		if !strings.Contains(all.String(), "39 ") || strings.Contains(all.String(), "\n0 ") {
			t.Errorf("%s: the newest records went instead of the oldest: %s", mode, all.String())
		}
	}
}

// listener is the other side of a socket output.
type listener struct {
	port  int
	lines chan string
	l     net.Listener
}

func listen(t *testing.T, cfg *tls.Config) *listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return serve(t, l, cfg)
}

func serve(t *testing.T, l net.Listener, cfg *tls.Config) *listener {
	x := &listener{port: l.Addr().(*net.TCPAddr).Port, lines: make(chan string, 1000), l: l}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			if cfg != nil {
				c = tls.Server(c, cfg)
			}
			go func() {
				defer c.Close()
				for sc := bufio.NewScanner(c); sc.Scan(); {
					x.lines <- sc.Text()
				}
			}()
		}
	}()
	return x
}

func (l *listener) take(t *testing.T, n int) []string {
	t.Helper()
	var out []string
	for range n {
		select {
		case s := <-l.lines:
			out = append(out, s)
		case <-time.After(10 * time.Second):
			t.Fatalf("%d of %d records came", len(out), n)
		}
	}
	return out
}

// A target nobody answers holds up neither the journal nor its calls: they
// wait, the oldest beyond the limit are dropped and counted, and once the
// target is back everything goes out, each call once.
func TestADeadTargetLosesNoCall(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		set := on(ModeSocket, FormatCSV, "id")
		set.Host, set.Port, set.TLS = "127.0.0.1", l.Addr().(*net.TCPAddr).Port, false
		l.Close()
		f := newFixture(t, db, set)
		f.s.maxWaiting = 3
		now := start.Add(time.Hour)
		f.s.now = func() time.Time { return now }

		j := calling.NewJournal(db)
		var want []string
		for i := range 5 {
			id := fmt.Sprintf("c%d", i)
			want = append(want, id)
			_ = j.Save(context.Background(), outgoing(id, "+493023125123"))
			f.step()
			if err := j.Flush(context.Background()); err != nil {
				t.Fatalf("the journal: %v", err)
			}
		}
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM calls`).Scan(&n); err != nil || n != 5 {
			t.Fatalf("the journal holds %d calls: %v", n, err)
		}
		now = now.Add(failingFor)
		st := f.step()
		if st.Waiting != 3 || st.Dropped != 2 || st.LastError != ErrConnect || !st.Failing(now) {
			t.Errorf("status with a dead target: %+v", st)
		}

		l, err = net.Listen("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		x := serve(t, l, nil)
		now = now.Add(maxWait)
		if st := f.step(); st.Waiting != 0 || st.LastError != "" {
			t.Errorf("status once the target is back: %+v", st)
		}
		if err := db.InTx(context.Background(), func(tx *store.Tx) error {
			n, err := Resend(context.Background(), tx)
			if n != 2 {
				t.Errorf("%d calls were put back, want 2", n)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if st := f.step(); st.Failing(now) {
			t.Errorf("status after sending again: %+v", st)
		}
		got := x.take(t, 5)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("records %v, want %v", got, want)
		}
		f.step()
		select {
		case s := <-x.lines:
			t.Errorf("a call went out twice: %s", s)
		case <-time.After(50 * time.Millisecond):
		}
	})
}

// The connection is encrypted and checked: a certificate nobody trusts is
// refused, one of the given authority is taken, and without TLS only the
// server's own host is reached unless that was allowed.
func TestASocketIsEncryptedAndCheckedByDefault(t *testing.T) {
	if !Defaults().TLS || Defaults().Enabled {
		t.Error("a new output is on, or without TLS")
	}
	cert, authority := certificate(t)
	l := listen(t, &tls.Config{Certificates: []tls.Certificate{cert}})
	s := New(nil, t.TempDir())
	set := on(ModeSocket, FormatCSV)
	set.Host, set.Port = "127.0.0.1", l.port
	if got := s.Test(context.Background(), set); got != ErrTLS {
		t.Errorf("a certificate nobody trusts: %q", got)
	}
	set.CACertificate = authority
	if err := set.Check(); err != nil {
		t.Fatal(err)
	}
	if got := s.Test(context.Background(), set); got != "" {
		t.Errorf("a certificate of the given authority: %q", got)
	}
	var fe *FieldError
	plain := on(ModeSocket, FormatCSV)
	plain.Host, plain.Port, plain.TLS = "192.0.2.10", 5000, false
	if err := plain.Check(); !errors.As(err, &fe) || fe.Field != "allow_plain" {
		t.Errorf("another machine without TLS: %v", err)
	}
	plain.AllowPlain = true
	if err := plain.Check(); err != nil {
		t.Errorf("another machine without TLS, allowed: %v", err)
	}
	for host, field := range map[string]string{"": "host", "a b": "host", "x/y": "host", "user@host": "host"} {
		bad := on(ModeSocket, FormatCSV)
		bad.Host, bad.Port = host, 5000
		if err := bad.Check(); !errors.As(err, &fe) || fe.Field != field {
			t.Errorf("host %q: %v", host, err)
		}
	}
}

// certificate makes a certificate for 127.0.0.1 that is its own authority.
func certificate(t *testing.T) (tls.Certificate, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "records"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// callAt is an answered call that started then.
func callAt(id string, at time.Time) engine.CallRecord {
	r := outgoing(id, "+493023125123")
	r.StartedAt, r.AnsweredAt, r.EndedAt = at, at.Add(2*time.Second), at.Add(12*time.Second)
	r.Legs = nil
	return r
}

// A record leaves the files with the journal's retention: a finished file
// goes once every call in it is due, never while one is not, and no file
// spans more than a day of calls, so none waits longer than that for its
// neighbours. The output being off, or a socket now, keeps nothing (#2756).
func TestARecordLeavesTheFilesWithTheJournal(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		for _, mode := range []string{ModeFile, ModeFilePerCall} {
			f := newFixtureAgain(t, db, on(mode, FormatCSV))
			setJournal(t, db, 30)
			now := start
			f.s.now = func() time.Time { return now }
			write := func(id string, at time.Time) {
				f.calls(callAt(mode+id, at))
				now = at.Add(time.Minute)
				f.step()
			}
			write("a", start)
			write("b", start.Add(10*time.Hour))
			write("c", start.Add(40*time.Hour))
			// An old call sent again does not stay as long as the new ones
			f.calls(callAt(mode+"old", start.Add(-20*24*time.Hour)))
			now = now.Add(time.Minute)
			f.step()
			holds := func(after time.Duration, want string) {
				t.Helper()
				now = start.Add(after)
				f.step()
				var got []string
				for _, id := range []string{"a", "b", "c", "old"} {
					for _, name := range f.files() {
						if strings.Contains(f.read(name), mode+id+",") {
							got = append(got, id)
						}
					}
				}
				if strings.Join(got, " ") != want {
					t.Errorf("%s, %s after the first call: the files hold %v, want %s", mode, after, got, want)
				}
			}
			const day = 24 * time.Hour
			holds(9*day, "a b c old")
			holds(10*day+2*time.Hour, "a b c")
			if mode == ModeFile {
				holds(30*day+5*time.Hour, "a b c") // b, in the file of a, is not due
			} else {
				holds(30*day+5*time.Hour, "b c")
			}
			holds(30*day+12*time.Hour, "c")
			off := on(ModeSocket, FormatCSV)
			off.Enabled = false
			f.save(off)
			holds(31*day, "c")
			holds(32*day, "")
		}
	})
}

// A server that needs the files longer says for how long, and a journal
// that keeps every call keeps its records too.
func TestFilesAreKeptLongerWhenTheServerSaysSo(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		set := on(ModeFile, FormatCSV)
		set.KeepDays = 90
		f := newFixtureAgain(t, db, set)
		setJournal(t, db, 30)
		now := start.Add(time.Minute)
		f.s.now = func() time.Time { return now }
		f.calls(callAt("a", start))
		f.step()
		kept := func(days int, want bool) {
			t.Helper()
			now = start.Add(time.Duration(days)*24*time.Hour + 2*time.Hour)
			f.step()
			if got := len(f.files()) == 1; got != want {
				t.Errorf("%d days, keep %d: %v", days, set.KeepDays, f.files())
			}
		}
		kept(89, true)
		set.KeepDays = 0
		setJournal(t, db, 0)
		f.save(set)
		kept(4000, true)
		// A new limit holds at once, not at the next hour
		set.KeepDays = 5
		f.save(set)
		kept(4000, false)
	})
	for _, days := range []int{-1, 36501} {
		s := Defaults()
		s.KeepDays = days
		var fe *FieldError
		if err := s.Check(); !errors.As(err, &fe) || fe.Field != "keep_days" {
			t.Errorf("%d days: %v", days, err)
		}
	}
}

// A file never goes on after a restart or with other fields: what it holds
// is not known any more, and its first line names other fields.
func TestAFileFromBeforeIsClosed(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixtureAgain(t, db, on(ModeFile, FormatCSV, "id"))
		f.calls(outgoing("a", "+493023125123"))
		f.step()
		f.save(on(ModeFile, FormatCSV, "talk_ms", "id"))
		f.calls(outgoing("b", "+493023125123"))
		f.step()
		if got := f.read("calls.csv"); got != "talk_ms,id\n10000,b\n" {
			t.Errorf("the file with the new fields: %q", got)
		}
		f.s.now = func() time.Time { return start.Add(3 * time.Hour) }
		f.step()
		if n := len(f.files()); n != 2 {
			t.Errorf("%d files two hours later, want the one from before too: %v", n, f.files())
		}
	})
}

// Nothing goes while the journal's retention cannot be read, and the file
// still written to never goes by a modification time somebody else set.
func TestFilesStayWhenItIsNotKnownThatTheyAreDue(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixtureAgain(t, db, on(ModeFile, FormatCSV))
		now := start.Add(time.Minute)
		f.s.now = func() time.Time { return now }
		f.calls(callAt("a", start))
		f.step()
		old := start.AddDate(-5, 0, 0)
		if err := os.Chtimes(filepath.Join(f.s.Dir(), "calls.csv"), old, old); err != nil {
			t.Fatal(err)
		}
		now = start.Add(2 * time.Hour)
		f.step()
		if n := len(f.files()); n != 1 {
			t.Errorf("the open file went by its modification time: %v", f.files())
		}
		if err := store.PutConfig(context.Background(), db, calling.KeyRetentionDays, "ten years", start); err != nil {
			t.Fatal(err)
		}
		now = start.AddDate(3, 0, 0)
		f.step()
		if n := len(f.files()); n != 1 {
			t.Errorf("the files went though the retention could not be read: %v", f.files())
		}
		setJournal(t, db, 365)
		now = now.Add(2 * time.Hour)
		f.step()
		if n := len(f.files()); n != 0 {
			t.Errorf("once it can be read: %v", f.files())
		}
	})
}

// New settings say nothing about a target that fails: it stays failing
// until it takes a record, or until nothing waits for it any more.
func TestNewSettingsDoNotMakeADeadTargetWork(t *testing.T) {
	db := storetest.Migrated(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	set := on(ModeSocket, FormatCSV, "id")
	set.Host, set.Port, set.TLS = "127.0.0.1", l.Addr().(*net.TCPAddr).Port, false
	l.Close()
	f := newFixture(t, db, set)
	now := start.Add(time.Hour)
	f.s.now = func() time.Time { return now }
	f.calls(outgoing("c1", "+493023125123"))
	f.step()

	var out strings.Builder
	prev := log.Writer()
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(prev) })
	now = now.Add(failingFor)
	set.Fields = []string{"id", "direction"}
	f.save(set)
	if st := f.step(); st.LastError != ErrConnect || !st.Failing(now) {
		t.Errorf("status after new settings: %+v", st)
	}
	if strings.Contains(out.String(), "takes records again") {
		t.Errorf("the log: %s", out.String())
	}
	set.DepartmentID = "3"
	f.save(set)
	if st := f.step(); st.Waiting != 0 || st.LastError != "" || st.FailingSince != nil {
		t.Errorf("status once no call is for the target: %+v", st)
	}
}
