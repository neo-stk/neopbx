package queues

// Lamp is the lamp of a queue login key on a phone (#308): one agent's
// login to one queue, or to any queue when QueueID is "". The key's hint
// follows the device state Name, which the Manager sets: in use while the
// agent is logged in, not in use while they are out.
type Lamp struct {
	QueueID     string
	ExtensionID string
}

// Name is the device state of the lamp, without Asterisk's "Stasis:".
func (l Lamp) Name() string {
	q := l.QueueID
	if q == "" {
		q = "all"
	}
	return "queuelogin-" + q + "-" + l.ExtensionID
}

// lampOn reports whether the lamp's agent is logged in to its queue, or
// to any queue.
func (m *Manager) lampOn(l Lamp) bool {
	for id, q := range m.queues {
		if l.QueueID != "" && id != l.QueueID {
			continue
		}
		if mb := q.byExt[l.ExtensionID]; mb != nil && mb.loggedIn {
			return true
		}
	}
	return false
}

// syncLamps sets the lamps whose state changed since they were last set,
// or every lamp with force (after Asterisk connects). It runs in the
// engine's loop.
func (m *Manager) syncLamps(force bool) {
	if m.eng == nil {
		return
	}
	for _, l := range m.lamps {
		on := m.lampOn(l)
		if prev, ok := m.lampState[l]; ok && prev == on && !force {
			continue
		}
		m.lampState[l] = on
		m.eng.SetLamp(l.Name(), on)
	}
}

// setLamps takes the lamps of a new snapshot and lights them.
func (m *Manager) setLamps(list []Lamp) {
	m.lamps = list
	keep := make(map[Lamp]bool, len(list))
	for _, l := range list {
		keep[l] = true
	}
	for l := range m.lampState {
		if !keep[l] {
			delete(m.lampState, l)
		}
	}
	m.syncLamps(false)
}

// loggedInWhere reports whether the extension is logged in to the queue
// with the number, or to any queue for "".
func (m *Manager) loggedInWhere(ext, number string) bool {
	for _, q := range m.queues {
		if number != "" && q.cfg.Number != number {
			continue
		}
		if mb := q.byExt[ext]; mb != nil && mb.loggedIn {
			return true
		}
	}
	return false
}
