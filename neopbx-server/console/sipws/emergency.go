package sipws

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The socket of a person on an emergency call stays open when it would
// otherwise close for good (#2840): the client ends its side of a call with
// its socket, so nobody but the call's own parties may end that. A device
// that is removed or switched off, also because its extension went to
// somebody else, also keeps it for the hour the emergency service may call
// back in (engine.EmergencyDevices); one whose person is signed out only for
// the call. Each check of the socket looks again, and the first one that
// finds no reason left closes it as it would have before.
//
// Meanwhile the socket carries the device's calls and its registration and
// no other new request. The call engine lets a removed device call an
// emergency number and nothing else; one whose person is signed out is still
// a device of theirs, so its calls are refused here.

// Why a socket is kept (link.kept).
const (
	keptNot int32 = iota
	keptRemoved
	keptSignedOut
)

const (
	// askEngineTimeout bounds the question whether a device has to stay.
	askEngineTimeout = 3 * time.Second
	// inviteReaches is how long a call the client just placed may take to
	// reach the engine, which then knows whether it is an emergency call.
	inviteReaches = 3 * time.Second
	// keptOwnerFor is how long the owner of a kept device is remembered for
	// its reconnect.
	keptOwnerFor = 2 * time.Hour
	// calledFromFor is how long it is remembered where a client called from:
	// well over the time a call takes to the engine, also while the SIP keeper
	// waits for the client.
	calledFromFor = 10 * time.Minute
)

// keptDevice is a device whose socket was kept, for the reconnect of the same
// session after a lost connection.
type keptDevice struct {
	dev   Device
	owner string
	at    time.Time
}

// staysForEmergency reports whether the device has to stay for an emergency
// call. An engine that cannot be asked counts as one: the next check asks
// again.
func (p *Proxy) staysForEmergency(ctx context.Context, deviceID string) (engine.EmergencyDevice, bool) {
	d, ok, _ := p.askEngine(ctx, deviceID)
	return d, ok
}

// askEngine is staysForEmergency that also says whether the engine answered.
func (p *Proxy) askEngine(ctx context.Context, deviceID string) (d engine.EmergencyDevice, stays, answered bool) {
	p.mu.Lock()
	calls := p.deviceCalls
	p.mu.Unlock()
	if calls == nil {
		return engine.EmergencyDevice{}, false, false
	}
	ctx, cancel := context.WithTimeout(ctx, askEngineTimeout)
	defer cancel()
	devices, err := calls.EmergencyDevices(ctx)
	if err != nil {
		logging.Logf("sipws", "WARN: device %s: the call engine could not say whether it is on an emergency call, so its socket stays open for now: %v", deviceID, err)
		return engine.EmergencyDevice{OnCall: true}, true, false
	}
	d, stays = devices[deviceID]
	return d, stays, true
}

// keep reports whether a socket that is about to be closed for good stays
// for an emergency call.
func (p *Proxy) keep(ctx context.Context, dev Device, l *link, why int32) bool {
	// Read before the engine is asked: its answer is from after this time, and one
	// without the call counts only once it had its time after a start
	asked := p.now()
	d, ok, answered := p.askEngine(ctx, dev.ID)
	if answered && d.OnCall {
		l.hadCall.Store(true)
	}
	if !ok && len(l.sip.openINVITEs()) > 0 {
		// A call the client just placed may not be with the engine yet
		now := p.now()
		if l.inviteWait.CompareAndSwap(0, now.Add(inviteReaches).UnixNano()) || now.UnixNano() < l.inviteWait.Load() {
			return true
		}
	}
	if l.kept.Load() == keptSignedOut && why == keptSignedOut && !d.OnCall && !l.hadCall.Load() && asked.Sub(p.started) < endingStart {
		// The page of an emergency call came back after a start of the server,
		// before the engine took the call over (mayReturn)
		return true
	}
	if !ok || why == keptSignedOut && !d.OnCall {
		p.mu.Lock()
		delete(p.kept, dev.ID)
		p.mu.Unlock()
		return false
	}
	l.keepDialogs(d)
	if l.kept.Swap(why) == keptNot {
		logging.Logf("sipws", "device %s: its socket stays open for an emergency call (#%d)", dev.ID, l.n)
	}
	now := p.now()
	p.mu.Lock()
	for id, k := range p.kept {
		if now.Sub(k.at) > keptOwnerFor {
			delete(p.kept, id)
		}
	}
	if p.kept == nil {
		p.kept = map[string]keptDevice{}
	}
	p.kept[dev.ID] = keptDevice{dev: dev, owner: l.owner, at: now}
	p.mu.Unlock()
	if !d.OnCall || why == keptSignedOut {
		// Kept for the call back alone, or the session ended (#2598): its
		// other calls end as they would have with the socket. Each check asks
		// again, for a call that rang and was answered since. The engine
		// leaves alone what the socket is kept for
		p.endOthers(dev.ID, l)
	}
	return true
}

