package failover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Active is what a server that is no standby does for the other one of its
// pair. It leaves signs of life while a standby wants them (witness.go). After
// a takeover it leaves its claim on the target: the word that it is the active
// server now, in the place of the one it names. That one, when it comes back,
// signs its lines out and answers with a note that it stepped back, and this
// one signs its lines in again, once: the other one may have taken its place
// at the providers since it started.
//
// The lines still carry what goes out, emergency calls among it, and Asterisk's
// failsafe works as before: only the sign-ins are gone.

const (
	// noteClaim is a claim, <server id>.active, and noteBack the answer of the
	// one that stepped back, <server id>.back.
	noteClaim = "active"
	noteBack  = "back"

	// activeFile is the state of Active in the data folder. No backup holds it
	// and no restore replaces it.
	activeFile = "standby-pair.json"
	// keptRuns is how many starts it remembers.
	keptRuns = 50
	// earlyLooks is how long after a start the server looks every minute.
	earlyLooks = 10 * time.Minute
	// startWait is how long the first look may hold up a start of a server that
	// had a standby.
	startWait = 10 * time.Second
	// twice is the time between the two reads before the lines are signed out.
	twice = 4 * time.Second
)

// claim says that From is the active server in the place of To.
type claim struct {
	Count int64     `json:"count"`
	At    time.Time `json:"at"`
	From  string    `json:"from"`
	To    string    `json:"to"`
	// Said is a person's word (GoOn), not a takeover.
	Said bool `json:"said,omitempty"`
}

// beats reports whether c counts against d: the higher count, and with the same
// one the later takeover.
func (c claim) beats(d *claim) bool {
	switch {
	case d == nil || c.Count != d.Count:
		return d == nil || c.Count > d.Count
	case !c.At.Equal(d.At):
		return c.At.After(d.At)
	}
	return c.From > d.From
}

func (c claim) note() note {
	return note{Kind: noteClaim, From: c.From, To: c.To, Count: c.Count, At: c.At.UnixMilli(), Said: c.Said}
}

func claimOf(n note) claim {
	return claim{Count: n.Count, At: time.UnixMilli(n.At).UTC(), From: n.From, To: n.To, Said: n.Said}
}

// run is a time this server ran.
type run struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type activeState struct {
	// Runs are the times this server ran, the last one now, since a standby
	// first asked for signs of life. They say whether it was away when another
	// one took over.
	Runs []run `json:"runs,omitempty"`
	// Own is this server's claim, nil for none. Numbered says that its count is
	// above all others on the target, Answered that the other one stepped back
	// and the lines signed in again.
	Own      *claim `json:"own,omitempty"`
	Numbered bool   `json:"numbered,omitempty"`
	Answered bool   `json:"answered,omitempty"`
	// By is the claim of another server in this one's place, nil for none. With
	// Out this one stepped back; without, both are active.
	By  *claim `json:"by,omitempty"`
	Out bool   `json:"out,omitempty"`
}

// ActiveOptions are what an Active needs.
type ActiveOptions struct {
	Config *config.Config
	// Targets are those of the backup schedule, also while it is off.
	Targets       func(ctx context.Context) ([]target.Settings, error)
	TargetOptions target.Options
	// LinesOut signs the lines out, or in again: it writes Asterisk's
	// configuration, which asks LinesAreOut.
	LinesOut func(ctx context.Context, out bool)
	// SignInAgain sends the sign-in of every line once.
	SignInAgain func(ctx context.Context)
	// Tell reports a change: OtherSteppedBack or OtherBothActive.
	Tell func(ctx context.Context, state string)
	Now  func() time.Time
	// Twice replaces twice in tests.
	Twice time.Duration
}

// What an Active knows of another active server.
const (
	// OtherSteppedBack: another one took over while this one was away, and this
	// one's lines are signed out.
	OtherSteppedBack = "stepped_back"
	// OtherBothActive: another one says it took over while this one ran, so
	// both are active until a person says which one goes on.
	OtherBothActive = "both_active"
)

// ErrNoOther: no other server claims to be the active one.
var ErrNoOther = errors.New("failover: no other server says that it took over")

// place is what an Active knows of a target.
type place struct {
	settings target.Settings
	lookedAt time.Time
	wanted   bool
	// sign is the count of the last sign of life there, claimed and answered
	// the counts of the claim and of the answer left there since the start.
	sign, claimed, answered int64
	failed                  bool
	// What the last look found: claims and answers of this pair.
	claims, backs []note
	read          bool
}

