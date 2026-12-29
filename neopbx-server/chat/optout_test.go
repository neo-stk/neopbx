package chat

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// An SMS opt-out belongs to our number and the person's number (#2231):
// it holds whichever department the person's next conversation lands in.

// openFrom is the open conversation from a sender as a viewer lists it.
func (w *smsWorld) openFrom(v Viewer, from string) int64 {
	w.t.Helper()
	list, _, err := w.s.List(w.ctx, v, Filter{Show: "external"}, 50, 0)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, c := range list {
		if c.Title == from && c.State != StateClosed {
			return mustID(c.ID)
		}
	}
	w.t.Fatalf("no open conversation from %s", from)
	return 0
}

// optedOutIn checks what a viewer's conversation says about the opt-out
// and the department it sits in.
func (w *smsWorld) optedOutIn(v Viewer, id, dept int64, want bool) {
	w.t.Helper()
	c := must(w.s.Get(w.ctx, v, id))
	if c.DepartmentID == nil || *c.DepartmentID != idText(dept) || c.Contact == nil || c.Contact.DepartmentID != idText(dept) {
		w.t.Fatalf("conversation %d is not in department %d: %+v", id, dept, c)
	}
	if c.Contact.OptedOut != want || (c.Contact.OptedOutAt != nil) != want {
		w.t.Errorf("conversation %d in department %d says opted out %v at %v, want %v", id, dept, c.Contact.OptedOut, c.Contact.OptedOutAt, want)
	}
}

func (w *hoursWorld) deskDest() *calling.Destination {
	return &calling.Destination{Kind: "ring_group", ID: idText(w.desk)}
}

// stopThenClose has a person write to the number and send STOP, and
// closes the conversation in Main: the person's next message starts a new
// one.
func (w *hoursWorld) stopThenClose(from string) int64 {
	w.t.Helper()
	bv := w.viewer(w.ben)
	w.inbound(from, "Hello")
	day := w.openFrom(bv, from)
	w.inbound(from, "STOP")
	_, err := w.s.Send(w.ctx, bv, act, day, SendInput{Body: "Are you sure?"})
	wantErr(w.t, "an answer in Main after STOP", err, ErrOptedOut)
	must(w.s.Close(w.ctx, w.viewer(w.mia), act, day))
	return day
}

// At night the number sends a new conversation to the after-hours desk in
// Support: the person who sent STOP by day is still opted out there.
func TestAStopHoldsAtTheClosedDestinationInAnotherDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.follow(w.schedule, w.deskDest())
		const from = "+493023125851"
		w.at(mondayOpen)
		w.stopThenClose(from)
		w.at(mondayEvening)
		w.inbound(from, "One more question")
		ev := w.viewer(w.eva)
		night := w.openFrom(ev, from)
		w.optedOutIn(ev, night, w.support, true)
		_, err := w.s.Send(w.ctx, ev, act, night, SendInput{Body: "Good evening"})
		wantErr(t, "an answer in Support at night", err, ErrOptedOut)
	})
}

// The same after an admin moves the number's destination to Support.
func TestAStopHoldsAfterTheNumbersDestinationMoves(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		const from = "+493023125852"
		w.stopThenClose(from)
		must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{Destination: calling.DestPatch{Set: true, Value: w.deskDest()}}))
		w.inbound(from, "Hello again")
		ev := w.viewer(w.eva)
		moved := w.openFrom(ev, from)
		w.optedOutIn(ev, moved, w.support, true)
		_, err := w.s.Send(w.ctx, ev, act, moved, SendInput{Body: "Hi"})
		wantErr(t, "an answer in Support", err, ErrOptedOut)
		// Nobody starts a new conversation to the person either, also
		// one without a text yet.
		must(w.s.Take(w.ctx, ev, act, moved))
		must(w.s.Close(w.ctx, ev, act, moved))
		_, _, err = w.s.Create(w.ctx, ev, act, CreateInput{Kind: KindExternal, NumberID: idText(w.number), To: from})
		wantErr(t, "a new conversation from Support", err, ErrOptedOut)
		if n := w.conversationsFrom(from); n != 2 {
			t.Errorf("%d conversations, want the two closed ones", n)
		}
	})
}

