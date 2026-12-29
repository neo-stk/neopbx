package failover

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target/targettest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// pair is an active server and its standby with one target and one clock.
type pair struct {
	t        *testing.T
	a, b     *server
	active   *Active
	standby  *Service
	shared   string
	now      time.Time
	answers  atomic.Bool
	restarts atomic.Int32
}

func plainSeal(s string) (string, error) { return "sealed " + s, nil }

func plainOpen(s string) (string, error) {
	if v, ok := strings.CutPrefix(s, "sealed "); ok {
		return v, nil
	}
	return "", errors.New("not sealed")
}

func newPair(t *testing.T, set func(*Settings)) *pair {
	t.Helper()
	p := &pair{t: t, a: newServer(t, "active"), b: newServer(t, "standby"), shared: t.TempDir(), now: time.Now().Truncate(time.Second)}
	p.answers.Store(true)
	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !p.answers.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(health.Close)
	pass := passphrase
	clock := func() time.Time { return p.now }
	on := true
	p.standby = standby(t, p.b, health.URL, p.shared, &pass, &p.restarts, func(s *Settings) {
		s.Witness = &on
		if set != nil {
			set(s)
		}
	})
	p.standby.o.Now, p.standby.o.Seal, p.standby.o.Open = clock, plainSeal, plainOpen
	p.active = NewActive(ActiveOptions{Config: p.a.cfg, Now: clock,
		Targets: func(context.Context) ([]target.Settings, error) {
			return []target.Settings{{Kind: target.KindFolder, Path: p.shared}}, nil
		}})
	p.a.at(p.now.Add(-time.Minute), p.shared, passphrase)
	if err := p.standby.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	return p
}

// run lets time pass in steps of 30 seconds, until the standby took over. The
// active server leaves signs of life while alive.
func (p *pair) run(d time.Duration, alive bool) {
	for end := p.now.Add(d); p.now.Before(end) && p.restarts.Load() == 0; p.now = p.now.Add(30 * time.Second) {
		p.standby.Probe(p.t.Context())
		if alive && p.now.Sub(end)%time.Minute == 0 {
			p.active.Round(p.t.Context())
		}
	}
}

func (p *pair) says() string {
	return p.standby.State().Witness.Now(Settings{AutoTakeOver: true, Witness: &[]bool{true}[0], ProbeSeconds: 30, FailuresToTakeOver: 3}, p.now)
}

// While only the way between the two servers is broken, the standby stays one
// and says why, however long that takes. It takes over once the signs of life
// stop too.
func TestAStandbyAsksTheWitnessBeforeItTakesOver(t *testing.T) {
	p := newPair(t, nil)
	p.run(10*time.Minute, true)
	if got := p.says(); got != WitnessAlive {
		t.Fatalf("with both up: %s, %+v", got, p.standby.State().Witness)
	}
	p.answers.Store(false)
	p.run(2*time.Hour, true)
	if st := p.standby.State(); p.restarts.Load() != 0 || st.Active != ActiveDown || st.Witness.Waits != WitnessAlive {
		t.Fatalf("with signs of life: %d takeovers, %+v", p.restarts.Load(), st)
	}
	if reason, _, err := WitnessHint(t.Context(), p.b.db, p.now); reason != HintAlive || err != nil {
		t.Errorf("Admin home: %q, %v", reason, err)
	}
	if got := strings.Join(codes(t, p.b.db), ","); got != "failover.active_down,failover.takeover_failed" {
		t.Errorf("events %s", got)
	}
	p.run(2*time.Minute, false)
	if p.restarts.Load() != 0 {
		t.Fatal("it took over two minutes after the last sign")
	}
	p.run(3*time.Minute, false)
	if p.restarts.Load() == 0 {
		t.Fatalf("it did not take over without signs: %+v", p.standby.State())
	}
}

// A server that dies has left a sign a moment before. The standby waits for the
// next one without a word, and takes over when none comes.
func TestAStandbyDoesNotCallADeadServerAlive(t *testing.T) {
	p := newPair(t, nil)
	p.run(10*time.Minute, true)
	p.active.Round(t.Context())
	p.answers.Store(false)
	p.run(5*time.Minute, false)
	if got := strings.Join(codes(t, p.b.db), ","); p.restarts.Load() == 0 || got != "failover.active_down,failover.took_over" {
		t.Errorf("%d takeovers, events %s", p.restarts.Load(), got)
	}
}

