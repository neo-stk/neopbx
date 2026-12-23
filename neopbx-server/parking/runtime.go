package parking

import (
	"context"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// EventChanged is the bus event after a call was parked on a slot or left
// it. Data: slot_id, department_id, number and calls (how many wait now).
const EventChanged events.Type = "parking_changed"

// ParkSlots gives the engine the slots (engine.ParkSource), from memory
// until the next write.
func (s *Store) ParkSlots(ctx context.Context) ([]engine.ParkSlot, error) {
	slots, _, _, err := s.load(ctx)
	return slots, err
}

// Reaches says whether an extension of department extensionDept may park
// on a slot of department slotDept and take its calls back: in
// multi-company mode only its own department's slots, otherwise every
// slot. The engine (the park and retrieve codes), POST
// /api/park-slots/{id}/retrieve and GET /api/me/parked all ask it, so the
// list never shows a call the person could not take (#932).
func Reaches(multi bool, extensionDept, slotDept string) bool {
	return !multi || extensionDept == slotDept
}

// Engine is the engine's parking: the slots, the server's limit, who may
// use a slot (its own department in multi-company mode, everyone
// otherwise), the prompts and the bus event.
func (s *Store) Engine(bus *events.Bus, speak engine.Speaker) *engine.Parking {
	return &engine.Parking{
		Source: s,
		MaxParked: func() int {
			_, settings, _, _ := s.load(context.Background())
			return settings.MaxParkedCalls
		},
		MayUse: func(x engine.Extension, slot engine.ParkSlot) bool {
			_, _, multi, _ := s.load(context.Background())
			return Reaches(multi, x.DepartmentID, slot.DepartmentID)
		},
		Speak: speak,
		OnChange: func(slot engine.ParkSlot, calls []engine.ParkedCall) {
			if bus == nil {
				return
			}
			bus.Publish(events.Event{Type: EventChanged, Data: map[string]string{
				"slot_id": slot.ID, "department_id": slot.DepartmentID, "number": slot.Number, "calls": strconv.Itoa(len(calls)),
			}})
			_, _, multi, _ := s.load(context.Background())
			live.PublishParking(bus, live.ParkSlot{ID: slot.ID, DepartmentID: slot.DepartmentID, Number: slot.Number, Calls: len(calls)}, multi)
		},
	}
}

// directory resolves the slots' numbers and the parking codes before the
// directory it wraps.
type directory struct {
	engine.Directory
	s *Store
}

// Directory wraps the engine's directory: a slot's number and the park and
// retrieve codes resolve to parking's destinations.
func (s *Store) Directory(inner engine.Directory) engine.Directory {
	return directory{Directory: inner, s: s}
}

func (d directory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	slots, settings, _, err := d.s.load(ctx)
	if err == nil {
		codes := engine.ParkCodes{Park: settings.ParkCode, Retrieve: settings.RetrieveCode}
		if ref, ok := engine.ResolveParkNumber(number, codes, slots); ok {
			return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: number}, nil
		}
	}
	return d.Directory.ResolveNumber(ctx, number)
}

// Part is the pbx.Part of parking: a hint per slot in its department's
// hint context, so BLF and park keys show whether a call waits there. Add
// it after presence's part, which rebuilds the hints of extensions.
type Part struct{ s *Store }

var _ pbx.Part = Part{}

// Part returns the store's pbx.Part.
func (s *Store) Part() Part { return Part{s: s} }

// Fill adds the slots' hints.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	p.s.Invalidate()
	snap, err := p.s.cache.Fresh(ctx)
	if err != nil {
		return err
	}
	for _, slot := range snap.slots {
		m.Asterisk.Hints = append(m.Asterisk.Hints, astconf.Hint{Extension: slot.Number, CustomState: true, Department: slot.DepartmentID})
	}
	return nil
}
