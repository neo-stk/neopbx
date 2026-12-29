package failover

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Most standbys take over by hand only. Such a one asks for no signs of life,
// but the active server knows that it may be replaced, and steps back too.
func TestTheOldServerStepsBackAfterATakeoverByHand(t *testing.T) {
	a, b, pass := two(t)
	put(t, a, note{Kind: noteStandby, From: b.id(), To: a.id(), Count: a.now.UnixMilli(), Quiet: true})
	a.start()
	pass(30*time.Minute, a)
	if _, err := os.Stat(filepath.Join(a.dir, notesDir, a.id()+".alive")); !os.IsNotExist(err) {
		t.Errorf("a sign of life for a standby that asked for none: %v", err)
	}
	pass(5 * time.Minute)
	b.start()
	b.TookOver(a.id())
	pass(5*time.Minute, b)
	a.start()
	a.is("the old one", OtherSteppedBack, true, 1, 1, 0)
}

// A server that never heard of its standby does not know its own times. Both are
// active then, and it says so.
func TestAServerThatDoesNotKnowItsTimesKeepsItsLines(t *testing.T) {
	a, b, pass := two(t)
	if err := os.Remove(filepath.Join(a.dir, notesDir, b.id()+".standby")); err != nil {
		t.Fatal(err)
	}
	a.start()
	pass(30*time.Minute, a)
	pass(5 * time.Minute)
	b.start()
	b.TookOver(a.id())
	pass(5*time.Minute, b)
	a.start()
	pass(time.Minute, a)
	a.is("the old one", OtherBothActive, false, 0, 1, 0)
}

// stepped makes a pair where b took over and a stepped back.
func stepped(t *testing.T) (a, b *one, pass func(d time.Duration, up ...*one)) {
	t.Helper()
	a, b, pass = two(t)
	pass(30*time.Minute, a)
	pass(5 * time.Minute)
	b.start()
	b.TookOver(a.id())
	pass(5*time.Minute, b)
	a.start()
	pass(10*time.Minute, a, b)
	a.is("the old one", OtherSteppedBack, true, 1, 1, 0)
	return a, b, pass
}

