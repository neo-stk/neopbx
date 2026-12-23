package recording

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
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
	// NoTranscript: the caller may be the emergency service calling back.
	NoTranscript bool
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

// MessageNotKept is a message whose recording or file did not work.
const MessageNotKept = "not_kept"

// LostMessage is a message a caller left, or was about to leave, that is not
// there because something on the server failed (#2828). One the rules or the
// caller refused is not lost.
type LostMessage struct {
	CallID, Flow string
	// Why is MessageStorageFull, MessageNoNotice or MessageNotKept.
	Why string
	At  time.Time
}

// lostCodes are the events that tell the administrators.
var lostCodes = map[string]string{MessageStorageFull: eventlog.CodeMessageNoRoom, MessageNoNotice: eventlog.CodeMessageNoNotice,
	MessageNotKept: eventlog.CodeMessageLost}

// maxLost bounds the lost messages that wait for their event.
const maxLost = 1000

// MessageLost writes a lost message into the event log, which Admin home
// counts. It only queues.
func (s *Service) MessageLost(m LostMessage) { s.enqueue(m) }

// tellLost writes the events of lost messages. What the database refuses
// waits for the next time: a message whose row it refused is lost because
// of that.
func (s *Service) tellLost(ctx context.Context) {
	for len(s.lost) > 0 {
		m := s.lost[0]
		if err := eventlog.Write(ctx, s.o.Store, lostCodes[m.Why], map[string]string{"flow": m.Flow, "call_id": m.CallID}, m.At); err != nil {
			s.log.Warn("could not write a lost message into the event log; it is tried again", "call", m.CallID, "err", err)
			return
		}
		s.lost = s.lost[1:]
	}
}

// ErrMessagePending is a message that is not saved yet when the wait for it
// ends. It is neither kept nor lost: the service goes on with it.
var ErrMessagePending = errors.New("recording: the message is not saved yet")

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
	media, err := s.notice(departmentID, key, d.ObjectionKey)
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
// message back to the caller, until DropCopy. When ctx ends first the answer
// is ErrMessagePending and the recording is made all the same, also later when
// the database refuses its row for now (lateRow).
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
		return ErrMessagePending
	}
}

// DropCopy removes Asterisk's copy of a message once its call is over, or
// when its file is made, when that is later.
func (s *Service) DropCopy(track string) { s.enqueue(dropTrack{track}) }

// keepMessage takes a message as a span that ended with its track there, so
// its row, file and event follow the rules of every recording.
func (s *Service) keepMessage(ctx context.Context, k keepMessage) {
	st, end := k.m.span()
	p := s.pendingFor(k.m.ID)
	p.message, p.keepCopy = k.done, true
	p.done[k.m.Track] = true
	s.handle(ctx, st)
	s.handle(ctx, end)
}

// span is the message as the start and the end of a span.
func (m Message) span() (started, ended) {
	st := started{ID: m.ID, CallID: m.CallID, DepartmentID: m.DepartmentID, Direction: m.Direction, TrunkID: m.TrunkID, NoTranscript: m.NoTranscript,
		From: m.From, To: m.To, Reason: ReasonFlowMessage, At: m.At, Tracks: []string{m.Track}, RetentionDays: m.RetentionDays}
	if m.From.ExtensionID != "" {
		st.Extensions = []string{m.From.ExtensionID}
	}
	return st, ended{ID: m.ID, At: m.End, Tracks: []trackInfo{{Name: m.Track}}}
}

// dropMessageCopy removes Asterisk's copy of a message. While it is the only
// audio there is, it goes once the file is made.
func (s *Service) dropMessageCopy(ctx context.Context, track string) {
	for _, p := range s.pend {
		if p.keepCopy && p.done[track] {
			p.keepCopy = false
			return
		}
	}
	if port := s.recordings(); port != nil {
		s.dropTracks(ctx, port, []string{track})
	}
}
