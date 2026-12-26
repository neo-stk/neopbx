package ldap

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	ldapv3 "github.com/go-ldap/ldap/v3"
)

// An entry's DN changes when it or a container above it is renamed or
// moved, and a DN can be taken by a new entry after the old one was
// deleted. What follows an entry through both is its unique id, an
// attribute the directory gives every entry once and never changes:
// entryUUID (RFC 4530: OpenLDAP, 389 Directory Server, and others) or
// objectGUID (Active Directory). Config.AttrEntryID names the attribute;
// empty, the first of DetectedIDAttrs an entry has is used.
//
// An id is kept as "<attribute in lower case>:<value>": a text value in
// lower case, a binary one (objectGUID, and every attribute whose name
// ends in "guid", as eDirectory's GUID) as hex. An entry without the
// attribute has the id "", and is followed by its DN alone.

// DetectedIDAttrs are the attributes of an entry's unique id that are
// looked for when none is set.
var DetectedIDAttrs = []string{"entryUUID", "objectGUID"}

// idAttrs are the id attributes to ask for.
func (c Config) idAttrs() []string {
	if a := strings.TrimSpace(c.AttrEntryID); a != "" {
		return []string{a}
	}
	return DetectedIDAttrs
}

// binaryID reports whether the attribute's values are bytes rather than
// text.
func binaryID(attr string) bool {
	return strings.HasSuffix(strings.ToLower(attr), "guid")
}

// EntryID is the unique id of an entry, "" when it has none of the
// attributes.
func (c Config) EntryID(e *ldapv3.Entry) string {
	for _, attr := range c.idAttrs() {
		raw := e.GetEqualFoldRawAttributeValue(attr)
		if len(raw) == 0 {
			continue
		}
		name := strings.ToLower(attr)
		if binaryID(attr) || !utf8.Valid(raw) {
			return name + ":" + hex.EncodeToString(raw)
		}
		v := strings.ToLower(strings.TrimSpace(string(raw)))
		if v == "" {
			continue
		}
		return name + ":" + v
	}
	return ""
}

// IDAttribute is the attribute of an id ("entryuuid"), "" for none.
func IDAttribute(id string) string {
	attr, _, _ := strings.Cut(id, ":")
	if !strings.Contains(id, ":") {
		return ""
	}
	return attr
}

// idFilter is the filter item that finds the entry of an id, false for
// an id that is not one.
func idFilter(id string) (string, bool) {
	attr, value, ok := strings.Cut(id, ":")
	if !ok || attr == "" || value == "" || strings.ContainsAny(attr, "()=*\\ ") {
		return "", false
	}
	// Every byte escaped, which a filter allows for any value (RFC 4515)
	item := func(raw []byte) string {
		var sb strings.Builder
		for _, b := range raw {
			fmt.Fprintf(&sb, "\\%02x", b)
		}
		return "(" + attr + "=" + sb.String() + ")"
	}
	b, err := hex.DecodeString(value)
	if binaryID(attr) {
		if err != nil || len(b) == 0 {
			return "", false
		}
		return item(b), true
	}
	// EntryID keeps bytes that are no text as hex whatever the attribute
	// (objectSid); a text that reads as such hex may be meant as well
	if err == nil && !utf8.Valid(b) {
		return "(|" + item(b) + item([]byte(value)) + ")", true
	}
	return item([]byte(value)), true
}

// SameKindOfID reports whether two ids are of one attribute, so that
// comparing them says whether they are one entry.
func SameKindOfID(a, b string) bool {
	return a != "" && b != "" && IDAttribute(a) == IDAttribute(b)
}

// adDisabled is the ACCOUNTDISABLE flag of Active Directory's
// userAccountControl.
const adDisabled = 0x2

// EntryState is what the directory said about one entry.
type EntryState int

