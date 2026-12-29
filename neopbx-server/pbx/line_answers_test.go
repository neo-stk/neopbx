package pbx

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// lineControl is an Asterisk with one line, whose contact has the state the last
// check gave it. checked answers for the n-th check.
type lineControl struct {
	mu      sync.Mutex
	state   string
	checked func(n int) (state string, err error)
	checks  int
	silent  bool
	rtt     string // the time of the last answer
	// slow is how long the n-th command takes
	slow map[int]time.Duration
	n    int
	// broken is the answer to the first broke commands, or to all of them for 0,
	// after the first works, each after as long as brokenFor
	broken       error
	works, broke int
	brokenFor    time.Duration
}

func (c *lineControl) Command(ctx context.Context, command string) (string, error) {
	c.mu.Lock()
	c.n++
	slow := c.slow[c.n]
	broken := c.broken != nil && c.n > c.works && (c.broke == 0 || c.n <= c.broke)
	c.mu.Unlock()
	if broken {
		time.Sleep(c.brokenFor)
		return "", c.broken
	}
	if c.silent || slow > 0 {
		if c.silent {
			slow = time.Minute
		}
		select {
		case <-time.After(slow):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch command {
	case "pjsip show aor trk-1":
		if c.state == "" {
			return "Unable to find object trk-1.\n", nil
		}
		return "      Aor:  <Aor..............................................>  <MaxContact>\n" +
			"    Contact:  <Aor/ContactUri............................> <Hash....> <Status> <RTT(ms)..>\n\n" +
			"      Aor:  trk-1                                                0\n" +
			"    Contact:  trk-1/sip:192.0.2.10:5060                    8f7e2a91c0 " + c.state + "         " + cmp.Or(c.rtt, "nan") + "\n", nil
	case "pjsip qualify trk-1":
		c.checks++
		state, err := c.checked(c.checks)
		if state != "" {
			c.state = state
		}
		return "Qualifying AOR 'trk-1' on endpoint 'trk-1'\n", err
	}
	return "", errors.New("unexpected command " + strings.TrimSpace(command))
}

// after is the state of the line and how often it was checked.
func (c *lineControl) after() (state string, checks int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state, c.checks
}

func (*lineControl) Send(context.Context, string) error { return errors.New("nothing to send") }

func TestLineAnswers(t *testing.T) {
	never := func(int) (string, error) { return "", nil }
	full := errors.New("no more connections allowed")
	for _, tc := range []struct {
		name, state string
		checked     func(n int) (string, error)
		silent      bool
		slow        map[int]time.Duration
		limit       time.Duration
		answers     bool
		checks      int
		stood       bool // nobody knows
		broken      error
		works       int
		broke       int
		brokenFor   time.Duration
	}{
		{name: "it answers", state: "Unavail", checked: func(int) (string, error) { return "Avail", nil }, answers: true, checks: 1},
		{name: "it answers the second check", state: "Unavail", checked: func(n int) (string, error) {
			return map[int]string{2: "Avail"}[n], nil
		}, answers: true, checks: 2},
		{name: "it stays silent", state: "Unavail", checked: never, limit: 300 * time.Millisecond, checks: 1},
		{name: "it is back already", state: "Avail", answers: true},
		{name: "a line without checks", state: "NonQual"},
		{name: "no such line"},
		{name: "Asterisk does not take the first check", state: "Unavail", checked: func(n int) (string, error) {
			if n == 1 {
				return "", errors.New("no more connections allowed")
			}
			return "Avail", nil
		}, answers: true, checks: 2},
		{name: "Asterisk does not run", state: "Unavail", broken: ErrNotRunning, limit: 300 * time.Millisecond},
		{name: "Asterisk refuses the first looks", state: "Avail", broken: full, broke: 3, answers: true},
		{name: "Asterisk refuses all looks", state: "Unavail", broken: full, stood: true},
		{name: "Asterisk takes no check", state: "Unavail", checked: func(int) (string, error) { return "", full }, limit: 3950 * time.Millisecond, checks: 10, stood: true},
		{name: "Asterisk refuses the looks after the check", state: "Unavail", checked: never, broken: full, works: 2, checks: 1, stood: true},
		{name: "Asterisk fails slowly after the check", state: "Unavail", checked: never, broken: full, works: 2,
			brokenFor: 700 * time.Millisecond, checks: 1, stood: true},
		{name: "Asterisk refuses the first looks, and the provider had its time", state: "Unavail", checked: never, broken: full, broke: 10,
			limit: 3950 * time.Millisecond, checks: 3},
		{name: "Asterisk is silent", state: "Unavail", silent: true, limit: 300 * time.Millisecond, stood: true},
		{name: "Asterisk goes on just before the time is over", state: "Unavail", checked: never,
			slow: map[int]time.Duration{1: 3100 * time.Millisecond}, checks: 1, stood: true},
		{name: "Asterisk stands still in between", state: "Unavail", checked: never,
			slow: map[int]time.Duration{8: 2500 * time.Millisecond}, checks: 2, stood: true},
		{name: "Asterisk stands still for most of the time, until its end", state: "Unavail", checked: never,
			slow: map[int]time.Duration{8: time.Minute}, checks: 1, stood: true},
		{name: "Asterisk is slow at first, and the provider had its time", state: "Unavail", checked: never,
			slow: map[int]time.Duration{1: 1550 * time.Millisecond}, checks: 3},
		{name: "one slow command, and the provider had its time", state: "Unavail", checked: never,
			slow: map[int]time.Duration{8: 1100 * time.Millisecond}, checks: 4},
		{name: "a slow command at the end", state: "Unavail", checked: never,
			slow: map[int]time.Duration{38: time.Minute}, checks: 4},
		{name: "little time is left, and Asterisk answers", state: "Unavail", checked: never, limit: 50 * time.Millisecond, checks: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.limit == 0 {
				tc.limit = 4 * time.Second
			}
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), tc.limit)
				defer cancel()
				c := &lineControl{state: tc.state, checked: tc.checked, silent: tc.silent, slow: tc.slow, broken: tc.broken, works: tc.works, broke: tc.broke, brokenFor: tc.brokenFor}
				began := time.Now()
				got, err := LineAnswers(c)(ctx, "trk-1", false)
				if _, checks := c.after(); got != tc.answers || (err != nil) != tc.stood || checks != tc.checks {
					t.Errorf("answers %v (%v) after %d checks, want %v after %d; Asterisk stood still: %v", got, err, checks, tc.answers, tc.checks, tc.stood)
				}
				if took := time.Since(began); took > tc.limit {
					t.Errorf("it took %s", took)
				}
				time.Sleep(2 * lineSettles) // the check after it
			})
		})
	}
}

