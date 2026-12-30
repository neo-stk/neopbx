//go:build browsercalls

package browsercalls

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// A visitor of a website calls through a live chat widget (#615,
// docs/live-chat.md "Calls from the browser"): the page, the widget's
// scripts, the grant, the guest socket and the guest endpoints are the
// product's. The website is a server of its own next to the console, with
// one page per widget:
//
//	/desk    calls Ben
//	/support calls the queue Support, whose agent is Ben
//	/night   calls the queue Night desk, where nobody is on duty: Cleo gets
//	         its callers
//	/probe   calls Ben too: for the spec that tries other numbers, so its
//	         tries leave the others their calls of the hour
//
// The widgets, extensions and queues are in the console's store, the farm's
// extensions and queues in the engine's memory, so visitors turns the one
// into the other when the engine asks for a grant.
type visitors struct {
	svc *widget.Service
	mu  sync.Mutex
	// dest maps a destination of the store to the farm's
	dest map[engine.Ref]engine.Ref
}

// The queues of the website's callers.
const (
	supportQueue = "support"
	nightQueue   = "night"
)

// visitorPages are the website's pages in the order their widgets are made,
// so the page's widget has the id of its place.
var visitorPages = []string{"desk", "support", "night", "probe"}

// visitorSlots is how many visitors a widget carries at once.
const visitorSlots = 2

func newVisitors(db *store.DB) *visitors {
	v := &visitors{svc: widget.NewService(widget.Options{DB: db}), dest: map[engine.Ref]engine.Ref{}}
	v.svc.SetCallsReady(func() bool { return true })
	return v
}

func (v *visitors) ClaimGuest(ctx context.Context, resource string) (engine.Guest, bool) {
	g, ok := v.svc.ClaimGuest(ctx, resource)
	if ok {
		v.mu.Lock()
		g.Destination = v.dest[g.Destination]
		v.mu.Unlock()
	}
	return g, ok
}

func (v *visitors) GuestEnded(id string) { v.svc.GuestEnded(id) }

// slots writes the widgets' guest endpoints, as widget.Part does from the
// store: the widgets are made only once the console runs.
func (v *visitors) slots(cfg *astconf.Config) {
	for i := range visitorPages {
		for n := 1; n <= visitorSlots; n++ {
			cfg.Guests = append(cfg.Guests, astconf.Guest{Name: widget.SlotName(int64(i+1), n), CallerName: "Website"})
		}
	}
}

// queues runs the queues inside the engine. Support offers a callback on
// key 2, which a visitor, who has no number, must not get.
func (v *visitors) queues(t *testing.T) func(*engine.Config) func(*engine.Engine) {
	return func(cfg *engine.Config) func(*engine.Engine) {
		m := queues.New(queues.Options{RetryPause: time.Second})
		m.Register(cfg.Destinations)
		cfg.Directory = m.Directory(cfg.Directory)
		return func(eng *engine.Engine) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := m.Attach(ctx, eng); err != nil {
				t.Fatal(err)
			}
			if err := m.Load(ctx, queues.Snapshot{Queues: []queues.Queue{
				{ID: supportQueue, Number: "801", Name: "Support", Strategy: queues.RingAll, Ring: 45 * time.Second, StatsReset: queues.ResetNever,
					Callback: queues.CallbackOffer, CallbackAfter: time.Second, CallbackKey: "2", CallbackPrefix: "9",
					Agents: []queues.Agent{{ExtensionID: "ben", Skill: 1, LoggedIn: true}}},
				{ID: nightQueue, Number: "802", Name: "Night desk", Strategy: queues.RingAll, Ring: 45 * time.Second, StatsReset: queues.ResetNever,
					NoAgents: engine.Ref{Kind: engine.DestinationExtension, ID: "cleo"},
					Agents:   []queues.Agent{{ExtensionID: "ben", Skill: 1}}},
			}}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// startWebsite puts what the widgets call into the console's store, makes
// the widgets through the console's API and serves the website. Ada takes
// the chats, so a visitor can start one and press Call us in it.
func startWebsite(t *testing.T, v *visitors, srv consoleServer, pbx *calls.PBX) string {
	t.Helper()
	keys := map[string]string{}
	site := serveSite(t, srv.ip, func(w http.ResponseWriter, r *http.Request) {
		key, ok := keys[r.PathValue("page")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Backup plans</title></head>
<body><main><h1>Fernhill IT backup plans</h1></main>
<script src="%s/widget/v1/widget.js" data-neopbx-widget="%s" async></script></body></html>`, srv.url, html.EscapeString(key))
	})
	type made struct {
		Data struct {
			ID        string `json:"id"`
			PublicKey string `json:"public_key"`
		} `json:"data"`
	}
	add := func(path string, body map[string]any) made {
		var out made
		postJSON(t, srv.owner, srv.url, path, body, &out)
		return out
	}
	ben := add("/api/extensions", map[string]any{"number": "202", "name": "Ben Kohl"}).Data.ID
	support := add("/api/queues", map[string]any{"number": "801", "name": "Support"}).Data.ID
	night := add("/api/queues", map[string]any{"number": "802", "name": "Night desk"}).Data.ID
	farm := map[string]struct {
		kind, id string
		ref      engine.Ref
	}{
		"desk":    {calling.KindExtension, ben, engine.Ref{Kind: engine.DestinationExtension, ID: "ben"}},
		"probe":   {calling.KindExtension, ben, engine.Ref{Kind: engine.DestinationExtension, ID: "ben"}},
		"support": {queues.Kind, support, engine.Ref{Kind: queues.Kind, ID: supportQueue}},
		"night":   {queues.Kind, night, engine.Ref{Kind: queues.Kind, ID: nightQueue}},
	}
	for i, page := range visitorPages {
		d := farm[page]
		v.mu.Lock()
		v.dest[engine.Ref{Kind: engine.DestinationKind(d.kind), ID: d.id}] = d.ref
		v.mu.Unlock()
		w := add("/api/live-chat/widgets", map[string]any{
			"name": "Website " + page, "allowed_origins": []string{site}, "challenge": "off",
			"destination":  map[string]any{"kind": calling.KindExtension, "id": srv.adasExtension},
			"call_enabled": true, "call_destination": map[string]any{"kind": d.kind, "id": d.id},
			"limits": map[string]any{"sessions_per_hour": 120, "messages_per_minute": 20, "calls_per_hour": 30, "calls_at_once": visitorSlots,
				"max_call_seconds": 600, "waiting_chats": 100, "answer_minutes": 30, "chats_per_day": 200, "widget_chats_per_day": 1000},
		})
		if w.Data.ID != fmt.Sprint(i+1) {
			t.Fatalf("the widget of /%s has id %s, its endpoints were written for %d", page, w.Data.ID, i+1)
		}
		keys[page] = w.Data.PublicKey
	}
	return site
}

func serveSite(t *testing.T, ip string, page http.HandlerFunc) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{page}", page)
	url, _ := serveTLS(t, mux, ip)
	return url
}
