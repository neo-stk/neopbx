package backup

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"
)

// carriesFile is in the restore's folder: the servers whose data this one goes
// on with since a restore, by their id, and the time of the newest backup of
// each that was restored. It tells an earlier state of this server's data,
// whose newer files stay, from the data of a server that went on without this
// one, as the other server of a takeover does with the same secret.
const carriesFile = "carries.json"

func carries(dataDir string) map[string]time.Time {
	out := map[string]time.Time{}
	raw, err := os.ReadFile(filepath.Join(restoreDir(dataDir), carriesFile))
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("WARN: backup: read whose data this server goes on with: %v", err)
	}
	return out
}

// earlier reports whether the backup is an earlier state of this server's
// data: made here, or on a server before this one took its data over.
func earlier(env Env, m *Manifest) bool {
	return MadeHere(env, m) || m.ServerID != "" && !m.CreatedAt.After(carries(env.Config.DataDir)[m.ServerID])
}

// noteCarried keeps whose data the server has once a restore is committed.
func noteCarried(env Env, b RestoredBackup) {
	dir := env.Config.DataDir
	if b.ServerID == "" || b.ServerID == ServerID(dir) {
		return
	}
	all := carries(dir)
	if !b.CreatedAt.After(all[b.ServerID]) {
		return
	}
	all[b.ServerID] = b.CreatedAt
	raw, err := json.Marshal(all)
	if err == nil {
		err = writeFileAtomic(filepath.Join(restoreDir(dir), carriesFile), raw)
	}
	if err != nil {
		log.Printf("WARN: backup: keep whose data this server goes on with: %v", err)
	}
}
