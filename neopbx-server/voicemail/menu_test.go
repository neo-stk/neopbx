package voicemail

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// TestTheOwnPhoneListensWithoutAPINAndTheLampGoesOut: *97 from the
// extension's own phone opens its box without the PIN (the default), says
// how many messages wait, plays the new one with its envelope, marks it
// heard, and the lamp goes out.
func TestTheOwnPhoneListensWithoutAPINAndTheLampGoesOut(t *testing.T) {
	h := newHarness(t)
	bob, b1 := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	m := h.putMessage(h.box(bob), "+493023125017", start.Add(-time.Hour), false)
	h.until("the lamp on", func() bool { n, ok := h.lamps.of(bob.id); return ok && n == [2]int{1, 0} })
	b1.Dial("*97")
	h.sync()
	if !h.played("voicemail/new_messages-one") || !h.played("voicemail/main_menu") {
		t.Fatalf("no summary and menu: %v", h.ast.Actions())
	}
	if h.played("voicemail/enter_pin") {
		t.Fatal("the own phone was asked for the PIN")
	}
	h.dtmf(b1, keyNew)
	if !h.played(strings.TrimSuffix(m.file, ".wav")) {
		t.Fatalf("the message did not play: %v", h.ast.Actions())
	}
	if !h.played("voicemail/envelope_from") || !h.played("say/digit") || !h.played("voicemail/envelope_received") {
		t.Fatalf("no envelope: %v", h.ast.Actions())
	}
	h.until("the message heard", func() bool { return h.messages(h.box(bob))[0].Heard })
	h.until("the lamp off", func() bool { n, _ := h.lamps.of(bob.id); return n == [2]int{0, 1} })
	if !h.audited("voicemail.message_updated") {
		t.Fatal("marking heard by phone wrote no audit entry")
	}
}

// TestThePINIsAskedAndALockoutFollowsWrongOnes: with skip off the own
// phone needs the PIN; wrong PINs count across calls and lock the box.
func TestThePINIsAskedAndALockoutFollowsWrongOnes(t *testing.T) {
	h := newHarness(t)
	bob, b1 := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	off := false
	h.patch(h.box(bob), Patch{SkipPINOwnDevice: &off})
	h.setPIN(h.box(bob), "4826")
	h.setSettings(func(s *Settings) { s.PINMaxFailures = 2 })
	b1.Dial("*97")
	h.sync()
	if !h.played("voicemail/enter_pin") {
		t.Fatalf("no PIN prompt: %v", h.ast.Actions())
	}
	h.dtmf(b1, "1111#")
	if !h.played("voicemail/wrong_pin") {
		t.Fatalf("a wrong PIN was not refused: %v", h.ast.Actions())
	}
	h.advance(2 * time.Second)
	h.dtmf(b1, "4826#")
	if !h.played("voicemail/main_menu") {
		t.Fatalf("the right PIN did not open the box: %v", h.ast.Actions())
	}
	b1.HangUp()
	h.sync()
	// Two wrong PINs in a row lock the box, also for the right one.
	b1.Dial("*97")
	h.sync()
	h.dtmf(b1, "1111#")
	h.advance(2 * time.Second)
	h.dtmf(b1, "2222#")
	h.until("the lockout", func() bool { return h.played("voicemail/locked") })
	h.advance(5 * time.Second)
	b1.Dial("*97")
	h.sync()
	h.dtmf(b1, "4826#")
	h.until("the lockout to hold", func() bool { return h.ast.Count("play") > 0 && strings.Contains(lastPlay(h), "voicemail/locked") })
	b, _ := GetBox(h.ctx, h.db, h.box(bob).ID)
	if b.LockedUntil == nil || !h.audited("voicemail.box_locked") {
		t.Fatalf("the box is not locked: %+v", b)
	}
}

func lastPlay(h *harness) string {
	acts := h.ast.Actions()
	for i := len(acts) - 1; i >= 0; i-- {
		if strings.HasPrefix(acts[i], "play ") {
			return acts[i]
		}
	}
	return ""
}

