package callflows

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// Flows gives the engine a flow's published version by id, from memory.
// *Store is one.
type Flows interface {
	Running(ctx context.Context, id int64) (*Running, error)
}

// SayItem is one thing to say, resolved: a prompt with the values of its
// placeholders, or media Asterisk plays as it is.
type SayItem struct {
	Prompt string
	Values map[string]expr.Value
	Media  string
	// Department is the flow's, whose prompt set speaks.
	Department string
	// Company is the department whose announcements may play
	// (engine.Call.CompanyOf).
	Company string
}

// Speaker turns prompts into media URIs Asterisk plays, in the first of
// the languages that has each. A prompt it cannot say is left out.
type Speaker interface {
	Media(languages []string, items []SayItem, now time.Time) ([]string, error)
}

// Request is an HTTP request a flow sends.
type Request struct {
	Method   string
	URL      string
	Header   http.Header
	Body     []byte
	Timeout  time.Duration
	MaxBytes int
	// Host, when set, is the only host the request may reach: it carries
	// a secret bound to that host, so a redirect elsewhere is not
	// followed (#587).
	Host string
}

// Response is what came back. Err says why there is no answer: the
// address is not allowed, the time ran out, the connection failed.
type Response struct {
	Status    int
	Body      []byte
	Truncated bool
	Err       error
}

// Requester sends a flow's HTTP requests. It blocks; the flow calls it
// outside the engine's loop. The server's one goes through the SSRF guard
// (requests.go).
type Requester interface {
	Do(ctx context.Context, req Request) Response
}

// LookupResult is what a lookup provider knows of a number.
type LookupResult struct {
	Name    string
	Company string
}

// LookupProvider answers "who is this number". The phonebook is the first
// one; the lookup providers of the integrations part are more. It blocks.
type LookupProvider interface {
	Lookup(ctx context.Context, departmentID int64, number string) (LookupResult, bool, error)
}

// Mail is a mail a flow sends.
type Mail struct {
	To, Subject, Body string
	// Recording is the id of the message the mail carries, "" for none.
	// The message belongs to the call CallID and the department
	// DepartmentID, or it is not attached.
	Recording    string
	CallID       string
	DepartmentID int64
}

// Mailer queues a mail a flow sends. It blocks. The server's one writes
// into the mail queue.
type Mailer interface {
	Send(ctx context.Context, m Mail) error
}

// Recorder keeps what callers say at record steps as recordings of the
// recording part (#546), with its rules, notices, retention, encryption
// and permissions. PlanMessage is called in the engine's loop; KeepMessage
// blocks.
type Recorder interface {
	PlanMessage(c *engine.Call, departmentID string) recording.MessagePlan
	KeepMessage(ctx context.Context, m recording.Message) error
	// MessageLost tells the administrators; it only queues.
	MessageLost(m recording.LostMessage)
	DropCopy(track string)
}

// Text is a text message a flow sends, and the call it comes from.
type Text struct {
	FlowID       int64
	DepartmentID int64
	Flow         string
	// DID is the number the call came in on; the text goes out from it
	// when it takes SMS.
	DID  string
	To   string
	Body string
}

// FlowEvent is what a flow tells the webhooks.
type FlowEvent struct {
	DepartmentID int64
	Name         string
	CallID       string
	FlowID       int64
	Flow         string
	CallerNumber string
	CallerName   string
	DID          string
	Values       map[string]any
}

// Messenger sends a flow's texts, team chat posts and webhook events. Text
// and Post block; each queues its message for its part's outbox, so a
// slow provider never holds the call. Emit only queues.
type Messenger interface {
	Text(ctx context.Context, t Text) error
	Post(ctx context.Context, departmentID int64, flow, body string) error
	Emit(ctx context.Context, ev FlowEvent)
}

// Speech is the seam of the speech part: text to speech and speech
// recognition. Synthesize turns a text into a media URI Asterisk plays;
// Recognize turns a recording (a file in Asterisk's recording folder, by
// name) into text. Both block. Nil means the server has no engine: text
// items are left out and speech input takes its "error" port.
type Speech interface {
	Synthesize(ctx context.Context, language, text string) (string, error)
	Recognize(ctx context.Context, language, recording string) (string, error)
}

