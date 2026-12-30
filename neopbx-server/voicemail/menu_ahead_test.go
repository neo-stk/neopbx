package voicemail

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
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

// The # that ends a greeting is no choice, whether it comes before or after the end, and neither
// are the keys pressed while it is recorded. After a greeting that ended by itself the caller's
// next # is a choice like any other.
func TestKeysDuringAGreetingAreNoChoices(t *testing.T) {
	for name, c := range map[string]struct {
		during string
		wait   time.Duration
		choice bool
	}{
		"# before the end":            {keyBack + "0#", 0, true}, // the second one is a choice
		"# a moment after the end":    {keyBack + "0", 0, false},
		"# later, it ended by itself": {"", 2 * lateHash, true},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, b1, _ := aheadHarness(t, 0)
			b1.Dial("*97")
			h.sync()
			h.types(b1, keyGreetings+keyGreetUnavailable)
			h.advance(3 * time.Second) // the prompt and the tone
			if !h.ast.Did("record " + greetingPrefix) {
				t.Fatalf("no greeting is recorded: %v", h.ast.Actions())
			}
			if c.during != "" {
				h.types(b1, c.during)
			}
			for began := h.clk.Now(); !h.played("voicemail/greeting_saved") && h.clk.Now().Sub(began) < 2*greetingLimit; {
				h.advance(100 * time.Millisecond) // the fake ends a recording by its length only
			}
			h.advance(c.wait)
			if h.played("general/invalid_choice") {
				t.Fatalf("a key of the recording is a choice: %v", h.ast.Actions())
			}
			if h.types(b1, "#"); h.played("general/invalid_choice") != c.choice {
				t.Errorf("the next # is a choice: %v, want %v: %v", !c.choice, c.choice, h.ast.Actions())
			}
		})
	}
}

// 112 typed ahead at a phone of this system goes out as that phone's own emergency call, before
// the menu asked anything. From outside it is refused, and the caller hears why.
func TestAnEmergencyNumberTypedAhead(t *testing.T) {
	t.Run("at a phone here", func(t *testing.T) {
		o := newDialOutOffice(t, "4826")
		o.routing.Emergency = engine.EmergencyRoute{TrunkID: "1"}
		o.allow()
		o.b1.Dial("*97")
		o.types(o.b1, keyDialOut+"112#")
		o.advance(2 * time.Second)
		if d := o.dialled(); !slices.Equal(d, []string{"112"}) {
			t.Fatalf("the line was asked to call %v: %v", d, o.ast.Actions())
		}
		recs, err := o.eng.Calls(t.Context())
		if err != nil || len(recs) != 1 || recs[0].Direction != engine.DirectionEmergency || recs[0].From.ExtensionID != idText(o.bob.id) {
			t.Fatalf("it is not Bob's emergency call: %+v %v", recs, err)
		}
		if !o.b1.TalksTo(o.carrier) {
			t.Error("Bob does not talk to the emergency service")
		}
	})
	t.Run("from outside", func(t *testing.T) {
		o := newDialOutOffice(t, "482615")
		o.routing.Emergency = engine.EmergencyRoute{TrunkID: "1"}
		o.allow()
		o.carrier.CallIn("03023125002", asterisk.Party{Number: "03023125017"}, nil)
		o.types(o.carrier, "202#482615#"+keyDialOut+"112#")
		o.until("the refusal", func() bool { return o.played("voicemail/dial_emergency") })
		o.advance(2 * time.Second)
		if d := o.dialled(); len(d) != 0 {
			t.Fatalf("the line was asked to call %v", d)
		}
	})
}

// keysWait has Bob at his own phone hear that a message was saved, and types keys meanwhile.
func keysWait(t *testing.T, keys string) *dialOutOffice {
	t.Helper()
	o := newDialOutOffice(t, "4826")
	o.allow()
	for i := range 2 {
		o.putMessage(o.box(o.bob), "+493023125017", start.Add(time.Duration(i-2)*time.Hour), false)
	}
	o.b1.Dial("*97")
	o.sync()
	o.dtmf(o.b1, keyNew)
	o.dtmf(o.b1, keySave)
	if !strings.Contains(lastPlay(o.harness), "voicemail/message_saved") {
		t.Fatalf("the menu does not say that the message was saved: %v", o.ast.Actions())
	}
	o.types(o.b1, keys)
	return o
}

