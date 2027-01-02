package main

import (
	"context"
	"fmt"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/security"
)

// seedSecurity fills the attack protection's pages: blocked networks by
// hand and by the automatic protection, the office network allowed, a
// feed that is off, the events of the automatic blocks, and limits of
// outside calls for the server and for Sales. The addresses are from the
// documentation ranges (RFC 5737, RFC 3849); the password rules keep
// their default.
func seedSecurity(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	now := s.now
	entries := []security.NewEntry{
		{Action: security.ActionAllow, Address: "192.0.2.0/24", Reason: "Fernhill office network", Source: security.SourceManual, CreatedByName: "devseed"},
		{Action: security.ActionBlock, Address: "203.0.113.0/24", Reason: "Scanner network seen on the test instance", Source: security.SourceManual, CreatedByName: "devseed"},
		{Action: security.ActionBlock, Address: "198.51.100.23", Source: security.SourceSIPPassword, ExpiresAt: now.Add(20 * time.Hour)},
		{Action: security.ActionBlock, Address: "2001:db8:bad:1::/64", Source: security.SourceSIPUnknownUser, ExpiresAt: now.Add(50 * time.Minute)},
		{Action: security.ActionBlock, Address: "198.51.100.140", Source: security.SourceWebSignIn, ExpiresAt: now.Add(30 * time.Minute)},
		{Action: security.ActionBlock, Address: "198.51.100.200-198.51.100.210", Reason: "Repeated scans from a hosting network", Source: security.SourceManual,
			CreatedByName: "devseed", ExpiresAt: now.Add(7 * 24 * time.Hour)},
	}
	ids := map[string]int64{}
	for _, e := range entries {
		id, err := security.CreateEntry(ctx, tx, now, e)
		if err != nil {
			return "", fmt.Errorf("%s: %w", e.Address, err)
		}
		ids[e.Address] = id
	}
	events := []struct {
		ago               time.Duration
		kind, service     string
		address, username string
		attempts          int
		entry             string
		detail            string
	}{
		{4 * time.Hour, security.EventKindBlocked, "sip", "198.51.100.23", "dev-200", 10, "198.51.100.23", security.SourceSIPPassword},
		{70 * time.Minute, security.EventKindBlocked, "sip", "2001:db8:bad:1::/64", "1001", 5, "2001:db8:bad:1::/64", security.SourceSIPUnknownUser},
		{40 * time.Minute, security.EventKindSpared, "sip", "192.0.2.44", "dev-202", 10, "", security.SourceSIPPassword},
		{30 * time.Minute, security.EventKindBlocked, "web", "198.51.100.140", "admin", 20, "198.51.100.140", security.SourceWebSignIn},
		{26 * time.Hour, security.EventKindExpired, "", "198.51.100.77", "", 0, "", security.ActionBlock},
	}
	for _, e := range events {
		var entry any
		if e.entry != "" {
			entry = ids[e.entry]
		}
		if _, err := tx.Exec(ctx, `INSERT INTO security_events (at, kind, service, address, username, attempts, entry_id, detail)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, store.TimeValue(now.Add(-e.ago)), e.kind, e.service, e.address, e.username, e.attempts, entry, e.detail); err != nil {
			return "", err
		}
	}
	name, url, off := "Example SIP scanner list", "https://lists.fernhill-it.example/sip-scanners.txt", false
	refresh := 12 * 3600
	if _, err := security.CreateFeed(ctx, tx, now, security.FeedFields{Name: &name, URL: &url, Enabled: &off, RefreshSeconds: &refresh}); err != nil {
		return "", err
	}
	if err := security.SaveServerLimits(ctx, tx, now, security.Limits{AllowedCountries: []string{"41", "43", "31"}, MaxOutboundCalls: 3,
		MaxCallSeconds: 3 * 3600, DailyInternationalMinutes: 120}); err != nil {
		return "", err
	}
	two, mobile := 2, 60
	if err := security.SaveDepartmentLimits(ctx, tx, now, s.departments["Sales"], security.DepartmentLimits{
		MaxOutboundCalls: &two, DailyMobileMinutes: &mobile}); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.security_seeded", TargetType: "security_address",
		TargetID: fmt.Sprint(ids["203.0.113.0/24"]), Details: map[string]any{"entries": len(entries)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d address entries, %d events, a feed and call limits", len(entries), len(events)), nil
}
