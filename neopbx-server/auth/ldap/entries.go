package ldap

import (
	"context"
	"fmt"
	"strings"

	ldapv3 "github.com/go-ldap/ldap/v3"
)

// MaxCandidates caps the entries Candidates reads.
const MaxCandidates = 50

// Candidates are the DNs of the entries that sign in to the account of a
// name. In search mode they are the entries the user filter finds for any
// typed name whose name attribute is that name, and the ones it finds for
// the name itself that have no name attribute; with a direct bind, the
// DN the name makes. ErrDirectory (wrapped) when the directory failed.
func Candidates(ctx context.Context, c Config, d Dialer, username string) ([]string, error) {
	c = c.Defaults()
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" {
		return nil, nil
	}
	if c.DirectBindDN != "" {
		return []string{strings.ReplaceAll(c.DirectBindDN, "{username}", ldapv3.EscapeDN(username))}, nil
	}
	conn, err := serviceConn(ctx, c, d)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	var out []string
	add := func(dn string) {
		for _, have := range out {
			if SameDN(have, dn) {
				return
			}
		}
		out = append(out, dn)
	}
	anyone := strings.ReplaceAll(c.UserFilter, "{username}", "*")
	byName := "(&" + anyone + "(" + c.AttrUsername + "=" + ldapv3.EscapeFilter(username) + "))"
	typed := strings.ReplaceAll(c.UserFilter, "{username}", ldapv3.EscapeFilter(username))
	for _, filter := range []string{byName, typed} {
		sr, err := conn.Search(ldapv3.NewSearchRequest(c.BaseDN, ldapv3.ScopeWholeSubtree, ldapv3.NeverDerefAliases,
			MaxCandidates, int(c.Timeout.Seconds()), false, filter, []string{c.AttrUsername}, nil))
		if err != nil && !ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultSizeLimitExceeded) {
			return nil, ended(ctx, fmt.Errorf("%w: search: %w", ErrDirectory, err))
		}
		if sr == nil {
			continue
		}
		for _, e := range sr.Entries {
			// The name the entry signs in as: its name attribute, else
			// the typed one
			if name := accountName(e.GetEqualFoldAttributeValue(c.AttrUsername), username); name == username {
				add(e.DN)
			}
		}
	}
	return out, nil
}

// EntryName is the account name an entry signs in as ("" when it has no
// name attribute, so the typed name counts) and the entry's id ("" for
// none), and false when the directory has no such entry or the user
// filter never finds it.
func EntryName(ctx context.Context, c Config, d Dialer, dn string) (name, id string, found bool, err error) {
	c = c.Defaults()
	conn, err := serviceConn(ctx, c, d)
	if err != nil {
		return "", "", false, err
	}
	defer conn.Close()
	filter := "(objectClass=*)"
	if c.DirectBindDN == "" {
		filter = strings.ReplaceAll(c.UserFilter, "{username}", "*")
	}
	sr, err := conn.Search(ldapv3.NewSearchRequest(dn, ldapv3.ScopeBaseObject, ldapv3.NeverDerefAliases, 1,
		int(c.Timeout.Seconds()), false, filter, append([]string{c.AttrUsername}, c.idAttrs()...), nil))
	if ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultNoSuchObject) || ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultInvalidDNSyntax) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, ended(ctx, fmt.Errorf("%w: search: %w", ErrDirectory, err))
	}
	if len(sr.Entries) != 1 {
		return "", "", false, nil
	}
	e := sr.Entries[0]
	return accountName(e.GetEqualFoldAttributeValue(c.AttrUsername), ""), c.EntryID(e), true, nil
}

// Photos reads the photo of each entry over one connection and hands it to
// each, one at a time so that they are never all in memory; nil for an
// entry without one. An entry that is not at its DN, has another id than
// the ref's, or that the directory refuses, is left out. ErrDirectory
// (wrapped) when the connection failed.
func Photos(ctx context.Context, c Config, d Dialer, refs []EntryRef, each func(i int, photo []byte)) error {
	if len(refs) == 0 {
		return nil
	}
	c = c.Defaults()
	conn, err := serviceConn(ctx, c, d)
	if err != nil {
		return err
	}
	defer conn.Close()
	attrs := append(append([]string{}, c.idAttrs()...), photoAttributes...)
	for i, ref := range refs {
		if err := ctx.Err(); err != nil {
			return err
		}
		sr, err := conn.Search(ldapv3.NewSearchRequest(ref.DN, ldapv3.ScopeBaseObject, ldapv3.NeverDerefAliases, 1,
			int(c.Timeout.Seconds()), false, "(objectClass=*)", attrs, nil))
		switch {
		case refused(err):
			continue
		case err != nil:
			return ended(ctx, fmt.Errorf("%w: search: %w", ErrDirectory, err))
		case len(sr.Entries) != 1:
			continue
		}
		if got := c.EntryID(sr.Entries[0]); SameKindOfID(got, ref.ID) && got != ref.ID {
			continue
		}
		each(i, photoOf(sr.Entries[0]))
	}
	return nil
}

// serviceConn connects and binds the service account, where there is one.
func serviceConn(ctx context.Context, c Config, d Dialer) (*ldapv3.Conn, error) {
	conn, err := connect(ctx, c, d)
	if err != nil {
		return nil, ended(ctx, err)
	}
	if c.BindDN != "" {
		if err := conn.Bind(c.BindDN, c.BindPassword); err != nil {
			conn.Close()
			return nil, fmt.Errorf("%w: the service account's bind: %w", ErrDirectory, err)
		}
	}
	return conn, nil
}
