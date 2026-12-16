package queues

import "time"

// NoticeKind is what a queue's supervisors may be mailed about (#307).
type NoticeKind string

// The notices. Each queue switches each one on or off.
const (
	NoticeCallbackBooked NoticeKind = "callback_booked"
	NoticeCallbackFailed NoticeKind = "callback_failed"
	NoticeSLABreached    NoticeKind = "sla_breached"
	NoticeAbandoned      NoticeKind = "abandoned"
	NoticeAgentLoggedOut NoticeKind = "agent_logged_out"
)

// NoticeKinds are the notices in the order the queue sheet lists them.
var NoticeKinds = []NoticeKind{NoticeCallbackBooked, NoticeCallbackFailed, NoticeSLABreached, NoticeAbandoned, NoticeAgentLoggedOut}

// Notice is an event of a queue its supervisors may be mailed about.
type Notice struct {
	Kind    NoticeKind
	QueueID string
	// Caller is the caller's number and CallerName their name; both ""
	// for a caller who withheld their number.
	Caller, CallerName string
	// ExtensionID is the agent of an automatic logout.
	ExtensionID string
	At          time.Time
	// Wait is how long the caller had waited.
	Wait time.Duration
}

// notice hands a notice to Options.Notify.
func (m *Manager) notice(n Notice) {
	if m.opts.Notify != nil {
		m.opts.Notify(n)
	}
}

// callerNotice is a notice about a caller.
func (m *Manager) callerNotice(kind NoticeKind, cl *caller, at time.Time) {
	n := Notice{Kind: kind, QueueID: cl.q.cfg.ID, Caller: cl.number, At: at, Wait: at.Sub(cl.arrived)}
	if cl.number != "" {
		n.CallerName = cl.name
	}
	m.notice(n)
}
