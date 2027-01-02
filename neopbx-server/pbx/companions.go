package pbx

import (
	"context"

	"github.com/neo-stk/neopbx/neopbx-server/engine"
)

// WithCall runs fn on a live call in the engine's loop
// (engine.Engine.WithCall), for the companions' controls such as
// recording on demand.
func (s *Service) WithCall(ctx context.Context, callID string, fn func(c *engine.Call) error) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.WithCall(ctx, callID, fn)
}
