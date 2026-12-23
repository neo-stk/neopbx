package pbx

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// What the server remembers of the devices that were on an emergency call
// survives a restart (#2854): the first configuration a started server writes
// would otherwise take a device away that was removed within the hour of the
// call back. The memory is in the database (KeptDevices), so a standby that
// takes over has it as well, and it is gone once the hour is over.

// KeptDevice is a device that was on an emergency call, with what it needs to
// stay reachable after it was removed.
type KeptDevice struct {
	Memory engine.EmergencyMemory
	// Asterisk is its endpoint, with its SIP password; nil before the
	// first apply that has it.
	Asterisk *astconf.Device `json:",omitempty"`
	EmergencyDetails
}

// EmergencyDetails is what other parts add to a device on an emergency call.
type EmergencyDetails struct {
	// Owner is the sign-in whose client opened the device's socket
	// (sipws.Proxy.Owner).
	Owner string `json:",omitempty"`
	// Push is the push registration of its phone app
	// (mobilepush.Service.KeptFor), nil when nobody knows any more.
	Push json.RawMessage `json:",omitempty"`
}

// KeptDevices keeps the devices of emergency calls over a restart. An empty
// list leaves nothing behind.
type KeptDevices interface {
	LoadKeptDevices(ctx context.Context) ([]KeptDevice, error)
	SaveKeptDevices(ctx context.Context, list []KeptDevice) error
}

// emergencyMemory is the service's side of KeptDevices.
type emergencyMemory struct {
	noted chan struct{}

	mu sync.Mutex
	// endpoints are the devices of the last configuration, by id
	endpoints map[string]astconf.Device
	details   func(ctx context.Context, deviceID string) EmergencyDetails
	kept      map[string]KeptDevice
	// saved is what the store has
	saved string
}

const (
	loadKeptTimeout = 10 * time.Second
	saveKeptTimeout = 10 * time.Second
)

// SetEmergencyDetails sets who knows the details of a device on an emergency
// call. An empty detail leaves the one known before.
func (s *Service) SetEmergencyDetails(f func(ctx context.Context, deviceID string) EmergencyDetails) {
	if s == nil {
		return
	}
	s.memory.mu.Lock()
	s.memory.details = f
	s.memory.mu.Unlock()
	s.noteEmergency()
}

// noteEmergency asks for a look at the memory. It never blocks.
func (s *Service) noteEmergency() {
	select {
	case s.memory.noted <- struct{}{}:
	default:
	}
}

// recallEmergencies gives the engine and the first apply the devices of the
// emergency calls from before the start.
func (s *Service) recallEmergencies(ctx context.Context) {
	if s.o.KeptDevices == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, loadKeptTimeout)
	defer cancel()
	list, err := s.o.KeptDevices.LoadKeptDevices(ctx)
	if err != nil {
		logging.Logf("pbx", "ERROR: could not read which devices stay for an emergency call back: %v", err)
		// Credentials nobody can read back must not stay for good
		s.memory.mu.Lock()
		s.memory.saved = "not read"
		s.memory.mu.Unlock()
		s.noteEmergency()
		return
	}
	if len(list) == 0 {
		return
	}
	s.memory.mu.Lock()
	defer s.memory.mu.Unlock()
	// What the store has now is not what the engine remembers after an hour
	// off: the first look writes it again
	s.memory.saved = "before the start"
	s.memory.kept, s.lastDevices = map[string]KeptDevice{}, map[string]astconf.Device{}
	memories := make([]engine.EmergencyMemory, 0, len(list))
	for _, k := range list {
		s.memory.kept[k.Memory.Device.ID] = k
		memories = append(memories, k.Memory)
	}
	for _, m := range s.eng.RecallEmergencies(memories) {
		if k := s.memory.kept[m.Device.ID]; k.Asterisk != nil {
			s.lastDevices[m.Device.ID] = *k.Asterisk
		}
	}
	s.memory.endpoints = s.lastDevices
	s.noteEmergency()
}

// rememberEmergencies writes the memory after each change, and once a minute
// while there is any, so it goes with the end of the hour.
func (s *Service) rememberEmergencies(ctx context.Context) {
	for {
		s.memory.mu.Lock()
		wait := s.memory.saved != ""
		s.memory.mu.Unlock()
		var again <-chan time.Time
		stop := func() bool { return true }
		if wait {
			t := s.clock.NewTimer(emergencyRecheck)
			again, stop = t.C(), t.Stop
		}
		select {
		case <-ctx.Done():
			stop()
			return
		case <-s.memory.noted:
			stop()
		case <-again:
		}
		if err := s.saveEmergencies(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("pbx", "ERROR: could not keep which devices stay for an emergency call back over a restart: %v", err)
			s.memory.mu.Lock()
			s.memory.saved = "not saved"
			s.memory.mu.Unlock()
		}
	}
}

