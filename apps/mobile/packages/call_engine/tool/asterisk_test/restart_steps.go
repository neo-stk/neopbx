package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// The server's restart (#2311): the desktop app's calling test restarts the
// NeoPBX server as an update does while a call runs and while one rings,
// with the SIP keeper holding Asterisk's side of the app's connection.
//
//	CALL_ENGINE_RESTART_CMD       restarts the server; it gets the seconds the
//	                              server stays down as its last argument
//	                              (ci.yml: up.sh restart <name>)
//	CALL_ENGINE_KEEPER_STATUS_CMD prints how many connections the SIP keeper
//	                              holds (neopbx-server sip-keeper status)
//	CALL_ENGINE_ASTERISK_CONTAINER the Asterisk container, paused while the
//	                              server comes back so that Asterisk answers
//	                              the app's first REGISTER late
func (c *controlServer) addRestartSteps(mux *http.ServeMux) {
	mux.HandleFunc("GET /step/restart-server", canRestart)
	mux.HandleFunc("POST /step/restart-server", c.restartServer)
	mux.HandleFunc("POST /step/ring-b", c.ringB)
	mux.HandleFunc("POST /step/answer-ringing-b", c.answerRingingB)
	mux.HandleFunc("POST /step/verify-b-stopped-ringing", c.verifyBStoppedRinging)
}

// ringB waits until phone B rings and leaves the call ringing: it rings
// through a server's restart, then B answers it or the app cancels it
// (#2324 review 96 B3).
func (c *controlServer) ringB(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	call, err := c.phoneB.WaitCall(ctx)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B wait call: %v", err)})
		return
	}
	c.mu.Lock()
	c.ringingB = call
	c.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// answerRingingB answers the call ring-b left ringing.
func (c *controlServer) answerRingingB(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	call := c.ringingB
	c.ringingB = nil
	c.mu.Unlock()
	if call == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "phone B has no call ringing"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	if err := call.Answer(ctx); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B answer: %v", err)})
		return
	}
	c.mu.Lock()
	c.activeCallB = call
	c.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// verifyBStoppedRinging waits until the call ring-b left ringing ended
// without an answer, and says after how long.
func (c *controlServer) verifyBStoppedRinging(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	call := c.ringingB
	c.ringingB = nil
	c.mu.Unlock()
	if call == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "phone B has no call ringing"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	start := time.Now()
	if err := call.WaitEnded(ctx); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B still rings: %v", err)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "took_ms": time.Since(start).Milliseconds()})
}

// canRestart says whether the restart cases can run. ci.yml sets the restart
// command on main and nightly only: they take about a minute and a half, too
// long for every pull request.
func canRestart(w http.ResponseWriter, _ *http.Request) {
	available := os.Getenv("CALL_ENGINE_RESTART_CMD") != ""
	if !available {
		fmt.Println("asterisk_test: the server restart cases are skipped, CALL_ENGINE_RESTART_CMD is not set")
	}
	writeJSON(w, http.StatusOK, map[string]bool{"available": available})
}

// restartServer restarts the server and answers once it answers again: how
// long the restart took and what the keeper held before it. With
// call_from_b_when_back, phone B calls that number the moment the server is
// back, before the app's socket has found it again.
func (c *controlServer) restartServer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DownSeconds       int    `json:"down_seconds"`
		CallFromBWhenBack string `json:"call_from_b_when_back"`
		// PauseAsteriskSeconds pauses Asterisk from one second into the
		// server's down time for that long: the app's socket opens on the
		// new server and its first REGISTER waits (#2311 review B3)
		PauseAsteriskSeconds int `json:"pause_asterisk_seconds"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	cmd := os.Getenv("CALL_ENGINE_RESTART_CMD")
	if cmd == "" {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "CALL_ENGINE_RESTART_CMD is not set"})
		return
	}
	container := os.Getenv("CALL_ENGINE_ASTERISK_CONTAINER")
	if in.PauseAsteriskSeconds > 0 && container == "" {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "CALL_ENGINE_ASTERISK_CONTAINER is not set"})
		return
	}
	held := keeperHeld()
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	start := time.Now()
	type result struct {
		out []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := exec.CommandContext(ctx, "bash", "-c", cmd+" "+strconv.Itoa(in.DownSeconds)).CombinedOutput()
		done <- result{out, err}
	}()
	var pausedAt time.Time
	if in.PauseAsteriskSeconds > 0 {
		time.Sleep(time.Second)
		if out, err := exec.Command("docker", "pause", container).CombinedOutput(); err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("pause Asterisk: %v: %s", err, out)})
			return
		}
		pausedAt = time.Now()
		fmt.Printf("asterisk_test: Asterisk paused for %d s while the server comes back\n", in.PauseAsteriskSeconds)
	}
	res := <-done
	out, err := res.out, res.err
	took := time.Since(start)
	if !pausedAt.IsZero() {
		time.AfterFunc(time.Until(pausedAt.Add(time.Duration(in.PauseAsteriskSeconds)*time.Second)), func() {
			if out, err := exec.Command("docker", "unpause", container).CombinedOutput(); err != nil {
				fmt.Printf("asterisk_test: unpause Asterisk: %v: %s\n", err, out)
				return
			}
			fmt.Println("asterisk_test: Asterisk answers again")
		})
	}
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("restart: %v: %s", err, strings.TrimSpace(string(out)))})
		return
	}
	fmt.Printf("asterisk_test: the server restarted in %v (down %d s), the SIP keeper held %d before\n", took.Round(time.Millisecond), in.DownSeconds, held)
	if in.CallFromBWhenBack != "" {
		done := make(chan error, 1)
		c.mu.Lock()
		c.activeCallB = nil
		c.pendingDialDone = done
		c.mu.Unlock()
		go func() {
			dialCtx, cancel := context.WithTimeout(c.runCtx, stepTimeout)
			defer cancel()
			call, err := c.phoneB.Dial(dialCtx, in.CallFromBWhenBack)
			if err == nil {
				c.mu.Lock()
				c.activeCallB = call
				c.mu.Unlock()
			}
			done <- err
			close(done)
		}()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "took_ms": took.Milliseconds(), "keeper_held": held})
}

// keeperHeld is how many connections the SIP keeper holds, -1 when the
// test runs without one.
func keeperHeld() int {
	cmd := os.Getenv("CALL_ENGINE_KEEPER_STATUS_CMD")
	if cmd == "" {
		return -1
	}
	out, err := exec.Command("bash", "-c", cmd).Output()
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return -1
	}
	return n
}
