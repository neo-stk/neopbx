package chat

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

type scriptedChannel struct {
	mu   sync.Mutex
	sent []channel.Outbound
	send func(ctx context.Context, m channel.Outbound) (string, error)
	// asked runs whenever the outbox asks whether the channel can send
	asked func()
}

func (c *scriptedChannel) Name() string { return ChannelSMS }
func (c *scriptedChannel) Ready(context.Context) bool {
	if c.asked != nil {
		c.asked()
	}
	return true
}
func (c *scriptedChannel) Send(ctx context.Context, m channel.Outbound) (string, error) {
	pid, err := c.send(ctx, m)
	if err == nil {
		c.mu.Lock()
		c.sent = append(c.sent, m)
		c.mu.Unlock()
	}
	return pid, err
}

func (c *scriptedChannel) Sent() []channel.Outbound {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]channel.Outbound(nil), c.sent...)
}

// An SMS that was edited before the outbox reached it goes out with the new
// text, one that was deleted does not go out, and one that is on its way to
// the provider can no longer be edited or deleted by its author.
func TestOutboxSendsEditedTextAndSkipsDeletedMessages(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		bv := w.viewer(w.ben)
		w.inbound("+493023125841", "Hello")
		convID := mustID(w.only(bv, "waiting")[0].ID)

		m1 := must(w.s.Send(w.ctx, bv, act, convID, SendInput{Body: "First"}))
		m2 := must(w.s.Send(w.ctx, bv, act, convID, SendInput{Body: "Before edit"}))
		m3 := must(w.s.Send(w.ctx, bv, act, convID, SendInput{Body: "Will be deleted"}))

		started := make(chan struct{})
		release := make(chan struct{})
		var seq int
		ch := &scriptedChannel{send: func(_ context.Context, m channel.Outbound) (string, error) {
			if m.MessageID == mustID(m1.ID) {
				close(started)
				<-release
			}
			seq++
			return "p-" + idText(int64(seq)), nil
		}}
		w.s.Channels().Add(ch)

		done := make(chan struct{})
		var sent int
		var sendErr error
		go func() {
			defer close(done)
			sent, sendErr = w.s.SendQueued(w.ctx)
		}()

		<-started
		_, err := w.s.Edit(w.ctx, bv, act, mustID(m1.ID), "Too late")
		wantErr(t, "edit while sending", err, ErrNotEditable)
		_, err = w.s.DeleteMessage(w.ctx, bv, act, mustID(m1.ID))
		wantErr(t, "delete while sending", err, ErrNotEditable)
		page := must(w.s.Messages(w.ctx, bv, convID, 0, 0, 50))
		for _, item := range page.Items {
			if item.ID == m1.ID && item.EditableUntil != nil {
				t.Errorf("in-flight message still advertises EditableUntil: %+v", item)
			}
		}

		must(w.s.Edit(w.ctx, bv, act, mustID(m2.ID), "After edit"))
		must(w.s.DeleteMessage(w.ctx, bv, act, mustID(m3.ID)))
		close(release)
		<-done

		if sendErr != nil {
			t.Fatalf("SendQueued: %v", sendErr)
		}
		if sent != 2 {
			t.Errorf("sent %d messages, want 2", sent)
		}
		got := ch.Sent()
		if len(got) != 2 {
			t.Fatalf("provider received %d messages: %+v", len(got), got)
		}
		if got[0].MessageID != mustID(m1.ID) || got[0].Text != "First" {
			t.Errorf("first sent %+v", got[0])
		}
		if got[1].MessageID != mustID(m2.ID) || got[1].Text != "After edit" {
			t.Errorf("second sent %+v, want edited text", got[1])
		}
	})
}

