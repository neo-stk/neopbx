package console

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

func publicSSHKey(t *testing.T, comment string) (line, fingerprint string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) + " " + comment, ssh.FingerprintSHA256(k)
}

// On the VM image the console switches SSH on with the keys an admin
// pastes, and off; the root unit carries it out. It hands out root, so it
// takes server.config and a step-up and is audited with the fingerprints
// (#820).
func TestTheVMImageSwitchesSSHOnWithAKeyFromTheConsole(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_INSTALL_KIND": "appliance", "NEOPBX_DATA_DIR": data, "NEOPBX_UPDATE_CHECK": "off"})
		owner := s.setup()
		st := owner.do("GET", "/api/system/ssh", nil).want(t, 200, "ssh status").data()
		if st["available"] != true || st["enabled"] != false || st["waiting"] != false {
			t.Fatalf("before any change: %v", st)
		}
		key, fp := publicSSHKey(t, "anna@laptop")
		on := map[string]any{"keys": key}
		if a := owner.do("PUT", "/api/system/ssh", on); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("on without a step-up: %d %s", a.status, a.raw)
		}
		s.addUser(owner, "uma", defaultDepartment(t, owner), "user")
		uma := s.login("uma", "uma-password", "192.0.2.30")
		uma.do("GET", "/api/system/ssh", nil).want(t, 403, "ssh status for a user")
		uma.do("PUT", "/api/system/ssh", on).want(t, 403, "ssh on for a user")

		owner.stepUp(ownerPassword)
		for what, body := range map[string]map[string]any{
			"no key":               {"keys": "  \n"},
			"a key with a command": {"keys": `command="/bin/sh" ` + key},
			"something else":       {"keys": "hello"},
		} {
			if a := owner.do("PUT", "/api/system/ssh", body); a.status < 400 || a.status >= 500 {
				t.Errorf("%s is taken: %d %s", what, a.status, a.raw)
			}
		}
		if updater.SSHRequestWaits(data) {
			t.Fatal("a refused change left a request")
		}

		st = owner.do("PUT", "/api/system/ssh", on).want(t, 202, "ssh on").data()
		if st["waiting"] != true {
			t.Fatalf("after on: %v", st)
		}
		req, err := updater.TakeSSHRequest(data)
		if err != nil || !req.Enabled || len(req.Keys) != 1 || req.Keys[0] != key || req.By != "olivia" {
			t.Fatalf("the request: %+v %v", req, err)
		}
		if n := auditCount(t, db, "system.ssh_on"); n != 1 {
			t.Fatalf("audit entries for on: %d", n)
		}
		var details string
		if err := db.QueryRow(t.Context(), `SELECT details FROM audit_log WHERE action = 'system.ssh_on'`).Scan(&details); err != nil || !strings.Contains(details, fp) {
			t.Errorf("the audit entry does not name the key's fingerprint: %s %v", details, err)
		}

		// What the root unit did shows
		at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
		if err := updater.WriteSSHState(data, updater.SSHState{Enabled: true, User: updater.SSHUser, By: "owner", At: at,
			Keys: []updater.SSHKey{{Type: "ssh-ed25519", Fingerprint: fp, Comment: "anna@laptop"}}}); err != nil {
			t.Fatal(err)
		}
		st = owner.do("GET", "/api/system/ssh", nil).want(t, 200, "ssh status after on").data()
		keys, _ := st["keys"].([]any)
		if st["enabled"] != true || st["user"] != "admin" || st["waiting"] != false || len(keys) != 1 || st["changed_at"] != "2026-12-17T09:00:00Z" {
			t.Fatalf("after the root unit: %v", st)
		}

		owner.do("DELETE", "/api/system/ssh", nil).want(t, 202, "ssh off")
		if req, err := updater.TakeSSHRequest(data); err != nil || req.Enabled || len(req.Keys) != 0 {
			t.Fatalf("the off request: %+v %v", req, err)
		}
		if n := auditCount(t, db, "system.ssh_off"); n != 1 {
			t.Fatalf("audit entries for off: %d", n)
		}
	})
}

