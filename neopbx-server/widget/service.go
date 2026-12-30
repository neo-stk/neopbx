package widget

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Inbox is where visitor conversations go: the chat's external
// conversations on the channel "web". The chat (package chat) provides
// it; MemoryInbox stands in for tests.
type Inbox interface {
	// Deliver hands a visitor's message to the agents. ConversationID is
	// 0 for the first message of a session; the answer is the
	// conversation it went into, which waits for the widget's
	// destination by the rules of docs/chat.md.
	Deliver(ctx context.Context, d Delivery) (conversationID int64, err error)
	// Ended tells the agents that the session ended: how is EndedVisitor
	// (the visitor left), EndedAgent (an agent ended it on the Live chat
	// page) or EndedMissed (nobody answered in time).
	Ended(ctx context.Context, conversationID, sessionID int64, how string) error
	// Staffed reports whether a chat to the destination reaches an agent
	// now. A widget whose destination nobody answers shows its offline
	// form.
	Staffed(ctx context.Context, departmentID int64, d calling.Destination) bool
	// Upload keeps a file a visitor will send, with the chat's checks of
	// size, type and malware. A message of the same session takes it
	// (Delivery.Files) or it is swept.
	Upload(ctx context.Context, u FileUpload) (File, error)
	// Room answers ErrFilesDiskFull while the disk of the chat's files
	// keeps its free space from visitors' uploads.
	Room(ctx context.Context) error
	// FileRules are the files the chat takes from visitors, for the
	// widget's file picker.
	FileRules(ctx context.Context) (FileRules, error)
}

// FileRules are the files the chat takes from a website visitor: the
// extensions of their names (".pdf") and the largest size.
type FileRules struct {
	Types    []string
	MaxBytes int64
}

// FileUpload is a visitor's file for the agents.
type FileUpload struct {
	SessionID int64
	// DepartmentID is the widget's.
	DepartmentID int64
	Name         string
	Data         []byte
}

// File is a visitor's upload as the visitor's browser gets it back: the id
// to send it with, and what the chat made of it.
type File struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	SizeBytes int64  `json:"size_bytes"`
}

// The ways a session ends, for Inbox.Ended.
const (
	EndedVisitor = "visitor"
	EndedAgent   = "agent"
	EndedMissed  = "missed"
)

// Delivery is one message of a visitor for the agents.
type Delivery struct {
	ConversationID int64
	DepartmentID   int64
	Destination    *calling.Destination
	WidgetID       int64
	// WidgetName names the conversation while the visitor gave no name.
	WidgetName string
	SessionID  int64
	// VisitorName is what the visitor typed, or "" for none.
	VisitorName string
	Text        string
	// Files are the session's uploads the message takes.
	Files []int64
	// Offline marks a message of the offline form: nobody was there.
	Offline bool
}

// Mailer sends the mails of the widget: a transcript to the visitor and
// an offline message to the company.
type Mailer interface {
	Transcript(ctx context.Context, to, lang string, w Widget, s Session, msgs []Message) error
	OfflineMessage(ctx context.Context, w Widget, s Session, text string) error
}

// Options configure the service.
type Options struct {
	DB *store.DB
	// Hours answers the state of a schedule; nil is always open.
	Hours func(ctx context.Context, scheduleID string, at time.Time) (engine.HoursState, error)
	// Inbox takes the visitors' messages; nil refuses chats with
	// ErrChatUnavailable.
	Inbox Inbox
	// Mail sends transcripts and offline messages; nil sends none.
	Mail Mailer
	// Challenge is the built-in challenge; nil makes a proof of work with
	// DefaultPoWBits.
	Challenge Challenger
	// CallsReady reports whether the link to Asterisk can carry a call;
	// nil means never.
	CallsReady func() bool
	// Changed tells the link to Asterisk that the guest endpoints changed.
	Changed func()
	// PollWait is how long a poll waits for news; 0 is 25 seconds.
	PollWait time.Duration
	// GrantTTL is how long a call grant waits for its socket; 0 is a
	// minute.
	GrantTTL time.Duration
	// EndPage is how many chats EndUnanswered reads at once; 0 is 500.
	EndPage int
	// Theme resolves optional active theme defaults for a widget's department.
	Theme func(departmentID int64) *WidgetTheme
	Now   func() time.Time
}

// Service runs the widgets' public side and keeps what the agents see of
// the visitors.
type Service struct {
	o      Options
	limits *counters

	mu      sync.Mutex
	themeFn func(departmentID int64) *WidgetTheme
	waiters map[int64][]chan struct{}
	// staffed keeps Inbox.Staffed's answers for staffedTTL per widget
	// and destination, so the public config does not ask the chat on
	// every page view (#1033).
	staffed map[string]staffedAnswer
	// gates serialise the new chats and offline messages of a widget, so
	// two at once cannot both pass its WaitingChats.
	gates map[string]*sync.Mutex
	// buckets refill a widget's new chats, and apart from them its
	// offline messages: WaitingChats at once, then one every
	// BucketRefill / WaitingChats.
	buckets map[string]*bucket
	// fullMarks are the stretches in which widgets were full, by widget
	// id (FullWidgets).
	fullMarks map[string]fullMark

	calls callTable
}

type staffedAnswer struct {
	yes bool
	at  time.Time
}

// staffedTTL is how long an answer of Inbox.Staffed is kept.
const staffedTTL = 5 * time.Second

// BucketRefill is how long a widget's bucket of new chats takes to fill
// up again from empty: a widget with the default 20 waiting chats takes
// 20 new chats at once and then two a minute.
const BucketRefill = 10 * time.Minute

// bucket counts the new chats let in lately. Widgets of one destination
// share it, each with its own WaitingChats as the size, so it holds what is
// used and not what is left: a small widget never takes the room of a
// larger one.
type bucket struct {
	used float64
	at   time.Time
}

// usedAt is how much of the bucket is used at now for a widget that
// refills size in BucketRefill.
func (b *bucket) usedAt(now time.Time, size float64) float64 {
	return max(0, b.used-now.Sub(b.at).Seconds()*size/BucketRefill.Seconds())
}

// NewService returns the service.
func NewService(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Challenge == nil {
		o.Challenge = NewProofOfWork(DefaultPoWBits)
	}
	if o.PollWait <= 0 {
		o.PollWait = 25 * time.Second
	}
	if o.EndPage <= 0 {
		o.EndPage = 500
	}
	if o.GrantTTL <= 0 {
		o.GrantTTL = time.Minute
	}
	s := &Service{o: o, waiters: map[int64][]chan struct{}{}, staffed: map[string]staffedAnswer{}, gates: map[string]*sync.Mutex{},
		buckets: map[string]*bucket{}, fullMarks: map[string]fullMark{}}
	s.limits = newCounters(func() time.Time { return s.o.Now() })
	s.calls = newCallTable()
	return s
}

// SetInbox sets the inbox once the chat exists.
func (s *Service) SetInbox(in Inbox) { s.o.Inbox = in }

// HasInbox reports whether the service has an inbox.
func (s *Service) HasInbox() bool { return s.o.Inbox != nil }

// SetMail sets the mailer.
func (s *Service) SetMail(m Mailer) { s.o.Mail = m }

// SetCallsReady sets the check of the link to Asterisk.
func (s *Service) SetCallsReady(f func() bool) { s.o.CallsReady = f }

// SetChanged sets what the service calls when the guest endpoints change.
func (s *Service) SetChanged(f func()) { s.o.Changed = f }

// SetTheme sets the function resolving optional active theme defaults per department.
func (s *Service) SetTheme(f func(departmentID int64) *WidgetTheme) {
	s.mu.Lock()
	s.themeFn = f
	s.mu.Unlock()
}

func (s *Service) resolveTheme(deptID int64) *WidgetTheme {
	s.mu.Lock()
	fn := s.themeFn
	if fn == nil {
		fn = s.o.Theme
	}
	s.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(deptID).populateDerived()
}

