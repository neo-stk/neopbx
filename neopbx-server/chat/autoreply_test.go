package chat

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The auto reply of an SMS number outside its office hours (#517).

const closedText = "Thanks for your message. We're closed now and answer from 8:00 tomorrow."

// withReply has the number follow the hours world's schedule, without a
// closed destination, with the auto reply.
func (w *hoursWorld) withReply(text string) SMSNumber {
	w.t.Helper()
	sched := w.schedule
	return must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{ScheduleID: &sched, ClosedReply: &text}))
}

// replies are the auto replies to a sender, oldest first: their delivery.
func (w *hoursWorld) replies(to string) []string {
	w.t.Helper()
	rows, err := w.db.Query(w.ctx, `SELECT m.author_kind, m.author_name, m.body, m.delivery, m.delivery_error FROM chat_messages m
		JOIN chat_conversations c ON c.id = m.conversation_id JOIN chat_contacts ct ON ct.id = c.contact_id
		WHERE m.direction = 'out' AND ct.address = ? ORDER BY m.id`, to)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kind, author, body, delivery, reason string
		if err := rows.Scan(&kind, &author, &body, &delivery, &reason); err != nil {
			w.t.Fatal(err)
		}
		if kind != "system" || author != "Office" || body != closedText {
			w.t.Errorf("a message to %s by %s %q: %q", to, kind, author, body)
		}
		out = append(out, strings.TrimSuffix(delivery+" "+reason, " "))
	}
	return out
}

func (w *hoursWorld) wantReplies(to string, n int) {
	w.t.Helper()
	if got := w.replies(to); len(got) != n {
		w.t.Errorf("%d auto replies to %s, want %d: %v", len(got), to, n, got)
	}
}

// Outside the hours the first message gets the auto reply, through the
// outbox; inside the hours none goes out.
func TestAnSMSOutsideTheHoursGetsTheAutoReply(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		if n := w.withReply("  " + closedText + "\n"); n.ClosedReply != closedText || n.ScheduleID != w.schedule {
			t.Fatalf("the number %+v", n)
		}
		const day, night = "+493023125861", "+493023125862"
		w.at(mondayOpen)
		w.inbound(day, "Open?")
		w.wantReplies(day, 0)
		w.at(mondayEvening)
		w.inbound(night, "Closed?")
		if got := w.replies(night); len(got) != 1 || got[0] != DeliveryQueued {
			t.Fatalf("the auto replies %v, want one queued", got)
		}
		// The conversation still waits for its destination, with the
		// reply as its last message.
		list := w.only(w.viewer(w.ben), "waiting")
		if len(list) != 2 || list[0].LastMessage == nil || list[0].Title != night || list[0].LastMessage.Text != closedText {
			t.Errorf("ben's waiting list %+v", list)
		}
		if n := must(w.s.SendQueued(w.ctx)); n != 1 || len(w.ch.sent) != 1 || w.ch.sent[0].From != ourNumber ||
			w.ch.sent[0].To.Address != night || w.ch.sent[0].Text != closedText {
			t.Errorf("sent %d: %+v", n, w.ch.sent)
		}
		if got := w.replies(night); len(got) != 1 || got[0] != DeliverySent {
			t.Errorf("the auto reply after the outbox: %v", got)
		}
	})
}

// Five messages in one closed stretch get one reply, also across a holiday
// and the early morning; once the hours were open in between, the next
// closed stretch gets one more.
func TestOneAutoReplyPerClosedStretch(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.withReply(closedText)
		const from = "+493023125863"
		w.at(mondayEvening)
		for i := range 3 {
			w.inbound(from, "Message "+string(rune('1'+i)))
			w.clock.add(10 * time.Minute)
		}
		w.at(holidayMorn)
		w.inbound(from, "Message 4")
		w.at(time.Date(2026, 12, 9, 7, 30, 0, 0, time.UTC))
		w.inbound(from, "Message 5")
		w.wantReplies(from, 1)
		// Wednesday's hours were open from 08:00 to 18:00.
		w.at(time.Date(2026, 12, 9, 19, 0, 0, 0, time.UTC))
		w.inbound(from, "Message 6")
		w.inbound(from, "Message 7")
		w.wantReplies(from, 2)
		// Another person in the same stretch gets their own.
		w.inbound("+493023125864", "Hi")
		w.wantReplies("+493023125864", 1)
	})
}

