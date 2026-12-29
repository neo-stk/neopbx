package engine

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// The apps the SIP keeper kept while the server restarted (#3247). Their
// connection to Asterisk is there, but nobody reads it until the app is back.
// When Asterisk's check, once a minute, falls into that time, Asterisk calls
// the app unreachable and refuses to dial it. So a dial to such an app waits
// until Asterisk reaches it again, which the server has it check as soon as the
// app is back (package pbx, DeviceBack), or until the keeper gives it up.
//
// The caller hears ringing meanwhile and the ring time runs on, unlike with a
// device that moves to another keeper, which is there again after a moment. An
// emergency call's dial never waits.

// backWait is the longest an app that is back waits for its check: as long as
// the SIP keeper holds a connection. Hundreds of apps take seconds.
const backWait = 30 * time.Second

// keptDevice is an app the keeper kept; tm ends its wait.
type keptDevice struct {
	tm *timer
	// back: the app has its socket again, and Asterisk is asked about it
	back bool
}

// KeepDevices tells the engine which devices the SIP keeper holds without their
// app, and for how long. It is called as the server starts, before the
// connection to Asterisk comes up, and returns once the engine knows them, so the
// first call finds them.
func (e *Engine) KeepDevices(ctx context.Context, kept map[string]time.Duration) error {
	return e.inLoop(ctx, func() error {
		if e.kept == nil {
			e.kept = map[string]*keptDevice{}
		}
		for id, d := range kept {
			if e.kept[id] == nil { // else its app is back already
				e.kept[id] = &keptDevice{tm: e.after(d, func() { e.endKept(id) })}
			}
		}
		return nil
	})
}

// DeviceBack says that a device's app has its socket again. Asterisk is asked to
// check it next (DeviceChecked). An app the keeper did not name, since it was
// back before the server asked, is waited for from now on when Asterisk refuses
// to dial it.
func (e *Engine) DeviceBack(deviceID string) {
	e.post(func() {
		if e.kept[deviceID] != nil || !e.refused(Device{ID: deviceID}.Resource()) {
			return
		}
		if e.kept == nil {
			e.kept = map[string]*keptDevice{}
		}
		e.kept[deviceID] = &keptDevice{tm: e.after(backWait, func() { e.endKept(deviceID) })}
	})
}

// DeviceChecked says that Asterisk is asked about an app that is back, or knows
// that it is there: a dial that waits goes out with the answer, at most after
// MoveWait.
func (e *Engine) DeviceChecked(deviceID string) {
	e.post(func() {
		k := e.kept[deviceID]
		if k == nil || k.back {
			return
		}
		k.back = true
		e.cancel(k.tm)
		k.tm = e.after(MoveWait, func() { e.endKept(deviceID) })
		e.keptReached(deviceID)
	})
}

// endKept: the wait for a kept app is over; its dials go out, or end as
// unavailable while Asterisk still refuses to dial it.
func (e *Engine) endKept(deviceID string) {
	if k := e.kept[deviceID]; k != nil {
		e.cancel(k.tm)
		delete(e.kept, deviceID)
	}
	e.releaseWaits(deviceID)
	e.saveDirty()
}

// keptReached lets the dials to a kept app go once Asterisk dials it again.
func (e *Engine) keptReached(deviceID string) {
	if !e.refused(Device{ID: deviceID}.Resource()) {
		e.releaseKept(deviceID)
	}
}

// releaseKept lets the dials to a kept app go: Asterisk dials it.
func (e *Engine) releaseKept(deviceID string) {
	k := e.kept[deviceID]
	if k == nil {
		return
	}
	if k.back {
		e.endKept(deviceID)
		return
	}
	if e.keeperMoves[deviceID] == nil {
		e.releaseWaits(deviceID)
		e.saveDirty()
	}
}

// allKeptReached is keptReached for every kept app, after Asterisk's list of
// contacts came or failed. One that failed names the devices that are online.
func (e *Engine) allKeptReached(ev asterisk.ContactsListed) {
	online := map[string]bool{}
	if ev.Failed {
		for _, c := range ev.Contacts {
			online[c.Resource] = true
		}
	}
	for id := range e.kept {
		if res := (Device{ID: id}).Resource(); online[res] && !e.contacts.Refused(res) {
			e.releaseKept(id)
		} else {
			e.keptReached(id)
		}
	}
}

// refused reports whether Asterisk refuses to dial a device, or may: its list of
// contacts is not there yet, or failed and no event told of the device since (#3377).
func (e *Engine) refused(resource string) bool {
	return e.contacts.Refused(resource) || e.cfg.ListsContacts && (!e.contacts.Listed() || e.contacts.Unsure(resource))
}

// deferIfKept keeps a dial to an app that is not back from the server's restart
// while Asterisk refuses to dial it.
func (e *Engine) deferIfKept(c *Call, l *Leg, dev Device, req asterisk.OriginateRequest) bool {
	if e.kept[dev.ID] == nil {
		return false
	}
	// Asked again: a group asks for all its devices before it dials the first
	if known, on := endpointState(c, dev); !known || on || !e.refused(dev.Resource()) {
		return false
	}
	e.offlineChecked = ""
	l.unmade = true
	if e.keeperWaits == nil {
		e.keeperWaits = map[string][]deferredDial{}
	}
	e.keeperWaits[dev.ID] = append(e.keeperWaits[dev.ID], deferredDial{c: c, l: l, req: req, kept: true})
	c.Logger().Info("the app is not back from the server's restart; its dial waits for it", "device", dev.ID)
	return true
}

// WaitsForApps reports whether nothing of the ringer rings: each of its legs
// waits for an app that is not back from the server's restart.
func (r *Ringer) WaitsForApps(c *Call) bool {
	waits := false
	for _, l := range r.Legs {
		if l.Gone {
			continue
		}
		if !l.unmade || !c.waitsForApp(l.Device.ID) {
			return false
		}
		waits = true
	}
	return waits
}

// waitsForApp reports whether the call has a dial that waits for a kept app.
func (c *Call) waitsForApp(deviceID string) bool {
	for _, d := range c.e.keeperWaits[deviceID] {
		if d.kept && d.c == c && !d.l.Gone {
			return true
		}
	}
	return false
}
