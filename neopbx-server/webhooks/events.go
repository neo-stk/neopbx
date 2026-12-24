package webhooks

import (
	"encoding/json"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// The event types. The names are part of the payload and stay as they
// are: new ones are added, none are renamed.
const (
	// The live state (docs/live-events.md), with the same members.
	TypeCallStarted     = live.TypeCallStarted
	TypeCallRinging     = live.TypeCallRinging
	TypeCallAnswered    = live.TypeCallAnswered
	TypeCallHeld        = live.TypeCallHeld
	TypeCallResumed     = live.TypeCallResumed
	TypeCallChanged     = "call.changed"
	TypeCallTransferred = live.TypeCallTransferred
	TypeCallEnded       = live.TypeCallEnded
	TypeDevice          = live.TypeDevice
	TypeTrunk           = live.TypeTrunk
	TypePresence        = live.TypePresence
	TypeLink            = live.TypeLink
	// TypeCallRecord is the call journal's whole record of a call that
	// ended: legs, segments, times and outcome (GET /api/calls/{id}).
	TypeCallRecord = "call.record"
	// TypeCallFlowEvent is what a call flow's step "Tell the webhooks"
	// sends: the name the step gives, the call, and the values it names.
	TypeCallFlowEvent = "call_flow.event"
	// TypeQueueChanged carries a queue's live numbers after each change.
	TypeQueueChanged = "queue.changed"
	// TypeRoutePointOffered is a call that waits at a route point for an
	// application to decide where it goes (docs/call-control.md).
	TypeRoutePointOffered = "route_point.call_offered"
	// The account and security events, from the audit log. Each carries
	// the audit entry as GET /api/audit-log lists it.
	TypeAccountCreated  = "account.created"
	TypeAccountUpdated  = "account.updated"
	TypeAccountDisabled = "account.disabled"
	TypeAccountEnabled  = "account.enabled"
	TypeAccountDeleted  = "account.deleted"
	TypeSignInSucceeded = "signin.succeeded"
	TypeSignInFailed    = "signin.failed"
	TypeTokenCreated    = "token.created"
	TypeTokenRevoked    = "token.revoked"
	TypeAuditEntry      = "audit.entry"
	// TypeVoicemailReceived is a new voicemail message: the audit entry
	// voicemail.message_received with the box and the call.
	TypeVoicemailReceived = "voicemail.received"
	// TypeRecordingReady is a recording whose file is ready to play: its
	// id and its call as the call log names it, never the audio or a link.
	TypeRecordingReady = string(recording.EventReady)
	// The fax events (docs/fax.md): each carries the fax as GET
	// /api/faxes/{id} answers it. Received, sent, failed and cancelled are
	// its end; progress is each change of its stage (dialling, connected,
	// sending, waiting for a retry); page is the start of each page, for
	// whoever wants that many.
	TypeFaxReceived  = fax.EventReceived
	TypeFaxSent      = fax.EventSent
	TypeFaxFailed    = fax.EventFailed
	TypeFaxCancelled = fax.EventCancelled
	TypeFaxProgress  = fax.EventProgress
	TypeFaxPage      = fax.EventPage
	// The chat events (docs/chat.md): a new conversation with a person
	// outside, and a message from one. They carry chat.WebhookEvent: never
	// a message's text, a file or a name.
	TypeChatConversationStarted = chat.WebhookConversationStarted
	TypeChatMessageReceived     = chat.WebhookMessageReceived
	// TypeReportSent is a scheduled report that was made and mailed to
	// its recipients: the run of report_schedule.sent with status sent.
	TypeReportSent = "report.sent"
	// TypeSupervisionStarted is a listen-in, whisper or barge that
	// started: the audit entry call.monitor_started.
	TypeSupervisionStarted = "supervision.started"
	// TypeWebhookPaused tells the other webhooks that one was paused.
	TypeWebhookPaused = "webhook.paused"
	// TypeWebhookTest is what the test button sends, to one webhook.
	TypeWebhookTest = "webhook.test"
)

const (
	groupCalls       = "calls"
	groupDevices     = "devices"
	groupTrunks      = "trunks"
	groupPresence    = "presence"
	groupSystem      = "system"
	groupQueues      = "queues"
	groupSupervision = "supervision"
	groupRoutePoints = "route_points"
	groupVoicemail   = "voicemail"
	groupRecordings  = "recordings"
	groupFax         = "fax"
	groupChat        = "chat"
	groupReports     = "reports"
	groupAccounts    = "accounts"
	groupSecurity    = "security"
	groupAudit       = "audit"
	groupWebhooks    = "webhooks"

	exampleCallID  = "8b77f6ec61610162"
	exampleOutside = "+493023125017"
	exampleDID     = "+493023125000"
)

// PayloadVersion is the version of the payload. A change that removes or
// renames a member raises it; added members don't.
const PayloadVersion = 1

// EventType is one entry of the catalogue.
type EventType struct {
	Type string
	// Group sorts the catalogue: calls, devices, trunks, presence,
	// system, queues, supervision, route_points, voicemail, recordings, fax, chat,
	// reports, accounts, security, audit, webhooks.
	Group string
	// Subscribable is false for the events a webhook gets without
	// asking (webhook.test).
	Subscribable bool
	// example is what data holds, built from the real types.
	example func() any
}

// Example is an example of the event's data, built from the types the
// server sends.
func (t EventType) Example() any { return t.example() }

// Catalogue is every event type, in the order the console lists them.
var Catalogue = []EventType{
	{TypeCallStarted, groupCalls, true, func() any { return exampleCall(TypeCallStarted) }},
	{TypeCallRinging, groupCalls, true, func() any { return exampleCall(TypeCallRinging) }},
	{TypeCallAnswered, groupCalls, true, func() any { return exampleCall(TypeCallAnswered) }},
	{TypeCallHeld, groupCalls, true, func() any { return exampleCall(TypeCallHeld) }},
	{TypeCallResumed, groupCalls, true, func() any { return exampleCall(TypeCallResumed) }},
	{TypeCallChanged, groupCalls, true, func() any { return exampleCall(TypeCallChanged) }},
	{TypeCallTransferred, groupCalls, true, func() any { return exampleCall(TypeCallTransferred) }},
	{TypeCallEnded, groupCalls, true, func() any { return exampleCall(TypeCallEnded) }},
	{TypeCallRecord, groupCalls, true, func() any { return exampleRecord() }},
	{TypeCallFlowEvent, groupCalls, true, func() any {
		return FlowEvent{Name: "order_checked", CallID: exampleCallID, FlowID: "4", FlowName: "Orders",
			Caller: FlowCaller{Number: exampleOutside, Name: "Jana Weber"}, DID: exampleDID,
			Values: map[string]any{"order": "48213", "paid": true, "items": 3}}
	}},
	{TypeDevice, groupDevices, true, func() any {
		return live.Device{ID: "9", ExtensionID: "6", DepartmentID: "2", Registered: true}
	}},
	{TypeTrunk, groupTrunks, true, func() any {
		yes := true
		since := httpx.TimeOf(exampleTime.Add(-2 * time.Hour))
		return live.Trunk{ID: "1", Name: "Main line", State: live.TrunkUp, Registration: "Registered", Reachable: &yes, Since: &since, CallsUp: 2}
	}},
	{TypePresence, groupPresence, true, func() any {
		return live.Presence{ID: "6", Extension: "301", DepartmentID: "2", State: live.PresenceOnCall, Status: "available", RegisteredDevices: 1, Calls: 1}
	}},
	{TypeLink, groupSystem, true, func() any { return live.LinkState{Connected: false} }},
	{TypeQueueChanged, groupQueues, true, func() any {
		since := httpx.TimeOf(exampleTime.Add(-95 * time.Second))
		return QueueState{QueueID: "3", DepartmentID: "2", Waiting: 2, LongestWaitingSince: &since,
			Agents: map[string]int{"available": 1, "busy": 2, "logged_out": 1}}
	}},
	{TypeSupervisionStarted, groupSupervision, true, func() any { return exampleSupervision() }},
	{TypeRoutePointOffered, groupRoutePoints, true, func() any { return exampleOffer() }},
	{TypeVoicemailReceived, groupVoicemail, true, func() any { return exampleAudit("voicemail.message_received", "voicemail_box", "6") }},
	{TypeRecordingReady, groupRecordings, true, func() any {
		ended := httpx.TimeOf(exampleTime.Add(83 * time.Second))
		return RecordingReady{RecordingID: "5be0cd19137e2179", CallID: exampleCallID, Direction: "inbound",
			From: recording.CallParty{Number: exampleOutside, Name: "Jana Weber"},
			To:   recording.CallParty{Number: exampleDID, Name: "Ben Schulz", ExtensionID: "6"}, Reason: recording.ReasonRule,
			StartedAt: httpx.TimeOf(exampleTime), EndedAt: &ended, DurationMS: 83000}
	}},
	{TypeFaxReceived, groupFax, true, func() any { return exampleFax(fax.DirectionIn, fax.StatusReceived, fax.StageDone, 0) }},
	{TypeFaxSent, groupFax, true, func() any { return exampleFax(fax.DirectionOut, fax.StatusSent, fax.StageDone, 0) }},
	{TypeFaxFailed, groupFax, true, func() any { return exampleFax(fax.DirectionOut, fax.StatusFailed, fax.StageFailed, 0) }},
	{TypeFaxCancelled, groupFax, true, func() any { return exampleFax(fax.DirectionOut, fax.StatusCancelled, fax.StageCancelled, 0) }},
	{TypeFaxProgress, groupFax, true, func() any { return exampleFax(fax.DirectionOut, fax.StatusQueued, fax.StageRetryWait, 0) }},
	{TypeFaxPage, groupFax, true, func() any { return exampleFax(fax.DirectionOut, fax.StatusSending, fax.StageSending, 3) }},
	{TypeChatConversationStarted, groupChat, true, func() any { return exampleChat(false) }},
	{TypeChatMessageReceived, groupChat, true, func() any { return exampleChat(true) }},
	{TypeReportSent, groupReports, true, func() any { return exampleReport() }},
	{TypeAccountCreated, groupAccounts, true, func() any { return exampleAudit("account.created", "account", "14") }},
	{TypeAccountUpdated, groupAccounts, true, func() any { return exampleAudit("account.updated", "account", "14") }},
	{TypeAccountDisabled, groupAccounts, true, func() any { return exampleAudit("account.disabled", "account", "14") }},
	{TypeAccountEnabled, groupAccounts, true, func() any { return exampleAudit("account.enabled", "account", "14") }},
	{TypeAccountDeleted, groupAccounts, true, func() any { return exampleAudit("account.deleted", "account", "14") }},
	{TypeSignInSucceeded, groupSecurity, true, func() any { return exampleAudit("auth.signed_in", "account", "14") }},
	{TypeSignInFailed, groupSecurity, true, func() any { return exampleAudit("auth.sign_in_failed", "account", "") }},
	{TypeTokenCreated, groupSecurity, true, func() any { return exampleAudit("token.created", "token", "aaaabbbbcccc") }},
	{TypeTokenRevoked, groupSecurity, true, func() any { return exampleAudit("token.revoked", "token", "aaaabbbbcccc") }},
	{TypeAuditEntry, groupAudit, true, func() any { return exampleAudit("extension.updated", "extension", "6") }},
	{TypeWebhookPaused, groupWebhooks, true, func() any {
		return WebhookPaused{WebhookID: "2", Name: "Ticket system", Reason: PausedFailures}
	}},
	{TypeWebhookTest, groupWebhooks, false, func() any {
		return TestData{Message: "This is a test delivery of the webhook Ticket system.", SentBy: "clara"}
	}},
}

// TypeOf returns the catalogue entry of a type.
func TypeOf(name string) (EventType, bool) {
	for _, t := range Catalogue {
		if t.Type == name {
			return t, true
		}
	}
	return EventType{}, false
}

// Subscribable reports whether a webhook may subscribe to a type.
func Subscribable(name string) bool {
	t, ok := TypeOf(name)
	return ok && t.Subscribable
}

// groupPermission is the permission over the data each group's events
// carry (decision P130): the calls' and route points' callers and numbers
// are the call journal's, the fax events name who faxed whom, and so on.
// A listen-in is seen by whoever may listen in the call's department
// (GET /api/monitor/sessions), a report's run by whoever may schedule
// reports in its department (GET /api/report-schedules/{id}/runs), a
// conversation with a person outside by whoever supervises the chat in
// its department and so reads every such conversation there. The system
// and webhooks groups carry no one's data.
var groupPermission = map[string]string{
	groupCalls: "call.view", groupDevices: "device.view", groupTrunks: "trunk.view", groupPresence: "presence.view",
	groupQueues: "queue.view", groupSupervision: "call.listen", groupRoutePoints: "call.view", groupVoicemail: "voicemail.view",
	groupRecordings: "recording.view",
	groupFax:        "fax.view", groupChat: "chat.edit", groupReports: "report.schedule", groupAccounts: "account.view", groupSecurity: "audit.view",
	groupAudit: "audit.view",
}

// ViewPermission is what a person needs, besides the integration
// permission, to subscribe a webhook to the event type and to read the
// request bodies of its deliveries, in every department the webhook
// reaches (decision P130); "" when the type carries no one's data.
func ViewPermission(name string) string {
	t, ok := TypeOf(name)
	if !ok {
		return ""
	}
	return groupPermission[t.Group]
}

// Event is something that happened, as a webhook receives it.
type Event struct {
	ID         string     `json:"id"`
	Type       string     `json:"type"`
	OccurredAt httpx.Time `json:"occurred_at"`
	// DepartmentID is the department the event belongs to, "" for one of
	// the whole server. A webhook of a department gets only its events.
	DepartmentID string          `json:"department_id"`
	Data         json.RawMessage `json:"data"`
}

// Payload is the body of a delivery.
type Payload struct {
	Version    int    `json:"version"`
	DeliveryID string `json:"delivery_id"`
	Event      Event  `json:"event"`
	Server     Server `json:"server"`
}

// Server names the server that sent a delivery.
type Server struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// FlowEvent is what a call flow tells the webhooks (call_flow.event).
type FlowEvent struct {
	// Name is the name the flow's step gives the event, such as
	// order_checked.
	Name     string `json:"name"`
	CallID   string `json:"call_id"`
	FlowID   string `json:"flow_id"`
	FlowName string `json:"flow_name"`
	// Caller is the caller as the flow knows them.
	Caller FlowCaller `json:"caller"`
	// DID is the number the call came in on, "" for an internal call.
	DID string `json:"did"`
	// Values are the flow's variables the step names, with their values:
	// text, numbers and true or false.
	Values map[string]any `json:"values"`
}

// FlowCaller is the caller of a call flow's event.
type FlowCaller struct {
	Number string `json:"number"`
	Name   string `json:"name"`
}

// QueueState is a queue's live numbers (queue.changed).
type QueueState struct {
	QueueID      string `json:"queue_id"`
	DepartmentID string `json:"department_id"`
	Waiting      int    `json:"waiting"`
	// LongestWaitingSince is when the caller who waits longest came in,
	// null when nobody waits.
	LongestWaitingSince *httpx.Time `json:"longest_waiting_since"`
	// Agents counts the queue's agents by state.
	Agents map[string]int `json:"agents"`
}

// RecordingReady is a recording that is ready to play (recording.ready).
// GET /api/recordings/{id} has the rest of it; the audio is behind the
// sign-in there.
type RecordingReady struct {
	RecordingID string `json:"recording_id"`
	// CallID is the recorded call, "" for the recording of a conference
	// room, which ConferenceRoomID names.
	CallID           string `json:"call_id"`
	ConferenceRoomID string `json:"conference_room_id"`
	// Direction is the call's: inbound, outbound, internal or emergency.
	Direction string `json:"direction"`
	// HelpLine marks a call to a help line, as in the call log (decision
	// P86): the event then holds no outside number and no outside name.
	HelpLine bool                `json:"help_line"`
	From     recording.CallParty `json:"from"`
	To       recording.CallParty `json:"to"`
	// Reason is rule, on_demand, call_flow, call_flow_message or recovered.
	Reason     string      `json:"reason"`
	StartedAt  httpx.Time  `json:"started_at"`
	EndedAt    *httpx.Time `json:"ended_at"`
	DurationMS int64       `json:"duration_ms"`
}

// RoutePointCall is a call that waits at a route point
// (route_point.call_offered).
type RoutePointCall struct {
	RoutePointID     string `json:"route_point_id"`
	RoutePointNumber string `json:"route_point_number"`
	// TimeoutAt is when the call goes to the route point's fallback if no
	// application routed it.
	TimeoutAt httpx.Time `json:"timeout_at"`
	Call      live.Call  `json:"call"`
}

// ReportSent is a scheduled report's run that was made and handed to the
// mail queue for its recipients (report.sent), as the schedule's runs
// list it. It names the report and how many it went to, never the
// recipients' addresses or what the report holds.
type ReportSent struct {
	ScheduleID string `json:"schedule_id"`
	// Name is the schedule's name.
	Name string `json:"name"`
	// ReportID is the report the schedule runs (GET /api/reports).
	ReportID string `json:"report_id"`
	// Format is the file's format: pdf or csv.
	Format string `json:"format"`
	// Kind is schedule for a run at its time, manual for Send now.
	Kind  string `json:"kind"`
	RunID string `json:"run_id"`
	// PeriodFrom and PeriodTo are the days the report covers, in the
	// server's time zone: PeriodTo is the start of the day after the last.
	PeriodFrom     httpx.Time `json:"period_from"`
	PeriodTo       httpx.Time `json:"period_to"`
	RowCount       int        `json:"row_count"`
	RecipientCount int        `json:"recipient_count"`
	SentAt         httpx.Time `json:"sent_at"`
}

// SupervisionStarted is a listen-in, whisper or barge that started
// (supervision.started), with the members of GET /api/monitor/sessions.
type SupervisionStarted struct {
	// CallID is the supervisor's monitoring call; TargetCallID the call
	// listened to.
	CallID string `json:"call_id"`
	// Mode is listen, whisper or barge.
	Mode         string             `json:"mode"`
	Supervisor   SupervisionAccount `json:"supervisor"`
	TargetCallID string             `json:"target_call_id"`
	// Party is the extension listened to.
	Party SupervisionParty `json:"party"`
	// Source is api for the console and the API, dial_code for a dial
	// code on a phone.
	Source    string     `json:"source"`
	StartedAt httpx.Time `json:"started_at"`
}

// SupervisionParty is an extension of a listen-in.
type SupervisionParty struct {
	ExtensionID string `json:"extension_id"`
	Number      string `json:"number"`
	Name        string `json:"name"`
}

// SupervisionAccount is the supervisor: their extension and the account
// it belongs to, "" for an extension without one.
type SupervisionAccount struct {
	SupervisionParty
	AccountID string `json:"account_id"`
	Username  string `json:"username"`
}

// WebhookPaused says a webhook was paused (webhook.paused): after
// repeated failed deliveries ("failures") or because its receiver
// answered 410 Gone ("gone").
type WebhookPaused struct {
	WebhookID string `json:"webhook_id"`
	Name      string `json:"name"`
	Reason    string `json:"reason"`
}

// Why a webhook was paused.
const (
	PausedFailures = "failures"
	PausedGone     = "gone"
)

// TestData is what a test delivery carries.
type TestData struct {
	Message string `json:"message"`
	SentBy  string `json:"sent_by"`
}

// exampleTime is the time of every example.
var exampleTime = time.Date(2026, 12, 5, 9, 14, 3, 120_000_000, time.UTC)

func exampleCall(typ string) live.Call {
	clara := live.Party{ExtensionID: "1", Extension: "200", Name: "Clara Fernhill", DeviceID: "1"}
	ben := live.Party{ExtensionID: "6", Extension: "301", Name: "Ben Schulz"}
	started := httpx.TimeOf(exampleTime.Add(-6 * time.Second))
	c := live.Call{ID: exampleCallID, State: "routing", Direction: "internal", DepartmentID: "1", From: clara,
		To:      live.Party{ExtensionID: ben.ExtensionID, Extension: ben.Extension, Name: ben.Name, Number: "301"},
		Ringing: []string{}, StartedAt: started, Parties: []live.Party{}}
	if typ == TypeCallStarted {
		return c
	}
	c.State = "ringing"
	c.Ringing = []string{"9"}
	if typ == TypeCallRinging {
		return c
	}
	answered := httpx.TimeOf(exampleTime)
	benDevice := ben
	benDevice.DeviceID = "9"
	c.State, c.Ringing, c.AnsweredAt, c.AnsweredBy = "talking", []string{}, &answered, &benDevice
	c.Parties = []live.Party{clara, benDevice}
	switch typ {
	case TypeCallHeld:
		c.OnHold, c.HeldBy = true, &benDevice
	case TypeCallChanged:
		anna := live.Party{ExtensionID: "7", Extension: "302", Name: "Anna Weber", DeviceID: "11"}
		c.Parties = []live.Party{clara, anna}
	case TypeCallTransferred, TypeCallEnded:
		ended := httpx.TimeOf(exampleTime.Add(83 * time.Second))
		c.State, c.EndedAt, c.Outcome, c.EndedBy, c.Parties = "ended", &ended, "answered", "caller", []live.Party{}
	}
	return c
}

func exampleRecord() calling.Call {
	start := exampleTime.Add(-6 * time.Second)
	answered := httpx.TimeOf(exampleTime)
	ended := httpx.TimeOf(exampleTime.Add(83 * time.Second))
	ringAt := httpx.TimeOf(start.Add(200 * time.Millisecond))
	return calling.Call{
		ID: exampleCallID, DepartmentID: "2", Direction: "inbound", FromNumber: exampleOutside, ToNumber: exampleDID,
		ToName: "Ben Schulz", ToExtensionID: "6", AnsweredExtensionID: "6", AnsweredDeviceID: "9", TrunkID: "1", DID: exampleDID,
		CallerIDReceived: exampleOutside, StartedAt: httpx.TimeOf(start), AnsweredAt: &answered, EndedAt: &ended,
		RingMS: 6000, TalkMS: 83000, Outcome: "answered", EndedBy: "caller", Cause: 16, Kind: "voice",
		Legs: []calling.CallLeg{
			{ChannelID: exampleCallID + "-1", Role: "caller", TrunkID: "1", Number: exampleOutside, StartedAt: httpx.TimeOf(start),
				AnsweredAt: &answered, EndedAt: &ended, Result: "hung_up", Cause: 16},
			{ChannelID: exampleCallID + "-2", Role: "callee", ExtensionID: "6", DeviceID: "9", StartedAt: httpx.TimeOf(start.Add(100 * time.Millisecond)),
				RingingAt: &ringAt, AnsweredAt: &answered, EndedAt: &ended, Result: "answered", Cause: 16},
		},
		Segments: []calling.CallSegment{
			{Kind: "ring", ExtensionID: "6", TargetKind: "extension", TargetID: "6", StartedAt: httpx.TimeOf(start), EndedAt: &answered,
				DurationMS: 6000, Result: "answered"},
			{Kind: "talk", ExtensionID: "6", DeviceID: "9", StartedAt: answered, EndedAt: &ended, DurationMS: 83000, Result: "hung_up"},
		},
	}
}

func exampleOffer() RoutePointCall {
	c := exampleCall(TypeCallStarted)
	c.Direction, c.DepartmentID, c.TrunkID, c.TrunkName = "inbound", "2", "1", "Main line"
	c.From = live.Party{Number: exampleOutside, TrunkID: "1"}
	c.To = live.Party{Number: "250"}
	c.State = "ringing"
	return RoutePointCall{RoutePointID: "1", RoutePointNumber: "250", TimeoutAt: httpx.TimeOf(exampleTime.Add(10 * time.Second)), Call: c}
}

func exampleSupervision() SupervisionStarted {
	return SupervisionStarted{CallID: "c41a07d2e9b85f13", Mode: "listen", TargetCallID: exampleCallID,
		Supervisor: SupervisionAccount{SupervisionParty: SupervisionParty{ExtensionID: "1", Number: "200", Name: "Clara Fernhill"},
			AccountID: "1", Username: "clara"},
		Party: SupervisionParty{ExtensionID: "6", Number: "301", Name: "Ben Schulz"}, Source: "api", StartedAt: httpx.TimeOf(exampleTime)}
}

// exampleChat is a text from outside to the support number: the
// conversation it started, or its message.
func exampleChat(message bool) chat.WebhookEvent {
	ev := chat.WebhookEvent{ConversationID: "57", ConversationKind: "external", Channel: chat.ChannelSMS, DepartmentID: "2",
		SenderKind: chat.SenderContact, Sender: "...017", OccurredAt: httpx.TimeOf(exampleTime)}
	if message {
		ev.MessageID = "412"
	}
	return ev
}

func exampleReport() ReportSent {
	from := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	return ReportSent{ScheduleID: "3", Name: "Support line, daily", ReportID: "calls_by_extension", Format: "pdf", Kind: "schedule", RunID: "57",
		PeriodFrom: httpx.TimeOf(from), PeriodTo: httpx.TimeOf(from.AddDate(0, 0, 1)), RowCount: 24, RecipientCount: 3,
		SentAt: httpx.TimeOf(exampleTime)}
}

// exampleFax is a fax of the Fernhill office's box in a stage.
func exampleFax(direction, status, stage string, page int) fax.Fax {
	sentBy := int64(6)
	f := fax.Fax{ID: 41, BoxID: 3, BoxName: "Office", DepartmentID: 2, Direction: direction, Status: status, Stage: stage,
		RemoteNumber: "+493023125950", RemoteName: "Hamburg office", RemoteStationID: "+49 30 23125950", Subject: "Offer",
		Pages: 7, PagesDone: 7, RateBPS: 14400, ECM: true, T38: true, CallID: exampleCallID, FileBytes: 48210, HasDocument: true,
		Attempts: 1, MaxAttempts: 3, CreatedAt: httpx.TimeOf(exampleTime.Add(-3 * time.Minute)),
		StartedAt: httpx.TimeOf(exampleTime.Add(-2 * time.Minute)), FinishedAt: httpx.TimeOf(exampleTime)}
	switch stage {
	case fax.StageSending:
		f.Page, f.PagesDone, f.FinishedAt = page, page-1, httpx.Time{}
		f.PageElapsedMS, f.PageEstimateMS, f.LeftMS = 500, 21_000, int64(8-page)*20_500
	case fax.StageFailed:
		f.PagesDone, f.Error, f.Detail, f.Attempts = 2, "line_dropped", "The call dropped prematurely", 3
	case fax.StageCancelled:
		f.PagesDone = 2
	case fax.StageRetryWait:
		f.PagesDone, f.Error, f.Detail, f.FinishedAt = 0, "busy", "BUSY", httpx.Time{}
		f.NextAttemptAt = httpx.TimeOf(exampleTime.Add(5 * time.Minute))
	}
	if direction == fax.DirectionOut {
		f.SentBy = &sentBy
	} else {
		f.Subject, f.RemoteName, f.Attempts, f.MaxAttempts = "", "", 0, 1
	}
	return f
}

func exampleAudit(action, targetType, targetID string) auditlog.Row {
	actor, dept := "1", "2"
	r := auditlog.Row{ID: "1520", At: httpx.TimeOf(exampleTime), ActorID: &actor, ActorName: "clara", Via: auditlog.ViaSession,
		IP: "192.0.2.10", Action: action, TargetType: targetType, TargetID: targetID, DepartmentID: &dept}
	switch action {
	case "auth.sign_in_failed":
		r.ActorID, r.ActorName, r.DepartmentID = nil, "", nil
		r.Details = map[string]any{"username": "ben", "reason": "wrong_password"}
	case "auth.signed_in":
		r.ActorName, r.DepartmentID = "ben", nil
		r.Details = map[string]any{"method": "password"}
	case "token.created", "token.revoked":
		r.DepartmentID = nil
		r.Details = map[string]any{"name": "Ticket system", "read_only": false}
	case "extension.updated":
		r.Details = map[string]any{"number": "301", "name": "Ben Schulz"}
	case "voicemail.message_received":
		r.ActorID, r.ActorName, r.Via, r.IP = nil, "", auditlog.ViaSystem, ""
		r.Details = map[string]any{"call_id": exampleCallID, "duration_ms": 21400, "mailed": true}
	default:
		r.Details = map[string]any{"username": "ben"}
	}
	return r
}

// TimeOf is the API time of an instant, for the seed and tests that build
// events.
func TimeOf(t time.Time) httpx.Time { return httpx.TimeOf(t) }