// DB is the store.
func (s *Service) DB() *store.DB { return s.o.DB }

func (s *Service) now() time.Time { return s.o.Now().UTC() }

// Now is the service's clock in UTC.
func (s *Service) Now() time.Time { return s.now() }

// Changed tells the link to Asterisk that widgets changed.
func (s *Service) Changed() {
	if s.o.Changed != nil {
		s.o.Changed()
	}
}

// Public reads the widget of a public key for a request from origin. A
// widget that is off or not there is ErrNotFound; an origin the widget
// does not list is ErrOriginRefused.
func (s *Service) Public(ctx context.Context, key, origin string) (Widget, error) {
	w, err := ByKey(ctx, s.o.DB, key)
	if err != nil {
		return w, err
	}
	if !w.Enabled {
		return Widget{}, ErrNotFound
	}
	if !w.AllowsOrigin(origin) {
		return Widget{}, ErrOriginRefused
	}
	return w, nil
}

// Online reports whether a widget takes chats now: the server has the
// chat that carries them (Inbox), the widget has a destination, its
// office hours are open and an agent answers the destination now
// (Inbox.Staffed). A schedule that cannot be read counts as open, so a
// broken schedule never hides the company. Otherwise the widget offers
// its offline form, which still reaches the company.
func (s *Service) Online(ctx context.Context, w Widget) bool {
	if w.Destination == nil || s.o.Inbox == nil || !s.open(ctx, w) {
		return false
	}
	// The key holds everything the answer depends on, so a widget never
	// gets another's answer, and a change of the destination asks again.
	key := w.ID + "|" + w.DepartmentID + "|" + w.Destination.Kind + "|" + w.Destination.ID
	now := s.now()
	s.mu.Lock()
	a, ok := s.staffed[key]
	s.mu.Unlock()
	if ok && now.Sub(a.at) < staffedTTL {
		return a.yes
	}
	dept, _ := ParseID(w.DepartmentID)
	yes := s.o.Inbox.Staffed(ctx, dept, *w.Destination)
	s.mu.Lock()
	if len(s.staffed) > 10000 {
		s.staffed = map[string]staffedAnswer{}
	}
	s.staffed[key] = staffedAnswer{yes: yes, at: now}
	s.mu.Unlock()
	return yes
}

// unansweredSQL is the condition that the chat's conversation c is open
// and nobody answered it: no agent wrote in it or took it. A chat to one
// person's extension is theirs at once, and still unanswered until they
// write.
const unansweredSQL = `c.state <> 'closed' AND NOT EXISTS (SELECT 1 FROM chat_messages m WHERE m.conversation_id = c.id
	AND (m.author_kind = 'account' OR m.system_code IN ('taken', 'transferred_to_person')))`

// Waiting counts the widget's chats nobody answered yet: open
// conversations of its visitors in which no agent wrote and which no
// agent took. Offline messages are not chats and are counted apart
// (WaitingOffline), so they cannot keep the live chat busy.
func (s *Service) Waiting(ctx context.Context, widgetID int64) (int, error) {
	return s.countWaiting(ctx, widgetID, false)
}

// WaitingOffline counts the widget's offline messages nobody dealt with
// yet, the same way.
func (s *Service) WaitingOffline(ctx context.Context, widgetID int64) (int, error) {
	return s.countWaiting(ctx, widgetID, true)
}

// The counts start from the open web conversations, which the limits
// keep few, and not from the widget's sessions: a script can leave
// thousands of sessions an hour, kept for the retention period, and the
// public config counts on every page view.
func (s *Service) countWaiting(ctx context.Context, widgetID int64, offline bool) (int, error) {
	var n int
	err := s.o.DB.QueryRow(ctx, waitingQuery, widgetID, boolInt(offline)).Scan(&n)
	return n, err
}

// waitingQuery counts a widget's open web conversations nobody answered.
// It names channel = 'web' and state <> 'closed' as the index
// chat_conversations_open_web does, so the planner reads only those (#1070).
const waitingQuery = `SELECT COUNT(*) FROM chat_conversations c WHERE c.channel = 'web' AND ` + unansweredSQL + `
		AND EXISTS (SELECT 1 FROM chat_widget_sessions s WHERE s.conversation_id = c.id AND s.widget_id = ? AND s.offline = ?)`

// poolWaitingQuery counts the chats nobody answered of every widget with
// one destination (decision P127).
const poolWaitingQuery = `SELECT COUNT(*) FROM chat_conversations c WHERE c.channel = 'web' AND ` + unansweredSQL + `
		AND EXISTS (SELECT 1 FROM chat_widget_sessions s WHERE s.conversation_id = c.id AND s.offline = 0
		AND s.widget_id IN (SELECT id FROM chat_widgets WHERE destination_kind = ? AND destination_id = ?))`

// poolKey is what a widget's waiting chats count under: its destination
// (the team or ring group), so several widgets for one team share one
// WaitingChats (decision P127, #1068). A widget without a destination
// counts alone. Offline messages always count per widget.
func poolKey(w Widget, offline bool) string {
	switch {
	case offline:
		return w.ID + "|offline"
	case w.Destination != nil && !w.Destination.IsZero():
		return "dest|" + w.Destination.Kind + "|" + w.Destination.ID
	}
	return w.ID
}

// WaitingFor counts the chats nobody answered yet that the widget's
// WaitingChats holds: those of every widget with its destination.
func (s *Service) WaitingFor(ctx context.Context, w Widget) (int, error) {
	if w.Destination == nil || w.Destination.IsZero() {
		id, _ := ParseID(w.ID)
		return s.Waiting(ctx, id)
	}
	var n int
	err := s.o.DB.QueryRow(ctx, poolWaitingQuery, w.Destination.Kind, w.Destination.ID).Scan(&n)
	return n, err
}

// waitingByWidgetQuery is waitingQuery for every widget at once.
const waitingByWidgetQuery = `SELECT w, COUNT(*) FROM (SELECT (SELECT s.widget_id FROM chat_widget_sessions s
		WHERE s.conversation_id = c.id AND s.offline = 0 LIMIT 1) AS w FROM chat_conversations c
		WHERE c.channel = 'web' AND ` + unansweredSQL + `) x WHERE w IS NOT NULL GROUP BY w`

// WaitingByWidget is WaitingFor every widget at once, by widget id: each
// widget has the count of its destination's widgets together; widgets
// without a waiting chat are left out.
func (s *Service) WaitingByWidget(ctx context.Context) (map[int64]int, error) {
	// The widget is looked up per conversation, so the planner starts
	// from the conversations here too.
	rows, err := s.o.DB.Query(ctx, waitingByWidgetQuery)
	if err != nil {
		return nil, err
	}
	own := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return nil, err
		}
		own[id] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(own) == 0 {
		return own, err
	}
	all, err := All(ctx, s.o.DB)
	if err != nil {
		return nil, err
	}
	pools := map[string]int{}
	for _, w := range all {
		id, _ := ParseID(w.ID)
		pools[poolKey(w, false)] += own[id]
	}
	out := map[int64]int{}
	for _, w := range all {
		if n := pools[poolKey(w, false)]; n > 0 {
			id, _ := ParseID(w.ID)
			out[id] = n
		}
	}
	return out, nil
}

// Full reports a widget that holds as many waiting chats as it may. Its
// offline form still takes messages while they have room of their own.
// It is full too while its bucket of new chats is empty, so a script that
// ends its chats at once and starts new ones does not let honest visitors
// type a message only to be refused.
func (s *Service) Full(ctx context.Context, w Widget) bool {
	n, err := s.WaitingFor(ctx, w)
	return err == nil && (n >= w.Limits.WaitingChats || s.bucketEmpty(w))
}

