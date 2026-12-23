package routeutil

import (
	"context"
	"errors"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// ErrAnswered ends a change whose refusal is written.
var ErrAnswered = errors.New("answered")

// RecordingMove holds the recording rules as they were before an extension, a
// queue or a number moves to another department, or a number to another line.
type RecordingMove struct{ rules []recording.Rule }

// BeforeMove reads the rules before the move.
func BeforeMove(ctx context.Context, q store.Querier) (RecordingMove, error) {
	rules, err := recording.AllRules(ctx, q)
	return RecordingMove{rules}, err
}

// Keep is what the move does to how long recordings and messages of the calls
// are kept, once it is made in the same transaction (recording.MoveKeepsLess,
// #2891): what is kept for less, and "recorded" when calls are not recorded any
// more. Nothing is kept for less: it is empty.
func (b RecordingMove) Keep(ctx context.Context, q store.Querier, m recording.Moved) ([]authn.Keep, error) {
	s, err := recording.LoadSettings(ctx, q)
	if err != nil {
		return nil, err
	}
	rules, err := recording.AllRules(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []authn.Keep
	k, less, unrecorded := recording.MoveKeepsLess(b.rules, rules, m, s.RetentionDays)
	if less {
		out = append(out, authn.KeepDays("retention_days", k.Before, k.After))
	}
	if k, less, _ := recording.MoveKeepsLess(b.rules, rules, m, s.MessageRetentionDays); less {
		out = append(out, authn.KeepDays("message_retention_days", k.Before, k.After))
	}
	if unrecorded {
		out = append(out, authn.KeepFlag("recorded", true, false))
	}
	return out, nil
}
