package voicemail

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// types presses keys at once, faster than the menu asks for them.
func (h *harness) types(p *fake.Phone, keys string) {
	h.t.Helper()
	if !p.SendDTMF(keys) {
		h.t.Fatalf("the phone has no call to type %q on", keys)
	}
	h.sync()
}

// sinceNow reports what plays from now on.
func (h *harness) sinceNow() (played func(fragment string) bool) {
	from := len(h.ast.Actions())
	return func(fragment string) bool {
		return slices.ContainsFunc(h.ast.Actions()[from:], func(a string) bool {
			return strings.HasPrefix(a, "play ") && strings.Contains(a, fragment)
		})
	}
}

// aheadHarness is Bob at his own phone, whose box holds n new messages, the oldest first.
func aheadHarness(t *testing.T, n int) (h *harness, bob extension, b1 *fake.Phone, messages []Message) {
	t.Helper()
	h = newHarnessWith(t, withRouting)
	bob, b1 = h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	h.setSettings(func(s *Settings) { s.Callback = true })
	for i := range n {
		messages = append(messages, h.putMessage(h.box(bob), "203", start.Add(time.Duration(i-n)*time.Hour), false))
	}
	return h, bob, b1, messages
}

func sound(m Message) string { return strings.TrimSuffix(m.file, ".wav") }

// Someone who knows the menu types the box, the PIN and the first choice in one go, and each is
// taken by its question, although the menu still works between them.
func TestKeysTypedAheadGoToTheQuestionsInOrder(t *testing.T) {
	h, bob, _, messages := aheadHarness(t, 1)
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
	h.types(a1, "202#4826#"+keyNew)
	h.until("the message", func() bool { return h.played(sound(messages[0])) })
	if h.played("voicemail/main_menu") {
		t.Errorf("the menu read out the choices all the same: %v", h.ast.Actions())
	}
}

// The first key comes before the first prompt, as when the menu answers.
func TestAKeyBeforeTheFirstPromptCounts(t *testing.T) {
	h, _, b1, messages := aheadHarness(t, 1)
	b1.Dial("*97")
	h.types(b1, keyNew)
	h.until("the message", func() bool { return h.played(sound(messages[0])) })
}

// A # that ends an input that is full already belongs to it, and is no choice in the menu.
func TestAHashAfterAFullPINIsNoChoice(t *testing.T) {
	pin := strings.Repeat("48261937", MaxPINLength)[:MaxPINLength]
	for name, typed := range map[string][]string{"at once": {pin + "#"}, "a moment later": {pin, "#"}, "during an announcement": {"1111#", pin + "#"}} {
		t.Run(name, func(t *testing.T) {
			h, bob, b1, _ := aheadHarness(t, 1)
			off := false
			h.patch(h.box(bob), Patch{SkipPINOwnDevice: &off})
			h.setPIN(h.box(bob), pin)
			b1.Dial("*97")
			h.sync()
			for _, keys := range typed {
				h.types(b1, keys)
			}
			if h.advance(3 * time.Second); !h.played("voicemail/main_menu") || h.played("general/invalid_choice") {
				t.Errorf("the menu took the # as a choice: %v", h.ast.Actions())
			}
		})
	}
}

// What waits behind a wrong key was meant for something else.
func TestAWrongKeyClearsWhatWaitsBehindIt(t *testing.T) {
	t.Run("PIN", func(t *testing.T) {
		h, bob, b1, _ := aheadHarness(t, 1)
		off := false
		h.patch(h.box(bob), Patch{SkipPINOwnDevice: &off})
		h.setPIN(h.box(bob), "4826")
		b1.Dial("*97")
		h.sync()
		h.types(b1, "1111#4826#"+keyNew)
		if h.advance(3 * time.Second); !h.played("voicemail/wrong_pin") || h.played("voicemail/main_menu") {
			t.Fatalf("a PIN typed behind a wrong one counted: %v", h.ast.Actions())
		}
		h.types(b1, "4826#")
		if !h.played("voicemail/main_menu") {
			t.Errorf("the PIN does not count afterwards: %v", h.ast.Actions())
		}
	})
	t.Run("menu", func(t *testing.T) {
		h, _, b1, messages := aheadHarness(t, 1)
		b1.Dial("*97")
		h.types(b1, "0"+keyNew)
		if h.advance(3 * time.Second); !h.played("general/invalid_choice") || h.played(sound(messages[0])) {
			t.Errorf("a key behind a wrong one counted: %v", h.ast.Actions())
		}
	})
	t.Run("no more messages", func(t *testing.T) {
		h, _, b1, _ := aheadHarness(t, 1)
		b1.Dial("*97")
		h.sync()
		h.types(b1, keyNew+keyNext+keyNew)
		h.advance(3 * time.Second)
		if n := strings.Count(strings.Join(h.ast.Actions(), "\n"), "voicemail/no_more_messages"); n != 1 {
			t.Errorf("the list ended %d times, want once: %v", n, h.ast.Actions())
		}
	})
}

