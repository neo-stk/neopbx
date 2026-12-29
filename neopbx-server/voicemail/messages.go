package voicemail

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// RecordFormat is the format Asterisk records messages in: WAV with 16-bit
// PCM at 8 kHz, which Asterisk plays back and every browser plays.
const RecordFormat = "wav"

// recorded is a message Asterisk recorded, to be saved.
type recorded struct {
	name         string
	boxID        int64
	callID       string
	callerNumber string
	callerName   string
	callerExt    *int64
	at           time.Time
	// noTranscript: the message never gets a transcript.
	noTranscript bool
}

// protected reports whether a message from number never gets a transcript: an
// emergency number, a help line, or nobody can tell.
func (s *Service) protected(ctx context.Context, number string) bool {
	help, err := calling.CheckHelpLine(ctx, s.o.DB, number)
	if err == nil && !help {
		help, err = calling.CheckEmergencyNumber(ctx, s.o.DB, number)
	}
	if err != nil {
		logging.Logf("voicemail", "WARN: a message gets no transcript, since its caller's number could not be checked: %v", err)
	}
	return help || err != nil
}

// save stores a recorded message in the background: it does not need the
// call, which may have ended (the caller hung up after speaking).
func (s *Service) save(r recorded) {
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		ctx, cancel := context.WithTimeout(context.Background(), s.o.FetchTimeout+30*time.Second)
		defer cancel()
		if _, err := s.saveRecorded(ctx, r); err != nil {
			logging.Logf("voicemail", "WARN: the message of call %s was not saved: %v", r.callID, err)
		}
	}()
}

// errDiscarded marks a recording that was dropped on purpose: too short,
// a full box, a quota reached.
var errDiscarded = errors.New("voicemail: the recording was discarded")

// saveRecorded fetches a recording and stores it as a message of its box.
// It returns the message's id, 0 when the message went out by mail and was
// not kept.
func (s *Service) saveRecorded(ctx context.Context, r recorded) (int64, error) {
	s.mu.Lock()
	rec := s.recordings
	s.mu.Unlock()
	if rec == nil {
		return 0, errors.New("no link to Asterisk")
	}
	data, err := s.fetchComplete(ctx, rec, r.name)
	defer func() {
		dctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := rec.DeleteStoredRecording(dctx, r.name); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			logging.Logf("voicemail", "WARN: removing the recording %s from Asterisk: %v", r.name, err)
		}
	}()
	if err != nil {
		return 0, err
	}
	set, err := LoadSettings(ctx, s.o.DB)
	if err != nil {
		return 0, err
	}
	// Asterisk ends a recording at its maximum only to the whole second, so
	// it can run up to a second over (#573); the message keeps no more than
	// the limit
	if set.MaxMessageSeconds > 0 {
		data = wavTrim(data, time.Duration(set.MaxMessageSeconds)*time.Second)
	}
	duration, ok := wavDuration(data)
	if !ok {
		return 0, errors.New("the recording is no WAV file this server reads")
	}
	if duration < time.Duration(set.MinMessageSeconds)*time.Second || duration <= 0 {
		return 0, errDiscarded
	}
	box, err := GetBox(ctx, s.o.DB, r.boxID)
	if err != nil {
		return 0, err
	}
	full, err := s.full(ctx, s.o.DB, box, set, int64(len(data)))
	if err == nil && !full {
		full, err = s.noRoom(ctx, int64(len(data)))
	}
	if err != nil || full {
		if err == nil {
			err = errDiscarded
		}
		return 0, err
	}
	m := Message{BoxID: box.ID, CallID: r.callID, CallerNumber: r.callerNumber, CallerName: r.callerName, CallerExtensionID: r.callerExt,
		ReceivedAt: httpx.TimeOf(r.at), DurationMS: duration.Milliseconds(), SizeBytes: int64(len(data))}
	if m.file, err = s.newFile(ctx, box.ID); err != nil {
		return 0, err
	}
	if err := s.writeFile(m.file, data); err != nil {
		return 0, err
	}
	keep := true
	var id int64
	// With a transcriber that takes the message, the message waits for
	// its transcript and the mail waits with it (FinishTranscript).
	s.mu.Lock()
	tr := s.transcriber
	push := s.push
	s.mu.Unlock()
	m.NoTranscript = r.noTranscript || s.protected(ctx, r.callerNumber)
	transcribe := tr != nil && !m.NoTranscript && tr.Takes(box)
	if transcribe {
		m.TranscriptStatus, m.TranscriptAuto = TranscriptPending, true
		m.mailWaits = box.Delivery != DeliveryNone && box.Delivery != ""
	}
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if id, err = insertMessage(ctx, tx, m); err != nil {
			return err
		}
		m.ID = id
		mailed := false
		if !m.mailWaits {
			mailed, err = s.queueMail(ctx, tx, box, m, data, set)
			if err != nil {
				logging.Logf("voicemail", "WARN: the mail about message %d: %v", id, err)
				mailed = false
			}
		}
		details := map[string]any{"call_id": r.callID, "duration_ms": m.DurationMS, "mailed": mailed}
		if m.mailWaits {
			details["mail_waits_for_transcript"] = true
		}
		if mailed && goesWithMail(box, data, set) {
			keep = false
			if _, err := deleteMessage(ctx, tx, id); err != nil {
				return err
			}
			details["deleted_after_mail"] = true
		}
		return s.writeAudit(ctx, tx, "voicemail.message_received", box, details)
	})
	if err != nil {
		s.removeFile(m.file)
		return 0, err
	}
	if !keep {
		s.removeFile(m.file)
		id = 0
	}
	s.wakeMail()
	s.Changed()
	if keep && transcribe {
		s.mu.Lock()
		snap := s.snap
		s.mu.Unlock()
		tr.Queue(m, box, s.player(snap, box).Languages[0])
	}
	if keep {
		s.PublishMessageCreated(ctx, box.ID, id)
	}
	if keep && push != nil {
		push(box.ID, id, s.Now())
	}
	return id, nil
}

