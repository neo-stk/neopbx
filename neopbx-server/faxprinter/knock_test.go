package faxprinter

import (
	"sync/atomic"
	"testing"
	"time"
)

// A print opens the app at once when the app it opened before came and went, and at most once a minute
// when nothing came after the last opening (#2401).
func TestKnockOpensTheAppAgainOnceItCameAndWent(t *testing.T) {
	var opened atomic.Int32
	s := &Server{Wake: func() { opened.Add(1) }, mode: &AgentMode{OpenApp: true}}
	if !s.Knock() {
		t.Fatal("the first print did not open the app")
	}
	if s.Knock() {
		t.Fatal("the app was opened again while nothing came after the first opening")
	}
	// The app came, the person quit it, and prints again
	s.lastConnect.Store(time.Now().UnixNano())
	s.lastWake.Store(s.lastWake.Load() - int64(wakeAgain))
	if !s.Knock() {
		t.Fatal("a print after the app came and went waited for the minute")
	}
	// It ends right after it opens: not again within wakeAgain
	s.lastConnect.Store(time.Now().UnixNano())
	if s.Knock() {
		t.Fatal("the app was opened again within wakeAgain")
	}
	for deadline := time.Now().Add(time.Second); opened.Load() != 2 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	if n := opened.Load(); n != 2 {
		t.Fatalf("opened %d times, want 2", n)
	}
}
