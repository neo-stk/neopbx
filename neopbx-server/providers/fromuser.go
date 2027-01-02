package providers

import (
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// FromUserAsked is what the templates of a provider say about the user in From
// to a line set up by hand.
type FromUserAsked struct {
	Provider string
	// Number is the main number in the form the provider wants, for one that
	// asks for the number there; nil for one that asks for the sign-in name.
	Number func(e164 string) string
	// Header carries the number shown beside it: pai, ppi, or "" where the
	// templates name none or differ.
	Header string
	// Portal: the customer chooses in the provider's portal which field the
	// number shown is read from (easybell).
	Portal bool
}

// FromUserFor looks a server name up among the templates that sign in there. It
// answers only when all of them ask for a user in From, and for the same one.
func FromUserFor(host string) (FromUserAsked, bool) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	list, err := List("")
	if err != nil || host == "" {
		return FromUserAsked{}, false
	}
	var out FromUserAsked
	var want *Binding
	for _, t := range list {
		for _, v := range t.Variants {
			if v.Registrar == nil || v.Registrar.Host != host &&
				!slices.ContainsFunc(v.Transports, func(tr Transport) bool { return tr.Host == host }) {
				continue
			}
			portal := v.ForeignNumbers != nil && v.ForeignNumbers.Display
			ask := &Binding{Input: "login"}
			if !portal {
				if v.Auth == nil || v.Auth.FromUser == nil || v.Auth.FromUser.Input == "" {
					return FromUserAsked{}, false
				}
				ask = v.Auth.FromUser
			}
			header := v.profile().NetworkHeader
			if portal {
				header = HeaderPAI
			}
			if want == nil {
				want, out = ask, FromUserAsked{Provider: t.Provider, Header: header, Portal: portal}
				if ask.Input == "primary_number" {
					plan, err := numbering.Get(t.Country)
					if err != nil {
						return FromUserAsked{}, false
					}
					out.Number = func(e164 string) string {
						return ask.resolve(map[string]string{"primary_number": e164, nationalNumber: plan.Format(e164, numbering.FormatNational)})
					}
				}
				continue
			}
			if *ask != *want || t.Provider != out.Provider {
				return FromUserAsked{}, false
			}
			if header != out.Header {
				out.Header = ""
			}
		}
	}
	return out, want != nil && (want.Input == "login" || want.Input == "primary_number")
}
