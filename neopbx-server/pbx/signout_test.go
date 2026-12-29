package pbx

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

type answersInTurn struct {
	t       *testing.T
	file    string
	answers []error
	asked   int
}

func (c *answersInTurn) Send(context.Context, string) error { return nil }

func (c *answersInTurn) Command(_ context.Context, command string) (string, error) {
	if data, err := os.ReadFile(c.file); err != nil || string(data) != "[trk-1]\ntype = endpoint\n" {
		c.t.Errorf("Asterisk is asked before the file is written: %q, %v", data, err)
	}
	if command != registrations {
		c.t.Errorf("the command %q", command)
	}
	c.asked++
	if err := c.answers[c.asked-1]; err != nil {
		return "", err
	}
	return "Module 'res_pjsip_outbound_registration.so' reloaded successfully.\n", nil
}

// A standby server signs its lines out as soon as Asterisk takes the command.
func TestAStandbySignsItsLinesOut(t *testing.T) {
	was := signOutAgain
	signOutAgain = 10 * time.Millisecond
	t.Cleanup(func() { signOutAgain = was })
	dir := t.TempDir()
	c := &answersInTurn{t: t, file: filepath.Join(dir, astconf.FilePJSIPTrunks), answers: []error{ErrNotRunning, errUnanswered, nil}}
	SignOutLines(t.Context(), dir, c)
	if c.asked != 0 {
		t.Error("a server without lines asks Asterisk")
	}
	if err := os.WriteFile(c.file, []byte("[trk-1]\ntype = endpoint\n[trk-1]\ntype = registration\nline = yes\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	SignOutLines(t.Context(), dir, c)
	if c.asked != 3 {
		t.Errorf("Asterisk was asked %d times, want 3", c.asked)
	}
}
