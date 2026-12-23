package transcripts

import (
	"errors"
	"fmt"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

func (e *env) boxWith(number, value string) voicemail.Box {
	e.t.Helper()
	b := e.box(e.extension(number, 1), 1, voicemail.DeliveryNotify)
	e.exec(`UPDATE voicemail_boxes SET transcripts = ? WHERE id = ?`, value, b.ID)
	b.Transcripts = value
	return b
}

// Which voicemail messages get a transcript: the mailbox's own setting wins
// over the server's, and a message of an emergency call or a help line gets
// none, also not on request (#2843).
func TestWhichVoicemailGetsATranscript(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		e := newEnv(t, db, nil)
		n := 200
		for _, tc := range []struct {
			name        string
			server      bool
			box, change string
			auto        bool
			err         error
		}{
			{"the server's setting, on", true, calling.TranscriptsServer, "", true, nil},
			{"the server's setting, off", false, calling.TranscriptsServer, "", false, nil},
			{"on wins over the server", false, calling.TranscriptsOn, "", true, nil},
			{"off wins over the server", true, calling.TranscriptsOff, "", false, ErrBoxOff},
			{"a protected message", true, calling.TranscriptsOn, `UPDATE voicemail_messages SET no_transcript = 1 WHERE id = ?`, false, ErrProtectedCall},
			{"from a help line, stored before", true, calling.TranscriptsOn, `UPDATE voicemail_messages SET caller_number = '116123' WHERE id = ?`, false, ErrProtectedCall},
			{"from an emergency number", true, calling.TranscriptsOn, `UPDATE voicemail_messages SET caller_number = '112' WHERE id = ?`, false, ErrProtectedCall},
			{"of an emergency call", true, calling.TranscriptsOn, `UPDATE voicemail_messages SET call_id = 'e1' WHERE id = ?`, false, ErrProtectedCall},
			{"of a call to a help line", true, calling.TranscriptsOn, `UPDATE voicemail_messages SET call_id = 'h1' WHERE id = ?`, false, ErrProtectedCall},
		} {
			t.Run(tc.name, func(t *testing.T) {
				n++
				set := e.svc.Settings()
				set.TranscribeVoicemail = tc.server
				e.svc.Apply(set)
				b := e.boxWith(fmt.Sprint(n), tc.box)
				m := e.message(b, 300, "from before")
				if n == 201 {
					now := m.ReceivedAt.Time
					e.exec(`INSERT INTO calls (id, department_id, direction, emergency, started_at) VALUES ('e1', 1, 'emergency', 1, ?)`, store.TimeValue(now))
					e.exec(`INSERT INTO calls (id, department_id, direction, help_line, started_at) VALUES ('h1', 1, 'outbound', 1, ?)`, store.TimeValue(now))
				}
				if tc.change != "" {
					e.exec(tc.change, m.ID)
				}
				if auto, err := e.svc.messageAllowed(e.ctx, e.db, m.ID); auto != tc.auto || !errors.Is(err, tc.err) {
					t.Errorf("%v, %v; want %v, %v", auto, err, tc.auto, tc.err)
				}
				if got := (voicemailSeam{e.svc}).Takes(b); got != (tc.auto || tc.change != "") {
					t.Errorf("a new message is taken: %v", got)
				}
				if tc.err != nil {
					if _, err := e.svc.AskTranscript(e.ctx, SourceVoicemail, fmt.Sprint(m.ID)); !errors.Is(err, tc.err) {
						t.Errorf("a request answers %v, want %v", err, tc.err)
					}
				}
			})
		}
	})
}

// A transcript that waits when its mailbox is switched off is not made: the
// mail goes out without it, and a text from before stays. One somebody
// asked for goes on when only the server's setting goes off.
func TestAMailboxSwitchedOffStopsWhatWaits(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	block := make(chan struct{})
	e.stt.mu.Lock()
	e.stt.block = block
	e.stt.mu.Unlock()
	busy, off, server := e.boxWith("201", "on"), e.boxWith("202", "on"), e.boxWith("203", "server")
	seam := voicemailSeam{e.svc}
	queue := func(b voicemail.Box, text string) voicemail.Message {
		m := e.message(b, 300, text)
		m.TranscriptAuto = true
		seam.Queue(m, b, "en")
		return m
	}
	// This one is with the engine when its mailbox goes off
	running := queue(busy, "")
	e.until("the first job", func() bool { return e.stt.running.Load() == 1 })
	waiting, kept, follows := queue(off, ""), queue(off, "from before"), queue(server, "")
	asked := e.message(server, 300, "")
	if _, err := e.svc.AskTranscript(e.ctx, SourceVoicemail, fmt.Sprint(asked.ID)); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE voicemail_boxes SET transcripts = 'off' WHERE id IN (?, ?)`, busy.ID, off.ID)
	set := e.svc.Settings()
	set.TranscribeVoicemail = false
	e.svc.Apply(set)
	close(block)
	e.until("an empty queue", func() bool { q, _ := e.svc.QueueList(); return len(q) == 0 })
	for _, tc := range []struct {
		name, state, text string
		id                int64
	}{
		{"with the engine", voicemail.TranscriptNone, "", running.ID},
		{"waiting", voicemail.TranscriptNone, "", waiting.ID},
		{"with a text from before", voicemail.TranscriptDone, "from before", kept.ID},
		{"of a mailbox that follows the server", voicemail.TranscriptNone, "", follows.ID},
		{"asked for", voicemail.TranscriptDone, "low", asked.ID},
	} {
		m, err := voicemail.GetMessage(e.ctx, e.db, tc.id)
		if err != nil || m.TranscriptStatus != tc.state || m.Transcript != tc.text {
			t.Errorf("%s: %q %q (%v)", tc.name, m.TranscriptStatus, m.Transcript, err)
		}
	}
	if n := len(e.mail.mails()); n != 4 {
		t.Errorf("%d mails, want 4", n)
	}
	var rows int
	if err := e.db.QueryRow(e.ctx, `SELECT COUNT(*) FROM speech_results WHERE voicemail_message_id = ?`, running.ID).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("the engine's words are kept: %d (%v)", rows, err)
	}
}
