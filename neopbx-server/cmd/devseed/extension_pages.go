package main

import (
	"context"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The sample data of the extension pages: extensions without a person, one
// switched off, call barring, outbound caller IDs from the seeded DIDs, and
// devices of every kind, so the list, its filters and the device list have
// something to show.

// sharedExtensions are extensions of rooms and things, not of people.
var sharedExtensions = []struct {
	number, department, name, outbound string
	enabled                            bool
	devices                            []struct{ name, kind string }
}{
	{"210", "Fernhill IT", "Meeting room", calling.OutboundNational, true, []struct{ name, kind string }{{"Conference phone", calling.DeviceSIP}}},
	{"211", "Fernhill IT", "Door phone", calling.OutboundInternal, false, []struct{ name, kind string }{{"Door station", calling.DeviceAdapter}}},
	{"212", "Fernhill IT", "Warehouse", calling.OutboundInternal, true, []struct{ name, kind string }{{"Desk phone", calling.DeviceDeskPhone}}},
	{"310", "Support", "Support hotline desk", calling.OutboundNational, true, []struct{ name, kind string }{
		{"Desk phone", calling.DeviceDeskPhone}, {"Headset softphone", calling.DeviceSIP}}},
}

// callerIDs are the outbound caller IDs of some seeded people: each a DID
// that leads to their extension or the department's main number.
var callerIDs = map[string]string{"200": "+493023125001", "202": "+493023125000", "400": "+493023125100"}

func seedExtensionPages(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	devices := 0
	for _, e := range sharedExtensions {
		id, err := s.calling.CreateExtension(ctx, tx, calling.Extension{
			Number: e.number, DepartmentID: s.departments[e.department], Name: e.name, Enabled: e.enabled, OutboundCalls: e.outbound,
		})
		if err != nil {
			return "", fmt.Errorf("%s: %w", e.number, err)
		}
		s.extensions[e.number] = id
		for _, d := range e.devices {
			if _, _, err := s.calling.CreateDevice(ctx, tx, calling.Device{ExtensionID: id, Name: d.name, Kind: d.kind, Enabled: true}); err != nil {
				return "", fmt.Errorf("%s: %w", e.number, err)
			}
			devices++
		}
	}
	for number, callerID := range callerIDs {
		x, err := calling.GetExtension(ctx, tx, s.extensions[number])
		if err != nil {
			return "", fmt.Errorf("%s: %w", number, err)
		}
		x.OutboundCallerID = callerID
		if _, err := s.calling.UpdateExtension(ctx, tx, x); err != nil {
			return "", fmt.Errorf("%s: %w", number, err)
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.extension_pages_seeded", TargetType: "extension",
		Details: map[string]any{"extensions": len(sharedExtensions), "devices": devices, "caller_ids": len(callerIDs)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d extensions without a person with %d devices, %d outbound caller IDs", len(sharedExtensions), devices, len(callerIDs)), nil
}
