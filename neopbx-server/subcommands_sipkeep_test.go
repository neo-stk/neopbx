package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A keeper that drained in a container leaves a mark beside its socket, so
// the container's restart brings it back idle; the update that gives the
// slot a new image removes the mark (review 107).
func TestADrainedKeeperIsMarkedBesideItsSocket(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "sock-b")
	if drainedBefore(socket) {
		t.Fatal("a keeper that never drained counts as drained")
	}
	if err := markDrained(socket); err != nil {
		t.Fatal(err)
	}
	if !drainedBefore(socket) {
		t.Fatal("the mark is not read back")
	}
	if fi, err := os.Stat(socket + ".drained"); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the mark is %v, %v", fi, err)
	}
	if drainedBefore(filepath.Join(filepath.Dir(socket), "sock")) {
		t.Fatal("the other slot counts as drained")
	}
}
