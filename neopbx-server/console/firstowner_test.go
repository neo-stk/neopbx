package console

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/firstowner"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// writeFirstOwnerFile writes the installer's file with the first owner
// password the way install/neopbx.sh does.
func writeFirstOwnerFile(t *testing.T, dir, username, password string) string {
	t.Helper()
	path := filepath.Join(dir, firstowner.File)
	body := "NeoPBX's first owner account, made by neopbx.sh.\nSign in and change the password: the server deletes this file then.\n\n" +
		"User name: " + username + "\nPassword:  " + password + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The installer's file with the first owner password goes, with an audit
// entry, when the account it names changes its password; a change of
// another account's password leaves it.
func TestTheFirstOwnerPasswordFileGoesWithThatPassword(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_DATA_DIR": dir})
		owner := s.setup()
		path := writeFirstOwnerFile(t, dir, "someone-else", ownerPassword)
		owner.do("PUT", "/api/me/password", map[string]string{"current_password": ownerPassword, "new_password": "second-password-1"}).
			want(t, 200, "change while the file names another account")
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("the file of another account went: %v", err)
		}
		writeFirstOwnerFile(t, dir, "Olivia", "second-password-1")
		owner.do("PUT", "/api/me/password", map[string]string{"current_password": "second-password-1", "new_password": "third-password-1"}).
			want(t, 200, "change of the account the file names")
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("the file stays after the owner changed the password: %v", err)
		}
		if n := len(auditActions(t, owner, firstowner.Action)); n != 1 {
			t.Errorf("%d audit entries %s, want 1", n, firstowner.Action)
		}
	})
}