// bucketEmpty reports a widget whose bucket of new chats has no token
// now, without taking one.
func (s *Service) bucketEmpty(w Widget) bool {
	size := float64(w.Limits.WaitingChats)
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buckets[poolKey(w, false)]
	if b == nil {
		return false
	}
	return b.usedAt(now, size)+1 > size
}

// gate is the lock of a widget's new chats, or offline messages: one for
// all widgets of a destination (poolKey).
func (s *Service) gate(w Widget, offline bool) *sync.Mutex {
	key := poolKey(w, offline)
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.gates[key]
	if g == nil {
		g = &sync.Mutex{}
		s.gates[key] = g
	}
	return g
}

// takeBucket takes one from the widget's bucket of new chats, or of
// offline messages.
func (s *Service) takeBucket(w Widget, offline bool) bool {
	size := float64(w.Limits.WaitingChats)
	key := poolKey(w, offline)
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buckets[key]
	if b == nil {
		b = &bucket{at: now}
		s.buckets[key] = b
	}
	used := b.usedAt(now, size)
	if used+1 > size {
		return false
	}
	b.used, b.at = used+1, now
	return true
}

// admitChat lets a new chat from the address addr (or with offline an
// offline message) of a widget in: the day's new chats leave room
// (dayFull, chats only), fewer than WaitingChats of its kind wait, and its
// bucket has a token. The caller holds the gate.
func (s *Service) admitChat(ctx context.Context, w Widget, addr string, offline bool) error {
	if !offline && s.dayFull(w, addr) {
		return ErrOffline
	}
	var n int
	var err error
	if offline {
		id, _ := ParseID(w.ID)
		n, err = s.countWaiting(ctx, id, true)
	} else {
		n, err = s.WaitingFor(ctx, w)
	}
	if err != nil {
		return err
	}
	if n >= w.Limits.WaitingChats || !s.takeBucket(w, offline) {
		return ErrBusy
	}
	if !offline {
		s.limits.take(widgetChatsKey(w), w.Limits.WidgetChatsPerDay, chatDay)
		s.limits.take(chatsKey(w, addr), w.Limits.ChatsPerDay, chatDay)
	}
	return nil
}

// chatDay is the window of the daily limits of new chats: a day from the
// first chat it counts. Like the other limits of the widget it is kept
// in memory.
const chatDay = 24 * time.Hour

// chatsKey is what the address's new chats on a widget count under: an
// IPv6 address by its /64.
func chatsKey(w Widget, addr string) string { return "chats|" + w.ID + "|" + addressKey(addr) }

// widgetChatsKey is what all new chats of a widget count under.
func widgetChatsKey(w Widget) string { return "widget-chats|" + w.ID }

// dayFull reports a widget that took its WidgetChatsPerDay new chats in
// the day, or its ChatsPerDay from the address addr. It offers its
// offline form instead (#1069): the offline messages wait in room of their
// own, which an agent empties, while unanswered chats end as missed and
// make room for more.
func (s *Service) dayFull(w Widget, addr string) bool {
	return !s.limits.room(widgetChatsKey(w), w.Limits.WidgetChatsPerDay) || !s.limits.room(chatsKey(w, addr), w.Limits.ChatsPerDay)
}

// MaxExtraBits is the most work a busy widget's challenge adds: each bit
// doubles it. With the widget's own solver on a slow phone 18 bits take
// about a second and 22 bits half a minute or more, while a script solves
// 22 bits in a fraction of a second: more work would only keep honest
// visitors waiting. The limits do the work.
const MaxExtraBits = 2

// extraBits is the work a widget's challenge costs on top of the
// default: one bit (twice the work) for each half of WaitingChats that
// waits, so a flood costs more than a visitor of a quiet site pays.
func (s *Service) extraBits(ctx context.Context, w Widget) int {
	n, err := s.WaitingFor(ctx, w)
	if err != nil || w.Limits.WaitingChats <= 0 {
		return 0
	}
	extra := (MaxExtraBits*n + w.Limits.WaitingChats - 1) / w.Limits.WaitingChats
	return min(extra, MaxExtraBits)
}

func (s *Service) open(ctx context.Context, w Widget) bool {
	if w.ScheduleID == "" || s.o.Hours == nil {
		return true
	}
	st, err := s.o.Hours(ctx, w.ScheduleID, s.now())
	if err != nil {
		return true
	}
	return st == engine.HoursOpen
}

// CallOnline reports whether a widget offers a call now.
func (s *Service) CallOnline(ctx context.Context, w Widget) bool {
	return w.CallEnabled && w.CallDestination != nil && s.o.CallsReady != nil && s.o.CallsReady() && s.open(ctx, w)
}

// PublicConfig is what a widget's script reads before it shows anything.
type PublicConfig struct {
	Name     string `json:"name"`
	Language string `json:"language"`
	Online   bool   `json:"online"`
	// Busy says that the widget holds as many waiting chats as it may: it
	// takes no new chat now. Its offline form still takes messages while
	// they have room of their own.
	Busy              bool    `json:"busy"`
	CallOnline        bool    `json:"call_online"`
	Texts             Texts   `json:"texts"`
	Look              Look    `json:"look"`
	Prechat           Prechat `json:"prechat"`
	OfflineForm       bool    `json:"offline_form"`
	RatingsEnabled    bool    `json:"ratings_enabled"`
	TranscriptEnabled bool    `json:"transcript_enabled"`
	Challenge         string  `json:"challenge"`
	MaxMessageRunes   int     `json:"max_message_runes"`
	// Files are what the visitor may attach to a message.
	Files PublicFiles `json:"files"`
	// OfferCallAfterSeconds is how long the visitor's first message waits
	// for an agent before the widget offers a call (#516): the widget's
	// setting while it offers calls now (CallOnline), else 0, no offer.
	OfferCallAfterSeconds int `json:"offer_call_after_seconds"`
	// Theme carries optional active theme package defaults for this widget's
	// department. Omitted when the built-in NeoPBX theme is in use.
	Theme *WidgetTheme `json:"theme,omitempty"`
}

// WidgetTheme holds validated theme package overrides for the live-chat widget.
type WidgetTheme struct {
	Accent       string `json:"accent,omitempty"`
	SurfaceLight string `json:"surface_light,omitempty"`
	SurfaceDark  string `json:"surface_dark,omitempty"`
	TextLight    string `json:"text_light,omitempty"`
	TextDark     string `json:"text_dark,omitempty"`
	MutedLight   string `json:"muted_light,omitempty"`
	MutedDark    string `json:"muted_dark,omitempty"`
	BorderLight  string `json:"border_light,omitempty"`
	BorderDark   string `json:"border_dark,omitempty"`
	BubbleLight  string `json:"bubble_light,omitempty"`
	BubbleDark   string `json:"bubble_dark,omitempty"`
	ErrorLight   string `json:"error_light,omitempty"`
	ErrorDark    string `json:"error_dark,omitempty"`
	Radius       string `json:"radius,omitempty"`
}

// PublicFiles are the files a visitor may attach, for the widget's file
// picker: none while Enabled is false.
type PublicFiles struct {
	Enabled bool `json:"enabled"`
	// Types are the extensions of the names the chat takes (".pdf").
	Types []string `json:"types"`
	// MaxBytes is the largest file: the chat's largest, at most the
	// widget's files of a day.
	MaxBytes      int64 `json:"max_bytes"`
	MaxPerMessage int   `json:"max_per_message"`
}

