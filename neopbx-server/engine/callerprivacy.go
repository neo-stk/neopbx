package engine

import (
	"context"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// outsideCaller is the caller of a call from a line as everything in
// NeoPBX may know them (#2886).
type outsideCaller struct {
	// Party is what the line sent; empty for a caller who hides their
	// number.
	asterisk.Party
	// Withheld is the number the line passed on for a caller who hides it, for
	// the blocks and for nothing else: nobody stores, shows, sends or logs it.
	Withheld string
	// Hidden: the caller withholds their number, whatever the line passes on.
	Hidden bool
	// Unsure: Asterisk did not say whether the caller hides their number.
	// They count as hidden, and no block for anonymous callers refuses the
	// call for it.
	Unsure bool
}

// outsideCaller reads who calls from a line, once, before anything else
// does. A caller who withholds their number is nobody here: the record, the
// live call, the lookup, the rules and the phones all take the caller from
// this, and Asterisk's channel forgets the number and the name too, for what
// Asterisk shows itself (hide).
//
// Only a block sees the number: one for a number catches that person also when
// they hide it. The call is then logged as one a block for anonymous callers
// caught, so nothing says which it was.
func (c *Call) outsideCaller(ch asterisk.Channel) outsideCaller {
	hidden, sure := true, true
	if !numberHides(ch.Caller.Number) {
		hidden, sure = c.hidesNumber(ch.ID)
	}
	if !hidden {
		return outsideCaller{Party: ch.Caller}
	}
	c.rec.From = Party{}
	c.hide(c.caller)
	out := outsideCaller{Hidden: true, Unsure: !sure}
	if !numberHides(ch.Caller.Number) {
		out.Withheld = ch.Caller.Number
	}
	return out
}

// hide makes Asterisk forget who is on a leg's channel. The line's entry in
// the dial plan has hidden the number and the name already, before the call
// got here (astconf.hiddenCaller, #2909), so Asterisk shows neither to
// anybody; this takes them off the channel. Only then may Asterisk say again
// who is there: "anonymous", which a phone has to show in the place of the
// person it talked to before.
//
// When Asterisk does not do that, the leg is exposed: it still has the
// number, and the dial plan's mark alone keeps it from the phones. Then no
// dial names the channel, so the phone rings with "anonymous" from the
// engine (dialAs), and no channel that joins the leg's bridge makes Asterisk
// tell who is in it (seatedQuietly). Each of them first tries to hide it
// again.
func (c *Call) hide(l *Leg) {
	l.exposed = false
	for _, v := range [][2]string{{"CALLERID(num)", "anonymous"}, {"CALLERID(name)", ""}} {
		if err := c.Do("hide the caller", func(ctx context.Context, p asterisk.Port) error {
			return p.SetVariable(ctx, l.Channel, v[0], v[1])
		}); err != nil {
			l.exposed = true
		}
	}
	if !l.exposed {
		_ = c.Do("show the caller as anonymous", func(ctx context.Context, p asterisk.Port) error {
			return p.SetVariable(ctx, l.Channel, "CALLERID(pres)", "allowed")
		})
	}
}

// seatedQuietly reports whether a channel of the call that joins bridge now must
// not make Asterisk tell who is in it: a caller who hides their number is exposed
// in this call, or in another one that is in the same bridge, a conference
// room's. Other calls keep what Asterisk tells their phones.
func (c *Call) seatedQuietly(bridge asterisk.BridgeID) bool {
	quiet := false
	for _, l := range c.e.legs {
		if l.exposed && !l.Gone && (l.call == c || l.bridge != "" && l.bridge == bridge) {
			c.hide(l)
			quiet = quiet || l.exposed
		}
	}
	return quiet
}

// hidesNumber reports whether the caller on a line's channel withholds
// their number. A provider says so in one of these ways, and may pass the
// number on all the same, in P-Asserted-Identity or in From:
//
//   - Privacy: id (RFC 3325), user or header (RFC 3323). Asterisk reads it
//     next to P-Asserted-Identity only and keeps it with the channel
//   - an anonymous From: the user anonymous, a host of .invalid, or the
//     display name Anonymous (RFC 3323)
//   - Remote-Party-ID with privacy=full or uri
//
// The line's entry in the dial plan reads the same (astconf.hiddenCaller);
// the cases both are tested with are in hiddencases.
//
// ok is false when Asterisk did not answer; the caller counts as hidden then.
func (c *Call) hidesNumber(id asterisk.ChannelID) (hidden, ok bool) {
	// Asterisk answers a read of a header that is not there with an error,
	// which is no news: most calls have none of these
	read := func(name string) string {
		ctx, cancel := c.e.command()
		defer cancel()
		v, _ := c.e.port.Variable(ctx, id, name)
		return v
	}
	// Every channel has a presentation
	pres := read("CALLERID(num-pres)")
	if pres == "" {
		c.Logger().Warn("Asterisk did not say whether the caller hides their number; they count as hidden")
		return true, false
	}
	return !strings.HasPrefix(pres, "allowed") || privacyHides(read("PJSIP_HEADER(read,Privacy)")) ||
		fromHides(read("PJSIP_HEADER(read,From)")) || remotePartyHides(read("PJSIP_HEADER(read,Remote-Party-ID)")), true
}

// numberHides reports whether the number Asterisk has for a caller names
// nobody.
func numberHides(v string) bool { return strings.EqualFold(v, "anonymous") }

// privacyHides reads a Privacy header: any value hides the caller but none
// and those that are about something else (the session, the redirections)
// or only add to another one (critical).
func privacyHides(v string) bool {
	for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == ';' || r == ',' || r == ' ' }) {
		switch strings.ToLower(p) {
		case "none", "session", "history", "critical":
		default:
			return true
		}
	}
	return false
}

// fromHides reports whether a From header names nobody.
func fromHides(v string) bool {
	uri := headerURI(v)
	if i := strings.IndexByte(uri, ':'); i >= 0 {
		uri = uri[i+1:]
	}
	user, host, ok := strings.Cut(uri, "@")
	if !ok {
		user, host = "", uri
	}
	host, _, _ = strings.Cut(host, ";")
	host, _, _ = strings.Cut(host, ":")
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	user, _, _ = strings.Cut(user, ";")
	name, _, ok := strings.Cut(v, "<")
	if !ok {
		name = ""
	}
	return strings.EqualFold(user, "anonymous") || strings.HasSuffix(host, ".invalid") ||
		strings.EqualFold(strings.Trim(strings.TrimSpace(name), `"`), "anonymous")
}

// remotePartyHides reads the privacy parameter of a Remote-Party-ID header.
func remotePartyHides(v string) bool {
	_, params, _ := strings.Cut(v, ">")
	for _, p := range strings.Split(params, ";") {
		k, val, _ := strings.Cut(p, "=")
		if !strings.EqualFold(strings.TrimSpace(k), "privacy") {
			continue
		}
		val = strings.ToLower(strings.Trim(strings.TrimSpace(val), `"`))
		if strings.HasPrefix(val, "full") || strings.HasPrefix(val, "uri") {
			return true
		}
	}
	return false
}