// The wait for the next sign begins anew when the standby starts: it saw
// nothing while it was off.
func TestAStandbyThatWasOffWaitsAnew(t *testing.T) {
	p := newPair(t, nil)
	p.run(10*time.Minute, true)
	p.standby.keep(t.Context())
	p.now = p.now.Add(6 * time.Hour)
	p.answers.Store(false)
	p.standby = New(t.Context(), p.standby.o)
	p.run(silentFor-time.Minute, false)
	if p.restarts.Load() != 0 {
		t.Fatal("it took over right after its start")
	}
	p.run(2*time.Minute, false)
	if p.restarts.Load() == 0 {
		t.Errorf("it did not take over: %+v", p.standby.State())
	}
}

// The count goes up also when the active server's clock was set back.
func TestSignsAfterAClockThatWasSetBack(t *testing.T) {
	p := newPair(t, nil)
	p.run(10*time.Minute, true)
	o := p.active.o
	o.Now = func() time.Time { return p.now.Add(-24 * time.Hour) }
	p.active = NewActive(o)
	p.answers.Store(false)
	p.run(30*time.Minute, true)
	if got := p.says(); got != WitnessAlive || p.restarts.Load() != 0 {
		t.Errorf("%s, %d takeovers, %+v", got, p.restarts.Load(), p.standby.State().Witness)
	}
}

