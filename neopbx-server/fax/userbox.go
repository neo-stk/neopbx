package fax

import (
	"context"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// ErrNoOwnBox refuses "take as fax" for a person who has no fax box of
// their own (a box of the kind user for their extension).
var ErrNoOwnBox = problem(http.StatusConflict, "fax_own_box_missing")

// OwnBox is the fax box a call taken as a fax goes into: the own box of
// the person the extension has (the automatic one first), which the
// server makes when it is missing, so a person with an extension always
// has one. An extension without a person has none (ErrNoOwnBox).
func (s *Service) OwnBox(ctx context.Context, extensionID int64) (engine.Ref, error) {
	if err := s.Ensure(ctx); err != nil {
		return engine.Ref{}, err
	}
	b, found, err := extensionBox(ctx, s.o.DB, extensionID)
	if err != nil {
		return engine.Ref{}, err
	}
	if !found {
		return engine.Ref{}, ErrNoOwnBox
	}
	// The engine's resolver reads the boxes from the cache: one made
	// just now must be in it.
	if _, ok := s.cache.Load().boxes[b.ID]; !ok {
		if err := s.Reload(ctx); err != nil {
			return engine.Ref{}, err
		}
	}
	return engine.Ref{Kind: engine.DestinationFax, ID: idText(b.ID)}, nil
}
