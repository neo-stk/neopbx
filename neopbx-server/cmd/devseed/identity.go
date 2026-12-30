package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"image"
	"image/color"
	"image/png"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/discord/discordfake"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeneodesk"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeoidc"
)

// The files of the fake identity provider and directory in the secrets
// folder. "devseed fake-idp" writes them at its start; the identity step
// reads them.
const (
	// IdPSecretFile holds the client secret the fake provider takes.
	IdPSecretFile = "fake_idp_client_secret"
	// LDAPPasswordFile holds the password of the fake directory's people
	// and its service account.
	LDAPPasswordFile = "fake_ldap_password"
	// LDAPCAFile holds the fake directory's certificate.
	LDAPCAFile = "fake_ldap_ca.pem"
	// FakeReadyFile appears once every fake service listens and every file
	// above is written: wait for it, not for a port (#1938). It holds their
	// addresses, one a line: provider, directory, NeoDesk, Discord.
	FakeReadyFile = "fake_ready"
)

// afterDirectoryStart runs between the fake directory's start and the
// writing of its certificate; tests slow it down.
var afterDirectoryStart = func() {}

// The environment of the identity step: where the fake provider and the
// fake directory of "devseed fake-idp" listen. Without them the step adds
// sample settings that are switched off.
const (
	envIdPURL  = "FAKEIDP_URL"
	envLDAPAdr = "FAKEIDP_LDAP"
	// envBrowser is the address browsers reach the fake provider at, when
	// a proxy is in front of it (a dev instance on a tailnet)
	envBrowser = "FAKEIDP_BROWSER_URL"
	// envBehaviour is how the fake provider treats a person it signed in
	// already (fakeoidc.Behaviour): "" asks every time, "authentik" or
	// "never_again"
	envBehaviour = "FAKEIDP_BEHAVIOUR"
)

// IdPClientID is the client ID of the test stack at the fake provider.
const IdPClientID = "neopbx-test-stack"

// The people of the fake provider and directory: invented colleagues of
// Fernhill IT who have no account yet, so their first sign-in makes one.
var (
	idpPeople = []fakeoidc.Person{
		{Subject: "fernhill-0001", Username: "nora.vogel", Email: "nora.vogel@fernhill.example", EmailVerified: true,
			Name: "Nora Vogel", Groups: []string{"fernhill-support-leads"}},
		{Subject: "fernhill-0002", Username: "emil.hartmann", Email: "emil.hartmann@fernhill.example", EmailVerified: true,
			Name: "Emil Hartmann", Groups: []string{"fernhill-staff"}, Picture: colourPicture()},
	}
	ldapPeople = []struct{ uid, first, last, group string }{
		{"lena.richter", "Lena", "Richter", "reception"},
		{"paul.schmitt", "Paul", "Schmitt", "staff"},
	}
)

const ldapBase = "ou=people,dc=fernhill,dc=example"

