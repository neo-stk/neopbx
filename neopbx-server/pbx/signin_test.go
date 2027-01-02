package pbx

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// NeoPBX's build names its level and recipe in its build user; a stock
// Asterisk, or one of ours from before the level, is level 0.
func TestTheAsteriskBuildIsReadFromItsVersion(t *testing.T) {
	for _, c := range []struct {
		version string
		want    AsteriskBuild
	}{
		{patchedVersion, AsteriskBuild{Read: true, Level: 15, Ref: "24.0.0-b8bd3c992d89", User: "neopbx level 15 24.0.0-b8bd3c992d89"}},
		{stockVersion, AsteriskBuild{Read: true, User: "neopbx"}},
		{"Asterisk 24.0.0 built by root @ build-host on a x86_64 running Linux on 2025-10-01 10:00:00 UTC", AsteriskBuild{Read: true, User: "root"}},
		{"Asterisk 24.0.0 built by neopbx level x y @ h on a x86_64", AsteriskBuild{Read: true, User: "neopbx level x y"}},
		{"No such command 'core show version'", AsteriskBuild{Read: true}},
	} {
		if got := ParseAsteriskBuild(c.version); got != c.want {
			t.Errorf("%q: %+v, want %+v", c.version, got, c.want)
		}
	}
	if !(AsteriskBuild{Read: true, User: "neopbx"}).Outdated() || !(AsteriskBuild{Read: true}).Outdated() ||
		(AsteriskBuild{Read: true, User: "neopbx level 1 r", Level: ExpectedAsteriskLevel}).Outdated() || (AsteriskBuild{}).Outdated() {
		t.Error("Outdated: a level 0 build or one that named no build user does not count as outdated, or one at the expected level or an unread one does")
	}
}

func guarded(t *testing.T, version string, looks ...string) (*Service, *scriptControl, *clock.Manual) {
	t.Helper()
	ctrl := &scriptControl{looks: looks, version: version}
	s := NewControlOnly(ctrl, nil)
	manual := clock.NewManual(time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC))
	s.clock = manual
	return s, ctrl, manual
}

// On an older or unknown Asterisk the guard is off and a sign-in goes out
// as before: there the watch's overlapping re-sends bring a line at a slow
// provider back (P159).
func TestAnOlderAsteriskGetsNoGuard(t *testing.T) {
	for _, version := range []string{stockVersion, "not a version"} {
		s, ctrl, manual := guarded(t, version, registration("Registered", "3500s"), registration("Registered", "4s"))
		ctx := context.Background()
		if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
			t.Fatal(err)
		}
		manual.Advance(time.Second)
		if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
			t.Errorf("%q: the second sign-in: %v", version, err)
		}
		if ctrl.sent != 2 {
			t.Errorf("%q: %d sign-ins sent, want 2", version, ctrl.sent)
		}
	}
}

// A build that cannot be read counts as older: the guard stays off.
func TestABuildThatCannotBeReadGetsNoGuard(t *testing.T) {
	s, ctrl, manual := guarded(t, patchedVersion, registration("Registered", "3500s"), registration("Registered", "4s"))
	ctrl.failVersion = true
	ctx := context.Background()
	if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
		t.Fatal(err)
	}
	manual.Advance(time.Second)
	if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
		t.Errorf("the second sign-in: %v", err)
	}
	if ctrl.sent != 2 {
		t.Errorf("%d sign-ins sent, want 2", ctrl.sent)
	}
}

// The connection was lost, and Asterisk does not say its build: a sign-in that went
// out with the guard holds the trunk all the same.
func TestAnUnreadBuildLetsNoSecondSignInOut(t *testing.T) {
	s, ctrl, _ := guarded(t, patchedVersion, registration("Registered", "3500s"))
	if err := s.RefreshRegistration(t.Context(), "trk-1"); err != nil {
		t.Fatal(err)
	}
	s.observe(asterisk.ConnectionLost{Err: errors.New("test: the connection went")})
	ctrl.failVersion = true
	if err := s.SignInUnderWay(t.Context(), "trk-1"); !errors.Is(err, ErrSignInUnderWay) {
		t.Errorf("SignInUnderWay: %v", err)
	}
	if err := s.RefreshRegistration(t.Context(), "trk-1"); !errors.Is(err, ErrSignInUnderWay) || ctrl.sent != 1 {
		t.Errorf("the second sign-in: %v, %d sent", err, ctrl.sent)
	}
}

