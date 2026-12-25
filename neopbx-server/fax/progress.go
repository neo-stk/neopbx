package fax

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// How far a fax got (docs/fax.md, Progress). Every fax has a stage, which
// the API, the live events, the webhooks and the CLI share. The status
// stays what the store keeps; the stage adds what only the running call
// knows (dialling, connected, the page) and the retry.

// The stages of a fax.
const (
	// StageQueued: waits for its first try, or was sent again by hand.
	StageQueued = "queued"
	// StageRetryWait: a try failed for Error; the next is at
	// NextAttemptAt, try Attempts+1 of MaxAttempts.
	StageRetryWait = "retry_wait"
	// StageDialling: the call is placed and rings.
	StageDialling = "dialling"
	// StageConnected: the call is answered and the machines negotiate.
	StageConnected = "connected"
	// StageSending and StageReceiving: pages go over; Page is the page.
	StageSending   = "sending"
	StageReceiving = "receiving"
	// StageDone: sent or received whole.
	StageDone = "done"
	// StageFailed: Error says why. A received fax with some pages is done
	// with the error incomplete.
	StageFailed = "failed"
	// StageCancelled: stopped by a person; PagesDone went out before.
	StageCancelled = "cancelled"
)

// Stages are the stages in the order a fax goes through them.
var Stages = []string{StageQueued, StageRetryWait, StageDialling, StageConnected, StageSending, StageReceiving, StageDone,
	StageFailed, StageCancelled}

// The webhook events of a fax (bus type BusType, docs/webhooks.md).
const (
	BusType = events.Type("fax")

	EventReceived  = "fax.received"
	EventSent      = "fax.sent"
	EventFailed    = "fax.failed"
	EventCancelled = "fax.cancelled"
	// EventProgress is a change of stage: queued, dialling, connected,
	// sending or receiving, waiting for a retry.
	EventProgress = "fax.progress"
	// EventPage is the start of each page.
	EventPage = "fax.page"
)

// Event is what the fax service puts on the bus for the webhooks: the type
// and the fax as the API answers it.
type Event struct {
	Type string
	Fax  Fax
}

// publishEvery is how often at most a running fax's change goes out on the
// console's socket.
const publishEvery = time.Second

// running is what the call knows of a fax that runs now.
type running struct {
	faxID int64
	// token is the file of a fax received; paging is set once its first
	// page began and its row was asked to become visible (jobPaging).
	token  string
	paging bool
	stage  string
	page   int
	done   int
	rate   int
	t38    bool
	// pace is how far the page is and how long it takes (engine.FaxPace).
	pace engine.FaxPace
	// published is when the socket last heard of it; due is set while a
	// change waits for its turn.
	published time.Time
	due       bool
	// resumed is set for a fax that ran on while the server restarted
	// (follow.go); only runResumed's goroutine changes what it holds.
	resumed *resumed
}

type progressState struct {
	mu sync.Mutex
	// byFax are the faxes that run; byToken the received faxes whose row
	// is not written yet.
	byFax   map[int64]*running
	byToken map[string]*running
	// cancelling are the faxes a person stopped while they ran, with
	// whoever waits for the result.
	cancelling map[int64]chan struct{}
	// cancelAudit is the audit entry of the person who stopped a fax,
	// written in the same transaction as the fax's end when it ends
	// cancelled, and not at all when it ends sent or failed (#1557).
	cancelAudit map[int64]func(*store.Tx) error
	wake        chan struct{}
	// hooks are the webhooks of running faxes, in order (runHooks).
	hooks []hookJob
}

func (p *progressState) init() {
	p.byFax = map[int64]*running{}
	p.byToken = map[string]*running{}
	p.cancelling = map[int64]chan struct{}{}
	p.cancelAudit = map[int64]func(*store.Tx) error{}
	p.wake = make(chan struct{}, 1)
}

func stageOfEngine(f engine.FaxCall) string {
	switch f.Stage {
	case engine.FaxDialling:
		return StageDialling
	case engine.FaxConnected:
		return StageConnected
	case engine.FaxTransferring:
		if f.Direction == engine.FaxIn {
			return StageReceiving
		}
		return StageSending
	}
	return ""
}

