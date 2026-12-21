package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The console's native update gives the SIP keeper the new binary only
// while it holds no connection of a signed-in app or web caller (#2016, #2319).
func TestTheUpdateRestartsTheSIPKeeperOnlyWhileItHoldsNoCall(t *testing.T) {
	type answer struct {
		active bool
		// held is what each status answers in turn; "x" fails
		held []string
	}
	renew := func(a answer) (commands []string, log string) {
		var logged []string
		k := keeperRenewal{
			Unit:   "neopbx-sip-keeper.service",
			Binary: "/opt/neopbx/bin/neopbx-server",
			Wait:   6 * time.Second,
			Sleep:  func(time.Duration) {},
			Logf:   func(format string, v ...any) { logged = append(logged, fmt.Sprintf(format, v...)) },
			Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
				cmd := name + " " + strings.Join(args, " ")
				commands = append(commands, cmd)
				switch {
				case strings.HasPrefix(cmd, "systemctl is-active"):
					if !a.active {
						return nil, errors.New("inactive")
					}
				case strings.HasPrefix(cmd, "systemctl show -p User"):
					return []byte("neopbx\n"), nil
				case strings.HasPrefix(cmd, "runuser"):
					if len(a.held) == 0 {
						return nil, errors.New("no answer")
					}
					h := a.held[0]
					if len(a.held) > 1 {
						a.held = a.held[1:]
					}
					if h == "x" {
						return nil, errors.New("no answer")
					}
					return []byte(h + "\n"), nil
				}
				return nil, nil
			},
		}
		k.Do(t.Context())
		return commands, strings.Join(logged, "\n")
	}
	restarted := func(commands []string) bool {
		for _, c := range commands {
			if c == "systemctl restart neopbx-sip-keeper.service" {
				return true
			}
		}
		return false
	}

	commands, _ := renew(answer{active: false})
	if !strings.Contains(strings.Join(commands, "\n"), "systemctl enable --now neopbx-sip-keeper.service") {
		t.Errorf("a keeper that does not run is not started: %q", commands)
	}

	commands, _ = renew(answer{active: true, held: []string{"0"}})
	if !restarted(commands) {
		t.Errorf("a keeper that holds no call is not restarted: %q", commands)
	}
	if !strings.Contains(strings.Join(commands, "\n"), "runuser -u neopbx -- /opt/neopbx/bin/neopbx-server sip-keeper status") {
		t.Errorf("the keeper is not asked as its unit's user: %q", commands)
	}

	commands, log := renew(answer{active: true, held: []string{"2"}})
	if restarted(commands) {
		t.Error("a keeper that holds calls is restarted")
	}
	if !strings.Contains(log, "holds 2 connection(s) of signed-in apps and web callers") {
		t.Errorf("the log does not say the keeper stays: %q", log)
	}

	commands, log = renew(answer{active: true, held: []string{"x"}})
	if restarted(commands) {
		t.Error("a keeper that does not say what it holds is restarted")
	}
	if !strings.Contains(log, "an unknown number of") {
		t.Errorf("the log does not say the count is unknown: %q", log)
	}

	commands, _ = renew(answer{active: true, held: []string{"1", "1", "0"}})
	if !restarted(commands) {
		t.Errorf("a keeper whose call ended within the wait is not restarted: %q", commands)
	}
}

// fakeKeepers stands in for systemd and the two keeper slots of an install
// (#2319): which unit runs, what its keeper holds, and whether a keeper
// started by the update answers.
type fakeKeepers struct {
	active, drained map[string]bool
	held            map[string]int
	// newAnswers says whether a keeper the update starts answers
	newAnswers bool
	// noDrain is a keeper from before #2319, which has no drain
	noDrain   bool
	restarted map[string]bool
	commands  []string
	logged    []string
}

const (
	unitA = "neopbx-sip-keeper.service"
	unitB = "neopbx-sip-keeper-b.service"
)

func (f *fakeKeepers) unitOf(socket string) string {
	if strings.HasSuffix(socket, "-b") {
		return unitB
	}
	return unitA
}

func (f *fakeKeepers) renewal() keeperRenewal {
	return keeperRenewal{
		Unit: unitA, Binary: "/opt/neopbx/bin/neopbx-server", Socket: "/run/neopbx-sip-keeper/sock",
		Wait: 6 * time.Second, Answer: 3 * time.Second,
		Sleep: func(time.Duration) {},
		Logf:  func(format string, v ...any) { f.logged = append(f.logged, fmt.Sprintf(format, v...)) },
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			cmd := name + " " + strings.Join(args, " ")
			f.commands = append(f.commands, cmd)
			last := args[len(args)-1]
			switch {
			case strings.HasPrefix(cmd, "systemctl show -p LoadState"):
				return []byte("loaded\n"), nil
			case strings.HasPrefix(cmd, "systemctl show -p User"):
				return []byte("neopbx\n"), nil
			case strings.HasPrefix(cmd, "systemctl is-active"):
				if !f.active[last] {
					return nil, errors.New("inactive")
				}
			case strings.HasPrefix(cmd, "systemctl restart"), strings.HasPrefix(cmd, "systemctl enable --now"):
				f.active[last], f.held[last], f.restarted[last] = true, 0, true
			case strings.Contains(cmd, "sip-keeper status --json"):
				u := f.unitOf(last)
				if !f.active[u] || (f.restarted[u] && !f.newAnswers) {
					return nil, errors.New("no answer")
				}
				return fmt.Appendf(nil, `{"held":%d}`+"\n", f.held[u]), nil
			case strings.Contains(cmd, "sip-keeper drain"):
				if f.noDrain {
					return nil, errors.New("sip keeper: POST /drain answered 404")
				}
				u := f.unitOf(last)
				f.drained[u] = true
				return fmt.Appendf(nil, "%d\n", f.held[u]), nil
			}
			return nil, nil
		},
	}
}

