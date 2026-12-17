package pbx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// secondTrunks is a configuration with line 5 that registers at its
// second server only while the first fails, line 6 that always registers
// at both, and line 7 without a second server.
func secondTrunks() []astconf.Trunk {
	sec := &astconf.TrunkServer{Host: "sip2.example.net"}
	return []astconf.Trunk{
		{ID: "5", Mode: astconf.TrunkRegister, Host: "sip1.example.net", Second: sec},
		{ID: "6", Mode: astconf.TrunkRegister, Host: "sip1.example.net", Second: sec, SecondRegisters: true},
		{ID: "7", Mode: astconf.TrunkRegister, Host: "sip1.example.net"},
	}
}

func secondDirty(s *Service) bool {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	d := s.dirty
	s.dirty = false
	return d
}

// A line moves to its second server once the first has not been
// registered for SecondServerAfter, registers there from the next apply
// on, and goes back once the first is registered again and the line has
// stayed SecondServerStay on the second; a first server that comes back
// sooner does not move it (#213).
func TestALineMovesToItsSecondServerAfterTheFirstFailsAndStaysThere(t *testing.T) {
	manual := clock.NewManual(time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC))
	s := &Service{clock: manual}
	trunks := secondTrunks()
	if got := s.noteSecondServers(trunks); got[0].SecondRegisters {
		t.Fatal("line 5 registers at its second server before the first failed")
	}
	start := manual.Now()
	poll := func(first string) {
		t.Helper()
		s.followSecondServers(map[string]string{"trk-5": first, "trk-7": "Rejected"})
	}
	on := func(want string, moved bool) {
		t.Helper()
		if got, _ := s.ServerOf("5"); got != want {
			t.Errorf("at %s line 5 is on its %s server, want %s", manual.Now().Sub(start), got, want)
		}
		if got := secondDirty(s); got != moved {
			t.Errorf("at %s an apply is due: %v, want %v", manual.Now().Sub(start), got, moved)
		}
	}

	poll("Registered")
	on(ServerFirst, false)
	poll("Rejected")
	on(ServerFirst, false)
	manual.Advance(SecondServerAfter - time.Second)
	poll("Unregistered")
	on(ServerFirst, false)
	// Asterisk has nothing of it for a moment: not a failure, but not
	// the first registered again either
	poll("")
	on(ServerFirst, false)
	poll("Rejected")
	manual.Advance(SecondServerAfter - time.Second)
	poll("Rejected")
	on(ServerFirst, false)
	manual.Advance(time.Second)
	poll("Rejected")
	on(ServerSecond, true)
	moved := manual.Now()
	if got := s.noteSecondServers(trunks); !got[0].SecondRegisters || !got[1].SecondRegisters || got[2].SecondRegisters {
		t.Errorf("after the move the apply registers at the second servers %v %v %v, want line 5 and 6, not 7",
			got[0].SecondRegisters, got[1].SecondRegisters, got[2].SecondRegisters)
	}
	if trunks[0].SecondRegisters {
		t.Error("noteSecondServers changed the configuration it was given")
	}
	if server, since := s.ServerOf("5"); server != ServerSecond || !since.Equal(moved) {
		t.Errorf("line 5 is on %q since %s, want the second since %s", server, since, moved)
	}
	if server, _ := s.ServerOf("7"); server != "" {
		t.Errorf("line 7 without a second server is on %q", server)
	}

	// The first comes back before the stay is over: the line stays
	manual.Advance(5 * time.Minute)
	poll("Registered")
	on(ServerSecond, false)
	manual.Advance(SecondServerStay - 5*time.Minute - time.Second)
	poll("Registered")
	on(ServerSecond, false)
	manual.Advance(time.Second)
	poll("Rejected")
	on(ServerSecond, false)
	poll("Registered")
	on(ServerFirst, true)
	if got := s.noteSecondServers(trunks); got[0].SecondRegisters {
		t.Error("back on the first server, line 5 still registers at its second")
	}
	// And the first failing again starts the wait anew
	poll("Rejected")
	manual.Advance(SecondServerAfter - time.Second)
	poll("Rejected")
	on(ServerFirst, false)
}