// Asterisk is replaced by an older build while the server runs. Between
// the lost connection and the next connect's read, the guard asks the
// Asterisk that answers now instead of using the old one's level.
func TestTheLevelAfterAsteriskIsReplaced(t *testing.T) {
	s, ctrl, manual := guarded(t, patchedVersion, registration("Registered", "3500s"), registration("Registered", "4s"))
	ctx := context.Background()
	s.readBuild(ctx)
	s.observe(asterisk.ConnectionLost{Err: errors.New("test: Asterisk restarts")})
	ctrl.mu.Lock()
	ctrl.version = stockVersion
	ctrl.mu.Unlock()
	// The control socket answers again before ARI reconnects and onConnect
	// reads the build
	if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
		t.Fatal(err)
	}
	manual.Advance(time.Second)
	if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
		t.Errorf("the second sign-in: %v", err)
	}
	if ctrl.sent != 2 {
		t.Errorf("%d sign-ins sent, want 2: the guard used the old Asterisk's level", ctrl.sent)
	}
}

// On an Asterisk without the guard nothing holds a trunk: no record is
// kept, and one left from the Asterisk before holds nothing either (Test
// connection asks SignInUnderWay itself).
func TestNoSignInIsUnderWayWithoutTheGuard(t *testing.T) {
	s, ctrl, _ := guarded(t, stockVersion, registration("Registered", "3500s"))
	ctx := context.Background()
	if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SignInUnderWay(ctx, "trk-1"); err != nil {
		t.Errorf("right after a sign-in on an older Asterisk: %v", err)
	}
	// Ours sends one, then is replaced by a stock one
	s, ctrl, _ = guarded(t, patchedVersion, registration("Registered", "3500s"))
	if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SignInUnderWay(ctx, "trk-1"); err == nil {
		t.Fatal("ours: no sign-in under way right after the send")
	}
	ctrl.mu.Lock()
	ctrl.version = stockVersion
	ctrl.mu.Unlock()
	s.readBuild(ctx)
	if err := s.SignInUnderWay(ctx, "trk-1"); err != nil {
		t.Errorf("after the stock Asterisk connected: %v", err)
	}
}

// One look that fails lets no second sign-in out while the first waits
// for its answer: the guard counts it as still under way.
func TestAFailedLookLetsNoSecondSignInOut(t *testing.T) {
	s, ctrl, manual := guarded(t, "", registration("Registered", "3500s"))
	ctx := context.Background()
	if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
		t.Fatal(err)
	}
	ctrl.mu.Lock()
	ctrl.failLooks = 1
	ctrl.mu.Unlock()
	manual.Advance(time.Second)
	err := s.RefreshRegistration(ctx, "trk-1")
	var under SignInUnderWay
	if !errors.As(err, &under) || under.RetryAfter != signInLimit-time.Second {
		t.Errorf("after a failed look: %v, want a sign-in under way for %s", err, signInLimit-time.Second)
	}
	if ctrl.sent != 1 {
		t.Errorf("%d sign-ins sent, want 1", ctrl.sent)
	}
}

// A send that failed holds nothing: the next sign-in goes out.
func TestAFailedSendHoldsNothing(t *testing.T) {
	s, ctrl, _ := guarded(t, "", registration("Registered", "3500s"))
	ctrl.failSend = true
	ctx := context.Background()
	if err := s.RefreshRegistration(ctx, "trk-1"); err == nil {
		t.Fatal("a failed send said nothing")
	}
	ctrl.mu.Lock()
	ctrl.failSend = false
	ctrl.mu.Unlock()
	if err := s.RefreshRegistration(ctx, "trk-1"); err != nil {
		t.Errorf("the sign-in after a failed send: %v", err)
	}
	if ctrl.sent != 1 {
		t.Errorf("%d sign-ins sent, want 1", ctrl.sent)
	}
}