// 64 keys wait at most. When more come none counts: a number they cut off is not called.
func TestOnlySoManyKeysWait(t *testing.T) {
	call := keyDialOut + dialledOut + "#"
	// In and out of the greetings, which changes nothing
	round := keyGreetings + keyBack
	for _, c := range []struct {
		name, keys string
		dials      int
	}{
		{"as many as wait", keyBack + strings.Repeat(round, (mostAhead-1-len(call))/2) + call, 1},
		{"more", keyBack + strings.Repeat(round, (mostAhead-1)/2) + keyGreetings + keyBack + call, 0},
		{"more, and the last ones are in a number", keyBack + strings.Repeat(round, 28) + call, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if (len(c.keys) <= mostAhead) != (c.dials > 0) {
				t.Fatalf("%d keys", len(c.keys))
			}
			o := keysWait(t, c.keys)
			o.advance(2*interDigit + 5*time.Second)
			if d := o.dialled(); len(d) != c.dials {
				t.Errorf("%d keys, the line was asked to call %v", len(c.keys), d)
			}
		})
	}
}

// The next server carries out nothing of what waited, and ends the call that was in the menu.
func TestAfterARestartNoKeyThatWaitedIsCarriedOut(t *testing.T) {
	for name, restarts := range map[string]bool{"without a restart": false, "with one": true} {
		t.Run(name, func(t *testing.T) {
			o := keysWait(t, keyBack+keyDialOut+dialledOut+"#")
			if restarts {
				o.restart()
			}
			o.advance(10 * time.Second)
			if ended := o.b1.Calls() == 0; restarts && !ended {
				t.Error("the menu's call is still up: the next server did not take over")
			}
			if d := o.dialled(); (len(d) == 0) != restarts {
				t.Errorf("the line was asked to call %v", d)
			}
		})
	}
}

// Whoever leaves a message chooses only after it: keys pressed during the greeting and the
// recording do not wait for the choice.
func TestNoKeyWaitsForWhoeverLeavesAMessage(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	h.setSettings(func(s *Settings) { s.MaxMessageSeconds = 30 })
	a1.Dial("*4202")
	h.sync()
	h.types(a1, keyAgain+keyListen)
	h.advance(6 * time.Second)
	if !h.recordingStarted("c1") {
		t.Fatalf("nothing is recorded: %v", h.ast.Actions())
	}
	h.types(a1, keyAgain+keyListen)
	h.advance(30 * time.Second) // the longest message
	if !strings.Contains(lastPlay(h), "voicemail/after_recording") || h.ast.Count("record neopbx-vm-c1-1") != 1 {
		t.Fatalf("a key from before the question was the choice: %v", h.ast.Actions())
	}
	h.types(a1, keySend)
	h.until("the message", func() bool { return len(h.messages(h.box(bob))) == 1 })
}

// Whoever typed ahead hears that a key did not count, before anything else goes on.
func TestTheCallerHearsThatAKeyTypedAheadDidNotCount(t *testing.T) {
	const invalid = "general/invalid_choice"
	t.Run("a key for a message that had not begun", func(t *testing.T) {
		h, _, b1, messages := aheadHarness(t, 1)
		b1.Dial("*97")
		h.types(b1, keyNew+keyDelete)
		h.until("the message", func() bool { return h.played(sound(messages[0])) })
		if p := lastPlay(h); !strings.Contains(p, invalid) || strings.Index(p, invalid) > strings.Index(p, sound(messages[0])) {
			t.Errorf("the message begins without a word about the key: %s", p)
		}
	})
	t.Run("a key before the tone of a greeting", func(t *testing.T) {
		h, _, b1, _ := aheadHarness(t, 0)
		b1.Dial("*97")
		h.sync()
		h.types(b1, keyGreetings+keyGreetUnavailable)
		h.types(b1, keyBack)
		for range 20 {
			if h.ast.Did("record " + greetingPrefix) {
				break
			}
			h.advance(time.Second)
		}
		if p := lastPlay(h); !strings.Contains(p, invalid) || !strings.Contains(p, "tone/beep") || h.ast.Count("record "+greetingPrefix) != 1 {
			t.Errorf("the greeting is recorded without a word about the key: %v", h.ast.Actions())
		}
	})
	t.Run("too many keys", func(t *testing.T) {
		o := keysWait(t, strings.Repeat(keyNext, mostAhead+1))
		if o.advance(2 * time.Second); !strings.Contains(lastPlay(o.harness), invalid) {
			t.Errorf("the next question begins without a word about the keys: %s", lastPlay(o.harness))
		}
	})
	t.Run("somebody types on", func(t *testing.T) {
		o := keysWait(t, strings.Repeat(keyNext, mostAhead+1))
		repeats := 0
		for range 300 { // each sound of the question lasts a second here
			before := lastPlay(o.harness)
			o.advance(time.Second)
			if p := lastPlay(o.harness); p != before && strings.Contains(p, "voicemail/message_menu") {
				if repeats++; !strings.Contains(p, invalid) {
					t.Fatalf("time %d the question comes without a word about the keys: %s", repeats, p)
				}
			}
			if repeats == 3 {
				break
			}
			o.types(o.b1, keyNext)
		}
		if repeats != 3 {
			t.Fatalf("the question came %d times, want 3", repeats)
		}
		// A key that counts after the pause is answered as always, whatever was typed before it
		o.types(o.b1, keyNext)
		o.advance(keysPause)
		o.types(o.b1, keyBack)
		if p := lastPlay(o.harness); !strings.Contains(p, "voicemail/main_menu") || strings.Contains(p, invalid) {
			t.Errorf("a key that counted is called invalid: %s", p)
		}
	})
	t.Run("nothing to say", func(t *testing.T) {
		h, _, b1, messages := aheadHarness(t, 1)
		b1.Dial("*97")
		h.types(b1, keyNew)
		h.until("the message", func() bool { return h.played(sound(messages[0])) })
		if h.played(invalid) {
			t.Errorf("a key that counted is called invalid: %v", h.ast.Actions())
		}
	})
}

