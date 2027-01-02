package faxprinter

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"
)

// The gate of the account's CUPS queue (P149, Linux and macOS): every job
// is held from the moment it is printed (the queue's job-hold-until-default,
// and for a queue set up before that, the gate holds each job it finds).
// The program releases one job at a time, and only while
//
//   - the queue sends to the port this program listens on, and the program
//     has just proven to itself that it answers there;
//   - the person is signed in (the printer is ready);
//   - an app takes printouts: the program at sign-in releases nothing while
//     no app follows its channel, whatever "Take printouts while NeoPBX is
//     closed" says. With the setting on it opens the app instead.
//
// It takes the next job only once that one arrived (left the queue). So
// nothing is on its way to the port while no program of the account
// listens there, and nothing waits in the program's memory that a log-out
// could lose.

// GateTick is how often the gate looks at the queue.
var GateTick = time.Second

// gateGiveUp is how long a released job may stay on its way before the gate holds it again.
const gateGiveUp = 2 * time.Minute

// wokeFor is how long after the app was opened for a print that print still opens the fax window.
const wokeFor = 2 * time.Minute

type gate struct {
	started    time.Time
	inflight   int32
	releasedAt time.Time
	seen       map[int32]bool
}

// RunGate runs the gate until stop closes. Nothing to do without a CUPS queue.
func (s *Server) RunGate(stop <-chan struct{}) {
	g := &gate{seen: map[int32]bool{}, started: time.Now()}
	t := time.NewTicker(GateTick)
	defer t.Stop()
	for {
		s.gateStep(g)
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}

// mayRelease reports whether the gate may let a job go to the program now.
func (s *Server) mayRelease(cups *CUPS) bool {
	c := s.Control
	if c.Status().State != StateReady || s.Background && !s.AppConnected() {
		return false
	}
	queues, err := cups.Queues(c.Reg.User)
	if err != nil {
		return false
	}
	for _, q := range queues {
		if q.Name == c.Reg.Queue {
			return s.port != 0 && q.faxPortFor(c.Reg.User) == s.port
		}
	}
	return false
}

func (s *Server) gateStep(g *gate) {
	c := s.Control
	cups, ok := c.cups()
	if !ok {
		return
	}
	c.apply.Lock()
	defer c.apply.Unlock()
	jobs, err := cups.waitingJobs(c.Reg)
	if err != nil {
		return
	}
	release := s.mayRelease(cups)
	ids := make([]int32, 0, len(jobs))
	for id := range jobs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	hold := func(id int32) {
		if err := cups.hold(c.Reg, id); err != nil {
			if s.Log != nil {
				s.Log(redact(fmt.Sprintf("job %d not held: %v", id, err), s.secret()))
			}
			return
		}
		job := jobs[id]
		job.state, job.holdUntil = jobHeld, "indefinite"
		jobs[id] = job
	}
	// The job on its way: arrived once it left the queue
	if g.inflight != 0 {
		job, still := jobs[g.inflight]
		switch {
		case !still:
			g.inflight = 0
		case job.state == jobHeld:
			g.inflight = 0
		case !release || job.state != jobProcessing && time.Since(g.releasedAt) > gateGiveUp:
			// The app went, the port is no longer this program's, or CUPS put it back to try later
			hold(g.inflight)
			g.inflight = 0
		}
	}
	// Whatever CUPS would send that the gate did not release is held: a queue set up before its
	// default, a job CUPS tries again. One the program may take right now goes on.
	for _, id := range ids {
		job := jobs[id]
		if id == g.inflight || job.state != jobPending && job.state != jobProcessing {
			continue
		}
		if release && g.inflight == 0 && job.state == jobProcessing {
			g.inflight, g.releasedAt = id, time.Now()
			continue
		}
		hold(id)
	}
	if !release {
		// A print while no app follows: the app is opened when the setting says so (Knock decides)
		// and that print, and only it, opens the fax window once the app takes it (P149)
		for _, id := range ids {
			if !g.seen[id] && s.Background && !s.AppConnected() && s.Knock() {
				// Only a print made since this program runs is the one that opened the app
				if created := time.Unix(int64(jobs[id].created), 0); !created.Before(g.started.Truncate(time.Second)) {
					c.woke, c.wokeAt = int64(id), c.now()
				}
			}
			g.seen[id] = true
		}
		return
	}
	for _, id := range ids {
		g.seen[id] = true
	}
	if g.inflight != 0 {
		return
	}
	for _, id := range ids {
		job := jobs[id]
		if job.state != jobHeld || job.holdUntil != "indefinite" {
			// Held by the person for later, or by CUPS for something else: theirs
			continue
		}
		if !s.provesItself() {
			if s.Log != nil {
				s.Log("the printer's port answers with another program: nothing is released")
			}
			return
		}
		if err := cups.release(c.Reg, id); err != nil {
			if s.Log != nil {
				s.Log(redact(fmt.Sprintf("job %d not released: %v", id, err), s.secret()))
			}
			return
		}
		g.inflight, g.releasedAt = id, time.Now()
		return
	}
}

// provesItself asks the port this program listens on for the proof of its
// channel's token: true only when this program answers there.
func (s *Server) provesItself() bool {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil || s.port == 0 {
		return false
	}
	nonce := hex.EncodeToString(raw[:])
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/app/proof?nonce=%s", s.port, nonce))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var out struct {
		Proof string `json:"proof"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&out) != nil {
		return false
	}
	return same(out.Proof, TokenProof(s.AppToken, nonce))
}
