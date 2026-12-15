package recording

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// stopHolder is an Asterisk that does not answer a stop until released,
// as one that hangs.
type stopHolder struct {
	stopFailer
	hold    chan struct{}
	waiting sync.WaitGroup
}

func (s *stopHolder) StopRecording(ctx context.Context, name string) error {
	if s.hold != nil {
		s.waiting.Done()
		<-s.hold
	}
	return s.stopFailer.StopRecording(ctx, name)
}

// holdStops makes the next n stops wait for release, which the test's
// end calls too.
func (s *stopHolder) holdStops(t *testing.T, n int) (release func()) {
	s.hold = make(chan struct{})
	s.waiting.Add(n)
	var once sync.Once
	release = func() { once.Do(func() { close(s.hold) }) }
	t.Cleanup(release)
	return release
}

// bothRules record every ordinary call and every emergency call, each by
// a rule of its own.
func bothRules() []Rule {
	return []Rule{
		serverRule(ModeAlways),
		serverRule(ModeAlways, func(r *Rule) { r.ID, r.Name, r.Direction = "2", "Emergency", DirectionEmergency }),
	}
}

// An attended transfer or a merge that brings an emergency call together
// with a call whose recording cannot be stopped goes ahead, both ways
// round: the caller of the recorded call reaches the emergency service,
// and a colleague is brought into an emergency call (P138a). The recorded
// call is an emergency call from then on.
func TestAJoinWithAnEmergencyCallGoesAheadWhileARecordingCannotBeStopped(t *testing.T) {
	for _, way := range []string{"caller to the service", "colleague into the emergency call"} {
		for _, op := range []string{"join", "merge", "phone"} {
			if op == "phone" && way != "caller to the service" {
				continue
			}
			t.Run(way+"/"+op, func(t *testing.T) {
				s := &stopFailer{}
				h := newEngineHarness(t, bothRules(), withEmergency(t, s), func(set *Settings) { set.Stereo = false })
				a := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
				b := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
				service := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
				// The extension that joins is b (caller to the service) or a
				// (colleague into the emergency call); the recorded call
				// without emergency is c1 in the first case, c2 in the
				// second.
				ext, joiner, other := "2", b, a
				if way == "caller to the service" {
					a.Dial("202")
					h.advance(5 * time.Second)
					b.Hold()
					b.Dial(emergencyNumber)
				} else {
					ext, joiner, other = "1", a, b
					a.Dial(emergencyNumber)
					h.advance(5 * time.Second)
					a.Hold()
					a.Dial("202")
				}
				h.advance(5 * time.Second)
				s.failAll()
				var err error
				switch op {
				case "join":
					err = h.eng.JoinCalls(t.Context(), "c1", "c2", ext)
				case "merge":
					err = h.eng.Merge(t.Context(), "c1", "c2", ext)
				case "phone":
					if !joiner.AttendedTransfer() {
						t.Fatal("no attended transfer")
					}
				}
				h.advance(3 * time.Second)
				if err != nil || !service.TalksTo(other) {
					t.Fatalf("%s: not with the emergency service: %v", way, err)
				}
				if played(h, "sound:recording.not_stopped") {
					t.Error("the emergency call heard that the recording could not be stopped")
				}
				if rec, _ := h.journal.Get("c1"); !rec.Emergency {
					t.Error("the call that now talks with the emergency service is no emergency call")
				}
				s.fail = nil
				service.HangUp()
				a.HangUp()
				b.HangUp()
				h.advance(40 * time.Second)
				h.assertClean()
			})
		}
	}
}

// An emergency transfer never waits for a stop: it goes out while
// Asterisk has not answered the stop yet, and the file ends where the stop
// was asked for. An ordinary transfer waits for the answer, but the engine
// goes on with every other request meanwhile (P138a).
func TestATransferDoesNotHoldUpTheEngineWhileAStopIsOut(t *testing.T) {
	for _, to := range []string{"emergency", "colleague"} {
		t.Run(to, func(t *testing.T) {
			s := &stopHolder{}
			emergency := withEmergency(t, &s.stopFailer)
			h := newEngineHarness(t, bothRules(), func(cfg *engine.Config) {
				emergency(cfg)
				cfg.Asterisk = s
			}, func(set *Settings) { set.Stereo = false })
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			colleague := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Hour})
			service := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Hour})
			caller.Dial("202")
			h.advance(5 * time.Second)
			asked := h.clk.Now()
			release := s.holdStops(t, 1)
			number := "203"
			if to == "emergency" {
				number = emergencyNumber
			}
			done := make(chan error, 1)
			go func() { done <- h.eng.Transfer(context.Background(), "c1", "2", number) }()
			s.waiting.Wait()
			// The stop is out and not answered: the engine still answers.
			served := make(chan struct{})
			go func() {
				_, _ = h.eng.Calls(context.Background())
				close(served)
			}()
			select {
			case <-served:
			case <-time.After(time.Second):
				t.Fatal("the engine waits for the stop")
			}
			if to == "emergency" {
				select {
				case err := <-done:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("the emergency transfer waits for the stop")
				}
				if service.Calls() != 1 {
					t.Fatal("the emergency service is not called while the stop is out")
				}
			} else {
				select {
				case err := <-done:
					t.Fatalf("the transfer went ahead before the stop was answered: %v", err)
				case <-time.After(100 * time.Millisecond):
				}
				if colleague.Calls() != 0 {
					t.Fatal("the colleague rings while the recording may still run")
				}
			}
			h.clk.Set(asked.Add(2 * time.Second))
			release()
			if to != "emergency" {
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			}
			h.settle()
			if to == "emergency" && !service.Ringing() || to != "emergency" && !colleague.Ringing() {
				t.Fatal("the transfer did not go out")
			}
			caller.HangUp()
			h.advance(40 * time.Second)
			rows := h.recordings()
			if len(rows) == 0 || rows[0].State != StateReady {
				t.Fatalf("recordings %+v", rows)
			}
			if d := rows[0].DurationMS; d != 4000 {
				t.Errorf("the file lasts %d ms, not up to the moment the stop was asked for (4000 ms)", d)
			}
			h.assertClean()
		})
	}
}

