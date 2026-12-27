package pbx

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// While a connection test holds a trunk, the engine keeps using it and the
// live listener hears that the test runs and nothing of the drop the
// test's own sign-in causes; when the hold ends, it hears what Asterisk
// says then.
func TestAHeldTrunkIsNoOutage(t *testing.T) {
	ctrl := &commandControl{answers: map[string]string{
		"pjsip show registrations": " trk-1/sip:sip.example.net   trk-1   Unregistered   (exp. 4s)\n" +
			" trk-2/sip:sip.example.org   trk-2   Rejected   (exp. 300s)\n",
	}}
	rec := &liveRecorder{devices: map[string]bool{}, trunks: map[string]live.Registration{}}
	s := NewControlOnly(ctrl, rec)
	ctx := context.Background()

	release := s.HoldTrunk("trk-1")
	again := s.HoldTrunk("trk-1")
	reg, err := s.RegistrationNow(ctx, "trk-1")
	if err != nil || reg != (RegistrationLine{Known: true, Status: "Unregistered", Next: 4}) {
		t.Fatalf("registration %+v %v", reg, err)
	}
	if s.trunkDown("1") {
		t.Error("the engine skips a trunk under test")
	}
	if !s.trunkDown("2") {
		t.Error("the engine uses a trunk that is down and not under test")
	}
	if _, heard := rec.trunk("trk-1"); heard {
		t.Error("the live listener heard the test's drop")
	}
	if _, heard := rec.trunk("trk-2"); !heard {
		t.Error("the live listener heard nothing of the other trunk")
	}
	again()
	if !s.underTest("trk-1") {
		t.Error("the first hold ended with the second")
	}
	ctrl.setAnswer("pjsip show registrations", " trk-1/sip:sip.example.net   trk-1   Registered   (exp. 3590s)\n")
	if _, err := s.RegistrationNow(ctx, "trk-1"); err != nil {
		t.Fatal(err)
	}
	release()
	release()
	if got, heard := rec.trunk("trk-1"); !heard || got.Status != "Registered" {
		t.Errorf("after the test the listener heard %+v (%v)", got, heard)
	}
	rec.mu.Lock()
	testing := rec.testing["trk-1"]
	rec.mu.Unlock()
	if !reflect.DeepEqual(testing, []bool{true, false}) {
		t.Errorf("the listener heard the test start and end as %v", testing)
	}
}

func TestRegistrationAndContactLinesAreRead(t *testing.T) {
	regs := ParseRegistrationLines(" <Registration/ServerURI..............................>  <Auth....................>  <Status.......>\n" +
		"==========================================================================================\n" +
		" trk-1/sip:sip.example.net:5060                        trk-1                       Registered       (exp. 3585s)\n" +
		" trk-2/sip:sip.example.org                             trk-2                       Rejected         (exp. 12s ago)\n" +
		" trk-3/sip:sip.example.com                             n/a                         Unregistered     (exp. 0s)\n")
	want := map[string]RegistrationLine{
		"trk-1": {Known: true, Status: "Registered", Next: 3585},
		"trk-2": {Known: true, Status: "Rejected", Next: -12},
		"trk-3": {Known: true, Status: "Unregistered"},
	}
	if !reflect.DeepEqual(regs, want) {
		t.Errorf("registrations %+v", regs)
	}
	contacts := ParseContactLines(contactsOutput)
	if c := contacts["trk-2"]; c != (Contact{Known: true, Status: "Avail", RTT: "12.430"}) {
		t.Errorf("trk-2 %+v", c)
	}
	if c := contacts["trk-1"]; c.Status != "NonQual" {
		t.Errorf("trk-1 %+v", c)
	}
}

// scriptControl answers "pjsip show registrations" from a script, one
// answer per look (the last one stays), and counts the sign-ins sent. It
// says it is the build in version, NeoPBX's level 14 when empty; failLooks
// looks fail before the script goes on, and a send fails while failSend
// is set. With loseSends Asterisk takes the sends and their answers are lost.
type scriptControl struct {
	commandControl
	looks     []string
	sent      int
	version   string
	failLooks int
	failSend  bool
	loseSends bool
	// failVersion makes "core show version" fail.
	failVersion bool
}

