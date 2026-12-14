package faxprinter

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type streamedJob struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	Received string `json:"received_at"`
	Queued   string `json:"queued_at"`
	Offer    *bool  `json:"offer_only"`
}

type streamReply struct {
	Type   string
	Replay bool
	ID     string
	Reason string
	Jobs   []streamedJob
}

func openJobStream(t *testing.T, server *Server) (func() streamReply, func()) {
	t.Helper()
	response := app(t, server, http.MethodGet, "/events")
	scanner := bufio.NewScanner(response.Body)
	return func() streamReply {
		t.Helper()
		deadline := time.AfterFunc(5*time.Second, func() { response.Body.Close() })
		defer deadline.Stop()
		for scanner.Scan() {
			if data, ok := strings.CutPrefix(scanner.Text(), "data: "); ok {
				var reply streamReply
				if err := json.Unmarshal([]byte(data), &reply); err != nil {
					t.Fatal(err)
				}
				return reply
			}
		}
		t.Fatalf("no job event: %v", scanner.Err())
		return streamReply{}
	}, func() { response.Body.Close() }
}

func TestJobStreamReplaysAndFollowsTheSamePrintThroughConversion(t *testing.T) {
	resume := make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	jobs := newJobs(func(doc Document) (*Printout, error) { <-resume; return Convert(doc) })
	server, _ := startServerWithJobs(t, 10<<20, jobs)
	read, disconnect := openJobStream(t, server)
	defer disconnect()
	if first := read(); first.Jobs == nil || len(first.Jobs) != 0 || !first.Replay {
		t.Fatalf("initial subscription: %+v", first)
	}
	const submitted = "2026-12-10T11:00:00Z"
	jobs.Add(Document{Format: "image/pwg-raster", Data: pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"), Delivery: &Delivery{QueuedAt: submitted}})
	accepted := read()
	if accepted.Replay || len(accepted.Jobs) != 1 {
		t.Fatalf("acceptance: %+v", accepted)
	}
	job := accepted.Jobs[0]
	if job.State != "pending" || len(job.ID) != 16 || job.Offer == nil || *job.Offer || job.Received == "" || job.Queued != submitted {
		t.Fatalf("before conversion: %+v", job)
	}
	disconnect()
	next, stop := openJobStream(t, server)
	defer stop()
	if replay := next(); !replay.Replay || len(replay.Jobs) != 1 || replay.Jobs[0].ID != job.ID || replay.Jobs[0].State != "pending" {
		t.Fatalf("reconnect: %+v", replay)
	}
	jobs.pause(true, true)
	jobs.pause(false, false)
	if paused := next(); len(paused.Jobs) != 1 || paused.Jobs[0].Offer == nil || !*paused.Jobs[0].Offer {
		t.Fatalf("offer after pause: %+v", paused)
	}
	release()
	if listed := next(); len(listed.Jobs) != 1 || listed.Jobs[0].ID != job.ID || listed.Jobs[0].State != "listed" || !*listed.Jobs[0].Offer {
		t.Fatalf("finished: %+v", listed)
	}
	var pages []streamedJob
	if err := json.NewDecoder(app(t, server, http.MethodGet, "/printouts").Body).Decode(&pages); err != nil || len(pages) != 1 || pages[0].ID != job.ID || pages[0].Received != job.Received || !*pages[0].Offer {
		t.Fatalf("pages: %+v, %v", pages, err)
	}
	app(t, server, http.MethodDelete, "/printouts/"+job.ID)
	if gone := next(); gone.Jobs == nil || len(gone.Jobs) != 0 {
		t.Fatalf("discarded: %+v", gone)
	}
}

func TestJobStreamIdentifiesTheRefusalAndKeepsTheNextJob(t *testing.T) {
	server, jobs := startServer(t, 10<<20)
	read, disconnect := openJobStream(t, server)
	defer disconnect()
	read()
	jobs.Add(Document{Format: "image/pwg-raster", Data: []byte("broken"), Delivery: &Delivery{OfferOnly: true}})
	accepted := read()
	if len(accepted.Jobs) != 1 || accepted.Jobs[0].Offer == nil || !*accepted.Jobs[0].Offer {
		t.Fatalf("first job: %+v", accepted)
	}
	refused := read()
	if refused.Type != "refused" || refused.Reason != "unreadable" || refused.ID != accepted.Jobs[0].ID || refused.Jobs == nil || len(refused.Jobs) != 0 {
		t.Fatalf("refusal: %+v", refused)
	}
	jobs.Add(Document{Format: "image/pwg-raster", Data: pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"), Delivery: &Delivery{}})
	if next := read(); len(next.Jobs) != 1 || next.Jobs[0].ID == refused.ID || next.Jobs[0].Offer == nil || *next.Jobs[0].Offer {
		t.Fatalf("second job: %+v", next)
	}
}

func TestJobBoundaryIncludesAnIncomingBodyBeforeSignIn(t *testing.T) {
	server, jobs := startServer(t, 10<<20)
	work := jobs.begin()
	var snapshot []streamedJob
	if err := json.NewDecoder(app(t, server, http.MethodGet, "/jobs").Body).Decode(&snapshot); err != nil || len(snapshot) != 1 || snapshot[0].ID == "" || snapshot[0].State != "receiving" {
		t.Fatalf("sign-in snapshot: %+v, %v", snapshot, err)
	}
	read, disconnect := openJobStream(t, server)
	defer disconnect()
	read()
	jobs.Add(Document{work: work, Delivery: &Delivery{}, Format: "image/pwg-raster", Data: pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8")})
	if next := read(); len(next.Jobs) != 1 || next.Jobs[0].State != "pending" || next.Jobs[0].ID != snapshot[0].ID {
		t.Fatalf("admitted before sign-in: %+v", next)
	}
}

func TestSlowJobStreamKeepsTheInitialReplayEveryRefusalAndTheLastSet(t *testing.T) {
	jobs := NewJobs()
	first, _, take, done := jobs.subscribe()
	defer done()
	jobs.emit(Event{Type: "refused", ID: "refused", Reason: "unreadable"})
	for range streamBehind + 1 {
		jobs.put(&Printout{ID: "next"})
		jobs.Delete("next")
	}
	jobs.put(&Printout{ID: "last"})
	if !first.Replay || first.Jobs == nil || len(first.Jobs) != 0 {
		t.Fatalf("first event: %+v", first)
	}
	events, open := take()
	if !open || len(events) != streamBehind {
		t.Fatalf("%d events kept, open %v", len(events), open)
	}
	if events[0].Type != "refused" || events[0].ID != "refused" {
		t.Fatalf("the refusal went: first kept event %+v", events[0])
	}
	if last := events[len(events)-1]; len(last.Jobs) != 1 || last.Jobs[0].ID != "last" {
		t.Fatalf("last event: %+v", last)
	}
}

func TestJobStreamEndsWhenItsReaderIsGone(t *testing.T) {
	jobs := NewJobs()
	_, _, take, done := jobs.subscribe()
	defer done()
	for range streamRefusals + 1 {
		jobs.emit(Event{Type: "refused", ID: "refused", Reason: "unreadable"})
	}
	if events, open := take(); open || len(events) != 0 {
		t.Fatalf("%d events, open %v", len(events), open)
	}
}

// A set equal to the one the reader has is not sent again (#1678): an
// admission that changes nothing the app sees, a finished request without
// a document. A refusal always goes.
func TestTheStreamSendsNoUnchangedSet(t *testing.T) {
	jobs := NewJobs()
	_, _, take, done := jobs.subscribe()
	defer done()
	jobs.emit(Event{Type: "printouts"})
	if events, _ := take(); len(events) != 0 {
		t.Fatalf("the replayed empty set again: %+v", events)
	}
	jobs.put(&Printout{ID: "one", Delivery: &Delivery{}})
	jobs.emit(Event{Type: "printouts"})
	jobs.emit(Event{Type: "refused", ID: "two", Reason: "unreadable"})
	jobs.emit(Event{Type: "printouts"})
	events, _ := take()
	if len(events) != 2 || events[0].Type != "printouts" || len(events[0].Jobs) != 1 || events[1].Type != "refused" {
		t.Fatalf("events: %+v", events)
	}
	// The same job in another state is a change
	jobs.mu.Lock()
	jobs.list[0] = jobs.list[0].asOffer()
	jobs.mu.Unlock()
	jobs.emit(Event{Type: "printouts"})
	if events, _ := take(); len(events) != 1 {
		t.Fatalf("a changed set: %+v", events)
	}
}