// After a stop Asterisk refused, pressing the toggle code again or
// stopping through the API asks for the stop again: no second recording
// starts and the API never says the call is not recorded (P138a).
func TestAStopThatFailedIsAskedAgainByTheNextStop(t *testing.T) {
	for _, by := range []string{"code", "api"} {
		t.Run(by, func(t *testing.T) {
			s := &stopFailer{}
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, s.install, func(set *Settings) { set.Stereo = false })
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial("202")
			h.advance(5 * time.Second)
			s.failAll()
			agent.SendDTMF("*1")
			h.advance(2 * time.Second)
			name := s.names[0]
			if !played(h, "sound:recording.not_stopped") || s.stops[name] != 2 {
				t.Fatalf("the failed stop was not told or not tried twice: %d", s.stops[name])
			}
			if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStart, "2", 0); !errors.Is(err, ErrStopFailed) {
				t.Errorf("a start next to the stuck recording answers %v", err)
			}
			s.fail = nil
			if by == "code" {
				agent.SendDTMF("*1")
				h.advance(2 * time.Second)
			} else if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStop, "2", 0); err != nil {
				t.Fatalf("the second stop answers %v", err)
			}
			if len(s.names) != 1 || s.stops[name] != 3 {
				t.Fatalf("not asked to stop again: recordings %v, stops %d", s.names, s.stops[name])
			}
			if !played(h, "sound:recording.stopped") || played(h, "sound:recording.started") {
				t.Error("the call did not hear that the recording stopped")
			}
			if st, _ := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "2"); st.Recording {
				t.Errorf("state %+v", st)
			}
			caller.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// The moment a stop was asked for goes to the database at once: a server
