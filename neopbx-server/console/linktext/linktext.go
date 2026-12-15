// Package linktext says whether a text holds a link: a web or mail
// address, a host name, an IP address, a scheme. A text that ends up in a
// sign-in or security mail (a template, a person's name, a token's name,
// the mail sender's name) may not hold one, so a mail never carries a
// link but the server's own (decisions P148a, P151, P151a). It is a leaf
// package: the mail service, the accounts, the tokens and the templates
// all use it.
package linktext

import (
	"regexp"
	"unicode"
)

// link finds what a mail program shows as a link: a scheme with //, the
// schemes that open a program without one, www., an address with @, a
// host name (labels with a top-level name of two letters or more) and an
// IP address.
var link = regexp.MustCompile(`(?i)[a-z][a-z0-9+.\-]*://|\b(?:mailto|tel|sms|sip|sips|callto|xmpp|javascript|data|file|ftp):|\bwww\.|[\p{L}\p{N}._%+\-]@[\p{L}\p{N}\-]|[\p{L}\p{N}\-]+\.[\p{L}\p{N}\-]*\p{L}[\p{L}\-]*\p{L}|\b\d{1,3}(?:\.\d{1,3}){3}\b|\[[0-9a-f:]*:[0-9a-f:]*\]`)

// Has reports whether a text holds a link. Invisible format characters (a
// zero-width space, a soft hyphen) are dropped first, and a full-width or
// ideographic dot between Latin letters or digits reads as ".", as
// browsers take it, so "elsewhere\u200b.example" counts as the address it
// shows.
func Has(text string) bool {
	return link.MatchString(plain(text))
}

// Free is text, or fallback when text holds a link: what a mail shows of
// a stored value from before a link was refused.
func Free(text, fallback string) string {
	if Has(text) {
		return fallback
	}
	return text
}

// plain drops invisible format characters and maps look-alike dots inside
// a Latin word to ".". A sentence's ideographic full stop stays.
func plain(text string) string {
	rs := make([]rune, 0, len(text))
	for _, r := range text {
		if !unicode.Is(unicode.Cf, r) {
			rs = append(rs, r)
		}
	}
	latin := func(r rune) bool { return r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-') }
	for i, r := range rs {
		if (r == '\uFF0E' || r == '\u3002' || r == '\uFF61') && i > 0 && i < len(rs)-1 && latin(rs[i-1]) && latin(rs[i+1]) {
			rs[i] = '.'
		}
	}
	return string(rs)
}
