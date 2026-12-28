package main

import (
	"context"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
)

// seedSites makes two remote sites (docs/sbc.md): the Potsdam warehouse,
// whose gateway paired and whose warehouse desk phone and door station
// come through it, with a phone seen there and one found by plug and
// play; and the Leipzig office of Sales, made but not paired. No gateway
// connects in the test stack, so the paired site shows as not connected.
// Addresses are from the documentation and private ranges.
func seedSites(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	now := s.now
	potsdam := sites.Site{Name: "Potsdam warehouse", Enabled: true,
		Settings: sbc.Settings{SIPPort: 5060, MediaPorts: "20000-20999", ProvisioningPort: 3377, PnP: true, LogLevel: "info"}}
	id, err := sites.Create(ctx, tx, potsdam)
	if err != nil {
		return "", fmt.Errorf("potsdam: %w", err)
	}
	code, _, err := sites.NewCode(ctx, tx, id, now.Add(-2*time.Hour))
	if err != nil {
		return "", err
	}
	gw := sites.Gateway{Host: "warehouse-pi", Version: "0.0.70", Arch: "arm64", Address: "198.51.100.24", LANAddress: "192.168.20.5"}
	site, _, err := sites.Redeem(ctx, tx, code, gw, now.Add(-2*time.Hour))
	if err != nil {
		return "", fmt.Errorf("potsdam pairing: %w", err)
	}
	if err := sites.Seen(ctx, tx, id, gw, now.Add(-10*time.Minute)); err != nil {
		return "", err
	}
	var desk, door int64
	for number, target := range map[string]*int64{"212": &desk, "211": &door} {
		devices, _, err := calling.ListDevices(ctx, tx, access.Scope{All: true}, s.extensions[number], 10, 0)
		if err != nil {
			return "", fmt.Errorf("%s: %w", number, err)
		}
		for _, d := range devices {
			if d.Kind == calling.DeviceDeskPhone || d.Kind == calling.DeviceAdapter {
				*target = d.ID
			}
		}
		if *target == 0 {
			return "", fmt.Errorf("%s has no desk phone or adapter", number)
		}
	}
	if _, _, err := sites.SetDevices(ctx, tx, site, []int64{desk, door}); err != nil {
		return "", fmt.Errorf("potsdam devices: %w", err)
	}
	if err := sites.SawPhone(ctx, tx, id, desk, "192.168.20.31:5060", "Yealink SIP-T54W 96.86.0.100", now.Add(-12*time.Minute)); err != nil {
		return "", err
	}
	if err := sites.SawDiscovered(ctx, tx, id, sbc.Discovered{MAC: "80:5e:c0:3a:41:07", Vendor: "Yealink", Model: "T46U",
		Firmware: "108.86.0.75", LANAddress: "192.168.20.47:5060"}, now.Add(-40*time.Minute)); err != nil {
		return "", err
	}

	sales := s.departments["Sales"]
	leipzig := sites.Site{Name: "Leipzig office", Enabled: true, DepartmentID: &sales,
		Settings: sbc.Settings{SIPPort: 5060, MediaPorts: "20000-20999", ProvisioningPort: 3377, LogLevel: "info"}}
	if _, err := sites.Create(ctx, tx, leipzig); err != nil {
		return "", fmt.Errorf("leipzig: %w", err)
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.sites_seeded", TargetType: "site"}); err != nil {
		return "", err
	}
	return "2 remote sites, Potsdam warehouse (paired, 2 devices, a phone seen, one found by plug and play) and Leipzig office (Sales, not paired)", nil
}
