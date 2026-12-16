package console

import (
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"
)

// A test of the directory connection that names another server than the
// saved one carries its own bind password: the stored one goes only to
// the server it was saved for, for a signed-in owner as for a token
// (decision P151b).
func TestADirectoryTestElsewhereNeverSendsTheStoredPassword(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		saved := fakeDirectory(t)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, saved, nil)).want(t, 200, "the saved directory")
		// Another directory, which takes the service account's DN only
		// with its right password
		other, err := fakeldap.Start("127.0.0.1", fakeldap.Entry{DN: dirService, Password: dirPassword})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(other.Close)
		script := s.client("192.0.2.160")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "directory check",
			"permissions": []string{"integration.edit", "integration.view"}}).want(t, 201, "token").data()["token"].(string)
		elsewhere := map[string]any{"host": "127.0.0.1", "port": other.Port, "ca_certificate": other.CertificatePEM}
		for name, c := range map[string]*client{"the owner": owner, "a token": script} {
			if a := c.do("POST", "/api/settings/ldap/test", elsewhere); a.status != 400 || a.code() != "directory_password_required" {
				t.Errorf("%s tests another server with the stored password: %d %s", name, a.status, a.raw)
			}
		}
		if slices.Contains(other.Binds(), dirService) {
			t.Fatalf("the stored bind password reached another server: %v", other.Binds())
		}
		// With its own password the test goes there; the saved server is
		// tested with the stored one
		withPassword := map[string]any{"host": "127.0.0.1", "port": other.Port, "ca_certificate": other.CertificatePEM, "bind_password": dirPassword}
		owner.do("POST", "/api/settings/ldap/test", withPassword).want(t, 200, "the test with its own password")
		if !slices.Contains(other.Binds(), dirService) {
			t.Errorf("the test with its own password did not bind there: %v", other.Binds())
		}
		owner.do("POST", "/api/settings/ldap/test", map[string]any{}).want(t, 200, "the saved server with the stored password")
	})
}
