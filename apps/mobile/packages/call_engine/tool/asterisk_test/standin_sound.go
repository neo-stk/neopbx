//go:build !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// The microphone and the speaker are two devices.
const oneSoundDevice = false

// openSound starts CALL_ENGINE_MIC_CMD, which plays what it reads into the app's microphone, and
// CALL_ENGINE_SPEAKER_CMD, which writes what the app plays, both as 48 kHz mono s16le.
func openSound(ctx context.Context) (io.Writer, io.Reader, error) {
	command := func(name string) (*exec.Cmd, error) {
		line := strings.TrimSpace(os.Getenv(name))
		if line == "" {
			return nil, errors.New(name + " is required")
		}
		cmd := exec.CommandContext(ctx, "bash", "-c", "exec "+line)
		cmd.Stderr = os.Stderr
		return cmd, nil
	}
	mic, err := command("CALL_ENGINE_MIC_CMD")
	if err != nil {
		return nil, nil, err
	}
	in, err := mic.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := mic.Start(); err != nil {
		return nil, nil, fmt.Errorf("microphone: %w", err)
	}
	speaker, err := command("CALL_ENGINE_SPEAKER_CMD")
	if err != nil {
		return nil, nil, err
	}
	out, err := speaker.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := speaker.Start(); err != nil {
		return nil, nil, fmt.Errorf("speaker: %w", err)
	}
	return in, out, nil
}
