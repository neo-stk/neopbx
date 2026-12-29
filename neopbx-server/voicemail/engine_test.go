package voicemail

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

func httpxTime(t time.Time) httpx.Time { return httpx.TimeOf(t) }

// TestAForwardingRuleSendsTheCallToAnotherBox: Bob's rule for calls he
// does not answer points at Carol's box. Alice calls Bob, nobody answers,
// and her message lands in Carol's box, not in Bob's.
func TestAForwardingRuleSendsTheCallToAnotherBox(t *testing.T) {
	src := forwarding.NewMemorySource()
	h := newHarness(t, src)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	carol, _ := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
	st := forwarding.DefaultState(idText(bob.id))
	p := st.Profile(forwarding.Available)
	p.Forward.NoAnswer.Internal = &forwarding.Target{Kind: KindVoicemail, ID: idText(h.box(carol).ID)}
	st.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: p}
	src.Set(st)
	a1.Dial("202")
	h.advance(21 * time.Second)
	if !h.played("voicemail/greeting_extension") {
		t.Fatalf("the rule did not send the call to a box: %v", h.ast.Actions())
	}
	h.advance(6 * time.Second)
	a1.HangUp()
	h.until("the message in Carol's box", func() bool { return len(h.messages(h.box(carol))) == 1 })
	if n := len(h.messages(h.box(bob))); n != 0 {
		t.Fatalf("Bob's box has %d messages", n)
	}
}

// TestACallNobodyAnswersEndsInTheBoxAndLightsTheLamp: Alice calls Bob,
// nobody answers, the call goes to Bob's box, Alice hears the default
// greeting with Bob's extension and the tone, speaks, hangs up, and the
// message is in Bob's box with its file, the lamp of Bob's phone is on and
// the journal names the voicemail segment.
func TestACallNobodyAnswersEndsInTheBoxAndLightsTheLamp(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	a1.Dial("202")
	h.advance(30 * time.Second)
	if !h.played("voicemail/greeting_extension") || !h.played("tone/beep") {
		t.Fatalf("the default greeting did not play: %v", h.ast.Actions())
	}
	h.advance(6 * time.Second)
	if !h.recordingStarted("c1") {
		t.Fatalf("no recording after the greeting: %v", h.ast.Actions())
	}
	h.advance(4 * time.Second)
	a1.HangUp()
	h.until("the message", func() bool { return len(h.messages(h.box(bob))) == 1 })
	m := h.messages(h.box(bob))[0]
	if m.CallerNumber != "201" || m.CallerExtensionID == nil || m.DurationMS != 5000 || m.Heard || m.CallID != "c1" {
		t.Fatalf("message %+v", m)
	}
	if !h.fileExists(m.file) || !strings.HasPrefix(m.file, "voicemail/messages/") {
		t.Fatalf("the message file %q is missing", m.file)
	}
	h.until("the recording removed from Asterisk's folder", func() bool { return h.rec.wasDeleted("neopbx-vm-c1-1") })
	h.until("the lamp", func() bool { n, ok := h.lamps.of(bob.id); return ok && n == [2]int{1, 0} })
	rec, ok := h.journal.Get("c1")
	if !ok {
		t.Fatal("no journal record")
	}
	found := false
	for _, s := range rec.Segments {
		if s.Kind == SegmentKind && s.ExtensionID == idText(bob.id) && s.Result == "message" {
			found = true
		}
	}
	if !found || rec.Outcome != OutcomeVoicemail || rec.EndedBy != engine.EndedByCaller {
		t.Fatalf("journal %+v", rec)
	}
	if !h.audited("voicemail.message_received") {
		t.Fatal("no audit entry for the message")
	}
}

// TestABusyExtensionPlaysTheBusyGreeting: every device busy sends the call
// to the box with the busy greeting.
func TestABusyExtensionPlaysTheBusyGreeting(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	h.extension("202", "Bob Example", "b1", fake.Behaviour{Busy: true})
	a1.Dial("202")
	h.advance(time.Second)
	if !h.played("voicemail/greeting_busy") {
		t.Fatalf("the busy greeting did not play: %v", h.ast.Actions())
	}
	if h.played("voicemail/greeting_extension") {
		t.Fatal("the not-available greeting played for a busy extension")
	}
}

