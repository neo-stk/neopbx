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
//   - OpenApp ("Take printouts while NeoPBX is closed", P94): the print
//     waits in the system's queue and the program opens the app; off, the
//     program takes it, and the app offers it at its next start.
//   - SignedOut: the person signed out of every phone system and the queue
//     stays for prints that wait in it. The print waits in the system's
//     queue, and nothing opens the app.
type AgentMode struct {
	OpenApp   bool `json:"open_app"`
	SignedOut bool `json:"signed_out"`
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

// HeldJobs are the account's jobs the program held in CUPS when it ended
// (P145): released by a later program once the queue sends to the port it
// answers on, never while another program may have that port.
type HeldJobs struct {
	Queue string  `json:"queue"`
	IDs   []int32 `json:"ids"`
}

const heldJobsFile = "held-jobs.json"

// SaveHeldJobs adds jobs to the ones held for a queue.
func SaveHeldJobs(dir string, h HeldJobs) error {
	if old, ok := LoadHeldJobs(dir); ok && old.Queue == h.Queue {
		for _, id := range old.IDs {
			if !slices.Contains(h.IDs, id) {
				h.IDs = append(h.IDs, id)
			}
		}
	}
	slices.Sort(h.IDs)
	b, _ := json.Marshal(h)
	return WriteOwnFile(filepath.Join(dir, heldJobsFile), b)
}

// LoadHeldJobs reads the held jobs; false when there are none.
func LoadHeldJobs(dir string) (HeldJobs, bool) {
	var h HeldJobs
	b, err := os.ReadFile(filepath.Join(dir, heldJobsFile))
	if err != nil || json.Unmarshal(b, &h) != nil || len(h.IDs) == 0 {
		return HeldJobs{}, false
	}
	return h, true
}

// ForgetHeldJobs drops the list once the jobs are released.
func ForgetHeldJobs(dir string) error {
	if err := os.Remove(filepath.Join(dir, heldJobsFile)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// HoldWaiting holds the account's jobs in its CUPS queue before the
// program ends (P145), and notes them for a later program, which releases
// them (ReleaseHeld). Nothing to do on Windows (no port) or before the
// queue is in.
func (c *Control) HoldWaiting(dir string) error {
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
	ids, err := cups.HoldWaiting(c.Reg)
	if len(ids) > 0 {
		if e := SaveHeldJobs(dir, HeldJobs{Queue: c.Reg.Queue, IDs: ids}); e != nil && err == nil {
			err = e
		}
	}
	return err
}

// ReleaseHeld releases what an earlier program held, once CUPS's queue
// sends to the port this program answers on (the same port, or a new one
// the queue was given since): never to a port another program may hold.
func (c *Control) ReleaseHeld(dir string, listening int) error {
	h, ok := LoadHeldJobs(dir)
	cups, isCUPS := c.cups()
	if !ok || !isCUPS || h.Queue != c.Reg.Queue {
		return nil
	}
	c.apply.Lock()
	defer c.apply.Unlock()
	queues, err := cups.Queues(c.Reg.User)
	if err != nil {
		return err
	}
	for _, q := range queues {
		if q.Name == h.Queue && q.faxPortFor(c.Reg.User) == listening {
			if err := cups.Release(c.Reg, h.IDs); err != nil {
				return err
			}
			return ForgetHeldJobs(dir)
		}
	}
	return nil
}

func (c *Control) cups() (*CUPS, bool) {
	if c == nil || !c.Manage || c.Reg.Queue == "" {
		return nil, false
	}
	cups, ok := c.Setup.(*CUPS)
	return cups, ok
}