// A line that always registers at both servers is on the second while
// only that one holds, at once, and needs no apply for it; a line that
// gets its second server removed is forgotten.
func TestALineThatAlwaysRegistersAtBothIsOnTheOneThatHolds(t *testing.T) {
	manual := clock.NewManual(time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC))
	s := &Service{clock: manual}
	trunks := secondTrunks()
	s.noteSecondServers(trunks)
	for _, c := range []struct {
		first, second, want string
	}{
		{"Registered", "Registered", ServerFirst},
		{"Rejected", "Registered", ServerSecond},
		{"Rejected", "Rejected", ServerFirst},
		{"Unregistered", "Registered", ServerSecond},
		{"Registered", "Rejected", ServerFirst},
	} {
		s.followSecondServers(map[string]string{"trk-6": c.first, "trk-6-2": c.second})
		if got, _ := s.ServerOf("6"); got != c.want {
			t.Errorf("first %s, second %s: line 6 is on %q, want %q", c.first, c.second, got, c.want)
		}
		if secondDirty(s) {
			t.Errorf("first %s, second %s: an apply is due for a line that registers at both", c.first, c.second)
		}
	}
	trunks[1].Second, trunks[1].SecondRegisters = nil, false
	s.noteSecondServers(trunks)
	if got, _ := s.ServerOf("6"); got != "" {
		t.Errorf("line 6 without its second server is still on %q", got)
	}
}

// A line is registered while either server holds its sign-in; the
// second servers' own registrations never reach the live state as lines.
func TestALineRegisteredAtItsSecondServerIsRegistered(t *testing.T) {
	got := lineRegistrations(map[string]string{
		"trk-5": "Rejected", "trk-5-2": "Registered",
		"trk-6": "Registered", "trk-6-2": "Rejected",
		"trk-7": "Unregistered", "trk-7-2": "Rejected",
		"trk-8":  "Registered",
		"trk-12": "Rejected",
	})
	want := map[string]string{"trk-5": "Registered", "trk-6": "Registered", "trk-7": "Unregistered", "trk-8": "Registered", "trk-12": "Rejected"}
	if len(got) != len(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s is %q, want %q (all: %v)", k, got[k], v, got)
		}
	}
}

// A line that does not sign in runs on its second server while the first
// does not answer Asterisk's checks and the second does, at once and back
// at once; the engine counts its first server out only then, and its
// second while that one does not answer. A line that signs in counts
// each server out by its own registration (#213).
func TestTheEngineCountsOutTheServerThatDoesNotAnswer(t *testing.T) {
	manual := clock.NewManual(time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC))
	s := &Service{clock: manual}
	sec := &astconf.TrunkServer{Host: "sip2.example.net"}
	s.noteSecondServers([]astconf.Trunk{
		{ID: "5", Mode: astconf.TrunkRegister, Host: "sip1.example.net", Second: sec},
		{ID: "8", Mode: astconf.TrunkAddress, Host: "sip1.example.net", Second: sec},
		{ID: "9", Mode: astconf.TrunkAddress, Host: "sip1.example.net"},
	})
	reach := func(m map[string]bool) {
		s.mu.Lock()
		s.st.trunkReach = m
		s.mu.Unlock()
		s.liveTrunks()
	}
	down := func(id string) bool {
		t.Helper()
		return s.trunkDown(id)
	}

	reach(map[string]bool{"trk-8": true, "trk-8-2": true, "trk-9": false})
	if server, _ := s.ServerOf("8"); server != ServerFirst || down("8") || down("8-2") {
		t.Errorf("both answer: line 8 on %q, first down %v, second down %v", server, down("8"), down("8-2"))
	}
	if down("9") {
		t.Error("a line without a second server that does not answer is counted out, as it never was")
	}
	manual.Advance(time.Minute)
	reach(map[string]bool{"trk-8": false, "trk-8-2": true})
	server, since := s.ServerOf("8")
	if server != ServerSecond || !since.Equal(manual.Now()) || !down("8") || down("8-2") {
		t.Errorf("first silent: line 8 on %q since %s, first down %v, second down %v", server, since, down("8"), down("8-2"))
	}
	if secondDirty(s) {
		t.Error("a line that does not sign in needs an apply to move")
	}
	// Neither answers: the first is not counted out for the second's sake
	reach(map[string]bool{"trk-8": false, "trk-8-2": false})
	if server, _ := s.ServerOf("8"); server != ServerFirst || down("8") || !down("8-2") {
		t.Errorf("neither answers: line 8 on %q, first down %v, second down %v", server, down("8"), down("8-2"))
	}
	reach(map[string]bool{"trk-8": true, "trk-8-2": false})
	if server, _ := s.ServerOf("8"); server != ServerFirst || down("8") {
		t.Errorf("first back: line 8 on %q, first down %v", server, down("8"))
	}

	// Line 5 signs in: its registrations decide, not the checks
	m := map[string]string{"trk-5": "Rejected", "trk-5-2": "Registered"}
	s.regs.Store(&m)
	reach(map[string]bool{"trk-5": true, "trk-5-2": false})
	if !down("5") || down("5-2") {
		t.Errorf("line 5: first down %v, second down %v, want the first out by its refused sign-in", down("5"), down("5-2"))
	}
	m2 := map[string]string{"trk-5": "Registered", "trk-5-2": "Unregistered"}
	s.regs.Store(&m2)
	if down("5") || !down("5-2") {
		t.Errorf("line 5: first down %v, second down %v", down("5"), down("5-2"))
	}
}

