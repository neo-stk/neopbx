package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// An emergency call marks its channels, so no orphan clean-up ends them,
// and a restarted engine adopts it with its emergency flag (rule of
// #2016).
func TestAnEmergencyCallIsMarkedAndAdoptedAcrossARestart(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.settle()
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("the emergency call does not talk: %v", h.ast.Leftovers())
	}
	app, err := h.ast.Application(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(app.Channels) != 2 {
		t.Fatalf("channels %v", app.Channels)
	}
	for _, id := range app.Channels {
		want := "c1:caller"
		if strings.HasPrefix(string(id), "c1-") {
			want = "c1:callee"
		}
		if v, _ := h.ast.Variable(context.Background(), id, EmergencyVar); v != want {
			t.Errorf("channel %s of the emergency call carries %s=%q, want %q", id, EmergencyVar, v, want)
		}
	}

	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(5 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("the emergency call did not survive the restart: %v", h.ast.Leftovers())
	}
	live := h.liveCalls()
	if len(live) != 1 || !live[0].Emergency || live[0].State != CallTalking {
		t.Fatalf("live calls %+v", live)
	}
	h.a1.HangUp()
	h.settle()
	rec, ok := h.journal.Get(live[0].ID)
	if !ok || !rec.Emergency || rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCaller {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// ringingEmergencyRestart dials 112 on carrier A, which answers after
// answerAfter, and restarts the engine while the line rings.
func ringingEmergencyRestart(t *testing.T, answerAfter time.Duration) *routingHarness {
	t.Helper()
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: answerAfter})
	h.a1.Dial("112")
	h.settle()
	h.advance(2 * time.Second)
	if h.a1.TalksTo(h.carrierA) || h.carrierA.Calls() != 1 {
		t.Fatalf("the line does not ring: %v", h.ast.Leftovers())
	}
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	return h
}

