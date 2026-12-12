package fax

import (
	"context"
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The refusals of a number, before anything is dialled, each with a
// reason the sender can act on. Sending and the preview share them.
var (
	ErrRecipientEmergency = problem(http.StatusUnprocessableEntity, "fax_recipient_emergency")
	ErrRecipientHelpLine  = problem(http.StatusUnprocessableEntity, "fax_recipient_help_line")
	ErrRecipientOwnBox    = problem(http.StatusUnprocessableEntity, "fax_recipient_own_box")
	// ErrRecipientInternal is an internal number that is no fax box: an
	// extension, a ring group or a queue.
	ErrRecipientInternal = problem(http.StatusUnprocessableEntity, "fax_recipient_internal")
	// ErrNumberNotAllowed is a number the sender's outbound rules or
	// call barring keep them from dialling.
	ErrNumberNotAllowed = problem(http.StatusUnprocessableEntity, "fax_number_not_allowed")
	// ErrNumberUnreachable is a number no outbound rule covers, or one
	// that does not exist.
	ErrNumberUnreachable = problem(http.StatusUnprocessableEntity, "fax_number_unreachable")
)

// checkRoute runs the routing of the sender's extension for a number
// without dialling, when the phone system runs (Checker): what the
// queue would fail with later is refused now. Without the phone system
// the fax waits in the queue as before.
func (s *Service) checkRoute(ctx context.Context, ext calling.Extension, number string) error {
	sb := s.sender.Load()
	if sb == nil {
		return nil
	}
	c, ok := sb.s.(Checker)
	if !ok {
		return nil
	}
	return routeProblem(c.CheckFax(ctx, idText(ext.ID), number))
}

// routeProblem turns the engine's answer into the refusal of a number;
// an engine that is not running refuses nothing.
func routeProblem(err error) error {
	var refused *engine.FaxRefusedError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, engine.ErrFaxEmergency):
		return ErrRecipientEmergency
	case errors.Is(err, engine.ErrFaxInternal):
		return ErrRecipientInternal
	case errors.As(err, &refused):
		switch refused.Kind {
		case engine.DecideNoRoute, engine.DecideUnknown:
			return ErrNumberUnreachable
		}
		return ErrNumberNotAllowed
	}
	return nil
}
