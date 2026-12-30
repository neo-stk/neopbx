package meetings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// notices counts how often the notice played.
func (h *dialHarness) notices() (n int) {
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "play ") && strings.Contains(a, fmt.Sprintf("/t/%d", int(dialTones[PromptRecorded]))) {
			n++
		}
	}
	return n
}

// live makes a meeting anna is in, so it can be recorded.
func (h *dialHarness) live() (Viewer, *Meeting) {
	h.t.Helper()
	anna := h.person("anna", h.dept, "user")
	m := h.instant(anna, Input{})
	if _, err := h.join(m, "Anna", &anna, ""); err != nil {
		h.t.Fatal(err)
	}
	m, _ = Get(h.ctx, h.db, m.id)
	return anna, m
}

// inRoom dials in and waits until the caller talks in the room.
func (h *dialHarness) inRoom(m *Meeting) {
	h.t.Helper()
	h.call()
	h.trunk.SendDTMF(m.Number + "#")
	h.until("the caller in the room", func() bool { h.advance(time.Second); return h.trunk.TalksTo(h.sfu) })
	h.until("the caller to be heard", func() bool { return h.trunk.Muted() == "" })
}

func (h *dialHarness) record(who Viewer, m *Meeting) *Recording {
	h.t.Helper()
	r, err := h.svc.StartRecording(h.ctx, m, actor(who), "Anna")
	if err != nil {
		h.t.Fatal(err)
	}
	return r
}

// ended has the egress say that a recording's file is whole.
func (h *dialHarness) ended(n int) {
	h.t.Helper()
	if err := h.svc.HandleEvent(h.ctx, &Event{Event: "egress_ended", EgressInfo: &EgressInfo{EgressID: fmt.Sprintf("EG_%d", n), Status: "EGRESS_COMPLETE"}}); err != nil {
		h.t.Fatal(err)
	}
}

// A recording that starts takes a caller's sound only once they heard that it
// runs: they are muted before the egress is asked, and speak after the notice.
func TestACallerIsMutedUntilTheyHeardThatARecordingBegan(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.inRoom(m)
	if h.notices() != 0 {
		t.Fatal("a caller of a meeting that is not recorded heard that it is")
	}
	muted := asterisk.Direction("")
	h.world.sfu.OnEgress = func() { muted = h.trunk.Muted() }
	h.record(anna, m)
	if muted != asterisk.DirectionIn {
		t.Fatal("the egress was asked while the caller could be heard")
	}
	h.settle()
	if h.notices() != 1 || h.trunk.Muted() != asterisk.DirectionIn {
		t.Fatalf("while the notice plays: %d notices, muted %q", h.notices(), h.trunk.Muted())
	}
	h.advance(3 * time.Second)
	if h.trunk.Muted() != "" {
		t.Fatal("the caller stays muted after the notice")
	}
	h.ended(1)
	h.record(anna, m)
	h.advance(3 * time.Second)
	if h.notices() != 2 || h.trunk.Muted() != "" {
		t.Errorf("a second recording: %d notices, muted %q", h.notices(), h.trunk.Muted())
	}
}

// A caller who comes in while a recording runs hears so before they are in the
// room.
func TestACallerHearsThatTheMeetingIsRecordedBeforeTheyAreInIt(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.record(anna, m)
	h.call()
	h.trunk.SendDTMF(m.Number + "#")
	h.until("the notice", func() bool { h.advance(time.Second); return h.notices() == 1 })
	if len(h.sfu.Dials()) != 0 {
		t.Fatal("the room was dialled before the notice ended")
	}
	h.until("the caller in the room", func() bool { h.advance(time.Second); return h.trunk.TalksTo(h.sfu) })
	h.until("the caller to be heard", func() bool { return h.trunk.Muted() == "" })
	h.advance(5 * time.Second)
	if h.notices() != 1 {
		t.Errorf("the notice played %d times", h.notices())
	}
}

// Somebody called from the meeting hears it once they answer.
func TestSomebodyCalledFromARecordedMeetingHearsItAsTheyAnswer(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.record(anna, m)
	if _, err := h.svc.DialOut(h.ctx, m, actor(anna), anna.AccountID, "202"); err != nil {
		t.Fatal(err)
	}
	h.until("bob rings", func() bool { h.advance(time.Second); return h.bob.Ringing() })
	h.bob.Answer()
	h.settle()
	if h.bob.Muted() != asterisk.DirectionIn {
		t.Fatal("bob is heard before he was told")
	}
	h.until("the notice", func() bool { return h.notices() == 1 })
	h.advance(3 * time.Second)
	if h.bob.Muted() != "" || !h.sfu.TalksTo(h.bob) {
		t.Errorf("after the notice bob is muted %q", h.bob.Muted())
	}
}

