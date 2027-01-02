package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/supervisor"
)

// KioskFile holds the token of the seeded wallboard's kiosk link, for the
// browser tests of the kiosk page.
const KioskFile = "wallboard_kiosk_token"

// seedSupervisor makes the call centre's live tools usable on a seeded
// server: Lena Meyer (203) and the manager (300) supervise the support
// line, the manager also Sales; a wallboard of the support line with a
// kiosk link, and one of Sales without.
func seedSupervisor(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	queue := func(number string) (int64, int64, error) {
		var id, dept int64
		err := tx.QueryRow(ctx, `SELECT id, department_id FROM queues WHERE number = ?`, number).Scan(&id, &dept)
		return id, dept, err
	}
	support, supportDept, err := queue("700")
	if err != nil {
		return "", fmt.Errorf("the support queue: %w", err)
	}
	sales, salesDept, err := queue("710")
	if err != nil {
		return "", fmt.Errorf("the sales queue: %w", err)
	}
	if _, err := supervisor.SetSupervisors(ctx, tx, support, supportDept, []int64{s.extensions["203"], s.extensions["300"]}); err != nil {
		return "", err
	}
	if _, err := supervisor.SetSupervisors(ctx, tx, sales, salesDept, []int64{s.extensions["300"]}); err != nil {
		return "", err
	}
	floor, err := supervisor.CreateWallboard(ctx, tx, supervisor.Wallboard{DepartmentID: supportDept, Name: "Support floor", QueueIDs: []int64{support}}, s.now)
	if err != nil {
		return "", err
	}
	if _, err := supervisor.CreateWallboard(ctx, tx, supervisor.Wallboard{DepartmentID: salesDept, Name: "Sales team", QueueIDs: []int64{sales}}, s.now); err != nil {
		return "", err
	}
	token, err := supervisor.NewKioskToken(ctx, tx, floor, s.now)
	if err != nil {
		return "", err
	}
	if err := writeSecret(filepath.Join(s.secrets, KioskFile), token); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.supervisor_seeded", TargetType: "wallboard",
		Details: map[string]any{"wallboards": 2}}); err != nil {
		return "", err
	}
	return "supervisors of the support line and Sales, two wallboards, one with a kiosk link", nil
}