// Only the message the caller was told about is deleted, saved, forwarded or called back: keys
// typed too often do nothing to the next one, and it plays.
func TestKeysTypedTooOftenLeaveTheNextMessage(t *testing.T) {
	for name, key := range map[string]string{"delete": keyDelete, "save": keySave} {
		t.Run(name, func(t *testing.T) {
			h, bob, b1, messages := aheadHarness(t, 3)
			b1.Dial("*97")
			h.sync()
			h.dtmf(b1, keyNew)
			h.types(b1, strings.Repeat(key, 3))
			h.advance(2 * time.Second)
			h.until("the next message", func() bool { return h.played(sound(messages[1])) })
			if h.played(sound(messages[2])) {
				t.Error("the menu went past the second message")
			}
			left := 3
			if key == keyDelete {
				left--
			}
			if got := h.messages(h.box(bob)); len(got) != left {
				t.Errorf("%d messages are left, want %d", len(got), left)
			}
		})
	}
	for name, key := range map[string]string{"delete": keyDelete, "save": keySave, "forward": keyForward, "call back": keyCallBack} {
		t.Run(name+" before the first message", func(t *testing.T) {
			h, bob, b1, messages := aheadHarness(t, 1)
			_, c1 := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
			b1.Dial("*97")
			h.types(b1, keyNew+key)
			h.until("the message", func() bool { return h.played(sound(messages[0])) })
			h.advance(time.Second)
			if len(h.messages(h.box(bob))) != 1 || c1.Ringing() || h.played("voicemail/forward_enter_box") || h.played("voicemail/message_saved") {
				t.Errorf("the key counted for a message nobody announced: %v", h.ast.Actions())
			}
		})
	}
}

// A message that is passed over with keys typed ahead was not heard, and stays new.
func TestAMessagePassedOverStaysNew(t *testing.T) {
	h, bob, b1, messages := aheadHarness(t, 2)
	b1.Dial("*97")
	h.types(b1, keyNew+keyNext)
	h.until("the second message", func() bool { return h.played(sound(messages[1])) })
	if h.played(sound(messages[0])) {
		t.Error("the first message played")
	}
	h.until("the second one heard", func() bool {
		return slices.ContainsFunc(h.messages(h.box(bob)), func(m Message) bool { return m.Heard })
	})
	for _, m := range h.messages(h.box(bob)) {
		if m.Heard != (m.ID == messages[1].ID) {
			t.Errorf("message %d heard: %v", m.ID, m.Heard)
		}
	}
}

// A key during a message ends it and is its choice, as is the next one for the message after it.
func TestAKeyDuringAMessageStillEndsIt(t *testing.T) {
	h, _, b1, messages := aheadHarness(t, 2)
	b1.Dial("*97")
	h.sync()
	h.dtmf(b1, keyNew)
	next := h.sinceNow()
	h.dtmf(b1, keyRepeat)
	if !next(sound(messages[0])) {
		t.Fatalf("the message does not play again: %v", h.ast.Actions())
	}
	next = h.sinceNow()
	h.dtmf(b1, keyNext)
	if !next(sound(messages[1])) {
		t.Errorf("the next message does not play: %v", h.ast.Actions())
	}
}

// The # that ends a greeting, and keys pressed while it is recorded, are no choices.
func TestKeysDuringAGreetingAreNoChoices(t *testing.T) {
	h, _, b1, _ := aheadHarness(t, 0)
	b1.Dial("*97")
	h.sync()
	h.types(b1, keyGreetings+keyGreetUnavailable)
	h.advance(3 * time.Second) // the prompt and the tone
	if !h.ast.Did("record " + greetingPrefix) {
		t.Fatalf("no greeting is recorded: %v", h.ast.Actions())
	}
	h.types(b1, keyBack+"0#")
	h.advance(greetingLimit) // the fake ends a recording by its length only
	h.until("the greeting saved", func() bool { return h.played("voicemail/greeting_saved") })
	if h.types(b1, "#"); h.played("general/invalid_choice") {
		t.Errorf("the keys of the recording count in the menu: %v", h.ast.Actions())
	}
}
