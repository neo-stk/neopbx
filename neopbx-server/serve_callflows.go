package main

import (
	"context"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// newFlowRuntime makes the engine side of call flows (docs/call-flows.md):
// the resolver of the destination kind call_flow over the store, with
// prompts from the sound packs, HTTP requests through the SSRF guard and
// the company phonebook as the first lookup provider. The mail queue is
// set once the console's mail service exists (SetMailer).
func newFlowRuntime(db *store.DB, secret string, voice *prompts.Library, extensionState func(id string) string) (*callflows.Runtime, *callflows.Store, error) {
	flows, err := callflows.New(db, secret)
	if err != nil {
		return nil, nil, err
	}
	rt := &callflows.Runtime{
		Flows: flows,
		Requests: callflows.HTTPRequester{Settings: func(ctx context.Context) (callflows.Settings, error) {
			return callflows.LoadSettings(ctx, db)
		}},
		Lookups:        map[string]callflows.LookupProvider{"phonebook": callflows.PhonebookLookup{DB: db}},
		ExtensionState: extensionState,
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

// What a call flow records goes to the recording part (#546), and
// Asterisk's copy goes when the call ends. A server that stopped in the
// middle of a call leaves copies behind, and what a speech input step
// heard; they go after a day. The messages of version 1.0.0 are in no
// other place and stay their 30 days.
const (
	flowCopiesKept     = 24 * time.Hour
	flowRecordingsKept = 30 * 24 * time.Hour
)

// addFlowRecordingsJob removes what is left in Asterisk's folder of call
// flow recordings, once an hour.
func addFlowRecordingsJob(registry *jobs.Registry, spool string) {
	if spool == "" {
		return
	}
	dir := filepath.Join(spool, "recording", "callflows")
	registry.Add("call flow recordings", func(ctx context.Context) {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			if n := removeOldRecordings(dir, time.Now()); n > 0 {
				log.Printf("call flows: removed %d recordings Asterisk had left", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
}

// removeOldRecordings deletes the files in dir whose time is over at now
// and returns how many went.
func removeOldRecordings(dir string, now time.Time) int {
	n := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		kept := flowRecordingsKept
		name := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
		if _, id, ok := strings.Cut(name, "-"); ok && (recording.IsMessageID(id) || strings.HasPrefix(id, callflows.HeardMark)) {
			kept = flowCopiesKept
		}
		if info, err := d.Info(); err == nil && info.ModTime().Before(now.Add(-kept)) {
			if os.Remove(path) == nil {
				n++
			}
		}
		return nil
	})
	return n
}
