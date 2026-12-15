package faxprinter

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The program keeps in its folder how many accepted printouts it holds that
// the app has not dealt with: a number in the file "held", nothing else, no
// name and no page. A program that ends with printouts still held (the app
// crashed or was killed, the computer went off) leaves the number behind,
// and the next start reports it as lost, so the person can print again
// (#1566).
const heldFile = "held"

// TakeLost returns the number an earlier program left behind and starts
// again at zero.
func TakeLost(dir string) int {
	b, err := os.ReadFile(filepath.Join(dir, heldFile))
	n, convErr := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || convErr != nil || n < 0 {
		n = 0
	}
	_ = SaveHeld(dir, 0)
	return n
}

// SaveHeld keeps the number of printouts the program holds.
func SaveHeld(dir string, n int) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, heldFile+".tmp")
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(n)+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, heldFile))
}

// KeepHeld has the jobs keep their number in dir from now on and returns
// how many printouts the program before them lost.
func (j *Jobs) KeepHeld(dir string, log func(error)) int {
	lost := TakeLost(dir)
	j.mu.Lock()
	defer j.mu.Unlock()
	j.OnHeld = func(n int) {
		if err := SaveHeld(dir, n); err != nil && log != nil {
			log(err)
		}
	}
	j.held = j.heldLocked()
	j.OnHeld(j.held)
	return lost
}
