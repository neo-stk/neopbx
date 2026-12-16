//go:build windows

package faxprinter

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// The step compares the start of the process that started it with its own:
// each read from its own process.
func TestTheStepReadsTheStartOfTheProcessThatStartedIt(t *testing.T) {
	if a := startedBy(); !a.Known || a.SID != WindowsSID() {
		t.Fatalf("the test's own starter: %+v", a)
	}
	t.Cleanup(func() { startOf = processStart })
	self := time.Now()
	startOf = func(h windows.Handle) time.Time {
		if h == windows.CurrentProcess() {
			return self
		}
		return self.Add(time.Second)
	}
	if a := startedBy(); a.Known {
		t.Fatalf("a starter that started after this process counts: %+v", a)
	}
}
