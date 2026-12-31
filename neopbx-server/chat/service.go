package chat

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/diskspace"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Notifier tells people about messages when no tab of theirs is open.
// The console wires it to the events socket (Online) and Web Push (Push).
type Notifier interface {
	// Online reports whether the account has a tab open that gets the
	// live events.
	Online(accountID int64) bool
	// Push tells the accounts' browsers that a conversation has a new
	// message. It names no sender and no text.
	Push(ctx context.Context, browser, mobile []int64, conversationID string, at time.Time)
}

// Options configure the Service.
type Options struct {
	DB  *store.DB
	Bus *events.Bus
	// FilesDir is the folder of the files people send: <media>/chat.
	FilesDir string
	// Channels are the message channels (SMS); nil has none.
	Channels *channel.Registry
	// Notifier is nil in tests that do not look at notifications.
	Notifier Notifier
	// Scanner checks uploads; nil uses the clamd address of the settings,
	// or none.
	Scanner Scanner
	// OwnSockets are the sockets of NeoPBX's own programs, which the clamd
	// address may not lead to.
	OwnSockets []string
	// DiskSpace measures the disk of a folder: its size and free space.
	// Nil measures the real disk; tests stand in for it.
	DiskSpace func(path string) (total, free int64, err error)
	// Hours answers the state of office hours (package schedules), which
	// an SMS number with a schedule follows; nil is always open.
	Hours func(ctx context.Context, scheduleID string, at time.Time) (engine.HoursState, error)
	// OpenBetween answers whether office hours were open at some minute
	// between two moments, which lets an SMS number's auto reply go out
	// again (autoReply); nil sends no auto reply.
	OpenBetween func(ctx context.Context, scheduleID string, from, to time.Time) (bool, error)
	// Webhooks gets the events of external conversations (webhook.go);
	// nil sends none.
	Webhooks Emitter
	Now      func() time.Time
	// Archive is where the daily chat archive goes (archive.go); nil
	// archives nothing.
	Archive *Archive
	// Queues is the call side of the queues, whose chats are offered by
	// their strategy (offers.go); nil counts every agent free.
	Queues QueueAgents
}

// Service is the chat of one server.
type Service struct {
	o    Options
	wake chan struct{}
	// scanSoon wakes RunScanCheck.
	scanSoon chan struct{}

	mu       sync.Mutex
	typingAt map[string]time.Time
	// outcomes are what became of messages the database did not take yet
	// (SendQueued), by message.
	outcomes map[int64]outcome
	// pushedAt and listedAt coalesce the pushes of new website chats
	// (webPushes): the last push per account, and when each
	// account last opened its conversation list.
	pushedAt map[string]time.Time
	listedAt map[int64]time.Time
	// fullLogged is when the server log last said that visitors' files
	// are refused for want of disk space.
	fullLogged time.Time
	// capLogged is when the server log last said, per SMS number, that
	// auto replies are held back (AutoRepliesPerHour).
	capLogged map[string]time.Time
	// The offers of queue chats (offers.go): the agents each chat was
	// offered to in this round, the agents told of each ring-all chat,
	// and where round robin goes on in each queue.
	tried map[int64]map[int64]bool
	told  map[int64]map[int64]bool
	rr    map[int64]int
}

// New returns the service.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Channels == nil {
		o.Channels = channel.NewRegistry()
	}
	if o.DiskSpace == nil {
		o.DiskSpace = func(path string) (int64, int64, error) {
			total, free, _, err := diskspace.Measure(path)
			return total, free, err
		}
	}
	return &Service{o: o, wake: make(chan struct{}, 1), scanSoon: make(chan struct{}, 1), typingAt: map[string]time.Time{}}
}

// DB is the store the service works on.
func (s *Service) DB() *store.DB { return s.o.DB }

// Channels are the service's message channels.
func (s *Service) Channels() *channel.Registry { return s.o.Channels }

// SetNotifier sets the notifier after the start (the console's events
// socket is made after the routes).
func (s *Service) SetNotifier(n Notifier) { s.o.Notifier = n }

func (s *Service) now() time.Time { return s.o.Now().UTC() }

// Now is the service's clock.
func (s *Service) Now() time.Time { return s.now() }

// event is a live message to send once the transaction is committed.
type event struct {
	typ  string
	conv conversationRow
	chat live.Chat
	// accounts overrides the conversation's audience (typing leaves out
	// the typist).
	accounts []int64
	skip     int64
	// lost: the accounts may have lost the conversation; those that can no
	// longer read it get it as gone, the others as a change.
	lost bool
	// leftQueue is the queue a hand on took the conversation from, whose
	// chat numbers change too.
	leftQueue string
}

