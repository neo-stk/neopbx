// Package live is the live state of the phone system: the calls that are
// up, which devices are registered and whether the trunks are up. The
// presence of each extension comes from package presence. The Hub
// takes the call engine's live events and the link's registration and
// trunk changes, keeps the current state and publishes every change on
// the event bus as a Message. The console's push service
// (console/livepush) sends the messages to the browsers that may see
// them; docs/live-events.md is the contract.
package live

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
)

// BusType is the bus type of every live message; its Payload is a
// *Message.
const BusType events.Type = "live"

// The types of a Message.
const (
	TypeCallStarted     = "call.started"
	TypeCallRinging     = "call.ringing"
	TypeCallAnswered    = "call.answered"
	TypeCallHeld        = "call.held"
	TypeCallResumed     = "call.resumed"
	TypeCallTransferred = "call.transferred"
	TypeCallEnded       = "call.ended"
	// TypeCallMove follows a move of a call to another device of a party
	// (docs/own-devices.md).
	TypeCallMove = "call.move"
	TypeDevice   = "device.registration"
	TypeTrunk    = "trunk.state"
	// TypeTrunkCalls carries a trunk's state when its number of calls
	// changed; the console's lists of lines count with it.
	TypeTrunkCalls = "trunk.calls"
	// TypeTrunkTesting carries a trunk's state when a connection test of
	// it started or ended (Trunk.Testing); its state does not change.
	TypeTrunkTesting = "trunk.testing"
	TypePresence     = "extension.presence"
	// TypeStatus carries a change to an extension's user-selected status
	// (available, away, dnd, custom_1, custom_2).
	TypeStatus = "extension.status"
	// TypeForwarding says that an extension's call forwards changed; the
	// client reads them again.
	TypeForwarding = "extension.forwarding"
	TypeLink       = "pbx.link"
	// TypeSettings says that calls began or stopped to run on older settings
	// (refresh.Readings); GET /api/console/home says which.
	TypeSettings = "settings.readings"
	// TypeQueue carries a queue's live numbers (live/queue.go).
	TypeQueue = "queue.changed"
	// The chat's messages (package chat, docs/chat.md).
	TypeChatMessage      = "chat.message"
	TypeChatConversation = "chat.conversation"
	TypeChatRead         = "chat.read"
	TypeChatTyping       = "chat.typing"
	TypeChatOnline       = "chat.online"
	// The voicemail's messages (package voicemail, docs/live-events.md).
	TypeVoicemailMessageCreated = "voicemail.message_created"
	TypeVoicemailMessageUpdated = "voicemail.message_updated"
	TypeVoicemailMessageDeleted = "voicemail.message_deleted"
	TypeVoicemailBoxUpdated     = "voicemail.box_updated"
	// TypeCallsMissedSeen notifies an account's other devices when missed
	// calls are marked seen.
	TypeCallsMissedSeen = "calls.missed_seen"
	// TypeCallFax carries a fax call whose fax got further (a page, the
	// speed, the stage): the call's whole snapshot, like every call event.
	TypeCallFax = "call.fax"
	// TypeMeetingKnock tells a meeting's organiser who waits to be let in
	// while nobody who runs the meeting is there (package meetings).
	TypeMeetingKnock = "meeting.knock"
)

// OfMessages reports whether the type tells of somebody's voicemail messages,
// also only how many there are, or chats, which an admin who is signed in as them does not get.
func OfMessages(typ string) bool {
	switch typ {
	case TypeChatMessage, TypeChatConversation, TypeChatRead, TypeChatTyping,
		TypeVoicemailMessageCreated, TypeVoicemailMessageUpdated, TypeVoicemailMessageDeleted,
		TypeVoicemailBoxUpdated:
		return true
	}
	return false
}