// fetchComplete reads a recording once Asterisk has finished writing it:
// Asterisk writes the WAV header's sizes when it closes the file, which
// after a hang-up can come a moment after the call ended.
func (s *Service) fetchComplete(ctx context.Context, rec Recordings, name string) ([]byte, error) {
	deadline := time.Now().Add(s.o.FetchTimeout)
	wait := 50 * time.Millisecond
	var last error
	for {
		data, err := readStored(ctx, rec, name)
		if err == nil && wavComplete(data) {
			return data, nil
		}
		if err != nil {
			last = err
		} else {
			last = errors.New("the recording is not complete")
		}
		if time.Now().After(deadline) {
			return nil, last
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
		if wait < time.Second {
			wait *= 2
		}
	}
}

// wavChunk finds a chunk of a RIFF WAVE file: where its body starts and
// the size its header says.
func wavChunk(data []byte, want string) (int, int, bool) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return 0, 0, false
	}
	for p := 12; p+8 <= len(data); {
		id := string(data[p : p+4])
		size := int(binary.LittleEndian.Uint32(data[p+4 : p+8]))
		if id == want {
			return p + 8, size, true
		}
		p += 8 + size + size%2
	}
	return 0, 0, false
}

// wavComplete reports whether a WAV file has its final sizes: a data
// chunk whose size the file holds.
func wavComplete(data []byte) bool {
	start, size, ok := wavChunk(data, "data")
	return ok && size > 0 && start+size <= len(data)
}

// wavDuration reads how long a PCM WAV file plays.
func wavDuration(data []byte) (time.Duration, bool) {
	f, fsize, ok := wavChunk(data, "fmt ")
	if !ok || fsize < 16 || f+16 > len(data) {
		return 0, false
	}
	byteRate := int(binary.LittleEndian.Uint32(data[f+8 : f+12]))
	_, size, ok := wavChunk(data, "data")
	if !ok || byteRate <= 0 {
		return 0, false
	}
	return time.Duration(int64(size) * int64(time.Second) / int64(byteRate)), true
}

// wavTrim cuts a PCM WAV file after max: the audio ends there, whole
// sample frames, and the sizes of the RIFF and data chunks say so. A file
// no longer than max, or one it cannot read, comes back as it is.
func wavTrim(data []byte, max time.Duration) []byte {
	f, fsize, ok := wavChunk(data, "fmt ")
	if !ok || fsize < 16 || f+16 > len(data) {
		return data
	}
	byteRate := int64(binary.LittleEndian.Uint32(data[f+8 : f+12]))
	block := int64(binary.LittleEndian.Uint16(data[f+12 : f+14]))
	start, size, ok := wavChunk(data, "data")
	if !ok || byteRate <= 0 || block <= 0 || start+size > len(data) {
		return data
	}
	keep := byteRate * int64(max) / int64(time.Second) / block * block
	if keep >= int64(size) {
		return data
	}
	out := append([]byte(nil), data[:start+int(keep)]...)
	binary.LittleEndian.PutUint32(out[start-4:start], uint32(keep))
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8))
	return out
}

