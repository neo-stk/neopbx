package voicemail

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// fakeMailer keeps the messages it was asked to mail about.
type fakeMailer struct {
	mu   sync.Mutex
	sent []Message
}

func (f *fakeMailer) Queue(ctx context.Context, q store.Querier, b Box, m Message, wav []byte, set Settings) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(wav) == 0 {
		return false, nil
	}
	f.sent = append(f.sent, m)
	return true, nil
}

func (f *fakeMailer) Wake() {}

func (f *fakeMailer) mails() []Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Message(nil), f.sent...)
}

// fakeTranscriber takes every message when on and keeps what it was
// asked for.
type fakeTranscriber struct {
	mu     sync.Mutex
	on     bool
	queued []Message
	langs  []string
}

func (f *fakeTranscriber) Takes(b Box) bool { return f.on }

func (f *fakeTranscriber) Queue(m Message, b Box, language string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queued = append(f.queued, m)
	f.langs = append(f.langs, language)
}

func (h *harness) leaveMessage(callee extension, caller *fake.Phone) Message {
	h.t.Helper()
	caller.Dial(callee.number)
	h.advance(30 * time.Second)
	h.advance(10 * time.Second)
	caller.HangUp()
	h.until("the message", func() bool { return len(h.messages(h.box(callee))) == 1 })
	return h.messages(h.box(callee))[0]
}

func TestTheMailWaitsForTheTranscript(t *testing.T) {
	h := newHarness(t)
	mailer := &fakeMailer{}
	tr := &fakeTranscriber{on: true}
	h.svc.SetMailer(mailer)
	h.svc.SetTranscriber(tr)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	m := h.leaveMessage(bob, a1)
	if m.TranscriptStatus != TranscriptPending {
		t.Fatalf("transcript state %q, want pending", m.TranscriptStatus)
	}
	// The message is saved first, and queued right after that
	asked := func() (int, []string) {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		return len(tr.queued), append([]string(nil), tr.langs...)
	}
	h.until("the message queued for its transcript", func() bool { n, _ := asked(); return n > 0 })
	queued, langs := asked()
	if n := len(mailer.mails()); n != 0 {
		t.Fatalf("%d mails went out before the transcript", n)
	}
	if queued != 1 || langs[0] != "en" {
		t.Fatalf("queued %d with %v", queued, langs)
	}
	// The speech part finishes; the mail goes out with the text.
	if err := h.svc.FinishTranscript(h.ctx, m.ID, "Hello Bob, please call me back.", TranscriptDone); err != nil {
		t.Fatal(err)
	}
	sent := mailer.mails()
	if len(sent) != 1 || sent[0].Transcript != "Hello Bob, please call me back." {
		t.Fatalf("mails %+v", sent)
	}
	got, err := GetMessage(h.ctx, h.db, m.ID)
	if err != nil || got.Transcript != "Hello Bob, please call me back." || got.TranscriptStatus != TranscriptDone {
		t.Fatalf("stored %+v %v", got, err)
	}
	if !h.audited("voicemail.message_mailed") {
		t.Fatal("no audit entry for the mail")
	}
	// A second finish (a transcript made again on request) sends no
	// second mail.
	if err := h.svc.FinishTranscript(h.ctx, m.ID, "Hello Bob.", TranscriptDone); err != nil {
		t.Fatal(err)
	}
	if n := len(mailer.mails()); n != 1 {
		t.Fatalf("%d mails after a second transcript", n)
	}
	// After a restart the message would be found again while pending.
	pend, err := PendingTranscripts(h.ctx, h.db, 10)
	if err != nil || len(pend) != 0 {
		t.Fatalf("pending %v %v", pend, err)
	}
}

func TestAFailedTranscriptStillSendsTheMail(t *testing.T) {
	h := newHarness(t)
	mailer := &fakeMailer{}
	h.svc.SetMailer(mailer)
	h.svc.SetTranscriber(&fakeTranscriber{on: true})
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	m := h.leaveMessage(bob, a1)
	pend, err := PendingTranscripts(h.ctx, h.db, 10)
	if err != nil || len(pend) != 1 || pend[0].ID != m.ID {
		t.Fatalf("pending %v %v", pend, err)
	}
	if err := h.svc.FinishTranscript(h.ctx, m.ID, "ignored", TranscriptFailed); err != nil {
		t.Fatal(err)
	}
	sent := mailer.mails()
	if len(sent) != 1 || sent[0].Transcript != "" {
		t.Fatalf("mails %+v", sent)
	}
}

func TestWithoutATranscriberTheMailGoesAtOnce(t *testing.T) {
	h := newHarness(t)
	mailer := &fakeMailer{}
	tr := &fakeTranscriber{on: false}
	h.svc.SetMailer(mailer)
	h.svc.SetTranscriber(tr)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	m := h.leaveMessage(bob, a1)
	if m.TranscriptStatus != TranscriptNone || len(mailer.mails()) != 1 || len(tr.queued) != 0 {
		t.Fatalf("state %q, %d mails, %d queued", m.TranscriptStatus, len(mailer.mails()), len(tr.queued))
	}
}

func TestNewVoicemailNotifiesAfterCommit(t *testing.T) {
	h := newHarness(t)
	type notice struct{ box, message int64 }
	got := make(chan notice, 1)
	h.svc.SetPush(func(box, message int64, _ time.Time) {
		if _, err := GetMessage(h.ctx, h.db, message); err != nil {
			t.Errorf("notified before message commit: %v", err)
		}
		got <- notice{box, message}
	})
	callee, _ := h.extension("202", "Callee Example", "b1", fake.Behaviour{})
	box := h.box(callee)
	message, err := h.svc.saveRecorded(h.ctx, recorded{name: "test-message", boxID: box.ID, callID: "example", at: start})
	if err != nil {
		t.Fatal(err)
	}

	select {
	case got := <-got:
		if got.message != message || got.box != box.ID {
			t.Fatalf("wrong voicemail notification: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("voicemail push notification never ran")
	}
}