// Active keeps the state. A nil one does nothing.
type Active struct {
	o       ActiveOptions
	started time.Time

	mu sync.Mutex
	st activeState
	// round is held by one round at a time, places belong to it.
	round  sync.Mutex
	places map[string]*place
	soon   chan struct{}
}

// NewActive reads the state an earlier start left.
func NewActive(o ActiveOptions) *Active {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Twice == 0 {
		o.Twice = twice
	}
	a := &Active{o: o, started: o.Now().UTC(), places: map[string]*place{}, soon: make(chan struct{}, 1)}
	raw, err := os.ReadFile(a.path())
	if err == nil {
		err = json.Unmarshal(raw, &a.st)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		logging.Logf("failover", "WARN: what this server knows of its standby does not read, it begins anew: %v", err)
		a.st = activeState{}
	}
	if len(a.st.Runs) > 0 {
		a.addRun()
	}
	return a
}

func (a *Active) path() string { return filepath.Join(a.o.Config.DataDir, activeFile) }

// addRun begins this start's run.
func (a *Active) addRun() {
	a.st.Runs = append(a.st.Runs, run{a.started, a.started})
	a.st.Runs = a.st.Runs[max(0, len(a.st.Runs)-keptRuns):]
}

// change changes the state and keeps it on disk. The change holds when the disk
// takes nothing: it is asked for again at the next start then.
func (a *Active) change(f func(*activeState)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f(&a.st)
	raw, err := json.Marshal(a.st)
	if err == nil {
		err = replaceFile(a.path(), raw)
	}
	if err != nil {
		logging.Logf("failover", "WARN: keep what this server knows of its standby: %v", err)
	}
}

func replaceFile(path string, data []byte) error {
	f, err := os.OpenFile(path+".tmp", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (a *Active) state() activeState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.st
}

// LinesAreOut reports whether this server stepped back.
func (a *Active) LinesAreOut() bool { return a != nil && a.state().Out }

// Other says whether another server took over, "" for no, and when.
func (a *Active) Other() (state string, since time.Time) {
	if a == nil {
		return "", since
	}
	st := a.state()
	switch {
	case st.By == nil:
		return "", since
	case st.Out:
		return OtherSteppedBack, st.By.At
	}
	return OtherBothActive, st.By.At
}

// OtherOf is Other from the data folder alone.
func OtherOf(dataDir string) (state string, since time.Time) {
	return (&Active{o: ActiveOptions{Config: &config.Config{DataDir: dataDir}}, st: readActive(dataDir)}).Other()
}

func readActive(dataDir string) (st activeState) {
	if raw, err := os.ReadFile(filepath.Join(dataDir, activeFile)); err == nil && json.Unmarshal(raw, &st) != nil {
		return activeState{}
	}
	return st
}

// TookOver notes that this server took over from the server with the id
// replaced. Its claim goes to the target with the next round.
func (a *Active) TookOver(replaced string) {
	me := backup.ServerID(a.o.Config.DataDir)
	if replaced == "" || me == "" {
		logging.Logf("failover", "WARN: the backup does not name the server it was of, so the old active server cannot learn of the takeover: keep it off the network until it is the standby")
		return
	}
	a.change(func(st *activeState) {
		count := int64(1)
		for _, c := range []*claim{st.Own, st.By} {
			if c != nil {
				count = max(count, c.Count+1)
			}
		}
		*st = activeState{Own: &claim{Count: count, At: a.o.Now().UTC(), From: me, To: replaced}}
	})
}

// GoOn is a person's word that this server is the active one: it signs its
// lines in, and the other one steps back.
func (a *Active) GoOn(ctx context.Context) error {
	if a == nil {
		return ErrNoOther
	}
	out, found := false, false
	a.change(func(st *activeState) {
		if st.By == nil {
			return
		}
		count := st.By.Count
		if st.Own != nil {
			count = max(count, st.Own.Count)
		}
		found, out = true, st.Out
		st.Own = &claim{Count: count + 1, At: a.o.Now().UTC(), From: backup.ServerID(a.o.Config.DataDir), To: st.By.From, Said: true}
		st.Numbered, st.Answered, st.By, st.Out = true, false, nil, false
	})
	if !found {
		return ErrNoOther
	}
	if out {
		a.o.LinesOut(ctx, false)
	}
	select {
	case a.soon <- struct{}{}:
	default:
	}
	return nil
}

// Start is the first look, before the link to Asterisk begins. It waits for the
// target only on a server that had a standby, and not for long.
func (a *Active) Start(ctx context.Context) {
	st := a.state()
	if st.Out {
		a.o.LinesOut(ctx, true)
	}
	if !st.paired() {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.Round(ctx)
	}()
	select {
	case <-done:
	case <-time.After(startWait):
	}
}

// Run does a round every minute.
func (a *Active) Run(ctx context.Context) {
	tick := time.NewTicker(signEvery)
	defer tick.Stop()
	for {
		a.Round(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-a.soon:
		}
	}
}

// Round looks at the targets, heeds what is there for this server and leaves
// what is due.
func (a *Active) Round(ctx context.Context) {
	a.round.Lock()
	defer a.round.Unlock()
	key, me := backup.StandbyKey(backup.Env{Config: a.o.Config}), backup.ServerID(a.o.Config.DataDir)
	if key == nil || me == "" {
		return
	}
	to, err := a.o.Targets(ctx)
	if err != nil {
		return
	}
	places := map[string]*place{}
	for _, ts := range to {
		at := ts.Place()
		if places[at] == nil {
			if places[at] = a.places[at]; places[at] == nil {
				places[at] = &place{}
			}
			places[at].settings = ts
		}
	}
	a.places = places
	a.each(ctx, func(ctx context.Context, p *place, t target.Files) error { return a.look(ctx, p, t, key, me) }, a.lookDue)
	a.keepRun()
	a.heed(ctx, key)
	a.each(ctx, func(ctx context.Context, p *place, t target.Files) error { return a.leave(ctx, p, t, key, me) }, a.leaveDue)
}

// each runs f for each place that is due, side by side: one target that does
// not answer keeps nothing from another.
func (a *Active) each(ctx context.Context, f func(context.Context, *place, target.Files) error, due func(*place) bool) {
	var wg sync.WaitGroup
	for at, p := range a.places {
		if !due(p) {
			continue
		}
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, noteTime)
			defer cancel()
			t, err := notes(ctx, p.settings, a.o.TargetOptions)
			if err == nil {
				err = f(ctx, p, t)
				_ = t.Close()
			}
			// A key that may only write is no fault of a server without a standby
			if err != nil && a.state().paired() && !p.failed && ctx.Err() == nil {
				logging.Logf("failover", "WARN: the notes for the standby server on %s: %v", at, err)
			}
			p.failed = err != nil
		})
	}
	wg.Wait()
}

