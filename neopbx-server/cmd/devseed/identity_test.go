package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// anyPort has a fake service take a free port itself: one picked before may be another program's by
// the time the service listens.
const anyPort = "127.0.0.1:0"

// waitReady waits for the fake services' ready file and returns their addresses.
func waitReady(t *testing.T, dir string) []string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if b, err := os.ReadFile(filepath.Join(dir, FakeReadyFile)); err == nil && bytes.HasSuffix(b, []byte("\n")) {
			return strings.Fields(string(b))
		}
		if time.Now().After(deadline) {
			t.Fatal("the fake identity provider did not get ready")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The ready file comes after the directory's certificate, however long
// that takes (#1938).
func TestTheFakeProviderIsReadyOnlyWithItsFiles(t *testing.T) {
	afterDirectoryStart = func() { time.Sleep(300 * time.Millisecond) }
	t.Cleanup(func() { afterDirectoryStart = func() {} })
	dir := filepath.Join(t.TempDir(), "secrets")
	go func() { _ = fakeIdP(dir, anyPort, anyPort, anyPort, anyPort) }()
	at := waitReady(t, dir)
	if len(at) != 4 {
		t.Fatalf("addresses when ready: %q, want four", at)
	}
	for _, name := range []string{IdPSecretFile, LDAPPasswordFile, LDAPCAFile, FakeNeoDeskTokenFile, FakeDiscordTokenFile} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || len(b) == 0 {
			t.Errorf("%s when ready: %q %v", name, b, err)
		}
	}
	for _, addr := range at {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Errorf("%s when ready: %v", addr, err)
			continue
		}
		c.Close()
	}
}

// Without the fake provider the identity step adds settings that are off;
// with it, both point at it, its secrets sealed, and its people sign in.
func TestTheIdentityStepPointsAtTheFakeProvider(t *testing.T) {
	ctx := context.Background()
	off := storetest.Migrated(t)
	if err := mark(ctx, off); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, off, testSecret, t.TempDir(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if list, _, _ := identity.ListProviders(ctx, off, 10, 0); len(list) != 1 || list[0].Enabled || list[0].SealedSecret != "" {
		t.Fatalf("providers without the fake provider: %+v", list)
	}

	dir := filepath.Join(t.TempDir(), "secrets")
	go func() { _ = fakeIdP(dir, anyPort, anyPort, "", "") }()
	at := waitReady(t, dir)
	idpAddr, ldapAddr := at[0], at[1]
	t.Setenv(envIdPURL, "http://"+idpAddr)
	t.Setenv(envLDAPAdr, ldapAddr)
	db := storetest.Migrated(t)
	if err := mark(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, testSecret, dir, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	list, _, err := identity.ListProviders(ctx, db, 10, 0)
	if err != nil || len(list) != 1 || !list[0].Enabled || list[0].IssuerURL != "http://"+idpAddr {
		t.Fatalf("providers: %+v %v", list, err)
	}
	if secret := readSecret(t, dir, IdPSecretFile); list[0].SealedSecret == "" || strings.Contains(list[0].SealedSecret, secret) {
		t.Error("the client secret is not sealed")
	}
	d, err := identity.LoadDirectory(ctx, db)
	if err != nil || !d.Enabled {
		t.Fatalf("directory: %+v %v", d, err)
	}
	// The seeded settings sign Lena in at the fake directory
	cfg := ldap.Config{Host: d.Host, Port: d.Port, Security: d.Security, CACertificate: d.CACertificate, BaseDN: d.BaseDN,
		UserFilter: d.UserFilter, AttrUsername: d.AttrUsername, BindDN: d.BindDN, BindPassword: readSecret(t, dir, LDAPPasswordFile)}
	p, err := ldap.Authenticate(ctx, cfg, identity.Dialer(d), "lena.richter", readSecret(t, dir, LDAPPasswordFile))
	if err != nil || p.Username != "lena.richter" {
		t.Errorf("Lena at the fake directory: %+v %v", p, err)
	}
}
