package engine

import (
	"context"
	"slices"
	"sort"
)

// OfferWake keeps a sleeping device eligible to answer until its ring
// attempt ends. The callback reads a snapshot and never sends a push here.
// A device whose extension's status has push off is not woken (EXT-14).
func (c *Call) OfferWake(device Device) bool {
	if c.e.cfg.Wakeable == nil || device.ExtensionID != "" && device.ExtensionID == c.rec.From.ExtensionID || !c.e.cfg.Wakeable(device.ID) {
		return false
	}
	if c.pushOff(device.ExtensionID) {
		return false
	}
	if c.wakeDevices == nil {
		c.wakeDevices = make(map[string]Device)
	}
	delete(c.declinedWake, device.ID)
	c.wakeDevices[device.ID] = device
	c.wokenAt = c.e.now()
	return true
}

// pushOff reports whether the status of an extension keeps this call from
// its sleeping apps.
func (c *Call) pushOff(extensionID string) bool {
	return c.e.cfg.PushOff != nil && c.e.cfg.PushOff(extensionID) && !c.MayBeCallBack()
}

// KeptAsleep reports whether the extension has a sleeping phone app that
// the call would wake if its status had push on. A queue asks it for an
// agent none of whose devices rings: their mobile rings all the same.
func (c *Call) KeptAsleep(extensionID string) bool {
	if c.e.cfg.Wakeable == nil || extensionID == c.rec.From.ExtensionID || !c.pushOff(extensionID) {
		return false
	}
	ctx, cancel := c.e.command()
	devices, err := c.Directory().Devices(ctx, extensionID)
	cancel()
	return err == nil && slices.ContainsFunc(devices, func(d Device) bool { return c.e.cfg.Wakeable(d.ID) })
}

// OfferSilentWake offers a wake to a device that rings over SIP but has not
// been heard from lately, so a frozen phone app still gets the call (#868), and
// to one whose app is not back from the server's restart (kept.go).
func (c *Call) OfferSilentWake(device Device) bool {
	return (c.waitsForApp(device.ID) || c.e.cfg.Silent != nil && c.e.cfg.Silent(device.ID)) && c.OfferWake(device)
}

// DeclineWake ends wakes for extensionID after one of its devices declined the
// call, marking those devices declined so they stop without a missed call.
func (c *Call) DeclineWake(extensionID string) {
	if extensionID == "" || len(c.wakeDevices) == 0 {
		return
	}
	changed := false
	var stopped []string
	for id, dev := range c.wakeDevices {
		if dev.ExtensionID == extensionID {
			delete(c.wakeDevices, id)
			if c.declinedWake == nil {
				c.declinedWake = make(map[string]bool)
			}
			c.declinedWake[id] = true
			stopped = append(stopped, id)
			changed = true
		}
	}
	c.abortPendingAnswersFor(stopped, true)
	if changed {
		c.publish(LiveCallChanged)
	}
}

// EndWake removes these devices from this ring attempt.
func (c *Call) EndWake(ids []string) {
	changed := false
	for _, id := range ids {
		if _, ok := c.wakeDevices[id]; ok {
			delete(c.wakeDevices, id)
			changed = true
		}
	}
	c.abortPendingAnswersFor(ids, false)
	if changed {
		c.publish(LiveCallChanged)
	}
}

// wakesFor reports whether one of the extension's sleeping devices is
// offered the call now.
func (c *Call) wakesFor(extensionID string) bool {
	for _, dev := range c.wakeDevices {
		if dev.ExtensionID == extensionID {
			return true
		}
	}
	return false
}

func (c *Call) clearWake() {
	if len(c.wakeDevices) != 0 {
		clear(c.wakeDevices)
		c.publish(LiveCallChanged)
	}
}

func (c *Call) wakeSnapshot() []string {
	if len(c.wakeDevices) == 0 {
		return nil
	}
	ids := make([]string, 0, len(c.wakeDevices))
	for id := range c.wakeDevices {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// callsBackSnapshot are the sleeping devices the emergency service may be
// calling back on.
func (c *Call) callsBackSnapshot() []string {
	var ids []string
	for id, dev := range c.wakeDevices {
		if c.callBackMark(dev) != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func (c *Call) declinedWakeSnapshot() []string {
	if len(c.declinedWake) == 0 {
		return nil
	}
	ids := make([]string, 0, len(c.declinedWake))
	for id := range c.declinedWake {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// DeclineWakeOn stops offering callID to one woken device, which declined it
// on its call screen: the person's other devices keep ringing. When none of
// them rings any more, the person declined the call (DeclineRinging).
func (e *Engine) DeclineWakeOn(ctx context.Context, callID, deviceID string) error {
	return e.inLoop(ctx, func() error {
		c, ok := e.calls[callID]
		if !ok || c.ended {
			return ErrCallNotFound
		}
		return c.declineWakeOn(deviceID)
	})
}

func (c *Call) declineWakeOn(deviceID string) error {
	dev, ok := c.wakeDevices[deviceID]
	a := c.adding
	if ok && a != nil && a.extension == dev.ExtensionID {
		c.declineAddOn(a, deviceID)
		return nil
	}
	if !ok || !c.waiting() {
		return ErrNotWaiting
	}
	delete(c.wakeDevices, deviceID)
	if c.declinedWake == nil {
		c.declinedWake = make(map[string]bool)
	}
	c.declinedWake[deviceID] = true
	c.abortPendingAnswersFor([]string{deviceID}, true)
	for _, other := range c.wakeDevices {
		if other.ExtensionID == dev.ExtensionID {
			c.publish(LiveCallChanged)
			return nil
		}
	}
	for _, l := range c.legs {
		if !l.Gone && l.Role == RoleCallee && l.State != LegUp && l.Device.ExtensionID == dev.ExtensionID {
			c.publish(LiveCallChanged)
			return nil
		}
	}
	if err := c.declineRinging(dev.ExtensionID); err != nil {
		c.publish(LiveCallChanged)
	}
	return nil
}