func (a *Active) lookDue(p *place) bool {
	st, now := a.state(), a.o.Now()
	every := lookForStandby
	if !st.paired() {
		every = lookForFirst
	} else if now.Sub(a.started) < earlyLooks || st.Own != nil && !st.Answered || st.By != nil {
		every = signEvery
	}
	return now.Sub(p.lookedAt) >= every
}

func (a *Active) look(ctx context.Context, p *place, t target.Files, key []byte, me string) error {
	now := a.o.Now()
	// Also after a look that fails: the next one is due as late
	p.lookedAt, p.read, p.claims, p.backs = now, false, nil, nil
	list, err := t.List(ctx)
	if err != nil {
		return err
	}
	wanted := false
	for _, o := range list {
		from, kind, _ := cutNote(o.Name)
		if from == me || kind == noteAlive {
			continue
		}
		n, err := readNote(ctx, t, key, kind, from)
		if errors.Is(err, errNoNote) {
			continue
		}
		if err != nil {
			return err
		}
		switch kind {
		case noteStandby:
			wanted = wanted || n.To == me && now.Sub(time.UnixMilli(n.Count)).Abs() < asksFor
		case noteClaim:
			p.claims = append(p.claims, n)
		case noteBack:
			p.backs = append(p.backs, n)
		}
	}
	p.wanted, p.read = wanted, true
	return nil
}

// keepRun notes that this server runs, for a server with a standby.
func (a *Active) keepRun() {
	wanted := false
	for _, p := range a.places {
		wanted = wanted || p.wanted
	}
	st := a.state()
	if !wanted && len(st.Runs) == 0 {
		return
	}
	a.change(func(st *activeState) {
		if len(st.Runs) == 0 {
			a.addRun()
		}
		st.Runs[len(st.Runs)-1].To = a.o.Now().UTC()
	})
}

// paired reports whether a standby ever asked for signs of life, or another
// server took over.
func (st activeState) paired() bool { return len(st.Runs) > 0 || st.Own != nil || st.By != nil }