// Message is one change of the live state, as the browsers get it. Only
// the member its type names is set.
type Message struct {
	Type      string     `json:"type"`
	At        httpx.Time `json:"at"`
	Call      *Call      `json:"call,omitempty"`
	Device    *Device    `json:"device,omitempty"`
	Trunk     *Trunk     `json:"trunk,omitempty"`
	Extension *Presence  `json:"extension,omitempty"`
	Link      *LinkState `json:"link,omitempty"`
	Chat      *Chat      `json:"chat,omitempty"`
	// Parking, Conference, HotDesk and Enrolment are the messages of features.go.
	Parking     *ParkSlot       `json:"slot,omitempty"`
	Conference  *ConferenceRoom `json:"room,omitempty"`
	HotDesk     *HotDesk        `json:"desk,omitempty"`
	Enrolment   *AppEnrolment   `json:"enrolment,omitempty"`
	Queue       *Queue          `json:"queue,omitempty"`
	Move        *Move           `json:"move,omitempty"`
	Voicemail   *Voicemail      `json:"voicemail,omitempty"`
	Fax         *Fax            `json:"fax,omitempty"`
	MissedCalls *MissedCalls    `json:"missed_calls,omitempty"`
	// FaxComputer is the computer of fax.print_waiting.
	FaxComputer string           `json:"computer,omitempty"`
	QueueMissed *QueueMissed     `json:"queue_missed,omitempty"`
	Status      *ExtensionStatus `json:"status,omitempty"`
	// Forwarding is the extension of extension.forwarding.
	Forwarding *ExtensionForwarding `json:"forwarding,omitempty"`
	// RingGroupCall and PagingCall are the messages of groups.go (#319).
	RingGroupCall *RingGroupCall `json:"ring_group_call,omitempty"`
	PagingCall    *PagingCall    `json:"paging_call,omitempty"`
	// Knock is the meetings package's Knock.
	Knock    *MeetingKnock `json:"knock,omitempty"`
	Audience Audience      `json:"-"`
	CallLine TrunkAccess   `json:"-"`
	// For, when set, shapes the message for one socket: full is true when
	// the socket matched Audience, and extension is its own extension id.
	// Returning nil skips the socket.
	For func(full bool, extension string) *Message `json:"-"`
}

// Key names what the message is about. A later message with the same key
// replaces an earlier one that has not gone out yet.
func (m *Message) Key() string {
	switch {
	case m.Call != nil:
		return "call:" + m.Call.ID
	case m.Device != nil:
		return "device:" + m.Device.ID
	case m.Trunk != nil:
		return "trunk:" + m.Trunk.ID
	case m.Extension != nil:
		return "extension:" + m.Extension.ID
	case m.Queue != nil:
		return "queue:" + m.Queue.ID
	case m.Move != nil:
		return "move:" + m.Move.CallID
	case m.Chat != nil:
		return m.Type + ":" + m.Chat.ConversationID + ":" + m.Chat.MessageID + ":" + m.Chat.AccountID
	case m.Parking != nil:
		return "slot:" + m.Parking.ID
	case m.Conference != nil:
		return "room:" + m.Conference.ID
	case m.HotDesk != nil:
		return "desk:" + m.HotDesk.DeviceID
	case m.Enrolment != nil:
		return "app_enrolment:" + m.Enrolment.SessionID
	case m.Voicemail != nil:
		return m.Type + ":" + m.Voicemail.BoxID + ":" + m.Voicemail.MessageID
	case m.Fax != nil:
		return "fax:" + m.Fax.ID
	case m.MissedCalls != nil:
		return missedCallsKey(m)
	case m.QueueMissed != nil:
		return TypeQueueMissedHandled + ":" + m.QueueMissed.CallID
	case m.Status != nil:
		return "extension.status:" + m.Status.ExtensionID
	case m.RingGroupCall != nil:
		return TypeRingGroupCall + ":" + m.RingGroupCall.CallID
	case m.PagingCall != nil:
		return TypePagingCall + ":" + m.PagingCall.CallID
	case m.Knock != nil:
		return TypeMeetingKnock + ":" + m.Knock.MeetingID
	}
	return m.Type
}