// Whoever has the call on hold hears nothing: they stay muted, the organisers
// see it, and the notice plays again as they come back.
func TestACallerOnHoldStaysMutedUntilTheyHeardTheNotice(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.inRoom(m)
	unheard := func() bool {
		ps, err := Participants(h.ctx, h.db, m)
		if err != nil {
			t.Fatal(err)
		}
		h.svc.MarkUnheard(ps)
		return slices.ContainsFunc(ps, func(p *Participant) bool { return p.RecordingUnheard })
	}
	h.record(anna, m)
	h.settle()
	h.trunk.Hold()
	h.advance(5 * time.Second)
	if h.trunk.Muted() != asterisk.DirectionIn || !unheard() {
		t.Fatalf("on hold during the notice: muted %q, shown to the organisers %v", h.trunk.Muted(), unheard())
	}
	h.trunk.Resume()
	h.settle()
	if h.notices() != 2 {
		t.Fatalf("%d notices after they came back", h.notices())
	}
	h.advance(3 * time.Second)
	if h.trunk.Muted() != "" || unheard() {
		t.Errorf("after the notice: muted %q, shown as muted %v", h.trunk.Muted(), unheard())
	}
}

// A hold from the app or the web reaches no phone, so Asterisk reports none:
// what plays to the phone meanwhile counts for nothing either.
func TestANoticeDuringAHoldFromTheAppIsNotHeard(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.bobIn(anna, m)
	h.record(anna, m)
	h.settle()
	calls, _ := h.eng.Calls(h.ctx)
	if h.notices() != 1 || len(calls) != 1 {
		t.Fatalf("%d notices, %d calls", h.notices(), len(calls))
	}
	if err := h.eng.Hold(h.ctx, calls[0].ID, "bob"); err != nil {
		t.Fatal(err)
	}
	h.advance(5 * time.Second)
	if h.bob.Muted() != asterisk.DirectionIn {
		t.Fatalf("on hold during the notice: muted %q", h.bob.Muted())
	}
	if err := h.eng.Resume(h.ctx, calls[0].ID, "bob"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.bob.Muted() != asterisk.DirectionIn || h.notices() != 2 {
		t.Fatalf("back in the call: muted %q, %d notices", h.bob.Muted(), h.notices())
	}
	h.until("bob to be heard", func() bool { h.advance(time.Second); return h.bob.Muted() == "" })
}

// A notice no sound pack has: the caller stays muted for as long as the
// recording runs, and speaks again after it.
func TestACallerWhoCannotBeToldIsNotInTheRecording(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.inRoom(m)
	tone := dialTones[PromptRecorded]
	delete(dialTones, PromptRecorded)
	defer func() { dialTones[PromptRecorded] = tone }()
	h.record(anna, m)
	h.advance(10 * time.Second)
	if h.trunk.Muted() != asterisk.DirectionIn {
		t.Fatal("a caller nobody could tell is in the recording")
	}
	h.ended(1)
	h.until("the caller to be heard again", func() bool { return h.trunk.Muted() == "" })
}

// muteless is an Asterisk that does not carry out a mute.
type muteless struct {
	asterisk.Port
	on atomic.Bool
}

func (p *muteless) Mute(ctx context.Context, id asterisk.ChannelID, dir asterisk.Direction) error {
	if p.on.Load() {
		return errors.New("no answer")
	}
	return p.Port.Mute(ctx, id, dir)
}

// Without the mute nothing keeps a caller out of the recording, so none starts.
func TestNoRecordingStartsWhileACallerCannotBeMuted(t *testing.T) {
	port := &muteless{}
	h := newDialHarness(t, func(c *engine.Config, _ *engine.Routing) { port.Port, c.Asterisk = c.Asterisk, port })
	anna, m := h.live()
	h.inRoom(m)
	port.on.Store(true)
	if _, err := h.svc.StartRecording(h.ctx, m, actor(anna), "Anna"); !errors.Is(err, ErrCallersUntold) {
		t.Fatalf("a recording with a caller who could not be muted: %v", err)
	}
	if n := len(h.world.sfu.Calls("StartRoomCompositeEgress")); n != 0 {
		t.Fatal("the egress was asked all the same")
	}
	if !h.trunk.TalksTo(h.sfu) {
		t.Fatal("the refused recording ended the caller's call")
	}
	port.on.Store(false)
	h.record(anna, m)
	h.advance(3 * time.Second)
	if h.notices() != 1 || h.trunk.Muted() != "" {
		t.Errorf("the next try: %d notices, muted %q", h.notices(), h.trunk.Muted())
	}
}

// A caller this server has no call of, as one of an older server's: nobody can
// tell them, so no recording starts while they are in the room, and nothing is
// done to them there that nobody would take back.
func TestNoRecordingStartsWithACallerOfAnOlderServer(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	p := &Participant{Name: "+493023125017", Role: RoleParticipant, Via: ViaPhone, State: StateAdmitted}
	if err := insertParticipant(h.ctx, h.db, m, p, "", h.now); err != nil {
		t.Fatal(err)
	}
	if err := setInRoom(h.ctx, h.db, m.id, p.id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.StartRecording(h.ctx, m, actor(anna), "Anna"); !errors.Is(err, ErrCallersUntold) {
		t.Fatalf("with a caller nobody can tell: %v", err)
	}
	if n := len(h.world.sfu.Calls("MutePublishedTrack")); n != 0 {
		t.Errorf("%d mutes in the room", n)
	}
	if err := setInRoom(h.ctx, h.db, m.id, p.id, false); err != nil {
		t.Fatal(err)
	}
	h.record(anna, m)
}

// What a call says of itself goes to the next server and back.
func TestTheNextServerKnowsWhoHeardTheNotice(t *testing.T) {
	d := &DialIn{}
	r := d.room(&Meeting{id: 7, department: 3}, "12", nil)
	r.Recording, r.Heard, r.Muted = "4", map[asterisk.ChannelID]string{"a": "4"}, map[asterisk.ChannelID]bool{"b": true}
	state, ok := r.TakeoverSnapshot(nil)
	if !ok {
		t.Fatal("no snapshot")
	}
	next := &roomCall{d: d}
	next.Resume(nil, state)
	if next.Meeting != 7 || next.Participant != "12" || next.Department != 3 || next.Heard["a"] != "4" || !next.Muted["b"] || !next.known {
		t.Errorf("%+v", next)
	}
	if _, ok := (&roomCall{d: d}).TakeoverSnapshot(nil); ok {
		t.Error("a call without a meeting has a snapshot")
	}
	other := &roomCall{d: d}
	other.Resume(nil, json.RawMessage(`[]`))
	if other.Meeting != 0 {
		t.Error("a broken snapshot was taken")
	}
}

// Somebody in a recorded meeting hands their call on: the next person hears it
// too before they are heard.
func TestThePersonACallIsHandedOnToHearsTheNotice(t *testing.T) {
	h := newDialHarness(t, func(c *engine.Config, _ *engine.Routing) {
		dir := c.Directory.(*engine.MemoryDirectory)
		dir.AddExtension(engine.Extension{ID: "eve", Number: "203", Name: "Eve", DepartmentID: "1"})
		dir.AddDevice(engine.Device{ID: "e1", ExtensionID: "eve"})
	})
	eve := h.ast.AddPhone("dev-e1", asterisk.Party{Name: "Eve", Number: "203"}, fake.Behaviour{})
	anna, m := h.live()
	h.record(anna, m)
	if _, err := h.svc.DialOut(h.ctx, m, actor(anna), anna.AccountID, "202"); err != nil {
		t.Fatal(err)
	}
	h.until("bob rings", func() bool { h.advance(time.Second); return h.bob.Ringing() })
	h.bob.Answer()
	h.until("bob to be heard", func() bool { h.advance(time.Second); return h.notices() == 1 && h.bob.Muted() == "" })
	before := len(h.ast.Actions())
	h.bob.Transfer("203")
	h.until("eve rings", func() bool { h.advance(time.Second); return eve.Ringing() })
	eve.Answer()
	h.settle()
	if eve.Muted() != asterisk.DirectionIn || h.notices() != 2 {
		t.Fatalf("eve is heard before she was told: muted %q, %d notices", eve.Muted(), h.notices())
	}
	// Also not between joining the call and being muted: the room is closed first
	var joins, order []string
	for _, a := range h.ast.Actions()[before:] {
		switch f := strings.Fields(a); {
		case f[0] == "bridge-add":
			joins = append(joins, f[2])
			order = append(order, "join "+f[2])
		case f[0] == "mute" || f[0] == "unmute":
			order = append(order, f[0]+" "+f[2])
		}
	}
	if len(joins) == 0 {
		t.Fatal("eve did not join the call")
	}
	if want := []string{"mute out", "join " + joins[len(joins)-1], "mute in", "unmute out"}; !slices.Equal(order, want) {
		t.Errorf("eve joined like this: %v, want %v", order, want)
	}
	h.advance(3 * time.Second)
	if eve.Muted() != "" || !h.sfu.TalksTo(eve) {
		t.Errorf("after the notice: muted %q, in the room %v", eve.Muted(), h.sfu.TalksTo(eve))
	}
}

// Nobody is heard in the room before it is known whether a recording runs.
func TestNobodyIsHeardBeforeItIsKnownWhetherARecordingRuns(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	answer := make(chan struct{})
	h.svc.running = func(ctx context.Context, meeting int64) (string, error) {
		<-answer
		return h.svc.recordingNow(ctx, meeting)
	}
	if _, err := h.svc.DialOut(h.ctx, m, actor(anna), anna.AccountID, "202"); err != nil {
		t.Fatal(err)
	}
	h.until("bob rings", func() bool { h.advance(time.Second); return h.bob.Ringing() })
	h.bob.Answer()
	h.advance(5 * time.Second)
	if h.bob.Muted() != asterisk.DirectionIn {
		t.Error("bob is heard although nobody knows yet whether he is recorded")
	}
	close(answer)
	h.until("bob to be heard", func() bool { return h.bob.Muted() == "" })
}

// An answer that was read before a recording began and arrives after it does
// not undo the start.
func TestALateAnswerDoesNotUndoAStart(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.bobIn(anna, m)
	asked, answer := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	h.svc.running = func(ctx context.Context, meeting int64) (string, error) {
		rec, err := h.svc.recordingNow(ctx, meeting)
		if first.CompareAndSwap(false, true) {
			close(asked)
			<-answer
		}
		return rec, err
	}
	h.svc.recordingChanged(m.id)
	<-asked
	h.record(anna, m)
	h.settle()
	close(answer)
	time.Sleep(20 * time.Millisecond)
	h.settle()
	if h.bob.Muted() != asterisk.DirectionIn {
		t.Error("an old answer lets bob speak in the recording before he was told")
	}
}

// A store that does not say whether a recording runs counts as one that does.
func TestAnUnreadableStoreCountsAsRecorded(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.svc.running = func(context.Context, int64) (string, error) { return "", errors.New("no database") }
	if _, err := h.svc.DialOut(h.ctx, m, actor(anna), anna.AccountID, "202"); err != nil {
		t.Fatal(err)
	}
	h.until("bob rings", func() bool { h.advance(time.Second); return h.bob.Ringing() })
	h.bob.Answer()
	h.until("the notice", func() bool { return h.notices() == 1 })
	if h.bob.Muted() != asterisk.DirectionIn {
		t.Error("bob is heard without knowing")
	}
}

// Asterisk mutes nobody any more while a recording runs: the caller keeps their
// call, and the recording ends.
func TestTheRecordingEndsWhenACallerCannotBeMuted(t *testing.T) {
	port := &muteless{}
	h := newDialHarness(t, func(c *engine.Config, _ *engine.Routing) { port.Port, c.Asterisk = c.Asterisk, port })
	anna, m := h.live()
	h.record(anna, m)
	port.on.Store(true)
	if _, err := h.svc.DialOut(h.ctx, m, actor(anna), anna.AccountID, "202"); err != nil {
		t.Fatal(err)
	}
	h.until("bob rings", func() bool { h.advance(time.Second); return h.bob.Ringing() })
	h.bob.Answer()
	if why := h.recordingEnds(m); why != ErrorUntold {
		t.Errorf("the recording ended with %q", why)
	}
	h.advance(5 * time.Second)
	if h.bob.Calls() != 1 {
		t.Error("bob lost his call to the recorder")
	}
	if why, err := RecordingProblem(h.ctx, h.db, m); err != nil || why != ErrorUntold {
		t.Errorf("the organiser reads %q, %v", why, err)
	}
}

// inCall runs fn on the companion of the meeting's call in the engine's loop.
func (h *dialHarness) inCall(fn func(c *engine.Call, r *roomCall)) {
	h.t.Helper()
	calls, err := h.eng.Calls(h.ctx)
	if err != nil || len(calls) == 0 {
		h.t.Fatalf("%d calls, %v", len(calls), err)
	}
	if err := h.eng.WithCall(h.ctx, calls[0].ID, func(c *engine.Call) error {
		fn(c, c.Companion("meeting").(*roomCall))
		return nil
	}); err != nil {
		h.t.Fatal(err)
	}
}

// A notice that Asterisk could not play has not been heard, and after three
// tries the caller stays muted, as the organisers see.
func TestAFailedNoticeIsNotHeardAndPlaysThreeTimes(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.bobIn(anna, m)
	h.record(anna, m)
	for try := 1; try <= noticeTries+1; try++ {
		if n := h.notices(); n != min(try, noticeTries) {
			t.Fatalf("%d notices after %d that failed", n, try-1)
		}
		h.inCall(func(c *engine.Call, r *roomCall) {
			r.Event(c, nil, asterisk.PlaybackFinished{Playback: asterisk.Playback{ID: r.playing, State: asterisk.PlaybackFailed}})
		})
	}
	if h.bob.Muted() != asterisk.DirectionIn {
		t.Error("bob is heard although the notice never played")
	}
	list, _ := Participants(h.ctx, h.db, m)
	h.svc.MarkUnheard(list)
	if !slices.ContainsFunc(list, func(p *Participant) bool { return p.RecordingUnheard }) {
		t.Error("the organisers do not see it")
	}
}

// The egress takes no recording: the callers, muted for it already, speak again.
func TestAFailedStartIsToldToTheCalls(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.bobIn(anna, m)
	before := len(h.ast.Actions())
	h.world.sfu.SetDown(true)
	if _, err := h.svc.StartRecording(h.ctx, m, actor(anna), "Anna"); err == nil {
		t.Fatal("a recording without an egress")
	}
	h.world.sfu.SetDown(false)
	if len(h.touched(before)) == 0 {
		t.Error("bob was not muted for the start")
	}
	h.until("bob to be heard again", func() bool { return h.bob.Muted() == "" })
}

// A notice whose end Asterisk never reports is over after noticeWait: the look
// every minute plays it again.
func TestANoticeWithoutAnEndPlaysAgain(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.bobIn(anna, m)
	h.record(anna, m)
	h.inCall(func(_ *engine.Call, r *roomCall) { r.playing = "lost" })
	watch := func() {
		t.Helper()
		if err := h.svc.WatchRunning(h.ctx); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
		h.settle()
	}
	h.advance(noticeWait - time.Second)
	watch()
	if n := h.notices(); n != 1 {
		t.Fatalf("%d notices while the first may still play", n)
	}
	h.advance(2 * time.Second)
	watch()
	h.until("the notice again", func() bool { return h.notices() == 2 })
	if h.bob.Muted() != asterisk.DirectionIn {
		t.Error("bob is heard although no notice came to its end")
	}
}

// Somebody muted for the recording who is in the meeting's call no more, but in
// another one, is heard there.
func TestSomebodyWhoLeftTheMeetingIsUnmuted(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.bobIn(anna, m)
	h.record(anna, m)
	calls, err := h.eng.Calls(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	h.call() // the trunk, in a call of its own
	both, err := h.eng.Calls(h.ctx)
	if err != nil || len(both) != 2 {
		t.Fatalf("%d calls, %v", len(both), err)
	}
	other := both[0].ID
	if other == calls[0].ID {
		other = both[1].ID
	}
	var id asterisk.ChannelID
	if err := h.eng.WithCall(h.ctx, other, func(c *engine.Call) error { id = c.Caller().Channel; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := h.eng.WithCall(h.ctx, calls[0].ID, func(c *engine.Call) error {
		c.Companion("meeting").(*roomCall).Muted[id] = true
		return h.ast.Mute(h.ctx, id, asterisk.DirectionIn)
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(3 * time.Second)
	if h.trunk.Muted() != "" {
		t.Error("who left stays muted")
	}
}
