package lookup

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// "Log this call": when a call with an outside number ends, each provider
// of the call's department that has a journal request and LogCalls on
// gets it, filled with the call's values, for the contact the number
// belongs to. A number no provider knows is not logged. The requests run
// in the background, one after the other, with two more tries after a
// timeout, a failed connection or a 5xx answer; the call engine never
// waits for them.

// journalJob is one ended call.
type journalJob struct {
	rec engine.CallRecord
}

// journalRetries are the waits before the second and third try.
var journalRetries = []time.Duration{2 * time.Second, 10 * time.Second}

// Journal wraps the engine's journal: every record goes to inner as
// before, and a record of an ended call is queued for the providers.
func (s *Service) Journal(inner engine.Journal) engine.Journal {
	return journalHook{inner: inner, s: s}
}

type journalHook struct {
	inner engine.Journal
	s     *Service
}

// History passes the adoption's reading of a call's history on to inner
// (engine.JournalReader).
func (j journalHook) History(ctx context.Context, id string) ([]engine.LegRecord, []engine.Segment, bool, error) {
	if r, ok := j.inner.(engine.JournalReader); ok {
		return r.History(ctx, id)
	}
	return nil, nil, false, nil
}

func (j journalHook) Save(ctx context.Context, rec engine.CallRecord) error {
	err := j.inner.Save(ctx, rec)
	if rec.Ended() {
		j.s.LogCall(rec)
	}
	return err
}

// LogCall queues an ended call for the providers. It never blocks: when
// the queue is full the call is not logged, and the log says so.
func (s *Service) LogCall(rec engine.CallRecord) {
	if rec.Direction != engine.DirectionInbound && rec.Direction != engine.DirectionOutbound {
		return
	}
	s.mu.Lock()
	if s.logged[rec.ID] {
		s.mu.Unlock()
		return
	}
	s.logged[rec.ID] = true
	s.order = append(s.order, rec.ID)
	if len(s.order) > 4096 {
		delete(s.logged, s.order[0])
		s.order = s.order[1:]
	}
	s.mu.Unlock()
	select {
	case s.journal <- journalJob{rec: rec}:
	default:
		s.log.Warn("lookup: the call journal queue is full, a call is not logged at the providers", "call", rec.ID)
	}
}

// Run sends the queued calls until ctx ends. The server runs it as the
// job "lookup journal".
func (s *Service) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-s.journal:
			s.sendJournal(ctx, job.rec)
		}
	}
}

// outside returns the outside party's number of a call in E.164.
func outside(rec engine.CallRecord) string {
	n := rec.From.Number
	if rec.Direction == engine.DirectionOutbound {
		n = rec.To.Number
	}
	if strings.HasPrefix(n, "+") {
		return n
	}
	return ""
}

// inside is the extension that took or made the call, with its name.
func (s *Service) inside(ctx context.Context, rec engine.CallRecord) (number, name string) {
	p := rec.From
	if rec.Direction == engine.DirectionInbound {
		p = rec.To
		if rec.AnsweredBy != nil && rec.AnsweredBy.ExtensionID != "" {
			p = *rec.AnsweredBy
		}
	}
	number, name = p.Extension, p.Name
	if (number == "" || name == "") && p.ExtensionID != "" && s.db != nil {
		id, err := strconv.ParseInt(p.ExtensionID, 10, 64)
		if err == nil {
			_ = s.db.QueryRow(ctx, `SELECT number, name FROM extensions WHERE id = ?`, id).Scan(&number, &name)
		}
	}
	return number, name
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return httpx.ISOTime(t)
}

func seconds(a, b time.Time) string {
	if a.IsZero() || b.IsZero() || b.Before(a) {
		return "0"
	}
	return strconv.FormatInt(int64(b.Sub(a).Round(time.Second)/time.Second), 10)
}

// JournalVars are the values of a call for the journal request.
func JournalVars(rec engine.CallRecord, extension, agent string) Vars {
	end := rec.EndedAt
	ring := end
	if !rec.AnsweredAt.IsZero() {
		ring = rec.AnsweredAt
	}
	return Vars{
		"call.id":               rec.ID,
		"call.direction":        string(rec.Direction),
		"call.outcome":          string(rec.Outcome),
		"call.answered":         strconv.FormatBool(!rec.AnsweredAt.IsZero()),
		"call.started_at":       stamp(rec.StartedAt),
		"call.answered_at":      stamp(rec.AnsweredAt),
		"call.ended_at":         stamp(rec.EndedAt),
		"call.duration_seconds": seconds(rec.StartedAt, end),
		"call.talk_seconds":     seconds(rec.AnsweredAt, end),
		"call.ring_seconds":     seconds(rec.StartedAt, ring),
		"call.extension":        extension,
		"call.agent":            agent,
		"call.did":              rec.DID,
	}
}

func (s *Service) sendJournal(ctx context.Context, rec engine.CallRecord) {
	e164 := outside(rec)
	dept, err := strconv.ParseInt(rec.DepartmentID, 10, 64)
	if e164 == "" || err != nil {
		return
	}
	list, err := s.For(ctx, []int64{dept})
	if err != nil {
		s.log.Warn("lookup: the providers of a call", "call", rec.ID, "err", err)
		return
	}
	plan := s.plan(ctx)
	ext, agent := s.inside(ctx, rec)
	for _, p := range list {
		if !p.LogCalls || p.Mapping.Journal == nil {
			continue
		}
		lctx, cancel := context.WithTimeout(ctx, time.Duration(p.TimeoutMS*len(p.Mapping.NumberFormats)+p.TimeoutMS)*time.Millisecond)
		contact, err := s.lookupOne(lctx, p, plan, e164)
		cancel()
		if err != nil || contact == nil {
			continue
		}
		vars := JournalVars(rec, ext, agent)
		format := p.Mapping.NumberFormats[0]
		for k, v := range numberVars(plan, e164, format) {
			vars[k] = v
		}
		vars["contact.id"], vars["contact.name"] = contact.ID, contact.Display()
		s.journalTo(ctx, p, vars)
	}
}

// journalTo sends one call to one provider, with retries.
func (s *Service) journalTo(ctx context.Context, p Provider, vars Vars) {
	var err error
	for attempt := 0; attempt <= len(journalRetries); attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(journalRetries[attempt-1]):
			}
		}
		var c *conn
		if c, err = s.conn(p); err == nil {
			rctx, cancel := context.WithTimeout(ctx, time.Duration(p.TimeoutMS)*time.Millisecond)
			_, err = c.do(rctx, *p.Mapping.Journal, vars)
			cancel()
		}
		if err == nil || !retryable(err) {
			break
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status[p.ID]
	if st == nil {
		st = &Status{}
		s.status[p.ID] = st
	}
	now := httpx.TimeOf(s.now())
	st.LastJournalAt = now
	if err != nil {
		st.LastJournalError, st.LastJournalFailAt = FailureCode(err), now
		s.log.Warn("lookup: a call was not logged at a provider", "provider", p.ID, "call", vars["call.id"], "err", err)
	} else {
		st.LastJournalError = ""
	}
}

func retryable(err error) bool {
	var f *Failure
	if !errors.As(err, &f) {
		return true
	}
	switch f.Code {
	case FailTimeout, FailUnreachable:
		return true
	case FailStatus:
		return f.Status >= 500
	}
	return false
}
