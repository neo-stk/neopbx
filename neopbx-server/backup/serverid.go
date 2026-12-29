package backup

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// ServerIDFile is the file in the data folder with a random id of this
// server. No backup holds it and no restore replaces it: two servers that
// share the server secret since a takeover tell their backups apart by it. It
// is no secret.
const ServerIDFile = "server-id"

// ServerID is the server's id, made the first time; "" while the data folder
// takes none, which a backup does without.
func ServerID(dataDir string) string {
	path := filepath.Join(dataDir, ServerIDFile)
	read := func() (string, error) {
		b, err := os.ReadFile(path)
		return strings.TrimSpace(string(b)), err
	}
	id, err := read()
	if err == nil && id != "" {
		return id
	}
	if err == nil {
		// Empty: a server that stopped while it wrote it
		err = os.Remove(path)
	}
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		raw := make([]byte, 16)
		if _, err = rand.Read(raw); err == nil {
			id = hex.EncodeToString(raw)
			// Readable for the server also when the command line made it as root
			err = writeNew(path, []byte(id+"\n"), 0o644)
		}
		if errors.Is(err, fs.ErrExist) {
			id, err = read()
		}
	}
	if err != nil {
		slog.Warn("backup: the server's id does not read, so its backups are told apart by the secret alone", "file", path, "error", err)
		return ""
	}
	return id
}

// writeNew writes a file that is whole as soon as it is there, and fails with
// fs.ErrExist when it is there already.
func writeNew(path string, data []byte, mode fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close())
	if err == nil {
		err = os.Link(f.Name(), path)
	}
	if err == nil {
		syncDir(filepath.Dir(path))
	}
	return err
}

// MadeHere reports whether this server made the backup. One from before
// backups named their server counts by its secret, and so does every one while
// this server's id does not read.
func MadeHere(env Env, m *Manifest) bool {
	if m.ServerID != "" {
		if id := ServerID(env.Config.DataDir); id != "" {
			return m.ServerID == id
		}
	}
	own := Fingerprint(installSecret(env))
	return own != "" && m.SecretFingerprint == own
}
