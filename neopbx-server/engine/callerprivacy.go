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
	// Hidden: the caller withholds their number, whatever the line passes on.
	Hidden bool
	// Unsure: Asterisk did not say whether the caller hides their number.
	// They count as hidden, and the call is not refused for it.
	Unsure bool
}

// outsideCaller reads who calls from a line, once, before anything else
// does. A caller who withholds their number is nobody here: the record, the
// live call, the lookup, the blocks, the rules and the phones all take the
// caller from this, and Asterisk's channel forgets the number and the name
// too, for what Asterisk shows itself.
//
// The number is not even matched against the blocks and the rules for it: a
// block of a number would otherwise tell who the hidden caller is.
func (c *Call) outsideCaller(ch asterisk.Channel) outsideCaller {
	hidden, sure := true, true
	if !strings.EqualFold(ch.Caller.Number, "anonymous") {
		hidden, sure = c.hidesNumber(ch.ID)
	}
	if !hidden {
		return outsideCaller{Party: ch.Caller}
	}
	c.rec.From = Party{}
	c.Do("hide the caller", func(ctx context.Context, p asterisk.Port) error {
		if err := p.SetVariable(ctx, ch.ID, "CALLERID(num)", "anonymous"); err != nil {
			return err
		}
		return p.SetVariable(ctx, ch.ID, "CALLERID(name)", "")
	})
	return outsideCaller{Hidden: true, Unsure: !sure}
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
// ok is false when Asterisk did not answer; the caller counts as hidden then.
func (c *Call) hidesNumber(id asterisk.ChannelID) (hidden, ok bool) {
	read := func(name string) string {
		var v string
		c.Do("read the caller's privacy", func(ctx context.Context, p asterisk.Port) error {
			var err error
			v, err = p.Variable(ctx, id, name)
			return err
		})
		return v
	}
	// Every channel has a presentation; a header that is not there reads
	// as "".
	pres := read("CALLERID(num-pres)")
	if pres == "" {
		return true, false
	}
	return !strings.HasPrefix(pres, "allowed") || privacyHides(read("PJSIP_HEADER(read,Privacy)")) ||
		fromHides(read("PJSIP_HEADER(read,From)")) || remotePartyHides(read("PJSIP_HEADER(read,Remote-Party-ID)")), true
}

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
