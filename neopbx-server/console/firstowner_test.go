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

		// The file goes with an account that is disabled or deleted too
		// (#2536)
		main := defaultDepartment(t, owner)
		for i, step := range []struct{ name, method, path string }{{"frank", "POST", "/disable"}, {"gina", "DELETE", ""}} {
			id := s.addUser(owner, step.name, main, "user")
			writeFirstOwnerFile(t, dir, step.name, step.name+"-password")
			owner.do(step.method, "/api/users/"+id+step.path, nil).want(t, 200, step.method+" "+step.name)
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("the file stays after %s %s: %v", step.method, step.name, err)
			}
			if n := len(auditActions(t, owner, firstowner.Action)); n != i+2 {
				t.Errorf("after %s %s: %d audit entries %s, want %d", step.method, step.name, n, firstowner.Action, i+2)
			}
		}

		// A file that cannot be deleted stays, and the log says so. Root
		// deletes it anyway
		if os.Geteuid() == 0 {
			return
		}
		writeFirstOwnerFile(t, dir, "Olivia", "third-password-1")
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		owner.do("PUT", "/api/me/password", map[string]string{"current_password": "third-password-1", "new_password": "fourth-password-1"}).
			want(t, 200, "change while the file cannot be deleted")
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("the file went from a folder it cannot be deleted from: %v", err)
		}
		if n := len(auditActions(t, owner, firstowner.Action)); n != 3 {
			t.Errorf("%d audit entries %s, want 3: the log names a file deleted that stays", n, firstowner.Action)
		}
		if n := len(auditActions(t, owner, firstowner.ActionKept)); n != 1 {
			t.Errorf("%d audit entries %s, want 1", n, firstowner.ActionKept)
		}
	})
}
