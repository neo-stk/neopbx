package failover

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
)

// one is a server of a pair, as an active one.
type one struct {
	*Active
	mu  sync.Mutex
	t   *testing.T
	s   *server
	now *time.Time
	dir string
	// lines and told are what it did, in order; again counts the sign-ins.
	lines, told []string
	again       int
	// engine is whether its Asterisk is there, hold keeps LinesOut waiting.
	engine bool
	hold   chan struct{}
}

func (o *one) id() string { return backup.ServerID(o.s.cfg.DataDir) }

// start is a start of the server.
func (o *one) start() {
	o.Active = NewActive(ActiveOptions{Config: o.s.cfg, Now: func() time.Time { return *o.now }, Twice: time.Millisecond,
		Targets: func(context.Context) ([]target.Settings, error) {
			return []target.Settings{{Kind: target.KindFolder, Path: o.dir}}, nil
		},
		HasLines: func() bool { return o.engine },
		LinesOut: func(_ context.Context, out bool) {
			if o.hold != nil {
				<-o.hold
			}
			o.mu.Lock()
			defer o.mu.Unlock()
			o.lines = append(o.lines, map[bool]string{true: "out", false: "in"}[out])
		},
		SignInAgain: func(context.Context) { o.again++ },
		Tell:        func(_ context.Context, state string) { o.told = append(o.told, state) },
	})
	o.Active.Start(o.t.Context())
}

func (o *one) other() string { state, _ := o.Other(); return state }

// two makes the old active server a and the one that takes over, b, which has
// a's secret then. A standby asks a for signs of life, so a knows its runs.
func two(t *testing.T) (a, b *one, pass func(d time.Duration, up ...*one)) {
	t.Helper()
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	a = &one{t: t, s: newServer(t, "a"), now: &now, dir: dir, engine: true}
	b = &one{t: t, s: newServer(t, "b"), now: &now, dir: dir, engine: true}
	secret, err := os.ReadFile(filepath.Join(a.s.cfg.DataDir, "secret"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.s.cfg.DataDir, "secret"), secret, 0o600); err != nil {
		t.Fatal(err)
	}
	put(t, a, note{Kind: noteStandby, From: b.id(), To: a.id(), Count: now.UnixMilli()})
	a.start()
	return a, b, func(d time.Duration, up ...*one) {
		for end := now.Add(d); now.Before(end); {
			now = now.Add(time.Minute)
			for _, o := range up {
				o.Round(t.Context())
			}
		}
	}
}

