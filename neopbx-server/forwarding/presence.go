package forwarding

import (
	"context"

	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/presence"
)

// PresenceStatuses gives presence the statuses people set
// (presence.Statuses): every extension that is not available, with its
// status as its state (available, away, dnd, custom_1, custom_2) and its
// message. A temporary status that ended reads as the one it reverts to.
type PresenceStatuses struct{ S *Store }

var _ presence.Statuses = PresenceStatuses{}

// Statuses implements presence.Statuses.
func (p PresenceStatuses) Statuses(ctx context.Context) (map[int64]presence.Status, error) {
	list, _, err := p.S.ListStatuses(ctx, p.S.db, access.Scope{All: true}, "", 1000000, 0)
	if err != nil {
		return nil, err
	}
	out := map[int64]presence.Status{}
	for _, x := range list {
		if x.Status == Available || x.Status == "" {
			continue
		}
		out[x.ExtensionID] = presence.Status{State: string(x.Status), Message: x.Message}
	}
	return out, nil
}
