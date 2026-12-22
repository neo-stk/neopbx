package console

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The trusted host keys decide which server the backups go to: a change is
// in the audit log with the fingerprints before and after.
func TestAChangedHostKeyOfABackupTargetIsInTheAuditLog(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		key := func() (line, fingerprint string) {
			pub, _, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			k, err := ssh.NewPublicKey(pub)
			if err != nil {
				t.Fatal(err)
			}
			return string(ssh.MarshalAuthorizedKey(k)), ssh.FingerprintSHA256(k)
		}
		first, was := key()
		second, is := key()
		body := map[string]any{"name": "NAS", "kind": "sftp", "host": "nas.fernhill.example", "port": 22, "user": "backup", "password": "nas password", "host_key": first}
		id := owner.do("POST", "/api/backup-targets", body).want(t, 201, "target").data()["id"].(string)
		change := func(name, hostKey string) string {
			t.Helper()
			body["name"], body["host_key"] = name, hostKey
			owner.do("PATCH", "/api/backup-targets/"+id, body).want(t, 200, "change")
			var details string
			if err := db.QueryRow(t.Context(), `SELECT details FROM audit_log WHERE action = 'backup.target_changed' ORDER BY id DESC LIMIT 1`).Scan(&details); err != nil {
				t.Fatal(err)
			}
			return details
		}
		if d := change("NAS 2", first); strings.Contains(d, "trusted_fingerprints") {
			t.Errorf("a new name counts as a new key: %s", d)
		}
		if d := change("NAS 2", second); !strings.Contains(d, was) || !strings.Contains(d, is) {
			t.Errorf("the audit entry does not name both keys: %s", d)
		}
	})
}