// noteProgress takes a change of a running fax from the engine (in the
// engine's loop: it must not block). r is the fax's entry; ok is false for
// the end, which the result brings.
func (s *Service) noteProgress(r *running, p engine.FaxProgress) {
	stage := stageOfEngine(p.FaxCall)
	if stage == "" {
		return
	}
	s.prog.mu.Lock()
	// The first look at a fax that ran on through a restart is no change
	// of the fax: its webhooks went out before, unless it is a received one
	// nobody saw yet
	first := r.resumed != nil && r.stage == "" && (r.token == "" || r.paging)
	stageChanged := r.stage != stage && !first
	pageChanged := r.page != p.Page && !first
	r.stage, r.page, r.done, r.rate, r.t38, r.pace = stage, p.Page, p.PagesDone, p.RateBPS, p.T38, p.Pace
	r.due = true
	id := r.faxID
	paging := r.token != "" && stage == StageReceiving && !r.paging
	if paging {
		r.paging = true
	}
	token := r.token
	s.prog.mu.Unlock()
	if paging {
		// The first page of a fax received began: its row shows from now.
		s.enqueue(job{kind: jobPaging, token: token})
	}
	if id == 0 || stage == StageConnected && token != "" {
		// A received fax is shown from its first page on.
		return
	}
	if stageChanged || pageChanged {
		s.prog.mu.Lock()
		snap := *r
		s.prog.mu.Unlock()
		s.hookLater(id, stageChanged, snap)
	}
	select {
	case s.prog.wake <- struct{}{}:
	default:
	}
}

// progressOut is the Progress function of a fax sent.
func (s *Service) progressOut(id int64) func(engine.FaxProgress) {
	s.prog.mu.Lock()
	r, ok := s.prog.byFax[id]
	if !ok {
		r = &running{faxID: id}
		s.prog.byFax[id] = r
	}
	s.prog.mu.Unlock()
	return func(p engine.FaxProgress) { s.noteProgress(r, p) }
}

// progressIn is the Progress function of a fax received into the file
// token; its row comes with started.
func (s *Service) progressIn(token string) func(engine.FaxProgress) {
	r := &running{token: token}
	s.prog.mu.Lock()
	s.prog.byToken[token] = r
	s.prog.mu.Unlock()
	return func(p engine.FaxProgress) { s.noteProgress(r, p) }
}

// linkToken gives a received fax's entry its row.
func (s *Service) linkToken(token string, id int64) {
	s.prog.mu.Lock()
	r, ok := s.prog.byToken[token]
	if ok {
		delete(s.prog.byToken, token)
		r.faxID = id
		s.prog.byFax[id] = r
	}
	s.prog.mu.Unlock()
}

// forget drops a fax's entry once it ended.
func (s *Service) forget(id int64, token string) {
	s.prog.mu.Lock()
	delete(s.prog.byFax, id)
	if token != "" {
		delete(s.prog.byToken, token)
	}
	s.prog.mu.Unlock()
}

// Overlay adds to a fax what only its running call knows, and its stage.
// Every answer of a fax goes through it.
func (s *Service) Overlay(f Fax) Fax {
	s.prog.mu.Lock()
	r, ok := s.prog.byFax[f.ID]
	var cp running
	if ok {
		cp = *r
	}
	s.prog.mu.Unlock()
	if ok && (f.Status == StatusSending || f.Status == StatusReceiving) && cp.stage != "" {
		f.Stage, f.Page = cp.stage, cp.page
		if cp.done > f.PagesDone {
			f.PagesDone = cp.done
		}
		if cp.rate > 0 {
			f.RateBPS = cp.rate
		}
		f.T38 = f.T38 || cp.t38
		if f.Direction == DirectionIn && f.PagesDone > f.Pages {
			f.Pages = f.PagesDone
		}
		f.pace(cp.pace, s.now())
		return f
	}
	f.Stage = stageOf(f)
	return f
}

// pace gives a running fax how far its page is at now.
func (f *Fax) pace(p engine.FaxPace, now time.Time) {
	f.PageElapsedMS = p.Elapsed(now).Milliseconds()
	f.PageEstimateMS = p.Page.Milliseconds()
	f.LeftMS = p.Left(now).Milliseconds()
}

// OverlayAll is Overlay for a list.
func (s *Service) OverlayAll(list []Fax) []Fax {
	for i := range list {
		list[i] = s.Overlay(list[i])
	}
	return list
}