// fakeIdP runs a fake OpenID Connect provider and a fake LDAP directory
// with the people above until it is stopped. It writes the client secret,
// the directory password and its certificate into the secrets folder.
func fakeIdP(secrets, idpAddr, ldapAddr, neodeskAddr, discordAddr string) error {
	if err := os.MkdirAll(secrets, 0o700); err != nil {
		return err
	}
	// A ready file from an earlier start says nothing about this one
	ready := filepath.Join(secrets, FakeReadyFile)
	if err := os.Remove(ready); err != nil && !os.IsNotExist(err) {
		return err
	}
	clientSecret, err := readOrMake(filepath.Join(secrets, IdPSecretFile))
	if err != nil {
		return err
	}
	password, err := readOrMake(filepath.Join(secrets, LDAPPasswordFile))
	if err != nil {
		return err
	}
	p := fakeoidc.StartOn(idpAddr, IdPClientID, clientSecret, idpPeople...)
	defer p.Close()
	if u := os.Getenv(envBrowser); u != "" {
		p.SetBrowserURL(u)
	}
	p.SetBehaviour(fakeoidc.Behaviour(os.Getenv(envBehaviour)))
	host, portText, err := net.SplitHostPort(ldapAddr)
	if err != nil {
		return err
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return err
	}
	entries := []fakeldap.Entry{{DN: "cn=neopbx,ou=service,dc=fernhill,dc=example", Password: password}}
	for _, l := range ldapPeople {
		entries = append(entries, fakeldap.Entry{
			DN: "uid=" + l.uid + "," + ldapBase, Password: password,
			Attrs: map[string][]string{"uid": {l.uid}, "objectClass": {"person"}, "displayName": {l.first + " " + l.last},
				"mail": {l.uid + "@fernhill.example"}, "memberOf": {"cn=" + l.group + ",ou=groups,dc=fernhill,dc=example"}},
		})
	}
	d, err := fakeldap.StartOn(host, port, 0, entries...)
	if err != nil {
		return err
	}
	defer d.Close()
	ldapAddr = net.JoinHostPort(host, strconv.Itoa(d.Port))
	at := []string{strings.TrimPrefix(p.URL, "http://"), ldapAddr}
	afterDirectoryStart()
	if err := os.WriteFile(filepath.Join(secrets, LDAPCAFile), []byte(d.CertificatePEM), 0o600); err != nil {
		return err
	}
	if neodeskAddr != "" {
		token, err := readOrMake(filepath.Join(secrets, FakeNeoDeskTokenFile))
		if err != nil {
			return err
		}
		nd, err := fakeneodesk.StartOn(neodeskAddr, token, fakeneodesk.People...)
		if err != nil {
			return err
		}
		defer nd.Close()
		at = append(at, strings.TrimPrefix(nd.URL, "http://"))
		fmt.Printf("devseed: fake NeoDesk at %s\n", nd.URL)
	}
	if discordAddr != "" {
		f, err := fakeDiscord(discordAddr)
		if err != nil {
			return err
		}
		defer f.Close()
		// The token the fake takes, for the browser tests
		if err := writeSecret(filepath.Join(secrets, FakeDiscordTokenFile), discordfake.Token); err != nil {
			return err
		}
		at = append(at, strings.TrimPrefix(f.URL(), "http://"))
		fmt.Printf("devseed: fake Discord at %s\n", f.URL())
	}
	// Last: everything above listens and is written
	if err := os.WriteFile(ready, []byte(strings.Join(at, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	fmt.Printf("devseed: fake identity provider at %s, fake directory at %s\n", p.URL, ldapAddr)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	<-stop
	return nil
}

// readOrMake reads a secret file or makes a random value for it.
func readOrMake(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(b)) != "" {
		return strings.TrimSpace(string(b)), nil
	}
	v, err := auth.RandomPassword(32)
	if err != nil {
		return "", err
	}
	return v, writeSecret(path, v)
}

// seedIdentity adds the provider "Fernhill Login" and the directory
// settings. With "devseed fake-idp" running (FAKEIDP_URL and FAKEIDP_LDAP)
// both point at it and are on; without, they are sample settings that are
// off.
func seedIdentity(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	support, fernhill := s.departments["Support"], s.departments["Fernhill IT"]
	url := os.Getenv(envIdPURL)
	ldapAddr := os.Getenv(envLDAPAdr)
	p := identity.Provider{
		Name: "Fernhill Login", Enabled: url != "", IssuerURL: "https://login.fernhill.example/realms/fernhill",
		ClientID: IdPClientID, Scopes: "openid profile email", UsePKCE: true,
		ClaimUsername: "preferred_username", ClaimEmail: "email", ClaimName: "name", ClaimGroups: "groups",
		AutoProvision: true, AllowedNetworks: []string{},
		Mapping: identity.Mapping{DefaultDepartmentID: fernhill, DefaultRole: "user", Rules: []identity.GroupRule{
			{Group: "fernhill-support-leads", Role: "manager", DepartmentID: support},
		}},
	}
	if url != "" {
		p.IssuerURL = url
		p.AllowedNetworks = []string{"127.0.0.1"}
		secret, err := os.ReadFile(filepath.Join(s.secrets, IdPSecretFile))
		if err != nil {
			return "", fmt.Errorf("the fake provider's secret: %w", err)
		}
		if p.SealedSecret, err = s.sealer.Seal(strings.TrimSpace(string(secret))); err != nil {
			return "", err
		}
	}
	id, err := identity.CreateProvider(ctx, tx, signinproof.Server(signinproof.DevSeed), p, identity.Checker{MayAssignSystem: true, Owner: true}, s.now)
	if err != nil {
		return "", err
	}
	d, err := identity.DefaultDirectory(ctx, tx)
	if err != nil {
		return "", err
	}
	d.Host, d.BaseDN = "dc1.fernhill.example", ldapBase
	d.UserFilter, d.AttrUsername = "(&(objectClass=person)(uid={username}))", "uid"
	d.BindDN = "cn=neopbx,ou=service,dc=fernhill,dc=example"
	d.AutoCreate = true
	d.SetMapping(identity.Mapping{DefaultDepartmentID: fernhill, DefaultRole: "user", Rules: []identity.GroupRule{
		{Group: "reception", Role: "receptionist", DepartmentID: fernhill},
	}})
	if ldapAddr != "" {
		host, port, err := net.SplitHostPort(ldapAddr)
		if err != nil {
			return "", err
		}
		d.Host = host
		if d.Port, err = strconv.Atoi(port); err != nil {
			return "", err
		}
		d.Enabled = true
		d.AllowedNetworks = []string{"127.0.0.1"}
		ca, err := os.ReadFile(filepath.Join(s.secrets, LDAPCAFile))
		if err != nil {
			return "", fmt.Errorf("the fake directory's certificate: %w", err)
		}
		d.CACertificate = string(ca)
		pw, err := os.ReadFile(filepath.Join(s.secrets, LDAPPasswordFile))
		if err != nil {
			return "", err
		}
		if d.SealedBindPassword, err = s.sealer.Seal(strings.TrimSpace(string(pw))); err != nil {
			return "", err
		}
	}
	if _, err := identity.SaveDirectory(ctx, tx, signinproof.Server(signinproof.DevSeed), d, identity.Checker{MayAssignSystem: true, Owner: true}, s.now); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.identity_seeded", TargetType: "oidc_provider",
		TargetID: strconv.FormatInt(id, 10), Details: map[string]any{"fake_idp": url != "", "fake_directory": ldapAddr != ""}}); err != nil {
		return "", err
	}
	if url == "" {
		return "the provider Fernhill Login and directory settings, both off (no fake provider running)", nil
	}
	return "the provider Fernhill Login and the directory, both at the fake provider", nil
}

// colourPicture is a plain colour field as a data: address, the picture
// claim of one fake person (no real face): the server decodes it in place.
func colourPicture() string {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := 0; i < 64*64; i++ {
		img.Set(i%64, i/64, color.NRGBA{R: 46, G: 125, B: 160, A: 255})
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}
