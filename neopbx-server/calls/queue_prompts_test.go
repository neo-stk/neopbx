//go:build calls

package calls_test

import (
	"context"
	"math"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// queuePack is an English sound pack with every sound of the catalogue,
// installed where the server would install it. Every sound is short
// silence until toned gives it a tone.
type queuePack struct {
	t      *testing.T
	m      *pack.Manifest
	lib    *prompts.Library
	byFile map[string]string
	tone   map[string]float64
}

const queuePackDir = "/var/lib/neopbx/media/sounds/queuetest-000000000001"

func newQueuePack(t *testing.T) *queuePack {
	cat := prompts.MustLoad()
	m := &pack.Manifest{Format: pack.Format, Kind: pack.KindPrompts, Name: "queuetest", Version: "000000000001", Language: "en",
		Formats: audio.Formats}
	p := &queuePack{t: t, m: m, lib: prompts.NewLibrary(cat), byFile: map[string]string{}, tone: map[string]float64{}}
	for _, s := range cat.Sounds("en") {
		m.Sounds = append(m.Sounds, pack.Sound{ID: s.ID, Key: s.Key, DurationMS: 100})
		p.byFile[pack.FileName(s.ID)] = s.ID
	}
	// A manifest lists its sounds by id, as the pack builder writes it
	sort.Slice(m.Sounds, func(i, j int) bool { return m.Sounds[i].ID < m.Sounds[j].ID })
	p.lib.SetPacks([]*pack.Installed{{Manifest: m, Dir: queuePackDir}})
	return p
}

// sounds lists the sounds the queue's prompt plays, in order, as the
// server's prompt player resolves it.
func (p *queuePack) sounds(pr queues.Prompt) []string {
	p.t.Helper()
	media, err := prompts.Player{Library: p.lib, Languages: []string{"en"}}.Media(queues.Items(pr)...)
	must(p.t, err)
	var out []string
	for _, ref := range media {
		for file, id := range p.byFile {
			if strings.HasSuffix(ref, "/"+file) {
				out = append(out, id)
			}
		}
	}
	if len(out) != len(media) {
		p.t.Fatalf("%s resolves to %q, of which only %q are sounds of the pack", pr.ID, media, out)
	}
	return out
}

// uploads gives the toned sounds 0.7 s of their tone and writes the pack's
// files for the Asterisk container.
func (p *queuePack) uploads() []sandbox.Upload {
	files := map[string][]byte{}
	for i, s := range p.m.Sounds {
		sig := audio.Signal{Rate: 8000, Samples: make([]float64, 800)}
		if f, ok := p.tone[s.ID]; ok {
			sig.Samples = make([]float64, 5600)
			for j := range sig.Samples {
				sig.Samples[j] = 0.5 * math.Sin(2*math.Pi*f*float64(j)/8000)
			}
		}
		enc := audio.Encode(sig)
		p.m.Sounds[i].DurationMS = enc.DurationMS
		for format, b := range enc.Files {
			files["neopbx/media/sounds/queuetest-000000000001/"+p.m.FilePath(s.ID, format)] = b
		}
	}
	return []sandbox.Upload{{Dir: "/var/lib", Files: files}}
}

// The queue's prompts through the server's prompt player and a sound pack
// in the real Asterisk (#312): the second caller hears their position,
// with the number said; the first is offered a callback, with its key,
// books it and hears that it is booked.
func TestQueuePromptsPlayFromTheSoundPack(t *testing.T) {
	t.Parallel()
	const position, number, offer, key, booked = 1000.0, 1120.0, 1250.0, 1400.0, 1180.0
	p := newQueuePack(t)
	pos := p.sounds(queues.Prompt{ID: queues.PromptPosition, Vars: map[string]int64{"position": 2}})
	off := p.sounds(queues.Prompt{ID: queues.PromptCallbackOffer, Key: "2"})
	book := p.sounds(queues.Prompt{ID: queues.PromptCallbackBooked})
	if len(pos) < 2 || len(off) < 2 {
		t.Fatalf("position %q and offer %q: want the number and the key as sounds of their own", pos, off)
	}
	// The words of each prompt sound its tone; the number two and the key
	// two are sounds of the language and sound their own
	p.tone[pos[0]] = position
	for _, id := range pos[1:] {
		p.tone[id] = number
	}
	for _, id := range off {
		if strings.HasPrefix(id, queues.PromptCallbackOffer) {
			p.tone[id] = offer
		} else {
			p.tone[id] = key
		}
	}
	for _, id := range book {
		p.tone[id] = booked
	}

	m := queues.New(queues.Options{RetryPause: time.Second, Announcer: queues.PromptPlayer{Library: p.lib, Language: func() string { return "en" }}})
	q := support(func(q *queues.Queue) {
		q.PositionEvery = 4 * time.Second
		q.Callback, q.CallbackAfter, q.CallbackKey = queues.CallbackOffer, 8*time.Second, "2"
		for i := range q.Agents {
			q.Agents[i].LoggedIn = false
		}
	})
	users := append(queueUsers(), calls.Extension{ID: "dave", Number: "204", Name: "Dave Example", Devices: []calls.Device{{ID: "d1"}}})
	pbx := calls.Start(t, calls.Setup{Extensions: users, Uploads: p.uploads(),
		RunInEngine: func(cfg *engine.Config) func(*engine.Engine) {
			dests := engine.NewDestinations(20 * time.Second)
			m.Register(dests)
			cfg.Destinations = dests
			cfg.Directory = m.Directory(cfg.Directory)
			return func(eng *engine.Engine) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				must(t, m.Attach(ctx, eng))
				must(t, m.Load(ctx, queues.Snapshot{Queues: []queues.Queue{q}}))
			}
		}})
	ctx := pbx.Context()

	first, err := pbx.Phone("a1").Dial(ctx, "801")
	must(t, err)
	must(t, first.WaitAnswered(ctx))
	second, err := pbx.Phone("d1").Dial(ctx, "801")
	must(t, err)
	must(t, second.WaitAnswered(ctx))
	must(t, second.Hears(ctx, position))
	must(t, second.Hears(ctx, number))

	must(t, first.Hears(ctx, offer))
	must(t, first.Hears(ctx, key))
	must(t, first.SendDTMF(ctx, "2"))
	must(t, first.Hears(ctx, booked))
	must(t, first.WaitEnded(ctx))
	l, err := m.Live(ctx, "q1")
	must(t, err)
	if len(l.Callers) != 2 || !l.Callers[0].Callback {
		t.Fatalf("callers %+v", l.Callers)
	}
	must(t, second.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)
}

