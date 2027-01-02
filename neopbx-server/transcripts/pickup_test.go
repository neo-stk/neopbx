package transcripts

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/speech"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

func waitUntil(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A temporary database error during startup recovery does not strand pending
// speech jobs: recovery tries again once the database answers.
func TestRecoveryRetriesAfterATemporaryReadError(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), func(s *speech.Settings) {
		s.TranscribeRecordings = true
	})
	e.close()

	ext := e.extension("201", 1)
	b := e.box(ext, 1, voicemail.DeliveryNotify)
	msg := e.message(b, 800, "")
	recID := e.recording(1)
	if _, err := e.db.Exec(e.ctx, `UPDATE recordings SET transcript_state = 'pending' WHERE id = ?`, recID); err != nil {
		t.Fatal(err)
	}

	if _, err := e.db.Exec(e.ctx, `ALTER TABLE voicemail_messages RENAME TO voicemail_messages_away`); err != nil {
		t.Fatal(err)
	}
	e.start()
	time.Sleep(200 * time.Millisecond)
	if _, err := e.db.Exec(e.ctx, `ALTER TABLE voicemail_messages_away RENAME TO voicemail_messages`); err != nil {
		t.Fatal(err)
	}

	waitUntil(t, 15*time.Second, "recovered voicemail and recording", func() bool {
		m, err := voicemail.GetMessage(e.ctx, e.db, msg.ID)
		if err != nil || m.TranscriptStatus != voicemail.TranscriptDone {
			return false
		}
		st, _ := e.recordingState(recID)
		return st == recording.TranscriptDone
	})
}

// More than MaxQueue pending jobs left across a restart are refilled as the
// queue drains instead of stranding the overflow or abandoning voicemails, and
// the queue keeps room for a message that comes in meanwhile.
func TestRecoveryRefillsWhenMoreThanMaxQueueJobsWait(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), func(s *speech.Settings) {
		s.TranscribeRecordings = true
	})
	e.close()

	ext := e.extension("201", 1)
	b := e.box(ext, 1, voicemail.DeliveryNotify)
	rel := fmt.Sprintf("voicemail/messages/%d/shared.wav", b.ID)
	wav := audio.WAVFromPCM(8000, tone(800, 100*time.Millisecond))
	e.write(rel, wav)

	const vmTotal = MaxQueue + 3
	now := store.TimeValue(time.Now())
	if err := e.db.InTx(e.ctx, func(tx *store.Tx) error {
		for range vmTotal {
			if _, err := tx.Exec(e.ctx, `INSERT INTO voicemail_messages (box_id, caller_number, received_at, duration_ms, size_bytes, file,
				transcript, transcript_status, mail_waits) VALUES (?, '+493023125017', ?, 100, ?, ?, '', ?, 1)`,
				b.ID, now, len(wav), rel, voicemail.TranscriptPending); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var recIDs []string
	for range 3 {
		id := e.recording(1)
		recIDs = append(recIDs, id)
	}
	if _, err := e.db.Exec(e.ctx, `UPDATE recordings SET transcript_state = 'pending'`); err != nil {
		t.Fatal(err)
	}

	var fullest atomic.Int64
	stop := make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
				e.svc.mu.Lock()
				fullest.Store(max(fullest.Load(), int64(len(e.svc.queue))))
				e.svc.mu.Unlock()
			}
		}
	}()
	e.start()
	waitUntil(t, 60*time.Second, "all overflow voicemails and recordings to finish", func() bool {
		var vmDone, recDone int
		if err := e.db.QueryRow(e.ctx, `SELECT COUNT(*) FROM voicemail_messages WHERE transcript_status = ?`, voicemail.TranscriptDone).Scan(&vmDone); err != nil {
			return false
		}
		if err := e.db.QueryRow(e.ctx, `SELECT COUNT(*) FROM recordings WHERE transcript_state = ?`, recording.TranscriptDone).Scan(&recDone); err != nil {
			return false
		}
		return vmDone == vmTotal && recDone == len(recIDs)
	})
	close(stop)
	<-watched
	if n := fullest.Load(); n == 0 || n > pickUpTo {
		t.Errorf("the queue held up to %d of those left, want at most %d", n, pickUpTo)
	}
	var abandoned int
	if err := e.db.QueryRow(e.ctx, `SELECT COUNT(*) FROM voicemail_messages WHERE transcript_status = ?`, voicemail.TranscriptNone).Scan(&abandoned); err != nil {
		t.Fatal(err)
	}
	if abandoned != 0 {
		t.Errorf("%d voicemails were abandoned during recovery", abandoned)
	}
}