// patchedVersion and stockVersion are what "core show version" says on
// NeoPBX's build of level 1 and on a stock Asterisk.
const (
	patchedVersion = "Asterisk 24.0.0 built by neopbx level 14 24.0.0-b8bd3c992d89 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n"
	stockVersion   = "Asterisk 24.0.0 built by neopbx @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n"
)

func (c *scriptControl) Command(ctx context.Context, command string) (string, error) {
	c.mu.Lock()
	switch command {
	case "core show version":
		v, fail := c.version, c.failVersion
		c.mu.Unlock()
		if fail {
			return "", errors.New("test: core show version failed")
		}
		if v == "" {
			v = patchedVersion
		}
		return v, nil
	case "pjsip show registrations":
		if c.failLooks > 0 {
			c.failLooks--
			c.mu.Unlock()
			return "", errors.New("test: the look failed")
		}
		answer := c.looks[0]
		if len(c.looks) > 1 {
			c.looks = c.looks[1:]
		}
		c.mu.Unlock()
		return answer, nil
	case "pjsip send register trk-1":
		if c.failSend {
			c.mu.Unlock()
			return "", errors.New("test: the send failed")
		}
		c.sent++
		if c.loseSends {
			c.mu.Unlock()
			return "", fmt.Errorf("test: %w", errUnanswered)
		}
	}
	c.mu.Unlock()
	return c.commandControl.Command(ctx, command)
}

func registration(status, exp string) string {
	return " trk-1/sip:sip.example.net   trk-1   " + status + "   (exp. " + exp + ")\n"
}

// After a sign-in that got no answer, the watch sends it again while
// Asterisk shows it overdue (it dropped it, #898), not while it is still
// due, and stops once Asterisk has the provider's answer, also a refusal
// with its own retry, or at its end. A send takes one look before it
// (RefreshRegistration). On NeoPBX's Asterisk the next send waits until
// the last one is answered or signInLimit is over (#1867): three in the
// watch's three minutes when none is ever answered. On an older Asterisk
// the watch sends again every 15 seconds, five times, as before (P159). A
// send whose answer is lost counts as any other.
func TestWatchRegistrationSendsADroppedSignInAgain(t *testing.T) {
	for _, c := range []struct {
		name    string
		looks   []string
		version string
		sends   int
		steps   int
	}{
		{"dropped, then answered", []string{registration("Unregistered", "30s ago"), registration("Unregistered", "30s ago"),
			registration("Unregistered", "4s"), registration("Unregistered", "2s ago"), registration("Registered", "118s")}, "", 1, 3},
		{"due in a few seconds", []string{registration("Registered", "9s"), registration("Unregistered", "3s"),
			registration("Registered", "119s")}, "", 0, 2},
		{"refused, Asterisk retries", []string{registration("Rejected", "300s")}, "", 0, 0},
		{"dropped every time", []string{registration("Unregistered", "40s ago")}, "", 3, 0},
		{"dropped every time, an older Asterisk", []string{registration("Unregistered", "40s ago")}, stockVersion, 5, 0},
	} {
		for _, lost := range []bool{false, true} {
			ctrl := &scriptControl{looks: c.looks, version: c.version, loseSends: lost}
			s := NewControlOnly(ctrl, nil)
			manual := clock.NewManual(time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC))
			s.clock = manual
			steps := 0
			s.watchRegistration(context.Background(), "trk-1", func(d time.Duration) bool { steps++; manual.Advance(d); return true })
			if ctrl.sent != c.sends {
				t.Errorf("%s, answers lost %v: %d sign-ins sent, want %d", c.name, lost, ctrl.sent, c.sends)
			}
			if c.steps > 0 && steps != c.steps {
				t.Errorf("%s, answers lost %v: %d steps, want %d", c.name, lost, steps, c.steps)
			}
			if steps > int(registrationWatchFor/registrationWatchEvery) {
				t.Errorf("%s, answers lost %v: the watch went on for %d steps", c.name, lost, steps)
			}
		}
	}
}