// A temporary error holds back only later messages in the same conversation;
// messages in other conversations still go out, and a permanent failure does
// not hold back later messages.
func TestOutboxKeepsOrderInAConversationAfterTemporaryError(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		bv := w.viewer(w.ben)
		w.inbound("+493023125842", "One")
		w.inbound("+493023125843", "Two")
		var conv1, conv2 int64
		for _, c := range w.only(bv, "waiting") {
			if c.Title == "+493023125842" {
				conv1 = mustID(c.ID)
			} else if c.Title == "+493023125843" {
				conv2 = mustID(c.ID)
			}
		}
		if conv1 == 0 || conv2 == 0 {
			t.Fatalf("missing conversations: %d %d", conv1, conv2)
		}

		a := must(w.s.Send(w.ctx, bv, act, conv1, SendInput{Body: "First"}))
		b := must(w.s.Send(w.ctx, bv, act, conv1, SendInput{Body: "Second"}))
		c := must(w.s.Send(w.ctx, bv, act, conv2, SendInput{Body: "Other"}))

		failFirst := true
		var seq int
		ch := &scriptedChannel{send: func(_ context.Context, m channel.Outbound) (string, error) {
			if failFirst && m.MessageID == mustID(a.ID) {
				return "", errors.New("timeout")
			}
			seq++
			return "p-" + idText(int64(seq)), nil
		}}
		w.s.Channels().Add(ch)

		if n := must(w.s.SendQueued(w.ctx)); n != 1 {
			t.Errorf("first pass sent %d, want 1 (only the other conversation)", n)
		}
		got := ch.Sent()
		if len(got) != 1 || got[0].MessageID != mustID(c.ID) {
			t.Fatalf("first pass sent %+v, want only %s", got, c.ID)
		}

		failFirst = false
		if n := must(w.s.SendQueued(w.ctx)); n != 2 {
			t.Errorf("second pass sent %d, want 2", n)
		}
		got = ch.Sent()
		if len(got) != 3 || got[1].MessageID != mustID(a.ID) || got[2].MessageID != mustID(b.ID) {
			t.Fatalf("sent order %+v, want %s then %s then %s", got, c.ID, a.ID, b.ID)
		}

		// A permanent refusal does not block a later message in the same conversation.
		d := must(w.s.Send(w.ctx, bv, act, conv1, SendInput{Body: "Refused"}))
		e := must(w.s.Send(w.ctx, bv, act, conv1, SendInput{Body: "After refusal"}))
		ch.send = func(_ context.Context, m channel.Outbound) (string, error) {
			if m.MessageID == mustID(d.ID) {
				return "", channel.Permanent(errors.New("rejected"))
			}
			seq++
			return "p-" + idText(int64(seq)), nil
		}
		if n := must(w.s.SendQueued(w.ctx)); n != 1 {
			t.Errorf("after permanent refusal sent %d, want 1", n)
		}
		got = ch.Sent()
		if len(got) != 4 || got[3].MessageID != mustID(e.ID) {
			t.Errorf("expected %s to go out after permanent failure, got %+v", e.ID, got)
		}
	})
}

// A late intermediate status report ("sent") does not overwrite a failed SMS
// or wipe its failure reason.
func TestLateSentReportDoesNotEraseFailedSMS(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		bv := w.viewer(w.ben)
		w.inbound("+493023125844", "Hello")
		convID := mustID(w.only(bv, "waiting")[0].ID)

		must(w.s.Send(w.ctx, bv, act, convID, SendInput{Body: "Your code is 1234"}))
		if n := must(w.s.SendQueued(w.ctx)); n != 1 {
			t.Fatalf("sent %d", n)
		}
		if err := w.s.Status(w.ctx, channel.Status{Channel: ChannelSMS, ProviderID: "p-1", State: channel.Failed, Reason: "expired"}); err != nil {
			t.Fatal(err)
		}
		if err := w.s.Status(w.ctx, channel.Status{Channel: ChannelSMS, ProviderID: "p-1", State: channel.Sent}); err != nil {
			t.Fatal(err)
		}
		page := must(w.s.Messages(w.ctx, bv, convID, 0, 0, 50))
		last := page.Items[len(page.Items)-1]
		if last.Delivery != DeliveryFailed || last.DeliveryError != "expired" {
			t.Errorf("after late sent report: delivery=%q error=%q, want failed/expired", last.Delivery, last.DeliveryError)
		}
	})
}

// last is the newest message of a conversation as its agent sees it.
func (w *smsWorld) last(v Viewer, conv int64) Message {
	w.t.Helper()
	items := must(w.s.Messages(w.ctx, v, conv, 0, 0, 50)).Items
	return items[len(items)-1]
}

// texts gives an SMS conversation of Ben's and a provider that answers with
// answer and counts what it took.
func (w *smsWorld) texts(from string, answer func() error) (Viewer, int64, *int) {
	w.t.Helper()
	took := new(int)
	w.s.Channels().Add(&scriptedChannel{send: func(context.Context, channel.Outbound) (string, error) {
		*took++
		return "p-1", answer()
	}})
	bv := w.viewer(w.ben)
	w.inbound(from, "Hello")
	return bv, mustID(w.only(bv, "waiting")[0].ID), took
}

func wantUnknown(t *testing.T, m Message) {
	t.Helper()
	if m.Delivery != DeliveryFailed || m.DeliveryError != DeliveryUnknown || m.EditableUntil != nil {
		t.Errorf("delivery %q, error %q, editable until %v: want failed, not known, not editable", m.Delivery, m.DeliveryError, m.EditableUntil)
	}
}

// Nobody gets a text twice: one that may have gone out is not sent again.
func TestATextWhoseFateIsUnknownIsNotSentAgain(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		bv, conv, took := w.texts("+493023125845", func() error { return channel.Unknown(errors.New("timeout")) })
		must(w.s.Send(w.ctx, bv, act, conv, SendInput{Body: "Your code is 1234"}))
		for range 3 {
			must(w.s.SendQueued(w.ctx))
		}
		if *took != 1 {
			t.Errorf("handed over %d times", *took)
		}
		wantUnknown(t, w.last(bv, conv))
	})
}