// that restarts while Asterisk still writes the track cuts the file there.
func TestARestartCutsTheFileWhereTheStopWasAskedFor(t *testing.T) {
	s := &stopFailer{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, s.install, func(set *Settings) { set.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.advance(5 * time.Second)
	s.failAll()
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStop, "", 7); !errors.Is(err, ErrStopFailed) {
		t.Fatalf("%v", err)
	}
	h.advance(20 * time.Second)
	id := h.segments("c1", "recording")[0].RecordingID
	// The server stops here: the call ends on Asterisk, which keeps the
	// whole track, and a new server process starts on the same database.
	s.fail = nil
	caller.HangUp()
	ctx := context.Background()
	for range 3 {
		// Only the engine runs on: the old service handles nothing more.
		if err := h.eng.Sync(ctx); err != nil {
			t.Fatal(err)
		}
		h.clk.Set(h.clk.Now().Add(time.Second))
	}
	s2, err := New(Options{Store: h.db, MediaDir: h.media, Secret: testSecret, Now: h.clk.Now,
		Notice: func(key, objection string) ([]string, error) { return []string{"sound:" + key}, nil },
		Logger: slog.New(slog.NewTextHandler(testLog{t}, nil))})
	if err != nil {
		t.Fatal(err)
	}
	s2.Sync(ctx)
	s2.SetPort(h.ast)
	s2.recover(ctx)
	for _, r := range h.recordings() {
		if r.ID == id && (r.State != StateReady || r.DurationMS != 4000) {
			t.Errorf("after the restart the file is %s and lasts %d ms, not the 4000 ms up to the stop", r.State, r.DurationMS)
		}
	}
}

// A refused attended transfer to a consultation that still rings leaves
// both calls as they were (P138a).
func TestARefusedTransferKeepsARingingConsultation(t *testing.T) {
	s := &stopFailer{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, s.install, func(set *Settings) { set.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	target := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Hour})
	caller.Dial("202")
	h.advance(5 * time.Second)
	agent.Hold()
	agent.Dial("203")
	h.advance(2 * time.Second)
	if !target.Ringing() {
		t.Fatal("the consultation does not ring")
	}
	s.failAll()
	err := h.eng.JoinCalls(t.Context(), "c1", "c2", "2")
	h.advance(time.Second)
	if !errors.Is(err, engine.ErrRecordingNotStopped) {
		t.Fatalf("got %v", err)
	}
	if c2, _ := h.journal.Get("c2"); !c2.EndedAt.IsZero() || !target.Ringing() {
		t.Errorf("the refused transfer ended the ringing consultation: %s", c2.Outcome)
	}
	s.fail = nil
	caller.HangUp()
	agent.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}

// A recording whose stop failed blocks a transfer only while it runs: the
// next transfer asks Asterisk again and goes ahead once the stop works, or
// once Asterisk reported the recording finished by itself.
func TestAStuckRecordingBlocksATransferOnlyWhileItRuns(t *testing.T) {
	for _, how := range []string{"the stop works again", "the recording finished"} {
		t.Run(how, func(t *testing.T) {
			s := &stopFailer{}
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, s.install, func(set *Settings) { set.Stereo = false })
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			target := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Hour})
			caller.Dial("202")
			h.advance(5 * time.Second)
			s.failAll()
			if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStop, "2", 0); !errors.Is(err, ErrStopFailed) {
				t.Fatalf("the stop answers %v", err)
			}
			if err := h.eng.Transfer(t.Context(), "c1", "2", "203"); !errors.Is(err, engine.ErrRecordingNotStopped) {
				t.Fatalf("the first transfer answers %v", err)
			}
			h.advance(time.Second)
			name := s.names[0]
			if how == "the stop works again" {
				s.fail = nil
			} else if err := s.Port.StopRecording(t.Context(), name); err != nil {
				// Asterisk ends the recording by itself; stops still fail.
				t.Fatal(err)
			}
			h.settle()
			if err := h.eng.Transfer(t.Context(), "c1", "2", "203"); err != nil {
				t.Fatalf("the transfer is still refused: %v", err)
			}
			h.advance(time.Second)
			if !target.Ringing() {
				t.Fatal("the transfer did not go out")
			}
			s.fail = nil
			caller.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// A blind transfer to an emergency number makes an emergency call: it is
// recorded by the rule for emergency calls only, as one dialled directly
// (P138a).
func TestATransferToAnEmergencyNumberIsAnEmergencyCall(t *testing.T) {
	for _, rules := range []string{"ordinary only", "both"} {
		t.Run(rules, func(t *testing.T) {
			s := &stopFailer{}
			list := []Rule{serverRule(ModeAlways)}
			if rules == "both" {
				list = bothRules()
			}
			h := newEngineHarness(t, list, withEmergency(t, s), func(set *Settings) { set.Stereo = false })
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			service := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial("202")
			h.advance(5 * time.Second)
			if err := h.eng.Transfer(t.Context(), "c1", "2", emergencyNumber); err != nil {
				t.Fatal(err)
			}
			h.advance(5 * time.Second)
			if rec, _ := h.journal.Get("c1"); !rec.Emergency || !caller.TalksTo(service) {
				t.Fatalf("no emergency call: %v", rec.Emergency)
			}
			caller.HangUp()
			h.advance(40 * time.Second)
			rows := h.recordings()
			want := 1
			if rules == "both" {
				want = 2
			}
			if len(rows) != want {
				t.Fatalf("%d recordings, want %d: %+v", len(rows), want, rows)
			}
			if rules == "both" && (!rows[1].Emergency && !rows[0].Emergency) {
				t.Errorf("the emergency part is not recorded as an emergency call: %+v", rows)
			}
			h.assertClean()
		})
	}
}

// A recording the parties paused stays paused when someone leaves the
// conference: nothing runs until someone resumes it, and then the people
// on the call are recorded again (P138a).
func TestAPausedRecordingStaysPausedWhenAPartyLeaves(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(set *Settings) { set.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	third := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.advance(5 * time.Second)
	agent.Hold()
	agent.Dial("203")
	h.advance(3 * time.Second)
	if err := h.eng.Merge(t.Context(), "c1", "c2", "2"); err != nil {
		t.Fatal(err)
	}
	agent.Resume()
	h.advance(3 * time.Second)
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionPause, "2", 0); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	records := h.ast.Count("record npr-")
	third.HangUp()
	h.advance(3 * time.Second)
	if st, _ := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "2"); !st.Recording || !st.Paused {
		t.Errorf("after the party left the recording is not paused: %+v", st)
	}
	if n := h.ast.Count("record npr-"); n != records {
		t.Fatalf("a recording started while paused: %v", h.ast.Actions())
	}
	agent.SendDTMF("*2")
	h.advance(2 * time.Second)
	if st, _ := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "2"); !st.Recording || st.Paused || h.ast.Count("record npr-") != records+1 {
		t.Errorf("the resume did not record the two who are left: %+v", st)
	}
	caller.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}
