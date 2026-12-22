package ldap

import (
	"context"
	"fmt"
	"strings"

	ldapv3 "github.com/go-ldap/ldap/v3"
)

// peoplePage is how many entries People asks for at once: Active Directory
// answers at most 1000 to one search.
const peoplePage = 500

// Listed is an entry the user filter finds, as People reads it.
type Listed struct {
	Person
	// Disabled: Active Directory marks the entry disabled.
	Disabled bool
	// IsPerson: the entry's object classes say it is a person's. The user
	// filter with any name finds more than people in some directories: in
	// Active Directory groups and computers have a sAMAccountName too.
	IsPerson bool
	// GroupsUnknown: the group search for this person failed, so an empty
	// list of groups proves nothing.
	GroupsUnknown bool
}

// personClasses are object classes of people, and otherClasses those of
// things that carry one of them too (a computer in Active Directory is a
// "user").
var (
	personClasses = []string{"person", "organizationalperson", "inetorgperson", "user", "posixaccount", "account"}
	otherClasses  = []string{"computer", "group", "groupofnames", "groupofuniquenames", "posixgroup", "organizationalunit",
		"msds-managedserviceaccount", "msds-groupmanagedserviceaccount"}
)

func isPerson(classes []string) bool {
	is := false
	for _, c := range classes {
		c = strings.ToLower(strings.TrimSpace(c))
		for _, other := range otherClasses {
			if c == other {
				return false
			}
		}
		for _, p := range personClasses {
			is = is || c == p
		}
	}
	return is
}

// CanList reports whether the settings let the server list the directory's
// people: with a direct bind it only ever reads the person who signs in.
func (c Config) CanList() bool {
	return c.DirectBindDN == "" && strings.TrimSpace(c.BaseDN) != ""
}

// People lists every entry the user filter finds for any name, without
// photos; withGroups also reads each one's groups, as a sign-in does. It
// answers all of them or an error, never a part: ErrDirectory (wrapped) when
// any page of the search failed.
func People(ctx context.Context, c Config, d Dialer, withGroups bool) ([]Listed, error) {
	c = c.Defaults()
	if !c.CanList() {
		return nil, fmt.Errorf("%w: a direct bind cannot list people", ErrDirectory)
	}
	conn, err := serviceConn(ctx, c, d)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	attrs := append([]string{c.AttrUsername, c.AttrEmail, c.AttrName, "memberOf", "objectClass", "userAccountControl"}, c.idAttrs()...)
	sr, err := conn.SearchWithPaging(ldapv3.NewSearchRequest(c.BaseDN, ldapv3.ScopeWholeSubtree, ldapv3.NeverDerefAliases, 0,
		int(c.Timeout.Seconds()), false, strings.ReplaceAll(c.UserFilter, "{username}", "*"), attrs, nil), peoplePage)
	if err != nil {
		return nil, ended(ctx, fmt.Errorf("%w: search: %w", ErrDirectory, err))
	}
	out := make([]Listed, 0, len(sr.Entries))
	for _, e := range sr.Entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		l := Listed{Person: Person{DN: e.DN}, Disabled: stateOf(e) == EntryDisabled, IsPerson: isPerson(e.GetEqualFoldAttributeValues("objectClass"))}
		fill(&l.Person, e, c, "")
		if l.Username == "" {
			// No name to sign in with
			continue
		}
		if withGroups {
			if err := searchGroups(conn, c, &l.Person); err != nil {
				if !refused(err) {
					return nil, ended(ctx, fmt.Errorf("%w: group search: %w", ErrDirectory, err))
				}
				l.GroupsUnknown = true
			}
		}
		out = append(out, l)
	}
	return out, nil
}