// The same when the server dies while a text is on its way: the next start
// does not send it again, and what waits behind it goes out.
func TestATextOnItsWayAsTheServerDiedIsNotSentAgain(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		died := make(chan struct{})
		bv, conv, took := w.texts("+493023125846", func() error { panic("the server dies") })
		must(w.s.Send(w.ctx, bv, act, conv, SendInput{Body: "First"}))
		go func() {
			defer close(died)
			defer func() { _ = recover() }()
			_, _ = w.s.SendQueued(w.ctx)
		}()
		<-died
		if m := w.last(bv, conv); m.Delivery != DeliveryQueued || m.EditableUntil != nil {
			t.Errorf("on its way: delivery %q, editable until %v", m.Delivery, m.EditableUntil)
		}
		second := must(w.s.Send(w.ctx, bv, act, conv, SendInput{Body: "Second"}))

		var got []int64
		next := make(chan struct{})
		o := w.s.o
		o.Channels = channel.NewRegistry()
		o.Channels.Add(&scriptedChannel{send: func(_ context.Context, m channel.Outbound) (string, error) {
			got = append(got, m.MessageID)
			close(next)
			return "p-2", nil
		}})
		w2 := New(o)
		ctx, cancel := context.WithCancel(w.ctx)
		done := make(chan struct{})
		go func() { defer close(done); w2.RunOutbox(ctx, time.Hour) }()
		<-next
		cancel()
		<-done
		if *took != 1 || len(got) != 1 || got[0] != mustID(second.ID) {
			t.Errorf("handed over %d times before and %v after the start, want only %s", *took, got, second.ID)
		}
		items := must(w.s.Messages(w.ctx, bv, conv, 0, 0, 50)).Items
		wantUnknown(t, items[len(items)-2])
		if items[len(items)-1].Delivery != DeliverySent {
			t.Errorf("the second: %q", items[len(items)-1].Delivery)
		}
	})
}

// The database takes nothing just as the provider took the text: it is
// stored later, not sent again.
func TestATextTheDatabaseDidNotNoteAsSentIsNotSentAgain(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		rename := func(from, to string) error {
			_, err := db.Exec(w.ctx, `ALTER TABLE `+from+` RENAME TO `+to)
			return err
		}
		bv, conv, took := w.texts("+493023125847", func() error { return rename("chat_messages", "chat_messages_away") })
		must(w.s.Send(w.ctx, bv, act, conv, SendInput{Body: "First"}))
		if _, err := w.s.SendQueued(w.ctx); err == nil {
			t.Fatal("no error without the table")
		}
		if err := rename("chat_messages_away", "chat_messages"); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			must(w.s.SendQueued(w.ctx))
		}
		if m := w.last(bv, conv); *took != 1 || m.Delivery != DeliverySent {
			t.Errorf("handed over %d times, delivery %q", *took, m.Delivery)
		}
	})
}

// The server stops while the provider has the text: the answer is waited
// for and kept.
func TestTheServersStopWaitsForTheAnswerToAText(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		ctx, cancel := context.WithCancel(w.ctx)
		var during error
		w.s.Channels().Add(&scriptedChannel{send: func(sendCtx context.Context, _ channel.Outbound) (string, error) {
			cancel()
			time.Sleep(50 * time.Millisecond)
			during = sendCtx.Err()
			return "p-1", during
		}})
		bv := w.viewer(w.ben)
		w.inbound("+493023125848", "Hello")
		conv := mustID(w.only(bv, "waiting")[0].ID)
		must(w.s.Send(w.ctx, bv, act, conv, SendInput{Body: "First"}))
		w.s.RunOutbox(ctx, time.Hour)
		if m := w.last(bv, conv); during != nil || m.Delivery != DeliverySent {
			t.Errorf("sending was cut off with %v, delivery %q", during, m.Delivery)
		}
	})
}

// Changed or deleted while the outbox already checks it: the new text goes
// out, or none.
func TestATextChangedWhileItIsCheckedGoesOutChanged(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		var change func()
		ch := &scriptedChannel{send: func(context.Context, channel.Outbound) (string, error) { return "p-1", nil }}
		w.s.Channels().Add(ch)
		bv := w.viewer(w.ben)
		w.inbound("+493023125849", "Hello")
		conv := mustID(w.only(bv, "waiting")[0].ID)
		first := must(w.s.Send(w.ctx, bv, act, conv, SendInput{Body: "Before"}))
		change = func() { must(w.s.Edit(w.ctx, bv, act, mustID(first.ID), "After")) }
		ch.asked = func() {
			if f := change; f != nil {
				change = nil
				f()
			}
		}
		must(w.s.SendQueued(w.ctx))
		second := must(w.s.Send(w.ctx, bv, act, conv, SendInput{Body: "Never mind"}))
		change = func() { must(w.s.DeleteMessage(w.ctx, bv, act, mustID(second.ID))) }
		must(w.s.SendQueued(w.ctx))
		if got := ch.Sent(); len(got) != 1 || got[0].Text != "After" {
			t.Errorf("sent %+v", got)
		}
	})
}
