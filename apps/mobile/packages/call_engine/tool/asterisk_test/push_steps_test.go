package main

import (
	"context"
	"testing"
	"time"
)

// Android starts the app's process again a moment after it ended, for the
// calling service Telecom still holds: the app counts as closed only once
// that second process is gone too (#2649).
func TestCloseProcessEndsTheOneAndroidStartsAgain(t *testing.T) {
	running, restarted := "6522", false
	var died time.Time
	pidOf := func() string {
		if running == "" && !restarted && time.Since(died) > 60*time.Millisecond {
			running, restarted = "7001", true
		}
		return running
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := closeProcess(ctx, 200*time.Millisecond, 5*time.Millisecond, pidOf, func(string) { running, died = "", time.Now() }); err != nil {
		t.Fatal(err)
	}
	if !restarted || running != "" {
		t.Fatalf("closed with pid %q, started again %v", running, restarted)
	}
}