// The first check runs out after the second was answered, and Asterisk takes that
// for the line's state: one more check puts it right.
func TestALineThatAnsweredIsCheckedOnceMore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &lineControl{state: "Unavail"}
		c.checked = func(n int) (string, error) {
			if n == 1 {
				time.AfterFunc(3*time.Second, func() {
					c.mu.Lock()
					defer c.mu.Unlock()
					c.state = "Unavail"
				})
				return "", nil
			}
			return "Avail", nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		got, _ := LineAnswers(c)(ctx, "trk-1", false)
		cancel()
		time.Sleep(10 * time.Second)
		if state, checks := c.after(); !got || state != "Avail" || checks != 3 {
			t.Errorf("answers %v, the line is %s after %d checks", got, state, checks)
		}
	})
}

// Calls that wait for the same line at once have it checked once a second together.
// One that gives up ends nothing for the others.
func TestCallsShareTheChecksOfALine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &lineControl{state: "Unavail", slow: map[int]time.Duration{1: 200 * time.Millisecond}}
		began := time.Now()
		c.checked = func(int) (string, error) {
			if time.Since(began) > 3*time.Second {
				return "Avail", nil // whoever asks
			}
			return "", nil
		}
		answers := LineAnswers(c)
		var wg sync.WaitGroup
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			if up, _ := answers(ctx, "trk-1", false); up {
				t.Error("the line answers a call that gave up before")
			}
		})
		for i := range 6 {
			wg.Go(func() {
				time.Sleep(time.Duration(i) * 130 * time.Millisecond)
				ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
				defer cancel()
				if up, err := answers(ctx, "trk-1", false); !up || err != nil {
					t.Errorf("call %d: %v, %v", i, up, err)
				}
			})
		}
		wg.Wait()
		if _, checks := c.after(); checks != 4 {
			t.Errorf("%d checks, want one a second", checks)
		}
		time.Sleep(2 * lineSettles) // the checks after it
	})
}

// A line said nothing to a call, and Asterisk calls it available from its last check. Only
// an answer from now on counts, which shows in its time: a provider that is gone is told
// once the check ran out, not before.
func TestALineThatSaidNothingIsAskedAnew(t *testing.T) {
	for name, tc := range map[string]struct {
		answers bool
		same    bool // the new answer took as long as the last one
	}{
		"its provider answers":             {answers: true},
		"it answers in the very same time": {answers: true, same: true},
		"it is gone":                       {},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := &lineControl{state: "Avail", rtt: "1.187"}
				c.checked = func(n int) (string, error) {
					if n > 1 {
						return "", nil
					}
					if tc.answers {
						if !tc.same {
							c.rtt = "2.413"
						}
						return "Avail", nil
					}
					time.AfterFunc(3*time.Second, func() {
						c.mu.Lock()
						defer c.mu.Unlock()
						c.state, c.rtt = "Unavail", "nan"
					})
					return "", nil
				}
				ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
				defer cancel()
				began := time.Now()
				got, err := LineAnswers(c)(ctx, "trk-1", true)
				if took := time.Since(began); got != tc.answers || err != nil || tc.answers && !tc.same && took > time.Second {
					t.Errorf("answers %v after %s, error %v", got, took, err)
				}
				time.Sleep(time.Minute) // the check that is to come
			})
		})
	}
}