// TestABoxThatTakesNoUnansweredCallsLetsTheCallEnd: with take_unanswered
// off the call ends as not answered.
func TestABoxThatTakesNoUnansweredCallsLetsTheCallEnd(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	off := false
	h.patch(h.box(bob), Patch{TakeUnanswered: &off})
	a1.Dial("202")
	h.advance(31 * time.Second)
	rec, _ := h.journal.Get("c1")
	if rec.Outcome != engine.OutcomeNoAnswer || h.played("voicemail/") {
		t.Fatalf("outcome %s, actions %v", rec.Outcome, h.ast.Actions())
	}
}

// TestTheCallerSendsListensAndRecordsAgain: after the recording the caller
// listens to it (2), records it again (3) and sends it (1).
func TestTheCallerSendsListensAndRecordsAgain(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	h.setSettings(func(s *Settings) { s.MaxMessageSeconds = 30 })
	a1.Dial("*4202")
	h.advance(6 * time.Second)
	if !h.recordingStarted("c1") {
		t.Fatalf("the direct code did not lead to the recording: %v", h.ast.Actions())
	}
	if h.ast.Did("originate") {
		t.Fatal("the direct code rang the extension")
	}
	h.advance(30 * time.Second) // the maximum length ends the recording
	if !h.played("voicemail/after_recording") {
		t.Fatalf("no choice after the recording: %v", h.ast.Actions())
	}
	h.dtmf(a1, "2")
	if !h.played("recording:neopbx-vm-c1-1") {
		t.Fatalf("the caller did not hear the recording: %v", h.ast.Actions())
	}
	h.advance(time.Second)
	h.dtmf(a1, "3")
	h.advance(time.Second)
	if h.ast.Count("record neopbx-vm-c1-1") != 2 {
		t.Fatalf("not recorded again: %v", h.ast.Actions())
	}
	h.advance(30 * time.Second)
	h.dtmf(a1, "1")
	if !h.played("voicemail/message_sent") {
		t.Fatalf("no confirmation: %v", h.ast.Actions())
	}
	h.until("the message", func() bool { return len(h.messages(h.box(bob))) == 1 })
	h.advance(2 * time.Second)
	if a1.Calls() != 0 {
		t.Fatal("the call did not end after the confirmation")
	}
}

// TestAShortMessageIsDiscarded: a message below the minimum length is not
// kept.
func TestAShortMessageIsDiscarded(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	h.rec.Length = time.Second
	a1.Dial("*4202")
	h.advance(6 * time.Second)
	a1.HangUp()
	h.until("the recording to be handled", func() bool { return h.rec.wasDeleted("neopbx-vm-c1-1") })
	h.svc.Wait()
	if n := len(h.messages(h.box(bob))); n != 0 {
		t.Fatalf("%d messages kept", n)
	}
}

// TestAFullBoxSaysSoAndRecordsNothing.
func TestAFullBoxSaysSoAndRecordsNothing(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	max := 1
	h.patch(h.box(bob), Patch{MaxMessages: &max})
	h.putMessage(h.box(bob), "+493023125017", start, false)
	a1.Dial("*4202")
	h.until("the full box prompt", func() bool { return h.played("voicemail/mailbox_full") })
	h.advance(5 * time.Second)
	if h.recordingStarted("c1") || a1.Calls() != 0 {
		t.Fatalf("a full box recorded: %v", h.ast.Actions())
	}
}