// endOthers ends the calls of a kept device but those it is kept for. Its
// client is still there, so the emergency service calling back stays too; a
// closed tab ends that one (hangUp).
func (p *Proxy) endOthers(deviceID string, l *link) {
	p.mu.Lock()
	calls := p.deviceCalls
	p.mu.Unlock()
	if calls == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), endCallsTimeout)
	defer cancel()
	n, err := calls.EndOtherCalls(ctx, deviceID, l.sip.openINVITEs())
	if err != nil {
		logging.Logf("sipws", "WARN: device %s: the calls beside the emergency call could not be hung up; the next check tries again (#%d): %v", deviceID, l.n, err)
	}
	if n > 0 {
		logging.Logf("sipws", "device %s: hung up %d of its calls; its socket stays for the emergency call (#%d)", deviceID, n, l.n)
	}
}

// keptFor is the device a reconnect of the same session may still open its
// socket for, though it is removed or switched off.
func (p *Proxy) keptFor(ctx context.Context, deviceID, owner string) (Device, bool) {
	p.mu.Lock()
	k, ok := p.kept[deviceID]
	p.mu.Unlock()
	if ok && k.owner != owner {
		return Device{}, false
	}
	d, stays := p.staysForEmergency(ctx, deviceID)
	if !ok && (d.Owner == "" || d.Owner != owner) {
		return Device{}, false
	}
	if !ok {
		// The server started since, or the client had no socket when its
		// device was removed (#2854)
		k.dev = Device{ID: deviceID, Username: astconf.DeviceEndpoint(deviceID)}
	}
	return k.dev, stays
}

// Owner is the sign-in whose client has, or last had, the device's socket
// open, "" for none: only it may open the socket again after the device was
// removed (keptFor).
func (p *Proxy) Owner(deviceID string) string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if l := p.open[deviceID]; l != nil {
		return l.owner
	}
	return p.kept[deviceID].owner
}

// keptCredential is the login of the device that was taken away from the
// sign-in after its emergency call, while the call back wakes its app.
func (p *Proxy) keptCredential(ctx context.Context, pr *authn.Principal) (Credential, bool) {
	p.mu.Lock()
	calls := p.deviceCalls
	p.mu.Unlock()
	if calls == nil {
		return Credential{}, false
	}
	k, ok := calls.KeptLogin(ctx, OwnerOf(pr))
	if !ok {
		return Credential{}, false
	}
	return Credential{DeviceID: k.DeviceID, Username: astconf.DeviceEndpoint(k.DeviceID), Password: k.Password,
		Extension: k.Extension, DisplayName: k.DisplayName, ExpiresAt: k.Until}, true
}

// OwnerOf names the sign-in of a request as its sockets are named (Owner), ""
// for one that has none of its own.
func OwnerOf(pr *authn.Principal) string {
	switch {
	case pr == nil || pr.Impersonator != nil:
		return ""
	case pr.App != nil:
		return keeperOwner(authn.SocketSession{AccountID: pr.Account.ID, App: pr.App})
	case pr.Session != nil:
		return keeperOwner(authn.SocketSession{AccountID: pr.Account.ID, SessionID: pr.Session.ID})
	}
	return ""
}

