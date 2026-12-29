package engine

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
)

// A person on an emergency call keeps it when their device is taken away
// meanwhile: its extension goes to somebody else, or the device is removed
// or switched off (#2840). The engine remembers which devices were on an
// emergency call for EmergencyCallBackWindow. The web caller's socket and
// Asterisk's configuration keep such a device until then, a call that may be
// the emergency service calling back rings it, and it can dial an emergency
// number again and nothing else. A server that starts within the hour gets
// the same memory back (EmergencyMemory, #2854).

// emergencyDevice is a device that was on an emergency call: when its part of
// it began, when it was last on it, the number the call showed, and the number
// of its extension then.
type emergencyDevice struct {
	dev   Device
	began time.Time
	at    time.Time
	shown string
	// extension is the number people know the extension by
	extension string
}

// recent reports whether the emergency service may still call back.
func (d emergencyDevice) recent(now time.Time) bool { return now.Sub(d.at) <= EmergencyCallBackWindow }

// EmergencyDevice says why a device has to stay: it is on an emergency call
// or on a call that may be the emergency service calling back (OnCall), or
// the emergency service may still call back until Until.
type EmergencyDevice struct {
	OnCall bool
	// SIPCalls are the SIP Call-IDs of the calls OnCall counts, nil when one
	// of them is not known: Asterisk is asked for that of a call the device
	// placed, not for one it answered.
	SIPCalls []string
	Until    time.Time
	// Owner is whose client may open the device's socket after it was
	// removed (pbx.Service.EmergencyDevices); the engine leaves it empty.
	Owner string
}

// EmergencyMemory is a device the engine remembers from an emergency call,
// as a start gets it back (RecallEmergencies): Device as it was then, when
// its part of the call began and when it was last on it. OnEmergency says it
// is on the emergency call now, OnCallBack on a call that may be the
// emergency service calling back.
type EmergencyMemory struct {
	Device      Device
	Began       time.Time
	At          time.Time
	OnEmergency bool
	OnCallBack  bool
	// Shown is the number the emergency call showed, which is called back
	Shown string `json:",omitempty"`
	// Extension is the number of the device's extension at the time
	Extension string `json:",omitempty"`
}

const (
	// emergencyCallAtMost is the longest emergency call a start still
	// counts as up: one that runs longer is not looked for in the journal
	// either (EmergencyHistory).
	emergencyCallAtMost = 24 * time.Hour
	// callBackTakeover is how long after a start a device stays whose call
	// back ran past the hour when the server stopped: until the engine took
	// the call over.
	callBackTakeover = 2 * time.Minute
)

// EmergencyMemory lists what the engine remembers, by the device's id.
func (e *Engine) EmergencyMemory(ctx context.Context) ([]EmergencyMemory, error) {
	// The list comes back through the loop's answer: a caller that stops
	// waiting must not read what the loop is still writing.
	out, err := inLoop(ctx, e, func() ([]EmergencyMemory, error) {
		var out []EmergencyMemory
		now := e.now()
		e.pruneEmergencyDevices(now)
		for id, d := range e.emergencyDevices {
			m := EmergencyMemory{Device: d.dev, Began: d.began, At: d.at, Shown: d.shown, Extension: d.extension}
			for _, c := range e.calls {
				if c.ended || !slices.ContainsFunc(c.legs, func(l *Leg) bool { return !l.Gone && l.Device.ID == id && talks(l) }) {
					continue
				}
				m.OnEmergency = m.OnEmergency || c.rec.Emergency
				m.OnCallBack = m.OnCallBack || c.MayBeCallBack()
			}
			if m.OnEmergency || m.OnCallBack || d.recent(now) {
				out = append(out, m)
			}
		}
		return out, nil
	})
	slices.SortFunc(out, func(a, b EmergencyMemory) int { return strings.Compare(a.Device.ID, b.Device.ID) })
	return out, err
}

// RecallEmergencies gives the engine what an earlier one remembered. It is
// called before Run and returns the devices that still count. One that was on
// its emergency call when the server stopped counts as on it until now, as
// the call does in the journal (readJournal).
func (e *Engine) RecallEmergencies(list []EmergencyMemory) []EmergencyMemory {
	now := e.now()
	var out []EmergencyMemory
	for _, m := range list {
		if m.At.After(now) {
			// The clock went back: no hour is longer than an hour
			m.At = now
		}
		switch {
		case m.OnEmergency && now.Sub(m.At) <= emergencyCallAtMost:
			m.At = now
		case m.OnCallBack && now.Sub(m.At) <= emergencyCallAtMost:
			if until := now.Add(callBackTakeover - EmergencyCallBackWindow); until.After(m.At) {
				m.At = until
			}
		}
		d := emergencyDevice{dev: m.Device, began: m.Began, at: m.At, shown: m.Shown, extension: m.Extension}
		if m.Device.ID == "" || !d.recent(now) {
			continue
		}
		if e.emergencyDevices == nil {
			e.emergencyDevices = map[string]emergencyDevice{}
		}
		e.emergencyDevices[m.Device.ID] = d
		out = append(out, m)
	}
	return out
}

