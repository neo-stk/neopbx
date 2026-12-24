package faxprinter

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// gateCUPSD is cupsd for the gate: one queue of clara's and its jobs, with
// Hold-Job and Release-Job as the job's owner may send them.
type gateCUPSD struct {
	mu    sync.Mutex
	port  int
	jobs  map[int32]*gateJob
	calls []string
}

type gateJob struct {
	state     int32
	holdUntil string
	created   int32
}

func (f *gateCUPSD) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	m, err := Decode(body)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	answer := func(status uint16, groups ...Group) {
		w.Header().Set("Content-Type", "application/ipp")
		_, _ = w.Write(Encode(&Message{Major: 2, Code: status, RequestID: m.RequestID,
			Groups: append([]Group{{Tag: tagOperation, Attrs: []Attr{aCharset("attributes-charset", "utf-8"), aLang("attributes-natural-language", "en")}}}, groups...)}))
	}
	id, _ := m.Find(tagOperation, "job-id").First().(int32)
	switch m.Code {
	case cupsGetPrinters:
		answer(statusOK, Group{Tag: tagPrinter, Attrs: []Attr{aName("printer-name", "NeoPBX_Fax"), aText("printer-info", PrinterName),
			aURI("device-uri", fmt.Sprintf("ipp://127.0.0.1:%d/ipp/print", f.port)), aName("requesting-user-name-allowed", "clara"), aKw("job-hold-until-default", "indefinite")}})
	case opGetJobs:
		var groups []Group
		for id, j := range f.jobs {
			if j.state > jobProcessing+1 {
				continue
			}
			groups = append(groups, Group{Tag: tagJob, Attrs: []Attr{aInt("job-id", id), aEnum("job-state", j.state),
				aInt("time-at-creation", j.created), aKw("job-hold-until", j.holdUntil)}})
		}
		answer(statusOK, groups...)
	case cupsHoldJob:
		j := f.jobs[id]
		if j == nil {
			answer(statusNotFound)
			return
		}
		f.calls = append(f.calls, fmt.Sprintf("hold %d", id))
		j.state, j.holdUntil = jobHeld, m.Find(tagOperation, "job-hold-until").Str()
		answer(statusOK)
	case cupsReleaseJob:
		j := f.jobs[id]
		if j == nil || j.state != jobHeld {
			answer(statusNotPossible)
			return
		}
		f.calls = append(f.calls, fmt.Sprintf("release %d", id))
		j.state, j.holdUntil = jobPending, "no-hold"
		answer(statusOK)
	default:
		answer(statusOperationNotSupported)
	}
}

func (f *gateCUPSD) set(id int32, state int32, holdUntil string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := f.jobs[id]
	if j == nil {
		j = &gateJob{created: int32(time.Now().Unix())}
		f.jobs[id] = j
	}
	j.state, j.holdUntil = state, holdUntil
}

func (f *gateCUPSD) took() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

// startGate is clara's program with her queue in a fake cupsd that sends to its port, signed in, and an app connected.
func startGate(t *testing.T) (*Server, *gateCUPSD, *gate) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "cups.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip("no Unix sockets here:", err)
	}
	s, _ := startServer(t, 10<<20)
	f := &gateCUPSD{port: s.Port(), jobs: map[int32]*gateJob{}}
	srv := &http.Server{Handler: f}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	s.Control = &Control{Manage: true, Setup: &CUPS{Socket: sock}, Reg: Registration{User: "clara", Queue: "NeoPBX_Fax", Port: s.Port(), Secret: testSecret}}
	s.Control.set(Status{State: StateReady})
	s.Background = true
	s.appClients.Add(1)
	return s, f, &gate{seen: map[int32]bool{}, started: time.Now().Add(-time.Hour)}
}

