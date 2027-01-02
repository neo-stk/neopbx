package calling

import (
	"cmp"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/providers"
)

// FromUserHint says that the provider of a line set up by hand asks for a From
// user the line does not have (#3490), and what to enter.
type FromUserHint struct {
	Provider string `json:"provider"`
	Value    string `json:"value"`
	// CallerIDMode is the header to choose for the number shown on a line that
	// has it in From, "" on one that uses a header already, and where the
	// provider's templates name none.
	CallerIDMode string `json:"caller_id_mode"`
	// Portal: the customer has to choose that header at the provider too.
	Portal bool `json:"portal"`
}

// FromUserHintFor is the hint for a line, nil for none: a line from a template,
// one that does not sign in, one with a From user, or a server name no template
// knows. It names the sign-in name, so only who may read that gets it.
func FromUserHintFor(t Trunk) *FromUserHint {
	g := t.Settings
	if t.TemplateID != GenericTemplate || g.FromUser != "" || g.Mode != string(astconf.TrunkRegister) {
		return nil
	}
	asked, ok := providers.FromUserFor(g.Host)
	if !ok {
		return nil
	}
	hint := &FromUserHint{Provider: asked.Provider, Value: cmp.Or(g.AuthUsername, g.Username), Portal: asked.Portal}
	if asked.Number != nil {
		if t.MainNumber == "" {
			return nil
		}
		hint.Value = asked.Number(t.MainNumber)
	}
	if hint.Value == "" {
		return nil
	}
	// With a From user, From shows the number no more. Where the templates name no
	// header for it, or differ, nothing says that one would
	if g.CallerIDMode == "from" {
		hint.CallerIDMode = asked.Header
	}
	return hint
}
