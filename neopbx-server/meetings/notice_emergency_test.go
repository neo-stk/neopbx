package meetings

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// mutes are the channels Asterisk has muted now, each with its direction, but
// for those that hung up.
func (h *dialHarness) mutes() (out []string) {
	for _, a := range h.ast.Actions() {
		if m, ok := strings.CutPrefix(a, "mute "); ok && !slices.Contains(out, m) {
			out = append(out, m)
		}
		if m, ok := strings.CutPrefix(a, "unmute "); ok {
			out = slices.DeleteFunc(out, func(x string) bool { return x == m })
		}
		if m, ok := strings.CutPrefix(a, "hangup "); ok {
			id, _, _ := strings.Cut(m, " ")
			out = slices.DeleteFunc(out, func(x string) bool { return strings.HasPrefix(x, id+" ") })
		}
	}
	return out
}

// touched are the commands since the first n that mute somebody, play them
// something or end their call.
func (h *dialHarness) touched(n int) []string {
	return slices.DeleteFunc(slices.Clone(h.ast.Actions()[n:]), func(a string) bool {
		return !strings.HasPrefix(a, "mute ") && !strings.HasPrefix(a, "play ") && !strings.HasPrefix(a, "hangup ")
	})
}

// recordingEnds waits until the meeting's last recording ended and says why.
func (h *dialHarness) recordingEnds(m *Meeting) string {
	h.t.Helper()
	why := ""
	h.until("the recording to end", func() bool {
		list, err := Recordings(h.ctx, h.db, m.id)
		if err != nil {
			h.t.Fatal(err)
		}
		if len(list) == 0 || list[0].EndedAt.IsZero() {
			return false
		}
		why = list[0].Error
		return true
	})
	return why
}

// bobIn has bob in the meeting by phone, called from it.
func (h *dialHarness) bobIn(who Viewer, m *Meeting) {
	h.t.Helper()
	if _, err := h.svc.DialOut(h.ctx, m, actor(who), who.AccountID, "202"); err != nil {
		h.t.Fatal(err)
	}
	h.until("bob rings", func() bool { h.advance(time.Second); return h.bob.Ringing() })
	h.bob.Answer()
	h.until("the room hears bob", func() bool { return h.sfu.TalksTo(h.bob) })
}

// bobDials112 has bob, in the meeting, reach the emergency service beside it.
func (h *dialHarness) bobDials112() (meeting, emergency string) {
	h.t.Helper()
	h.trunk.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.bob.Hold()
	h.settle()
	h.bob.Dial("112")
	h.until("the emergency service answers", func() bool { h.advance(time.Second); return h.bob.TalksTo(h.trunk) })
	calls, err := h.eng.Calls(h.ctx)
	if err != nil || len(calls) != 2 {
		h.t.Fatalf("%d calls, %v", len(calls), err)
	}
	if calls[0].Emergency {
		calls[0], calls[1] = calls[1], calls[0]
	}
	return calls[0].ID, calls[1].ID
}

// Somebody in a recorded meeting joins the emergency service to it. Nothing is
// done to that call: the recording ends, and what the notice had muted is given
// back.
func TestAnEmergencyCallJoinedToAMeetingIsLeftAlone(t *testing.T) {
	for name, meetingStays := range map[string]bool{"into the meeting's call": true, "into the emergency call": false} {
		t.Run(name, func(t *testing.T) {
			h := newDialHarness(t)
			anna, m := h.live()
			h.bobIn(anna, m)
			meeting, emergency := h.bobDials112()
			// Bob has the meeting on hold, so he does not hear the notice and is
			// muted for the recording as the two are joined
			h.record(anna, m)
			h.settle()
			if len(h.mutes()) == 0 {
				t.Fatal("nobody is muted, so nothing is given back")
			}
			before := len(h.ast.Actions())
			stays, goes := meeting, emergency
			if !meetingStays {
				stays, goes = emergency, meeting
			}
			if err := h.eng.Merge(h.ctx, stays, goes, "bob"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if left := h.mutes(); len(left) != 0 {
				t.Errorf("still muted: %v", left)
			}
			if why := h.recordingEnds(m); why != ErrorUntold {
				t.Errorf("the recording ended with %q", why)
			}
			h.bob.Resume()
			h.advance(2 * time.Minute)
			if got := h.touched(before); len(got) > 1 { // bob's second channel goes with the merge
				t.Errorf("done to the emergency call: %v", got)
			}
			if !h.trunk.TalksTo(h.bob) || !h.trunk.TalksTo(h.sfu) {
				t.Error("the three do not talk")
			}
			h.ended(1)
			if _, err := h.svc.StartRecording(h.ctx, m, actor(anna), "Anna"); err != ErrCallersUntold {
				t.Errorf("a recording while the emergency service is in the room: %v", err)
			}
		})
	}
}

// Somebody in a recorded meeting hands their call on to the emergency service,
// in the middle of the notice.
func TestAMeetingHandedOnToTheEmergencyServiceIsLeftAlone(t *testing.T) {
	h := newDialHarness(t)
	anna, m := h.live()
	h.bobIn(anna, m)
	h.record(anna, m)
	h.settle()
	if h.notices() != 1 || len(h.mutes()) != 1 {
		t.Fatalf("no notice plays: %d, muted %v", h.notices(), h.mutes())
	}
	h.trunk.SetNumber("112", fake.Behaviour{AnswerAfter: 2 * time.Second})
	before := len(h.ast.Actions())
	if !h.bob.Transfer("112") {
		t.Fatal("bob does not hand the call on")
	}
	h.until("the emergency service in the room", func() bool { h.advance(time.Second); return h.trunk.TalksTo(h.sfu) })
	if why := h.recordingEnds(m); why != ErrorUntold {
		t.Errorf("the recording ended with %q", why)
	}
	h.advance(2 * time.Minute)
	if got := slices.DeleteFunc(h.touched(before), func(a string) bool { return strings.HasPrefix(a, "hangup ") }); len(got) != 0 {
		t.Errorf("done to the emergency call: %v", got)
	}
	if !h.trunk.TalksTo(h.sfu) {
		t.Error("the emergency service is not in the room any more")
	}
}

// The room goes on in the call of somebody who talked to a colleague first, and
// the notice goes with it: the colleague hears it too.
func TestTheNoticeGoesWithTheRoomIntoAnotherCall(t *testing.T) {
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
	h.record(anna, m)
	h.settle()
	notices := h.notices()
	if err := h.eng.Merge(h.ctx, other, meeting, "bob"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.sfu.TalksTo(eve) || eve.Muted() != asterisk.DirectionIn {
		t.Fatalf("eve is heard in the recording before she was told: muted %q", eve.Muted())
	}
	h.until("eve to be heard", func() bool { h.advance(time.Second); return h.sfu.TalksTo(eve) && h.sfu.TalksTo(h.bob) })
	if n := h.notices() - notices; n != 2 {
		t.Errorf("the notice played %d times, to bob and eve", n)
	}
	h.ended(1)
	h.record(anna, m)
	h.settle()
	if eve.Muted() != asterisk.DirectionIn {
		t.Error("the next recording does not reach the call the room is in now")
	}
}
