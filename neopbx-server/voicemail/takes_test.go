package voicemail

import (
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A take rings the person's own phone, records after the tone and waits
// for the account that asked; it changes nothing a caller hears (#234).
func TestATakeByPhoneWaitsForTheAccountThatAsked(t *testing.T) {
	h := newHarness(t)
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{AnswerAfter: 2 * time.Second})
	take, err := h.svc.RequestTake(h.ctx, 7, bob.id)
	if err != nil || take.State != TakeRinging || take.CallID == "" {
		t.Fatalf("the take: %+v, %v", take, err)
	}
	h.advance(2 * time.Second)
	h.advance(3 * time.Second)
	if now, _, _ := h.svc.TakeOf(7); now.State != TakeRecording || !h.ast.Did("record neopbx-take-"+take.CallID) {
		t.Fatalf("not recording: %+v %v", now, h.ast.Actions())
	}
	h.advance(takeLimit)
	h.until("the take", func() bool {
		now, wav, ok := h.svc.TakeOf(7)
		return ok && now.ID == take.ID && now.State == TakeReady && wavComplete(wav)
	})
	h.until("the clean-up in Asterisk", func() bool { return h.rec.wasDeleted("neopbx-take-" + take.CallID) })
	if _, _, ok := h.svc.TakeOf(8); ok {
		t.Error("another account reads the take")
	}
	if len(h.audits) != 0 {
		t.Errorf("a take changed something: %+v", h.audits)
	}
}

// Nobody picks up, or no phone is there: no take is left ready.
func TestATakeNobodyAnswersIsNoRecording(t *testing.T) {
	h := newHarness(t)
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	if _, err := h.svc.RequestTake(h.ctx, 7, bob.id); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Minute)
	if now, wav, _ := h.svc.TakeOf(7); now.State == TakeReady || wav != nil {
		t.Errorf("a take without a person: %+v", now)
	}
	if _, err := h.svc.RequestTake(h.ctx, 8, 9999); err == nil {
		t.Error("a take without an extension")
	}
	if _, _, ok := h.svc.TakeOf(8); ok {
		t.Error("the refused take stays")
	}
	for id := range int64(maxTakes) {
		h.svc.takes[100+id] = &take{timer: time.NewTimer(time.Hour)}
	}
	if _, err := h.svc.RequestTake(h.ctx, 9, bob.id); !errors.Is(err, ErrTooManyTakes) {
		t.Errorf("one take more than the server holds: %v", err)
	}
}