// Config is the public configuration of a widget for a visitor from the
// address addr whose browser asks for lang (a code of Languages, or "" for
// the widget's). A widget over its new chats of the day, or the address
// over its own, is offline for the visitor (dayFull).
func (s *Service) Config(ctx context.Context, w Widget, addr, lang string) PublicConfig {
	if w.Language != "" {
		lang = w.Language
	}
	if !IsLanguage(lang) {
		lang = "en"
	}
	look := w.Look
	if look.AgentDisplay != AgentOneName {
		look.AgentName = ""
	}
	calls := s.CallOnline(ctx, w)
	offer := 0
	if calls {
		offer = w.OfferCallAfterSeconds
	}
	deptID, _ := ParseID(w.DepartmentID)
	return PublicConfig{
		Name: w.Name, Language: lang, Online: s.Online(ctx, w) && !s.dayFull(w, addr), Busy: s.Full(ctx, w), CallOnline: calls, Texts: w.TextsFor(lang),
		Look: look, Prechat: w.Prechat, OfflineForm: w.OfflineForm, RatingsEnabled: w.RatingsEnabled,
		TranscriptEnabled: w.TranscriptEnabled, Challenge: w.Challenge, MaxMessageRunes: MaxMessageRunes, Files: s.publicFiles(ctx, w),
		OfferCallAfterSeconds: offer, Theme: s.resolveTheme(deptID),
	}
}

// publicFiles are the files a visitor of the widget may attach now.
func (s *Service) publicFiles(ctx context.Context, w Widget) PublicFiles {
	none := PublicFiles{Types: []string{}}
	if w.VisitorFilesMBPerDay <= 0 || s.o.Inbox == nil {
		return none
	}
	r, err := s.o.Inbox.FileRules(ctx)
	if err != nil {
		logging.Logf("widget", "WARN: read the files visitors may send: %v", err)
		return none
	}
	return PublicFiles{Enabled: true, Types: slices.Clone(r.Types), MaxBytes: min(r.MaxBytes, int64(w.VisitorFilesMBPerDay)<<20),
		MaxPerMessage: MaxFilesPerMessage}
}

func (s *Service) challenger(w Widget) Challenger {
	if w.Challenge == ChallengeOff {
		return noChallenge{}
	}
	return s.o.Challenge
}

// Harder is a Challenger whose challenges can cost more: extra doubles
// the work that many times.
type Harder interface {
	IssueHarder(widgetID int64, extra int) (Challenge, error)
	// VerifyHarder is Verify, and refuses a challenge issued with less
	// than extra.
	VerifyHarder(widgetID int64, token, answer string, extra int) error
}

// Challenge makes a challenge for a visitor of the widget; it costs more
// while chats wait (extraBits).
func (s *Service) Challenge(ctx context.Context, w Widget) (Challenge, error) {
	id, _ := ParseID(w.ID)
	c := s.challenger(w)
	if h, ok := c.(Harder); ok {
		return h.IssueHarder(id, s.extraBits(ctx, w))
	}
	return c.Issue(id)
}

// verify checks the answer to a widget's challenge: a challenge issued
// before the widget got busier than when it was issued counts only with
// its work, so a script cannot stock cheap challenges before a flood.
func (s *Service) verify(ctx context.Context, w Widget, token, answer string) error {
	id, _ := ParseID(w.ID)
	c := s.challenger(w)
	if h, ok := c.(Harder); ok {
		extra := s.extraBits(ctx, w)
		if extra > 0 {
			extra--
		}
		return h.VerifyHarder(id, token, answer, extra)
	}
	return c.Verify(id, token, answer)
}

// Session is a visitor's session as the store keeps it.
type Session struct {
	ID       string `json:"id"`
	WidgetID string `json:"widget_id"`
	Address  string `json:"address"`
	// Browser is the short form of the visitor's browser and system
	// (BrowserName); the full User-Agent is never kept.
	Browser        string      `json:"browser"`
	PageURL        string      `json:"page_url"`
	PageTitle      string      `json:"page_title"`
	Referrer       string      `json:"referrer"`
	Language       string      `json:"language"`
	Name           string      `json:"name"`
	Email          string      `json:"email"`
	Phone          string      `json:"phone"`
	ConversationID string      `json:"conversation_id"`
	Rating         string      `json:"rating"`
	RatingComment  string      `json:"rating_comment"`
	Offline        bool        `json:"offline"`
	CreatedAt      httpx.Time  `json:"created_at"`
	LastSeenAt     httpx.Time  `json:"last_seen_at"`
	EndedAt        *httpx.Time `json:"ended_at"`
	EndedBy        string      `json:"ended_by"`
}

const sessionColumns = `id, widget_id, address, user_agent, page_url, page_title, referrer, language, name, email, phone,
	conversation_id, rating, rating_comment, offline, created_at, last_seen_at, ended_at, ended_by`

func scanSession(sc interface{ Scan(...any) error }) (Session, error) {
	var x Session
	var id, widget int64
	var conv sql.NullInt64
	var offline int
	err := sc.Scan(&id, &widget, &x.Address, &x.Browser, &x.PageURL, &x.PageTitle, &x.Referrer, &x.Language, &x.Name, &x.Email,
		&x.Phone, &conv, &x.Rating, &x.RatingComment, &offline, &x.CreatedAt, &x.LastSeenAt, &x.EndedAt, &x.EndedBy)
	x.ID, x.WidgetID, x.Offline = idText(id), idText(widget), offline != 0
	x.Browser = BrowserName(x.Browser)
	if conv.Valid {
		x.ConversationID = idText(conv.Int64)
	}
	return x, err
}

