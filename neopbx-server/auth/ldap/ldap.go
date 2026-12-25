// Package ldap signs people in against an LDAP directory or Active
// Directory: the service account binds and searches for the person, then
// the person's own bind checks the password. Without a service account a
// DN template is bound directly. Groups come from memberOf or a group
// search. The connection is plain, StartTLS or LDAPS; certificates are
// verified unless the admin turned that off, against the system's
// authorities and an optional CA the admin added.
//
// Every sign-in opens its own connection through the dialer it is given,
// which console/identity builds with console/ssrfguard. Mapping groups to
// roles and departments is console/identity's.
package ldap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	ldapv3 "github.com/go-ldap/ldap/v3"
)

// The ways of securing the connection.
const (
	SecurityNone     = "none"
	SecurityStartTLS = "starttls"
	SecurityLDAPS    = "ldaps"
)

// Config is one directory.
type Config struct {
	Host string
	Port int
	// Security is SecurityNone, SecurityStartTLS or SecurityLDAPS.
	Security string
	// SkipVerify turns certificate verification off (never by default).
	SkipVerify bool
	// CACertificate is a PEM certificate of an authority the directory's
	// certificate may chain to, besides the system's.
	CACertificate string
	// BindDN and BindPassword are the service account; empty for an
	// anonymous search or a direct bind.
	BindDN       string
	BindPassword string
	// BaseDN is where people are searched.
	BaseDN string
	// UserFilter finds a person, {username} standing for the typed name;
	// default (sAMAccountName={username}).
	UserFilter string
	// DirectBindDN, when set, is bound directly with {username} in it and
	// no search runs.
	DirectBindDN string
	// The attributes of the name, e-mail address and display name.
	AttrUsername, AttrEmail, AttrName string
	// GroupBaseDN and GroupFilter find a person's groups when the entry
	// has no memberOf; {dn} and {username} stand for the person.
	GroupBaseDN string
	GroupFilter string
	// AttrGroupName is the attribute of a group's name (default cn).
	AttrGroupName string
	// AttrEntryID is the attribute of an entry's unique id; empty finds
	// entryUUID or objectGUID (entryid.go).
	AttrEntryID string
	// Timeout is the connect and request timeout (default 10 seconds).
	Timeout time.Duration
}

// Defaults fills the empty fields with their defaults.
func (c Config) Defaults() Config {
	if c.Port == 0 {
		c.Port = 389
		if c.Security == SecurityLDAPS {
			c.Port = 636
		}
	}
	if c.Security == "" {
		c.Security = SecurityStartTLS
	}
	if c.UserFilter == "" {
		c.UserFilter = "(sAMAccountName={username})"
	}
	if c.AttrUsername == "" {
		c.AttrUsername = "sAMAccountName"
	}
	if c.AttrEmail == "" {
		c.AttrEmail = "mail"
	}
	if c.AttrName == "" {
		c.AttrName = "displayName"
	}
	if c.AttrGroupName == "" {
		c.AttrGroupName = "cn"
	}
	if c.Timeout <= 0 {
		c.Timeout = 10 * time.Second
	}
	return c
}

// Person is someone the directory knows.
type Person struct {
	// Username is the entry's name attribute, else the typed name, both
	// lower-cased and trimmed: a directory matches names without regard
	// to case, so every spelling is one account.
	Username string
	DN       string
	// EntryID is the entry's unique id (Config.EntryID), "" when the
	// directory gives none.
	EntryID     string
	Email       string
	DisplayName string
	// Groups are the DNs of the person's groups; GroupNames the group
	// name attribute of the groups a group search found.
	Groups     []string
	GroupNames []string
	// GroupsErr is why the groups could not be read, nil when they are
	// known: an empty list of groups proves nothing then.
	GroupsErr error
	// Photo is the entry's thumbnailPhoto, else its jpegPhoto; nil when
	// it has neither.
	Photo []byte
}

// photoAttributes are the attributes of a person's photo, the first one
// set wins: Active Directory's small thumbnailPhoto, then jpegPhoto.
var photoAttributes = []string{"thumbnailPhoto", "jpegPhoto"}

