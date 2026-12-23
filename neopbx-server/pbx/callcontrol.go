package pbx

import (
	"context"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Hold puts a live call on hold for an extension's party (engine.Hold).
func (s *Service) Hold(ctx context.Context, callID, extensionID string, opts ...engine.ControlOption) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.Hold(ctx, callID, extensionID, opts...)
}

// Resume takes a call off the hold Hold put it on.
func (s *Service) Resume(ctx context.Context, callID, extensionID string, opts ...engine.ControlOption) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.Resume(ctx, callID, extensionID, opts...)
}

// Transfer hands the other party of an extension's call to a number.
func (s *Service) Transfer(ctx context.Context, callID, extensionID, number string, opts ...engine.ControlOption) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.Transfer(ctx, callID, extensionID, number, opts...)
}

// JoinCalls connects the other parties of two calls of an extension.
func (s *Service) JoinCalls(ctx context.Context, callID, otherID, extensionID string, opts ...engine.ControlOption) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.JoinCalls(ctx, callID, otherID, extensionID, opts...)
}

// Merge makes a conference of three from two calls of an extension.
func (s *Service) Merge(ctx context.Context, callID, otherID, extensionID string, opts ...engine.ControlOption) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.Merge(ctx, callID, otherID, extensionID, opts...)
}

// AddParty rings a number and joins it to an extension's call once it
// answers (engine.AddParty).
func (s *Service) AddParty(ctx context.Context, callID, extensionID, number string, opts ...engine.ControlOption) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.AddParty(ctx, callID, extensionID, number, opts...)
}

// CancelAdd stops ringing the party AddParty rings.
func (s *Service) CancelAdd(ctx context.Context, callID, extensionID string, opts ...engine.ControlOption) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.CancelAdd(ctx, callID, extensionID, opts...)
}

// TakeAsFax receives a fax from the other party of an extension's call
// into box and ends the extension's side (engine.TakeAsFax).
func (s *Service) TakeAsFax(ctx context.Context, callID, extensionID string, box engine.Ref, opts ...engine.ControlOption) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.TakeAsFax(ctx, callID, extensionID, box, opts...)
}

// SendDTMF plays digits into a call for an extension's party.
func (s *Service) SendDTMF(ctx context.Context, callID, extensionID, digits string, opts ...engine.ControlOption) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.SendDTMF(ctx, callID, extensionID, digits, opts...)
}

// MoveCall moves an extension's part of a live call to another of its
// devices or to its mobile (engine.MoveCall).
func (s *Service) MoveCall(ctx context.Context, req engine.MoveRequest) (engine.MoveState, error) {
	if s == nil {
		return engine.MoveState{}, ErrOff
	}
	return s.eng.MoveCall(ctx, req)
}

// OwnCalls lists the live calls a person takes part in on their devices
// (engine.OwnCalls).
func (s *Service) OwnCalls(ctx context.Context, who engine.Person) ([]engine.OwnCall, error) {
	if s == nil {
		return nil, ErrOff
	}
	return s.eng.OwnCalls(ctx, who)
}

// AnswerPending dials one device of an extension so it takes the exact
// pending ringing call (engine.AnswerPending).
func (s *Service) AnswerPending(ctx context.Context, req engine.AnswerPendingRequest) (engine.AnswerPendingState, error) {
	if s == nil {
		return engine.AnswerPendingState{}, ErrOff
	}
	return s.eng.AnswerPending(ctx, req)
}

// DeclineWakeOn stops offering a call to one woken phone (engine.DeclineWakeOn).
func (s *Service) DeclineWakeOn(ctx context.Context, callID, deviceID string) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.DeclineWakeOn(ctx, callID, deviceID)
}