func (f *fakeKeepers) ran(cmd string) bool {
	for _, c := range f.commands {
		if c == cmd {
			return true
		}
	}
	return false
}

func newFakeKeepers(activeA, activeB bool, heldA, heldB int, newAnswers bool) *fakeKeepers {
	return &fakeKeepers{
		active:     map[string]bool{unitA: activeA, unitB: activeB},
		held:       map[string]int{unitA: heldA, unitB: heldB},
		drained:    map[string]bool{},
		restarted:  map[string]bool{},
		newAnswers: newAnswers,
	}
}

// With two keeper slots the update puts the new binary into the free one
// and drains the one before only once the new keeper answers (#2319).
func TestTheUpdateStartsTheNewKeeperBesideTheBusyOneAndDrainsIt(t *testing.T) {
	// The keeper holds calls; the second slot is free
	f := newFakeKeepers(true, false, 2, 0, true)
	f.renewal().Do(t.Context())
	if !f.ran("systemctl restart "+unitB) || f.ran("systemctl restart "+unitA) {
		t.Fatalf("the new binary did not go into the free slot: %q", f.commands)
	}
	if !f.drained[unitA] || !f.ran("systemctl disable "+unitA) || !f.ran("systemctl enable "+unitB) {
		t.Fatalf("the keeper before was not drained and disabled: %q", f.commands)
	}
	if log := strings.Join(f.logged, "\n"); !strings.Contains(log, "ends once its 2 connection(s) of signed-in apps and web callers are over") {
		t.Errorf("log: %s", log)
	}

	// The next update: the second slot holds calls, the first is free again
	f = newFakeKeepers(false, true, 0, 3, true)
	f.renewal().Do(t.Context())
	if !f.ran("systemctl restart "+unitA) || !f.drained[unitB] || !f.ran("systemctl disable "+unitB) {
		t.Fatalf("the update did not swap back: %q", f.commands)
	}

	// Both run and one holds nothing: that one takes the new binary
	f = newFakeKeepers(true, true, 4, 0, true)
	f.renewal().Do(t.Context())
	if !f.ran("systemctl restart "+unitB) || f.ran("systemctl restart "+unitA) || !f.drained[unitA] {
		t.Fatalf("the idle slot did not take the new binary: %q", f.commands)
	}
}

// A new keeper that does not answer leaves the one before taking the web
// callers' sockets: the server never ends up without a keeper (#2319).
func TestANewKeeperThatDoesNotAnswerLeavesTheOneBefore(t *testing.T) {
	f := newFakeKeepers(true, false, 2, 0, false)
	f.renewal().Do(t.Context())
	if f.drained[unitA] || f.ran("systemctl disable "+unitA) {
		t.Fatalf("the keeper before was drained: %q", f.commands)
	}
	if log := strings.Join(f.logged, "\n"); !strings.Contains(log, "does not answer, so the one before keeps taking") {
		t.Errorf("the update does not say so: %s", log)
	}
}

// Two keepers that both hold calls keep running the binary before, after
// waiting for one to hold none; neither is restarted.
func TestTwoBusyKeepersKeepTheBinaryBefore(t *testing.T) {
	f := newFakeKeepers(true, true, 1, 2, true)
	f.renewal().Do(t.Context())
	if f.ran("systemctl restart "+unitA) || f.ran("systemctl restart "+unitB) || f.drained[unitA] || f.drained[unitB] {
		t.Fatalf("a busy keeper was touched: %q", f.commands)
	}
	if log := strings.Join(f.logged, "\n"); !strings.Contains(log, "Both SIP keepers hold connections of signed-in apps and web callers (neopbx-sip-keeper.service: 1, neopbx-sip-keeper-b.service: 2)") {
		t.Errorf("log: %s", log)
	}

	// No keeper runs: the first starts
	f = newFakeKeepers(false, false, 0, 0, true)
	f.renewal().Do(t.Context())
	if !f.ran("systemctl enable --now " + unitA) {
		t.Fatalf("no keeper started: %q", f.commands)
	}
}

// A keeper that holds nothing is replaced in place, as with one slot, and
// a keeper from before #2319, which has no drain, keeps running beside the
// new one until an update finds it holding nothing (#2319).
func TestTheUpdateReplacesAnIdleKeeperInPlaceAndLeavesAnOldOneThatTakesNoDrain(t *testing.T) {
	f := newFakeKeepers(true, false, 0, 0, true)
	f.renewal().Do(t.Context())
	if !f.ran("systemctl restart "+unitA) || f.ran("systemctl restart "+unitB) || f.ran("systemctl disable "+unitA) {
		t.Fatalf("the idle keeper was not replaced in place: %q", f.commands)
	}

	f = newFakeKeepers(true, false, 2, 0, true)
	f.noDrain = true
	f.renewal().Do(t.Context())
	if !f.ran("systemctl restart "+unitB) || f.ran("systemctl disable "+unitA) {
		t.Fatalf("the old keeper was disabled although it took no drain: %q", f.commands)
	}
	if log := strings.Join(f.logged, "\n"); !strings.Contains(log, "did not take the drain (a release before the second slot, #2319)") {
		t.Errorf("log: %s", log)
	}
}