// deviceOf is the device behind an endpoint for a call taken over at the
// start: one of the directory, or one that was taken away and stays for an
// emergency call.
func (e *Engine) deviceOf(ctx context.Context, resource string) (Device, error) {
	dev, err := e.cfg.Directory.DeviceByResource(ctx, resource)
	if errors.Is(err, ErrUnknown) {
		if d, ok := e.emergencyDevices[strings.TrimPrefix(resource, EndpointPrefix)]; ok {
			return d.dev, nil
		}
	}
	return dev, err
}

// noteEmergencyDevices remembers the devices that talk, or talked, in an
// emergency call.
func (c *Call) noteEmergencyDevices() {
	now := c.e.now()
	c.e.pruneEmergencyDevices(now)
	for _, l := range c.legs {
		if !talks(l) {
			continue
		}
		at := now
		if l.Gone && !l.EndedAt.IsZero() {
			at = l.EndedAt
		}
		known, ok := c.e.emergencyDevices[l.Device.ID]
		if ok && known.at.After(at) {
			continue
		}
		note := emergencyDevice{dev: l.Device, began: l.began(), at: at, shown: cmp.Or(c.rec.CallerIDPresented, known.shown),
			extension: cmp.Or(known.extension, c.partyOf(l).Extension)}
		if ok && l.Device.Only == onlyEmergency {
			// Taken away already: it stays the device it was
			note.dev, note.began = known.dev, known.began
		}
		if c.e.emergencyDevices == nil {
			c.e.emergencyDevices = map[string]emergencyDevice{}
		}
		c.e.emergencyDevices[l.Device.ID] = note
		c.e.emergencyNoted()
	}
}

// emergencyNoted says that the memory of emergency calls changed.
func (e *Engine) emergencyNoted() {
	if e.cfg.EmergencyNoted != nil {
		e.cfg.EmergencyNoted()
	}
}

// talks reports whether the leg is a device that called or was answered, not
// one that only rang.
func talks(l *Leg) bool {
	return l.Device.ID != "" && (l.Role == RoleCaller || !l.AnsweredAt.IsZero())
}

// pruneEmergencyDevices forgets the devices whose hour is over, but none in
// the middle of a call: it may be the call back.
func (e *Engine) pruneEmergencyDevices(now time.Time) {
	for id, d := range e.emergencyDevices {
		if !d.recent(now) && !e.deviceInCall(id) {
			delete(e.emergencyDevices, id)
		}
	}
}

// EmergencyDevices lists the devices that have to stay for an emergency
// call, by id.
func (e *Engine) EmergencyDevices(ctx context.Context) (map[string]EmergencyDevice, error) {
	return inLoop(ctx, e, func() (map[string]EmergencyDevice, error) {
		out := map[string]EmergencyDevice{}
		now := e.now()
		e.pruneEmergencyDevices(now)
		for id, d := range e.emergencyDevices {
			if d.recent(now) {
				out[id] = EmergencyDevice{Until: d.at.Add(EmergencyCallBackWindow)}
			}
		}
		unknown := map[string]bool{}
		for _, c := range e.calls {
			if c.ended {
				continue
			}
			for _, l := range c.legs {
				if l.Gone || !talks(l) {
					continue
				}
				id := l.Device.ID
				if !c.rec.Emergency && !(c.calledForHelp(id) && c.MayBeCallBack()) {
					continue
				}
				d := EmergencyDevice{OnCall: true, Until: now.Add(EmergencyCallBackWindow)}
				if unknown[id] = unknown[id] || l.SIPCallID == ""; !unknown[id] {
					d.SIPCalls = append(out[id].SIPCalls, l.SIPCallID)
				}
				out[id] = d
			}
		}
		return out, nil
	})
}

// WakesKept reports whether a call wakes the device now that was taken away
// after its emergency call: its app may then sign in again to take it.
func (e *Engine) WakesKept(ctx context.Context, deviceID string) (bool, error) {
	return inLoop(ctx, e, func() (bool, error) {
		for _, c := range e.calls {
			if dev, ok := c.wakeDevices[deviceID]; ok && !c.ended && dev.Only == onlyEmergency {
				return true, nil
			}
		}
		return false, nil
	})
}