// slowSend holds each sign-in a moment, so requests at once overlap.
type slowSend struct{ *scriptControl }

func (c slowSend) Command(ctx context.Context, command string) (string, error) {
	if strings.HasPrefix(command, "pjsip send register") {
		time.Sleep(20 * time.Millisecond)
	}
	return c.scriptControl.Command(ctx, command)
}

// Many requests for the same trunk at once send one sign-in; the rest are
// refused.
func TestSignInsAtOnceSendOne(t *testing.T) {
	ctrl := &scriptControl{looks: []string{registration("Registered", "3500s")}}
	s := NewControlOnly(slowSend{ctrl}, nil)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, refused := 0, 0
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.RefreshRegistration(context.Background(), "trk-1")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, ErrSignInUnderWay):
				refused++
			default:
				t.Errorf("a request: %v", err)
			}
		}()
	}
	wg.Wait()
	if ctrl.sent != 1 || ok != 1 || refused != 19 {
		t.Errorf("%d sent, %d went through, %d refused; want 1, 1, 19", ctrl.sent, ok, refused)
	}
}

// A trunk whose sign-in is going out holds no other trunk's.
func TestATrunkDoesNotWaitForAnother(t *testing.T) {
	ctrl := &commandControl{answers: map[string]string{
		"core show version":        patchedVersion,
		"pjsip show registrations": " trk-2/sip:sip.example.org   trk-2   Registered   (exp. 3500s)\n",
	}}
	s := NewControlOnly(ctrl, nil)
	unlock, err := s.lockTrunk(context.Background(), "trk-1")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), testWait)
	defer cancel()
	if err := s.RefreshRegistration(ctx, "trk-2"); err != nil {
		t.Errorf("trk-2 while trk-1's sign-in goes out: %v", err)
	}
	// A request for the busy trunk whose time runs out hears that a
	// sign-in is under way
	short, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	if err := s.RefreshRegistration(short, "trk-1"); !errors.Is(err, ErrSignInUnderWay) {
		t.Errorf("trk-1 while its sign-in goes out: %v", err)
	}
}

// The next registration has to move past the earliest one seen by more
// than answerMargin to count as an answer: "exp." is rounded to the
// second, so a look a second later may show one more.
func TestTheAnswerNeedsItsMargin(t *testing.T) {
	sent := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	before := RegistrationLine{Known: true, Status: "Rejected", Next: 100}
	a := NewSignInAnswer(sent, before)
	if a.Look(sent.Add(time.Second), RegistrationLine{Known: true, Status: "Rejected", Next: 101}) {
		t.Error("two seconds of rounding counted as an answer")
	}
	if !a.Look(sent.Add(2*time.Second), RegistrationLine{Known: true, Status: "Rejected", Next: 105}) {
		t.Error("a retry moved by five seconds is no answer")
	}
}

// An older Asterisk is said once per start (the event log) and stays on
// Admin Home while the server talks to it.
func TestAnOlderAsteriskIsSaidOncePerStart(t *testing.T) {
	said := 0
	ctrl := &scriptControl{looks: []string{""}, version: stockVersion}
	s := NewControlOnly(ctrl, nil)
	s.o.Outdated = func(AsteriskBuild) { said++ }
	s.mu.Lock()
	s.st.connected = true
	s.mu.Unlock()
	ctx := context.Background()
	s.readBuild(ctx)
	s.readBuild(ctx)
	if said != 1 {
		t.Errorf("said %d times, want once", said)
	}
	if b, ok := s.AsteriskOutdated(); !ok || b.User != "neopbx" {
		t.Errorf("Admin Home: %+v %v", b, ok)
	}
	ctrl.mu.Lock()
	ctrl.version = patchedVersion
	ctrl.mu.Unlock()
	s.readBuild(ctx)
	if _, ok := s.AsteriskOutdated(); ok {
		t.Error("the notice stays after Asterisk was updated")
	}
}