// After a restore of another backup on the active server its signs have another
// key. Admin home says at once what brings it, and the next backup does.
func TestSignsWithTheKeyOfAnotherBackup(t *testing.T) {
	p := newPair(t, nil)
	p.run(10*time.Minute, true)
	if err := os.WriteFile(filepath.Join(p.a.cfg.DataDir, "secret"), []byte("a secret of another server, long enough\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The standby's note has the old key too, so nobody asks: the last sign goes on
	key := backup.StandbyKey(p.a.env())
	tg, err := notes(t.Context(), target.Settings{Kind: target.KindFolder, Path: p.shared}, target.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer tg.Close()
	me := backup.ServerID(p.a.cfg.DataDir)
	if err := leaveNote(t.Context(), tg, key, note{Kind: noteAlive, From: me, Count: p.now.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	p.run(time.Minute, false)
	if reason, why, _ := WitnessHint(t.Context(), p.b.db, p.now); reason != HintNotWorking || !strings.Contains(why, "Make a backup there") {
		t.Errorf("Admin home says %q %q", reason, why)
	}
	p.a.at(p.now, p.shared, passphrase)
	if err := p.standby.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := leaveNote(t.Context(), tg, key, note{Kind: noteAlive, From: me, Count: p.now.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	p.run(time.Minute, false)
	if got := p.says(); got != WitnessAlive {
		t.Errorf("with the next backup: %s, %+v", got, p.standby.State().Witness)
	}
}

// A standby that is cut off from the target as well cannot tell, and stays one.
func TestAStandbyThatIsCutOffStaysOne(t *testing.T) {
	p := newPair(t, nil)
	p.run(10*time.Minute, true)
	p.answers.Store(false)
	// A file where the folder of the notes was: it does not read
	dir := filepath.Join(p.shared, notesDir)
	if err := errors.Join(os.Rename(dir, dir+".away"), os.WriteFile(dir, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	p.run(time.Hour, false)
	st := p.standby.State()
	if reason, why, err := WitnessHint(t.Context(), p.b.db, p.now); p.restarts.Load() != 0 || st.Witness.Waits != WitnessAway || reason != HintAway || why == "" || err != nil {
		t.Fatalf("%d takeovers, %+v, %q %q %v", p.restarts.Load(), st, reason, why, err)
	}
	// By hand it goes
	if err := p.standby.TakeOver(t.Context(), "manual", auditlog.Actor{Via: auditlog.ViaSystem}); err != nil || p.restarts.Load() != 1 {
		t.Errorf("by hand: %v", err)
	}
}

// Without a sign of life ever, as from an older active server, the standby
// decides as before, and Admin home says that the witness does not work.
func TestAStandbyOfAnOlderServerTakesOverAsBefore(t *testing.T) {
	p := newPair(t, nil)
	p.run(settleIn+time.Minute, false)
	if reason, _, _ := WitnessHint(t.Context(), p.b.db, p.now); reason != HintNotWorking {
		t.Errorf("Admin home says %q", reason)
	}
	p.answers.Store(false)
	p.run(3*time.Minute, false)
	if p.restarts.Load() == 0 {
		t.Errorf("it did not take over: %+v", p.standby.State())
	}
}

// What is on the target counts only when the active server wrote it for this
// standby and newer than all before.
func TestNotesThatDoNotCount(t *testing.T) {
	for _, c := range []struct {
		what  string
		write func(p *pair, file string, last []byte)
	}{
		{"an old sign put back again and again", func(_ *pair, file string, last []byte) { _ = os.WriteFile(file, last, 0o600) }},
		{"a sign with a higher count and the old signature", func(p *pair, file string, last []byte) {
			var n note
			_ = json.Unmarshal(last, &n)
			n.Count = p.now.UnixMilli()
			raw, _ := json.Marshal(n)
			_ = os.WriteFile(file, raw, 0o600)
		}},
		{"a good sign of another server put under this name", func(p *pair, file string, _ []byte) {
			n := note{Version: noteVersion, Kind: noteAlive, From: strings.Repeat("c", 32), Count: p.now.UnixMilli()}
			n.Signature = n.sign(backup.StandbyKey(p.a.env()))
			raw, _ := json.Marshal(n)
			_ = os.WriteFile(file, raw, 0o600)
		}},
		{"a sign of another server under this name", func(p *pair, file string, _ []byte) {
			n := note{Version: noteVersion, Kind: noteAlive, From: backup.ServerID(p.a.cfg.DataDir), Count: p.now.UnixMilli()}
			n.Signature = n.sign([]byte("the key of another pair"))
			raw, _ := json.Marshal(n)
			_ = os.WriteFile(file, raw, 0o600)
		}},
	} {
		t.Run(c.what, func(t *testing.T) {
			p := newPair(t, nil)
			p.run(10*time.Minute, true)
			file := filepath.Join(p.shared, notesDir, backup.ServerID(p.a.cfg.DataDir)+".alive")
			last, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(last), passphrase) || len(last) > 400 {
				t.Errorf("the note says more than it should: %s", last)
			}
			p.answers.Store(false)
			for range 20 {
				c.write(p, file, last)
				p.run(30*time.Second, false)
			}
			if got := p.says(); got == WitnessAlive {
				t.Errorf("it counts as alive: %+v", p.standby.State().Witness)
			}
		})
	}
}

// An active server leaves signs only where a standby of its own asked for them
// within the last days.
func TestAnActiveServerLeavesSignsOnlyForItsStandby(t *testing.T) {
	p := newPair(t, nil)
	alive := filepath.Join(p.shared, notesDir, backup.ServerID(p.a.cfg.DataDir)+".alive")
	p.active.Round(t.Context())
	if _, err := os.Stat(alive); !os.IsNotExist(err) {
		t.Fatalf("a sign without a standby: %v", err)
	}
	p.standby.Probe(t.Context())
	ask := filepath.Join(p.shared, notesDir, backup.ServerID(p.b.cfg.DataDir)+".standby")
	raw, err := os.ReadFile(ask)
	if err != nil {
		t.Fatal(err)
	}
	// Nobody asked yet, so the next look is an hour after the first
	p.now = p.now.Add(lookForFirst - time.Second)
	p.active.Round(t.Context())
	if _, err := os.Stat(alive); !os.IsNotExist(err) {
		t.Errorf("it looked again within the hour: %v", err)
	}
	// Somebody else's words under the standby's name
	if err := os.WriteFile(ask, []byte(strings.Replace(string(raw), `"count":`, `"count":1`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	p.now = p.now.Add(lookForFirst)
	p.active.Round(t.Context())
	if _, err := os.Stat(alive); !os.IsNotExist(err) {
		t.Errorf("a sign for a note with a wrong signature: %v", err)
	}
	if err := os.WriteFile(ask, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	p.now = p.now.Add(lookForFirst)
	p.active.Round(t.Context())
	if _, err := os.Stat(alive); err != nil {
		t.Errorf("no sign for the standby: %v", err)
	}
	// The standby is gone for days
	p.now = p.now.Add(asksFor)
	p.active.Round(t.Context())
	before, _ := os.ReadFile(alive)
	p.now = p.now.Add(time.Minute)
	p.active.Round(t.Context())
	if after, _ := os.ReadFile(alive); string(after) != string(before) {
		t.Error("it goes on for a standby that is gone")
	}
}

// The witness is on for a new automatic takeover. One from before there was a
// witness stays as it was, until somebody decides.
func TestTheWitnessIsOnForNewTakeoversOnly(t *testing.T) {
	ctx := t.Context()
	b := newServer(t, "standby")
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, "http://127.0.0.1:9", t.TempDir(), &pass, &restarts, nil)
	none := func(*store.Tx) error { return nil }
	set, err := Read(ctx, b.db)
	if err != nil || set.UsesWitness() {
		t.Fatalf("after the update: %v, %v", set.UsesWitness(), err)
	}
	if reason, _, _ := WitnessHint(ctx, b.db, time.Now()); reason != HintSuggest {
		t.Errorf("Admin home says %q", reason)
	}
	// Another setting decides nothing about it
	set.SyncMinutes = 20
	if err := svc.Change(ctx, set, none); err != nil {
		t.Fatal(err)
	}
	if set, _ = Read(ctx, b.db); set.Witness != nil {
		t.Errorf("another setting decided about the witness")
	}
	set.AutoTakeOver = false
	if err := svc.Change(ctx, set, none); err != nil {
		t.Fatal(err)
	}
	set.AutoTakeOver = true
	if err := svc.Change(ctx, set, none); err != nil {
		t.Fatal(err)
	}
	if set, _ = Read(ctx, b.db); set.Witness == nil || !*set.Witness {
		t.Error("the witness is off for a takeover that was turned on now")
	}
	off := false
	set.Witness = &off
	if err := svc.Change(ctx, set, none); err != nil {
		t.Fatal(err)
	}
	if reason, _, _ := WitnessHint(ctx, b.db, time.Now()); reason != "" {
		t.Errorf("Admin home says %q to somebody who turned it off", reason)
	}
}

// A key that may only read leaves the standby without a witness, and it says
// so.
func TestATargetTheStandbyMayNotWriteTo(t *testing.T) {
	p := newPair(t, nil)
	if err := os.WriteFile(filepath.Join(p.shared, notesDir), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p.run(settleIn+time.Minute, true)
	if reason, why, _ := WitnessHint(t.Context(), p.b.db, p.now); reason != HintNotWorking || why == "" {
		t.Errorf("Admin home says %q %q", reason, why)
	}
}

// The notes go over every kind of target: nothing there yet, one left, read
// back, and replaced.
func TestNotesOverEachKindOfTarget(t *testing.T) {
	for kind, settings := range map[string]target.Settings{
		"folder": {Kind: target.KindFolder, Path: t.TempDir()},
		"sftp":   targettest.SFTP(t, t.TempDir()),
		"s3":     targettest.NewS3(t, "backups").Settings,
	} {
		t.Run(kind, func(t *testing.T) {
			ctx, key := t.Context(), []byte("a key")
			active, waiting := strings.Repeat("a", 32), strings.Repeat("b", 32)
			tg, err := notes(ctx, settings, target.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer tg.Close()
			if _, err := readNote(ctx, tg, key, noteAlive, active); !errors.Is(err, errNoNote) {
				t.Errorf("before the first: %v", err)
			}
			for count := range int64(3) {
				if err := errors.Join(leaveNote(ctx, tg, key, note{Kind: noteAlive, From: active, Count: count}),
					leaveNote(ctx, tg, key, note{Kind: noteStandby, From: waiting, To: active, Count: count})); err != nil {
					t.Fatal(err)
				}
				if n, err := readNote(ctx, tg, key, noteAlive, active); err != nil || n.Count != count {
					t.Errorf("read back: %+v, %v", n, err)
				}
				if n, err := readNote(ctx, tg, key, noteStandby, waiting); err != nil || n.To != active || n.Count != count {
					t.Errorf("asked: %+v, %v", n, err)
				}
				if list, err := tg.List(ctx); err != nil || len(list) != 2 {
					t.Errorf("listed: %v, %v", list, err)
				}
			}
		})
	}
}

// A standby that takes over by hand only leaves its note too, without asking
// for signs of life, and says when the active server has no lines.
func TestAStandbyByHandAsksQuietlyAndHearsOfMissingLines(t *testing.T) {
	p := newPair(t, func(s *Settings) { s.AutoTakeOver = false })
	p.run(30*time.Minute, true)
	raw, err := os.ReadFile(filepath.Join(p.shared, notesDir, backup.ServerID(p.b.cfg.DataDir)+".standby"))
	if err != nil || !strings.Contains(string(raw), `"quiet":true`) {
		t.Fatalf("%s, %v", raw, err)
	}
	if st := p.active.state(); len(st.Runs) != 1 {
		t.Errorf("the active server does not keep its times: %+v", st)
	}
	hint := func() string { reason, _, _ := WitnessHint(t.Context(), p.b.db, p.now); return reason }
	if got := hint(); got != "" {
		t.Errorf("Admin home says %q", got)
	}
	p.active.o.HasLines = func() bool { return false }
	p.run(30*time.Minute, true)
	if got := hint(); got != HintNoLines || !strings.HasSuffix(strings.Join(codes(t, p.b.db), ","), "failover.no_lines") {
		t.Errorf("without lines Admin home says %q, events %v", got, codes(t, p.b.db))
	}
	// They are back: the next sign says so, also to a quiet standby
	p.active.o.HasLines = func() bool { return true }
	p.run(30*time.Minute, true)
	if got := hint(); got != "" || len(codes(t, p.b.db)) != 1 {
		t.Errorf("with lines again Admin home says %q, events %v", got, codes(t, p.b.db))
	}
}