// A server that restarts while a line runs on its second server keeps the
// line there, since the time it moved, from the configuration it wrote:
// it registers there at once instead of waiting SecondServerAfter again,
// and goes back once the first is registered and the stay is over (#213).
func TestALineStaysOnItsSecondServerAcrossARestart(t *testing.T) {
	dir := t.TempDir()
	manual := clock.NewManual(time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC))
	before := &Service{clock: manual, o: Options{ConfigDir: dir}}
	before.noteSecondServers(secondTrunks())
	before.followSecondServers(map[string]string{"trk-5": "Rejected"})
	manual.Advance(SecondServerAfter)
	before.followSecondServers(map[string]string{"trk-5": "Rejected"})
	moved := manual.Now()
	cfg := astconf.Defaults()
	cfg.Modules, cfg.System.ARIPassword = Modules(), "test-only-ari-password-213"
	cfg.Trunks = before.noteSecondServers(secondTrunks())
	for i := range cfg.Trunks {
		tr := &cfg.Trunks[i]
		tr.Transport, tr.Codecs, tr.Username, tr.Password = astconf.TransportUDP, []string{"alaw"}, "493023125005", "test-only-trunk-password-213"
	}
	files, err := astconf.Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, astconf.FilePJSIPTrunks), files[astconf.FilePJSIPTrunks], 0o600); err != nil {
		t.Fatal(err)
	}

	manual.Advance(5 * time.Minute)
	after := &Service{clock: manual, o: Options{ConfigDir: dir}}
	got := after.noteSecondServers(secondTrunks())
	if !got[0].SecondRegisters || !got[0].SecondSince.Equal(moved) || got[1].SecondSince != (time.Time{}) || got[2].SecondRegisters {
		t.Errorf("after the restart: line 5 registers at its second %v since %s, want since %s; line 6 since %s; line 7 %v",
			got[0].SecondRegisters, got[0].SecondSince, moved, got[1].SecondSince, got[2].SecondRegisters)
	}
	if server, since := after.ServerOf("5"); server != ServerSecond || !since.Equal(moved) {
		t.Errorf("after the restart line 5 is on %q since %s, want the second since %s", server, since, moved)
	}
	after.followSecondServers(map[string]string{"trk-5": "Registered"})
	if server, _ := after.ServerOf("5"); server != ServerSecond {
		t.Error("the line went back before its stay was over")
	}
	manual.Advance(SecondServerStay - 5*time.Minute)
	after.followSecondServers(map[string]string{"trk-5": "Registered"})
	if server, _ := after.ServerOf("5"); server != ServerFirst {
		t.Error("the line did not go back after its stay")
	}
	if got := after.noteSecondServers(secondTrunks()); got[0].SecondRegisters || !got[0].SecondSince.IsZero() {
		t.Errorf("back on the first, the configuration still registers at the second: %v %s", got[0].SecondRegisters, got[0].SecondSince)
	}

	// A configuration without the comment, or none at all, starts on the first
	fresh := &Service{clock: manual, o: Options{ConfigDir: t.TempDir()}}
	if got := fresh.noteSecondServers(secondTrunks()); got[0].SecondRegisters {
		t.Error("a server without a written configuration starts on the second server")
	}
}

// The failsafe's emergency routes try the second server of a line that
// runs there first and the line's first right after it, in the server's
// route and in a device's own, and go back to the line's order once the
// line is back on its first; the configuration it was given is not
// changed (#213, the lead's ruling on review 95).
func TestTheFailsafeTriesTheServerTheLineRunsOnFirst(t *testing.T) {
	manual := clock.NewManual(time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC))
	s := &Service{clock: manual}
	s.noteSecondServers(secondTrunks())
	hop := func(id string, second bool) astconf.EmergencyHop {
		return astconf.EmergencyHop{TrunkID: id, CallerID: "+493023125000", Second: second}
	}
	cfg := astconf.Config{
		Emergency: astconf.Emergency{Route: []astconf.EmergencyHop{hop("6", false), hop("6", true), hop("5", false), hop("5", true), hop("7", false)}},
		Devices: []astconf.Device{
			{ID: "a1", EmergencyRoute: []astconf.EmergencyHop{hop("5", false), hop("5", true)}},
			{ID: "b1"},
		},
	}
	order := func(route []astconf.EmergencyHop) string {
		var out []string
		for _, h := range route {
			out = append(out, h.Endpoint())
		}
		return strings.Join(out, ",")
	}
	const lineOrder, secondOrder = "trk-6,trk-6-2,trk-5,trk-5-2,trk-7", "trk-6,trk-6-2,trk-5-2,trk-5,trk-7"

	if got := s.secondFirst(cfg); order(got.Emergency.Route) != lineOrder || order(got.Devices[0].EmergencyRoute) != "trk-5,trk-5-2" {
		t.Errorf("on the first: %s / %s", order(got.Emergency.Route), order(got.Devices[0].EmergencyRoute))
	}
	s.followSecondServers(map[string]string{"trk-5": "Rejected"})
	manual.Advance(SecondServerAfter)
	s.followSecondServers(map[string]string{"trk-5": "Rejected"})
	got := s.secondFirst(cfg)
	if order(got.Emergency.Route) != secondOrder || order(got.Devices[0].EmergencyRoute) != "trk-5-2,trk-5" || len(got.Devices[1].EmergencyRoute) != 0 {
		t.Errorf("on the second: %s / %s", order(got.Emergency.Route), order(got.Devices[0].EmergencyRoute))
	}
	if order(cfg.Emergency.Route) != lineOrder || order(cfg.Devices[0].EmergencyRoute) != "trk-5,trk-5-2" {
		t.Error("secondFirst changed the configuration it was given")
	}
	manual.Advance(SecondServerStay)
	s.followSecondServers(map[string]string{"trk-5": "Registered"})
	if got := s.secondFirst(cfg); order(got.Emergency.Route) != lineOrder {
		t.Errorf("back on the first: %s", order(got.Emergency.Route))
	}
}