// Audience says who may get a message. A person gets it when they hold
// Permission (or any of Permissions) in Department (in one of Departments
// when that is set), when they are a member of one of MemberDepartments
// (or any signed-in non-restricted account when PublishedDepartment is
// set), when their own extension is one of Extensions, or when their
// account is one of Accounts. When every field is empty, the message
// reaches everyone signed in.
type Audience struct {
	Permission string
	// Permissions, when set, are additional permissions any of which
	// matches alongside Permission in Department or Departments.
	Permissions []string
	// Department 0 is reached only by a permission of a system role.
	Department int64
	// Departments, when set, replace Department: holding Permission in any
	// of them is enough (a trunk's departments).
	Departments []int64
	// MemberDepartments reaches every non-restricted account that is a
	// member of at least one of these departments.
	MemberDepartments []int64
	// PublishedDepartment reaches every non-restricted signed-in account
	// (for a published department outside multi-company mode).
	PublishedDepartment bool
	Extensions          []string
	Accounts            []int64
	// ExcludeAccount skips sockets of this account (for events such as
	// chat.online that notify colleagues rather than the account itself).
	ExcludeAccount int64
	// OwnOnly excludes sockets where an admin is viewing the account via
	// "sign in as".
	OwnOnly bool
	// UnlessPermission, when set, skips accounts that hold it in
	// Department: a call that leaves someone's own view is taken off it
	// only where the department's calls are not shown anyway.
	UnlessPermission string
	// Reach, when set, also reaches every non-restricted account whose
	// grants it accepts: a feature's own rule of who may see the thing
	// (a fax box's, fax.Reaches).
	Reach func(g Granter) bool
}

// Granter is what an Audience's Reach asks of an account's grants
// (*access.Grants).
type Granter interface {
	HasIn(permission string, department int64) bool
}

type TrunkViewer interface {
	Granter
	Has(permission string) bool
}

type TrunkAccess struct {
	shared      bool
	departments map[string]int
}

func AccessToTrunk(trunk engine.Trunk, multiCompany bool) TrunkAccess {
	return TrunkAccess{shared: !multiCompany && len(trunk.Departments) == 0, departments: trunk.Departments}
}

func (line TrunkAccess) VisibleTo(viewer TrunkViewer, permission string) bool {
	if line.shared {
		return viewer.Has(permission)
	}
	if viewer.HasIn(permission, 0) {
		return true
	}
	for department := range line.departments {
		if viewer.HasIn(permission, parseID(department)) {
			return true
		}
	}
	return false
}

func (line TrunkAccess) MayNameInCall(viewer TrunkViewer) bool {
	return line.VisibleTo(viewer, "call.view") || line.VisibleTo(viewer, "trunk.view")
}

// ExtensionStatus is a change to an extension's user-selected status
// (available, away, dnd, custom_1, custom_2).
type ExtensionStatus struct {
	ExtensionID  string      `json:"extension_id"`
	Extension    string      `json:"extension"`
	DepartmentID string      `json:"department_id"`
	Status       string      `json:"status"`
	Message      string      `json:"message"`
	Until        *httpx.Time `json:"until"`
}

// ExtensionForwarding names an extension whose call forwards changed. Where
// they go is left out: who may read it asks the API.
type ExtensionForwarding struct {
	ExtensionID string `json:"extension_id"`
}

// Chat is a change in a conversation or a colleague's chat online state.
// A message carries the whole message (chat.message); a change of the
// conversation itself only its id, and the page loads it as the viewer
// sees it (chat.conversation); a read mark names the account and the
// newest message it read (chat.read); typing names who types
// (chat.typing); online names an account whose console-events socket
// count moved between zero and one (chat.online). A conversation the
// reader lost comes as chat.conversation with gone set.
type Chat struct {
	ConversationID string          `json:"conversation_id,omitempty"`
	MessageID      string          `json:"message_id,omitempty"`
	AccountID      string          `json:"account_id,omitempty"`
	Name           string          `json:"name,omitempty"`
	LastReadID     string          `json:"last_read_id,omitempty"`
	Message        json.RawMessage `json:"message,omitempty"`
	// Gone says the reader can no longer read the conversation (removed
	// from a group, another agent took it, deleted): the page drops it
	// without asking for it.
	Gone bool `json:"gone,omitempty"`
	// Online is set on chat.online: whether the account has at least one
	// active console-events socket.
	Online *bool `json:"online,omitempty"`
}