// DevicesToRing lists the devices a call to the extension rings: the
// extension's, and for a call that may be the emergency service calling back
// also those of the people who made an emergency call from it: a device that
// was taken away since, and every device they have now at another extension.
// A device the call rings already is left out.
func (c *Call) DevicesToRing(ctx context.Context, extensionID string) ([]Device, error) {
	return c.devicesToRing(ctx, extensionID, true)
}

// CallBackDevices are the devices of DevicesToRing that are not the
// extension's: those of the people who made an emergency call from it. They
// ring for the emergency service calling back also while whoever has the
// extension now is on an emergency call of their own and is left alone
// (#2882).
func (c *Call) CallBackDevices(ctx context.Context, extensionID string) ([]Device, error) {
	all, err := c.devicesToRing(ctx, extensionID, true)
	return slices.DeleteFunc(all, func(d Device) bool { return c.calledBackAt[d.ID] != extensionID }), err
}

func (c *Call) devicesToRing(ctx context.Context, extensionID string, elsewhere bool) ([]Device, error) {
	devices, err := c.Directory().Devices(ctx, extensionID)
	if err != nil || len(c.e.emergencyDevices) == 0 || !c.MayBeCallBack() {
		return devices, err
	}
	now := c.e.now()
	out := slices.DeleteFunc(slices.Clone(devices), func(d Device) bool { return c.ringsDevice(d.ID) })
	var more []Device
	add := func(d Device) {
		same := func(x Device) bool { return x.ID == d.ID }
		if !c.ringsDevice(d.ID) && !c.e.deviceInEmergencyCall(d.ID) && !slices.ContainsFunc(out, same) && !slices.ContainsFunc(more, same) {
			more = append(more, d)
		}
	}
	for _, d := range c.e.emergencyDevices {
		if d.dev.ExtensionID != extensionID || !d.recent(now) {
			continue
		}
		if _, err := c.Directory().DeviceByResource(ctx, d.dev.Resource()); errors.Is(err, ErrUnknown) {
			add(c.e.takenAway(d))
		}
		if !elsewhere || c.e.cfg.HasNow == nil {
			continue
		}
		for _, id := range c.e.cfg.HasNow(extensionID, d.began) {
			if id == extensionID || c.ExtensionInEmergencyCall(id) {
				continue
			}
			theirs, err := c.Directory().Devices(ctx, id)
			if err != nil {
				c.Logger().Error("could not list the devices a person has now for the call back", "extension", id, "err", err)
				continue
			}
			for _, t := range theirs {
				add(t)
				if c.calledFor == nil {
					c.calledFor = map[string]string{}
				}
				c.calledFor[id] = d.extension
			}
		}
	}
	slices.SortFunc(more, func(a, b Device) int { return strings.Compare(a.ID, b.ID) })
	for _, d := range more {
		if c.calledBackAt == nil {
			c.calledBackAt = map[string]string{}
		}
		c.calledBackAt[d.ID] = extensionID
	}
	return append(out, more...), nil
}

// calledForHelpAt reports whether the call may be the emergency service
// calling back somebody who called from the extension. When that was deleted
// or switched off since, the call rings what the person has (devicesToRing)
// all the same (Destinations.Application, #2870).
func (c *Call) calledForHelpAt(extensionID string) bool {
	if c == nil || c.e == nil || len(c.e.emergencyDevices) == 0 || !c.MayBeCallBack() {
		return false
	}
	now := c.e.now()
	for _, d := range c.e.emergencyDevices {
		if d.dev.ExtensionID == extensionID && d.recent(now) {
			return true
		}
	}
	return false
}

// calledForHelp reports whether the device made an emergency call and the hour
// the emergency service may call it back in was still open when this call began.
// The memory holds a device longer than that (pruneEmergencyDevices).
func (c *Call) calledForHelp(deviceID string) bool {
	d, ok := c.e.emergencyDevices[deviceID]
	return ok && d.recent(c.rec.StartedAt)
}

// callBackMark says in CallBackHeader that the call may be the emergency service
// calling back the person of a device it rings: the device placed the emergency
// call, somebody did from its extension, or it rings because its person did so
// elsewhere (devicesToRing). "" for any other call.
func (c *Call) callBackMark(dev Device) string {
	if c.calledForHelp(dev.ID) && c.MayBeCallBack() {
		return CallBackStays
	}
	if _, elsewhere := c.calledBackAt[dev.ID]; c.calledForHelpAt(dev.ExtensionID) || elsewhere && c.MayBeCallBack() {
		return CallBackRings
	}
	return ""
}

