package main

import (
	"context"
	"fmt"
	"os"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/envvar"
)

// realAsterisk reports whether the server the seed is for drives a real
// Asterisk (NEOPBX_ASTERISK on, its default, and not simulated). Then the
// backup trunk stays off like the other seeded trunks, so Asterisk gets no
// trunk and nothing the seed made calls out (docs/test-stack.md).
func realAsterisk() bool {
	return envvar.SwitchOr(os.Getenv("NEOPBX_ASTERISK"), true) && !envvar.SwitchOr(os.Getenv("NEOPBX_ASTERISK_SIMULATED"), false)
}

// seedCallingPages adds what the trunk and call rule pages show besides
// the core calling seed: a generic trunk that is on (off for a server with
// a real Asterisk, see realAsterisk), outbound only and
// reached by address (192.0.2.0/24 is a documentation network), which
// "Everyone else" goes on to after the main line, a third outbound rule
// so the order has three places, and a block of hidden callers for Sales.
func seedCallingPages(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	backup, err := s.calling.CreateTrunk(ctx, tx, calling.Trunk{
		Name: "Fernhill backup line", TemplateID: calling.GenericTemplate, Transport: "udp", Enabled: !realAsterisk(),
		Outbound: true, CallLimit: 2,
		Settings: calling.GenericSettings{Mode: "address", Host: "192.0.2.30", Port: 5060, CallerIDMode: "pai",
			NumberFormat: "e164", Codecs: []string{"alaw"}},
	}, "")
	if err != nil {
		return "", fmt.Errorf("backup trunk: %w", err)
	}
	s.trunks["backup"] = backup
	// Outside numbers reach a line: the main line is off (its login is made
	// up), so "Everyone else" goes on over this one
	var everyone int64
	if err := tx.QueryRow(ctx, `SELECT id FROM outbound_rules WHERE name = ? AND department_id IS NULL`, "Everyone else").Scan(&everyone); err != nil {
		return "", fmt.Errorf("everyone else rule: %w", err)
	}
	if err := s.calling.UpdateOutboundRule(ctx, tx, calling.OutboundRule{ID: everyone, Position: 10, Name: "Everyone else",
		TrunkIDs: []string{fmt.Sprint(s.trunks["plusnet"]), fmt.Sprint(backup)}}); err != nil {
		return "", fmt.Errorf("everyone else rule: %w", err)
	}
	if _, err := s.calling.CreateOutboundRule(ctx, tx, calling.OutboundRule{Position: 5, Name: "Mobile numbers",
		Prefix: "01", MinLength: 11, MaxLength: 12,
		TrunkIDs: []string{fmt.Sprint(s.trunks["plusnet"]), fmt.Sprint(backup)}}); err != nil {
		return "", fmt.Errorf("mobile rule: %w", err)
	}
	sales := s.departments["Sales"]
	if _, err := s.calling.CreateBlockedNumber(ctx, tx, calling.BlockedNumber{DepartmentID: &sales, Pattern: "anonymous",
		Direction: calling.BlockInbound, Note: "Sales takes no hidden callers"}); err != nil {
		return "", fmt.Errorf("blocked: %w", err)
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.calling_pages_seeded", TargetType: "trunk",
		Details: map[string]any{"trunks": 1, "outbound_rules": 1, "blocked_numbers": 1}}); err != nil {
		return "", err
	}
	return "a backup trunk that is on, a rule for mobile numbers, Sales blocks hidden callers", nil
}
