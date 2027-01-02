package queues

import (
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// placeCallback calls a booked callback back once it is the caller's
// turn: the engine rings the agent and, when the agent answers, dials the
// caller's number with every rule of a call the agent dialled. It reports
// whether the call was placed.
func (m *Manager) placeCallback(cl *caller, mb *member) bool {
	cb := cl.callback
	cl.tried[mb.ext] = true
	number := cb.number
	if !cl.internal && !strings.HasPrefix(number, "+") {
		number = cl.q.cfg.CallbackPrefix + number
	}
	q := cl.q
	ext := mb.ext
	call, err := m.eng.Place(engine.CallRequest{ExtensionID: ext, Number: number}, func(rec engine.CallRecord) {
		m.callbackEnded(cl, ext, rec)
	})
	if err != nil {
		m.log.Debug("queue callback could not ring the agent", "queue", q.cfg.ID, "extension", ext, "err", err)
		return false
	}
	cb.placing = call
	cb.agent = ext
	m.agents[ext].offer = cl
	call.OpenSegmentFor(SegmentCallback, q.ref(), ext, "")
	m.publish(q)
	return true
}

// callbackEnded settles a callback call: the agent did not answer (the
// callback keeps its place and goes to the next agent), the caller
// answered (done), or the agent answered and the caller did not (failed).
func (m *Manager) callbackEnded(cl *caller, ext string, rec engine.CallRecord) {
	q := cl.q
	cb := cl.callback
	cb.placing = nil
	cb.agent = ""
	if a := m.agents[ext]; a != nil && a.offer == cl {
		a.offer = nil
	}
	if cl.gone {
		// Settled when the agent handed the call on, or its queue is gone
		return
	}
	agentAnswered := rec.From.DeviceID != ""
	switch {
	case !agentAnswered:
		m.missed(q, ext)
		m.publish(q)
		m.dispatch()
		return
	case !rec.AnsweredAt.IsZero():
		q.stats.CallbacksAnswered++
		q.stats.Answered++
		wait := rec.AnsweredAt.Sub(cl.arrived)
		q.stats.WaitMS += wait.Milliseconds()
		if q.cfg.SLA > 0 && wait < q.cfg.SLA {
			q.stats.AnsweredInSLA++
		}
		if mb := q.byExt[ext]; mb != nil {
			mb.answered++
			mb.missedRow = 0
		}
		m.remove(cl, "callback_answered")
	default:
		q.stats.CallbacksFailed++
		m.callerNotice(NoticeCallbackFailed, cl, m.eng.Now())
		m.remove(cl, "callback_failed")
	}
	m.talkEnded(q.cfg.ID, ext, rec.TalkDuration(), false)
}
