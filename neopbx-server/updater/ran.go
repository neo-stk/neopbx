package updater

import "path/filepath"

// Ran is DATA_DIR/updates/ran.json: the version that last ran on the data
// folder, written once its start is through. A start of a newer one is an
// update, whoever put the binary in place.
type Ran struct {
	Version string `json:"version"`
}

func ranPath(dataDir string) string { return filepath.Join(UpdatesDir(dataDir), "ran.json") }

// LastRan is the version that last ran on the data folder, "" for none
// noted (1.0.0 notes none).
func LastRan(dataDir string) string {
	var r Ran
	if readJSON(ranPath(dataDir), &r) != nil {
		return ""
	}
	return r.Version
}

// WriteRan notes the version that runs on the data folder.
func WriteRan(dataDir, version string) error {
	if LastRan(dataDir) == version {
		return nil
	}
	if err := makeFolder(UpdatesDir(dataDir)); err != nil {
		return err
	}
	return writeJSON(ranPath(dataDir), Ran{Version: version})
}
