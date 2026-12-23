package voicemail

import (
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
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

// A person records one thing at a time: asking again ends the call of the
// earlier take, whether it rings or records.
func TestAnotherTakeEndsTheEarlierCall(t *testing.T) {
	h := newHarness(t)
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	first, err := h.svc.RequestTake(h.ctx, 7, bob.id)
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.svc.RequestTake(h.ctx, 7, bob.id)
	if err != nil {
		t.Fatal(err)
	}
	live, err := h.eng.Calls(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range live {
		if c.ID == first.CallID {
			t.Error("the earlier call still rings")
		}
	}
	if now, _, ok := h.svc.TakeOf(7); !ok || now.ID != second.ID || now.State != TakeRinging {
		t.Errorf("the take is %+v, want the second", now)
	}
}

// Cancel ends the call, whether the phone rings or records, and keeps
// nothing of it (#2802).
func TestCancellingATakeEndsItsCall(t *testing.T) {
	for _, answered := range []bool{false, true} {
		h := newHarness(t)
		var phone fake.Behaviour
		if answered {
			phone.AnswerAfter = 2 * time.Second
		}
		bob, _ := h.extension("202", "Bob Example", "b1", phone)
		first, err := h.svc.RequestTake(h.ctx, 7, bob.id)
		if err != nil {
			t.Fatal(err)
		}
		h.advance(2 * time.Second)
		h.advance(3 * time.Second)
		want := TakeRinging
		if answered {
			want = TakeRecording
		}
		if now, _, _ := h.svc.TakeOf(7); now.State != want {
			t.Fatalf("the take is %+v, want %s", now, want)
		}
		if h.svc.CancelTake(h.ctx, 8) {
			t.Error("another account has a take to cancel")
		}
		if !h.svc.CancelTake(h.ctx, 7) {
			t.Error("no take to cancel")
		}
		live, err := h.eng.Calls(h.ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range live {
			if c.ID == first.CallID {
				t.Errorf("answered %v: the call goes on after the cancel", answered)
			}
		}
		if _, _, ok := h.svc.TakeOf(7); ok {
			t.Error("the cancelled take stays")
		}
		if answered {
			h.until("the clean-up in Asterisk", func() bool { return h.rec.wasDeleted(takePrefix + first.CallID) })
		}
	}
}

// What people recorded by phone while the server stopped is nobody's any
// more: its file goes, also one Asterisk writes a moment later. The take
// that records now, and a caller's message, stay (#2802).
func TestARestartLeavesNoRecordingByPhoneInAsterisksFolder(t *testing.T) {
	h := newHarness(t)
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{AnswerAfter: 2 * time.Second})
	take, err := h.svc.RequestTake(h.ctx, 7, bob.id)
	if err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	h.advance(3 * time.Second)
	now := takePrefix + take.CallID
	if !h.ast.Did("record " + now) {
		t.Fatal("not recording")
	}
	h.rec.mu.Lock()
	h.rec.stored = []string{now, "neopbx-take-old", "neopbx-vmg-old-1", "neopbx-vm-old-1", "neopbx-rec-old"}
	h.rec.mu.Unlock()
	h.svc.Observe(asterisk.ConnectionRestored{})
	h.svc.removeLeftovers(h.ctx)
	for name, gone := range map[string]bool{now: false, "neopbx-take-old": true, "neopbx-vmg-old-1": true, "neopbx-vm-old-1": false, "neopbx-rec-old": false} {
		if h.rec.wasDeleted(name) != gone {
			t.Errorf("%s removed: %v, want %v", name, !gone, gone)
		}
	}
	h.rec.mu.Lock()
	h.rec.stored = []string{"neopbx-take-late"}
	h.rec.mu.Unlock()
	h.svc.removeLeftovers(h.ctx)
	if h.rec.wasDeleted("neopbx-take-late") {
		t.Error("the folder is read again at once")
	}
	h.advance(leftoversAgain)
	h.svc.removeLeftovers(h.ctx)
	if !h.rec.wasDeleted("neopbx-take-late") {
		t.Error("the file written after the restart stays")
	}
}