// publish sends the events on the bus, each to whoever may read its
// conversation now.
func (s *Service) publish(ctx context.Context, evs []event) {
	s.tellQueues(evs)
	if s.o.Bus == nil {
		return
	}
	for _, ev := range s.splitLost(ctx, evs) {
		accounts := ev.accounts
		if accounts == nil {
			var err error
			if accounts, err = s.audience(ctx, s.o.DB, ev.conv); err != nil {
				logging.Logf("chat", "ERROR: the audience of conversation %d: %v", ev.conv.ID, err)
				continue
			}
		}
		if ev.skip != 0 {
			kept := accounts[:0:0]
			for _, a := range accounts {
				if a != ev.skip {
					kept = append(kept, a)
				}
			}
			accounts = kept
		}
		aud := live.Audience{Accounts: accounts}
		if ev.conv.Kind == KindExternal && !ev.chat.Gone {
			aud.Permission, aud.Department = PermSupervisor, ev.conv.DepartmentID.Int64
		}
		if len(accounts) == 0 && aud.Permission == "" {
			continue
		}
		c := ev.chat
		c.ConversationID = idText(ev.conv.ID)
		s.o.Bus.Publish(events.Event{Type: live.BusType, Payload: &live.Message{
			Type: ev.typ, At: httpx.TimeOf(s.now()), Chat: &c, Audience: aud,
		}})
	}
}

func messageEvent(c conversationRow, m Message) event {
	raw, _ := json.Marshal(m)
	return event{typ: live.TypeChatMessage, conv: c, chat: live.Chat{MessageID: m.ID, Message: raw}}
}

func conversationEvent(c conversationRow) event {
	return event{typ: live.TypeChatConversation, conv: c}
}

// conversationEventTo tells accounts that may have lost a conversation
// (removed from a group, other agents after a take or a transfer, a
// deleted one): those that can no longer read it get it as gone.
func conversationEventTo(c conversationRow, accounts []int64) event {
	return event{typ: live.TypeChatConversation, conv: c, accounts: accounts, lost: true}
}

// splitLost turns each lost event into a gone event for the accounts that
// can no longer read the conversation and a change for the others.
func (s *Service) splitLost(ctx context.Context, evs []event) []event {
	out := make([]event, 0, len(evs))
	for _, ev := range evs {
		if !ev.lost {
			out = append(out, ev)
			continue
		}
		var gone, still []int64
		current, err := getConversationRow(ctx, s.o.DB, ev.conv.ID)
		deleted := errors.Is(err, ErrNotFound)
		for _, a := range ev.accounts {
			readable := false
			if !deleted && err == nil {
				if g, gerr := access.Load(ctx, s.o.DB, a); gerr == nil {
					if v, verr := ViewerOf(ctx, s.o.DB, a, g); verr == nil {
						if acc, aerr := accessOf(ctx, s.o.DB, v, current); aerr == nil {
							readable = acc.Read
						}
					}
				}
			}
			if readable {
				still = append(still, a)
			} else {
				gone = append(gone, a)
			}
		}
		if len(gone) > 0 {
			out = append(out, event{typ: live.TypeChatConversation, conv: ev.conv, accounts: gone, chat: live.Chat{Gone: true}})
		}
		if len(still) > 0 {
			out = append(out, event{typ: live.TypeChatConversation, conv: ev.conv, accounts: still})
		}
	}
	return out
}

// Settings are the chat's settings in server_config.
type Settings struct {
	// RetentionDays deletes messages older than this; 0 keeps them.
	RetentionDays int `json:"retention_days"`
	// CloseAfterDays closes external conversations without a message for
	// this long; 0 leaves them open.
	CloseAfterDays int `json:"close_after_days"`
	// EditMinutes is how long the author may change a message.
	EditMinutes int `json:"edit_minutes"`
	// MaxFileBytes is the largest file people may send.
	MaxFileBytes int64 `json:"max_file_bytes"`
	// DigestMinutes mails people the messages they have not read for this
	// long; 0 sends no digests.
	DigestMinutes int `json:"digest_minutes"`
	// ClamdAddress is a clamd that checks every upload ("host:port" or a
	// socket path); empty checks nothing.
	ClamdAddress string `json:"clamd_address"`
	// VisitorRetentionDays deletes a website visitor's session (who they
	// said they are, their address, browser and pages) and the chat with
	// them this long after they were last seen (docs/live-chat.md).
	VisitorRetentionDays int `json:"visitor_retention_days"`
	// ArchiveTargetID is the backup target the chat is archived to every
	// day (archive.go), "" for none. ArchiveTeamChats adds the chats of
	// colleagues with each other; without it only conversations with
	// people outside go.
	ArchiveTargetID  string `json:"archive_target_id"`
	ArchiveTeamChats bool   `json:"archive_team_chats"`
}

