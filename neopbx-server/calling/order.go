package calling

import (
	"context"
	"slices"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// RuleOrder works out the positions that put the outbound rules of list
// (the rules a person sees, in their order) into the order of ids. ids
// must name every rule of list once, else the order was made from an old
// list and ErrOrderStale refuses it. The answer holds only the rules
// whose position changes. When the old positions are all different they
// are handed out again, so moving one rule changes as few others as
// possible; otherwise the rules get 10, 20, 30 and so on.
func RuleOrder(list []OutboundRule, ids []string) (map[int64]int, error) {
	if len(ids) != len(list) {
		return nil, ErrOrderStale
	}
	byID := map[string]OutboundRule{}
	for _, r := range list {
		byID[idText(r.ID)] = r
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if _, ok := byID[id]; !ok || seen[id] {
			return nil, ErrOrderStale
		}
		seen[id] = true
	}
	positions := make([]int, 0, len(list))
	distinct := map[int]bool{}
	for _, r := range list {
		positions = append(positions, r.Position)
		distinct[r.Position] = true
	}
	slices.Sort(positions)
	if len(distinct) != len(list) {
		for i := range positions {
			positions[i] = (i + 1) * 10
		}
	}
	out := map[int64]int{}
	for i, id := range ids {
		r := byID[id]
		if r.Position != positions[i] {
			out[r.ID] = positions[i]
		}
	}
	return out, nil
}

// SetRulePositions saves new positions of outbound rules.
func (s *Store) SetRulePositions(ctx context.Context, tx *store.Tx, positions map[int64]int) error {
	now := store.TimeValue(s.now())
	for id, pos := range positions {
		if pos < 0 || pos > 10000 {
			return ErrRuleInvalid
		}
		res, err := tx.Exec(ctx, `UPDATE outbound_rules SET position = ?, updated_at = ? WHERE id = ?`, pos, now, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrRuleNotFound
		}
	}
	return nil
}