// keptState is the part of a link its emergency call needs.
type keptState struct {
	// kept is why the socket stays open though it would have closed
	kept atomic.Int32
	// inviteWait is until when a call just placed is waited for, in
	// nanoseconds; 0 before the first
	inviteWait atomic.Int64
	// hadCall: the engine said during this socket that its device is on the
	// call it is kept for
	hadCall atomic.Bool

	dialogs sync.Mutex
	// calls are the SIP Call-IDs of the calls the socket is kept for, and
	// callsKnown says that they are all of them. While the socket waits for
	// a call back they are not: its device may have answered one since the
	// last check
	calls      []string
	callsKnown bool
	// placed are the Call-IDs of the calls a removed device placed since,
	// which the engine lets go to an emergency number alone
	placed []string
}

// keepDialogs notes the calls the socket is kept for.
func (s *keptState) keepDialogs(d engine.EmergencyDevice) {
	s.dialogs.Lock()
	defer s.dialogs.Unlock()
	s.calls, s.callsKnown = d.SIPCalls, len(d.SIPCalls) > 0
}

// mayRenew reports whether an INVITE inside a dialog belongs to a call the
// socket is kept for. While those are not known it counts as one.
func (s *keptState) mayRenew(callID string) bool {
	s.dialogs.Lock()
	defer s.dialogs.Unlock()
	return !s.callsKnown || slices.Contains(s.calls, callID) || slices.Contains(s.placed, callID)
}

// refusesWhileKept reports whether a kept socket does not carry a request of
// its client: everything that starts something new except its registration,
// and for a removed device the calls, which the engine decides about; what
// hands a call on; and what renews another call than those it is kept for.
func (s *keptState) refusesWhileKept(msg []byte) bool {
	kept := s.kept.Load()
	if kept == keptNot {
		return false
	}
	method, inDialog, callID := sipRequest(msg)
	if method != "INVITE" {
		return startsAnother(method, inDialog)
	}
	if inDialog {
		return !s.mayRenew(callID)
	}
	if kept != keptRemoved {
		return true
	}
	s.dialogs.Lock()
	if !slices.Contains(s.placed, callID) {
		s.placed = append(s.placed, callID)
	}
	s.dialogs.Unlock()
	return false
}

// refusesWhileBlocked is refusesWhileKept for the socket of a client at a
// blocked address: its calls go on to the engine, which decides about them. One
// that replaces another call would not get there.
func refusesWhileBlocked(msg []byte) bool {
	method, inDialog, _ := sipRequest(msg)
	return startsAnother(method, inDialog) || method == "INVITE" && replaces(msg)
}

// replaces reports whether a request has the header Replaces, which has no
// short form.
func replaces(msg []byte) bool {
	head, _, _ := strings.Cut(string(msg), "\r\n\r\n")
	return slices.ContainsFunc(strings.Split(head, "\r\n"), func(line string) bool {
		name, _, _ := strings.Cut(line, ":")
		return strings.EqualFold(strings.TrimSpace(name), "replaces")
	})
}

// startsAnother reports whether a request other than a call starts something
// new, goes on with a subscription, or hands a call on.
func startsAnother(method string, inDialog bool) bool {
	switch method {
	case "SUBSCRIBE", "REFER":
		return true
	case "MESSAGE", "OPTIONS", "NOTIFY", "INFO", "UPDATE":
		return !inDialog
	default:
		// Answers, keep-alives, ACK, BYE, CANCEL, PRACK and REGISTER
		return false
	}
}

// sipRequest is the method of a request, whether it belongs to a dialog, and
// its Call-ID.
func sipRequest(msg []byte) (method string, inDialog bool, callID string) {
	head, _, _ := strings.Cut(string(msg), "\r\n\r\n")
	lines := strings.Split(head, "\r\n")
	method, _, _ = strings.Cut(lines[0], " ")
	return method, hasTag(headerOf(lines[1:], "to", "t")), strings.TrimSpace(headerOf(lines[1:], "call-id", "i"))
}