// The refusals.
var (
	// ErrCredentials: no such person or a wrong password.
	ErrCredentials = errors.New("ldap: wrong username or password")
	// ErrDirectory: the directory could not be reached or refused the
	// service account.
	ErrDirectory = errors.New("ldap: the directory did not answer as expected")
	// ErrGroups is an ErrDirectory of Test: the person was found, and the
	// search of their groups failed.
	ErrGroups = errors.New("group search")
)

// Dialer opens the TCP connection; console/identity passes ssrfguard's.
type Dialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

// tlsConfig is the TLS configuration of the directory.
func tlsConfig(c Config) (*tls.Config, error) {
	tc := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: c.SkipVerify} //nolint:gosec // an admin's explicit choice, off by default
	if strings.TrimSpace(c.CACertificate) != "" {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(c.CACertificate)) {
			return nil, fmt.Errorf("%w: the CA certificate is no PEM certificate", ErrDirectory)
		}
		tc.RootCAs = pool
	}
	return tc, nil
}

// CheckCACertificate reports whether text is one or more PEM certificates.
func CheckCACertificate(text string) bool {
	return x509.NewCertPool().AppendCertsFromPEM([]byte(text))
}

// connect opens the connection, with TLS as configured.
func connect(ctx context.Context, c Config, d Dialer) (*ldapv3.Conn, error) {
	timeout := c.Timeout
	if deadline, ok := ctx.Deadline(); ok {
		if left := time.Until(deadline); left < timeout {
			timeout = max(left, time.Millisecond)
		}
	}
	tc, err := tlsConfig(c)
	if err != nil {
		return nil, err
	}
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	raw, err := d.DialContext(dctx, "tcp", net.JoinHostPort(c.Host, strconv.Itoa(c.Port)))
	if err != nil {
		return nil, fmt.Errorf("%w: connect: %w", ErrDirectory, err)
	}
	if c.Security == SecurityLDAPS {
		tlsConn := tls.Client(raw, tc)
		_ = tlsConn.SetDeadline(time.Now().Add(timeout))
		if err := tlsConn.HandshakeContext(dctx); err != nil {
			_ = raw.Close()
			return nil, fmt.Errorf("%w: TLS: %w", ErrDirectory, err)
		}
		_ = tlsConn.SetDeadline(time.Time{})
		raw = tlsConn
	}
	conn := ldapv3.NewConn(raw, c.Security == SecurityLDAPS)
	conn.Start()
	conn.SetTimeout(timeout)
	if c.Security == SecurityStartTLS {
		if err := conn.StartTLS(tc); err != nil {
			conn.Close()
			return nil, fmt.Errorf("%w: StartTLS: %w", ErrDirectory, err)
		}
	}
	return conn, nil
}

// Authenticate checks a person's name and password. It answers
// ErrCredentials for an unknown person or a wrong password, ErrDirectory
// (wrapped) when the directory failed, and ctx's error once ctx ended.
func Authenticate(ctx context.Context, c Config, d Dialer, username, password string) (Person, error) {
	c = c.Defaults()
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return Person{}, ErrCredentials
	}
	conn, err := connect(ctx, c, d)
	if err != nil {
		return Person{}, ended(ctx, err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	var p Person
	if c.DirectBindDN != "" {
		p, err = directBind(conn, c, username, password)
	} else {
		p, err = bindSearch(conn, c, username, password)
	}
	return p, ended(ctx, err)
}

// ended is ctx's error once ctx ended, else err.
func ended(ctx context.Context, err error) error {
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func directBind(conn *ldapv3.Conn, c Config, username, password string) (Person, error) {
	// The name goes into the template as a DN value, so that commas, plus
	// and equals signs in it cannot add parts to the DN
	dn := strings.ReplaceAll(c.DirectBindDN, "{username}", ldapv3.EscapeDN(username))
	if err := conn.Bind(dn, password); err != nil {
		if ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultInvalidCredentials) {
			return Person{}, ErrCredentials
		}
		return Person{}, fmt.Errorf("%w: bind: %w", ErrDirectory, err)
	}
	p := Person{Username: accountName("", username), DN: dn}
	sr, err := conn.Search(ldapv3.NewSearchRequest(dn, ldapv3.ScopeBaseObject, ldapv3.NeverDerefAliases, 1, 5, false,
		"(objectClass=*)", c.personAttrs(), nil))
	if err == nil && len(sr.Entries) > 0 {
		fill(&p, sr.Entries[0], c, username)
	}
	groups(conn, c, &p, false)
	if err != nil && !unreadable(err) && len(p.Groups) == 0 && p.GroupsErr == nil {
		// The entry's memberOf is not known either
		p.GroupsErr = err
	}
	return p, nil
}

// unreadable reports whether a directory's answer to the search of the
// person's own entry says that this name has none a person can read. It is
// the same at every sign-in: a template that is no DN (name@example.org),
// or a directory that shows people no entries.
func unreadable(err error) bool {
	return ldapv3.IsErrorAnyOf(err, ldapv3.LDAPResultNoSuchObject, ldapv3.LDAPResultInvalidDNSyntax,
		ldapv3.LDAPResultInsufficientAccessRights)
}

func bindSearch(conn *ldapv3.Conn, c Config, username, password string) (Person, error) {
	entry, err := find(conn, c, username)
	if err != nil {
		return Person{}, err
	}
	if err := conn.Bind(entry.DN, password); err != nil {
		if ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultInvalidCredentials) {
			return Person{}, ErrCredentials
		}
		return Person{}, fmt.Errorf("%w: bind as the person: %w", ErrDirectory, err)
	}
	p := Person{DN: entry.DN}
	fill(&p, entry, c, username)
	groups(conn, c, &p, true)
	return p, nil
}