// A look or a sign-in Asterisk did not take says nothing of the line: the watch
// goes on.
func TestWatchRegistrationOutlastsABusyAsterisk(t *testing.T) {
	ctrl := &scriptControl{looks: []string{registration("Unregistered", "30s ago")}, failLooks: 2, failSend: true}
	s := NewControlOnly(ctrl, nil)
	manual := clock.NewManual(testStart)
	s.clock = manual
	steps := 0
	s.watchRegistration(t.Context(), "trk-1", func(d time.Duration) bool {
		steps++
		manual.Advance(d)
		ctrl.failSend = steps < 4
		return ctrl.sent == 0
	})
	if ctrl.sent != 1 || steps != 5 {
		t.Errorf("%d sign-ins after %d steps, want one after 5", ctrl.sent, steps)
	}
}

// The background poll brings back a sign-in Asterisk dropped, also one
// whose watch a server restart ended (#923): it starts a watch for an
// overdue registration, never for a refused one or one that is only due,
// and leaves a line a watch gave up on alone for registrationRetryAfter.
func TestThePollSendsADroppedSignInAgain(t *testing.T) {
	for _, c := range []struct {
		name   string
		look   string
		gaveUp time.Duration
		watch  bool
	}{
		{"dropped", registration("Unregistered", "40s ago"), 0, true},
		{"refused", registration("Rejected", "40s ago"), 0, false},
		{"due", registration("Registered", "3s ago"), 0, false},
		{"given up a while ago", registration("Unregistered", "40s ago"), registrationRetryAfter + time.Minute, true},
		{"given up just now", registration("Unregistered", "40s ago"), time.Minute, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			// The poll's look, the watch's, the one before its send, then
			// the answer
			ctrl := &scriptControl{looks: []string{c.look, c.look, c.look, registration("Registered", "118s")}}
			s := NewControlOnly(ctrl, nil)
			manual := clock.NewManual(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
			s.clock = manual
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.life = ctx
			if c.gaveUp > 0 {
				s.watchGaveUp("trk-1")
				manual.Advance(c.gaveUp)
			}
			if err := s.PollSignIns(ctx); err != nil {
				t.Fatal(err)
			}
			// A sign-in that is due comes within testWait; one that is not
			// due has a second to show that it does not
			begin := time.Now()
			deadline := begin.Add(testWait)
			for {
				ctrl.mu.Lock()
				sent := ctrl.sent
				ctrl.mu.Unlock()
				if sent > 0 || !c.watch && time.Now().After(begin.Add(time.Second)) {
					if (sent > 0) != c.watch {
						t.Fatalf("%d sign-ins sent", sent)
					}
					return
				}
				if time.Now().After(deadline) {
					t.Fatal("no sign-in sent for a dropped registration")
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}

// A watch that ends with the sign-in still dropped notes it, so the poll
// does not start the next one at once (#923).
func TestAWatchThatGivesUpIsNoted(t *testing.T) {
	// An older Asterisk ends the watch after five sends, NeoPBX's at the
	// watch's end with fewer
	for _, version := range []string{stockVersion, patchedVersion} {
		ctrl := &scriptControl{looks: []string{registration("Unregistered", "40s ago")}, version: version}
		s := NewControlOnly(ctrl, nil)
		manual := clock.NewManual(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
		s.clock = manual
		s.watchRegistration(context.Background(), "trk-1", func(d time.Duration) bool { manual.Advance(d); return true })
		s.testMu.Lock()
		_, noted := s.gaveUp["trk-1"]
		s.testMu.Unlock()
		if !noted {
			t.Fatalf("the watch gave up without a note (%d sends)", ctrl.sent)
		}
	}
	ok := &scriptControl{looks: []string{registration("Registered", "118s")}}
	s2 := NewControlOnly(ok, nil)
	s2.watchRegistration(context.Background(), "trk-1", func(time.Duration) bool { return true })
	if _, noted := s2.gaveUp["trk-1"]; noted {
		t.Error("a registered line was noted as given up")
	}
}

// One watch runs per trunk, and the service's end ends it.
func TestWatchRegistrationRunsOncePerTrunk(t *testing.T) {
	ctrl := &scriptControl{looks: []string{registration("Unregistered", "1s")}}
	s := NewControlOnly(ctrl, nil)
	ctx, cancel := context.WithCancel(context.Background())
	s.life = ctx
	s.WatchRegistration("trk-1")
	s.WatchRegistration("trk-1")
	s.testMu.Lock()
	n := len(s.watching)
	s.testMu.Unlock()
	if n != 1 {
		t.Errorf("%d watches", n)
	}
	cancel()
	deadline := time.Now().Add(testWait)
	for {
		s.testMu.Lock()
		n = len(s.watching)
		s.testMu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the watch did not end with the service")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A sign-in holds its trunk until Asterisk shows its answer or
// signInLimit is over (#1867): every other sign-in of the trunk meanwhile
// is refused with the time left, and nothing more is sent.
func TestASignInHoldsItsTrunkUntilItsAnswer(t *testing.T) {
	start := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		// before is what Asterisk shows before the send, after what each
		// look after it shows; free is the look from which a sign-in is
		// let through, 0 for none (signInLimit lets it go).
		before string
		after  []string
		free   int
	}{
		{"registered again", registration("Registered", "3500s"), []string{registration("Registered", "4s"),
			registration("Unregistered", "2s"), registration("Registered", "3600s")}, 3},
		{"registered again, the unregistered moment unseen", registration("Registered", "3500s"),
			[]string{registration("Registered", "4s"), registration("Registered", "3600s")}, 2},
		{"was unregistered, now registered", registration("Unregistered", "0s"),
			[]string{registration("Unregistered", "5s"), registration("Registered", "3600s")}, 2},
		{"refused before and again: the fresh retry tells the answer", registration("Rejected", "100s ago"),
			[]string{registration("Rejected", "5s"), registration("Rejected", "3s"), registration("Rejected", "300s")}, 3},
		{"refused before, its old retry still ahead", registration("Rejected", "200s"),
			[]string{registration("Rejected", "199s"), registration("Rejected", "4s"), registration("Rejected", "300s")}, 3},
		{"the unregister unanswered", registration("Registered", "3500s"),
			[]string{registration("Registered", "4s"), registration("Unregistered", "6s ago"), registration("Unregistered", "40s ago")}, 0},
		{"the line went away", registration("Registered", "3500s"), []string{""}, 1},
	} {
		ctrl := &scriptControl{looks: append([]string{c.before}, c.after...)}
		s := NewControlOnly(ctrl, nil)
		manual := clock.NewManual(start)
		s.clock = manual
		ctx := context.Background()
		if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
			t.Fatalf("%s: the first sign-in: %v", c.name, err)
		}
		for look := 1; ; look++ {
			if look > 100 {
				t.Fatalf("%s: still held after 100 looks", c.name)
			}
			manual.Advance(time.Second)
			err := s.RefreshRegistration(ctx, "trk-1")
			if c.free != 0 && look >= c.free {
				if err != nil {
					t.Errorf("%s: look %d after the answer: %v", c.name, look, err)
				}
				break
			}
			var under SignInUnderWay
			if !errors.As(err, &under) || !errors.Is(err, ErrSignInUnderWay) {
				if c.free == 0 && look > len(c.after) && err == nil && manual.Now().Sub(start) >= signInLimit {
					break
				}
				t.Fatalf("%s: look %d at %s: %v, want a sign-in under way", c.name, look, manual.Now().Sub(start), err)
			}
			if want := signInLimit - manual.Now().Sub(start); under.RetryAfter != want {
				t.Errorf("%s: retry after %s, want %s", c.name, under.RetryAfter, want)
			}
		}
		if ctrl.sent != 2 {
			t.Errorf("%s: %d sign-ins sent, want the first and the one after it", c.name, ctrl.sent)
		}
	}
}

// One trunk's sign-in holds no other trunk.
func TestASignInHoldsOnlyItsTrunk(t *testing.T) {
	ctrl := &commandControl{answers: map[string]string{
		"core show version": patchedVersion,
		"pjsip show registrations": registration("Registered", "3500s") +
			" trk-2/sip:sip.example.org   trk-2   Registered   (exp. 3500s)\n",
	}}
	s := NewControlOnly(ctrl, nil)
	s.clock = clock.NewManual(time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC))
	ctx := context.Background()
	if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.RefreshRegistration(ctx, "trk-2"); err != nil {
		t.Errorf("trk-2 waits for trk-1: %v", err)
	}
	if !errors.Is(s.RefreshRegistration(ctx, "trk-1"), ErrSignInUnderWay) {
		t.Error("trk-1 took a second sign-in")
	}
}