// "This one goes on" is refused when the disk does not take it: after the next
// start both would have stepped back.
func TestGoOnNeedsTheDisk(t *testing.T) {
	a, b, pass := stepped(t)
	if err := os.Mkdir(a.path()+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := a.GoOn(t.Context()); err == nil || errors.Is(err, ErrNoOther) {
		t.Errorf("got %v", err)
	}
	pass(5*time.Minute, a, b)
	a.is("after the refusal", OtherSteppedBack, true, 1, 1, 0)
	b.is("the new one", "", false, 0, 0, 1)
	if err := os.Remove(a.path() + ".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := a.GoOn(t.Context()); err != nil {
		t.Error(err)
	}
}

// A data folder that was put back does not know that its server goes on. It
// learns that from its own note, or from the answer of the other one.
func TestAServerFindsItsOwnWord(t *testing.T) {
	for _, gone := range []bool{false, true} {
		a, b, pass := stepped(t)
		old, err := os.ReadFile(a.path())
		if err != nil {
			t.Fatal(err)
		}
		if err := a.GoOn(t.Context()); err != nil {
			t.Fatal(err)
		}
		pass(5*time.Minute, a, b)
		b.is("the one that has to go", OtherSteppedBack, true, 1, 1, 1)
		if gone {
			if err := os.Remove(filepath.Join(a.dir, notesDir, a.id()+"."+noteClaim)); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(a.path(), old, 0o600); err != nil {
			t.Fatal(err)
		}
		a.start()
		pass(5*time.Minute, a, b)
		if a.other() != "" || b.other() != OtherSteppedBack {
			t.Errorf("without its own note %v: %q and %q, lines %v", gone, a.other(), b.other(), a.lines)
		}
	}
}

// Nobody has the lines: the one that stepped back raises the alarm, once and
// every day after, whatever became of the other one. It signs nothing in by
// itself.
func TestTheAlarmWhenNobodyHasTheLines(t *testing.T) {
	for what, c := range map[string]struct {
		after time.Duration
		// do is what happens, and answers who still runs.
		do func(t *testing.T, a, b *one) (up []*one)
	}{
		"the other one died":   {nobodyAfter, func(_ *testing.T, a, _ *one) []*one { return []*one{a} }},
		"its Asterisk is gone": {nobodyAfter, func(_ *testing.T, a, b *one) []*one { b.engine = false; return []*one{a, b} }},
		"it stepped back too": {nobodyAfter, func(_ *testing.T, a, b *one) []*one {
			b.change(func(st *activeState) {
				st.By, st.Out = &claim{Count: 9, At: *a.now, From: strings.Repeat("c", 32), To: b.id()}, true
			})
			return []*one{a, b}
		}},
		"the target does not read": {blindAfter, func(t *testing.T, a, b *one) []*one {
			dir := filepath.Join(a.dir, notesDir)
			if err := errors.Join(os.Rename(dir, dir+".away"), os.WriteFile(dir, nil, 0o600)); err != nil {
				t.Fatal(err)
			}
			return []*one{a, b}
		}},
	} {
		t.Run(what, func(t *testing.T) {
			a, b, pass := stepped(t)
			pass(30*time.Minute, a, b)
			a.is("while the other one has them", OtherSteppedBack, true, 1, 1, 0)
			up := c.do(t, a, b)
			if c.after > nobodyAfter {
				*a.now = a.now.Add(c.after - nobodyAfter)
			}
			pass(nobodyAfter-2*time.Minute, up...)
			if a.other() != OtherSteppedBack {
				t.Errorf("too early: %q", a.other())
			}
			pass(6*time.Minute, up...)
			a.is("with nobody", OtherNoLines, true, 1, 2, 0)
			for range 2 {
				*a.now = a.now.Add(nobodyAgain)
				pass(2*time.Minute, up...)
			}
			a.is("two days later", OtherNoLines, true, 1, 4, 0)
			if err := a.GoOn(t.Context()); err != nil {
				t.Error(err)
			}
			a.is("after a person's word", "", false, 2, 4, 0)
		})
	}
}

// An old sign of life put back is none, and the alarm ends when the other one
// has the lines again.
func TestTheAlarmEndsWithANewSignOnly(t *testing.T) {
	a, b, pass := stepped(t)
	file := filepath.Join(a.dir, notesDir, b.id()+".alive")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if err := os.WriteFile(file, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		pass(time.Minute, a)
	}
	a.is("with the old sign", OtherNoLines, true, 1, 2, 0)
	b.start()
	pass(10*time.Minute, a, b)
	a.is("after it came back", OtherSteppedBack, true, 1, 2, 0)
}

// A standby without a phone engine, as one that somebody tries, takes nobody's
// lines: it claims nothing until its Asterisk is there.
func TestAServerWithoutAsteriskClaimsNothing(t *testing.T) {
	a, b, pass := two(t)
	pass(30*time.Minute, a)
	pass(5 * time.Minute)
	b.engine = false
	b.start()
	b.TookOver(a.id())
	pass(10*time.Minute, b)
	a.start()
	pass(10*time.Minute, a, b)
	a.is("the old one", "", false, 0, 0, 0)
	b.engine = true
	pass(5*time.Minute, b)
	if _, err := os.Stat(filepath.Join(a.dir, notesDir, b.id()+"."+noteClaim)); err != nil {
		t.Errorf("no claim once it can take calls: %v", err)
	}
}

// A server that has stepped back starts at once, however long Asterisk takes to
// answer.
func TestTheStartDoesNotWaitForAsterisk(t *testing.T) {
	a, _, _ := stepped(t)
	a.hold = make(chan struct{})
	defer close(a.hold)
	begun := time.Now()
	a.start()
	if took := time.Since(begun); took > 5*time.Second || !a.LinesAreOut() {
		t.Errorf("the start took %s, lines out %v", took, a.LinesAreOut())
	}
}

// A round comes every minute, and the look in it notes its time a moment after
// the round began. The next round looks all the same.
func TestEveryRoundLooksWhenItHasTo(t *testing.T) {
	a, b, pass := two(t)
	pass(30*time.Minute, a)
	pass(5 * time.Minute)
	b.start()
	b.TookOver(a.id())
	b.Round(t.Context())
	n := 0
	for range 10 {
		*b.now = b.now.Add(signEvery - 20*time.Millisecond)
		for _, p := range b.places {
			if b.lookDue(p) {
				n++
			}
		}
		b.Round(t.Context())
		*b.now = b.now.Add(20 * time.Millisecond)
		for _, p := range b.places {
			p.lookedAt = *b.now
		}
	}
	if n != 10 {
		t.Errorf("%d looks for the answer of the old server in 10 rounds", n)
	}
}
