package ldap

import (
	"context"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"
)

const (
	svcDN  = "cn=svc,dc=fernhill,dc=test"
	baseDN = "ou=people,dc=fernhill,dc=test"
)

func directory(t *testing.T) *fakeldap.Server {
	t.Helper()
	s, err := fakeldap.Start("127.0.0.1",
		fakeldap.Entry{DN: svcDN, Password: "svc-secret"},
		fakeldap.Entry{DN: "uid=mira,ou=people,dc=fernhill,dc=test", Password: "mira-pass", Attrs: map[string][]string{
			"uid": {"Mira"}, "mail": {"mira.novak@fernhill.test"}, "displayName": {"Mira Novak"}, "objectClass": {"person"},
		}},
		fakeldap.Entry{DN: "uid=ben,ou=people,dc=fernhill,dc=test", Password: "ben-pass", Attrs: map[string][]string{
			"uid": {"ben"}, "displayName": {"Ben Schulz"}, "objectClass": {"person"},
			"memberOf": {"cn=support,ou=groups,dc=fernhill,dc=test"},
		}},
		fakeldap.Entry{DN: "cn=phone-admins,ou=groups,dc=fernhill,dc=test", Attrs: map[string][]string{
			"cn": {"phone-admins"}, "member": {"uid=mira,ou=people,dc=fernhill,dc=test"},
		}, Readers: []string{svcDN}},
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

var local = ssrfguard.Policy{Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}}.Dialer(5 * time.Second)

func config(s *fakeldap.Server) Config {
	return Config{Host: "127.0.0.1", Port: s.Port, Security: SecurityStartTLS, CACertificate: s.CertificatePEM,
		BindDN: svcDN, BindPassword: "svc-secret", BaseDN: baseDN, UserFilter: "(&(objectClass=person)(uid={username}))",
		AttrUsername: "uid", GroupBaseDN: "ou=groups,dc=fernhill,dc=test", GroupFilter: "(member={dn})", Timeout: 5 * time.Second}
}

func TestBindSearchSignsInWithLowerCaseNameAndGroupsFromTheGroupSearch(t *testing.T) {
	s := directory(t)
	p, err := Authenticate(context.Background(), config(s), local, "MIRA", "mira-pass")
	if err != nil {
		t.Fatal(err)
	}
	if p.Username != "mira" || p.Email != "mira.novak@fernhill.test" || p.DisplayName != "Mira Novak" {
		t.Errorf("person: %+v", p)
	}
	// The group entry is only readable as the service account
	if len(p.GroupNames) != 1 || p.GroupNames[0] != "phone-admins" {
		t.Errorf("groups: %+v", p)
	}
	if !GroupMatches("phone-admins", p) || !GroupMatches("CN=Phone-Admins,OU=Groups,DC=fernhill,DC=test", p) || GroupMatches("cn=phone-admins,ou=other,dc=x", p) {
		t.Error("group matching")
	}
	if _, err := Authenticate(context.Background(), config(s), local, "mira", "wrong"); !errors.Is(err, ErrCredentials) {
		t.Errorf("wrong password: %v", err)
	}
	if _, err := Authenticate(context.Background(), config(s), local, "nobody", "x"); !errors.Is(err, ErrCredentials) {
		t.Errorf("unknown person: %v", err)
	}
	// A filter character in the name cannot widen the search
	if _, err := Authenticate(context.Background(), config(s), local, "*", "mira-pass"); !errors.Is(err, ErrCredentials) {
		t.Errorf("a star as the name: %v", err)
	}
}

func TestAPersonInHundredsOfGroupsHasThemAll(t *testing.T) {
	s := directory(t)
	for i := range 300 {
		cn := "team-" + strconv.Itoa(i)
		s.Put(fakeldap.Entry{DN: "cn=" + cn + ",ou=groups,dc=fernhill,dc=test", Attrs: map[string][]string{
			"cn": {cn}, "member": {"uid=mira,ou=people,dc=fernhill,dc=test"}}})
	}
	p, err := Authenticate(context.Background(), config(s), local, "mira", "mira-pass")
	if err != nil || p.GroupsErr != nil || len(p.GroupNames) != 301 {
		t.Errorf("%d groups, %v, %v", len(p.GroupNames), p.GroupsErr, err)
	}
}

func TestMemberOfIsUsedWhenTheEntryHasIt(t *testing.T) {
	s := directory(t)
	p, err := Authenticate(context.Background(), config(s), local, "ben", "ben-pass")
	if err != nil {
		t.Fatal(err)
	}
	if !GroupMatches("support", p) || GroupMatches("phone-admins", p) {
		t.Errorf("groups: %+v", p)
	}
}

func TestCertificatesAreVerifiedByDefault(t *testing.T) {
	s := directory(t)
	c := config(s)
	c.CACertificate = ""
	if _, err := Authenticate(context.Background(), c, local, "mira", "mira-pass"); !errors.Is(err, ErrDirectory) || !strings.Contains(err.Error(), "StartTLS") {
		t.Fatalf("StartTLS without the CA: %v", err)
	}
	c.SkipVerify = true
	if _, err := Authenticate(context.Background(), c, local, "mira", "mira-pass"); err != nil {
		t.Errorf("with verification off: %v", err)
	}
	ldaps := config(s)
	ldaps.Security, ldaps.Port = SecurityLDAPS, s.TLSPort
	if _, err := Authenticate(context.Background(), ldaps, local, "mira", "mira-pass"); err != nil {
		t.Errorf("LDAPS with the CA: %v", err)
	}
	ldaps.CACertificate = ""
	if _, err := Authenticate(context.Background(), ldaps, local, "mira", "mira-pass"); !errors.Is(err, ErrDirectory) {
		t.Errorf("LDAPS without the CA: %v", err)
	}
}

func TestTheDialerKeepsTheDirectoryOffLoopbackUnlessAllowed(t *testing.T) {
	s := directory(t)
	_, err := Authenticate(context.Background(), config(s), ssrfguard.Policy{}.Dialer(time.Second), "mira", "mira-pass")
	if !errors.Is(err, ssrfguard.ErrBlocked) {
		t.Errorf("loopback without an allowed network: %v", err)
	}
}

func TestDirectBindAndTheConnectionTest(t *testing.T) {
	s := directory(t)
	c := config(s)
	c.BindDN, c.BindPassword = "", ""
	c.DirectBindDN = "uid={username},ou=people,dc=fernhill,dc=test"
	c.GroupFilter = ""
	p, err := Authenticate(context.Background(), c, local, "ben", "ben-pass")
	if err != nil || p.Username != "ben" || p.DN != "uid=ben,ou=people,dc=fernhill,dc=test" {
		t.Fatalf("direct bind: %+v %v", p, err)
	}
	if _, err := Authenticate(context.Background(), c, local, "ben,ou=x", "ben-pass"); !errors.Is(err, ErrCredentials) {
		t.Errorf("a comma in the name: %v", err)
	}
	r, err := Test(context.Background(), config(s), local, "mira")
	if err != nil || !r.Found || r.Person.Username != "mira" || len(r.Person.GroupNames) != 1 {
		t.Errorf("test with a person: %+v %v", r, err)
	}
	bad := config(s)
	bad.BindPassword = "wrong"
	if _, err := Test(context.Background(), bad, local, ""); !errors.Is(err, ErrDirectory) {
		t.Errorf("test with a wrong service password: %v", err)
	}
}

// A directory that takes RFC 4513's unauthenticated binds answers a bind
// with a DN and no password with success. An empty password is refused
// before anything reaches the directory, whatever the client library
// would do with it.
func TestAnEmptyPasswordNeverReachesTheDirectory(t *testing.T) {
	s := directory(t)
	s.AllowUnauthenticatedBinds()
	// The directory would let such a bind through
	conn, err := ldapv3.DialURL("ldap://127.0.0.1:" + strconv.Itoa(s.Port))
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.UnauthenticatedBind("uid=mira,ou=people,dc=fernhill,dc=test"); err != nil {
		t.Fatalf("the fake refuses an unauthenticated bind: %v", err)
	}
	conn.Close()
	before := len(s.Binds())

	direct := config(s)
	direct.BindDN, direct.BindPassword, direct.GroupFilter = "", "", ""
	direct.DirectBindDN = "uid={username},ou=people,dc=fernhill,dc=test"
	for name, c := range map[string]Config{"search": config(s), "direct bind": direct} {
		if _, err := Authenticate(context.Background(), c, local, "mira", ""); !errors.Is(err, ErrCredentials) {
			t.Errorf("%s with an empty password: %v", name, err)
		}
	}
	if binds := s.Binds()[before:]; len(binds) != 0 {
		t.Errorf("an empty password reached the directory: binds %q", binds)
	}
}

// An entry whose unique id is bytes under a name that does not end in
// "guid" is followed when it moves, as one of an objectGUID is.
func TestARenamedEntryIsFoundByItsObjectSid(t *testing.T) {
	s := directory(t)
	const was, is = "uid=lea," + baseDN, "uid=lea,ou=sales," + baseDN
	s.Put(fakeldap.Entry{DN: was, Attrs: map[string][]string{"uid": {"lea"}, "objectClass": {"person"},
		"objectSid": {"\x01\x05\x00\x00\x00\x00\x00\x05\xe8\x03\x00\x00"}}})
	c := config(s)
	c.AttrEntryID = "objectSid"
	states := func(ref EntryRef) EntryAnswer {
		t.Helper()
		got, err := EntryStates(context.Background(), c, local, []EntryRef{ref})
		if err != nil {
			t.Fatal(err)
		}
		return got[0]
	}
	ref := EntryRef{DN: was, Name: "lea"}
	ref.ID = states(ref).ID
	s.Rename(was, is)
	if got := states(ref); got.State != EntryHere || got.DN != is {
		t.Errorf("after the move: %+v (id %s)", got, ref.ID)
	}
}
