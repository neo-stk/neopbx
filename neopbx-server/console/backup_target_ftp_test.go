package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target/targettest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An admin compares and trusts the certificate of an FTP server that no public
// authority vouches for, and the stored password goes to no other server and
// not in the clear.
func TestAnFTPTargetThroughTheConsole(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		srv := targettest.FTP(t, t.TempDir(), target.TLSExplicit)
		body := map[string]any{"name": "Old NAS", "kind": "ftp", "host": "127.0.0.1", "port": srv.Settings.Port, "user": "backup", "password": "secret",
			"allowed_networks": []string{"127.0.0.1"}}
		made := owner.do("POST", "/api/backup-targets", body).want(t, 201, "target").data()
		if made["tls"] != "explicit" || made["password_set"] != true {
			t.Errorf("the target: %v", made)
		}
		at := "/api/backup-targets/" + made["id"].(string)
		delete(body, "password")

		asked := owner.do("POST", at+"/test", nil).want(t, 200, "test").data()
		shown, _ := asked["host_key"].(map[string]any)
		if asked["ok"] != false || asked["error_code"] != "backup_target_certificate" || shown == nil {
			t.Fatalf("the test: %v", asked)
		}
		if got := strings.ToLower(strings.ReplaceAll(shown["fingerprint"].(string), ":", "")); got != srv.Fingerprint {
			t.Errorf("the certificate is named %s", got)
		}
		body["host_key"] = shown["presented"]
		owner.do("PATCH", at, body).want(t, 200, "trust")
		if got := owner.do("POST", at+"/test", nil).want(t, 200, "test again").data(); got["ok"] != true {
			t.Errorf("trusted, the test says %v", got)
		}
		var details string
		if err := db.QueryRow(t.Context(), `SELECT details FROM audit_log WHERE action = 'backup.target_changed' ORDER BY id DESC LIMIT 1`).Scan(&details); err != nil ||
			!strings.Contains(details, shown["fingerprint"].(string)) {
			t.Errorf("the audit entry: %s %v", details, err)
		}

		// Another certificate than the trusted one, or none
		for _, other := range []string{strings.Repeat("ab", 32), ""} {
			body["host_key"] = other
			owner.do("PATCH", at, body).want(t, 400, "another certificate with the stored password")
		}
		// The same for one that answered and trusts none, as with a certificate a
		// public authority signed
		body["host_key"], body["password"] = "", "secret"
		if got := owner.do("PATCH", at, body).want(t, 200, "no certificate of its own").data(); got["answered"] != true {
			t.Errorf("a target that answered: %v", got["answered"])
		}
		delete(body, "password")
		body["host_key"] = shown["presented"]
		owner.do("PATCH", at, body).want(t, 400, "a first certificate of a target that answered")
		body["password"] = "secret"
		owner.do("PATCH", at, body).want(t, 200, "with the password")
		delete(body, "password")

		for what, change := range map[string][2]any{"another host": {"host", "192.0.2.7"}, "another user": {"user", "other"}, "no encryption": {"tls", "none"}} {
			was, had := body[change[0].(string)]
			body[change[0].(string)] = change[1]
			owner.do("PATCH", at, body).want(t, 400, what+" with the stored password")
			if delete(body, change[0].(string)); had {
				body[change[0].(string)] = was
			}
		}
	})
}