// Switching SSH on gives root, so it takes server.ssh, which only the
// owner holds by default, and a browser session: an API token or an app
// sign-in is refused for on and taken for off. No request goes out without
// its audit entry, and the root unit's result is audited when the server
// learns it.
func TestOnlyTheOwnersBrowserSessionSwitchesSSHOn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_INSTALL_KIND": "appliance", "NEOPBX_DATA_DIR": data, "NEOPBX_UPDATE_CHECK": "off"})
		owner := s.setup()
		key, fp := publicSSHKey(t, "anna")
		on := map[string]any{"keys": key}

		token := s.client("192.0.2.40")
		token.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		if a := token.do("PUT", "/api/system/ssh", on); a.status != 403 || a.code() != "ssh_needs_console" {
			t.Errorf("the owner's full token switches SSH on: %d %s", a.status, a.raw)
		}
		if updater.SSHRequestWaits(data) {
			t.Fatal("a refused token left a request")
		}
		token.do("DELETE", "/api/system/ssh", nil).want(t, 202, "off with a token")
		if _, err := updater.TakeSSHRequest(data); err != nil {
			t.Fatal(err)
		}

		owner.stepUp(ownerPassword)
		sid := s.addUser(owner, "sam", defaultDepartment(t, owner), "user")
		owner.do("PUT", "/api/users/"+sid+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		sam := s.login("sam", "sam-password", "192.0.2.41")
		sam.stepUp("sam-password")
		if a := sam.do("PUT", "/api/system/ssh", on); a.status != 403 || a.code() != "permission_denied" {
			t.Errorf("a system admin switches SSH on: %d %s", a.status, a.raw)
		}
		if updater.SSHRequestWaits(data) {
			t.Fatal("a refused system admin left a request")
		}
		sam.do("DELETE", "/api/system/ssh", nil).want(t, 202, "off by a system admin")
		if _, err := updater.TakeSSHRequest(data); err != nil {
			t.Fatal(err)
		}

		// The root unit's result goes into the audit log once
		if err := updater.WriteSSHState(data, updater.SSHState{Enabled: true, User: updater.SSHUser, By: "olivia", At: time.Now().UTC(),
			Keys: []updater.SSHKey{{Type: "ssh-ed25519", Fingerprint: fp}}}); err != nil {
			t.Fatal(err)
		}
		owner.do("GET", "/api/system/ssh", nil).want(t, 200, "ssh status")
		owner.do("GET", "/api/system/ssh", nil).want(t, 200, "ssh status again")
		if n := auditCount(t, db, "system.ssh_applied"); n != 1 {
			t.Errorf("the root unit's result in the audit log %d times", n)
		}
		if err := updater.WriteSSHState(data, updater.SSHState{By: "olivia", At: time.Now().UTC().Add(time.Second), Error: "start SSH: failed"}); err != nil {
			t.Fatal(err)
		}
		owner.do("GET", "/api/system/ssh", nil).want(t, 200, "ssh status after a failure")
		if n := auditCount(t, db, "system.ssh_failed"); n != 1 {
			t.Errorf("the root unit's failure in the audit log %d times", n)
		}

		// No audit entry, no request
		owner.stepUp(ownerPassword)
		if _, err := db.Exec(t.Context(), `DROP TABLE audit_log`); err != nil {
			t.Fatal(err)
		}
		if a := owner.do("PUT", "/api/system/ssh", on); a.status != 500 {
			t.Errorf("on without its audit entry: %d %s", a.status, a.raw)
		}
		if updater.SSHRequestWaits(data) {
			t.Error("a request went out without its audit entry")
		}
	})
}

// Other installs have no SSH to switch: the admin runs their own.
func TestOnlyTheVMImageSwitchesSSH(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_INSTALL_KIND": "native", "NEOPBX_DATA_DIR": data, "NEOPBX_UPDATE_CHECK": "off"})
		owner := s.setup()
		if st := owner.do("GET", "/api/system/ssh", nil).want(t, 200, "ssh status").data(); st["available"] != false {
			t.Fatalf("a native install offers SSH: %v", st)
		}
		owner.stepUp(ownerPassword)
		key, _ := publicSSHKey(t, "x")
		if a := owner.do("PUT", "/api/system/ssh", map[string]any{"keys": key}); a.status != 409 || a.code() != "ssh_not_here" {
			t.Fatalf("a native install takes SSH: %d %s", a.status, a.raw)
		}
		if updater.SSHRequestWaits(data) {
			t.Error("a native install wrote an SSH request")
		}
	})
}
