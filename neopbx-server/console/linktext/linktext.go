// Package linktext says whether a text holds a link. It has two rules.
// The texts of sign-in and security mails (templates, P148a) may hold
// nothing that reads as an address: a web or mail address, a host name,
// an IP address, a scheme (Has). A name that ends up in such a mail (a
// person's name, a token's name, the mail sender's name, a name the
// server builds) may hold nothing a mail program turns into a link: a
// scheme, www., or a host followed by a path (InName); plain dotted names
// such as "J.Robert" or "backup.sh" stay (decisions P151a, P151b). A
// mail shows a token's, a client's or a device's name only when it holds
// nothing a mail program may link (InMail, decision P151c). It is a leaf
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

// nameLink finds what a mail program turns into a link in a name: a
// scheme with //, the schemes that open a program without one, www., and
// a host name followed by a path.
var nameLink = regexp.MustCompile(`(?i)[a-z][a-z0-9+.\-]*://|\b(?:mailto|tel|sms|sip|sips|callto|xmpp|javascript):|\bwww\.|[\p{L}\p{N}\-]+(?:\.[\p{L}\p{N}\-]+)+/`)

// InName reports whether a name holds what a mail program turns into a
// link, after the same clean-up as Has.
func InName(text string) bool {
	return nameLink.MatchString(plain(text))
}

// FreeName is the name, or fallback when it holds a link (InName): what a
// mail shows of a name stored before the rule, or of a name the server
// builds from someone else's text.
func FreeName(text, fallback string) string {
	if InName(text) {
		return fallback
	}
	return text
}

// mailLink finds, beyond Has, what a mail program may link in a name: an
// @ anywhere, a bracketed address, and digits with dots.
var mailLink = regexp.MustCompile(`@|<[^<>]*[.:/@][^<>]*>|\[[^\[\]]*[.:][^\[\]]*\]|\d+(?:\.\d+)+`)

// InMail reports whether a mail must leave a free name out: a token's, a
// client's or a device's name that holds anything a mail program may link
// (Has: a scheme, www., a host-shaped word with a dot and whatever follows
// it, an IP address), an @, a bracketed address or digits with dots. The
// mail then says "a token" or "a client" instead. It is stricter than the
// rule at save (InName), which keeps names like "backup.sh" and "v1.2".
func InMail(text string) bool {
	return Has(text) || mailLink.MatchString(plain(text))
}

// Has reports whether a text holds a link. Invisible format characters (a
// zero-width space, a soft hyphen) are dropped first, and a full-width or
// ideographic dot between Latin letters or digits reads as ".", as
// browsers take it, so "elsewhere\u200b.example" counts as the address it
// shows.
func Has(text string) bool {
	return link.MatchString(plain(text))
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