// Through the service: the apply after a line moved to its second server
// writes the failsafe with that server first and the registration there,
// and the apply after it moved back writes the line's order again.
func TestTheWrittenFailsafeFollowsTheLinesServer(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.connect(time.Now())
	h.change(func(m *Model) {
		m.Asterisk.Emergency.Countries = []string{"DE"}
		m.Asterisk.Trunks = []astconf.Trunk{{ID: "5", Mode: astconf.TrunkRegister, Host: "sip1.example.net", Transport: astconf.TransportUDP,
			Username: "493023125005", Password: "test-only-trunk-password-213", Codecs: []string{"alaw"},
			Second: &astconf.TrunkServer{Host: "sip2.example.net"}}}
		m.Asterisk.Emergency.Route = []astconf.EmergencyHop{{TrunkID: "5", CallerID: "+493023125000"}, {TrunkID: "5", CallerID: "+493023125000", Second: true}}
	})
	first := "Set(" + astconf.EmergencyTrunkVar + "1=trk-5)"
	second := "Set(" + astconf.EmergencyTrunkVar + "1=trk-5-2)"
	if ext := h.file(astconf.FileExtensions); !strings.Contains(ext, first) || strings.Contains(ext, second) {
		t.Fatalf("on the first, the failsafe does not try the line first:\n%s", ext)
	}
	// The console answers the registration the test sets, so the
	// service's own poll, which runs on the test's clock too, sees what
	// the test does: a console that lists no trk-5 is a line not known
	// yet and would start the line's two minutes again
	var mu sync.Mutex
	status := "Registered"
	h.control.mu.Lock()
	h.control.reply = func(command string) string {
		if command != "pjsip show registrations" {
			return ""
		}
		mu.Lock()
		defer mu.Unlock()
		return " trk-5/sip:sip1.example.net   trk-5   " + status + "\n"
	}
	h.control.mu.Unlock()
	poll := func() {
		t.Helper()
		if _, err := h.svc.pollRegistrations(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	moveTo := func(to string, wait time.Duration, want func(ext string) bool) {
		t.Helper()
		mu.Lock()
		status = to
		mu.Unlock()
		poll()
		h.clk.Advance(wait)
		poll()
		// The service's own poll may make the move and stamp its change
		// after the test's last step of the clock, and the debounce waits
		// on the test's clock: it moves on until the failsafe is written
		h.eventually("the failsafe written after the move to "+to, func() bool {
			if want(h.file(astconf.FileExtensions)) {
				return true
			}
			h.clk.Advance(100 * time.Millisecond)
			return false
		})
	}
	moveTo("Rejected", SecondServerAfter, func(ext string) bool { return strings.Contains(ext, second) })
	if ext := h.file(astconf.FileExtensions); !strings.Contains(ext, second) || !strings.Contains(ext, "Set("+astconf.EmergencyTrunkVar+"2=trk-5)") {
		t.Fatalf("on the second, the failsafe does not try the second server first:\n%s", ext)
	}
	if !strings.Contains(h.file(astconf.FilePJSIPTrunks), "[trk-5-2]") {
		t.Error("on the second, no registration at the second server")
	}
	moveTo("Registered", SecondServerStay, func(ext string) bool { return !strings.Contains(ext, second) })
	if ext := h.file(astconf.FileExtensions); !strings.Contains(ext, first) {
		t.Fatalf("back on the first, the failsafe does not try the line first:\n%s", ext)
	}
}