// After too many keys, and after a number as long as the menu takes, nobody knows what the next
// keys belong to: their end is not carried out, however long the caller types on, until they
// pressed nothing for a while. Then 112 goes out as always.
func TestTheEndOfTooManyKeysIsNoEmergencyCall(t *testing.T) {
	const tail = keyDialOut + "112#"
	for name, begin := range map[string]func(t *testing.T) *dialOutOffice{
		"too many keys": func(t *testing.T) *dialOutOffice {
			return keysWait(t, strings.Repeat(keyNext, mostAhead+1)+keyBack+tail)
		},
		// With a * in it the menu goes back, where the end would be a choice and a number
		"a number that reached its limit": func(t *testing.T) *dialOutOffice {
			o := newDialOutOffice(t, "4826")
			o.allow()
			o.b1.Dial("*97")
			o.sync()
			o.types(o.b1, keyDialOut+strings.Repeat("3", maxDialled-1)+keyBack+tail)
			return o
		},
		"the same number typed ahead": func(t *testing.T) *dialOutOffice {
			return keysWait(t, keyBack+keyDialOut+strings.Repeat("3", maxDialled-1)+keyBack+tail)
		},
	} {
		t.Run(name, func(t *testing.T) {
			o := begin(t)
			o.routing.Emergency = engine.EmergencyRoute{TrunkID: "1"}
			o.sync()
			for range 4 {
				o.advance(keysPause - 100*time.Millisecond)
				o.types(o.b1, keyBack+tail)
			}
			if d := o.dialled(); len(d) != 0 {
				t.Fatalf("the end of what was typed called %v", d)
			}
			o.advance(keysPause)
			// From wherever the menu is now to the main menu, which knows no way back
			if strings.Contains(lastPlay(o.harness), "voicemail/message_menu") {
				o.types(o.b1, keyBack)
			}
			o.types(o.b1, tail)
			o.advance(2 * time.Second)
			if d := o.dialled(); !slices.Equal(d, []string{"112"}) {
				t.Errorf("after the pause the line was asked to call %v: %v", d, o.ast.Actions())
			}
		})
	}
}

// A number as long as the menu takes, which no plan can read, is no emergency call at a phone here:
// it goes where the phone's own dialling of it would, and that ends the call without a line.
func TestANumberNobodyCanReadIsNoEmergencyCall(t *testing.T) {
	for _, number := range []string{strings.Repeat("4", maxDialled), "112" + strings.Repeat("5", maxDialled-3)} {
		o := newDialOutOffice(t, "4826")
		o.routing.Emergency = engine.EmergencyRoute{TrunkID: "1"}
		o.allow()
		o.b1.Dial("*97")
		o.sync()
		o.types(o.b1, keyDialOut+number+keyDialOut+"112#")
		o.advance(5 * time.Second)
		rec, _ := o.journal.Get("c1")
		if d := o.dialled(); len(d) != 0 || rec.Direction == engine.DirectionEmergency || rec.Emergency || o.b1.Calls() != 0 {
			t.Errorf("%s: the line was asked to call %v, the call is %s, the phone has %d calls", number, d, rec.Direction, o.b1.Calls())
		}
	}
}
