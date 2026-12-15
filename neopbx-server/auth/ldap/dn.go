package ldap

import (
	"sort"
	"strconv"
	"strings"
	"unicode"

	ldapv3 "github.com/go-ldap/ldap/v3"
	"golang.org/x/text/unicode/norm"
)

// A directory may hand back the DN of one entry in more than one
// spelling. SameDN compares them as the directory compares names
// (RFC 4517 caseIgnoreMatch with the string preparation of RFC 4518), as
// far as that never lets two entries a directory keeps apart match:
//
//   - an attribute type in any letter case, by its RFC 4519 name, alias or
//     OID (cn, commonName and 2.5.4.3 are one type);
//   - a value in any letter case (simple case folding, as strings.EqualFold),
//     escaped or not, in either Unicode form of an accented letter (NFC);
//   - leading and trailing spaces of a value (an escaped "\20" too) do not
//     count; spaces inside it do;
//   - the attributes of a multi-valued RDN in any order;
//   - spaces between the parts of the DN do not count.
//
// Everything else counts: the parts, their order, their types and values.

// attributeTypes maps the names, aliases and OIDs of the naming attributes
// of RFC 4519 (and uid, dc of RFC 4519 too) to one name.
var attributeTypes = map[string]string{
	"cn": "cn", "commonname": "cn", "2.5.4.3": "cn",
	"sn": "sn", "surname": "sn", "2.5.4.4": "sn",
	"serialnumber": "serialnumber", "2.5.4.5": "serialnumber",
	"c": "c", "countryname": "c", "2.5.4.6": "c",
	"l": "l", "localityname": "l", "2.5.4.7": "l",
	"st": "st", "stateorprovincename": "st", "2.5.4.8": "st",
	"street": "street", "streetaddress": "street", "2.5.4.9": "street",
	"o": "o", "organizationname": "o", "2.5.4.10": "o",
	"ou": "ou", "organizationalunitname": "ou", "2.5.4.11": "ou",
	"title": "title", "2.5.4.12": "title",
	"name": "name", "2.5.4.41": "name",
	"givenname": "givenname", "2.5.4.42": "givenname",
	"initials": "initials", "2.5.4.43": "initials",
	"generationqualifier": "generationqualifier", "2.5.4.44": "generationqualifier",
	"dnqualifier": "dnqualifier", "2.5.4.46": "dnqualifier",
	"uid": "uid", "userid": "uid", "0.9.2342.19200300.100.1.1": "uid",
	"dc": "dc", "domaincomponent": "dc", "0.9.2342.19200300.100.1.25": "dc",
}

// attributeType is the one name of an attribute type.
func attributeType(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	if strings.HasPrefix(t, "oid.") {
		t = t[len("oid."):]
	}
	if n, ok := attributeTypes[t]; ok {
		return n
	}
	return t
}

// foldValue is the one spelling of a value: NFC, without leading and
// trailing spaces, each letter as the smallest of its simple case folds.
func foldValue(v string) string {
	v = strings.Trim(norm.NFC.String(v), " ")
	var b strings.Builder
	for _, r := range v {
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if f < least {
				least = f
			}
		}
		b.WriteRune(least)
	}
	return b.String()
}

// canonicalDN is the one spelling of a DN, false when it does not parse or
// is empty. Types and values are quoted, so no value can pass for a
// separator.
func canonicalDN(s string) (string, bool) {
	d, err := ldapv3.ParseDN(s)
	if err != nil || d == nil || len(d.RDNs) == 0 {
		return "", false
	}
	parts := make([]string, len(d.RDNs))
	for i, rdn := range d.RDNs {
		if len(rdn.Attributes) == 0 {
			return "", false
		}
		attrs := make([]string, len(rdn.Attributes))
		for j, a := range rdn.Attributes {
			attrs[j] = strconv.Quote(attributeType(a.Type)) + "=" + strconv.Quote(foldValue(a.Value))
		}
		sort.Strings(attrs)
		parts[i] = strings.Join(attrs, "+")
	}
	return strings.Join(parts, ","), true
}

// DNKey is the one spelling two DNs of the same entry share (SameDN): the
// key the server keeps a directory account's DN unique by. "" for an empty
// DN; one that does not parse is its own key, letter case aside.
func DNKey(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	if c, ok := canonicalDN(s); ok {
		return c
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// SameDN reports whether two DNs name the same entry (see above). An empty
// DN names no entry; one that does not parse is the same only as one
// spelled alike, letter case aside.
func SameDN(a, b string) bool {
	// Spaces around the DN are not trimmed before it is parsed: the last
	// one may be escaped ("cn=lea\ "), and the parser drops the others
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	ca, okA := canonicalDN(a)
	cb, okB := canonicalDN(b)
	if !okA || !okB {
		return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
	}
	return ca == cb
}
