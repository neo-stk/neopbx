package meetings

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// steps are the commands since the first n that put a channel into a bridge or
// mute it, in their order.
func (h *dialHarness) steps(n int) (out []string) {
	for _, a := range h.ast.Actions()[n:] {
		f := strings.Fields(a)
		switch f[0] {
		case "bridge-add":
			out = append(out, "join "+f[2])
		case "mute":
			out = append(out, "mute "+f[1])
		}
	}
	return out
}

// reached has LiveKit say that the callers are in their rooms.
func (h *dialHarness) reached() {
	h.t.Helper()
	if _, err := h.db.Exec(h.ctx, `UPDATE meeting_participants SET in_room = 1 WHERE state = 'admitted'`); err != nil {
		h.t.Fatal(err)
	}
}

// Whoever is called from a meeting, or dials in, is muted before the room is
// put together with them for the first time.
func TestTheFirstAnswerReachesTheRoomOnlyOnceItMay(t *testing.T) {
	check := func(t *testing.T, steps []string) {
		t.Helper()
		muted := slices.IndexFunc(steps, func(s string) bool { return strings.HasPrefix(s, "mute ") })
		if muted < 0 {
			t.Fatalf("nobody was muted: %v", steps)
		}
		person := strings.TrimPrefix(steps[muted], "mute ")
		if joined := slices.Index(steps, "join "+person); joined < muted {
			t.Errorf("heard before they were muted: %v", steps)
		}
	}
	t.Run("called", func(t *testing.T) {
		h := newDialHarness(t)
		anna, m := h.live()
		h.record(anna, m)
		if _, err := h.svc.DialOut(h.ctx, m, actor(anna), anna.AccountID, "202"); err != nil {
			t.Fatal(err)
		}
		h.until("bob rings", func() bool { h.advance(time.Second); return h.bob.Ringing() })
		before := len(h.ast.Actions())
		h.bob.Answer()
		h.until("the notice", func() bool { return h.notices() == 1 })
		check(t, h.steps(before))
	})
	t.Run("dialled in", func(t *testing.T) {
		h := newDialHarness(t)
		_, m := h.live()
		h.inRoom(m)
		check(t, h.steps(0))
	})
}