// find binds the service account and searches the person. A search that
// finds no one or more than one is ErrCredentials.
func find(conn *ldapv3.Conn, c Config, username string) (*ldapv3.Entry, error) {
	if c.BindDN != "" {
		if err := conn.Bind(c.BindDN, c.BindPassword); err != nil {
			return nil, fmt.Errorf("%w: the service account's bind: %w", ErrDirectory, err)
		}
	}
	filter := strings.ReplaceAll(c.UserFilter, "{username}", ldapv3.EscapeFilter(username))
	sr, err := conn.Search(ldapv3.NewSearchRequest(c.BaseDN, ldapv3.ScopeWholeSubtree, ldapv3.NeverDerefAliases, 2, 10, false,
		filter, c.personAttrs(), nil))
	if err != nil {
		if ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultSizeLimitExceeded) {
			return nil, ErrCredentials
		}
		return nil, fmt.Errorf("%w: search: %w", ErrDirectory, err)
	}
	if len(sr.Entries) != 1 {
		return nil, ErrCredentials
	}
	return sr.Entries[0], nil
}

// personAttrs are the attributes read of a person's entry.
func (c Config) personAttrs() []string {
	return append(append([]string{c.AttrUsername, c.AttrEmail, c.AttrName, "memberOf"}, c.idAttrs()...), photoAttributes...)
}

// photoOf is the entry's photo, nil for none.
func photoOf(e *ldapv3.Entry) []byte {
	for _, a := range photoAttributes {
		if v := e.GetEqualFoldRawAttributeValue(a); len(v) > 0 {
			return v
		}
	}
	return nil
}

func fill(p *Person, e *ldapv3.Entry, c Config, typed string) {
	p.EntryID = c.EntryID(e)
	p.Photo = photoOf(e)
	p.Username = accountName(e.GetEqualFoldAttributeValue(c.AttrUsername), typed)
	p.Email = strings.TrimSpace(e.GetEqualFoldAttributeValue(c.AttrEmail))
	p.DisplayName = strings.TrimSpace(e.GetEqualFoldAttributeValue(c.AttrName))
	if m := e.GetEqualFoldAttributeValues("memberOf"); len(m) > 0 {
		p.Groups = m
	}
}

// accountName is the entry's name, else the typed one, lower-cased.
func accountName(value, typed string) string {
	n := strings.TrimSpace(value)
	if n == "" {
		n = strings.TrimSpace(typed)
	}
	return strings.ToLower(n)
}

// groups runs the group search when the entry had no memberOf and a group
// filter is set. It runs as the service account where there is one,
// because many directories don't let people read group entries. A search
// that fails is the person's GroupsErr: the sign-in goes on without groups.
func groups(conn *ldapv3.Conn, c Config, p *Person, rebind bool) {
	if len(p.Groups) > 0 || c.GroupFilter == "" {
		return
	}
	if rebind && c.BindDN != "" {
		if err := conn.Bind(c.BindDN, c.BindPassword); err != nil {
			p.GroupsErr = err
			return
		}
	}
	p.GroupsErr = searchGroups(conn, c, p)
}

