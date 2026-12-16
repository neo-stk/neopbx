package faxprinter

import (
	"os"
	"testing"
)

// The tests' printer lists and descriptors answer at once: a read tried
// again does not wait.
func TestMain(m *testing.M) {
	descriptorRetry = 0
	os.Exit(m.Run())
}
