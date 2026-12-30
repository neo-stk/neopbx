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
	"github.com/neodeskapp/neopbx/neopbx-server/meetings/fakesfu"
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

// A caller this server has no call of, as one of an older server's, is muted in
// the SFU; when that fails, no recording starts.
func TestACallerOfAnOlderServerIsMutedInTheRoom(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	p := &Participant{Name: "+493023125017", Role: RoleParticipant, Via: ViaPhone, State: StateAdmitted}
	if err := insertParticipant(h.ctx, h.db, m, p, "", h.now); err != nil {
		t.Fatal(err)
	}
	if err := setInRoom(h.ctx, h.db, m.id, p.id, true); err != nil {
		t.Fatal(err)
	}
	room := RoomName(m.id, m.session)
	h.world.sfu.Join(room, fakesfu.Participant{Identity: IdentityPrefix + p.ID, Tracks: []fakesfu.Track{{SID: "TR_1", Source: SourceMicrophone}}})
	h.world.sfu.SetDown(true)
	if _, err := h.svc.StartRecording(h.ctx, m, actor(anna), "Anna"); !errors.Is(err, ErrCallersUntold) {
		t.Fatalf("a caller the SFU did not mute: %v", err)
	}
	h.world.sfu.SetDown(false)
	h.record(anna, m)
	if !slices.ContainsFunc(h.world.sfu.Room(room), func(p fakesfu.Participant) bool { return len(p.Tracks) == 1 && p.Tracks[0].Muted }) {
		t.Error("the caller is in the recording")
	}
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
	if next.Meeting != 7 || next.Participant != "12" || next.Department != 3 || next.Heard["a"] != "4" || !next.Muted["b"] || !next.resumed {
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
	h.bob.Transfer("203")
	h.until("eve rings", func() bool { h.advance(time.Second); return eve.Ringing() })
	eve.Answer()
	h.settle()
	if eve.Muted() != asterisk.DirectionIn || h.notices() != 2 {
		t.Fatalf("eve is heard before she was told: muted %q, %d notices", eve.Muted(), h.notices())
	}
	h.advance(3 * time.Second)
	if eve.Muted() != "" || !h.sfu.TalksTo(eve) {
		t.Errorf("after the notice: muted %q, in the room %v", eve.Muted(), h.sfu.TalksTo(eve))
	}
}