// Party is one side of a live call.
type Party struct {
	ExtensionID string `json:"extension_id"`
	Extension   string `json:"extension"`
	Name        string `json:"name"`
	DeviceID    string `json:"device_id"`
	Number      string `json:"number"`
	TrunkID     string `json:"trunk_id"`
}

// Call is a live call. GET /api/calls/live answers the same shape.
type Call struct {
	ID           string `json:"id"`
	State        string `json:"state"`
	Direction    string `json:"direction"`
	DepartmentID string `json:"department_id"`
	TrunkID      string `json:"trunk_id"`
	TrunkName    string `json:"trunk_name"`
	Emergency    bool   `json:"emergency"`
	// HelpLine marks a call to a help line (decision P86): To has no
	// number, people see "Help line".
	HelpLine   bool        `json:"help_line"`
	OnHold     bool        `json:"on_hold"`
	From       Party       `json:"from"`
	To         Party       `json:"to"`
	AnsweredBy *Party      `json:"answered_by"`
	Ringing    []string    `json:"ringing_device_ids"`
	StartedAt  httpx.Time  `json:"started_at"`
	AnsweredAt *httpx.Time `json:"answered_at"`
	EndedAt    *httpx.Time `json:"ended_at"`
	Outcome    string      `json:"outcome"`
	EndedBy    string      `json:"ended_by"`
	// Parties are who talk now (two, or three in a conference of three);
	// a transfer changes them. OnHold is set while a party holds the
	// call, HeldBy names it.
	Parties []Party `json:"parties"`
	HeldBy  *Party  `json:"held_by"`
	// Adding is who rings to join the call (POST /api/calls/{id}/add), or
	// for a few seconds why nobody joined; null otherwise.
	Adding *Adding `json:"adding"`
	// Kind is "fax" for a fax call (received, detected, taken as a fax or
	// sent from a fax box) and "voice" for every other call; Fax then
	// says which box, which way and how far the fax got.
	Kind string   `json:"kind"`
	Fax  *CallFax `json:"fax"`

	// accounts are the people the call is of (Accounts), filled by the hub.
	// They are not sent.
	accounts []int64
}

// Adding is a party being added to a call: State is "ringing", or
// "failed" with the reason (no_answer, busy, declined, unavailable or
// failed).
type Adding struct {
	Party  Party  `json:"party"`
	State  string `json:"state"`
	Reason string `json:"reason"`
}

// The kinds of a call.
const (
	KindVoice = "voice"
	KindFax   = "fax"
)

// CallFax is the fax of a fax call (docs/fax.md, A fax call in the call
// data).
type CallFax struct {
	BoxID string `json:"box_id"`
	// Direction is "in" or "out".
	Direction string `json:"direction"`
	// Stage is "dialling", "connected" (the machines negotiate),
	// "transferring" or "ended".
	Stage string `json:"stage"`
	// Page is the page going over now, 0 before the first; PagesDone the
	// pages that went over whole; PageCount the pages of a sent fax, 0 for
	// a received one.
	Page      int  `json:"page"`
	PagesDone int  `json:"pages_done"`
	PageCount int  `json:"page_count"`
	RateBPS   int  `json:"rate_bps"`
	T38       bool `json:"t38"`
	// How far the page is when the answer or message is made, how long it
	// takes in all and how long the fax still takes, as Fax has them.
	PageElapsedMS  int64 `json:"page_elapsed_ms"`
	PageEstimateMS int64 `json:"page_estimate_ms"`
	LeftMS         int64 `json:"left_ms"`
}