// Runtime runs published flows in the call engine: it is the resolver of
// the destination kind "call_flow". Register it with
// engine.Destinations.Register(callflows.Kind, runtime).
type Runtime struct {
	Flows   Flows
	Speaker Speaker
	// Vars keeps the variables of the calls in flows for a restart
	// (#2016); nil keeps them in the snapshot, which then holds nothing
	// from the caller or from outside.
	Vars VarStore
	// Requests sends HTTP requests; nil makes every request take "error".
	Requests Requester
	// Lookups are the lookup providers by name.
	Lookups map[string]LookupProvider
	// Mailer queues mails; nil makes every mail take "failed". It can be
	// set after the engine started (SetMailer).
	Mailer Mailer
	// Recorder keeps the messages callers leave; nil (a try in the
	// designer) leaves them to Asterisk.
	Recorder Recorder
	// Drafts gives a flow's draft for the calls that try it (Draft); nil
	// runs the published version.
	Drafts func(ctx context.Context, id int64) (*Running, error)
	// Messages sends texts, team chat posts and webhook events; nil makes
	// texts and posts take "failed" and sends no event. It can be set
	// after the engine started (SetMessages).
	Messages Messenger
	// Outbox admits each text, mail, team chat post and webhook event
	// across calls (P99); nil refuses every one. It can be set after the
	// engine started (SetOutbox).
	Outbox Outbox
	// Speech is the speech engine; nil for none.
	Speech Speech
	// ExtensionState answers what an extension is doing (offline, idle,
	// ringing, on_call, on_hold), from memory; nil derives on_call and
	// idle from the engine.
	ExtensionState func(extensionID string) string
	// AgentLogin logs an extension in to a queue (queueID) or out of it,
	// or of every queue it is an agent of (queueID ""), for the step of
	// flow flowID on call callID, and reports whether it is an agent
	// there. It is called in the engine's loop; nil makes every agent
	// login take "not_agent".
	AgentLogin func(extensionID, queueID string, in bool, flowID, callID string) bool
	// QueueState answers a queue's live numbers; nil makes every queue
	// check take "error". It is called outside the engine's loop.
	QueueState func(ctx context.Context, queueID string) (QueueState, error)
	// DefaultLanguage is a department's language; "" is English.
	DefaultLanguage func(departmentID int64) string
	// Discord answers how a caller's time in a Discord channel ended, by
	// node, without a channel; the debugger sets it. Nil sends the call
	// into the channel.
	Discord func(nodeID string) engine.DiscordEnd
	// Trace gets each step of a call in a flow, for the debugger. It is
	// called in the engine's loop and must not block.
	Trace func(callID string, ev TraceEvent)
	// Waiting is told each time a call starts waiting for the caller: a
	// menu or an input waiting for keys (also when it asks again after no
	// key or a wrong one), a recording that started. kind is the node's
	// type. It is called in the engine's loop and must not block; the
	// debugger serves its script's keys by it.
	Waiting func(callID, nodeID, kind string)
	// Finished gets how a call's flow ended and its variables at the end,
	// for the debugger. It is called in the engine's loop.
	Finished func(callID, result string, vars map[string]expr.Value)
	// DryCalls only traces the calls make_call would place; the debugger
	// sets it.
	DryCalls bool
	// Guard gives the limits of outside calls for a run whose calls don't meet
	// them (DryCalls); nil asks the engine's routing.
	Guard func() engine.CallGuard
	// RecordingPrefix is the folder of recordings below Asterisk's
	// recording folder; "" is "callflows".
	RecordingPrefix string

	mu sync.Mutex
	// recordings reads and deletes finished recordings (SetRecordings).
	recordings asterisk.Recordings
	pending    sync.WaitGroup
	// vs are the rows of Vars read at the start and the writes beside the
	// engine loop (vars.go).
	vs varsState
}

// SetRecordings sets where finished recordings are read and deleted (the
// ARI connection); without it the call's port is asked, as on the fake.
func (r *Runtime) SetRecordings(rec asterisk.Recordings) {
	r.mu.Lock()
	r.recordings = rec
	r.mu.Unlock()
}

func (r *Runtime) storedRecordings(p asterisk.Port) (asterisk.Recordings, bool) {
	r.mu.Lock()
	rec := r.recordings
	r.mu.Unlock()
	if rec != nil {
		return rec, true
	}
	rec, ok := p.(asterisk.Recordings)
	return rec, ok
}

// QueueState is what a queue check sees: agents free to take a call,
// agents logged in, callers waiting and how long the first has waited.
type QueueState struct {
	Free, LoggedIn, Waiting int
	Longest                 time.Duration
}

// SetMailer sets the mailer once the mail service exists.
func (r *Runtime) SetMailer(m Mailer) {
	r.mu.Lock()
	r.Mailer = m
	r.mu.Unlock()
}

// SetSpeech sets the speech engine once the speech part exists. A Speech
// that also has CanRecognize() bool is asked before speech input listens.
func (r *Runtime) SetSpeech(sp Speech) {
	r.mu.Lock()
	r.Speech = sp
	r.mu.Unlock()
}

