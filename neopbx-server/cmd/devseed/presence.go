package main

import (
	"context"
	"fmt"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/presence"
)

// seedPresence gives the reception's and the owner's desk phones BLF and
// speed dial keys, lets Fernhill IT see Support's presence, and keeps
// pickup in Sales to people with call control.
func seedPresence(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	ext := func(n string) *int64 { id := s.extensions[n]; return &id }
	plans := map[string][]presence.Key{
		"202": {
			{Kind: presence.KeyLine},
			{Kind: presence.KeyBLF, ExtensionID: ext("200"), Label: "Clara"},
			{Kind: presence.KeyBLF, ExtensionID: ext("201"), Label: "Jonas"},
			{Kind: presence.KeyBLF, ExtensionID: ext("203")},
			{Kind: presence.KeyBLF, ExtensionID: ext("300"), Label: "Support"},
			{Kind: presence.KeySpeedDial, Value: "+493023125000", Label: "Main number"},
			{Kind: presence.KeySpeedDial, Value: presence.PickupCode, Label: "Pick up"},
			{Kind: presence.KeyIntercom, ExtensionID: ext("200"), Label: "Call Clara"},
			{Kind: presence.KeyStatus, Value: "dnd", Label: "Do not disturb"},
			{Kind: presence.KeyNone},
			{Kind: presence.KeyVoicemail},
		},
		"200": {
			{Kind: presence.KeyLine},
			{Kind: presence.KeyBLF, ExtensionID: ext("202"), Label: "Reception"},
			{Kind: presence.KeySpeedDial, Value: "+493023125099", Label: "Front door"},
			{Kind: presence.KeyDTMF, Value: "*9", Label: "Open the door"},
		},
	}
	d := s.departments
	if err := presence.SetRules(ctx, tx, presence.Rules{DepartmentID: d["Support"], Pickup: presence.PickupDepartment,
		SharedWith: presence.IDs{d["Fernhill IT"]}}, s.now); err != nil {
		return "", err
	}
	if err := presence.SetRules(ctx, tx, presence.Rules{DepartmentID: d["Sales"], Pickup: presence.PickupPermission}, s.now); err != nil {
		return "", err
	}
	w, err := presence.Load(ctx, tx)
	if err != nil {
		return "", err
	}
	keys := 0
	for number, plan := range plans {
		x := s.extensions[number]
		devs, _, err := calling.ListDevices(ctx, tx, access.Scope{All: true}, x, 10, 0)
		if err != nil {
			return "", err
		}
		var desk int64
		for _, d := range devs {
			if d.Kind == calling.DeviceDeskPhone {
				desk = d.ID
			}
		}
		if desk == 0 {
			return "", fmt.Errorf("extension %s has no desk phone", number)
		}
		seen := w.SeenFrom(x)
		checked, err := presence.CheckKeys(plan, func(id int64) bool { e, ok := w.Extensions[id]; return ok && seen.Contains(e.DepartmentID) })
		if err != nil {
			return "", fmt.Errorf("keys of %s: %w", number, err)
		}
		if err := presence.SetKeys(ctx, tx, desk, checked); err != nil {
			return "", err
		}
		keys += len(checked)
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.presence_seeded", TargetType: "device",
		Details: map[string]any{"entries": keys}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d keys on two desk phones, Support shared with Fernhill IT, pickup in Sales by permission", keys), nil
}
