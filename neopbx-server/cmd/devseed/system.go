package main

import (
	"context"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/alerts"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/mailtemplates"
)

// SystemAlertAddress is the extra recipient of the seeded system
// notifications (docs/system.md).
const SystemAlertAddress = "it-alerts@fernhill.example"

// SystemAlertHeadingDE is the seeded German change of the system alert
// mail's heading: Settings, System, Mail texts lists it as changed.
const SystemAlertHeadingDE = "Die Telefonanlage von Fernhill IT braucht einen Blick"

// The System page's sample data (docs/system.md): system notifications
// with one extra address and every topic off, a German change of the system alert mail, and
// a disk that got full and had room again two days before the seed.
func seedSystem(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	// Every topic is off, so a server of the test stack mails no notice by
	// itself (its self-signed certificate would be one) and its outbox does
	// not depend on when the notifier last ran. The test mail still goes
	// to the admins and the extra address.
	settings := alerts.Defaults()
	for k := range settings.Topics {
		settings.Topics[k] = false
	}
	settings.Addresses = []string{SystemAlertAddress}
	if err := alerts.Save(ctx, tx, settings, s.now); err != nil {
		return "", err
	}
	if _, err := mailtemplates.Save(ctx, tx, signinproof.Server(signinproof.DevSeed), nil, map[string]string{
		mailtemplates.Prefix + "system_alert.heading": SystemAlertHeadingDE,
	}, "de", s.now); err != nil {
		return "", err
	}
	low := s.now.Add(-50 * time.Hour)
	for _, e := range []struct {
		code string
		at   time.Time
		free string
	}{
		{eventlog.CodeStorageLow, low, "12"},
		{eventlog.CodeStorageOK, low.Add(3 * time.Hour), "31"},
	} {
		if err := eventlog.Write(ctx, tx, e.code, map[string]string{"path": "/var/lib/neopbx", "free_percent": e.free}, e.at); err != nil {
			return "", err
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.system_seeded", TargetType: "server_config",
		Details: map[string]any{"alert_addresses": 1, "mail_texts_de": 1, "events": 2}}); err != nil {
		return "", err
	}
	return "system notifications to the admins and " + SystemAlertAddress + " with every topic off, a German change of the system alert mail, and a disk that filled up and had room again", nil
}