// A notice that plays as two calls join ends there, and whoever did not hear it
// to the end hears it anew at once.
func TestANoticePlaysAnewWhenTwoCallsJoin(t *testing.T) {
	h := newDialHarness(t, func(c *engine.Config, _ *engine.Routing) {
		dir := c.Directory.(*engine.MemoryDirectory)
		dir.AddExtension(engine.Extension{ID: "eve", Number: "203", Name: "Eve", DepartmentID: "1"})
		dir.AddDevice(engine.Device{ID: "e1", ExtensionID: "eve"})
	})
	eve := h.ast.AddPhone("dev-e1", asterisk.Party{Name: "Eve", Number: "203"}, fake.Behaviour{AnswerAfter: time.Second})
	anna, m := h.live()
	h.bobIn(anna, m)
	h.bob.Hold()
	h.settle()
	h.bob.Dial("203")
	h.until("bob talks to eve", func() bool { h.advance(time.Second); return h.bob.TalksTo(eve) })
	calls, _ := h.eng.Calls(h.ctx)
	meeting, other := calls[0].ID, calls[1].ID
	// The notice plays to bob as he joins the two
	h.inCall(func(c *engine.Call, r *roomCall) {
		r.Recording, r.known = "rec", true
		if !r.play(c, people(c)[0]) {
			t.Error("no notice plays")
		}
	})
	notices := h.notices()
	if err := h.eng.Merge(h.ctx, other, meeting, "bob"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if n := h.notices() - notices; n != 1 {
		t.Errorf("%d notices began as the calls joined, want one", n)
	}
	if !slices.ContainsFunc(h.ast.Actions(), func(a string) bool { return strings.HasPrefix(a, "stop-playback ") }) {
		t.Error("the notice in the call that ended plays on")
	}
}

// The notice stops as the emergency service joins.
func TestAPlayingNoticeStopsForAnEmergency(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.bobIn(anna, m)
	h.record(anna, m)
	h.settle()
	if h.notices() != 1 {
		t.Fatal("no notice plays")
	}
	before := len(h.ast.Actions())
	h.inCall(func(c *engine.Call, r *roomCall) {
		r.BeforePartyChange(c, engine.PartyChange{Emergency: true})
		r.next(c)
	})
	if !slices.ContainsFunc(h.ast.Actions()[before:], func(a string) bool { return strings.HasPrefix(a, "stop-playback ") }) {
		t.Errorf("the notice plays on: %v", h.ast.Actions()[before:])
	}
}

// A recording that a call learns of only by asking, as after a takeover from
// another server, ends when the emergency service is in the call.
func TestARecordingEndsOnceAnEmergencyCallLearnsOfIt(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.bobIn(anna, m)
	meeting, emergency := h.bobDials112()
	if err := h.eng.Merge(h.ctx, meeting, emergency, "bob"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if _, err := h.db.Insert(h.ctx, `INSERT INTO meeting_recordings (meeting_id, department_id, session, egress_id, state, started_at) VALUES (?, ?, ?, 'EG_9', 'recording', ?)`,
		m.id, m.department, m.session, "2026-12-06T09:00:00Z"); err != nil {
		t.Fatal(err)
	}
	h.svc.recordingChanged(m.id)
	if why := h.recordingEnds(m); why != ErrorUntold {
		t.Errorf("it ended with %q", why)
	}
	if left := h.mutes(); len(left) != 0 {
		t.Errorf("muted: %v", left)
	}
}

// A help line that joins gives back what the notice had muted.
func TestAHelpLineInAMeetingIsLeftAlone(t *testing.T) {
	h := newDialHarness(t, func(_ *engine.Config, r *engine.Routing) {
		r.Outbound = []engine.OutboundRule{{ID: "1", TrunkIDs: []string{"1"}}}
	})
	anna, m := h.live()
	h.bobIn(anna, m)
	h.record(anna, m)
	h.settle()
	if len(h.mutes()) == 0 {
		t.Fatal("nobody is muted, so nothing is given back")
	}
	h.trunk.SetNumber("+49116123", fake.Behaviour{AnswerAfter: time.Second})
	h.bob.Hold()
	h.settle()
	h.bob.Dial("116123")
	h.until("the help line answers", func() bool { h.advance(time.Second); return h.bob.TalksTo(h.trunk) })
	calls, _ := h.eng.Calls(h.ctx)
	if len(calls) != 2 {
		t.Fatalf("%d calls", len(calls))
	}
	if err := h.eng.Merge(h.ctx, calls[0].ID, calls[1].ID, "bob"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.reached()
	if left := h.mutes(); len(left) != 0 {
		t.Errorf("still muted: %v", left)
	}
	if why := h.recordingEnds(m); why != ErrorUntold {
		t.Errorf("the recording ended with %q", why)
	}
	h.ended(1)
	if _, err := h.svc.StartRecording(h.ctx, m, actor(anna), "Anna"); !errors.Is(err, ErrCallersUntold) {
		t.Errorf("a recording with a help line in the room: %v", err)
	}
}

// What the egress did not take the first time is asked for again.
func TestEndingARecordingNobodyWasToldOfIsTriedAgain(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	rec := h.record(anna, m)
	if _, err := h.db.Exec(h.ctx, `UPDATE meeting_recordings SET state = 'recording', ended_at = ?, error = ? WHERE id = ?`, "2026-12-06T09:00:30Z", ErrorUntold, rec.id); err != nil {
		t.Fatal(err)
	}
	stops := len(h.world.sfu.Calls("StopEgress"))
	if err := h.svc.WatchRunning(h.ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(h.world.sfu.Calls("StopEgress")); got != stops+1 {
		t.Errorf("the egress was asked %d times more", got-stops)
	}
}

// Two meetings in one call: neither is recorded, nobody is muted for it, and
// no recording of either starts.
func TestTwoRoomsInOneCallAreNotRecorded(t *testing.T) {
	h := newDialHarness(t)
	anna, first := h.live()
	second := h.instant(anna, Input{})
	if _, err := h.join(second, "Anna", &anna, ""); err != nil {
		t.Fatal(err)
	}
	second, _ = Get(h.ctx, h.db, second.id)
	h.bobIn(anna, first)
	h.bob.Hold()
	h.settle()
	if _, err := h.svc.DialOut(h.ctx, second, actor(anna), anna.AccountID, "202"); err != nil {
		t.Fatal(err)
	}
	h.until("bob rings again", func() bool { h.advance(time.Second); return h.bob.Ringing() })
	h.bob.Answer()
	h.settle()
	calls, _ := h.eng.Calls(h.ctx)
	if len(calls) != 2 {
		t.Fatalf("%d calls", len(calls))
	}
	for _, m := range []*Meeting{first, second} {
		h.record(anna, m)
	}
	h.settle()
	if err := h.eng.Merge(h.ctx, calls[0].ID, calls[1].ID, "bob"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	for _, m := range []*Meeting{first, second} {
		if why := h.recordingEnds(m); why != ErrorUntold {
			t.Errorf("a recording ended with %q", why)
		}
	}
	if left := h.mutes(); len(left) != 0 {
		t.Errorf("still muted: %v", left)
	}
	h.ended(1)
	h.ended(2)
	h.reached()
	for _, m := range []*Meeting{first, second} {
		if _, err := h.svc.StartRecording(h.ctx, m, actor(anna), "Anna"); !errors.Is(err, ErrCallersUntold) {
			t.Errorf("a recording with another meeting in the room: %v", err)
		}
	}
}

// A server that crashed between muting somebody and noting it leaves nobody
// silent: the next one unmutes whoever may be heard, whatever its list says.
func TestNobodyStaysSilentAfterACrash(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.bobIn(anna, m)
	// As the server before left them, without a word in its snapshot
	mute := func() {
		t.Helper()
		ways := map[asterisk.ChannelID]asterisk.Direction{}
		h.inCall(func(c *engine.Call, _ *roomCall) {
			for _, l := range c.Parties() {
				ways[l.Channel] = asterisk.DirectionIn
				if l.ToEndpoint() {
					ways[l.Channel] = asterisk.DirectionOut
				}
			}
		})
		if len(ways) != 2 {
			t.Fatalf("legs %v", ways)
		}
		for id, way := range ways {
			if err := h.ast.Mute(h.ctx, id, way); err != nil {
				t.Fatal(err)
			}
		}
		if h.sfu.TalksTo(h.bob) {
			t.Fatal("nobody is silent, so nothing is given back")
		}
	}
	mute()
	h.restart()
	h.until("bob and the room to hear each other", func() bool { return h.sfu.TalksTo(h.bob) && h.bob.TalksTo(h.sfu) })

	// The next server knows the meeting, so whoever was not told of a recording
	// stays muted until they were
	h.record(anna, m)
	h.settle()
	if h.bob.Muted() != asterisk.DirectionIn {
		t.Fatalf("bob is heard in the recording before he was told: muted %q", h.bob.Muted())
	}
	before := len(h.ast.Actions())
	h.restart()
	h.until("bob to be heard after the notice", func() bool { h.advance(time.Second); return h.notices() >= 2 && h.sfu.TalksTo(h.bob) })
	since := h.ast.Actions()[before:]
	told := slices.IndexFunc(since, func(a string) bool { return strings.HasPrefix(a, "play ") })
	heard := slices.IndexFunc(since, func(a string) bool { return strings.HasPrefix(a, "unmute ") && strings.HasSuffix(a, " in") })
	if told < 0 || heard < told {
		t.Errorf("bob was heard at step %d and told at %d", heard, told)
	}
}

// A call the next server takes over that leads into no room is none of ours.
func TestACallWithoutARoomIsLeftAloneAfterATakeover(t *testing.T) {
	h := newDialHarness(t, func(c *engine.Config, _ *engine.Routing) {
		dir := c.Directory.(*engine.MemoryDirectory)
		dir.AddExtension(engine.Extension{ID: "eve", Number: "203", Name: "Eve", DepartmentID: "1"})
		dir.AddDevice(engine.Device{ID: "e1", ExtensionID: "eve"})
	})
	eve := h.ast.AddPhone("dev-e1", asterisk.Party{Name: "Eve", Number: "203"}, fake.Behaviour{AnswerAfter: time.Second})
	h.bob.Dial("203")
	h.until("bob talks to eve", func() bool { h.advance(time.Second); return h.bob.TalksTo(eve) })
	before := len(h.ast.Actions())
	h.restart()
	if !h.bob.TalksTo(eve) {
		t.Fatal("the call was not taken over")
	}
	for _, a := range h.ast.Actions()[before:] {
		if strings.Contains(a, "mute ") {
			t.Errorf("done to it: %s", a)
		}
	}
}

// Nobody in an emergency call is muted, also not as somebody answers in it for
// the first time.
func TestTheFirstAnswerInAnEmergencyCallIsNotMuted(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.bobIn(anna, m)
	meeting, emergency := h.bobDials112()
	if err := h.eng.Merge(h.ctx, meeting, emergency, "bob"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	before := len(h.ast.Actions())
	h.inCall(func(c *engine.Call, r *roomCall) {
		if !c.Record().Emergency {
			t.Fatal("no emergency call")
		}
		r.known, r.Muted = false, nil
		for _, l := range c.Parties() {
			r.beforeAnswer(c, l)
		}
	})
	if got := h.touched(before); len(got) != 0 {
		t.Errorf("done to the emergency call: %v", got)
	}
}
