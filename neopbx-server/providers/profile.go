package providers

import (
	"fmt"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The SIP headers a provider reads the caller's number from.
const (
	HeaderFrom = "from"
	HeaderPAI  = "pai"
	HeaderPPI  = "ppi"
)

// Profile is what the call engine needs to know about a provider beyond
// Asterisk's configuration: how it wants caller IDs and dialled numbers
// written, where the called number arrives, how calls are made anonymous,
// and the notes an admin should read.
type Profile struct {
	// NetworkHeader carries the caller's number for the network: pai,
	// ppi, or "" when the From header does.
	NetworkHeader string `json:"network_header"`
	// CallerIDFormat is how the caller's number is written there, and
	// FromFormat how it is written in From.
	CallerIDFormat numbering.Format `json:"caller_id_format"`
	FromFormat     numbering.Format `json:"from_format"`
	// DialFormat is how dialled numbers go to the provider.
	DialFormat numbering.Format `json:"dial_format"`
	// InboundSource is where the called number arrives: request_uri, to
	// or header (InboundHeader names it); InboundFormat how it is
	// written.
	InboundSource string           `json:"inbound_source"`
	InboundHeader string           `json:"inbound_header"`
	InboundFormat numbering.Format `json:"inbound_format"`
	// PrivacyID and AnonymousFrom describe an anonymous call: the
	// Privacy: id header and an anonymous From. Asterisk sends both when
	// a call's presentation is restricted.
	PrivacyID     bool `json:"privacy_id"`
	AnonymousFrom bool `json:"anonymous_from"`
	// HidesOnPrivacy is set when the template's CLIR says the provider
	// hides the number on Privacy: id; a template without CLIR says
	// nothing about it (P161a (1)).
	HidesOnPrivacy bool `json:"-"`
	// ForeignNumbers, ForeignDiversion and ForeignDisplay are the template's ForeignNumbers.
	ForeignNumbers   bool `json:"-"`
	ForeignDiversion bool `json:"-"`
	ForeignDisplay   bool `json:"-"`
	// EmergencyNumbers are the short codes the provider takes as they are.
	EmergencyNumbers []string `json:"emergency_numbers"`
	// CallLimit is the provider's published number of calls at once, 0
	// for none.
	CallLimit int `json:"call_limit"`
	// Notes are the sentences of the template an admin should read:
	// quirks, emergency, NAT and limit notes.
	Notes []string `json:"notes"`
}

// formatOf maps a template's number format to numbering's; "subscriber"
// (a local number without area code) has none.
func formatOf(f string) numbering.Format {
	switch numbering.Format(f) {
	case numbering.FormatE164, numbering.FormatE164NoPlus, numbering.FormatNational, numbering.FormatInternational00:
		return numbering.Format(f)
	}
	return ""
}

func firstFormat(list []string) numbering.Format {
	for _, f := range list {
		if g := formatOf(f); g != "" {
			return g
		}
	}
	return ""
}

// profile reads the variant's engine settings.
func (v Variant) profile() Profile {
	p := Profile{InboundSource: "request_uri", DialFormat: numbering.FormatE164, CallerIDFormat: numbering.FormatE164,
		FromFormat: numbering.FormatE164, InboundFormat: numbering.FormatE164}
	if len(v.DialFormats) > 0 {
		p.DialFormat = firstFormat(v.DialFormats)
	}
	// The header for the network: P-Asserted-Identity first, then
	// P-Preferred-Identity, then From. A header only for display does not
	// count while another one carries the network number.
	var network, from *Identity
	for _, header := range []string{HeaderPAI, HeaderPPI} {
		i := slices.IndexFunc(v.CallerID, func(id Identity) bool { return id.Header == header && id.Purpose != "display" })
		if i >= 0 && network == nil {
			network = &v.CallerID[i]
		}
	}
	if i := slices.IndexFunc(v.CallerID, func(id Identity) bool { return id.Header == HeaderFrom }); i >= 0 {
		from = &v.CallerID[i]
	}
	if network == nil && from == nil && len(v.CallerID) > 0 {
		network = &v.CallerID[0]
	}
	if network != nil {
		p.NetworkHeader = network.Header
		if network.Header == HeaderFrom {
			p.NetworkHeader = ""
		}
		p.CallerIDFormat = firstFormat(network.Formats)
		if len(network.Formats) == 0 {
			p.CallerIDFormat = numbering.FormatE164
		}
		p.FromFormat = p.CallerIDFormat
	}
	if from != nil {
		p.FromFormat = firstFormat(from.Formats)
		if len(from.Formats) == 0 {
			p.FromFormat = numbering.FormatE164
		}
		if network == nil {
			p.CallerIDFormat = p.FromFormat
		}
	}
	if p.FromFormat == "" {
		p.FromFormat = p.CallerIDFormat
	}
	if len(v.Inbound) > 0 {
		in := v.Inbound[0]
		p.InboundSource, p.InboundHeader = in.Source, in.Header
		p.InboundFormat = numbering.FormatE164
		if in.Format != "" {
			p.InboundFormat = formatOf(in.Format)
		}
		if p.InboundFormat == "" {
			p.InboundSource = ""
		}
	} else if a := v.Auth; a != nil && a.ContactUser != nil && a.ContactUser.Format == "e164_no_plus" {
		// A call to the registered contact names it as it was registered
		p.InboundFormat = numbering.FormatE164NoPlus
	}
	if c := v.CLIR; c != nil {
		p.PrivacyID = c.Privacy == "id"
		p.HidesOnPrivacy = p.PrivacyID
		p.AnonymousFrom = c.AnonymousFrom == nil || *c.AnonymousFrom
		if c.Notes != "" {
			p.Notes = append(p.Notes, c.Notes)
		}
	} else {
		p.PrivacyID, p.AnonymousFrom = true, true
	}
	if f := v.ForeignNumbers; f != nil {
		p.ForeignNumbers, p.ForeignDiversion, p.ForeignDisplay = f.Always, f.Diversion, f.Display
	}
	if e := v.Emergency; e != nil {
		p.EmergencyNumbers = slices.Clone(e.Numbers)
		if e.Notes != "" {
			p.Notes = append(p.Notes, e.Notes)
		}
	}
	if l := v.Limits; l != nil {
		p.CallLimit = l.MaxChannels
		if l.Notes != "" {
			p.Notes = append(p.Notes, l.Notes)
		}
	}
	if n := v.NAT; n != nil {
		p.Notes = append(p.Notes, n.Notes...)
	}
	p.Notes = append(p.Notes, v.Quirks...)
	if p.Notes == nil {
		p.Notes = []string{}
	}
	if p.EmergencyNumbers == nil {
		p.EmergencyNumbers = []string{}
	}
	return p
}

// Profile returns the engine settings of a variant ("" for the first).
func (t Template) Profile(variant string) (Profile, error) {
	if len(t.Variants) == 0 {
		return Profile{}, fmt.Errorf("template has no variants")
	}
	v := t.Variants[0]
	if variant != "" {
		i := slices.IndexFunc(t.Variants, func(v Variant) bool { return v.ID == variant })
		if i < 0 {
			return Profile{}, fmt.Errorf("unknown variant %q", variant)
		}
		v = t.Variants[i]
	}
	return v.profile(), nil
}

// GenericProfile is the profile of a trunk made by hand: E.164
// everywhere, the caller's number in From and, with pai, in
// P-Asserted-Identity.
func GenericProfile(networkHeader string, format numbering.Format) Profile {
	if format == "" {
		format = numbering.FormatE164
	}
	return Profile{
		NetworkHeader: networkHeader, CallerIDFormat: format, FromFormat: format, DialFormat: format,
		InboundSource: "request_uri", InboundFormat: format, PrivacyID: true, AnonymousFrom: true,
		EmergencyNumbers: []string{}, Notes: []string{},
	}
}