// put leaves a note on the target, signed with o's key.
func put(t *testing.T, o *one, n note) {
	t.Helper()
	tg, err := notes(t.Context(), target.Settings{Kind: target.KindFolder, Path: o.dir}, target.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer tg.Close()
	if err := leaveNote(t.Context(), tg, backup.StandbyKey(o.s.env()), n); err != nil {
		t.Fatal(err)
	}
}

func (o *one) is(what, other string, out bool, lines, told, again int) {
	o.t.Helper()
	// A server that had stepped back signs its lines out beside its start
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		o.mu.Lock()
		n := len(o.lines)
		o.mu.Unlock()
		if n >= lines {
			break
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.other() != other || o.LinesAreOut() != out || len(o.lines) != lines || len(o.told) != told || o.again != again {
		o.t.Errorf("%s: %q, out %v, lines %v, told %v, signed in again %d times; want %q, %v, %d, %d, %d",
			what, o.other(), o.LinesAreOut(), o.lines, o.told, o.again, other, out, lines, told, again)
	}
}

// The old active server comes back after a takeover: it signs its lines out
// before anything else, once, and the new one signs its lines in again, once.
func TestTheOldActiveServerStepsBack(t *testing.T) {
	a, b, pass := two(t)
	pass(30*time.Minute, a)
	// a dies, and b takes over
	pass(5 * time.Minute)
	b.start()
	b.TookOver(a.id())
	pass(time.Hour, b)
	b.is("the new one alone", "", false, 0, 0, 0)
	a.start()
	a.is("the old one right after its start", OtherSteppedBack, true, 1, 1, 0)
	pass(2*time.Hour, a, b)
	a.is("the old one later", OtherSteppedBack, true, 1, 1, 0)
	b.is("the new one", "", false, 0, 0, 1)
	// After their next starts too. The one that stepped back keeps its lines out
	a.start()
	b.start()
	pass(time.Hour, a, b)
	a.is("the old one after another start", OtherSteppedBack, true, 2, 1, 0)
	b.is("the new one after another start", "", false, 0, 0, 1)
	if state, since := OtherOf(a.s.cfg.DataDir); state != OtherSteppedBack || since.IsZero() {
		t.Errorf("from the data folder: %q %v", state, since)
	}

	// A person says that the old one goes on: the new one steps back although it
	// ran all the time, and there is no back and forth
	if err := a.GoOn(t.Context()); err != nil {
		t.Fatal(err)
	}
	pass(3*time.Hour, a, b)
	a.is("the one that goes on", "", false, 3, 1, 1)
	b.is("the one that has to go", OtherSteppedBack, true, 1, 1, 1)
	if err := a.GoOn(t.Context()); err != ErrNoOther {
		t.Errorf("without another one: %v", err)
	}
	if err := b.GoOn(t.Context()); err != nil {
		t.Fatal(err)
	}
	pass(time.Hour, a, b)
	a.is("after the other word", OtherSteppedBack, true, 4, 2, 1)
	b.is("after its own word", "", false, 2, 1, 2)
}

// A server that ran while another one took over does not lose its lines by
// itself: that may be a copy of the standby somebody started for a test. It
// says so, and a person decides.
func TestAServerThatRanMeanwhileKeepsItsLines(t *testing.T) {
	a, b, pass := two(t)
	pass(30*time.Minute, a)
	b.start()
	b.TookOver(a.id())
	pass(2*time.Hour, a, b)
	a.is("the one that ran", OtherBothActive, false, 0, 1, 0)
	// A restart later, as for an update, changes nothing about that
	pass(3*time.Minute, b)
	a.start()
	pass(time.Hour, a, b)
	a.is("after a restart", OtherBothActive, false, 0, 1, 0)
	if err := a.GoOn(t.Context()); err != nil {
		t.Fatal(err)
	}
	pass(time.Hour, a, b)
	b.is("the copy", OtherSteppedBack, true, 1, 1, 0)
}

// What is not for this server, not signed by its pair, older than its own
// takeover or gone at the second look switches no lines off.
func TestClaimsThatDoNotCount(t *testing.T) {
	stranger := strings.Repeat("c", 32)
	for what, claim := range map[string]func(a, b *one, at time.Time) (*one, note){
		"for another server of the pair": func(a, b *one, at time.Time) (*one, note) {
			return a, note{Kind: noteClaim, From: b.id(), To: stranger, Count: 9, At: at.UnixMilli()}
		},
		"of a server with another secret": func(a, _ *one, at time.Time) (*one, note) {
			other := &one{t: t, s: newServer(t, "other"), now: a.now, dir: a.dir}
			return other, note{Kind: noteClaim, From: other.id(), To: a.id(), Count: 9, At: at.UnixMilli()}
		},
		"from before its own takeover": func(a, b *one, at time.Time) (*one, note) {
			a.TookOver(b.id())
			a.change(func(st *activeState) { st.Own.Count, st.Numbered = 3, true })
			return a, note{Kind: noteClaim, From: b.id(), To: a.id(), Count: 2, At: at.UnixMilli()}
		},
	} {
		t.Run(what, func(t *testing.T) {
			a, b, pass := two(t)
			pass(30*time.Minute, a)
			at := *a.now
			pass(5 * time.Minute)
			by, n := claim(a, b, at.Add(2*time.Minute))
			put(t, by, n)
			a.start()
			pass(time.Hour, a)
			if a.other() != "" || len(a.lines) > 0 {
				t.Errorf("%q, lines %v", a.other(), a.lines)
			}
		})
	}
	t.Run("gone at the second look", func(t *testing.T) {
		a, b, pass := two(t)
		pass(30*time.Minute, a)
		pass(5 * time.Minute)
		put(t, a, note{Kind: noteClaim, From: b.id(), To: a.id(), Count: 1, At: a.now.Add(-time.Minute).UnixMilli()})
		file := filepath.Join(a.dir, notesDir, b.id()+"."+noteClaim)
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		a.Active = NewActive(ActiveOptions{Config: a.s.cfg, Now: func() time.Time { return *a.now }, Twice: 300 * time.Millisecond, Targets: a.o.Targets,
			LinesOut: a.o.LinesOut, Tell: a.o.Tell, SignInAgain: a.o.SignInAgain})
		time.AfterFunc(100*time.Millisecond, func() { _ = os.Remove(file) })
		a.Active.Start(t.Context())
		a.is("without it", "", false, 0, 0, 0)
		// A changed time breaks the signature
		var n note
		_ = json.Unmarshal(raw, &n)
		n.At++
		raw, _ = json.Marshal(n)
		if err := os.WriteFile(file, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		pass(10*time.Minute, a)
		a.is("with another time in it", "", false, 0, 0, 0)
	})
}

// The higher count wins, and with the same one the later takeover, whichever
// side looks.
func TestWhichClaimWins(t *testing.T) {
	at := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	in := []claim{{Count: 2, At: at.Add(-time.Hour), From: "a"}, {Count: 1, At: at.Add(time.Minute), From: "a"}, {Count: 1, At: at, From: "b"}, {Count: 1, At: at, From: "a"}}
	for i := range in {
		for j := range in {
			if got := in[i].beats(&in[j]); got != (i < j) {
				t.Errorf("%+v against %+v: %v", in[i], in[j], got)
			}
		}
	}
	if !in[3].beats(nil) {
		t.Error("a claim loses against none")
	}
}

// Both took over from each other, as after two takeovers without a way to the
// target: the later one stays.
func TestBothClaimWithTheSameCount(t *testing.T) {
	a, b, pass := two(t)
	pass(30*time.Minute, a)
	pass(5 * time.Minute)
	put(t, a, note{Kind: noteClaim, From: b.id(), To: a.id(), Count: 1, At: a.now.UnixMilli()})
	pass(5 * time.Minute)
	a.start()
	b.start()
	a.change(func(st *activeState) {
		*st = activeState{Own: &claim{Count: 1, At: a.now.Add(-time.Minute), From: a.id(), To: b.id(), Said: true}, Numbered: true}
	})
	b.change(func(st *activeState) {
		*st = activeState{Own: &claim{Count: 1, At: a.now.Add(-5 * time.Minute), From: b.id(), To: a.id(), Said: true}, Numbered: true}
	})
	pass(30*time.Minute, a, b)
	if a.other() != "" || b.other() != OtherSteppedBack {
		t.Errorf("the later one %q, the earlier one %q", a.other(), b.other())
	}
}

// Whether a server was away at a time, by its runs.
func TestWhetherAServerWasAway(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 12, 30, 9, m, 0, 0, time.UTC) }
	st := activeState{Runs: []run{{at(0), at(10)}, {at(20), at(30)}, {at(40), at(50)}}}
	// The last minute of a run counts as away, the one before does not
	edge := activeState{Runs: []run{{at(0), at(10)}, {at(20), at(30)}}}
	for before, want := range map[time.Duration]bool{61 * time.Second: false, 59 * time.Second: true} {
		if got := edge.wasAway(at(10).Add(-before), at(20)); got != want {
			t.Errorf("%s before the last word of a run: away %v", before, got)
		}
	}
	var away []int
	for m := -5; m < 60; m += 5 {
		if st.wasAway(at(m), at(40)) {
			away = append(away, m)
		}
	}
	if want := []int{10, 15, 30, 35}; !slices.Equal(away, want) {
		t.Errorf("away at %v, want %v", away, want)
	}
	if (activeState{Runs: st.Runs[2:]}).wasAway(at(35), at(40)) {
		t.Error("a server that does not know its runs counts as away")
	}
}