// The mark is stored: a fresh service over the same database sends no
// second reply in the same closed stretch.
func TestTheAutoReplyMarkSurvivesARestart(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.withReply(closedText)
		const from = "+493023125865"
		w.at(mondayEvening)
		w.inbound(from, "Before the restart")
		o := w.s.o
		w.s = New(o)
		w.clock.add(time.Hour)
		w.inbound(from, "After the restart")
		w.wantReplies(from, 1)
	})
}

// No reply without a text, or without office hours.
func TestNoAutoReplyWithoutTextOrSchedule(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.at(mondayEvening)
		w.withReply("")
		w.inbound("+493023125866", "No text")
		w.wantReplies("+493023125866", 0)
		// A text left in the table without a schedule does nothing.
		if _, err := db.Exec(w.ctx, `UPDATE chat_sms_numbers SET schedule_id = '', closed_reply = ?`, closedText); err != nil {
			t.Fatal(err)
		}
		w.inbound("+493023125867", "No schedule")
		w.wantReplies("+493023125867", 0)
	})
}

// No reply to an alphanumeric sender, a short code or one of our own SMS
// numbers.
func TestNoAutoReplyToAShortCodeOrANameOrOurNumber(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.addNumber("+493023125006")
		w.withReply(closedText)
		w.at(mondayEvening)
		for _, from := range []string{"Fernhill", "33333", "+123456", "493023125006"} {
			w.inbound(from, "Your code is 1234")
			w.wantReplies(NormalizeAddress(from), 0)
		}
		w.inbound("+4930231258", "A seven-digit number")
		w.wantReplies("+4930231258", 1)
	})
}

// No reply to a person who opted out, also by a STOP in another
// department's conversation, and none to STOP and START themselves.
func TestNoAutoReplyToAnOptOutOrTheKeywords(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		const stopped, keywords = "+493023125868", "+493023125869"
		w.at(mondayOpen)
		w.stopThenClose(stopped)
		// At night new conversations wait at the after-hours desk in
		// Support.
		w.follow(w.schedule, w.deskDest())
		w.withReply(closedText)
		w.at(mondayEvening)
		w.inbound(stopped, "One more question")
		w.optedOutIn(w.viewer(w.eva), w.openFrom(w.viewer(w.eva), stopped), w.support, true)
		w.wantReplies(stopped, 0)
		w.inbound(keywords, "STOP")
		w.inbound(keywords, "Start")
		w.wantReplies(keywords, 0)
		// The keywords used up no reply: the next message gets it.
		w.inbound(keywords, "Hello")
		w.wantReplies(keywords, 1)
	})
}

// A delivery report changes the reply's delivery and is no message: it
// gets no reply of its own.
func TestADeliveryReportGetsNoAutoReply(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.withReply(closedText)
		const from = "+493023125870"
		w.at(mondayEvening)
		w.inbound(from, "Hello")
		must(w.s.SendQueued(w.ctx))
		// The next closed stretch, so a message would get a reply.
		w.at(time.Date(2026, 12, 9, 19, 0, 0, 0, time.UTC))
		if err := w.s.Status(w.ctx, channel.Status{Channel: ChannelSMS, ProviderID: "p-1", State: channel.Delivered}); err != nil {
			t.Fatal(err)
		}
		if got := w.replies(from); len(got) != 1 || got[0] != DeliveryDelivered {
			t.Errorf("the auto replies after the report %v", got)
		}
		var in int
		if err := db.QueryRow(w.ctx, `SELECT COUNT(*) FROM chat_messages WHERE direction = 'in'`).Scan(&in); err != nil || in != 1 {
			t.Errorf("%d messages in: %v", in, err)
		}
	})
}