// TestARecordedGreetingPlaysInsteadOfTheDefault and the temporary
// greeting wins over it while it is on.
func TestARecordedGreetingPlaysInsteadOfTheDefault(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	b := h.box(bob)
	put := func(kind string) string {
		conv := convertTone(t)
		folder, err := h.svc.WriteGreetingFiles(h.ctx, conv, toneWAV(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		tx(t, h, func(tx txT) error {
			_, err := PutGreeting(h.ctx, tx, b.ID, kind, folder, conv.Ext, SourceUpload, conv.Encoded.DurationMS, 0, start)
			return err
		})
		h.refresh()
		return folder
	}
	unavailable := put(GreetingUnavailable)
	a1.Dial("*4202")
	h.advance(500 * time.Millisecond)
	if !h.played(unavailable+"/sound") || h.played("voicemail/greeting_extension") {
		t.Fatalf("the recorded greeting did not play: %v", h.ast.Actions())
	}
	a1.HangUp()
	h.advance(time.Second)
	temporary := put(GreetingTemporary)
	a1.Dial("*4202")
	h.advance(500 * time.Millisecond)
	if !h.played(temporary + "/sound") {
		t.Fatalf("the temporary greeting did not play: %v", h.ast.Actions())
	}
	a1.HangUp()
	h.advance(time.Second)

	// Its time is over: the usual greeting plays. Switched on or recorded
	// again it plays, though its old end is still in the box
	heard := func(what, folder string) {
		t.Helper()
		h.refresh()
		before := len(h.ast.Actions())
		a1.Dial("*4202")
		h.advance(500 * time.Millisecond)
		if got := strings.Join(h.ast.Actions()[before:], "\n"); !strings.Contains(got, folder+"/sound") {
			t.Errorf("%s: not the greeting expected: %s", what, got)
		}
		a1.HangUp()
		h.advance(time.Second)
	}
	over := func() {
		t.Helper()
		tx(t, h, func(tx txT) error {
			_, err := tx.Exec(h.ctx, `UPDATE voicemail_boxes SET temporary_greeting = 1, temporary_until = ? WHERE id = ?`, store.TimeValue(start.Add(-time.Hour)), b.ID)
			return err
		})
	}
	over()
	heard("after its end", unavailable)
	on := true
	tx(t, h, func(tx txT) error {
		return UpdateBox(h.ctx, tx, h.box(bob), Patch{TemporaryGreeting: &on}, nil, start)
	})
	heard("switched on again", temporary)
	over()
	heard("recorded again", put(GreetingTemporary))
}

// TestTheOperatorKeyLeavesTheGreeting: * during the greeting sends the
// caller to the box's operator.
func TestTheOperatorKeyLeavesTheGreeting(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	carol, c1 := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
	h.patch(h.box(bob), Patch{Operator: &destination{Kind: "extension", ID: idText(carol.id)}})
	a1.Dial("*4202")
	h.advance(300 * time.Millisecond)
	h.dtmf(a1, "*")
	h.advance(time.Second)
	if !c1.Ringing() {
		t.Fatalf("the operator does not ring: %v", h.ast.Actions())
	}
	if h.recordingStarted("c1") {
		t.Fatal("recorded after the operator key")
	}
}

// TestASharedBoxTakesMessagesOnItsNumberAndLightsItsMembers.
func TestASharedBoxTakesMessagesOnItsNumberAndLightsItsMembers(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	carol, _ := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
	var id int64
	tx(t, h, func(tx txT) error {
		var err error
		id, err = CreateShared(h.ctx, tx, SharedInput{Number: "600", Name: "Support", DepartmentID: 1, Delivery: DeliveryNone}, start)
		return err
	})
	shared, err := GetBox(h.ctx, h.db, id)
	if err != nil {
		t.Fatal(err)
	}
	members := []int64{bob.id, carol.id}
	h.patch(shared, Patch{Members: &members})
	a1.Dial("600")
	h.advance(3 * time.Second)
	if !h.played("voicemail/greeting_unavailable") {
		t.Fatalf("no greeting for the shared box: %v", h.ast.Actions())
	}
	a1.HangUp()
	h.until("the message", func() bool { return len(h.messages(shared)) == 1 })
	h.until("both lamps", func() bool {
		b, ok1 := h.lamps.of(bob.id)
		c, ok2 := h.lamps.of(carol.id)
		return ok1 && ok2 && b == [2]int{1, 0} && c == [2]int{1, 0}
	})
}

// TestATransferToAnExtensionThatDoesNotAnswerEndsInItsBox: the blind
// transfer seam goes through Next.
func TestATransferToAnExtensionThatDoesNotAnswerEndsInItsBox(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	_, b1 := h.extension("202", "Bob Example", "b1", fake.Behaviour{AnswerAfter: time.Second})
	carol, _ := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
	a1.Dial("202")
	h.advance(2 * time.Second)
	if !a1.TalksTo(b1) {
		t.Fatal("the first call did not connect")
	}
	b1.Transfer("203")
	h.advance(31 * time.Second)
	if !h.played("voicemail/greeting_extension") {
		t.Fatalf("the transfer did not end in Carol's box: %v", h.ast.Actions())
	}
	h.advance(6 * time.Second)
	a1.HangUp()
	h.until("the message", func() bool { return len(h.messages(h.box(carol))) == 1 })
}

// A message left by someone who was transferred to the box is theirs, not
// of whoever started the call (P147): Alice calls Carol and transfers her
// to Bob, who does not answer; Carol's message names Carol.
func TestAMessageNamesThePersonWhoWasTransferredIn(t *testing.T) {
	h := newHarness(t)
	alice, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	carol, c1 := h.extension("203", "Carol Example", "c1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("203")
	h.advance(2 * time.Second)
	if !a1.TalksTo(c1) {
		t.Fatal("Alice does not talk to Carol")
	}
	if err := h.eng.Transfer(t.Context(), "c1", idText(alice.id), "202"); err != nil {
		t.Fatal(err)
	}
	h.advance(40 * time.Second)
	if !h.recordingStarted("c1") {
		t.Fatalf("no recording in Bob's box: %v", h.ast.Actions())
	}
	h.advance(4 * time.Second)
	c1.HangUp()
	h.until("the message", func() bool { return len(h.messages(h.box(bob))) == 1 })
	m := h.messages(h.box(bob))[0]
	if m.CallerNumber != "203" || m.CallerExtensionID == nil || *m.CallerExtensionID != carol.id || m.CallerName != "Carol Example" {
		t.Fatalf("the message names %q %q %v, not Carol", m.CallerNumber, m.CallerName, m.CallerExtensionID)
	}
}

// The operator key reaches only an operator in the box's company, also
// for a call without a company of its own (#1783): an operator that moved
// to another company does not ring, and the caller stays at the greeting.
func TestTheOperatorKeyStaysInTheBoxsCompany(t *testing.T) {
	r := &engine.Routing{MultiCompany: true, Departments: map[engine.Ref]string{},
		DepartmentKinds: map[engine.DestinationKind]bool{engine.DestinationExtension: true}}
	h := newHarnessWith(t, func(c *engine.Config) { c.Routing = engine.StaticRouting{R: r} })
	alice, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	carol, c1 := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
	// Alice's call has no company of its own; Carol is in another one
	h.dir.AddExtension(engine.Extension{ID: idText(alice.id), Number: "201", Name: "Alice Example"})
	r.Departments[engine.Ref{Kind: engine.DestinationExtension, ID: idText(bob.id)}] = "1"
	r.Departments[engine.Ref{Kind: engine.DestinationExtension, ID: idText(carol.id)}] = "2"
	h.patch(h.box(bob), Patch{Operator: &destination{Kind: "extension", ID: idText(carol.id)}})
	a1.Dial("*4202")
	h.advance(300 * time.Millisecond)
	h.dtmf(a1, "*")
	h.advance(time.Second)
	if c1.Ringing() || c1.Calls() != 0 {
		t.Fatal("the operator of another company rings")
	}
}

// TestAMessageKeepsNoMoreThanTheMaximumLength: Asterisk ends a recording
// at its maximum only to the whole second, so a message with a limit of 10
// seconds came back 11.02 seconds long (#573). The message keeps 10
// seconds and says so.
func TestAMessageKeepsNoMoreThanTheMaximumLength(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	h.setSettings(func(s *Settings) { s.MaxMessageSeconds = 10 })
	h.rec.Length = 11020 * time.Millisecond
	a1.Dial("202")
	h.advance(30 * time.Second)
	h.advance(6 * time.Second)
	if !h.recordingStarted("c1") {
		t.Fatalf("no recording after the greeting: %v", h.ast.Actions())
	}
	h.advance(4 * time.Second)
	a1.HangUp()
	h.until("the message", func() bool { return len(h.messages(h.box(bob))) == 1 })
	m := h.messages(h.box(bob))[0]
	if m.DurationMS != 10000 {
		t.Fatalf("the message is %d ms long, the limit is 10 s", m.DurationMS)
	}
	p, err := h.svc.mediaPath(m.file)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := wavDuration(data); !ok || d != 10*time.Second || !wavComplete(data) || int(m.SizeBytes) != len(data) {
		t.Fatalf("the file plays %v (%v), complete %v, %d bytes for a size of %d", d, ok, wavComplete(data), len(data), m.SizeBytes)
	}
}