// TestTheMenuAsksForTheBoxFromAnotherPhone: *97 from a phone without a box
// of its own asks for the box number; an unknown box is refused like a
// wrong PIN.
func TestTheMenuAsksForTheBoxFromAnotherPhone(t *testing.T) {
	h := newHarness(t)
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	if err := h.db.InTx(h.ctx, func(tx txT) error {
		_, err := tx.Exec(h.ctx, `UPDATE voicemail_boxes SET enabled = 0 WHERE extension_id <> ?`, bob.id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.refresh()
	h.setPIN(h.box(bob), "4826")
	a1.Dial("*97")
	h.sync()
	if !h.played("voicemail/enter_mailbox") {
		t.Fatalf("no box prompt: %v", h.ast.Actions())
	}
	h.dtmf(a1, "299#")
	h.dtmf(a1, "4826#")
	if !h.played("voicemail/wrong_pin") {
		t.Fatalf("an unknown box was not refused: %v", h.ast.Actions())
	}
	h.advance(2 * time.Second)
	h.dtmf(a1, "202#")
	h.dtmf(a1, "4826#")
	if !h.played("voicemail/main_menu") {
		t.Fatalf("Bob's box did not open with its PIN: %v", h.ast.Actions())
	}
}

// TestDeleteForwardAndCallBackFromTheMenu.
func TestDeleteForwardAndCallBackFromTheMenu(t *testing.T) {
	h := newHarnessWith(t, withRouting)
	bob, b1 := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	carol, c1 := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
	h.setSettings(func(s *Settings) { s.Callback = true })
	first := h.putMessage(h.box(bob), "203", start.Add(-2*time.Hour), false)
	h.putMessage(h.box(bob), "203", start.Add(-time.Hour), false)
	b1.Dial("*97")
	h.sync()
	h.dtmf(b1, keyNew)
	// Forward the first message to Carol.
	h.dtmf(b1, keyForward)
	if !h.played("voicemail/forward_enter_box") {
		t.Fatalf("no forward prompt: %v", h.ast.Actions())
	}
	h.dtmf(b1, "203#")
	h.until("the copy", func() bool { return len(h.messages(h.box(carol))) == 1 })
	copied := h.messages(h.box(carol))[0]
	if copied.ForwardedFromBoxID == nil || *copied.ForwardedFromBoxID != h.box(bob).ID || !h.fileExists(copied.file) || copied.file == first.file {
		t.Fatalf("copy %+v", copied)
	}
	h.advance(time.Second)
	// Delete it.
	h.dtmf(b1, keyDelete)
	h.until("the delete", func() bool { return len(h.messages(h.box(bob))) == 1 })
	if h.fileExists(first.file) {
		t.Fatal("the deleted message's file stayed")
	}
	h.advance(time.Second)
	// The second message plays now; call its caller back.
	if !h.played("voicemail/callback_option") {
		t.Fatalf("no call back offered: %v", h.ast.Actions())
	}
	h.dtmf(b1, keyCallBack)
	h.advance(time.Second)
	if !c1.Ringing() {
		t.Fatalf("the call back does not ring Carol: %v", h.ast.Actions())
	}
	h.until("the call back audited", func() bool { return h.audited("voicemail.call_back") })
	if d := h.auditDetails("voicemail.call_back"); d["from"] != "own_extension" {
		t.Fatalf("the call back's details: %v", d)
	}
}

// TestACallBackFromElsewhereIsRefusedUnlessTheSettingAllowsIt: with call
// back on, Bob's own phone calls a caller back (audited); Alice, who logs
// in to Bob's box from her phone with the PIN, is neither offered it nor
// let through, which the journal and the audit log keep, until the
// setting for callers from elsewhere is on. A caller from outside is
// "elsewhere" the same way.
func TestACallBackFromElsewhereIsRefusedUnlessTheSettingAllowsIt(t *testing.T) {
	h := newHarnessWith(t, withRouting)
	bob, b1 := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	_, c1 := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
	h.setSettings(func(s *Settings) { s.Callback = true })
	h.setPIN(h.box(bob), "4826")
	h.putMessage(h.box(bob), "203", start.Add(-time.Hour), false)
	if err := h.db.InTx(h.ctx, func(tx txT) error {
		_, err := tx.Exec(h.ctx, `UPDATE voicemail_boxes SET enabled = 0 WHERE extension_id <> ?`, bob.id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.refresh()

	fromAlice := func(list string) {
		t.Helper()
		a1.Dial("*97")
		h.sync()
		h.dtmf(a1, "202#")
		h.dtmf(a1, "4826#")
		if !h.played("voicemail/main_menu") {
			t.Fatalf("Bob's box did not open with its PIN: %v", h.ast.Actions())
		}
		h.dtmf(a1, list)
	}
	fromAlice(keyNew)
	if h.played("voicemail/callback_option") {
		t.Fatal("call back offered to another extension's phone")
	}
	h.dtmf(a1, keyCallBack)
	h.advance(time.Second)
	if c1.Ringing() {
		t.Fatal("the call back from another extension's phone rang")
	}
	if !h.played("error/no_permission") {
		t.Fatalf("the refusal was not said: %v", h.ast.Actions())
	}
	h.until("the refusal audited", func() bool { return h.audited("voicemail.call_back_refused") })
	if d := h.auditDetails("voicemail.call_back_refused"); d["from"] != "other_extension" {
		t.Fatalf("the refusal's details: %v", d)
	}
	a1.HangUp()
	h.sync()
	if !h.journalHas("call_back_refused") {
		t.Fatal("the journal does not show the refused call back")
	}

	h.setSettings(func(s *Settings) { s.Callback = true; s.CallbackOutside = true })
	fromAlice(keySaved)
	if !h.played("voicemail/callback_option") {
		t.Fatalf("no call back offered with the setting for elsewhere on: %v", h.ast.Actions())
	}
	h.dtmf(a1, keyCallBack)
	h.advance(time.Second)
	if !c1.Ringing() {
		t.Fatalf("the call back from elsewhere did not ring Carol: %v", h.ast.Actions())
	}
	h.until("the call back audited", func() bool { return h.audited("voicemail.call_back") })
	if d := h.auditDetails("voicemail.call_back"); d["from"] != "other_extension" {
		t.Fatalf("the call back's details: %v", d)
	}
	_ = b1
}

// TestNoCallBackWhileTheSettingIsOff.
func TestNoCallBackWhileTheSettingIsOff(t *testing.T) {
	h := newHarness(t)
	bob, b1 := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	_, c1 := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
	h.putMessage(h.box(bob), "203", start.Add(-time.Hour), false)
	b1.Dial("*97")
	h.sync()
	h.dtmf(b1, keyNew)
	if h.played("voicemail/callback_option") {
		t.Fatal("call back offered with the setting off")
	}
	h.dtmf(b1, keyCallBack)
	h.advance(time.Second)
	if c1.Ringing() {
		t.Fatal("the call back rang with the setting off")
	}
}

// TestAGreetingAndANewPINByPhone: the caller records the busy greeting and
// changes the PIN; a trivial PIN is refused.
func TestAGreetingAndANewPINByPhone(t *testing.T) {
	h := newHarness(t)
	bob, b1 := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	b1.Dial("*97")
	h.sync()
	h.dtmf(b1, keyGreetings)
	h.dtmf(b1, keyGreetBusy)
	h.advance(3 * time.Second)
	if !h.ast.Did("record neopbx-vmg-c1-1") {
		t.Fatalf("no greeting recording: %v", h.ast.Actions())
	}
	h.advance(5 * time.Second) // the silence limit ends it in Asterisk; the fake ends at MaxDuration
	b1.SendDTMF("#")
	h.advance(2 * time.Minute)
	h.until("the greeting", func() bool {
		g, err := GetGreeting(h.ctx, h.db, h.box(bob).ID, GreetingBusy)
		return err == nil && g.Source == SourcePhone
	})
	h.until("the confirmation", func() bool { return h.played("voicemail/greeting_saved") })
	h.dtmf(b1, keyBack)
	h.dtmf(b1, keySettings)
	h.dtmf(b1, keyChangePIN)
	h.dtmf(b1, "1234#")
	if !h.played("voicemail/pin_too_simple") {
		t.Fatalf("a trivial PIN was taken: %v", h.ast.Actions())
	}
	h.dtmf(b1, keyChangePIN)
	h.dtmf(b1, "4826#")
	h.dtmf(b1, "4826#")
	h.until("the new PIN", func() bool { return h.played("voicemail/pin_changed") })
	st, err := readPIN(h.ctx, h.db, h.box(bob).ID)
	if err != nil || !h.svc.pins.Match(st.hash, "4826") || strings.Contains(st.hash, "4826") {
		t.Fatalf("the PIN was not stored hashed: %v", err)
	}
}
