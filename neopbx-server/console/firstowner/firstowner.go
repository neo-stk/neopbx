// Package firstowner looks after the installer's file with the first
// owner's password, DATA_DIR/first-owner-password (install/neopbx.sh and
// install/neopbx-docker.sh write it after POST /api/setup). When the
// account the file names gets a new password (by its own change, a
// password link, an invitation or "neopbx-server reset-password"), is
// disabled or deleted, or moves to sign-in through an identity provider,
// the file is deleted and the audit log says so: the password in it no
// longer signs in, and a password is not left in a file. When the file
// cannot be deleted, the audit log says that instead (#2536).
package firstowner

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// File is the file's name in the data folder; the install scripts use
// the same (FIRST_PASSWORD_FILE).
const File = "first-owner-password"

// Action is the audit entry of the deleted file, and ActionKept the one
// of a file that could not be deleted.
const (
	Action     = "account.first_password_file_deleted"
	ActionKept = "account.first_password_file_not_deleted"
)

// usernameLabel starts the line of the file that names the account.
const usernameLabel = "User name:"

// names reports whether the file in dataDir names the account username.
func names(dataDir, username string) bool {
	f, err := os.Open(filepath.Join(dataDir, File))
	if err != nil {
		return false
	}
	defer f.Close()
	lines := bufio.NewScanner(io.LimitReader(f, 4096))
	for lines.Scan() {
		if rest, ok := strings.CutPrefix(lines.Text(), usernameLabel); ok {
			return strings.EqualFold(strings.TrimSpace(rest), username)
		}
	}
	return false
}

// Forget answers, for a transaction that gives the account a new
// password, disables or deletes it or moves it to a provider's sign-in,
// the function to call after the commit. When the file in dataDir names
// the account, that function deletes the file and writes the audit entry
// Action, or ActionKept with the error when the file stays. An empty
// dataDir does nothing.
func Forget(db *store.DB, dataDir string, actor auditlog.Actor, accountID int64, username string) func(ctx context.Context) {
	return func(ctx context.Context) {
		if dataDir == "" || !names(dataDir, username) {
			return
		}
		// The file goes after the commit: a request that ends now still
		// gets its entry
		ctx = context.WithoutCancel(ctx)
		path := filepath.Join(dataDir, File)
		action, details := Action, map[string]any{"username": username}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("ERROR: delete the installer's file with the first owner password, %s: %v. Delete it by hand", path, err)
			action, details["error"] = ActionKept, err.Error()
		}
		if err := auditlog.WriteForAccount(ctx, db, actor, accountID, auditlog.Entry{Action: action, TargetType: "account",
			TargetID: strconv.FormatInt(accountID, 10), Details: details}); err != nil {
			log.Printf("ERROR: audit entry %s for account %d: %v", action, accountID, err)
		}
	}
}
