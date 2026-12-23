package recording

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// ReasonFlowMessage is a message a caller left at a call flow's record
// step. It is a recording like any other: encrypted, kept, archived, shown
// and deleted by the same rules (#546).
const ReasonFlowMessage = "call_flow_message"

// Message is what a caller said at a call flow's record step.
type Message struct {
	// ID is the recording's id (NewMessageID); Track the name of
	// Asterisk's recording.
	ID, Track string
	CallID    string
	// DepartmentID is the flow's department: the message was left there,
	// whichever department the call began in.
	DepartmentID string
	Direction    string
	TrunkID      string
	// From is the caller, To the flow.
	From, To      CallParty
	At, End       time.Time
	RetentionDays int
}

// NewMessageID makes the id of a message before Asterisk records it, so
// the name of Asterisk's recording can hold it.
func NewMessageID() string { return newID() }

var messageID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// IsMessageID reports whether s has the form of a recording's id.
func IsMessageID(s string) bool { return messageID.MatchString(s) }

// Why a message may not be recorded.
const (
	MessageRefused     = "refused"      // the call is one nobody may record
	MessageStorageFull = "storage_full" // the storage has no room
	MessageNoNotice    = "notice_failed"
)

// MessagePlan is what the rules say about a message a caller is about to
// leave.
type MessagePlan struct {
	// Refused says why nothing may be recorded, "" when it may.
	Refused string
	// Notice is the media the caller hears first when a rule for the call
	// asks for an announcement. ObjectionKey, pressed while it plays, keeps
	// the message from being recorded; with ConsentKey only that key lets
	// it be recorded.
	Notice                   []string
	ObjectionKey, ConsentKey string
	RetentionDays            int
}

// PlanMessage asks the rules about a message the caller of c is about to
// leave in a department. An emergency call, a call to a help line, a fax
// and a caller whose extension others may not record are refused; a full
// storage takes no message.
func (s *Service) PlanMessage(c *engine.Call, departmentID string) MessagePlan {
	rec := c.Record()
	if c.HelpLine() || c.FaxCall() || rec.Emergency {
		return MessagePlan{Refused: MessageRefused}
	}
	f := Facts{Direction: string(rec.Direction), TrunkID: rec.TrunkID, DepartmentID: departmentID}
	if s.queuesOf != nil {
		f.QueueIDs = s.queuesOf(rec)
	}
	ext := c.LineCaller().ExtensionID
	if ext != "" {
		p := Party{ExtensionID: ext}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		if x, err := c.Directory().Extension(ctx, ext); err == nil {
			p.DepartmentID = x.DepartmentID
		}
		cancel()
		f.Parties = []Party{p}
	}
	d := Decide(s.rules(), f)
	if !d.MayStart("") {
		return MessagePlan{Refused: MessageRefused}
	}
	if !s.MayRecord() {
		s.storageFullHit()
		return MessagePlan{Refused: MessageStorageFull}
	}
	p := MessagePlan{}
	if w := d.Winners[ext]; w != nil {
		p.RetentionDays = w.RetentionDays
	}
	key := ""
	switch d.Announcement {
	case AnnounceNotice:
		key = "recording.notice"
	case AnnounceNoticeKey:
		key, p.ObjectionKey = "recording.notice_key", d.ObjectionKey
	case AnnounceNoticeOptIn:
		key, p.ConsentKey = "recording.ask_key", d.ObjectionKey
	}
	if key == "" {
		return p
	}
	media, err := s.notice(key, d.ObjectionKey)
	if err != nil || len(media) == 0 {
		// A notice the law asks for that cannot play: no recording
		c.Logger().Warn("the recording notice did not resolve; the message is not recorded", "prompt", key, "err", err)
		return MessagePlan{Refused: MessageNoNotice}
	}
	if p.ConsentKey != "" {
		media = append(media, consentPause)
	}
	p.Notice = media
	return p
}

// keepMessage and dropTrack are messages of the service's queue: they run
// one after the other in Run, like the spans, so neither meets recover or
// each other half way.
type keepMessage struct {
	m    Message
	done chan error
}

type dropTrack struct{ track string }

// KeepMessage makes a recording of a message Asterisk recorded and answers
// once its file is ready. Asterisk's copy stays, so the flow can play the
// message back to the caller, until DropCopy. When ctx ends first the
// recording is made all the same.
func (s *Service) KeepMessage(ctx context.Context, m Message) error {
	if !IsMessageID(m.ID) || m.Track == "" {
		return errors.New("recording: a message needs an id and a track")
	}
	done := make(chan error, 1)
	s.enqueue(keepMessage{m: m, done: done})
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// DropCopy removes Asterisk's copy of a kept message once its call is over.
func (s *Service) DropCopy(track string) { s.enqueue(dropTrack{track}) }

func (s *Service) handleMessage(ctx context.Context, m Message) error {
	st := started{ID: m.ID, CallID: m.CallID, DepartmentID: m.DepartmentID, Direction: m.Direction, TrunkID: m.TrunkID,
		From: m.From, To: m.To, Reason: ReasonFlowMessage, At: m.At, Tracks: []string{m.Track}}
	if m.From.ExtensionID != "" {
		st.Extensions = []string{m.From.ExtensionID}
	}
	if err := insert(ctx, s.o.Store, st, s.o.Now()); err != nil {
		return err
	}
	// From here on a server that stops finishes it at its next start
	// (recover)
	if err := writeEnd(ctx, s.o.Store, ended{ID: m.ID, At: m.End}); err != nil {
		return err
	}
	err := s.makeFile(ctx, m.ID, []trackInfo{{Name: m.Track}}, m.RetentionDays, m.At, m.End, 0, true)
	if err != nil {
		_, _ = s.o.Store.Exec(ctx, `UPDATE recordings SET state = ?, error = ? WHERE id = ?`, StateFailed, errorCode(err), m.ID)
	}
	s.CheckStorage(ctx)
	return err
}

func (s *Service) removeTrack(ctx context.Context, track string) {
	port := s.recordings()
	if port == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := port.DeleteStoredRecording(ctx, track); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
		s.log.Warn("could not remove Asterisk's copy of a message", "track", track, "err", err)
	}
}