// The keys of the settings, and their defaults.
const (
	keyRetention  = "chat.retention_days"
	keyCloseAfter = "chat.close_after_days"
	keyEdit       = "chat.edit_minutes"
	keyMaxFile    = "chat.max_file_bytes"
	keyDigest     = "chat.digest_minutes"
	keyClamd      = "chat.clamd_address"
	keyVisitors   = "chat.visitor_retention_days"
	keyArchive    = "chat.archive_target_id"
	keyArchiveAll = "chat.archive_team_chats"

	DefaultEditMinutes = 60
	// DefaultVisitorRetentionDays is how long a website visitor is kept.
	DefaultVisitorRetentionDays = 30
	DefaultMaxFileBytes         = 25 << 20
	// MaxFileBytesLimit is the largest MaxFileBytes may be.
	MaxFileBytesLimit = 100 << 20
)

// DefaultSettings are the settings of a new server.
func DefaultSettings() Settings {
	return Settings{EditMinutes: DefaultEditMinutes, MaxFileBytes: DefaultMaxFileBytes, VisitorRetentionDays: DefaultVisitorRetentionDays}
}

// ReadSettings reads the settings, with the defaults for what is not
// saved.
func ReadSettings(ctx context.Context, q store.Querier) (Settings, error) {
	st := DefaultSettings()
	rows, err := q.Query(ctx, `SELECT key, value FROM server_config WHERE key IN (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		keyRetention, keyCloseAfter, keyEdit, keyMaxFile, keyDigest, keyClamd, keyVisitors, keyArchive, keyArchiveAll)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return st, err
		}
		n, _ := strconv.ParseInt(v, 10, 64)
		switch k {
		case keyRetention:
			st.RetentionDays = int(n)
		case keyCloseAfter:
			st.CloseAfterDays = int(n)
		case keyEdit:
			st.EditMinutes = int(n)
		case keyMaxFile:
			st.MaxFileBytes = n
		case keyDigest:
			st.DigestMinutes = int(n)
		case keyClamd:
			st.ClamdAddress = v
		case keyVisitors:
			st.VisitorRetentionDays = int(n)
		case keyArchive:
			st.ArchiveTargetID = v
		case keyArchiveAll:
			st.ArchiveTeamChats = v == "1"
		}
	}
	return st, rows.Err()
}

// CheckSettings refuses values out of range.
func CheckSettings(st Settings) error {
	switch {
	case st.RetentionDays < 0 || st.RetentionDays > 36500,
		st.CloseAfterDays < 0 || st.CloseAfterDays > 3650,
		st.EditMinutes < 0 || st.EditMinutes > 10080,
		st.MaxFileBytes < 1<<10 || st.MaxFileBytes > MaxFileBytesLimit,
		st.DigestMinutes < 0 || st.DigestMinutes > 10080,
		st.VisitorRetentionDays < 1 || st.VisitorRetentionDays > 3650,
		len(st.ClamdAddress) > 200:
		return ErrSettingsInvalid
	}
	if st.ArchiveTargetID != "" {
		if n, err := strconv.ParseInt(st.ArchiveTargetID, 10, 64); err != nil || n <= 0 {
			return ErrArchiveTargetInvalid
		}
	}
	return nil
}

// WriteSettings saves the settings.
func WriteSettings(ctx context.Context, tx *store.Tx, st Settings, now time.Time) error {
	for k, v := range map[string]string{
		keyRetention: strconv.Itoa(st.RetentionDays), keyCloseAfter: strconv.Itoa(st.CloseAfterDays),
		keyEdit: strconv.Itoa(st.EditMinutes), keyMaxFile: strconv.FormatInt(st.MaxFileBytes, 10),
		keyDigest: strconv.Itoa(st.DigestMinutes), keyClamd: st.ClamdAddress,
		keyVisitors: strconv.Itoa(st.VisitorRetentionDays),
		keyArchive:  st.ArchiveTargetID, keyArchiveAll: boolText(st.ArchiveTeamChats),
	} {
		if err := store.PutConfig(ctx, tx, k, v, now); err != nil {
			return err
		}
	}
	return nil
}

// Wake makes the outbox look for messages to send now.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
