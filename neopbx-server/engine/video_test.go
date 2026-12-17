package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// videoDevice adds a web device of u that may carry video.
func (h *harness) videoDevice(u Extension, id string, b fake.Behaviour) *fake.Phone {
	h.dir.AddDevice(Device{ID: id, ExtensionID: u.ID, Name: id, Video: true})
	return h.ast.AddPhone(EndpointPrefix+id, asterisk.Party{Name: u.Name, Number: u.Number}, b)
}

// liveVideo reads Video of the only live call.
func liveVideo(t *testing.T, h *harness) bool {
	t.Helper()
	calls, err := h.eng.Calls(context.Background())
	if err != nil || len(calls) != 1 {
		t.Fatalf("live calls %+v, %v", calls, err)
	}
	return calls[0].Video
}

// A call may carry video only while it talks between two web devices that
// may (#396): not while it rings, not on hold, and no more once it moves
// to a desk phone, where the web caller drops to audio and the call goes
// on.
func TestACallCarriesVideoOnlyBetweenTwoWebDevices(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice Example")
	bob := h.user("bob", "202", "Bob Example")
	carol := h.user("carol", "203", "Carol Example")
	a1 := h.videoDevice(alice, "a1", fake.Behaviour{})
	h.videoDevice(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	h.device(carol, "c1", fake.Behaviour{AnswerAfter: time.Second})
	ctx := context.Background()

	a1.Dial("202")
	h.settle()
	if liveVideo(t, h) {
		t.Error("a ringing call carries video")
	}
	h.advance(time.Second)
	if !liveVideo(t, h) {
		t.Fatal("a talking call between two web devices carries no video")
	}
	if err := h.eng.Hold(ctx, "c1", "alice"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if liveVideo(t, h) {
		t.Error("a call on hold carries video")
	}
	if err := h.eng.Resume(ctx, "c1", "alice"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !liveVideo(t, h) {
		t.Error("the resumed call carries no video")
	}

	if err := h.eng.Transfer(ctx, "c1", "bob", "203"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	calls, _ := h.eng.Calls(ctx)
	if len(calls) != 1 || calls[0].State != CallTalking {
		t.Fatalf("after the transfer to the desk phone: %+v", calls)
	}
	if calls[0].Video {
		t.Error("a call with a desk phone carries video")
	}
	a1.HangUp()
	h.settle()
	h.assertClean()
}

// A device that may not (a desk phone, or a web device of a department
// with video calls off) gives an audio call only.
func TestACallWithADeviceWithoutVideoCarriesNone(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice Example")
	bob := h.user("bob", "202", "Bob Example")
	a1 := h.videoDevice(alice, "a1", fake.Behaviour{})
	h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(time.Second)
	if liveVideo(t, h) {
		t.Error("a call to a device without video carries video")
	}
	a1.HangUp()
	h.settle()
	h.assertClean()
}