// goneExtensionOf is the extension that is no longer there and made an
// emergency call that showed the number, "" for none: a number of its own
// leads nowhere since (#2870).
func (c *Call) goneExtensionOf(number string) string {
	if number == "" || !c.MayBeCallBack() {
		return ""
	}
	ctx, cancel := c.e.command()
	defer cancel()
	now, last := c.e.now(), emergencyDevice{}
	for _, d := range c.e.emergencyDevices {
		if d.shown != number || !d.recent(now) || !d.at.After(last.at) {
			continue
		}
		if _, err := c.Directory().Extension(ctx, d.dev.ExtensionID); errors.Is(err, ErrUnknown) {
			last = d
		}
	}
	return last.dev.ExtensionID
}

// deviceInEmergencyCall reports whether the device is on an emergency call.
func (e *Engine) deviceInEmergencyCall(id string) bool {
	for _, c := range e.calls {
		if !c.ended && c.rec.Emergency && slices.ContainsFunc(c.legs, func(l *Leg) bool { return !l.Gone && l.Device.ID == id }) {
			return true
		}
	}
	return false
}

// ringsDevice reports whether the call rings the device now.
func (c *Call) ringsDevice(id string) bool {
	return slices.ContainsFunc(c.legs, func(l *Leg) bool { return ringingLeg(l) && l.Device.ID == id })
}

// ringsSomebodyElse reports whether a possible call back of the emergency
// service rings devices that are not the extension's.
func (c *Call) ringsSomebodyElse(extensionID string) bool {
	return slices.ContainsFunc(c.legs, func(l *Leg) bool {
		return ringingLeg(l) && l.Device.ExtensionID != extensionID && c.calledBackAt[l.Device.ID] != ""
	}) || slices.ContainsFunc(slices.Collect(maps.Values(c.wakeDevices)), func(d Device) bool {
		return d.ExtensionID != extensionID && c.calledBackAt[d.ID] != ""
	})
}

// DeclinedOn settles a decline on one device of a ring: it speaks for the
// other devices of the same extension, which stop ringing (DeclineElsewhere),
// and not for those of somebody else a possible call back of the emergency
// service rings as well. rest says that such ones are left.
func (c *Call) DeclinedOn(leg *Leg, ringing []*Leg) (rest bool) {
	id := leg.Device.ExtensionID
	var same []*Leg
	for _, l := range ringing {
		switch {
		case l.Device.ExtensionID == id:
			same = append(same, l)
		case !l.Gone:
			rest = true
		}
	}
	for _, d := range c.wakeDevices {
		if d.ExtensionID != id && c.calledBackAt[d.ID] != "" {
			rest = true
		}
	}
	c.DeclineWake(id)
	DeclineElsewhere(c, same)
	return rest
}

// emergencyOnly is a device that was taken away after its emergency call: it
// may call emergency numbers and nothing else, with the emergency line and
// caller ID of extension. ok is false for any other endpoint the directory
// does not know.
func (e *Engine) emergencyOnly(resource string) (dev Device, extension string, ok bool) {
	now := e.now()
	for _, d := range e.emergencyDevices {
		if d.dev.Resource() == resource && d.recent(now) {
			return e.takenAway(d), d.dev.ExtensionID, true
		}
	}
	return Device{}, "", false
}

// takenAway is the device as its calls carry it now. Once its extension is
// somebody else's, its calls are of no extension: the new holder neither sees
// them as their own nor ends or takes them.
func (e *Engine) takenAway(d emergencyDevice) Device {
	dev := d.dev
	dev.Only = onlyEmergency
	ctx, cancel := e.command()
	defer cancel()
	if x, err := e.cfg.Directory.Extension(ctx, dev.ExtensionID); err != nil || x.HandedAt.After(d.began) {
		dev.ExtensionID = ""
	}
	return dev
}

// asItIsNow is the device of a leg with what it may do now: one that was
// taken away since its call began, or whose person's account is disabled, hands
// that call to emergency numbers alone.
func (e *Engine) asItIsNow(dev Device) Device {
	ctx, cancel := e.command()
	defer cancel()
	if _, err := e.cfg.Directory.DeviceByResource(ctx, dev.Resource()); errors.Is(err, ErrUnknown) {
		dev.Only = onlyEmergency
	}
	if x, err := e.cfg.Directory.Extension(ctx, dev.ExtensionID); err == nil && x.EmergencyOnly {
		dev.Only = onlyEmergency
	}
	return dev
}

// onlyEmergency is a kind no destination has (Device.Only).
const onlyEmergency DestinationKind = "none"