// full reports whether a box takes no more messages: it holds as many as
// it may keep, or the server reached its voicemail quota.
func (s *Service) full(ctx context.Context, q store.Querier, b Box, set Settings, extra int64) (bool, error) {
	max := b.MaxMessages
	if max <= 0 {
		max = set.MaxMessages
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM voicemail_messages WHERE box_id = ?`, b.ID).Scan(&n); err != nil {
		return false, err
	}
	if n >= max {
		return true, nil
	}
	if set.QuotaBytes > 0 {
		used, _, err := usage(ctx, q)
		if err != nil {
			return false, err
		}
		if used+extra > set.QuotaBytes {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) wakeMail() {
	s.mu.Lock()
	m := s.mailer
	s.mu.Unlock()
	if m != nil {
		m.Wake()
	}
}

// The states of a message's transcript.
const (
	TranscriptNone    = ""
	TranscriptPending = "pending"
	TranscriptDone    = "done"
	TranscriptFailed  = "failed"
)

// FinishTranscript stores a message's transcript and its state (done,
// failed, or none when the speech part gave up without trying) and sends
// the mail that waited for it, with the text. A message whose box deletes
// messages once mailed is deleted then. A message that is gone is no
// error.
func (s *Service) FinishTranscript(ctx context.Context, id int64, text, state string) error {
	if state == TranscriptFailed || state == TranscriptNone {
		text = ""
	}
	var remove string
	var boxID int64
	// The mail takes the recording along, which may have to come from the
	// archive: read before the transaction. nil when it cannot be read: the
	// mail goes without it, and the message stays
	var data []byte
	if m, err := GetMessage(ctx, s.o.DB, id); err == nil {
		var waits int
		if err := s.o.DB.QueryRow(ctx, `SELECT mail_waits FROM voicemail_messages WHERE id = ?`, id).Scan(&waits); err == nil && waits != 0 {
			if data, err = s.readMessage(ctx, m); err != nil {
				logging.Logf("voicemail", "WARN: the mail about message %d goes without its recording: %v", id, err)
			}
		}
	}
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		m, err := GetMessage(ctx, tx, id)
		if errors.Is(err, ErrMessageNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		boxID = m.BoxID
		var waits int
		if err := tx.QueryRow(ctx, `SELECT mail_waits FROM voicemail_messages WHERE id = ?`, id).Scan(&waits); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE voicemail_messages SET transcript = ?, transcript_status = ?, mail_waits = 0 WHERE id = ?`,
			text, state, id); err != nil {
			return err
		}
		if waits == 0 {
			return nil
		}
		m.Transcript, m.TranscriptStatus = text, state
		box, err := GetBox(ctx, tx, m.BoxID)
		if err != nil {
			return err
		}
		set, err := LoadSettings(ctx, tx)
		if err != nil {
			return err
		}
		mailed, err := s.queueMail(ctx, tx, box, m, data, set)
		if err != nil {
			logging.Logf("voicemail", "WARN: the mail about message %d: %v", id, err)
			return nil
		}
		details := map[string]any{"message_id": idText(id), "transcript": state}
		if mailed && goesWithMail(box, data, set) {
			if remove, err = deleteMessage(ctx, tx, id); err != nil {
				return err
			}
			details["deleted_after_mail"] = true
		}
		if !mailed {
			return nil
		}
		return s.writeAudit(ctx, tx, "voicemail.message_mailed", box, details)
	})
	if err != nil {
		return err
	}
	if remove != "" {
		s.removeFile(remove)
	}
	s.wakeMail()
	s.Changed()
	if boxID != 0 {
		if remove != "" {
			s.PublishMessageDeleted(ctx, boxID, id)
		} else {
			s.PublishMessageUpdated(ctx, boxID, id)
		}
	}
	return nil
}

