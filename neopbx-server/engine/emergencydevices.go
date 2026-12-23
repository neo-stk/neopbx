package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// A person on an emergency call keeps it when their device is taken away
// meanwhile: its extension goes to somebody else, or the device is removed
// or switched off (#2840). The engine remembers which devices were on an
// emergency call for emergencyCallBackWindow. The web caller's socket and
// Asterisk's configuration keep such a device until then, a call that may be
// the emergency service calling back rings it, and it can dial an emergency
// number again and nothing else.

// emergencyDevice is a device that was on an emergency call, and when it
// was last on it.
type emergencyDevice struct {
	dev Device
	at  time.Time
}

// recent reports whether the emergency service may still call back.
func (d emergencyDevice) recent(now time.Time) bool { return now.Sub(d.at) <= emergencyCallBackWindow }

// EmergencyDevice says why a device has to stay: it is on an emergency call
// or on a call that may be the emergency service calling back (OnCall), or
// the emergency service may still call back until Until.
type EmergencyDevice struct {
	OnCall bool
	Until  time.Time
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
		if known, ok := c.e.emergencyDevices[l.Device.ID]; ok && known.at.After(at) {
			continue
		}
		if c.e.emergencyDevices == nil {
			c.e.emergencyDevices = map[string]emergencyDevice{}
		}
		c.e.emergencyDevices[l.Device.ID] = emergencyDevice{dev: l.Device, at: at}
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
	out := map[string]EmergencyDevice{}
	err := e.inLoop(ctx, func() error {
		now := e.now()
		e.pruneEmergencyDevices(now)
		for id, d := range e.emergencyDevices {
			if d.recent(now) {
				out[id] = EmergencyDevice{Until: d.at.Add(emergencyCallBackWindow)}
			}
		}
		for _, c := range e.calls {
			if c.ended {
				continue
			}
			for _, l := range c.legs {
				if l.Gone || !talks(l) {
					continue
				}
				_, was := e.emergencyDevices[l.Device.ID]
				if c.rec.Emergency || was && c.MayBeCallBack() {
					out[l.Device.ID] = EmergencyDevice{OnCall: true, Until: now.Add(emergencyCallBackWindow)}
				}
			}
		}
		return nil
	})
	return out, err
}

// DevicesToRing lists the devices a call to the extension rings: the
// extension's, and for a call that may be the emergency service calling back
// also those that made the emergency call from it and were taken away since.
func (c *Call) DevicesToRing(ctx context.Context, extensionID string) ([]Device, error) {
	devices, err := c.Directory().Devices(ctx, extensionID)
	if err != nil || len(c.e.emergencyDevices) == 0 || !c.MayBeCallBack() {
		return devices, err
	}
	now := c.e.now()
	var away []Device
	for _, d := range c.e.emergencyDevices {
		if d.dev.ExtensionID != extensionID || !d.recent(now) {
			continue
		}
		if _, err := c.Directory().DeviceByResource(ctx, d.dev.Resource()); errors.Is(err, ErrUnknown) {
			away = append(away, d.dev)
		}
	}
	slices.SortFunc(away, func(a, b Device) int { return strings.Compare(a.ID, b.ID) })
	return append(slices.Clone(devices), away...), nil
}

// emergencyOnly is a device that was taken away after its emergency call: it
// may call emergency numbers and nothing else. ok is false for any other
// endpoint the directory does not know.
func (e *Engine) emergencyOnly(resource string) (Device, bool) {
	now := e.now()
	for _, d := range e.emergencyDevices {
		if d.dev.Resource() == resource && d.recent(now) {
			dev := d.dev
			dev.Only = onlyEmergency
			return dev, true
		}
	}
	return Device{}, false
}

// onlyEmergency is a kind no destination has (Device.Only).
const onlyEmergency DestinationKind = "none"