// wasAway reports whether this server was down at a time: after one of its runs
// and before this one. What was before the first run it knows of is unknown,
// and counts as no.
func (st activeState) wasAway(at, started time.Time) bool {
	if len(st.Runs) < 2 || !at.Before(started) || at.Before(st.Runs[0].From) {
		return false
	}
	for _, r := range st.Runs[:len(st.Runs)-1] {
		// The end of a run is written once a minute
		if !at.Before(r.From) && at.Before(r.To.Add(-signEvery)) {
			return false
		}
	}
	return true
}

// heed goes by the claims and answers the last look found.
func (a *Active) heed(ctx context.Context, key []byte) {
	st := a.state()
	me := backup.ServerID(a.o.Config.DataDir)
	var by *claim
	var at *place
	highest, read := int64(0), false
	answered := false
	for _, p := range a.places {
		read = read || p.read
		for _, n := range p.claims {
			highest = max(highest, n.Count)
			if c := claimOf(n); n.To == me && (by == nil || c.beats(by)) {
				by, at = &c, p
			}
		}
		for _, n := range p.backs {
			answered = answered || st.Own != nil && st.Numbered && n.To == me && n.From == st.Own.To && n.Count == st.Own.Count
		}
	}
	if !read {
		return
	}
	if st.Own != nil && !st.Numbered {
		// This server took over after every claim that is there
		a.change(func(st *activeState) { st.Own.Count, st.Numbered = max(st.Own.Count, highest+1), true })
		return
	}
	if answered && !st.Answered {
		a.change(func(st *activeState) { st.Answered = true })
		logging.Logf("failover", "The old active server stepped back. The lines sign in again, as it may have taken their place")
		a.o.SignInAgain(ctx)
	}
	if by == nil || !by.beats(st.Own) || !by.beats(st.By) {
		return
	}
	if !a.still(ctx, at, key, *by) {
		return
	}
	out := by.Said || st.wasAway(by.At, a.started)
	a.change(func(st *activeState) { st.By, st.Out = by, out })
	if !out {
		logging.Logf("failover", "ERROR: another server says that it took over from this one at %s, while this one ran. Both are active: say in Settings, Backup and updates, which one goes on", by.At.Format(time.RFC3339))
		a.o.Tell(ctx, OtherBothActive)
		return
	}
	logging.Logf("failover", "Another server took over from this one at %s. This server signs its lines out", by.At.Format(time.RFC3339))
	a.o.LinesOut(ctx, true)
	a.o.Tell(ctx, OtherSteppedBack)
}

// still reads a claim again a few seconds later.
func (a *Active) still(ctx context.Context, p *place, key []byte, c claim) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(a.o.Twice):
	}
	ctx, cancel := context.WithTimeout(ctx, noteTime)
	defer cancel()
	t, err := notes(ctx, p.settings, a.o.TargetOptions)
	if err != nil {
		return false
	}
	defer t.Close()
	n, err := readNote(ctx, t, key, noteClaim, c.From)
	return err == nil && claimOf(n) == c
}

func (a *Active) leaveDue(p *place) bool {
	st := a.state()
	return p.wanted && !st.Out || st.Own != nil && st.Numbered && p.claimed != st.Own.Count || st.Out && p.answered != st.By.Count
}

func (a *Active) leave(ctx context.Context, p *place, t target.Files, key []byte, me string) error {
	st := a.state()
	if p.wanted && !st.Out {
		if p.sign == 0 {
			// Goes on from its own last one, should the clock have been set back
			if last, err := readNote(ctx, t, key, noteAlive, me); err == nil {
				p.sign = last.Count
			}
		}
		p.sign = max(a.o.Now().UnixMilli(), p.sign+1)
		if err := leaveNote(ctx, t, key, note{Kind: noteAlive, From: me, Count: p.sign}); err != nil {
			return fmt.Errorf("leave a sign of life: %w", err)
		}
	}
	if st.Own != nil && st.Numbered && p.claimed != st.Own.Count {
		if err := leaveNote(ctx, t, key, st.Own.note()); err != nil {
			return fmt.Errorf("say that this server took over: %w", err)
		}
		p.claimed = st.Own.Count
	}
	if st.Out && p.answered != st.By.Count {
		if err := leaveNote(ctx, t, key, note{Kind: noteBack, From: me, To: st.By.From, Count: st.By.Count}); err != nil {
			return fmt.Errorf("say that this server stepped back: %w", err)
		}
		p.answered = st.By.Count
	}
	return nil
}