// A build of the expected level that a later one replaced is said, and neither a
// build we don't know nor a stock Asterisk is.
func TestABuildThatWasReplacedIsSaid(t *testing.T) {
	version := func(who string) string {
		return "Asterisk 24.0.0 built by " + who + " @ neopbx-build on a x86_64 running Linux on 2026-12-20 10:00:00 UTC"
	}
	for _, c := range []struct {
		version string
		want    bool
	}{
		{version("neopbx level 15 24.0.0-b2ee9753e4bb"), true},
		{version("neopbx level 15 24.0.0-97e897fb324e"), true},
		{version("neopbx level 14 24.0.0-97e897fb324e"), false}, // Outdated says it
		{version("neopbx level 15 24.0.0-b8bd3c992d89"), false},
		{stockVersion, false},
	} {
		said := 0
		s := NewControlOnly(&scriptControl{looks: []string{""}, version: c.version}, nil)
		s.o.Outdated = func(AsteriskBuild) { said++ }
		s.readBuild(context.Background())
		if _, ok := s.AsteriskReplaced(); ok {
			t.Errorf("%s: shown before the connection", c.version)
		}
		s.mu.Lock()
		s.st.connected = true
		s.mu.Unlock()
		_, old := s.AsteriskOutdated()
		if _, ok := s.AsteriskReplaced(); ok != c.want || ok && old || said != map[bool]int{true: 1}[ok || old] {
			t.Errorf("%s: replaced %v, outdated %v, said %d times", c.version, ok, old, said)
		}
	}
}

// An Asterisk that names no build is not the expected build either: the
// same notice and event log entry, and no guard.
func TestAnUnnamedBuildIsSaidToo(t *testing.T) {
	said := 0
	ctrl := &scriptControl{looks: []string{""}, version: "No such command 'core show version'"}
	s := NewControlOnly(ctrl, nil)
	s.o.Outdated = func(AsteriskBuild) { said++ }
	s.mu.Lock()
	s.st.connected = true
	s.mu.Unlock()
	ctx := context.Background()
	s.readBuild(ctx)
	if said != 1 {
		t.Errorf("said %d times, want once", said)
	}
	if b, ok := s.AsteriskOutdated(); !ok || b.User != "" {
		t.Errorf("Admin Home: %+v %v", b, ok)
	}
	if s.signInGuarded(ctx, "trk-1") {
		t.Error("the guard is on")
	}
}

// The notice shows only while the server talks to Asterisk.
func TestTheNoticeWaitsForTheConnection(t *testing.T) {
	s, _, _ := guarded(t, stockVersion, "")
	ctx := context.Background()
	s.readBuild(ctx)
	if _, ok := s.AsteriskOutdated(); ok {
		t.Error("shown before the connection")
	}
	s.mu.Lock()
	s.st.connected = true
	s.mu.Unlock()
	if _, ok := s.AsteriskOutdated(); !ok {
		t.Error("not shown while connected")
	}
	s.observe(asterisk.ConnectionLost{Err: errors.New("test: gone")})
	if _, ok := s.AsteriskOutdated(); ok {
		t.Error("shown after the connection was lost")
	}
}

// Only RefreshRegistration sends a sign-in by command, so the guard sees
// every one (P159): any other code in the server that names a command or
// action that starts one fails this test.
func TestOnlyRefreshRegistrationSendsASignIn(t *testing.T) {
	signIn := []string{"pjsip send register", "pjsip send unregister", "pjsipregister", "pjsipunregister"}
	root := ".."
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "testdata", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			v, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			v = strings.ToLower(v)
			for _, s := range signIn {
				if strings.Contains(v, s) {
					found = append(found, filepath.ToSlash(path)+": "+v)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || !strings.HasPrefix(found[0], "../pbx/signin.go: pjsip send register") {
		t.Errorf("code that starts a sign-in: %q; only sendSignIn in pbx/signin.go may (RefreshRegistration)", found)
	}
}