func (r *Runtime) speech() Speech {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Speech
}

// canRecognize reports whether speech input can listen now.
func (r *Runtime) canRecognize() bool {
	sp := r.speech()
	if sp == nil {
		return false
	}
	if c, ok := sp.(interface{ CanRecognize() bool }); ok {
		return c.CanRecognize()
	}
	return true
}

// SetMessages sets the messenger once the chat and webhook parts exist.
func (r *Runtime) SetMessages(m Messenger) {
	r.mu.Lock()
	r.Messages = m
	r.mu.Unlock()
}

func (r *Runtime) messages() Messenger {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Messages
}

// SetOutbox sets the outbox once the store exists.
func (r *Runtime) SetOutbox(o Outbox) {
	r.mu.Lock()
	r.Outbox = o
	r.mu.Unlock()
}

func (r *Runtime) outbox() Outbox {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Outbox
}

func (r *Runtime) mailer() Mailer {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Mailer
}

// Wait returns when every request, lookup and mail a flow started has
// come back into the engine's loop.
func (r *Runtime) Wait() { r.pending.Wait(); r.waitVars() }

// WaitAtMost is Wait for at most d, at the server's stop: a flow's mail,
// request or lookup still out goes on into the mail queue or its next step
// before the engine stops (#1059). It reports whether all came back.
func (r *Runtime) WaitAtMost(d time.Duration) bool {
	done := make(chan struct{})
	go func() {
		r.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

// TraceEvent is one step of a call in a flow.
type TraceEvent struct {
	At     httpx.Time `json:"at"`
	NodeID string     `json:"node_id"`
	Type   string     `json:"type"`
	// Event is entered, port, said, heard, request, set, log, end.
	Event string `json:"event"`
	// Port is the output the node left by.
	Port string `json:"port"`
	// Detail is what happened, in plain words for the trace: the key
	// pressed, the request and its status, the value set. Secrets show as
	// expr.SecretMask.
	Detail string `json:"detail"`
}

// The journal segment of a flow and its results.
const (
	SegmentCallFlow = "call_flow"
	// SegmentDraft marks a call that tried a flow's draft from one's own
	// phone; its target is the flow.
	SegmentDraft = "call_flow_draft"
	// SegmentNode is one step the call went through (#549): the target is
	// the flow, the detail the step's type and id ("menu:main"), the
	// result the output it left by, or how the flow ended there. It holds
	// nothing the caller typed: an input step's result is valid, invalid
	// or timeout, a menu's the key of the choice, or ResultKeyHidden when
	// the menu keeps it out. A record step names the recording it kept.
	SegmentNode = "call_flow_node"

	ResultStepsCut     = "steps_cut"
	ResultKeyHidden    = "key_hidden"
	ResultTransfer     = "transfer"
	ResultDisconnect   = "disconnect"
	ResultError        = "error"
	ResultLimit        = "limit"
	ResultNotPublished = "not_published"
	ResultLoopLimit    = "loop_limit"
	// ResultSubFlow is a flow that ran another one; ResultWentBack is the
	// other one going back to it.
	// SegmentTag is a finished journal segment a flow's "Tag the call"
	// adds; its detail is the tag, its target the flow.
	SegmentTag = "tag"

	ResultSubFlow  = "sub_flow"
	ResultWentBack = "went_back"
)

// KindExternal is the destination kind of an outside number (package
// forwarding registers it); its id is the number in E.164.
const KindExternal = "external_number"

// MaxVisits is how many flows one call may enter; a flow that sends the
// call to itself or another flow counts each time.
const MaxVisits = 20

const valueVisits = "callflow.visits"

// maxNodeSegments bounds the steps of one call in the journal, over all its
// flows: one that goes in circles for hours keeps its first ones, and one
// more with the result ResultStepsCut says that others followed.
const maxNodeSegments = 200

const valueNodeSegments = "callflow.node_segments"

// valueUsed and the kind and flow id after it count a flow's requests,
// messages and placed calls on one call (app.used).
const valueUsed = "callflow.used."

// maxCallSteps bounds the steps one call runs in all its flows together,
// on top of the visit limit and each flow's own limits, so no call keeps
// the engine's loop busy without end. A variable for the tests.
var maxCallSteps = 5000

const (
	// valueCallSteps counts a call's steps in all its flows.
	valueCallSteps = "callflow.steps"
	// valueLimitFallback says the call took a fallback at the visit limit.
	valueLimitFallback = "callflow.limit_fallback"
	valueFlowTime      = "callflow.time"
	valueConsent       = "callflow.consent"
	// valueRefused is set while the caller's last answer to a flow's
	// question about recording was no yes, or they objected to the notice
	// before a message: no message of theirs is recorded or mailed.
	valueRefused = "callflow.recording_refused"
	// valueNoticed is set once the caller heard the notice the rules ask
	// for before a message.
	valueNoticed = "callflow.recording_noticed"
	// valueNoMessage is set while the call's last record step kept no
	// message, or it is not known yet whether it did; noMessageObjected
	// when the caller did not want to be recorded.
	valueNoMessage    = "callflow.no_message"
	noMessageObjected = "objected"
	// valueSaving holds the messages that were not saved yet when the call
	// went on (map[string]*saving, by the recording's id).
	valueSaving = "callflow.saving"
)

// valueResume keeps where a flow goes on after the call it put through
// ended on the other side (the transfer's "after_call"), with its
// variables and rounds, for the flow's next entry (engine.ValueAfterCall).
const valueResume = "callflow.resume"

type resumeState struct {
	flow  string
	node  string
	vars  map[string]expr.Value
	loops map[string]int
	path  []string
	// origins says where the values of vars come from (reach.go).
	origins origins
}

// valueStack keeps the flows that ran another one, the last on top, each
// with where it goes on and what it takes back (the sub_flow step).
const valueStack = "callflow.stack"

// valueInputs hands a flow the values it starts with from the flow that
// runs it.
const valueInputs = "callflow.inputs"

// MaxDepth is how many flows may run one inside the other.
const MaxDepth = 5

// frame is a flow waiting for the one it runs to go back; node is its
// sub_flow step.
type frame struct {
	resumeState
	outputs []string
	// ran is the name of the flow it runs, for the trace.
	ran string
	// back holds the values the other flow went back with; nil while it
	// runs.
	back map[string]expr.Value
	// gave says where the values of back come from.
	gave origins
}

type inputs struct {
	flow    string
	vars    map[string]expr.Value
	origins origins
}

func stackOf(c *engine.Call) []*frame {
	st, _ := c.Value(valueStack).([]*frame)
	return st
}

// Resolve makes the application of a flow.
func (r *Runtime) Resolve(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	return r.resolve(c, ref)
}

func (r *Runtime) resolve(c *engine.Call, ref engine.Ref) (*app, error) {
	id, err := strconv.ParseInt(ref.ID, 10, 64)
	if err != nil {
		return nil, ErrNotFound
	}
	if c != nil && c.TakingOver() && !r.varsReady() {
		// The kept variables are read beside the loop first (#2016)
		return nil, engine.ErrNotReady
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var run *Running
	if d, _ := c.Value(valueDraft).(string); d == ref.ID && r.Drafts != nil {
		// A call that tries the draft runs it whenever it comes back to
		// this flow: after a transfer, from a sub-flow
		run, err = r.Drafts(ctx, id)
	} else {
		run, err = r.Flows.Running(ctx, id)
	}
	if err != nil && c != nil && c.TakingOver() && errors.Is(err, ErrNotFound) {
		// Deleted meanwhile: the takeover tells the caller (Resume)
		run, err = nil, nil
	}
	if err != nil && err != ErrNotPublished {
		if c != nil && c.TakingOver() {
			// The flows cannot be read now: the takeover waits (#2016)
			return nil, engine.ErrNotReady
		}
		return nil, err
	}
	return &app{r: r, run: run, ref: engine.Ref{Kind: Kind, ID: ref.ID}}, nil
}

// valueDraft is the id of the flow whose draft a call tries.
const valueDraft = "callflow.draft"

// Draft is the application of a call that tries a flow's draft: the
// engine enters it once the person's phone answers (engine.CallRequest's
// Then). Calls from anyone else keep running the published version.
func (r *Runtime) Draft(flowID int64) engine.Application {
	return draftStart{r: r, id: strconv.FormatInt(flowID, 10)}
}

type draftStart struct {
	r  *Runtime
	id string
}

func (d draftStart) Name() string { return "call_flow_draft" }

func (d draftStart) Enter(c *engine.Call) {
	c.SetValue(valueDraft, d.id)
	// The record says it tried the draft, so the flow's figures leave
	// the call out (#1390)
	now := c.Now()
	c.AppendSegment(engine.Segment{Kind: SegmentDraft, StartedAt: now, EndedAt: now, Target: engine.Ref{Kind: Kind, ID: d.id}})
	app, err := d.r.Resolve(c, engine.Ref{Kind: Kind, ID: d.id})
	if err != nil {
		c.Logger().Warn("the draft does not run", "flow", d.id, "err", err)
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.Enter(app)
}

func (draftStart) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (draftStart) Timer(*engine.Call, string)                      {}
func (draftStart) Leave(*engine.Call)                              {}
