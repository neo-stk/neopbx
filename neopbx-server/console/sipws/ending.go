package sipws

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// A person who signs out in the browser during an emergency call is signed
// out on the server at once (authn.Service.OnEmergency, the session's state
// Ending): the session answers nothing any more but this call's phone socket,
// so that the call can move to another network and its hang-up still arrives
// (#2598). The socket is kept as for any session that ended (emergency.go).
// The server itself ends the session for good: with the socket once the
// device is on no such call any more, or here when the socket is gone, as
// after a browser that was killed, also when the server started since.

const (
	// endingEvery is how often the sessions that wait are looked at.
	endingEvery = 10 * time.Second
	// endingGone is how long such a session waits for its socket to come
	// back during the call.
	endingGone = 2 * time.Minute
	// endingStart is how long after a start of the server the call engine
	// may take to have the calls back that were up before.
	endingStart = time.Minute
)

// onEmergency is the device of a browser session that is on an emergency
// call, or on one that may be the emergency service calling back. An engine
// that cannot be asked counts as a call while the session has a socket, and so
// does a call the client placed a moment ago, which the engine may not have
// yet: the checks after it decide.
func (p *Proxy) onEmergency(ctx context.Context, pr *authn.Principal) (string, bool) {
	owner := OwnerOf(pr)
	if owner == "" {
		return "", false
	}
	p.mu.Lock()
	var mine []string
	placed := ""
	for id, l := range p.open {
		if l.owner != owner {
			continue
		}
		mine = append(mine, id)
		if l.sip.placedSince(p.now().Add(-inviteReaches)) {
			placed = id
		}
	}
	p.mu.Unlock()
	if device := pr.Session.EndingDevice; device != "" {
		mine = append(mine, device)
	}
	for _, id := range mine {
		if d, ok := p.staysForEmergency(ctx, id); ok && d.OnCall {
			return id, true
		}
	}
	return placed, placed != ""
}

// mayReturn reports whether a session that is ending may open the socket of
// a device again: that of its emergency call, while it is up.
func (p *Proxy) mayReturn(ctx context.Context, ss authn.SocketSession, deviceID string) bool {
	if deviceID != ss.Ending {
		return false
	}
	asked := p.now() // as in keep
	d, ok := p.staysForEmergency(ctx, deviceID)
	return ok && d.OnCall || asked.Sub(p.started) < endingStart
}

// EndSessionsAfterCalls ends the sessions that waited for an emergency call
// and have no socket left that would, until ctx ends.
func (p *Proxy) EndSessionsAfterCalls(ctx context.Context) {
	if p == nil || p.sessions == nil {
		return
	}
	t := time.NewTicker(endingEvery)
	defer t.Stop()
	gone := map[int64]time.Time{}
	for {
		p.endSessions(ctx, gone)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// endSessions is one look at the sessions that are ending; gone is since when
// each has no socket.
func (p *Proxy) endSessions(ctx context.Context, gone map[int64]time.Time) {
	list, err := p.sessions.EndingSessions(ctx)
	if err != nil {
		logging.Logf("sipws", "WARN: the sessions that wait for the end of an emergency call could not be read: %v", err)
		return
	}
	now := p.now()
	waits := map[int64]bool{}
	for _, s := range list {
		p.mu.Lock()
		l := p.open[s.Device]
		p.mu.Unlock()
		if l != nil && l.owner == keeperOwner(s.SocketSession) {
			// Its own checks end it
			delete(gone, s.SessionID)
			continue
		}
		since, ok := gone[s.SessionID]
		if !ok {
			since = now
			gone[s.SessionID] = now
		}
		d, stays := p.staysForEmergency(ctx, s.Device)
		over := !(stays && d.OnCall) && now.Sub(p.started) >= endingStart
		if !over && now.Sub(since) < endingGone {
			waits[s.SessionID] = true
			continue
		}
		p.endSession(s.SessionID)
	}
	for id := range gone {
		if !waits[id] {
			delete(gone, id)
		}
	}
}

// endSession ends a session after its emergency call; one that did not wait
// for a call is left alone.
func (p *Proxy) endSession(id int64) {
	if id == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), endCallsTimeout)
	defer cancel()
	if err := p.sessions.EndSession(ctx, id); err != nil {
		logging.Logf("sipws", "WARN: a session that waited for the end of an emergency call could not be ended; the next look tries again: %v", err)
	}
}