// An emergency call whose line still rings at the restart is taken over
// and connects when the line answers: it is never left stuck (rule of
// #2016).
func TestAnEmergencyCallThatRingsAtARestartConnectsWhenTheLineAnswers(t *testing.T) {
	h := ringingEmergencyRestart(t, 20*time.Second)
	h.advance(emergencyPairWait + time.Second)
	if h.a1.Calls() != 1 || h.carrierA.Calls() != 1 {
		t.Fatalf("the ringing emergency call was ended: %v", h.ast.Leftovers())
	}
	live := h.liveCalls()
	if len(live) != 1 || !live[0].Emergency || live[0].State != CallRinging {
		t.Fatalf("live calls %+v", live)
	}
	h.advance(10 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("caller and emergency service do not talk after the answer: %v", h.ast.Leftovers())
	}
	h.carrierA.HangUp()
	h.settle()
	rec, ok := h.journal.Get(live[0].ID)
	if !ok || !rec.Emergency || rec.Outcome != OutcomeAnswered || rec.AnsweredAt.IsZero() {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// The caller can give up on such a call: the line leg ends with it.
func TestTheCallerEndsAnEmergencyCallThatRangAtARestart(t *testing.T) {
	h := ringingEmergencyRestart(t, time.Minute)
	h.advance(time.Second)
	h.a1.HangUp()
	h.settle()
	if h.carrierA.Calls() != 0 {
		t.Fatalf("the line still rings after the caller hung up: %v", h.ast.Leftovers())
	}
	h.assertClean()
}

// The snapshot does not grow with the call: a call held and resumed 50
// times keeps a small one, and after a restart its record still has every
// hold, read back from the journal (#2016).
func TestTheSnapshotStaysSmallAndTheHistoryComesFromTheJournal(t *testing.T) {
	historyComesFromTheJournal(t, func(j *MemoryJournal) Journal { return j })
}

// newCallsJournal says of no call at once what it did so far, as of one that was
// up for longer than a day.
type newCallsJournal struct{ *MemoryJournal }

func (newCallsJournal) OpenHistories(context.Context) (map[string]CallHistory, error) {
	return map[string]CallHistory{}, nil
}

// A call that is not among those the journal gives back at once is asked for by
// itself (#3595).
func TestTheHistoryOfALongCallIsReadByItself(t *testing.T) {
	historyComesFromTheJournal(t, func(j *MemoryJournal) Journal { return newCallsJournal{j} })
}

func historyComesFromTheJournal(t *testing.T, journal func(*MemoryJournal) Journal) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	s.cfg.Journal = journal(s.journal)
	s.a1.Dial("202")
	s.advance(time.Second)
	app, err := s.ast.Application(context.Background())
	if err != nil || len(app.Channels) != 2 {
		t.Fatalf("channels %v %v", app.Channels, err)
	}
	size := func() int {
		v, _ := s.ast.GlobalVariable(context.Background(), SnapshotVar(app.Channels[0]))
		return len(v)
	}
	first := size()
	for range 50 {
		s.a1.Hold()
		s.advance(time.Second)
		s.a1.Resume()
		s.advance(time.Second)
	}
	if n := size(); n == 0 || n > first+200 {
		t.Fatalf("the snapshot grew from %d to %d bytes", first, n)
	}
	before, _ := s.journal.Get("c1")

	s.stopEngine()
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
	s.advance(3 * time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatalf("the call did not survive the restart: %v", s.ast.Leftovers())
	}
	s.a1.HangUp()
	s.settle()
	rec, _ := s.journal.Get("c1")
	if len(rec.Segments) < len(before.Segments) || len(before.Segments) < 50 {
		t.Fatalf("the record lost its history: %d segments before the restart, %d at the end", len(before.Segments), len(rec.Segments))
	}
	for i, seg := range before.Segments[:len(before.Segments)-1] {
		if rec.Segments[i].Kind != seg.Kind || !rec.Segments[i].StartedAt.Equal(seg.StartedAt) {
			t.Fatalf("segment %d is %+v, was %+v", i, rec.Segments[i], seg)
		}
	}
	s.assertClean()
}

// A call a phone holds when the server restarts shows as held after the
// adoption (#2016).
func TestAPhoneHoldShowsAfterARestart(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(time.Second)
	s.a1.Hold()
	s.settle()
	s.stopEngine()
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
	s.advance(3 * time.Second)
	if live := s.liveCalls(); len(live) != 1 || !live[0].Held {
		t.Fatalf("the held call shows as %+v", live)
	}
	s.a1.Resume()
	s.settle()
	if live := s.liveCalls(); len(live) != 1 || live[0].Held {
		t.Fatalf("the resumed call shows as %+v", live)
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// A snapshot that names another device than the channel's endpoint is not
// adopted: the call is cleared as an orphan (#2016).
func TestASnapshotThatNamesAnotherDeviceIsNotAdopted(t *testing.T) {
	s := talkThenRestart(t, func(s *twoUsers, chans []asterisk.ChannelID) {
		for _, id := range chans {
			v, _ := s.ast.GlobalVariable(context.Background(), SnapshotVar(id))
			if !strings.Contains(v, `"device":"b1"`) {
				t.Fatalf("snapshot %s", v)
			}
			if err := s.ast.SetGlobalVariable(context.Background(), SnapshotVar(id), strings.ReplaceAll(v, `"device":"b1"`, `"device":"b2"`)); err != nil {
				t.Fatal(err)
			}
		}
	})
	s.advance(3 * time.Second)
	if s.a1.Calls() != 0 || s.b1.Calls() != 0 {
		t.Fatalf("a call whose snapshot names another device was adopted: %v", s.ast.Leftovers())
	}
	s.assertClean()
}

// A snapshot write that fails clears the snapshot on both channels, so a
// restart never adopts an old one, and the next save writes it again
// (#2016).
func TestAFailedSnapshotWriteClearsItAndTheNextSaveWritesAgain(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.CommandTimeout = 50 * time.Millisecond })
	s := &twoUsers{harness: h}
	s.alice = h.user("alice", "201", "Alice Example")
	s.bob = h.user("bob", "202", "Bob Example")
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	s.b2 = h.device(s.bob, "b2", fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("call does not talk")
	}
	// The phone's hold changes the snapshot; its write fails.
	h.ast.Stall("set global variable", 1)
	s.a1.Hold()
	s.settle()
	app, err := h.ast.Application(context.Background())
	if err != nil || len(app.Channels) != 2 {
		t.Fatalf("channels %v %v", app.Channels, err)
	}
	snapshots := func() (n int) {
		for _, id := range app.Channels {
			if v, _ := h.ast.GlobalVariable(context.Background(), SnapshotVar(id)); v != "" {
				n++
			}
		}
		return n
	}
	if n := snapshots(); n != 0 {
		t.Fatalf("%d channels keep a snapshot after a failed write", n)
	}
	s.a1.Resume()
	s.settle()
	if n := snapshots(); n != 2 {
		t.Fatalf("%d channels have a snapshot after the next save", n)
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// ringingRestart has alice call bob, whose two devices ring, and restarts
// the engine while they ring.
func ringingRestart(t *testing.T, b1 fake.Behaviour) *twoUsers {
	t.Helper()
	s := newTwoUsers(t, b1, fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	if !s.b1.Ringing() || !s.b2.Ringing() {
		t.Fatal("bob's devices do not ring")
	}
	s.stopEngine()
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
	s.advance(3 * time.Second)
	return s
}

// A call that rings an extension's devices at a restart rings on, and the
// device that answers after it is connected; the other stops as answered
// elsewhere (#2016).
func TestACallThatRingsAtARestartIsConnectedWhenADeviceAnswers(t *testing.T) {
	s := ringingRestart(t, fake.Behaviour{AnswerAfter: 10 * time.Second})
	if !s.b1.Ringing() || !s.b2.Ringing() {
		t.Fatalf("the devices stopped ringing at the restart: %v", s.ast.Leftovers())
	}
	if live := s.liveCalls(); len(live) != 1 || live[0].State != CallRinging || live[0].ID != "c1" {
		t.Fatalf("live calls %+v", live)
	}
	s.advance(10 * time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatalf("alice does not talk to bob after his answer: %v", s.ast.Leftovers())
	}
	if s.b2.Calls() != 0 {
		t.Fatal("the other device still rings")
	}
	s.b1.HangUp()
	s.settle()
	rec := s.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "b1" {
		t.Errorf("record %+v", rec)
	}
	if l, ok := legOfDevice(rec, "b2"); !ok || l.Result != LegAnsweredElsewhere {
		t.Errorf("b2's leg %+v", l)
	}
	s.assertClean()
}

// A call that rang at a restart and that nobody answers ends when its ring
// time runs out, as before the restart (#2016).
func TestACallThatRingsAtARestartEndsWhenItsRingTimeRunsOut(t *testing.T) {
	s := ringingRestart(t, fake.Behaviour{})
	s.advance(40 * time.Second)
	if s.a1.Calls() != 0 || s.b1.Calls() != 0 || s.b2.Calls() != 0 {
		t.Fatalf("the call goes on after its ring time: %v", s.ast.Leftovers())
	}
	if rec := s.call("c1"); rec.Outcome != OutcomeNoAnswer {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

// The caller can give up on it.
func TestTheCallerEndsACallThatRangAtARestart(t *testing.T) {
	s := ringingRestart(t, fake.Behaviour{})
	s.a1.HangUp()
	s.settle()
	if s.b1.Calls() != 0 || s.b2.Calls() != 0 {
		t.Fatalf("the devices still ring: %v", s.ast.Leftovers())
	}
	if rec := s.call("c1"); rec.Outcome != OutcomeCancelled {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

func legOfDevice(rec CallRecord, device string) (LegRecord, bool) {
	for _, l := range rec.Legs {
		if l.DeviceID == device {
			return l, true
		}
	}
	return LegRecord{}, false
}

// A decline after the restart goes as without one: the other device stops
// as declined elsewhere and the call ends busy (#2016).
func TestADeclineAfterARestartEndsTheCallBusy(t *testing.T) {
	s := ringingRestart(t, fake.Behaviour{})
	s.b1.HangUp()
	s.settle()
	if s.b2.Ringing() {
		t.Fatal("b2 rings on after bob declined on b1")
	}
	s.advance(40 * time.Second)
	rec := s.call("c1")
	if rec.Outcome != OutcomeBusy {
		t.Errorf("outcome %s, want busy", rec.Outcome)
	}
	if l, ok := legOfDevice(rec, "b2"); !ok || l.Result != LegDeclinedElsewhere {
		t.Errorf("b2's leg %+v", l)
	}
	s.assertClean()
}

// Every emergency call is taken over before any other call, also one whose
// snapshot is gone and whose marked channels are paired (rule P163): the
// takeover of a call that rings comes after it (#2016).
func TestEmergencyCallsAreTakenOverBeforeOtherCalls(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a2.Dial("112")
	h.settle()
	h.advance(2 * time.Second)
	if !h.a2.TalksTo(h.carrierA) {
		t.Fatalf("the emergency call does not talk: %v", h.ast.Leftovers())
	}
	h.a1.Dial("202")
	h.settle()
	h.advance(time.Second)
	if !h.b1.Ringing() {
		t.Fatalf("bob's phone does not ring: %v", h.ast.Leftovers())
	}
	app, err := h.ast.Application(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The emergency call's snapshot is lost; its marks stay
	for _, id := range app.Channels {
		if v, _ := h.ast.Variable(context.Background(), id, EmergencyVar); v != "" {
			if err := h.ast.SetGlobalVariable(context.Background(), SnapshotVar(id), ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	// The engine lists its calls in the order it took them over
	live := h.liveCalls()
	if len(live) != 2 || !live[0].Emergency || live[0].ID != "c1" {
		t.Fatalf("calls after the restart in the order taken over: %+v; want the emergency call first", live)
	}
	if !h.a2.TalksTo(h.carrierA) || !h.b1.Ringing() {
		t.Fatalf("the calls did not survive the restart: %v", h.ast.Leftovers())
	}
	h.a2.HangUp()
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

// A snapshot write that Asterisk holds back, as it does behind a playback
// on the channel, does not hold up the engine: other work goes on while it
// waits (#2016).
func TestASlowSnapshotWriteDoesNotHoldUpTheEngine(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.CommandTimeout = 3 * time.Second })
	s := &twoUsers{harness: h}
	s.alice = h.user("alice", "201", "Alice Example")
	s.bob = h.user("bob", "202", "Bob Example")
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	s.a1.Dial("202")
	s.settle()
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("call does not talk")
	}
	// The hold changes the snapshot; Asterisk holds its write back
	h.ast.Stall("set global variable", 1)
	s.a1.Hold()
	time.Sleep(100 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	if err := h.eng.Exec(ctx, func() {}); err != nil {
		t.Fatalf("the engine was held up by the snapshot write: %v after %s", err, time.Since(start))
	}
	s.settle()
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// A clear that waits for a channel is not dropped when a newer snapshot
// for other channels comes before it goes out: each channel gets its
// latest value (#2016).
func TestAWaitingClearOfAChannelIsNotDroppedForAWriteThatDoesNotNameIt(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.CommandTimeout = time.Second })
	s := &twoUsers{harness: h}
	s.alice = h.user("alice", "201", "Alice Example")
	s.bob = h.user("bob", "202", "Bob Example")
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	s.a1.Dial("202")
	s.settle()
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("call does not talk")
	}
	var a, b asterisk.ChannelID
	h.ast.Stall("set global variable", 1)
	if err := h.eng.WithCall(context.Background(), "c1", func(c *Call) error {
		a, b = c.caller.Channel, c.parties[1].Channel
		h.eng.snaps.put(c, a, "first") // out, held back
		h.eng.snaps.next()
		h.eng.snaps.put(c, a, "") // waits: the call left the snapshot's state
		h.eng.snaps.put(c, b, "")
		h.eng.snaps.put(c, a, "second") // waits: a new state names a alone
		h.eng.snaps.next()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if v, _ := h.ast.GlobalVariable(context.Background(), SnapshotVar(a)); v != "second" {
		t.Errorf("a's snapshot %q, want the latest", v)
	}
	if v, _ := h.ast.GlobalVariable(context.Background(), SnapshotVar(b)); v != "" {
		t.Errorf("b keeps a snapshot after it was cleared: %.80s", v)
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// A talking video call between two web devices is taken over at a restart
// like an audio one and still carries video (#396): its devices come from
// the directory again, with their video flag.
func TestAVideoCallIsTakenOverAcrossARestart(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	s.dir.AddDevice(Device{ID: "a1", ExtensionID: s.alice.ID, Name: "a1", Video: true})
	s.dir.AddDevice(Device{ID: "b1", ExtensionID: s.bob.ID, Name: "b1", Video: true})
	s.a1.Dial("202")
	s.advance(time.Second)
	if live := s.liveCalls(); len(live) != 1 || !live[0].Video {
		t.Fatalf("before the restart the call shows as %+v", live)
	}
	s.stopEngine()
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
	s.advance(3 * time.Second)
	if live := s.liveCalls(); len(live) != 1 || live[0].State != CallTalking || !live[0].Video {
		t.Fatalf("after the restart the call shows as %+v", live)
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// A snapshot can be older than the last channel the former server dialled
// for the call. The adopted call numbers its new channels past it, so the
// first dial after the restart never asks Asterisk for an id a channel of
// the call still has (Asterisk refuses it) and the transfer connects.
func TestTheFirstDialAfterARestartGetsANewChannelID(t *testing.T) {
	s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: 2 * time.Second})
	s.talking()
	s.settle()
	s.stopEngine()
	app, err := s.ast.Application(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// As if bob's channel c1-1 had been dialled after the last save
	for _, id := range app.Channels {
		v, _ := s.ast.GlobalVariable(context.Background(), SnapshotVar(id))
		if !strings.Contains(v, `"seq":1,`) {
			t.Fatalf("snapshot of %s: %s", id, v)
		}
		if err := s.ast.SetGlobalVariable(context.Background(), SnapshotVar(id), strings.Replace(v, `"seq":1,`, `"seq":0,`, 1)); err != nil {
			t.Fatal(err)
		}
	}
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
	s.advance(3 * time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatalf("the call was not adopted: %v", s.ast.Leftovers())
	}
	if !s.b1.Transfer("203") {
		t.Fatal("no call to transfer")
	}
	s.settle()
	s.advance(5 * time.Second)
	if !s.a1.TalksTo(s.c1) {
		t.Fatalf("the transfer after the restart did not connect: %v", s.ast.Actions())
	}
	if n := s.ast.Count("originate c1-1 "); n != 1 {
		t.Errorf("c1-1 was asked for %d times, want once (bob's)", n)
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// An emergency call that rings at a restart: a caller who was up before it
// (a call the API made) hears the ringing tone inside the call, which stops
// when the line answers. A phone that dialled is not up and plays its own:
// nothing is sent to it.
func TestTheRingingToneOfAnEmergencyCallAfterARestart(t *testing.T) {
	for _, up := range []bool{true, false} {
		t.Run(fmt.Sprintf("caller up %v", up), func(t *testing.T) {
			h := newRoutingHarness(t)
			h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 10 * time.Second})
			if up {
				if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "112"}); err != nil {
					t.Fatal(err)
				}
				h.settle()
				h.a1.Answer()
			} else {
				h.a1.Dial("112")
			}
			h.settle()
			h.advance(2 * time.Second)
			if h.carrierA.Calls() != 1 || h.a1.TalksTo(h.carrierA) {
				t.Fatalf("the line does not ring: %v", h.ast.Leftovers())
			}
			h.restart(nil)
			if h.ast.Did("stop-ring") {
				t.Fatal("the ringing stopped at the restart")
			}
			h.advance(10 * time.Second)
			if !h.a1.TalksTo(h.carrierA) {
				t.Fatalf("the caller does not talk to the line: %v", h.ast.Leftovers())
			}
			if got := h.ast.Did("stop-ring"); got != up {
				t.Errorf("the ringing tone was stopped: %v, want %v", got, up)
			}
			h.a1.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// The former engine had connected a call whose last snapshot still says it
// rings, and the phone that answered holds it: the takeover sends no stop of
// the ringing tone, which would end the music the held caller hears (#2623).
func TestATakeoverKeepsTheMusicOfACallThatWasConnectedAndHeld(t *testing.T) {
	h := newRoutingHarness(t)
	if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "202"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.a1.Answer()
	h.advance(2 * time.Second)
	ringing := snapshots(h)
	if !h.b1.Ringing() || len(ringing) == 0 {
		t.Fatalf("bob does not ring: %v", h.ast.Leftovers())
	}
	h.b1.Answer()
	h.settle()
	h.b1.Hold()
	h.settle()
	if h.a1.Hears() != "moh" {
		t.Fatalf("alice hears %q while bob holds", h.a1.Hears())
	}
	h.restart(func() { putSnapshots(h, ringing) })
	h.advance(time.Second)
	if live := h.liveCalls(); len(live) != 1 || live[0].State != CallTalking {
		t.Fatalf("live calls %+v", live)
	}
	if got := h.a1.Hears(); got != "moh" {
		t.Errorf("alice hears %q after the restart, want the music", got)
	}
	h.b1.Resume()
	h.settle()
	if !h.a1.TalksTo(h.b1) {
		t.Errorf("alice and bob do not talk after the hold: %v", h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

// An Asterisk that is slow to end the ringing tone does not keep an
// emergency call's caller from the line: they are connected first (#2623).
func TestAnEmergencyCallIsConnectedBeforeTheRingingToneStops(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 5 * time.Second})
	if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "112"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.a1.Answer()
	h.advance(10 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("the caller does not talk to the line: %v", h.ast.Leftovers())
	}
	stop, bridged := -1, -1
	for i, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "stop-ring ") {
			stop = i
		}
		if strings.HasPrefix(a, "bridge-add ") {
			bridged = i
		}
	}
	if stop < 0 || stop < bridged {
		t.Errorf("the stop of the ringing tone is action %d, the caller's bridging %d: %v", stop, bridged, h.ast.Actions())
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}
