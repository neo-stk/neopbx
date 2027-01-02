package main

import (
	"context"
	"fmt"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// seedOwnDevices gives e2e_user (Ben Schulz, 301) the devices his clients
// made (docs/own-devices.md): a browser he used an hour ago and the
// desktop app on his laptop, used yesterday, next to the desk phone an
// admin set up. Their passwords are random and expired, as after a day
// without the client.
func seedOwnDevices(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	ext, ok := s.extensions["301"]
	if !ok {
		return "", fmt.Errorf("no extension 301")
	}
	devices := []struct {
		name, clientID, clientKind string
		ago                        time.Duration
	}{
		{"Firefox on Linux", "seed-ben-firefox-000001", calling.ClientWeb, time.Hour},
		{"Desktop app on fernhill-ben", "seed-ben-desktop-000001", calling.ClientDesktop, 26 * time.Hour},
	}
	for _, d := range devices {
		id, _, err := s.calling.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext, Name: d.name, Kind: calling.DeviceWeb, Enabled: true})
		if err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `UPDATE devices SET client_id = ?, client_kind = ?, last_seen_at = ? WHERE id = ?`,
			d.clientID, d.clientKind, store.TimeValue(s.now.Add(-d.ago)), id); err != nil {
			return "", err
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.own_devices_seeded", TargetType: "extension",
		TargetID: fmt.Sprint(ext), Details: map[string]any{"devices": len(devices)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d devices of Ben Schulz's clients", len(devices)), nil
}