// START, sent in whichever department, ends the opt-out in every one.
func TestStartEndsTheOptOutInEveryDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		const from = "+493023125853"
		day := w.stopThenClose(from)
		mv, bv, ev := w.viewer(w.mia), w.viewer(w.ben), w.viewer(w.eva)
		must(w.s.UpdateSMSNumber(w.ctx, mv, act, w.number, SMSNumberInput{Destination: calling.DestPatch{Set: true, Value: w.deskDest()}}))
		w.inbound(from, "Hello again")
		moved := w.openFrom(ev, from)
		w.inbound(from, "start")
		w.optedOutIn(ev, moved, w.support, false)
		must(w.s.Send(w.ctx, ev, act, moved, SendInput{Body: "Welcome back"}))
		must(w.s.Reopen(w.ctx, mv, act, day))
		w.optedOutIn(bv, day, w.main, false)
		must(w.s.Send(w.ctx, bv, act, day, SendInput{Body: "Welcome back from Main"}))
		list, _, err := w.s.Contacts(w.ctx, mv, from, true, 50, 0)
		if err != nil || len(list) != 0 {
			t.Errorf("Main still lists %+v as opted out: %v", list, err)
		}
	})
}

// addNumber makes another DID of Main an SMS number to the support line.
func (w *smsWorld) addNumber(number string) int64 {
	w.t.Helper()
	var did int64
	w.tx(func(tx *store.Tx) error {
		now := store.TimeValue(w.clock.now())
		var err error
		did, err = tx.Insert(w.ctx, `INSERT INTO dids (number, trunk_id, department_id, created_at, updated_at)
			SELECT ?, trunk_id, department_id, ?, ? FROM dids WHERE number = ?`, number, now, now, ourNumber)
		return err
	})
	didID := idText(did)
	n := must(w.s.CreateSMSNumber(w.ctx, w.viewer(w.mia), act, SMSNumberInput{DIDID: &didID,
		Destination: calling.DestPatch{Set: true, Value: &calling.Destination{Kind: "ring_group", ID: idText(w.ringGroup)}}}))
	return mustID(n.ID)
}

// A STOP to one of our numbers leaves the person's texts from another
// one alone, also with the same contact in the same department.
func TestAStopToOneNumberLeavesAnotherNumberAlone(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		const other, from = "+493023125006", "+493023125854"
		second := w.addNumber(other)
		bv := w.viewer(w.ben)
		w.inbound(from, "STOP")
		first := w.openFrom(bv, from)
		if err := w.s.Receive(w.ctx, channel.Inbound{Channel: ChannelSMS, To: other, From: channel.Identity{Address: from}, Text: "Hi"}); err != nil {
			t.Fatal(err)
		}
		var next int64
		list, _, err := w.s.List(w.ctx, bv, Filter{Show: "external"}, 50, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if c.ChannelAddress == other {
				next = mustID(c.ID)
			}
		}
		if next == 0 || next == first {
			t.Fatalf("no conversation on the second number: %+v", list)
		}
		w.optedOutIn(bv, first, w.main, true)
		w.optedOutIn(bv, next, w.main, false)
		must(w.s.Send(w.ctx, bv, act, next, SendInput{Body: "Hello from the other number"}))
		_, err = w.s.Send(w.ctx, bv, act, first, SendInput{Body: "Hello from the first number"})
		wantErr(t, "an answer from the first number", err, ErrOptedOut)
		if _, _, err := w.s.Create(w.ctx, bv, act, CreateInput{Kind: KindExternal, NumberID: idText(second), To: from, Body: "And again"}); err != nil {
			t.Errorf("a new conversation from the second number: %v", err)
		}
		if n := must(w.s.SendQueued(w.ctx)); n != 2 || w.ch.sent[0].From != other || w.ch.sent[1].From != other {
			t.Errorf("sent %d: %+v", n, w.ch.sent)
		}
	})
}