// The program releases the account's held jobs one at a time, the next only
// once the one before arrived, and only jobs held by the queue's default or
// by the program: one the person held for later, or CUPS for something
// else, stays held. What CUPS would send without the gate is held (P149).
func TestTheGateReleasesOneJobAtATime(t *testing.T) {
	s, f, g := startGate(t)
	f.set(1, jobHeld, "indefinite")
	f.set(2, jobHeld, "indefinite")
	f.set(3, jobHeld, "evening")
	f.set(4, jobHeld, "auth-info-required")
	s.gateStep(g)
	if got := f.took(); !slices.Equal(got, []string{"release 1"}) {
		t.Fatalf("first look: %q", got)
	}
	// On its way: nothing else goes
	f.set(1, jobProcessing, "no-hold")
	s.gateStep(g)
	if got := f.took(); len(got) != 0 {
		t.Fatalf("while one is on its way: %q", got)
	}
	// Arrived: the next
	f.set(1, jobProcessing+4, "no-hold")
	s.gateStep(g)
	if got := f.took(); !slices.Equal(got, []string{"release 2"}) {
		t.Fatalf("after it arrived: %q", got)
	}
	f.set(2, jobProcessing+4, "no-hold")
	// A job CUPS would send by itself (a queue set up before its default) is held while one is on its way
	f.set(5, jobPending, "no-hold")
	s.gateStep(g)
	if got := f.took(); !slices.Equal(got, []string{"release 5"}) && !slices.Equal(got, []string{"hold 5", "release 5"}) {
		t.Fatalf("a job not held yet, none on its way: %q", got)
	}
	f.set(6, jobPending, "no-hold")
	s.gateStep(g)
	if got := f.took(); !slices.Equal(got, []string{"hold 6"}) {
		t.Fatalf("a job not held yet while another is on its way: %q", got)
	}
	f.set(5, jobProcessing+4, "no-hold")
	f.set(6, jobProcessing+4, "no-hold")
	for range 3 {
		s.gateStep(g)
	}
	if got := f.took(); len(got) != 0 {
		t.Fatalf("the person's and CUPS's held jobs: %q", got)
	}
}

// Nothing is released while no app takes printouts, while the person is
// signed out, or while the queue sends to a port that is not this
// program's; what is on its way then is held again (P149).
func TestTheGateReleasesNothingWithoutAnAppOrTheQueuesPort(t *testing.T) {
	cases := map[string]func(s *Server, f *gateCUPSD){
		"no app":         func(s *Server, _ *gateCUPSD) { s.appClients.Add(-1) },
		"signed out":     func(s *Server, _ *gateCUPSD) { s.Control.set(Status{State: StateKept}) },
		"setting off":    func(s *Server, _ *gateCUPSD) { s.appClients.Add(-1); s.mode = &AgentMode{OpenApp: false} },
		"another port":   func(_ *Server, f *gateCUPSD) { f.mu.Lock(); f.port++; f.mu.Unlock() },
		"printer is off": func(s *Server, _ *gateCUPSD) { s.Control.set(Status{State: StateOff}) },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			s, f, g := startGate(t)
			f.set(1, jobHeld, "indefinite")
			f.set(2, jobProcessing, "no-hold")
			g.inflight, g.releasedAt = 2, time.Now()
			change(s, f)
			s.gateStep(g)
			if got := f.took(); !slices.Equal(got, []string{"hold 2"}) {
				t.Fatalf("%q", got)
			}
			f.set(3, jobPending, "no-hold")
			s.gateStep(g)
			if got := f.took(); !slices.Equal(got, []string{"hold 3"}) {
				t.Fatalf("a new job: %q", got)
			}
		})
	}
}