func (s *Service) saveEmergencies(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, saveKeptTimeout)
	defer cancel()
	memories, err := s.eng.EmergencyMemory(ctx)
	if err != nil {
		return err
	}
	s.memory.mu.Lock()
	endpoints, details, before := s.memory.endpoints, s.memory.details, s.memory.kept
	s.memory.mu.Unlock()
	kept := make(map[string]KeptDevice, len(memories))
	list := make([]KeptDevice, 0, len(memories))
	for _, m := range memories {
		k := before[m.Device.ID]
		k.Memory = m
		if d, ok := endpoints[m.Device.ID]; ok {
			k.Asterisk = &d
		}
		if details != nil {
			d := details(ctx, m.Device.ID)
			if d.Owner != "" {
				k.Owner = d.Owner
			}
			if d.Push != nil {
				k.Push = d.Push
			}
		}
		kept[m.Device.ID] = k
		list = append(list, k)
	}
	slices.SortFunc(list, func(a, b KeptDevice) int { return strings.Compare(a.Memory.Device.ID, b.Memory.Device.ID) })
	text := ""
	if len(list) > 0 {
		b, err := json.Marshal(list)
		if err != nil {
			return err
		}
		text = string(b)
	}
	s.memory.mu.Lock()
	s.memory.kept = kept
	same := s.memory.saved == text
	s.memory.mu.Unlock()
	if same || s.o.KeptDevices == nil {
		return nil
	}
	if err := s.o.KeptDevices.SaveKeptDevices(ctx, list); err != nil {
		return err
	}
	s.memory.mu.Lock()
	s.memory.saved = text
	s.memory.mu.Unlock()
	return nil
}

// keptEndpoints tells the memory the devices of the configuration that was
// just written.
func (s *Service) keptEndpoints(devices map[string]astconf.Device) {
	s.memory.mu.Lock()
	s.memory.endpoints = devices
	any := len(s.memory.kept) > 0
	s.memory.mu.Unlock()
	if any {
		s.noteEmergency()
	}
}

// keptOwner is the sign-in that opened a device's socket before it was
// removed, "" when nobody knows.
func (s *Service) keptOwner(deviceID string) string {
	s.memory.mu.Lock()
	defer s.memory.mu.Unlock()
	return s.memory.kept[deviceID].Owner
}

// KeptPush are the push registrations of the devices on an emergency call
// within the last hour, by the device's id.
func (s *Service) KeptPush() map[string]json.RawMessage {
	if s == nil {
		return nil
	}
	s.memory.mu.Lock()
	defer s.memory.mu.Unlock()
	out := map[string]json.RawMessage{}
	for id, k := range s.memory.kept {
		if len(k.Push) > 0 {
			out[id] = k.Push
		}
	}
	return out
}

// KeptLogin is the SIP login of a device that was taken away after its
// emergency call.
type KeptLogin struct {
	DeviceID, Password     string
	Extension, DisplayName string
	Until                  time.Time
}

// KeptLogin gives the sign-in its device's login back while a possible call
// back of the emergency service wakes that device, and at no other time: the
// app a push started has none any more (#2858).
func (s *Service) KeptLogin(ctx context.Context, owner string) (KeptLogin, bool) {
	if s == nil || owner == "" {
		return KeptLogin{}, false
	}
	s.memory.mu.Lock()
	var mine []KeptDevice
	for _, k := range s.memory.kept {
		if k.Owner == owner && k.Asterisk != nil {
			mine = append(mine, k)
		}
	}
	s.memory.mu.Unlock()
	for _, k := range mine {
		if woken, err := s.eng.WakesKept(ctx, k.Memory.Device.ID); err == nil && woken {
			return KeptLogin{DeviceID: k.Memory.Device.ID, Password: k.Asterisk.Password, Extension: k.Asterisk.Extension,
				DisplayName: k.Asterisk.DisplayName, Until: k.Memory.At.Add(engine.EmergencyCallBackWindow)}, true
		}
	}
	return KeptLogin{}, false
}

// KeptBy reports whether the device stays for an emergency call and was the
// sign-in's.
func (s *Service) KeptBy(deviceID, owner string) bool {
	return s != nil && owner != "" && s.keptOwner(deviceID) == owner
}
