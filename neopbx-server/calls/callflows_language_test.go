//go:build calls

package calls_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// tonePacks installs a prompt pack per language whose every sound is one
// tone of that language, and puts the files into Asterisk at the same
// paths, so the server's prompt resolver picks the files and the caller
// hears which language it picked.
func tonePacks(t *testing.T, pbx *calls.PBX, cat *prompts.Catalogue, tones map[string]float64) *prompts.Library {
	t.Helper()
	dir := t.TempDir()
	var list []*pack.Installed
	for lang, hz := range tones {
		m := &pack.Manifest{Format: pack.Format, Kind: pack.KindPrompts, Name: lang + "-tones", Version: "0123456789ab", Language: lang,
			Formats: []string{"wav"}}
		files := map[string][]byte{}
		wav := sandbox.ToneWAV([]float64{hz}, 2*time.Second)
		for _, s := range cat.Sounds(lang) {
			m.Sounds = append(m.Sounds, pack.Sound{ID: s.ID, Key: s.Key, Text: s.Text, DurationMS: 2000})
			files[m.FilePath(s.ID, "wav")] = wav
		}
		var b bytes.Buffer
		must(t, pack.Write(&b, m, files))
		p, _, err := pack.Install(b.Bytes(), dir)
		must(t, err)
		list = append(list, p)
	}
	lib := prompts.NewLibrary(cat)
	lib.SetPacks(list)
	up := map[string][]byte{}
	must(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".wav" {
			return err
		}
		data, err := os.ReadFile(path)
		up[path[1:]] = data
		return err
	}))
	must(t, pbx.Asterisk.Put(pbx.Context(), sandbox.Upload{Dir: "/", Files: up}))
	return lib
}

// The language a caller chose in a flow is the queue's too (item 4 of the
// #941/#947 review): a flow switches to German and puts the call into a
// queue whose own language is English; the queue's greeting comes from
// the German pack, as the real prompt resolver picks it. The caller's
// choice wins over the queue's language; without one the queue's holds.
func TestTheLanguageAFlowChoseIsTheQueuesToo(t *testing.T) {
	t.Parallel()
	toneDE, toneEN := phonefarm.Tones[2], phonefarm.Tones[3]
	cat, err := prompts.Load()
	must(t, err)
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion, Variables: []callflows.Variable{},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "german", Type: callflows.TypeSetLanguage, Config: cfg(callflows.SetLanguageConfig{Language: "de"})},
			{ID: "queue", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "number", Number: "801"})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "german"}, {From: "german", Port: "next", To: "queue"}}}
	prog, fs := callflows.Check(d, callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	rt := &callflows.Runtime{Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1},
		Program: prog}}, Speaker: callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{}}}
	player := &lateLibrary{}
	m := queues.New(queues.Options{RetryPause: time.Second, Announcer: player})
	s := outsideSetup(func(r *engine.Routing) {
		x := r.DIDs[carriersim.RegistrationDID(1)]
		x.Destination = engine.Ref{Kind: callflows.Kind, ID: "1"}
		r.DIDs[x.Number] = x
	})
	s.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
		dests := engine.NewDestinations(20 * time.Second)
		dests.Register(callflows.Kind, rt)
		m.Register(dests)
		cfg.Destinations = dests
		cfg.Directory = m.Directory(cfg.Directory)
		return func(eng *engine.Engine) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			must(t, m.Attach(ctx, eng))
			must(t, m.Load(ctx, queues.Snapshot{Queues: []queues.Queue{{ID: "q1", Number: "801", Name: "Support", Strategy: queues.Hunt,
				Ring: 15 * time.Second, StatsReset: queues.ResetNever, Language: "en", Intro: "queue.welcome",
				Agents: []queues.Agent{{ExtensionID: "bob", Skill: 1, LoggedIn: true}}}}}))
		}
	}
	pbx := calls.Start(t, s)
	t.Cleanup(rt.Wait)
	lib := tonePacks(t, pbx, cat, map[string]float64{"de": toneDE, "en": toneEN})
	player.set(queues.PromptPlayer{Library: lib, Language: func() string { return "en" }})
	pbx.WaitRegistered()
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, toneDE))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
}

// lateLibrary is the queue's announcer once the packs are in Asterisk.
type lateLibrary struct {
	mu sync.Mutex
	p  queues.PromptPlayer
}

func (l *lateLibrary) set(p queues.PromptPlayer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.p = p
}

func (l *lateLibrary) Play(c *engine.Call, leg *engine.Leg, language string, list ...queues.Prompt) (asterisk.PlaybackID, error) {
	l.mu.Lock()
	p := l.p
	l.mu.Unlock()
	return p.Play(c, leg, language, list...)
}