// stageOf is a fax's stage from its row alone.
func stageOf(f Fax) string {
	switch f.Status {
	case StatusQueued:
		if f.Attempts > 0 && f.Error != "" {
			return StageRetryWait
		}
		return StageQueued
	case StatusSending:
		return StageDialling
	case StatusReceiving:
		return StageConnected
	case StatusSent, StatusReceived:
		return StageDone
	case StatusCancelled:
		return StageCancelled
	}
	return StageFailed
}

// notify tells the socket and the webhooks of a fax whose row changed:
// its status, a retry, its end. hook is the webhook event, "" for none.
func (s *Service) notify(ctx context.Context, f Fax, hook string) {
	f = s.Overlay(f)
	s.Notify(ctx, liveEventOf(f, hook), f)
	s.pushEnd(ctx, f, hook)
	if hook != "" {
		s.o.Bus.Publish(events.Event{Type: BusType, Data: map[string]string{"type": hook, "fax_id": idText(f.ID),
			"department_id": idText(f.DepartmentID)}, Payload: Event{Type: hook, Fax: f}})
	}
}

// hookJob is a webhook of a running fax: its stage or page at the moment
// it changed.
type hookJob struct {
	id   int64
	hook string
	snap running
}

// hookLater sends the webhook of a running fax's new stage or page. The
// row is read outside the engine's loop, by one worker, so the hooks keep
// their order; each carries the fax as it was when it changed.
func (s *Service) hookLater(id int64, stage bool, snap running) {
	hook := EventPage
	if stage {
		hook = EventProgress
	}
	s.prog.mu.Lock()
	if len(s.prog.hooks) >= 1024 {
		s.prog.mu.Unlock()
		logging.Logf("fax", "WARN: fax %d: too many webhooks wait; %s left out", id, hook)
		return
	}
	start := s.prog.hooks == nil
	s.prog.hooks = append(s.prog.hooks, hookJob{id: id, hook: hook, snap: snap})
	s.prog.mu.Unlock()
	if start {
		go s.runHooks()
	}
}

func (s *Service) runHooks() {
	for {
		s.prog.mu.Lock()
		if len(s.prog.hooks) == 0 {
			s.prog.hooks = nil
			s.prog.mu.Unlock()
			return
		}
		job := s.prog.hooks[0]
		s.prog.hooks = s.prog.hooks[1:]
		s.prog.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		f, err := GetFax(ctx, s.o.DB, job.id)
		cancel()
		if err != nil {
			continue
		}
		if f.Status == StatusConnecting {
			if job.snap.stage != StageReceiving {
				continue
			}
			// Its first page began; the row says so a moment later.
			f.Status = StatusReceiving
		}
		f.Stage, f.Page = job.snap.stage, job.snap.page
		f.PagesDone = max(f.PagesDone, job.snap.done)
		if job.snap.rate > 0 {
			f.RateBPS = job.snap.rate
		}
		f.T38 = f.T38 || job.snap.t38
		f.pace(job.snap.pace, s.now())
		if f.Direction == DirectionIn {
			f.Pages = max(f.Pages, f.PagesDone)
		}
		if job.hook == EventPage && f.Page == 0 {
			continue
		}
		s.o.Bus.Publish(events.Event{Type: BusType, Data: map[string]string{"type": job.hook, "fax_id": idText(f.ID),
			"department_id": idText(f.DepartmentID)}, Payload: Event{Type: job.hook, Fax: f}})
	}
}

// liveEventOf is the live event's name of a change: the end, the queue
// or a retry, or a step of the call.
func liveEventOf(f Fax, hook string) string {
	switch hook {
	case EventReceived:
		return "received"
	case EventSent:
		return "sent"
	case EventFailed:
		return "failed"
	case EventCancelled:
		return "cancelled"
	}
	switch f.Stage {
	case StageQueued:
		return "queued"
	case StageRetryWait:
		return "retry_scheduled"
	}
	if f.Direction == DirectionIn {
		return "receiving"
	}
	return "sending"
}

// runProgress sends the changes of running faxes to the socket, each at
// most once every publishEvery, until ctx ends.
func (s *Service) runProgress(ctx context.Context) {
	tick := time.NewTicker(publishEvery / 4)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.prog.wake:
		}
		now := s.now()
		var due []int64
		s.prog.mu.Lock()
		for id, r := range s.prog.byFax {
			if r.due && now.Sub(r.published) >= publishEvery {
				due = append(due, id)
			}
		}
		s.prog.mu.Unlock()
		for _, id := range due {
			f, err := GetFax(ctx, s.o.DB, id)
			if err != nil {
				continue
			}
			s.Notify(ctx, "progress", f)
		}
	}
}