// CallFaxOf is a fax call's fax from the engine's, nil for a voice
// call.
func CallFaxOf(f *engine.FaxCall) *CallFax {
	if f == nil {
		return nil
	}
	now := time.Now()
	return &CallFax{BoxID: f.BoxID, Direction: f.Direction, Stage: string(f.Stage), Page: f.Page, PagesDone: f.PagesDone,
		PageCount: f.PageCount, RateBPS: f.RateBPS, T38: f.T38, PageElapsedMS: f.Pace.Elapsed(now).Milliseconds(),
		PageEstimateMS: f.Pace.Page.Milliseconds(), LeftMS: f.Pace.Left(now).Milliseconds()}
}

// KindOf is the kind of a call with the engine's fax.
func KindOf(f *engine.FaxCall) string {
	if f != nil {
		return KindFax
	}
	return KindVoice
}

// Accounts are the people who see the call as their own: whoever had one of
// the extensions on it now, or that it rings for (decision P144,
// engine.CallSnapshot.Audience), when that extension came to the call. An
// extension that changes hands meanwhile leaves the call with them (#2777).
// A call event goes to them and to whoever may see calls of its department.
func (c *Call) Accounts() []int64 { return c.accounts }

// Department is the call's department as a number, 0 for none.
func (c *Call) Department() int64 { return parseID(c.DepartmentID) }

// Device is a device's registration.
type Device struct {
	ID           string `json:"id"`
	ExtensionID  string `json:"extension_id"`
	DepartmentID string `json:"department_id"`
	Registered   bool   `json:"registered"`
}

// The states of a trunk.
const (
	TrunkUp      = "up"
	TrunkDown    = "down"
	TrunkUnknown = "unknown"
)

// Trunk is a trunk's state: up when its registration holds (or, for a
// trunk that does not register, when Asterisk reaches the provider), down
// when the registration failed or the provider is not reached, unknown
// before Asterisk said anything.
type Trunk struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	// Registration is Asterisk's word for the registration
	// ("Registered", "Unregistered", "Rejected"), "" for a trunk that does
	// not register.
	Registration string `json:"registration"`
	// Reachable is whether Asterisk reaches the provider, nil when it does
	// not check.
	Reachable *bool `json:"reachable"`
	// Since is when the trunk's state began, nil while it is unknown: when
	// the hub saw it change, or, for the first state it sees after the
	// server started, when the event log says it began (Hub.SeedTrunks).
	// SinceAtLeast is true when nothing tells that time: Since is then
	// when the hub first saw the state, and it began then or earlier.
	Since        *httpx.Time `json:"since"`
	SinceAtLeast bool        `json:"-"`
	// CallsUp counts the live calls on the trunk.
	CallsUp int `json:"calls_up"`
	// Testing is true while a connection test of the trunk runs (left out
	// otherwise; webhooks never hear it); State, Registration, Reachable
	// and Since keep what they were before it.
	Testing bool `json:"testing,omitempty"`
}

// The presence states of an extension.
const (
	PresenceOffline = "offline"
	PresenceIdle    = "idle"
	PresenceRinging = "ringing"
	PresenceOnCall  = "on_call"
	PresenceOnHold  = "on_hold"
)

// Presence is what an extension does and the status its person set, as the
// presence service works them out (presence.Entry.Live), the one reckoning
// behind the console, the apps, the call control API and the lamps of desk
// phones. State is offline when none of its devices is registered and it
// has no call, ringing while a call rings there, on_call while it calls out
// or talks, on_hold while it holds its only call, else idle.
type Presence struct {
	ID           string `json:"id"`
	Extension    string `json:"extension"`
	DepartmentID string `json:"department_id"`
	State        string `json:"state"`
	// Ringing is set while a call rings there, also during another call.
	Ringing bool `json:"ringing"`
	// Status is available, away, dnd or another status the person set.
	Status            string `json:"status"`
	StatusMessage     string `json:"status_message"`
	RegisteredDevices int    `json:"registered_devices"`
	Calls             int    `json:"calls"`
}

