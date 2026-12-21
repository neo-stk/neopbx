// Package firstowner looks after the installer's file with the first
// owner's password, DATA_DIR/first-owner-password (install/neopbx.sh and
// install/neopbx-docker.sh write it after POST /api/setup). When the
// account the file names gets a new password, by its own change, a
// password link or an invitation, or "neopbx-server reset-password", the
// file is deleted and the audit log says so: the password in it no longer
// signs in, and a password is not left in a file.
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

// Action is the audit entry of the deleted file.
const Action = "account.first_password_file_deleted"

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

// Forget runs in the transaction that gives the account a new password.
// When the file in dataDir names the account, it writes the audit entry
// in tx and returns the function that deletes the file, to be called
// after the commit; otherwise a function that does nothing. An empty
// dataDir does nothing.
func Forget(ctx context.Context, tx *store.Tx, dataDir string, actor auditlog.Actor, accountID int64, username string) (func(), error) {
	if dataDir == "" || !names(dataDir, username) {
		return func() {}, nil
	}
	err := auditlog.WriteForAccount(ctx, tx, actor, accountID, auditlog.Entry{Action: Action, TargetType: "account",
		TargetID: strconv.FormatInt(accountID, 10), Details: map[string]any{"username": username}})
	if err != nil {
		return nil, err
	}
	return func() { remove(dataDir) }, nil
}

func remove(dataDir string) {
	path := filepath.Join(dataDir, File)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("ERROR: delete the installer's file with the first owner password, %s: %v. Delete it by hand", path, err)
	}
}
