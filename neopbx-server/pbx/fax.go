package pbx

import (
	"context"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// SendFax starts a fax call for an extension (engine.SendFax).
func (s *Service) SendFax(ctx context.Context, req engine.FaxSendRequest) (string, error) {
	if s == nil {
		return "", ErrOff
	}
	return s.eng.SendFax(ctx, req)
}

// CheckFax runs a fax's routing without dialling (engine.CheckFax).
func (s *Service) CheckFax(ctx context.Context, extensionID, number string) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.CheckFax(ctx, extensionID, number)
}

// CancelFax ends a fax the server sends, at any step (engine.CancelFax).
func (s *Service) CancelFax(ctx context.Context, callID string) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.CancelFax(ctx, callID)
}
