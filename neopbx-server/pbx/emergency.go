package pbx

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// emergencyRecheck is how often the service applies again while a device that
// left the model stays for an emergency call, so it leaves once nothing holds
// it. An apply that changes nothing writes and reloads nothing.
const emergencyRecheck = time.Minute

// keepEmergencyDevices leaves a device that is on an emergency call, or that
// the emergency service may still call back, in Asterisk's configuration
// after it left the model: it was removed or switched off, or its extension
// went to somebody else (#2840). The device keeps its registration, so the
// call back reaches it; the engine lets it call emergency numbers only. It
// leaves with the first apply after nothing holds it any more. A server
// that starts knows the ones of the server before it (recallEmergencies). It returns the
// devices the model has now, which count once the files are written.
func (s *Service) keepEmergencyDevices(ctx context.Context, m *Model) map[string]astconf.Device {
	have := make(map[string]bool, len(m.Asterisk.Devices))
	for _, d := range m.Asterisk.Devices {
		have[d.ID] = true
	}
	var gone []astconf.Device
	for id, d := range s.lastDevices {
		if !have[id] {
			gone = append(gone, d)
		}
	}
	slices.SortFunc(gone, func(a, b astconf.Device) int { return strings.Compare(a.ID, b.ID) })
	m.Asterisk.Devices = slices.Clone(m.Asterisk.Devices)
	kept := map[string]bool{}
	if len(gone) > 0 {
		ectx, cancel := context.WithTimeout(ctx, 3*time.Second)
		stay, err := s.eng.EmergencyDevices(ectx)
		cancel()
		if err != nil {
			// As a socket: stays until the engine can say
			logging.Logf("pbx", "WARN: the call engine could not say which devices are on an emergency call, so %d that left stay in Asterisk for now: %v", len(gone), err)
		}
		for _, d := range gone {
			if _, ok := stay[d.ID]; !ok && err == nil {
				continue
			}
			kept[d.ID] = true
			m.Asterisk.Devices = append(m.Asterisk.Devices, onlyWhatIsThere(d, m.Asterisk))
			if !s.keptDevices[d.ID] {
				logging.Logf("pbx", "Device %s left the phone system, but stays in Asterisk for an emergency call", d.ID)
			}
		}
	}
	s.keptDevices = kept
	s.cmu.Lock()
	s.keptRetry = time.Time{}
	if len(kept) > 0 {
		s.keptRetry = s.clock.Now().Add(emergencyRecheck)
	}
	s.cmu.Unlock()
	written := make(map[string]astconf.Device, len(m.Asterisk.Devices))
	for _, d := range m.Asterisk.Devices {
		written[d.ID] = d
	}
	return written
}

// onlyWhatIsThere drops what the device names and the configuration no
// longer has.
func onlyWhatIsThere(d astconf.Device, c astconf.Config) astconf.Device {
	d.EmergencyRoute = slices.DeleteFunc(slices.Clone(d.EmergencyRoute), func(h astconf.EmergencyHop) bool {
		return !slices.ContainsFunc(c.Trunks, func(t astconf.Trunk) bool { return t.ID == h.TrunkID && (!h.Second || t.Second != nil) })
	})
	if !slices.ContainsFunc(c.MusicOnHold, func(m astconf.MusicOnHoldClass) bool { return m.Name == d.MusicOnHold }) {
		d.MusicOnHold = ""
	}
	// The state of other phones and the extension's messages are not its any
	// more
	d.WatchesNobody, d.SubscribeScope, d.Mailbox = true, "", ""
	return d
}