// A recording in the default prompt set takes the place of the pack's sound
// in a queue, which names no set (#2679).
func TestAQueueSpeaksWithTheDefaultPromptSet(t *testing.T) {
	t.Parallel()
	const packs, own = 1000.0, 1250.0
	p := newQueuePack(t)
	next := p.sounds(queues.Prompt{ID: queues.PromptPositionNext})
	p.tone[next[0]] = packs
	p.lib.SetRecordings(map[prompts.CustomKey]string{{Set: 1, Language: "en", Sound: next[0]}: recorded("own")}, prompts.Sets{Standard: 1})

	m := queues.New(queues.Options{Announcer: queues.PromptPlayer{Library: p.lib, Language: func() string { return "en" }}})
	q := support(func(q *queues.Queue) {
		q.PositionEvery = 3 * time.Second
		for i := range q.Agents {
			q.Agents[i].LoggedIn = false
		}
	})
	pbx := calls.Start(t, calls.Setup{Extensions: queueUsers(), Uploads: p.uploads(),
		RunInEngine: func(cfg *engine.Config) func(*engine.Engine) {
			dests := engine.NewDestinations(20 * time.Second)
			m.Register(dests)
			cfg.Destinations = dests
			cfg.Directory = m.Directory(cfg.Directory)
			return func(eng *engine.Engine) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				must(t, m.Attach(ctx, eng))
				must(t, m.Load(ctx, queues.Snapshot{Queues: []queues.Queue{q}}))
			}
		}})
	putMedia(t, pbx, recordings(map[string]float64{"own": own}))
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "801")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, own))
	must(t, out.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}
