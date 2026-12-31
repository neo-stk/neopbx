package main

import (
	"context"
	"os"
	"testing"
	"time"
)

// What is played into the cable comes out of it: the stand-in's calls need that
// (tool/ci_desktop_standin_calls.sh sets the devices).
func TestTheCableIsHeard(t *testing.T) {
	if os.Getenv("CALL_ENGINE_MIC_DEVICE") == "" {
		t.Skip("no virtual sound cable on this computer")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	speaker := newSpeakerAnalyser()
	mic, err := startSound(ctx, speaker)
	if err != nil {
		t.Fatal(err)
	}
	if err := speaker.HearsSilence(ctx); err != nil {
		t.Fatal(err)
	}
	mic.on.Store(true)
	if err := speaker.HearsOnly(ctx, engineToneHz); err != nil {
		t.Fatal(err)
	}
}