// readMessage reads a message's file.
func (s *Service) readMessage(ctx context.Context, m Message) ([]byte, error) {
	f, err := s.ReadMessageFile(ctx, m)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// PendingTranscripts lists the messages whose transcript was asked for
// and not finished, oldest first: after a restart the speech part asks
// again.
func PendingTranscripts(ctx context.Context, q store.Querier, limit int) ([]Message, error) {
	rows, err := q.Query(ctx, `SELECT `+messageColumns+` FROM voicemail_messages m WHERE m.transcript_status = ? ORDER BY m.id LIMIT ?`,
		TranscriptPending, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SetHeard marks a message heard or new in the transaction.
func SetHeard(ctx context.Context, tx *store.Tx, m Message, heard bool, by int64, now time.Time) error {
	return setHeard(ctx, tx, m.ID, heard, by, now)
}

// DeleteMessage removes a message in the transaction and returns its file,
// which RemoveFiles removes after the commit.
func DeleteMessage(ctx context.Context, tx *store.Tx, m Message) (string, error) {
	return deleteMessage(ctx, tx, m.ID)
}

// RemoveFiles removes files of deleted messages and greetings once the
// transaction that deleted them is committed, and sets the lamps.
func (s *Service) RemoveFiles(files ...string) {
	for _, f := range files {
		if f != "" {
			s.removeFile(f)
		}
	}
	s.Changed()
}

// MessageData reads a message's recording, from its copy in the archive when
// the file is gone (fromCopy). That may take as long as the target does, so
// nobody calls it inside a transaction.
func (s *Service) MessageData(ctx context.Context, m Message) ([]byte, error) {
	return s.readMessage(ctx, m)
}

// CopyMessage puts a copy of a message into another box (forward) and
// returns the new message. data is its recording (MessageData). The file is
// written before the row; the caller removes it when the transaction fails.
func (s *Service) CopyMessage(ctx context.Context, tx *store.Tx, m Message, data []byte, to Box, now time.Time) (Message, string, error) {
	if to.ID == m.BoxID {
		return Message{}, "", ErrTargetBox
	}
	set, err := LoadSettings(ctx, tx)
	if err != nil {
		return Message{}, "", err
	}
	if full, err := s.full(ctx, tx, to, set, m.SizeBytes); err != nil {
		return Message{}, "", err
	} else if full {
		return Message{}, "", ErrBoxFull
	}
	if full, err := s.noRoom(ctx, m.SizeBytes); err != nil {
		return Message{}, "", err
	} else if full {
		return Message{}, "", ErrBoxFull
	}
	c := m
	c.ID, c.BoxID, c.CallID, c.HeardAt, c.Heard = 0, to.ID, m.CallID, nil, false
	from := m.BoxID
	c.ForwardedFromBoxID = &from
	c.Transcript, c.TranscriptStatus, c.TranscriptAuto = "", "", false
	if c.file, err = s.newFile(ctx, to.ID); err != nil {
		return Message{}, "", err
	}
	if err := s.writeFile(c.file, data); err != nil {
		return Message{}, "", err
	}
	id, err := insertMessage(ctx, tx, c)
	if err != nil {
		return Message{}, c.file, err
	}
	if m.Transcript != "" {
		if _, err := tx.Exec(ctx, `UPDATE voicemail_messages SET transcript = ?, transcript_status = ? WHERE id = ?`, m.Transcript, m.TranscriptStatus, id); err != nil {
			return Message{}, c.file, err
		}
		c.Transcript, c.TranscriptStatus = m.Transcript, m.TranscriptStatus
	}
	c.ID = id
	return c, c.file, nil
}

// MoveMessage gives a message to another box; the file stays where it is. Its
// copy in the archive gets the name of the new box soon after (FollowMoves,
// which the caller asks for with Moved once the transaction is through).
func MoveMessage(ctx context.Context, tx *store.Tx, s *Service, m Message, to Box) error {
	if to.ID == m.BoxID {
		return ErrTargetBox
	}
	set, err := LoadSettings(ctx, tx)
	if err != nil {
		return err
	}
	if full, err := s.full(ctx, tx, to, Settings{MaxMessages: set.MaxMessages}, 0); err != nil {
		return err
	} else if full {
		return ErrBoxFull
	}
	_, err = tx.Exec(ctx, `UPDATE voicemail_messages SET box_id = ? WHERE id = ?`, to.ID, m.ID)
	return err
}

// callerNumberOf is the number a message keeps of its caller: the
// extension's number for an internal caller, the E.164 number for an
// outside one, "" for a hidden number.
func callerNumberOf(from string, anonymous bool) string {
	if anonymous {
		return ""
	}
	return strings.TrimSpace(from)
}
