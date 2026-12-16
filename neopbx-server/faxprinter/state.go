package faxprinter

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
)

// State is the printer's own settings, in state.json of its folder (the
// app's data folder), readable by the account only: the port, the
// printer's UUID, and whether the printer was put into the system. The
// secret in the printer's address is not among them: the app keeps it in
// the system's key store and hands it over at start. Nothing of a print
// job is ever written.
type State struct {
	Port       int    `json:"port"`
	UUID       string `json:"uuid"`
	Registered bool   `json:"registered"`
	// Queue is the printer's name in the system (CUPS's queue, Windows' printer)
	Queue string `json:"queue,omitempty"`
}

// The ports a printer takes: above the usual services, below the systems' ephemeral range.
const portLow, portHigh = 20000, 32000

// RandomPort picks a port.
func RandomPort() int {
	n, _ := rand.Int(rand.Reader, big.NewInt(portHigh-portLow))
	return portLow + int(n.Int64())
}

var uuidRE = regexp.MustCompile(`^urn:uuid:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// LoadState reads the state of a folder, makes what is missing or broken and
// saves it.
func LoadState(dir string) (State, error) {
	s, fixed, err := readState(dir)
	if fixed != s || err != nil {
		if err := SaveState(dir, fixed); err != nil {
			return fixed, err
		}
	}
	return fixed, nil
}

// ReadState reads the state of a folder and makes what is missing or broken,
// without writing anything there: for a folder that is not the running
// account's own to change (MayChange).
func ReadState(dir string) State {
	_, fixed, _ := readState(dir)
	return fixed
}

func readState(dir string) (read, fixed State, err error) {
	raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err == nil {
		_ = json.Unmarshal(raw, &read)
	}
	fixed = read
	if fixed.Port < 1024 || fixed.Port > 65535 {
		fixed.Port = RandomPort()
	}
	if !uuidRE.MatchString(fixed.UUID) {
		fixed.UUID = newUUID()
	}
	return read, fixed, err
}

// SaveState writes the state, readable by the account only.
func SaveState(dir string, s State) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("faxprinter: %w", err)
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := filepath.Join(dir, "state.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("faxprinter: %w", err)
	}
	return os.Rename(tmp, filepath.Join(dir, "state.json"))
}

// HasState reports whether a folder holds the printer's state, that is
// whether the printer ever ran there.
func HasState(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "state.json"))
	return err == nil
}

// Forget deletes the printer's state and the Windows printer's spool from
// its folder once the printer is out of the system: the secret goes with it.
func Forget(dir string) error {
	for _, name := range []string{"state.json", "state.json.tmp", heldFile, heldFile + ".tmp", agentModeFile} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("faxprinter: %w", err)
		}
	}
	for _, name := range []string{"spool", "taken"} {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("faxprinter: %w", err)
		}
	}
	return nil
}

// WriteOwnFile writes a file of the account's only, whole or not at all.
func WriteOwnFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