// PublishPresence puts an extension's presence on the bus.
func PublishPresence(bus *events.Bus, p Presence, to Audience) {
	publish(bus, &Message{Type: TypePresence, Extension: &p, Audience: to})
}

// Move is a move of a live call to another device of the person who
// talks in it: it rings there (ringing), the call is there now (moved),
// or it stayed where it was (failed, with the reason).
type Move struct {
	CallID       string      `json:"call_id"`
	ExtensionID  string      `json:"extension_id"`
	FromDeviceID string      `json:"from_device_id"`
	ToDeviceID   string      `json:"to_device_id"`
	ToMobile     bool        `json:"to_mobile"`
	Take         bool        `json:"take"`
	State        string      `json:"state"`
	Reason       string      `json:"reason"`
	StartedAt    httpx.Time  `json:"started_at"`
	EndedAt      *httpx.Time `json:"ended_at"`
}

// MoveOf is the live form of an engine's move.
func MoveOf(s engine.MoveState) Move {
	m := Move{CallID: s.CallID, ExtensionID: s.ExtensionID, FromDeviceID: s.FromDeviceID, ToDeviceID: s.ToDeviceID,
		ToMobile: s.ToNumber != "", Take: s.Take, State: s.State, Reason: s.Reason, StartedAt: httpx.TimeOf(s.StartedAt)}
	if s.State != engine.MoveRinging {
		t := httpx.TimeOf(s.At)
		m.EndedAt = &t
	}
	return m
}

// LinkState is the link to Asterisk.
type LinkState struct {
	Connected bool `json:"connected"`
}

// CallOf is a live call from the engine's snapshot. trunkName names a
// trunk; it may be nil.
func CallOf(s engine.CallSnapshot, trunkName func(id string) string) Call {
	c := Call{
		ID: s.ID, State: string(s.State), Direction: string(s.Direction), DepartmentID: s.DepartmentID,
		TrunkID: s.TrunkID, Emergency: s.Emergency, HelpLine: s.HelpLine, OnHold: s.Held, From: partyOf(s.From), To: partyOf(s.To),
		Ringing: s.Ringing, StartedAt: httpx.TimeOf(s.StartedAt), AnsweredAt: timeOrNil(s), EndedAt: endOrNil(s),
		Outcome: string(s.Outcome), EndedBy: string(s.EndedBy), Kind: KindOf(s.Fax), Fax: CallFaxOf(s.Fax),
	}
	if s.State != engine.CallEnded {
		c.Outcome, c.EndedBy = "", ""
	}
	if c.Ringing == nil {
		c.Ringing = []string{}
	}
	if s.AnsweredBy != nil {
		p := partyOf(*s.AnsweredBy)
		c.AnsweredBy = &p
	}
	c.Parties = []Party{}
	for _, p := range s.Parties {
		c.Parties = append(c.Parties, partyOf(p))
	}
	if s.HeldBy != nil {
		p := partyOf(*s.HeldBy)
		c.HeldBy = &p
	}
	if a := s.Adding; a != nil {
		c.Adding = &Adding{Party: partyOf(a.Party), State: a.State, Reason: a.Reason}
	}
	if c.TrunkID != "" && trunkName != nil {
		c.TrunkName = trunkName(c.TrunkID)
	}
	return c
}

func partyOf(p engine.Party) Party {
	return Party{ExtensionID: p.ExtensionID, Extension: p.Extension, Name: p.Name, DeviceID: p.DeviceID, Number: p.Number, TrunkID: p.TrunkID}
}

func timeOrNil(s engine.CallSnapshot) *httpx.Time {
	if s.AnsweredAt.IsZero() {
		return nil
	}
	t := httpx.TimeOf(s.AnsweredAt)
	return &t
}

func endOrNil(s engine.CallSnapshot) *httpx.Time {
	if s.EndedAt.IsZero() {
		return nil
	}
	t := httpx.TimeOf(s.EndedAt)
	return &t
}

func parseID(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}