// The reasons a fax failed: a fixed list, each with the text
// fax.error.<code> (docs/fax.md, Reasons). Detail keeps Asterisk's own
// words.
const (
	ReasonBusy         = "busy"
	ReasonNoAnswer     = "no_answer"
	ReasonUnavailable  = "unavailable"
	ReasonTrunksFailed = "trunks_failed"
	// ReasonCallLimit: a limit on the sender's outside calls refused the
	// fax (engine.OutcomeLimited). Calls end and minutes come back, so it
	// is tried again like a fax that found every line full.
	ReasonCallLimit = "call_limit"
	// The refusals of a number take the words of the API's refusals
	// before a fax is queued (prepare.go), without "fax_": the same
	// reason whether the number is refused when the fax is sent or when
	// the queue dials it, with the texts api_errors.fax_<reason>.
	ReasonNumberNotAllowed   = "number_not_allowed"
	ReasonNumberUnreachable  = "number_unreachable"
	ReasonRecipientEmergency = "recipient_emergency"
	ReasonRecipientInternal  = "recipient_internal"
	ReasonRecipientInvalid   = "recipient_invalid"
	ReasonNoExtension        = "no_extension"
	// ReasonSenderLeft: the person who queued the fax may no longer send
	// from its box (disabled, or the box is out of reach), checked before
	// each try.
	ReasonSenderLeft         = "sender_left"
	ReasonNotAFax            = "not_a_fax"
	ReasonNegotiationFailed  = "negotiation_failed"
	ReasonLineDropped        = "line_dropped"
	ReasonTransmissionFailed = "transmission_failed"
	ReasonDocument           = "document_error"
	ReasonTimeout            = "timeout"
	ReasonInterrupted        = "interrupted"
	// ReasonMaybeSent is a fax sent whose call ended while the server was
	// down, after the call was placed (#1497): it may have reached the
	// recipient, so it is not sent again on its own; the person decides.
	ReasonMaybeSent = "maybe_sent"
	ReasonFailed    = "fax_failed"
	// Only for a fax received.
	ReasonIncomplete = "incomplete"
	ReasonNoPages    = "no_pages"
	ReasonTooLarge   = "too_large"
)

// t30Reasons maps what res_fax_spandsp reports as FAXOPT(error) (spandsp's
// T.30 completion texts, and res_fax's own codes) to a reason. Measured
// against Asterisk 24 and the carrier simulator: a voice number gives
// "Timed out waiting for initial communication", a call hung up during a
// page "The call dropped prematurely" (docs/fax.md).
var t30Reasons = map[string]string{
	"Timed out waiting for initial communication":           ReasonNotAFax,
	"Timed out waiting for the first message":               ReasonNotAFax,
	"The CED tone exceeded 5s":                              ReasonNotAFax,
	"Far end is not compatible":                             ReasonNotAFax,
	"Far end is not able to receive":                        ReasonNotAFax,
	"Far end is not able to transmit":                       ReasonNotAFax,
	"Timed out waiting for procedural interrupt":            ReasonNegotiationFailed,
	"The HDLC carrier did not stop in a timely manner":      ReasonNegotiationFailed,
	"Failed to train with any of the compatible modems":     ReasonNegotiationFailed,
	"Operator intervention failed":                          ReasonNegotiationFailed,
	"Far end cannot receive at the resolution of the image": ReasonNegotiationFailed,
	"Far end cannot receive at the size of image":           ReasonNegotiationFailed,
	"Received bad response to DCS or training":              ReasonNegotiationFailed,
	"Received other than DIS while waiting for DIS":         ReasonNegotiationFailed,
	"Received no response to DCS or TCF":                    ReasonNegotiationFailed,
	"DCS received while waiting for DTC":                    ReasonNegotiationFailed,
	"Unexpected message received":                           ReasonNegotiationFailed,
	"Poll not accepted":                                     ReasonNegotiationFailed,
	"Ident not accepted":                                    ReasonNegotiationFailed,
	"Password not accepted":                                 ReasonNegotiationFailed,
	"Sub-address not accepted":                              ReasonNegotiationFailed,
	"Polled sub-address not accepted":                       ReasonNegotiationFailed,
	"Selective polling address not accepted":                ReasonNegotiationFailed,
	"Sender identification not accepted":                    ReasonNegotiationFailed,
	"T38_NEG_ERROR":                                         ReasonNegotiationFailed,
	"The call dropped prematurely":                          ReasonLineDropped,
	"Carrier lost during fax receive":                       ReasonLineDropped,
	"Received a DCN from remote after sending a page":       ReasonLineDropped,
	"Received a DCN while waiting for a DIS":                ReasonLineDropped,
	"No response after sending a page":                      ReasonLineDropped,
	"Timed out while waiting for EOL (end Of line)":         ReasonLineDropped,
	"Timed out while waiting for first line":                ReasonLineDropped,
	"HANGUP":                                                ReasonLineDropped,
	"Disconnected after permitted retries":                  ReasonTransmissionFailed,
	"Invalid ECM response received from receiver":           ReasonTransmissionFailed,
	"Invalid ECM response received from transmitter":        ReasonTransmissionFailed,
	"Invalid response after sending a page":                 ReasonTransmissionFailed,
	"Timed out waiting for receiver ready (ECM mode)":       ReasonTransmissionFailed,
	"Unexpected command after page received":                ReasonTransmissionFailed,
	"TIFF/F file cannot be opened":                          ReasonDocument,
	"TIFF/F page not found":                                 ReasonDocument,
	"TIFF/F format is not compatible":                       ReasonDocument,
	"TIFF/F page number tag missing":                        ReasonDocument,
	"Incorrect values for TIFF/F tags":                      ReasonDocument,
	"Bad TIFF/F header - incorrect values in fields":        ReasonDocument,
	"Cannot allocate memory for more pages":                 ReasonDocument,
	"FILE_ERROR":                                            ReasonDocument,
	"TIMEOUT":                                               ReasonTimeout,
	"INTERRUPTED":                                           ReasonInterrupted,
	"MAYBE_SENT":                                            ReasonMaybeSent,
}

