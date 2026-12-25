package lookup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

type oneScore struct {
	mu         sync.Mutex
	department int64
	waiting    bool
}

func (o *oneScore) set(waiting bool) { o.mu.Lock(); o.waiting = waiting; o.mu.Unlock() }

func (o *oneScore) CallScore(_ context.Context, _ string, covers func(int64) bool) (int, int64, bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !covers(o.department) || o.waiting {
		return 0, 0, covers(o.department) && o.waiting, nil
	}
	return 4, o.department, false, nil
}

// A provider that takes the scores logs a recorded call once its score is
// there, also after a restart, or without one after ScoreWait; one without
// the switch logs it at once and names none (#2844).
func TestALoggedCallCarriesItsScore(t *testing.T) {
	f := newFixture(t)
	at := store.TimeValue(f.now)
	sales, err := f.db.Insert(t.Context(), `INSERT INTO departments (name, created_at, updated_at) VALUES ('Sales', ?, ?)`, at, at)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	logged := map[string][]string{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"contacts": []map[string]any{{"id": "c-9", "first_name": "Nora", "last_name": "Vogel"}}})
			return
		}
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		defer mu.Unlock()
		who := strings.Split(r.URL.Path, "/")[1]
		logged[who] = append(logged[who], b["call"]+":"+b["score"])
		w.WriteHeader(http.StatusCreated)
	}))
	defer api.Close()
	tpl, _ := Shipped(TemplateRESTJSON)
	add := func(name string, send bool, departments ...int64) {
		m := tpl.Mapping
		m.Journal = &Request{Method: http.MethodPost, Path: "/calls", ContentType: "application/json", Answer: FormatJSON, Body: `{"call":"{call.id}","score":"{call.sentiment}"}`}
		p := Provider{Name: name, Template: tpl.ID, Enabled: true, BaseURL: api.URL + "/" + name, AuthKind: AuthNone, SearchLimit: DefaultSearchLimit,
			AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 1000, CacheSeconds: 60, LogCalls: true, SendSentiment: send, Mapping: m, Departments: departments}
		if err := p.Check(); err != nil {
			t.Fatal(err)
		}
		f.save(p)
	}
	add("plain", false)
	add("takes", true)
	// It serves the call's department, not the recording's
	add("elsewhere", true, support)
	scores := &oneScore{department: sales, waiting: true}
	start := func(s *Service) context.CancelFunc {
		s.scoreEvery = 20 * time.Millisecond
		s.SetScores(scores)
		ctx, cancel := context.WithCancel(t.Context())
		go s.Run(ctx)
		return cancel
	}
	stop := start(f.s)
	call := func(s *Service, id string) {
		s.LogCall(engine.CallRecord{ID: id, Direction: engine.DirectionInbound, DepartmentID: "1", From: engine.Party{Number: nora},
			To: engine.Party{Extension: "201"}, StartedAt: f.now, AnsweredAt: f.now, EndedAt: f.now.Add(time.Minute), Outcome: engine.OutcomeAnswered})
	}
	want := func(who string, calls ...string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			mu.Lock()
			got := strings.Join(logged[who], " ")
			mu.Unlock()
			if got == strings.Join(calls, " ") {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s logged %q, want %q", who, got, calls)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	call(f.s, "c1")
	want("plain", "c1:")
	want("elsewhere", "c1:")
	time.Sleep(100 * time.Millisecond)
	want("takes")
	// The server restarts while the call waits
	stop()
	again, err := New(Options{DB: f.db, Secret: testSecret, Now: func() time.Time { return f.now }})
	if err != nil {
		t.Fatal(err)
	}
	defer start(again)()
	scores.set(false)
	want("takes", "c1:4")
	call(again, "c2")
	want("takes", "c1:4", "c2:4")
	want("plain", "c1:", "c2:")
	var left int
	if err := f.db.QueryRow(t.Context(), `SELECT COUNT(*) FROM lookup_waiting_calls`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d calls still wait (%v)", left, err)
	}
}

// A call whose score never comes is logged without it once the wait is
// over, and one whose provider was switched off meanwhile goes nowhere.
func TestAWaitForAScoreEnds(t *testing.T) {
	f := newFixture(t)
	f.s.SetScores(&oneScore{department: support, waiting: true})
	tpl, _ := Shipped(TemplateRESTJSON)
	m := tpl.Mapping
	m.Journal = &Request{Method: http.MethodPost, Path: "/calls", ContentType: "application/json", Answer: FormatJSON, Body: `{"score":"{call.sentiment}"}`}
	p := f.save(Provider{Name: "CRM", Template: tpl.ID, Enabled: true, BaseURL: "https://crm.example", AuthKind: AuthNone, SearchLimit: DefaultSearchLimit,
		AllowedNetworks: []string{}, TimeoutMS: 1000, LogCalls: true, SendSentiment: true, Mapping: m})
	queued := func() int {
		n := 0
		f.s.mu.Lock()
		defer f.s.mu.Unlock()
		for _, q := range f.s.queues {
			n += len(q)
		}
		return n
	}
	j := providerJob{p: p, e164: nora, vars: Vars{"call.id": "c1"}}
	if !f.s.waitsForScore(t.Context(), &j, support) {
		t.Fatal("the call does not wait")
	}
	// No worker reads this queue: it shows what is handed over
	f.s.queues = map[int64]chan providerJob{p.ID: make(chan providerJob, 10)}
	f.now = f.now.Add(ScoreWait - time.Second)
	f.s.sendWaiting(t.Context())
	if queued() != 0 {
		t.Fatal("it is logged before the wait is over")
	}
	f.now = f.now.Add(2 * time.Second)
	// It keeps waiting while nobody can tell a help line
	for _, name := range [][2]string{{"sites", "sites_away"}, {"sites_away", "sites"}} {
		if _, err := f.db.Exec(t.Context(), "ALTER TABLE "+name[0]+" RENAME TO "+name[1]); err != nil {
			t.Fatal(err)
		}
		if name[1] == "sites_away" {
			f.s.sendWaiting(t.Context())
			if queued() != 0 {
				t.Fatal("it is logged without the check")
			}
		}
	}
	f.s.sendWaiting(t.Context())
	if queued() != 1 {
		t.Fatalf("%d calls logged after the wait", queued())
	}
	j.vars = Vars{"call.id": "c2"}
	f.s.waitsForScore(t.Context(), &j, support)
	p.LogCalls = false
	f.save(p)
	f.now = f.now.Add(ScoreWait)
	f.s.sendWaiting(t.Context())
	var left int
	if err := f.db.QueryRow(t.Context(), `SELECT COUNT(*) FROM lookup_waiting_calls`).Scan(&left); err != nil || left != 0 || queued() != 1 {
		t.Errorf("a provider that logs no calls any more: %d wait, %d logged (%v)", left, queued(), err)
	}
	// The switch without the value in the call request does nothing, so it
	// is refused
	p.Mapping.Journal = tpl.Mapping.Journal
	if err := p.Check(); !errors.Is(err, ErrScoreUnmapped) {
		t.Errorf("an unmapped score: %v", err)
	}
}

// A call that waited behind others is sent as the provider is by then: with
// the switch off without its score, and not at all once it logs no calls.
func TestAQueuedCallGoesByTheProviderAsItIsThen(t *testing.T) {
	f := newFixture(t)
	f.s.SetScores(&oneScore{department: support})
	var logged []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"contacts":[{"id":"c-9","first_name":"Nora"}]}`))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		logged = append(logged, string(raw))
	}))
	defer api.Close()
	tpl, _ := Shipped(TemplateRESTJSON)
	m := tpl.Mapping
	m.Journal = &Request{Method: http.MethodPost, Path: "/calls", ContentType: "application/json", Answer: FormatJSON, Body: `{"score":"{call.sentiment}"}`}
	p := f.save(Provider{Name: "CRM", Template: tpl.ID, Enabled: true, BaseURL: api.URL, AuthKind: AuthNone, SearchLimit: DefaultSearchLimit,
		AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 1000, LogCalls: true, SendSentiment: true, Mapping: m, Departments: []int64{support}})
	j := providerJob{p: p, e164: nora, plan: f.s.plan(t.Context()), vars: Vars{"call.id": "c1"}}
	f.s.logAt(t.Context(), j)
	p.SendSentiment = false
	f.save(p)
	f.s.logAt(t.Context(), j)
	p.LogCalls = false
	f.save(p)
	f.s.logAt(t.Context(), j)
	if want := []string{`{"score":"4"}`, `{"score":""}`}; !slices.Equal(logged, want) {
		t.Errorf("logged %q, want %q", logged, want)
	}
}

// A provider whose last department is deleted goes off instead of serving
// every department; one with another left goes on.
func TestAProviderGoesOffWithItsLastDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		at := store.TimeValue(time.Now())
		sales, err := db.Insert(ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES ('Sales', ?, ?)`, at, at)
		if err != nil {
			t.Fatal(err)
		}
		tpl, _ := Shipped(TemplateRESTJSON)
		ids := map[string]int64{}
		err = db.InTx(ctx, func(tx *store.Tx) error {
			for name, departments := range map[string][]int64{"last": {sales}, "both": {1, sales}, "all": nil} {
				id, err := Create(ctx, tx, Provider{Name: name, Template: tpl.ID, Enabled: true, BaseURL: "https://crm.example", AuthKind: AuthNone,
					AllowedNetworks: []string{}, TimeoutMS: 1000, Mapping: tpl.Mapping, Departments: departments}, time.Now())
				if err != nil {
					return err
				}
				ids[name] = id
			}
			return access.DeleteDepartment(ctx, tx, sales)
		})
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]bool{"last": false, "both": true, "all": true} {
			if p, err := Get(ctx, db, ids[name]); err != nil || p.Enabled != want {
				t.Errorf("%s: enabled %v (%v), want %v", name, p.Enabled, err, want)
			}
		}
	})
}
