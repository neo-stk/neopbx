package routeutil

import (
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
)

// MayTurnTranscriptsOn refuses who may not turn recording transcripts on
// for a queue or an extension: it needs what the server's own switch needs
// (PATCH /api/speech/settings), server.config and, from a browser, a
// password proved lately. Turning them off or back to the server's setting
// needs only the right to edit the queue or the extension.
func MayTurnTranscriptsOn(r *http.Request, a *authn.Service) error {
	p := authn.From(r)
	if p == nil || p.Impersonator != nil || !authn.Grants(r).Has("server.config") {
		return calling.ErrRecordingTranscriptsOn
	}
	if !a.SessionSteppedUp(r) {
		return calling.ErrStepUp
	}
	return nil
}

// MayTurnVoicemailTranscriptsOn is MayTurnTranscriptsOn for the messages of
// a mailbox (#2843).
func MayTurnVoicemailTranscriptsOn(r *http.Request, a *authn.Service) error {
	err := MayTurnTranscriptsOn(r, a)
	if errors.Is(err, calling.ErrRecordingTranscriptsOn) {
		return calling.ErrVoicemailTranscriptsOn
	}
	return err
}