// headerOf is the value of a header by its name or its short form, "" for
// none.
func headerOf(lines []string, name, short string) string {
	for _, line := range lines {
		n, value, _ := strings.Cut(line, ":")
		if n = strings.ToLower(strings.TrimSpace(n)); n == name || n == short {
			return value
		}
	}
	return ""
}

// hiddenWhileKept reports whether a kept socket keeps a message of Asterisk
// from its client: the state of other phones and of the mailbox. Asterisk
// ends a subscription whose NOTIFY nobody answers.
func hiddenWhileKept(kept int32, msg []byte) bool {
	return kept != keptNot && strings.HasPrefix(string(msg[:min(len(msg), 7)]), "NOTIFY ")
}

// SetEmergencyOnly names the function that says of a client's address that it
// is blocked and gets emergency calls alone (security.Service.EmergencyOnly).
// A socket from there carries the device's registration and its calls, which
// the call engine lets go to an emergency number only (Address). Nobody's call
// rings there but the emergency service's that calls back.
func (p *Proxy) SetEmergencyOnly(f func(address string) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.emergencyOnly = f
}

// calledFrom is where and when a client sent an INVITE.
type calledFrom struct {
	address string
	at      time.Time
}

// noteCall notes where a client sends an INVITE from, before Asterisk has it.
func (p *Proxy) noteCall(deviceID, address string, msg []byte) {
	if !strings.HasPrefix(string(msg[:min(len(msg), 7)]), "INVITE ") {
		return
	}
	now := p.now()
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, c := range p.calledFrom {
		if now.Sub(c.at) > calledFromFor {
			delete(p.calledFrom, id)
		}
	}
	if p.calledFrom == nil {
		p.calledFrom = map[string]calledFrom{}
	}
	p.calledFrom[deviceID] = calledFrom{address, now}
}

// Address is where the device's client sent its last call from, or without
// one has its socket open from, "" for neither. The client may be gone, or back
// from somewhere else, when the call engine asks.
func (p *Proxy) Address(deviceID string) string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if c, ok := p.calledFrom[deviceID]; ok {
		return c.address
	}
	if l := p.open[deviceID]; l != nil {
		return l.address
	}
	return ""
}

// forEmergencyOnly reports whether the socket is there for an emergency call
// alone now: the block may have come or gone since it opened.
func (p *Proxy) forEmergencyOnly(l *link) bool {
	p.mu.Lock()
	f := p.emergencyOnly
	p.mu.Unlock()
	return f != nil && l.address != "" && f(l.address)
}

// ringsInVain reports whether a message is a new call to a device at a blocked
// address that is not the emergency service calling back. The engine marks the
// call back on the INVITE, also for a device that placed no emergency call:
// another one of the same person.
func (p *Proxy) ringsInVain(ctx context.Context, deviceID string, msg []byte) bool {
	if method, inDialog, _ := sipRequest(msg); method != "INVITE" || inDialog || callsBack(msg) {
		return false
	}
	_, stays := p.staysForEmergency(ctx, deviceID)
	return !stays
}

// callsBack reports whether an INVITE of Asterisk has the engine's mark of a
// possible call back. Asterisk hands no header of the caller on.
func callsBack(msg []byte) bool {
	head, _, _ := strings.Cut(string(msg), "\r\n\r\n")
	name := strings.ToLower(engine.CallBackHeader)
	return strings.TrimSpace(headerOf(strings.Split(head, "\r\n")[1:], name, name)) != ""
}

// refusal is the answer with status to a request that is not passed on.
func refusal(msg []byte, status string) []byte {
	head, _, _ := strings.Cut(string(msg), "\r\n\r\n")
	var b strings.Builder
	b.WriteString("SIP/2.0 " + status + "\r\n")
	for _, line := range strings.Split(head, "\r\n")[1:] {
		name, value, _ := strings.Cut(line, ":")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "via", "v", "from", "f", "call-id", "i", "cseq":
			b.WriteString(line + "\r\n")
		case "to", "t":
			b.WriteString(line)
			if !hasTag(value) {
				b.WriteString(";tag=kept")
			}
			b.WriteString("\r\n")
		}
	}
	b.WriteString("Content-Length: 0\r\n\r\n")
	return []byte(b.String())
}