// The reply goes out through the outbox, which asks mayText: a STOP
// between queueing and sending marks it failed.
func TestTheAutoReplyAsksMayTextInTheOutbox(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.withReply(closedText)
		const from = "+493023125871"
		w.at(mondayEvening)
		w.inbound(from, "Hello")
		w.inbound(from, "stop")
		if n := must(w.s.SendQueued(w.ctx)); n != 0 || len(w.ch.sent) != 0 {
			t.Fatalf("the outbox sent %d after STOP: %+v", n, w.ch.sent)
		}
		if got := w.replies(from); len(got) != 1 || got[0] != DeliveryFailed+" chat_contact_opted_out" {
			t.Errorf("the auto reply after STOP: %v", got)
		}
	})
}

// The reply is no agent's answer: the conversation keeps waiting and its
// supervisors get the notice.
func TestTheAutoReplyDoesNotEndTheNoticesWait(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		minutes := 15
		must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{SupervisorNoticeMinutes: &minutes}))
		w.withReply(closedText)
		w.at(mondayEvening)
		w.inbound("+493023125872", "Is anybody there?")
		must(w.s.SendQueued(w.ctx))
		w.wantReplies("+493023125872", 1)
		m := &notices{ready: true}
		w.clock.add(20 * time.Minute)
		if _, err := w.s.NotifyWaiting(w.ctx, m); err != nil {
			t.Fatal(err)
		}
		if got := recipients(m.take()); len(got) != 1 || got[0] != w.mia {
			t.Errorf("the notice went to %v, want mia", got)
		}
	})
}

// The text is checked: at most MaxSMSRunes after trimming, only with a
// schedule, and it goes with the schedule.
func TestTheAutoReplyIsChecked(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		mv := w.viewer(w.mia)
		update := func(in SMSNumberInput) (SMSNumber, error) {
			return w.s.UpdateSMSNumber(w.ctx, mv, act, w.number, in)
		}
		long, longest := strings.Repeat("ü", MaxSMSRunes+1), strings.Repeat("ü", MaxSMSRunes)
		sched, empty := w.schedule, ""
		_, err := update(SMSNumberInput{ScheduleID: &sched, ClosedReply: &long})
		wantErr(t, "a reply one too long", err, ErrBodyTooLong)
		_, err = update(SMSNumberInput{ClosedReply: &longest})
		wantErr(t, "a reply without a schedule", err, ErrScheduleInvalid)
		if n := must(w.s.readSMSNumber(w.ctx, db, w.number)); n.ClosedReply != "" || n.ScheduleID != "" {
			t.Fatalf("a refused change was kept: schedule %q, a reply of %d runes", n.ScheduleID, runes(n.ClosedReply))
		}
		if n := must(update(SMSNumberInput{ScheduleID: &sched, ClosedReply: &longest})); n.ClosedReply != longest {
			t.Errorf("the longest reply was not kept: %d runes", runes(n.ClosedReply))
		}
		blank := " \n "
		if n := must(update(SMSNumberInput{ClosedReply: &blank})); n.ClosedReply != "" || n.ScheduleID != sched {
			t.Errorf("a blank reply %+v", n)
		}
		must(update(SMSNumberInput{ClosedReply: &longest}))
		if n := must(update(SMSNumberInput{ScheduleID: &empty})); n.ClosedReply != "" {
			t.Errorf("the reply stayed without the schedule: %q", n.ClosedReply)
		}
	})
}

// One SMS number sends at most AutoRepliesPerHour auto replies an hour,
// however many people write; the hour after, it replies again.
func TestAnSMSNumbersAutoRepliesAreCappedPerHour(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.withReply(closedText)
		w.at(mondayEvening)
		sender := func(i int) string { return fmt.Sprintf("+493023125%03d", 100+i) }
		for i := 0; i <= AutoRepliesPerHour; i++ {
			w.inbound(sender(i), "Closed?")
		}
		sent := 0
		for i := 0; i <= AutoRepliesPerHour; i++ {
			sent += len(w.replies(sender(i)))
		}
		if sent != AutoRepliesPerHour {
			t.Errorf("%d auto replies in the hour, want %d", sent, AutoRepliesPerHour)
		}
		w.wantReplies(sender(AutoRepliesPerHour), 0)
		w.at(mondayEvening.Add(61 * time.Minute))
		w.inbound(sender(AutoRepliesPerHour+1), "Still closed?")
		w.wantReplies(sender(AutoRepliesPerHour+1), 1)
	})
}
