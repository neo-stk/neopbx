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
	t    *testing.T
	file string
	// answers are errors, or what Asterisk prints
	answers []any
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
	if err, failed := c.answers[c.asked-1].(error); failed {
		return "", err
	}
	return c.answers[c.asked-1].(string), nil
}

// A standby server signs its lines out as soon as Asterisk takes the command.
func TestAStandbySignsItsLinesOut(t *testing.T) {
	was := signOutAgain
	signOutAgain = 10 * time.Millisecond
	t.Cleanup(func() { signOutAgain = was })
	dir := t.TempDir()
	c := &answersInTurn{t: t, file: filepath.Join(dir, astconf.FilePJSIPTrunks), answers: []any{ErrNotRunning, errUnanswered,
		"A module reload request is already in progress; please be patient\n", "Module 'res_pjsip_outbound_registration.so' reloaded successfully.\n"}}
	SignOutLines(t.Context(), dir, c)
	if c.asked != 0 {
		t.Error("a server without lines asks Asterisk")
	}
	if err := os.WriteFile(c.file, []byte("[trk-1]\ntype = endpoint\n[trk-1]\ntype = registration\nline = yes\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	SignOutLines(t.Context(), dir, c)
	if c.asked != 4 {
		t.Errorf("Asterisk was asked %d times, want 4", c.asked)
	}
}

// A reload that finds another one under way did not happen.
func TestAReloadBesideAnotherOneDidNotHappen(t *testing.T) {
	for out, want := range map[string]bool{
		"A module reload request is already in progress; please be patient\n": false,
		"Module 'res_pjsip.so' reloaded successfully.\n":                      true,
		"": true,
	} {
		if got := reloaded(out); got != want {
			t.Errorf("%q: %v, want %v", out, got, want)
		}
	}
}

// reloadAnswers is a remote console that answers "core reload" in turn, and
// the last answer from then on.
type reloadAnswers struct {
	answers []string
	asked   int
}

func (c *reloadAnswers) Send(context.Context, string) error { return nil }

func (c *reloadAnswers) Command(_ context.Context, command string) (string, error) {
	if command != "core reload" {
		return "", os.ErrInvalid
	}
	c.asked++
	return c.answers[min(c.asked, len(c.answers))-1], nil
}

// After a restore the files in custom/ are read, also when Asterisk is still
// busy with the reloads of the apply before.
func TestReadAgainWaitsForAnotherReload(t *testing.T) {
	was := readAgainWait
	readAgainWait = time.Millisecond
	t.Cleanup(func() { readAgainWait = was })
	const busy = "A module reload request is already in progress; please be patient\n"
	c := &reloadAnswers{answers: []string{busy, busy, ""}}
	if err := (&Service{o: Options{Control: c}}).ReadAgain(t.Context()); err != nil || c.asked != 3 {
		t.Errorf("asked %d times: %v, want 3 and no error", c.asked, err)
	}
	c = &reloadAnswers{answers: []string{busy}}
	if err := (&Service{o: Options{Control: c}}).ReadAgain(t.Context()); err == nil || c.asked != readAgainTries {
		t.Errorf("a reload that never ends: asked %d times, %v", c.asked, err)
	}
}