const (
	// EntryHere: the user filter finds the entry and it is not disabled.
	EntryHere EntryState = iota
	// EntryMissing: the directory has no object of the DN, and none of
	// the entry's id under the base DN (when it has an id).
	EntryMissing
	// EntryDisabled: Active Directory marks the entry disabled
	// (userAccountControl).
	EntryDisabled
	// EntryUnclear: the search found nothing without saying the entry is
	// gone: the user filter does not find it (a filter changed by mistake
	// looks the same), the entry is outside the base DN (as when the base
	// DN changed), a referral that is not followed, a malformed DN, two
	// entries of one id.
	EntryUnclear
	// EntryReplaced: the DN holds an entry of another id, and the
	// entry's own id is nowhere under the base DN: a new entry was made
	// in the place of one that was deleted, which may be another person.
	EntryReplaced
	// EntryUnchecked: the directory refused the search for this entry (a
	// right the service account lacks, a limit, an error) while it
	// answered others.
	EntryUnchecked
)

// EntryRef is an entry as an account keeps it: its DN, its id ("" for
// none) and the account's name. An entry of the id under another DN whose
// name attribute gives another name is not taken for the account's
// (EntryUnclear): the id may be an attribute people can write.
type EntryRef struct {
	DN, ID, Name string
}

// EntryAnswer is what the directory said about an entry.
type EntryAnswer struct {
	State EntryState
	// DN is where the entry is: the DN asked for, or where its id was
	// found when the entry moved (EntryHere and EntryDisabled only).
	DN string
	// ID is the id of the entry the answer is about: of the entry found,
	// or of the one in the DN's place (EntryReplaced). "" when the
	// directory gave none.
	ID string
	// Err is the directory's refusal (EntryUnchecked).
	Err error
}

// Moved reports whether the entry was found under another DN.
func (a EntryAnswer) Moved(ref EntryRef) bool {
	return (a.State == EntryHere || a.State == EntryDisabled) && a.DN != "" && !SameDN(a.DN, ref.DN)
}

// underBase reports whether dn is the base DN or below it, where a
// password sign-in searches; an empty base holds everything.
func underBase(base, dn string) bool {
	if strings.TrimSpace(base) == "" {
		return true
	}
	b, err := ldapv3.ParseDN(base)
	if err != nil {
		return false
	}
	d, err := ldapv3.ParseDN(dn)
	if err != nil {
		return false
	}
	return b.EqualFold(d) || b.AncestorOfFold(d)
}

// refused reports whether err is the directory's own answer to one
// search (a result code it sent), as against a connection that failed.
func refused(err error) bool {
	var e *ldapv3.Error
	return errors.As(err, &e) && e.ResultCode != 0 && e.ResultCode < ldapv3.ErrorNetwork
}

// stateOf is EntryHere or EntryDisabled by the entry's userAccountControl.
func stateOf(e *ldapv3.Entry) EntryState {
	if v := e.GetEqualFoldAttributeValue("userAccountControl"); v != "" {
		if flags, err := strconv.ParseInt(v, 10, 64); err == nil && flags&adDisabled != 0 {
			return EntryDisabled
		}
	}
	return EntryHere
}

// EntryStates asks the directory for each entry over one connection:
//
//  1. The DN, by a search of that object with the user filter. When the
//     filter finds it and its id is the one asked for (or either has
//     none, or they are of different attributes), that is the answer.
//  2. Otherwise, for an entry with an id, its id under the base DN, with
//     the user filter: found, the entry moved (the answer's DN). An
//     entry of the id that the filter does not find, or whose name is not
//     the account's, is EntryUnclear.
//  3. Not found anywhere: EntryMissing when the DN had no object,
//     EntryReplaced when the DN holds an entry of another id.
//
// A DN outside the base DN is EntryUnclear unless its id is found under
// the base. A search the directory refused is EntryUnchecked for that
// entry, and the others are still asked. ErrDirectory (wrapped) when the
// connection failed, so a directory that cannot be reached never counts
// as an answer.
func EntryStates(ctx context.Context, c Config, d Dialer, refs []EntryRef) ([]EntryAnswer, error) {
	out := make([]EntryAnswer, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	c = c.Defaults()
	conn, err := serviceConn(ctx, c, d)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	filter := "(objectClass=*)"
	if c.DirectBindDN == "" {
		filter = strings.ReplaceAll(c.UserFilter, "{username}", "*")
	}
	attrs := append([]string{"userAccountControl", c.AttrUsername}, c.idAttrs()...)
	for i, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a, err := entryState(conn, c, filter, attrs, ref)
		if err != nil {
			return nil, ended(ctx, fmt.Errorf("%w: search: %w", ErrDirectory, err))
		}
		out[i] = a
	}
	return out, nil
}

