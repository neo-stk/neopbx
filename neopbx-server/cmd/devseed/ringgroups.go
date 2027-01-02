package main

import (
	"context"
	"fmt"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/ringgroups"
)

// seedRingGroups gives Fernhill IT two ring groups and a paging group,
// and points the DID +49 30 23125005 at the support line.
func seedRingGroups(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	groups := ringgroups.For(s.calling)
	members := func(numbers ...string) []ringgroups.Member {
		out := make([]ringgroups.Member, len(numbers))
		for i, n := range numbers {
			out[i] = ringgroups.Member{ExtensionID: s.extensions[n]}
		}
		return out
	}
	reception := &calling.Destination{Kind: calling.KindExtension, ID: fmt.Sprint(s.extensions["202"])}
	support, err := groups.CreateRingGroup(ctx, tx, ringgroups.RingGroup{
		DepartmentID: s.departments["Support"], Number: "600", Name: "Support line", Strategy: ringgroups.StrategyRingAll,
		RingSeconds: 20, Members: members("300", "301", "302"), NoAnswer: reception,
	})
	if err != nil {
		return "", fmt.Errorf("support line: %w", err)
	}
	if _, err := groups.CreateRingGroup(ctx, tx, ringgroups.RingGroup{
		DepartmentID: s.departments["Fernhill IT"], Number: "601", Name: "Front desk", Strategy: ringgroups.StrategyPrioritisedHunt,
		RingSeconds: 15, Members: members("202", "203", "200"),
		NoAnswer: &calling.Destination{Kind: ringgroups.KindRingGroup, ID: fmt.Sprint(support)},
	}); err != nil {
		return "", fmt.Errorf("front desk: %w", err)
	}
	if _, err := groups.CreatePagingGroup(ctx, tx, ringgroups.PagingGroup{
		DepartmentID: s.departments["Fernhill IT"], Number: "650", Name: "Workshop speakers", Senders: ringgroups.SendersListed,
		SenderList: members("202"), MaxSeconds: 120, Members: members("200", "201", "203"),
	}); err != nil {
		return "", fmt.Errorf("workshop speakers: %w", err)
	}
	var did int64
	if err := tx.QueryRow(ctx, `SELECT id FROM dids WHERE number = ?`, "+493023125005").Scan(&did); err != nil {
		return "", err
	}
	d, err := calling.GetDID(ctx, tx, did)
	if err != nil {
		return "", err
	}
	d.Name, d.Destination = "Support hotline", &calling.Destination{Kind: ringgroups.KindRingGroup, ID: fmt.Sprint(support)}
	if err := s.calling.UpdateDID(ctx, tx, d); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.ring_groups_seeded", TargetType: "ring_group",
		Details: map[string]any{"ring_groups": 2, "paging_groups": 1}}); err != nil {
		return "", err
	}
	return "two ring groups (600 Support line, 601 Front desk), the paging group 650 and a DID to the support line", nil
}