// maxGroups is how many groups of one person the group search takes. A
// person in more of them has groups that cannot be read.
const maxGroups = 1000

// searchGroups adds the groups the group filter finds for a person whose
// entry has no memberOf.
func searchGroups(conn *ldapv3.Conn, c Config, p *Person) error {
	if len(p.Groups) > 0 || c.GroupFilter == "" {
		return nil
	}
	base := c.GroupBaseDN
	if base == "" {
		base = c.BaseDN
	}
	filter := strings.ReplaceAll(c.GroupFilter, "{dn}", ldapv3.EscapeFilter(p.DN))
	filter = strings.ReplaceAll(filter, "{username}", ldapv3.EscapeFilter(p.Username))
	sr, err := conn.Search(ldapv3.NewSearchRequest(base, ldapv3.ScopeWholeSubtree, ldapv3.NeverDerefAliases, maxGroups, 10, false,
		filter, []string{c.AttrGroupName}, nil))
	if err != nil {
		return err
	}
	for _, e := range sr.Entries {
		p.Groups = append(p.Groups, e.DN)
		for _, n := range e.GetEqualFoldAttributeValues(c.AttrGroupName) {
			if n = strings.TrimSpace(n); n != "" {
				p.GroupNames = append(p.GroupNames, n)
			}
		}
	}
	return nil
}

// TestResult is what a connection test found.
type TestResult struct {
	// Found is set when the test looked for a person and found one.
	Found  bool
	Person Person
}

// Test connects, binds the service account and, when username is set,
// searches that person (without a password) and their groups.
func Test(ctx context.Context, c Config, d Dialer, username string) (TestResult, error) {
	c = c.Defaults()
	conn, err := connect(ctx, c, d)
	if err != nil {
		return TestResult{}, ended(ctx, err)
	}
	defer conn.Close()
	if c.BindDN != "" {
		if err := conn.Bind(c.BindDN, c.BindPassword); err != nil {
			return TestResult{}, fmt.Errorf("%w: the service account's bind: %w", ErrDirectory, err)
		}
	}
	username = strings.TrimSpace(username)
	if username == "" || c.DirectBindDN != "" {
		return TestResult{}, nil
	}
	entry, err := find(conn, c, username)
	if errors.Is(err, ErrCredentials) {
		return TestResult{}, nil
	}
	if err != nil {
		return TestResult{}, err
	}
	p := Person{DN: entry.DN}
	fill(&p, entry, c, username)
	groups(conn, c, &p, false)
	if p.GroupsErr != nil {
		return TestResult{}, fmt.Errorf("%w: %w: %w", ErrDirectory, ErrGroups, p.GroupsErr)
	}
	return TestResult{Found: true, Person: p}, nil
}

// commonName is the value of a DN's first CN, "" when there is none.
func commonName(dn string) string {
	parsed, err := ldapv3.ParseDN(dn)
	if err != nil {
		return ""
	}
	for _, rdn := range parsed.RDNs {
		for _, a := range rdn.Attributes {
			if strings.EqualFold(a.Type, "CN") {
				return a.Value
			}
		}
	}
	return ""
}

// GroupMatches reports whether a map entry's group names one of the
// person's groups. An entry written as a DN of more than one part matches
// that DN only (letter case and spaces aside): a CN is unique only inside
// its container. A bare name or a single CN=<name> matches the group's CN
// wherever it is, and the group name a group search found.
func GroupMatches(key string, p Person) bool {
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	if parsed, err := ldapv3.ParseDN(key); err == nil && len(parsed.RDNs) > 1 {
		for _, g := range p.Groups {
			if gp, err := ldapv3.ParseDN(g); err == nil && parsed.EqualFold(gp) {
				return true
			}
		}
		return false
	}
	name := key
	if cn := commonName(key); cn != "" {
		name = cn
	}
	for _, g := range p.Groups {
		if strings.EqualFold(commonName(g), name) {
			return true
		}
	}
	for _, n := range p.GroupNames {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}