// entryState asks for one entry (EntryStates); an error only for a
// connection that failed.
func entryState(conn *ldapv3.Conn, c Config, filter string, attrs []string, ref EntryRef) (EntryAnswer, error) {
	timeout := int(c.Timeout.Seconds())
	if strings.TrimSpace(ref.DN) == "" {
		return EntryAnswer{State: EntryUnclear}, nil
	}
	// What the DN holds: missing, another entry, or outside the base
	const (
		atOutside = iota
		atMissing
		atOther
	)
	at, other := atOutside, ""
	if c.DirectBindDN != "" || underBase(c.BaseDN, ref.DN) {
		sr, err := conn.Search(ldapv3.NewSearchRequest(ref.DN, ldapv3.ScopeBaseObject, ldapv3.NeverDerefAliases, 1,
			timeout, false, filter, attrs, nil))
		switch {
		case ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultNoSuchObject):
			at = atMissing
		case ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultInvalidDNSyntax), ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultReferral):
			return EntryAnswer{State: EntryUnclear}, nil
		case refused(err):
			return EntryAnswer{State: EntryUnchecked, Err: err}, nil
		case err != nil:
			return EntryAnswer{}, err
		case len(sr.Entries) != 1:
			// The user filter does not find it
			return EntryAnswer{State: EntryUnclear}, nil
		default:
			e := sr.Entries[0]
			got := c.EntryID(e)
			if !SameKindOfID(got, ref.ID) || got == ref.ID {
				return EntryAnswer{State: stateOf(e), DN: ref.DN, ID: got}, nil
			}
			at, other = atOther, got
		}
	}
	idf, ok := idFilter(ref.ID)
	if !ok || strings.TrimSpace(c.BaseDN) == "" {
		if at == atMissing {
			return EntryAnswer{State: EntryMissing}, nil
		}
		return EntryAnswer{State: EntryUnclear}, nil
	}
	// The entry's id under the base, as the user filter finds people
	sr, err := conn.Search(ldapv3.NewSearchRequest(c.BaseDN, ldapv3.ScopeWholeSubtree, ldapv3.NeverDerefAliases, 2,
		timeout, false, "(&"+filter+idf+")", attrs, nil))
	switch {
	case ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultNoSuchObject), ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultReferral),
		ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultSizeLimitExceeded):
		// No base, a base elsewhere, or two entries of one id
		return EntryAnswer{State: EntryUnclear}, nil
	case refused(err):
		return EntryAnswer{State: EntryUnchecked, Err: err}, nil
	case err != nil:
		return EntryAnswer{}, err
	case len(sr.Entries) == 1:
		e := sr.Entries[0]
		if name := accountName(e.GetEqualFoldAttributeValue(c.AttrUsername), ""); name != "" && ref.Name != "" && name != ref.Name {
			// Another name under another DN: not the account's entry
			return EntryAnswer{State: EntryUnclear}, nil
		}
		return EntryAnswer{State: stateOf(e), DN: e.DN, ID: ref.ID}, nil
	case len(sr.Entries) > 1:
		return EntryAnswer{State: EntryUnclear}, nil
	}
	// Not one the user filter finds: is there an entry of the id at all?
	sr, err = conn.Search(ldapv3.NewSearchRequest(c.BaseDN, ldapv3.ScopeWholeSubtree, ldapv3.NeverDerefAliases, 1,
		timeout, false, idf, []string{"1.1"}, nil))
	switch {
	case refused(err) && !ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultSizeLimitExceeded):
		return EntryAnswer{State: EntryUnchecked, Err: err}, nil
	case err != nil && !refused(err):
		return EntryAnswer{}, err
	case err != nil || len(sr.Entries) > 0:
		return EntryAnswer{State: EntryUnclear}, nil
	}
	switch at {
	case atMissing:
		return EntryAnswer{State: EntryMissing}, nil
	case atOther:
		return EntryAnswer{State: EntryReplaced, DN: ref.DN, ID: other}, nil
	}
	return EntryAnswer{State: EntryUnclear}, nil
}