// Every send goes through mayText: an answer queued before the STOP came
// does not go out, and a call flow's text from another department is
// refused.
func TestEverySendPathAsksMayText(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		const from = "+493023125855"
		bv := w.viewer(w.ben)
		w.inbound(from, "Hello")
		id := w.openFrom(bv, from)
		m := must(w.s.Send(w.ctx, bv, act, id, SendInput{Body: "One moment"}))
		w.inbound(from, "STOP")
		if n := must(w.s.SendQueued(w.ctx)); n != 0 || len(w.ch.sent) != 0 {
			t.Fatalf("the outbox sent %d after STOP: %+v", n, w.ch.sent)
		}
		var delivery, reason string
		if err := db.QueryRow(w.ctx, `SELECT delivery, delivery_error FROM chat_messages WHERE id = ?`, mustID(m.ID)).Scan(&delivery, &reason); err != nil {
			t.Fatal(err)
		}
		if delivery != DeliveryFailed || reason != "chat_contact_opted_out" {
			t.Errorf("the queued answer is %s (%s)", delivery, reason)
		}
		must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{Destination: calling.DestPatch{Set: true, Value: w.deskDest()}}))
		flow := FlowText{DepartmentID: w.support, Flow: "Reminders", DID: ourNumber, To: from, Body: "Your appointment is tomorrow"}
		wantErr(t, "a call flow's text from Support", w.s.TextFromFlow(w.ctx, flow), ErrOptedOut)
		if err := mayText(w.ctx, db, ourNumber, from); err != ErrOptedOut {
			t.Errorf("mayText after STOP: %v", err)
		}
		if err := mayText(w.ctx, db, "+493023125006", from); err != nil {
			t.Errorf("mayText from another number: %v", err)
		}
	})
}

// A contact without an SMS conversation left is opted out of every SMS
// number of its department, as migration 0096 keeps it; in a department
// without one there is no number to opt out of, and it is refused.
func TestAnOptOutWithoutAConversationHoldsForTheDepartmentsNumbers(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		contact := func(dept int64, address string) int64 {
			var id int64
			w.tx(func(tx *store.Tx) error {
				now := store.TimeValue(w.clock.now())
				var err error
				id, err = tx.Insert(w.ctx, `INSERT INTO chat_contacts (department_id, channel, address, name, created_at, updated_at)
					VALUES (?, 'sms', ?, '', ?, ?)`, dept, address, now, now)
				return err
			})
			return id
		}
		yes := true
		mv := w.viewer(w.mia)
		const from = "+493023125854"
		ct := must(w.s.UpdateContact(w.ctx, mv, act, contact(w.main, from), ContactInput{OptedOut: &yes}))
		if !ct.OptedOut {
			t.Errorf("a contact without a conversation in Main is not opted out: %+v", ct)
		}
		list, _, err := w.s.Contacts(w.ctx, mv, from, true, 50, 0)
		if err != nil || len(list) != 1 {
			t.Errorf("Main lists %+v as opted out: %v", list, err)
		}
		w.tx(func(tx *store.Tx) error {
			wantErr(t, "a text to the opted-out contact", mayText(w.ctx, tx, ourNumber, from), ErrOptedOut)
			return nil
		})
		sv := w.viewer(w.account("sam", w.support, "manager"))
		_, err = w.s.UpdateContact(w.ctx, sv, act, contact(w.support, "+493023125855"), ContactInput{OptedOut: &yes})
		wantErr(t, "an opt-out in a department without an SMS number", err, ErrNoNumber)
	})
}