// A job is released only after the program proved to itself that it
// answers on the queue's port: another program there gets nothing.
func TestTheGateReleasesOnlyAfterItsOwnProof(t *testing.T) {
	s, f, g := startGate(t)
	stranger, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer stranger.Close()
	go func() {
		_ = http.Serve(stranger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			nonce := r.URL.Query().Get("nonce")
			_, _ = fmt.Fprintf(w, `{"proof":%q}`, strings.Repeat("0", len(TokenProof("x", nonce))))
		}))
	}()
	// The queue sends to the stranger's port, and the program believes it listens there
	port := stranger.Addr().(*net.TCPAddr).Port
	f.mu.Lock()
	f.port = port
	f.mu.Unlock()
	real := s.port
	s.port = port
	f.set(1, jobHeld, "indefinite")
	s.gateStep(g)
	if got := f.took(); len(got) != 0 {
		t.Fatalf("released to the stranger: %q", got)
	}
	s.port = real
	f.mu.Lock()
	f.port = real
	f.mu.Unlock()
	s.gateStep(g)
	if got := f.took(); !slices.Equal(got, []string{"release 1"}) {
		t.Fatalf("its own port: %q", got)
	}
}

// A print made while no app runs opens the app when the setting says so,
// and once the app takes it, that print opens the fax window; one that
// waited from before is offered (P149).
func TestThePrintThatOpenedTheAppOpensTheFaxWindow(t *testing.T) {
	s, f, g := startGate(t)
	g.started = time.Now().Add(-time.Minute)
	s.appClients.Add(-1)
	s.mode = &AgentMode{OpenApp: true}
	woke := make(chan struct{}, 4)
	s.Wake = func() { woke <- struct{}{} }
	f.set(1, jobHeld, "indefinite")
	f.mu.Lock()
	f.jobs[1].created = int32(time.Now().Add(-time.Hour).Unix())
	f.mu.Unlock()
	s.gateStep(g)
	select {
	case <-woke:
	case <-time.After(2 * time.Second):
		t.Fatal("a print that waited from before does not open the app")
	}
	if s.Control.woke != 0 {
		t.Fatal("a print from before this program ran counts as the one that opened the app")
	}
	s.lastWake.Store(0)
	f.set(2, jobHeld, "indefinite")
	s.gateStep(g)
	select {
	case <-woke:
	case <-time.After(2 * time.Second):
		t.Fatal("the new print does not open the app")
	}
	if s.Control.woke != 2 {
		t.Fatalf("the print that opened the app: %d", s.Control.woke)
	}
	// The app is there: each print, when CUPS sends it, is offered or opened
	s.Control.activatedAt = time.Now().Add(-time.Second)
	for id, open := range map[int32]bool{1: false, 2: true} {
		f.mu.Lock()
		for other, j := range f.jobs {
			j.state = jobHeld
			if other == id {
				j.state = jobProcessing
			}
		}
		f.mu.Unlock()
		if d := s.Control.delivery(); d == nil || d.OfferOnly == open {
			t.Fatalf("job %d: %+v", id, d)
		}
	}
	// Some minutes later, it is an offer like the rest
	f.mu.Lock()
	f.jobs[1].state, f.jobs[2].state = jobHeld, jobProcessing
	f.jobs[2].created = int32(time.Now().Add(-time.Hour).Unix())
	f.mu.Unlock()
	if d := s.Control.delivery(); d == nil || d.OfferOnly {
		t.Fatalf("printed before the app came, it opened the app: %+v", d)
	}
	s.Control.wokeAt = time.Now().Add(-wokeFor - time.Second)
	if d := s.Control.delivery(); d == nil || !d.OfferOnly {
		t.Fatalf("late: %+v", d)
	}
}

// Before the program ends (P149), it holds what CUPS would still send: a
// print waiting and one on its way, never one held for another reason.
func TestTheProgramHoldsWhatCUPSWouldSendBeforeItEnds(t *testing.T) {
	s, f, _ := startGate(t)
	f.set(1, jobPending, "no-hold")
	f.set(2, jobProcessing, "no-hold")
	f.set(3, jobHeld, "evening")
	if err := s.Control.HoldWaiting(); err != nil {
		t.Fatal(err)
	}
	got := f.took()
	slices.Sort(got)
	if !slices.Equal(got, []string{"hold 1", "hold 2"}) {
		t.Fatalf("%q", got)
	}
}
