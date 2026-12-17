package main

import (
	"context"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// newFlowRuntime makes the engine side of call flows (docs/call-flows.md):
// the resolver of the destination kind call_flow over the store, with
// prompts from the sound packs, HTTP requests through the SSRF guard and
// the company phonebook as the first lookup provider. The mail queue is
// set once the console's mail service exists (SetMailer).
func newFlowRuntime(db *store.DB, secret string, voice *prompts.Library, hub *live.Hub) (*callflows.Runtime, *callflows.Store, error) {
	flows, err := callflows.New(db, secret)
	if err != nil {
		return nil, nil, err
	}
	rt := &callflows.Runtime{
		Flows: flows,
		Requests: callflows.HTTPRequester{Settings: func(ctx context.Context) (callflows.Settings, error) {
			return callflows.LoadSettings(ctx, db)
		}},
		Lookups: map[string]callflows.LookupProvider{"phonebook": callflows.PhonebookLookup{DB: db}},
		ExtensionState: func(id string) string {
			for _, p := range hub.Snapshot().Presence {
				if p.ID == id {
					return string(p.State)
				}
			}
			return "offline"
		},
	}
	// The variables of calls in flows, for a restart (#2016)
	if rt.Vars, err = callflows.NewDBVars(db, secret); err != nil {
		return nil, nil, err
	}
	if voice != nil {
		rt.Speaker = callflows.PromptSpeaker{Library: voice}
	}
	// A call someone places to try a draft runs the draft
	rt.Drafts = flows.DraftRunning
	flows.Runtime = rt
	return rt, flows, nil
}

// flowRecordingsKept is how long recordings a call flow made stay on
// disk.
const flowRecordingsKept = 30 * 24 * time.Hour

// addFlowRecordingsJob removes recordings of call flows older than 30 days
// from Asterisk's recording folder, once an hour.
func addFlowRecordingsJob(registry *jobs.Registry, spool string) {
	if spool == "" {
		return
	}
	dir := filepath.Join(spool, "recording", "callflows")
	registry.Add("call flow recordings", func(ctx context.Context) {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			if n := removeOld(dir, time.Now().Add(-flowRecordingsKept)); n > 0 {
				log.Printf("call flows: removed %d old recordings", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
}

// removeOld deletes the files in dir last changed before cut and returns
// how many went.
func removeOld(dir string, cut time.Time) int {
	n := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().Before(cut) {
			if os.Remove(path) == nil {
				n++
			}
		}
		return nil
	})
	return n
}