// reasonOfFaxError is the reason of res_fax's error word: by the table,
// then by the family of spandsp's texts, else ReasonFailed.
func reasonOfFaxError(e string) string {
	e = strings.TrimSpace(e)
	if r, ok := t30Reasons[e]; ok {
		return r
	}
	switch {
	case strings.Contains(e, "DCN"), strings.HasPrefix(e, "Timer T2 expired"):
		return ReasonLineDropped
	case strings.Contains(e, "TIFF"):
		return ReasonDocument
	}
	return ReasonFailed
}

// errorCode turns a result into the reason a fax keeps: why it failed.
func errorCode(r engine.FaxResult) string {
	switch {
	case r.Success:
		return ""
	case r.Outcome != "" && r.Outcome != engine.OutcomeAnswered:
		return reasonOfOutcome(string(r.Outcome))
	}
	return reasonOfFaxError(r.Error)
}

// reasonOfOutcome is the reason of a fax call that never connected, or of
// a refusal before dialling.
func reasonOfOutcome(o string) string {
	switch o {
	case "busy", "no_answer", "unavailable", "trunks_failed", ReasonRecipientInvalid, ReasonRecipientEmergency, ReasonRecipientInternal,
		ReasonNumberNotAllowed, ReasonNumberUnreachable, ReasonNoExtension, ReasonSenderLeft:
		return o
	case "barred", "blocked", "refused", "country_refused":
		return ReasonNumberNotAllowed
	case string(engine.OutcomeLimited):
		return ReasonCallLimit
	case "no_route", "unknown_number":
		return ReasonNumberUnreachable
	case "emergency":
		return ReasonRecipientEmergency
	case "internal":
		return ReasonRecipientInternal
	case "cancelled":
		return "cancelled"
	}
	return ReasonUnavailable
}

// retryable reports whether a fax that failed this way may go again on its
// own: what the line or the other machine may do better next time. A
// number that is no fax machine, a refusal and a broken document are not
// tried again.
func retryable(code string) bool {
	switch code {
	case ReasonBusy, ReasonNoAnswer, ReasonUnavailable, ReasonTrunksFailed, ReasonCallLimit, ReasonLineDropped, ReasonNegotiationFailed,
		ReasonTransmissionFailed, ReasonTimeout, ReasonInterrupted, ReasonFailed:
		return true
	}
	return false
}

// timeOf is a time as the API answers it.
func timeOf(t time.Time) httpx.Time { return httpx.TimeOf(t) }
