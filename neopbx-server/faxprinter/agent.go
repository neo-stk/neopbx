package faxprinter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
)

// AgentMode is what the program at sign-in does with a print while no app
// follows its channel (P145), kept in the printer's folder so a program
// started at sign-in knows it before any app:
//
//   - OpenApp ("Open NeoPBX when something is printed", P94): the print
//     waits in the system's queue and the program opens the app; off, the
//     program takes it, and the app offers it at its next start.
//   - SignedOut: the person signed out of every phone system and the queue
//     stays for prints that wait in it. The print waits in the system's
//     queue, and nothing opens the app.
//   - PreviewOff ("Keep the fax preview ready" off): no renderer waits for
//     the next print on Windows (WarmRenderer); each print starts its own.
type AgentMode struct {
	OpenApp    bool `json:"open_app"`
	SignedOut  bool `json:"signed_out"`
	PreviewOff bool `json:"preview_off,omitempty"`
}

const agentModeFile = "agent-mode.json"

// LoadAgentMode reads the mode; without a file the app is opened, as P94's default.
func LoadAgentMode(dir string) AgentMode {
	m := AgentMode{OpenApp: true}
	if b, err := os.ReadFile(filepath.Join(dir, agentModeFile)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// SaveAgentMode writes the mode.
func SaveAgentMode(dir string, m AgentMode) error {
	b, _ := json.Marshal(m)
	return WriteOwnFile(filepath.Join(dir, agentModeFile), b)
}

// HoldWaiting holds the account's jobs in its CUPS queue that are not
// held yet, before the program ends or while it may not release them
// (P149). Nothing to do on Windows (no port) or before the queue is in.
func (c *Control) HoldWaiting() error {
	cups, ok := c.cups()
	if !ok {
		return nil
	}
	c.apply.Lock()
	defer c.apply.Unlock()
	// A queue taken out already holds nothing
	queues, err := cups.Queues(c.Reg.User)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(queues, func(q Queue) bool { return q.Name == c.Reg.Queue && q.faxPortFor(c.Reg.User) != 0 }) {
		return nil
	}
	return cups.HoldWaiting(c.Reg)
}

func (c *Control) cups() (*CUPS, bool) {
	if c == nil || !c.Manage || c.Reg.Queue == "" {
		return nil, false
	}
	cups, ok := c.Setup.(*CUPS)
	return cups, ok
}