// GetSession reads a session by id.
func GetSession(ctx context.Context, q store.Querier, id int64) (Session, error) {
	x, err := scanSession(q.QueryRow(ctx, `SELECT `+sessionColumns+` FROM chat_widget_sessions WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrSessionNotFound
	}
	return x, err
}

// SessionOfConversation reads the session that feeds a conversation.
func SessionOfConversation(ctx context.Context, q store.Querier, conversationID int64) (Session, error) {
	x, err := scanSession(q.QueryRow(ctx, `SELECT `+sessionColumns+` FROM chat_widget_sessions WHERE conversation_id = ?
		ORDER BY id DESC LIMIT 1`, conversationID))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrVisitorNotFound
	}
	return x, err
}

// TokenPrefix starts every visitor token, so a scanner for leaked
// secrets can tell it.
const TokenPrefix = "npv_"

// HashToken is what the store keeps of a token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return TokenPrefix + base64.RawURLEncoding.EncodeToString(b)
}

// ValidToken reports a token of the right form, before any lookup.
func ValidToken(t string) bool {
	if len(t) != len(TokenPrefix)+43 || !strings.HasPrefix(t, TokenPrefix) {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(t[len(TokenPrefix):])
	return err == nil
}

// SessionIdle is how long a session lives without a request.
const SessionIdle = 24 * time.Hour

// VisitorSession reads the session of a token for a widget. A token of
// another widget, an unknown one and one idle for longer than SessionIdle
// are all ErrSessionNotFound, so a guess learns nothing.
func (s *Service) VisitorSession(ctx context.Context, w Widget, token string) (Session, error) {
	if !ValidToken(token) {
		return Session{}, ErrSessionNotFound
	}
	x, err := scanSession(s.o.DB.QueryRow(ctx, `SELECT `+sessionColumns+` FROM chat_widget_sessions WHERE token_hash = ?`, HashToken(token)))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrSessionNotFound
	}
	if err != nil {
		return x, err
	}
	if x.WidgetID != w.ID || s.now().Sub(x.LastSeenAt.Time) > SessionIdle {
		return Session{}, ErrSessionNotFound
	}
	return x, nil
}

// StartInput is what a visitor's browser sends to open a session.
type StartInput struct {
	Challenge string `json:"challenge"`
	Answer    string `json:"answer"`
	PageURL   string `json:"page_url"`
	PageTitle string `json:"page_title"`
	Referrer  string `json:"referrer"`
	Language  string `json:"language"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
	// Text is the first message, or the message of the offline form.
	Text string `json:"text"`
}

// Visitor is who sends a request: the client's address and browser.
type Visitor struct {
	Address   string
	UserAgent string
}

// pageURL keeps a page address of http or https without its user part
// and fragment; anything else is dropped.
func pageURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 1000 {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	u.User, u.Fragment = nil, ""
	return u.String()
}

var phoneChars = "0123456789+ ()-/"

func (s *Service) checkPrechat(w Widget, in *StartInput) error {
	in.Name = oneLine(in.Name)
	in.Email = strings.TrimSpace(in.Email)
	in.Phone = oneLine(in.Phone)
	field := func(state, v string, ok bool) error {
		if v == "" {
			if state == FieldRequired {
				return ErrFieldInvalid
			}
			return nil
		}
		if state == FieldOff || !ok {
			return ErrFieldInvalid
		}
		return nil
	}
	if err := field(w.Prechat.Name, in.Name, runes(in.Name) <= MaxNameRunes); err != nil {
		return err
	}
	if err := field(w.Prechat.Email, in.Email, ValidMail(in.Email)); err != nil {
		return err
	}
	return field(w.Prechat.Phone, in.Phone, len(in.Phone) <= 30 && strings.Trim(in.Phone, phoneChars) == "")
}

func cut(s string, n int) string {
	if runes(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

// widgetSessionsPerHour is the most sessions one widget opens in an hour
// from every address together, so a flood from many addresses cannot fill
// the store.
const widgetSessionsPerHour = 2000

// admit counts a new session or offline message against the limits.
func (s *Service) admit(w Widget, v Visitor) error {
	addr := addressKey(v.Address)
	if !s.limits.take("session|"+w.ID+"|"+addr, w.Limits.SessionsPerHour, time.Hour) {
		return ErrRateLimited
	}
	if !s.limits.take("widget|"+w.ID, widgetSessionsPerHour, time.Hour) {
		return ErrBusy
	}
	return nil
}

// StartSession opens a visitor's session after the challenge. With a
// first message (Text) it goes to the agents at once.
func (s *Service) StartSession(ctx context.Context, w Widget, v Visitor, in StartInput) (string, Session, error) {
	id, _ := ParseID(w.ID)
	if err := s.checkPrechat(w, &in); err != nil {
		return "", Session{}, err
	}
	text := cleanText(in.Text)
	if runes(text) > MaxMessageRunes {
		return "", Session{}, ErrMessageInvalid
	}
	if err := s.verify(ctx, w, in.Challenge, in.Answer); err != nil {
		return "", Session{}, err
	}
	if err := s.admit(w, v); err != nil {
		return "", Session{}, err
	}
	if text != "" && !s.Online(ctx, w) {
		return "", Session{}, ErrOffline
	}
	if text != "" {
		// A new chat: the widget must have room for it (WaitingChats and
		// the bucket), and the room is held until its conversation exists.
		g := s.gate(w, false)
		g.Lock()
		defer g.Unlock()
		if err := s.admitChat(ctx, w, v.Address, false); err != nil {
			return "", Session{}, err
		}
	}
	token := newToken()
	now := s.now()
	lang := knownLanguage(in.Language)
	sid, err := s.o.DB.Insert(ctx, `INSERT INTO chat_widget_sessions (widget_id, token_hash, address, user_agent, page_url, page_title,
		referrer, language, name, email, phone, created_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, HashToken(token), v.Address, BrowserName(v.UserAgent), pageURL(in.PageURL), cut(oneLine(in.PageTitle), 200),
		pageURL(in.Referrer), lang, in.Name, in.Email, in.Phone, store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		return "", Session{}, err
	}
	x, err := GetSession(ctx, s.o.DB, sid)
	if err != nil {
		return "", Session{}, err
	}
	if text != "" {
		if _, err := s.send(ctx, w, x, text, nil, true); err != nil {
			return "", Session{}, err
		}
		x, _ = GetSession(ctx, s.o.DB, sid)
	}
	return token, x, nil
}

// Message is a line of the conversation as the visitor sees it.
type Message struct {
	ID        string `json:"id"`
	Direction string `json:"direction"`
	Author    string `json:"author"`
	Text      string `json:"text"`
	Code      string `json:"code"`
	// Files are the files of a visitor's message, by name and size only:
	// the visitor's browser gets no file back.
	Files     []MessageFile `json:"files"`
	CreatedAt httpx.Time    `json:"created_at"`
}

// MessageFile is a file of a visitor's message as the visitor sees it.
type MessageFile struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
}

// The directions of a message.
const (
	DirectionIn     = "in"
	DirectionOut    = "out"
	DirectionSystem = "system"
)

// The codes of the widget's own lines.
const (
	CodeEndedByVisitor = "ended_by_visitor"
	CodeEndedByAgent   = "ended_by_agent"
	// CodeMissed ends a chat nobody answered within AnswerMinutes; the
	// widget offers its offline form after it.
	CodeMissed      = "missed"
	CodeCallStarted = "call_started"
	CodeOfflineSent = "offline_sent"
)

func (s *Service) addMessage(ctx context.Context, q store.Querier, sid int64, dir, author, text, code string, files []MessageFile, chatMessageID int64) (int64, error) {
	var cm any
	if chatMessageID != 0 {
		cm = chatMessageID
	}
	list := ""
	if len(files) > 0 {
		list = marshal(files)
	}
	return q.Insert(ctx, `INSERT INTO chat_widget_messages (session_id, direction, author_name, body, system_code, files, chat_message_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, sid, dir, author, text, code, list, cm, store.TimeValue(s.now()))
}

// filesOf reads the files column of a message.
func filesOf(list string) []MessageFile {
	out := []MessageFile{}
	if list != "" {
		_ = json.Unmarshal([]byte(list), &out)
	}
	return out
}

// Send takes a visitor's message: it is kept for the visitor and goes to
// the agents. A session whose chat has not begun needs the widget online.
// files are ids of the session's uploads (Upload) the message takes; a
// message with files may have no text.
func (s *Service) Send(ctx context.Context, w Widget, x Session, text string, files []string) (Message, error) {
	ids, err := fileIDs(files)
	if err != nil {
		return Message{}, err
	}
	return s.send(ctx, w, x, text, ids, false)
}

// fileIDs reads the file ids of a message: at most MaxFilesPerMessage,
// each once.
func fileIDs(files []string) ([]int64, error) {
	if len(files) > MaxFilesPerMessage {
		return nil, ErrFilesInvalid
	}
	out := make([]int64, 0, len(files))
	for _, f := range files {
		id, ok := ParseID(f)
		if !ok || slices.Contains(out, id) {
			return nil, ErrFilesInvalid
		}
		out = append(out, id)
	}
	return out, nil
}

// send is Send; admitted says the caller let a new chat in already and
// holds the widget's gate.
func (s *Service) send(ctx context.Context, w Widget, x Session, text string, files []int64, admitted bool) (Message, error) {
	text = cleanText(text)
	if (text == "" && len(files) == 0) || runes(text) > MaxMessageRunes {
		return Message{}, ErrMessageInvalid
	}
	if x.EndedAt != nil {
		return Message{}, ErrSessionEnded
	}
	if !s.limits.take("message|"+x.ID, w.Limits.MessagesPerMinute, time.Minute) {
		return Message{}, ErrRateLimited
	}
	if s.o.Inbox == nil {
		return Message{}, ErrChatUnavailable
	}
	if x.ConversationID == "" && !s.Online(ctx, w) {
		return Message{}, ErrOffline
	}
	if x.ConversationID == "" && !admitted {
		g := s.gate(w, false)
		g.Lock()
		defer g.Unlock()
		if err := s.admitChat(ctx, w, x.Address, false); err != nil {
			return Message{}, err
		}
	}
	sid, _ := ParseID(x.ID)
	wid, _ := ParseID(w.ID)
	dept, _ := ParseID(w.DepartmentID)
	conv, _ := ParseID(x.ConversationID)
	newConv, err := s.o.Inbox.Deliver(ctx, Delivery{ConversationID: conv, DepartmentID: dept, Destination: w.Destination, WidgetID: wid,
		WidgetName: w.Name, SessionID: sid, VisitorName: x.Name, Text: text, Files: files, Offline: x.Offline})
	if err != nil {
		return Message{}, err
	}
	// The visitor's own copy lists the files by name and size.
	list := s.messageFiles(ctx, sid, files)
	var mid int64
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if newConv != conv {
			if _, err := tx.Exec(ctx, `UPDATE chat_widget_sessions SET conversation_id = ? WHERE id = ?`, newConv, sid); err != nil {
				return err
			}
		}
		var err error
		mid, err = s.addMessage(ctx, tx, sid, DirectionIn, x.Name, text, "", list, 0)
		return err
	})
	if err != nil {
		return Message{}, err
	}
	s.touch(ctx, sid, "", "")
	s.notify(sid)
	return s.message(ctx, mid)
}

// messageFiles lists a session's files by name and size, for the
// visitor's copy of a message.
func (s *Service) messageFiles(ctx context.Context, sid int64, files []int64) []MessageFile {
	var out []MessageFile
	for _, id := range files {
		var f MessageFile
		if err := s.o.DB.QueryRow(ctx, `SELECT name, size_bytes FROM chat_files WHERE id = ? AND widget_session_id = ?`, id, sid).
			Scan(&f.Name, &f.SizeBytes); err == nil {
			out = append(out, f)
		}
	}
	return out
}

// Upload keeps a file a visitor will send. The session must still be
// open, the widget must take files, and the file must be within the
// visitor limits: MaxFilesPerSession in all, FilesPerMinute per session,
// FilesPerHourPerAddress per client address across sessions and widgets,
// the widget's VisitorFilesMBPerDay, and room on the chat's disk. read
// reads the file; it is called only once the limits let the file in and
// an upload slot is held, so a refused upload is not read.
func (s *Service) Upload(ctx context.Context, w Widget, x Session, v Visitor, read func() (name string, data []byte, err error)) (File, error) {
	if x.EndedAt != nil {
		return File{}, ErrSessionEnded
	}
	if s.o.Inbox == nil {
		return File{}, ErrChatUnavailable
	}
	if w.VisitorFilesMBPerDay <= 0 {
		return File{}, ErrFilesOff
	}
	sid, _ := ParseID(x.ID)
	wid, _ := ParseID(w.ID)
	addr := addressKey(v.Address)
	var n int
	if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM chat_files WHERE widget_session_id = ?`, sid).Scan(&n); err != nil {
		return File{}, err
	}
	if n >= MaxFilesPerSession {
		s.tripped("files_per_session", w, addr)
		return File{}, ErrFilesTooMany
	}
	if !s.limits.take("file|"+x.ID, FilesPerMinute, time.Minute) {
		s.tripped("files_per_minute", w, addr)
		return File{}, ErrFilesRateLimited
	}
	if !s.limits.take("file-address|"+addr, FilesPerHourPerAddress, time.Hour) {
		s.tripped("files_per_hour_per_address", w, addr)
		return File{}, ErrFilesRateLimited
	}
	if err := s.o.Inbox.Room(ctx); err != nil {
		s.tripped("disk", w, addr)
		return File{}, err
	}
	ceiling := int64(w.VisitorFilesMBPerDay) << 20
	if used, err := s.visitorBytes(ctx, wid); err != nil {
		return File{}, err
	} else if used >= ceiling {
		s.tripped("files_per_day", w, addr)
		return File{}, ErrFilesDayFull
	}
	release, err := s.uploadSlot(v)
	if err != nil {
		s.tripped("uploads_at_once", w, addr)
		return File{}, err
	}
	defer release()
	name, data, err := read()
	if err != nil {
		return File{}, err
	}
	// Counted again with the file: other uploads of the widget may have
	// come in while it was read.
	if used, err := s.visitorBytes(ctx, wid); err != nil {
		return File{}, err
	} else if used+int64(len(data)) > ceiling {
		s.tripped("files_per_day", w, addr)
		return File{}, ErrFilesDayFull
	}
	dept, _ := ParseID(w.DepartmentID)
	f, err := s.o.Inbox.Upload(ctx, FileUpload{SessionID: sid, DepartmentID: dept, Name: name, Data: data})
	if err != nil {
		return File{}, err
	}
	s.touch(ctx, sid, "", "")
	return f, nil
}

// visitorBytes is the size of the files the widget's visitors uploaded in
// the last 24 hours, sent or not.
func (s *Service) visitorBytes(ctx context.Context, widgetID int64) (int64, error) {
	var n sql.NullInt64
	err := s.o.DB.QueryRow(ctx, `SELECT SUM(f.size_bytes) FROM chat_files f JOIN chat_widget_sessions x ON x.id = f.widget_session_id
		WHERE x.widget_id = ? AND f.created_at >= ?`, widgetID, store.TimeValue(s.now().Add(-24*time.Hour))).Scan(&n)
	return n.Int64, err
}

// tripped tells the server log that a visitor limit refused a file: once
// an hour per limit, widget and address, however many requests it refuses.
func (s *Service) tripped(limit string, w Widget, addr string) {
	if !s.limits.take("tripped|"+limit+"|"+w.ID+"|"+addr, 1, time.Hour) {
		return
	}
	logging.Logf("widget", "WARN: widget %s (%s) refuses files from %s: the limit %s is reached; said once an hour", w.ID, w.Name, addr, limit)
}

// uploadSlot holds one of the UploadsAtOnce reads of the server and one of
// the visitor's address; release gives both back.
func (s *Service) uploadSlot(v Visitor) (release func(), err error) {
	key := "upload-address|" + addressKey(v.Address)
	if !s.limits.hold(key, UploadsPerAddressAtOnce) {
		return nil, ErrFilesRateLimited
	}
	if !s.limits.hold("uploads", UploadsAtOnce) {
		s.limits.release(key)
		return nil, ErrFilesRateLimited
	}
	return func() {
		s.limits.release("uploads")
		s.limits.release(key)
	}, nil
}

func (s *Service) message(ctx context.Context, id int64) (Message, error) {
	var m Message
	var mid int64
	var files string
	err := s.o.DB.QueryRow(ctx, `SELECT id, direction, author_name, body, system_code, files, created_at FROM chat_widget_messages WHERE id = ?`, id).
		Scan(&mid, &m.Direction, &m.Author, &m.Text, &m.Code, &files, &m.CreatedAt)
	m.ID, m.Files = idText(mid), filesOf(files)
	return m, err
}

// Messages lists a session's messages after an id, oldest first, at most
// limit.
func (s *Service) Messages(ctx context.Context, sid, afterID int64, limit int) ([]Message, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT id, direction, author_name, body, system_code, files, created_at FROM chat_widget_messages
		WHERE session_id = ? AND id > ? ORDER BY id LIMIT ?`, sid, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		var id int64
		var files string
		if err := rows.Scan(&id, &m.Direction, &m.Author, &m.Text, &m.Code, &files, &m.CreatedAt); err != nil {
			return nil, err
		}
		m.ID, m.Files = idText(id), filesOf(files)
		out = append(out, m)
	}
	return out, rows.Err()
}

// touch marks a session as seen now and keeps the page the visitor is on.
func (s *Service) touch(ctx context.Context, sid int64, page, title string) {
	page = pageURL(page)
	var err error
	if page != "" {
		_, err = s.o.DB.Exec(ctx, `UPDATE chat_widget_sessions SET last_seen_at = ?, page_url = ?, page_title = ? WHERE id = ?`,
			store.TimeValue(s.now()), page, cut(oneLine(title), 200), sid)
	} else {
		_, err = s.o.DB.Exec(ctx, `UPDATE chat_widget_sessions SET last_seen_at = ? WHERE id = ?`, store.TimeValue(s.now()), sid)
	}
	if err != nil {
		logging.Logf("widget", "WARN: mark session %d seen: %v", sid, err)
	}
}

// PollAnswer is what a poll answers: the new messages and the session's
// state.
type PollAnswer struct {
	Messages []Message `json:"messages"`
	Ended    bool      `json:"ended"`
	// Waiting is true while no agent answered yet.
	Waiting bool `json:"waiting"`
}

// maxPollsPerAddress is how many polls one address may hold open at once.
const maxPollsPerAddress = 20

// Poll answers the messages after afterID, and waits up to PollWait for
// one when there are none. The visitor's page and the time it was seen
// are kept.
func (s *Service) Poll(ctx context.Context, x Session, v Visitor, afterID int64, page, title string) (PollAnswer, error) {
	sid, _ := ParseID(x.ID)
	if !s.limits.hold("poll|"+addressKey(v.Address), maxPollsPerAddress) {
		return PollAnswer{}, ErrRateLimited
	}
	defer s.limits.release("poll|" + addressKey(v.Address))
	s.touch(ctx, sid, page, title)
	ch := s.wait(sid)
	defer s.unwait(sid, ch)
	deadline := time.NewTimer(s.o.PollWait)
	defer deadline.Stop()
	for {
		msgs, err := s.Messages(ctx, sid, afterID, 100)
		if err != nil {
			return PollAnswer{}, err
		}
		cur, err := GetSession(ctx, s.o.DB, sid)
		if err != nil {
			return PollAnswer{}, err
		}
		answer := PollAnswer{Messages: msgs, Ended: cur.EndedAt != nil, Waiting: s.waiting(ctx, sid)}
		if len(msgs) > 0 || answer.Ended {
			return answer, nil
		}
		select {
		case <-ch:
		case <-deadline.C:
			return answer, nil
		case <-ctx.Done():
			return answer, nil
		}
	}
}

// waiting reports a session whose conversation has no answer from an
// agent yet.
func (s *Service) waiting(ctx context.Context, sid int64) bool {
	var in, out int
	_ = s.o.DB.QueryRow(ctx, `SELECT
		COALESCE(SUM(CASE WHEN direction = 'in' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN direction = 'out' THEN 1 ELSE 0 END), 0)
		FROM chat_widget_messages WHERE session_id = ?`, sid).Scan(&in, &out)
	return in > 0 && out == 0
}

func (s *Service) wait(sid int64) chan struct{} {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.waiters[sid] = append(s.waiters[sid], ch)
	s.mu.Unlock()
	return ch
}

func (s *Service) unwait(sid int64, ch chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.waiters[sid]
	for i, c := range list {
		if c == ch {
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(s.waiters, sid)
	} else {
		s.waiters[sid] = list
	}
}

func (s *Service) notify(sid int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ch := range s.waiters[sid] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// End ends a session for the visitor.
func (s *Service) End(ctx context.Context, x Session) error {
	if x.EndedAt != nil {
		return nil
	}
	sid, _ := ParseID(x.ID)
	if err := s.endSession(ctx, sid, "visitor", CodeEndedByVisitor); err != nil {
		return err
	}
	if conv, ok := ParseID(x.ConversationID); ok && s.o.Inbox != nil {
		if err := s.o.Inbox.Ended(ctx, conv, sid, EndedVisitor); err != nil {
			logging.Logf("widget", "WARN: tell the chat that session %d ended: %v", sid, err)
		}
	}
	return nil
}

func (s *Service) endSession(ctx context.Context, sid int64, by, code string) error {
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(ctx, `UPDATE chat_widget_sessions SET ended_at = ?, ended_by = ? WHERE id = ? AND ended_at IS NULL`,
			store.TimeValue(s.now()), by, sid)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		_, err = s.addMessage(ctx, tx, sid, DirectionSystem, "", "", code, nil, 0)
		return err
	})
	if err == nil {
		s.notify(sid)
		s.calls.endSession(sid)
	}
	return err
}

// Rate keeps the visitor's rating of the chat: good or bad, with a
// comment.
func (s *Service) Rate(ctx context.Context, w Widget, x Session, rating, comment string) error {
	if !w.RatingsEnabled {
		return ErrRatingsOff
	}
	comment = cleanText(comment)
	if (rating != "good" && rating != "bad") || runes(comment) > MaxTextRunes {
		return ErrRatingInvalid
	}
	if x.ConversationID == "" {
		return ErrRatingInvalid
	}
	sid, _ := ParseID(x.ID)
	_, err := s.o.DB.Exec(ctx, `UPDATE chat_widget_sessions SET rating = ?, rating_comment = ? WHERE id = ?`, rating, comment, sid)
	return err
}

// transcriptsPerHour is how many transcripts one address may ask for.
const transcriptsPerHour = 5

// Transcript mails the conversation as the visitor sees it. Only a
// session an agent answered may ask, and only once, so the server is no
// way to send mail of a stranger's making to a stranger.
func (s *Service) Transcript(ctx context.Context, w Widget, x Session, v Visitor, to, lang string) error {
	if !w.TranscriptEnabled || s.o.Mail == nil {
		return ErrTranscriptOff
	}
	to = strings.TrimSpace(to)
	if !ValidMail(to) {
		return ErrFieldInvalid
	}
	sid, _ := ParseID(x.ID)
	msgs, err := s.Messages(ctx, sid, 0, 500)
	if err != nil {
		return err
	}
	answered := false
	for _, m := range msgs {
		if m.Direction == DirectionOut {
			answered = true
		}
	}
	if !answered {
		return ErrTranscriptOff
	}
	if !s.limits.take("transcript|"+addressKey(v.Address), transcriptsPerHour, time.Hour) ||
		!s.limits.take("transcript-session|"+x.ID, 1, 24*time.Hour) {
		return ErrRateLimited
	}
	if !IsLanguage(lang) {
		lang = "en"
	}
	return s.o.Mail.Transcript(ctx, to, lang, w, x, msgs)
}

// Offline takes a message of the offline form: a session that is marked
// offline, its message to the agents (they find it waiting in the chat),
// and a mail to the widget's address when it has one.
func (s *Service) Offline(ctx context.Context, w Widget, v Visitor, in StartInput) error {
	if !w.OfflineForm {
		return ErrOffline
	}
	id, _ := ParseID(w.ID)
	in.Name, in.Email = oneLine(in.Name), strings.TrimSpace(in.Email)
	text := cleanText(in.Text)
	if in.Name == "" || runes(in.Name) > MaxNameRunes || !ValidMail(in.Email) || text == "" || runes(text) > MaxMessageRunes {
		return ErrFieldInvalid
	}
	in.Phone = oneLine(in.Phone)
	if len(in.Phone) > 30 || strings.Trim(in.Phone, phoneChars) != "" {
		return ErrFieldInvalid
	}
	if err := s.verify(ctx, w, in.Challenge, in.Answer); err != nil {
		return err
	}
	if err := s.admit(w, v); err != nil {
		return err
	}
	// An offline message waits in the chat like a chat nobody answered,
	// in room of its own: offline messages cannot make the live chat busy.
	g := s.gate(w, true)
	g.Lock()
	defer g.Unlock()
	if err := s.admitChat(ctx, w, v.Address, true); err != nil {
		return err
	}
	now := s.now()
	sid, err := s.o.DB.Insert(ctx, `INSERT INTO chat_widget_sessions (widget_id, token_hash, address, user_agent, page_url, page_title,
		referrer, language, name, email, phone, offline, created_at, last_seen_at, ended_at, ended_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, 'visitor')`,
		id, HashToken(newToken()), v.Address, BrowserName(v.UserAgent), pageURL(in.PageURL), cut(oneLine(in.PageTitle), 200),
		pageURL(in.Referrer), knownLanguage(in.Language), in.Name, in.Email, in.Phone,
		store.TimeValue(now), store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		return err
	}
	if _, err := s.addMessage(ctx, s.o.DB, sid, DirectionIn, in.Name, text, "", nil, 0); err != nil {
		return err
	}
	x, err := GetSession(ctx, s.o.DB, sid)
	if err != nil {
		return err
	}
	if s.o.Inbox != nil {
		dept, _ := ParseID(w.DepartmentID)
		conv, err := s.o.Inbox.Deliver(ctx, Delivery{DepartmentID: dept, Destination: w.Destination, WidgetID: id, WidgetName: w.Name,
			SessionID: sid, VisitorName: in.Name, Text: text, Offline: true})
		if err != nil {
			logging.Logf("widget", "WARN: hand an offline message of widget %d to the chat: %v", id, err)
		} else {
			_, _ = s.o.DB.Exec(ctx, `UPDATE chat_widget_sessions SET conversation_id = ? WHERE id = ?`, conv, sid)
		}
	}
	if s.o.Mail != nil && w.OfflineMailTo != "" {
		if err := s.o.Mail.OfflineMessage(ctx, w, x, text); err != nil {
			logging.Logf("widget", "WARN: mail an offline message of widget %d: %v", id, err)
		}
	}
	return nil
}

// Reply is an agent's answer to a visitor: the channel "web" hands it
// here. author is the agent's name; the widget shows the name its look
// says.
func (s *Service) Reply(ctx context.Context, sessionID int64, author, firstName, text string, chatMessageID int64) error {
	x, err := GetSession(ctx, s.o.DB, sessionID)
	if err != nil {
		return err
	}
	if x.EndedAt != nil {
		return ErrSessionEnded
	}
	wid, _ := ParseID(x.WidgetID)
	w, err := Get(ctx, s.o.DB, wid)
	if err != nil {
		return err
	}
	author = w.Look.AgentShown(oneLine(author), oneLine(firstName))
	if _, err := s.addMessage(ctx, s.o.DB, sessionID, DirectionOut, author, cleanText(text), "", nil, chatMessageID); err != nil {
		return err
	}
	s.notify(sessionID)
	return nil
}

// AgentEnded ends the session of a conversation an agent closed.
func (s *Service) AgentEnded(ctx context.Context, conversationID int64) error {
	x, err := SessionOfConversation(ctx, s.o.DB, conversationID)
	if err != nil {
		return err
	}
	if x.EndedAt != nil {
		return nil
	}
	sid, _ := ParseID(x.ID)
	return s.endSession(ctx, sid, "agent", CodeEndedByAgent)
}

// addressKey is what the limits count an address under: IPv4 as it is,
// IPv6 as its /64.
func addressKey(addr string) string {
	ip := net.ParseIP(addr)
	if ip == nil {
		return addr
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// knownLanguage is the code when it is one of Languages, else "".
func knownLanguage(code string) string {
	if IsLanguage(code) {
		return code
	}
	return ""
}

// AgentEnd ends a visitor's session for an agent: the widget says that
// the chat ended, and the chat's conversation is told like after the
// visitor's own end.
func (s *Service) AgentEnd(ctx context.Context, x Session) error {
	if x.EndedAt != nil {
		return nil
	}
	sid, _ := ParseID(x.ID)
	if err := s.endSession(ctx, sid, "agent", CodeEndedByAgent); err != nil {
		return err
	}
	if conv, ok := ParseID(x.ConversationID); ok && s.o.Inbox != nil {
		if err := s.o.Inbox.Ended(ctx, conv, sid, EndedAgent); err != nil {
			logging.Logf("widget", "WARN: tell the chat that session %d ended: %v", sid, err)
		}
	}
	return nil
}

// VisitorFilter narrows the list of visitors.
type VisitorFilter struct {
	WidgetID int64
	// Active keeps the sessions that did not end and were seen within
	// the last minute.
	Active bool
	// Blocked is what happens to the missed chats of blocked addresses,
	// which are BlockedMissed.Sessions.
	Blocked       Blocked
	BlockedMissed []int64
}

// ListSessions lists the visitors of the widgets of the departments a
// scope reaches, newest first. missed is how many missed chats of blocked
// addresses fit the rest of the filter, listed or not.
func ListSessions(ctx context.Context, q store.Querier, scope access.Scope, f VisitorFilter, now time.Time, limit, offset int) (list []Session, total, missed int, err error) {
	if scope.None() {
		return []Session{}, 0, 0, nil
	}
	where, args := scope.SQL("w.department_id")
	if f.WidgetID != 0 {
		where += ` AND s.widget_id = ?`
		args = append(args, f.WidgetID)
	}
	if f.Active {
		where += ` AND s.ended_at IS NULL AND s.last_seen_at > ?`
		args = append(args, store.TimeValue(now.Add(-time.Minute)))
	}
	from := ` FROM chat_widget_sessions s JOIN chat_widgets w ON w.id = s.widget_id WHERE ` + where
	among := store.AmongSQL("s.id", f.BlockedMissed)
	if len(f.BlockedMissed) > 0 {
		if err := q.QueryRow(ctx, `SELECT COUNT(*)`+from+` AND `+among, args...).Scan(&missed); err != nil {
			return nil, 0, 0, err
		}
	}
	switch f.Blocked {
	case BlockedHidden:
		from += ` AND NOT (` + among + `)`
	case BlockedOnly:
		from += ` AND ` + among
	}
	if err := q.QueryRow(ctx, `SELECT COUNT(*)`+from, args...).Scan(&total); err != nil {
		return nil, 0, 0, err
	}
	cols := "s." + strings.ReplaceAll(sessionColumns, ", ", ", s.")
	rows, err := q.Query(ctx, `SELECT `+cols+from+` ORDER BY s.last_seen_at DESC, s.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, 0, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, 0, 0, err
		}
		out = append(out, x)
	}
	return out, total, missed, rows.Err()
}

// EndUnanswered ends the chats nobody answered within their widget's
// AnswerMinutes: the visitor is told (CodeMissed) and the chat's
// conversation leaves the waiting list as missed. It answers how many.
func (s *Service) EndUnanswered(ctx context.Context) (int, error) {
	now := s.now()
	type due struct{ sid, conv int64 }
	var list []due
	// Page through every candidate: a widget's long answer time must not
	// keep its chats in front of other widgets' that are due.
	page := s.o.EndPage
	for after := int64(0); ; {
		rows, err := s.o.DB.Query(ctx, `SELECT s.id, s.conversation_id, s.created_at, w.limits FROM chat_widget_sessions s
			JOIN chat_widgets w ON w.id = s.widget_id JOIN chat_conversations c ON c.id = s.conversation_id
			WHERE s.ended_at IS NULL AND s.offline = 0 AND `+unansweredSQL+` AND s.created_at < ? AND s.id > ?
			ORDER BY s.id LIMIT `+strconv.Itoa(page), store.TimeValue(now.Add(-time.Minute)), after)
		if err != nil {
			return 0, err
		}
		n := 0
		for rows.Next() {
			var sid, conv int64
			var created httpx.Time
			var raw string
			if err := rows.Scan(&sid, &conv, &created, &raw); err != nil {
				rows.Close()
				return 0, err
			}
			n, after = n+1, sid
			l := DefaultLimits()
			_ = json.Unmarshal([]byte(raw), &l)
			if l.AnswerMinutes <= 0 {
				l.AnswerMinutes = DefaultAnswerMinutes
			}
			if now.Sub(created.Time) >= time.Duration(l.AnswerMinutes)*time.Minute {
				list = append(list, due{sid, conv})
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
		if n < page {
			break
		}
	}
	n := 0
	for _, d := range list {
		if err := s.endSession(ctx, d.sid, "missed", CodeMissed); err != nil {
			return n, err
		}
		if s.o.Inbox != nil {
			if err := s.o.Inbox.Ended(ctx, d.conv, d.sid, EndedMissed); err != nil {
				logging.Logf("widget", "WARN: tell the chat that session %d was missed: %v", d.sid, err)
			}
		}
		n++
	}
	return n, nil
}
