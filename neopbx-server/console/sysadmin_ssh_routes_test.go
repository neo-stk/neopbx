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
		on := map[string]any{"enabled": true, "keys": key}
		if a := owner.do("PUT", "/api/system/ssh", on); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("on without a step-up: %d %s", a.status, a.raw)
		}
		s.addUser(owner, "uma", defaultDepartment(t, owner), "user")
		uma := s.login("uma", "uma-password", "192.0.2.30")
		uma.do("GET", "/api/system/ssh", nil).want(t, 403, "ssh status for a user")
		uma.do("PUT", "/api/system/ssh", on).want(t, 403, "ssh on for a user")

		owner.stepUp(ownerPassword)
		for what, body := range map[string]map[string]any{
			"no key":               {"enabled": true, "keys": "  \n"},
			"a key with a command": {"enabled": true, "keys": `command="/bin/sh" ` + key},
			"something else":       {"enabled": true, "keys": "hello"},
			"neither on nor off":   {"keys": key},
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

		owner.do("PUT", "/api/system/ssh", map[string]any{"enabled": false}).want(t, 202, "ssh off")
		if req, err := updater.TakeSSHRequest(data); err != nil || req.Enabled || len(req.Keys) != 0 {
			t.Fatalf("the off request: %+v %v", req, err)
		}
		if n := auditCount(t, db, "system.ssh_off"); n != 1 {
			t.Fatalf("audit entries for off: %d", n)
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
		if a := owner.do("PUT", "/api/system/ssh", map[string]any{"enabled": true, "keys": key}); a.status != 409 || a.code() != "ssh_not_here" {
			t.Fatalf("a native install takes SSH: %d %s", a.status, a.raw)
		}
		if updater.SSHRequestWaits(data) {
			t.Error("a native install wrote an SSH request")
		}
	})
}
