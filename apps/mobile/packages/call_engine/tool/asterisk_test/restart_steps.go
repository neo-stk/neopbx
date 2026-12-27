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
//	CALL_ENGINE_UPDATE_CMD        updates the server as install/neopbx.sh
//	                              does: a newer SIP keeper beside the old one,
//	                              the old one drained, the server restarted
//	                              (#2319)
//	CALL_ENGINE_SERVER_LOG        the server's log, where it says it moves a
//	                              device off the old keeper
func (c *controlServer) addRestartSteps(mux *http.ServeMux) {
	mux.HandleFunc("GET /step/update-server", canUpdate)
	mux.HandleFunc("POST /step/update-server", c.updateServer)
	mux.HandleFunc("POST /step/verify-not-moved", c.verifyNotMoved)
	mux.HandleFunc("POST /step/call-b-after-move", c.callBAfterMove)
	mux.HandleFunc("POST /step/verify-old-keeper-ended", verifyOldKeeperEnded)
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
// command in the nightly run and in runs started by hand only.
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
		// CheckAppWhileDown has Asterisk check the phones one second into the
		// server's down time, as it does by itself once a minute, and waits until
		// it calls the app unreachable: down_seconds must be 5 or more (#3247)
		CheckAppWhileDown bool `json:"check_app_while_down"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	cmd := os.Getenv("CALL_ENGINE_RESTART_CMD")
	if cmd == "" {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "CALL_ENGINE_RESTART_CMD is not set"})
		return
	}
	container := os.Getenv("CALL_ENGINE_ASTERISK_CONTAINER")
	if (in.PauseAsteriskSeconds > 0 || in.CheckAppWhileDown) && container == "" {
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
	var checked error
	if in.CheckAppWhileDown {
		time.Sleep(time.Second)
		checked = appUnreachable(ctx, container)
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
	if checked != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": checked.Error()})
		return
	}
	fmt.Printf("asterisk_test: the server restarted in %v (down %d s), the SIP keeper held %d before\n", took.Round(time.Millisecond), in.DownSeconds, held)
	if in.CallFromBWhenBack != "" {
		c.dialFromB(in.CallFromBWhenBack)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "took_ms": took.Milliseconds(), "keeper_held": held})
}

// appUnreachable has Asterisk check every device and waits until one, the app,
// did not answer: Asterisk gives up after 3 seconds.
func appUnreachable(ctx context.Context, container string) error {
	contacts := func() (all, gone []string, err error) {
		out, err := exec.CommandContext(ctx, "docker", "exec", container, "asterisk", "-rx", "pjsip show contacts").CombinedOutput()
		if err != nil {
			return nil, nil, fmt.Errorf("list Asterisk's contacts: %v: %s", err, out)
		}
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) < 5 || f[0] != "Contact:" || !strings.HasPrefix(f[1], "dev-") {
				continue
			}
			device, _, _ := strings.Cut(f[1], "/")
			all = append(all, device)
			if f[len(f)-2] == "Unavail" {
				gone = append(gone, device)
			}
		}
		return all, gone, nil
	}
	all, _, err := contacts()
	if err != nil {
		return err
	}
	for _, device := range all {
		if out, err := exec.CommandContext(ctx, "docker", "exec", container, "asterisk", "-rx", "pjsip qualify "+device).CombinedOutput(); err != nil {
			return fmt.Errorf("check %s: %v: %s", device, err, out)
		}
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		_, gone, err := contacts()
		if err != nil {
			return err
		}
		if len(gone) > 0 {
			fmt.Printf("asterisk_test: Asterisk calls %v unreachable while the server is down\n", gone)
			return nil
		}
	}
	return fmt.Errorf("Asterisk calls none of %v unreachable while the server is down", all)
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

// movedLine is what the server logs as it moves a device off an old SIP
// keeper, just before it closes the device's socket (#2319).
const movedLine = "moving it off the SIP keeper"

// canUpdate says whether the update case can run: ci.yml sets the update
// command where it sets the restart command.
func canUpdate(w http.ResponseWriter, _ *http.Request) {
	available := os.Getenv("CALL_ENGINE_UPDATE_CMD") != "" && os.Getenv("CALL_ENGINE_SERVER_LOG") != ""
	if !available {
		fmt.Println("asterisk_test: the update case is skipped, CALL_ENGINE_UPDATE_CMD or CALL_ENGINE_SERVER_LOG is not set")
	}
	writeJSON(w, http.StatusOK, map[string]bool{"available": available})
}

// updateServer updates the server and answers once it answers again. The
// server's log from here on is what the move steps read.
func (c *controlServer) updateServer(w http.ResponseWriter, r *http.Request) {
	cmd := os.Getenv("CALL_ENGINE_UPDATE_CMD")
	if cmd == "" {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "CALL_ENGINE_UPDATE_CMD is not set"})
		return
	}
	st, err := os.Stat(os.Getenv("CALL_ENGINE_SERVER_LOG"))
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("the server's log: %v", err)})
		return
	}
	c.mu.Lock()
	c.logFrom = st.Size()
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	start := time.Now()
	out, err := exec.CommandContext(ctx, "bash", "-c", cmd).CombinedOutput()
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("update: %v: %s", err, strings.TrimSpace(string(out)))})
		return
	}
	fmt.Printf("asterisk_test: the server updated in %v\n", time.Since(start).Round(time.Millisecond))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "took_ms": time.Since(start).Milliseconds()})
}

// logSinceUpdate is the server's log since update-server.
func (c *controlServer) logSinceUpdate() (string, error) {
	data, err := os.ReadFile(os.Getenv("CALL_ENGINE_SERVER_LOG"))
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	from := c.logFrom
	c.mu.Unlock()
	if from > int64(len(data)) {
		from = 0
	}
	return string(data[from:]), nil
}

// verifyNotMoved checks that the server moved no device since the update:
// the app is in a call, so it stays on the old keeper.
func (c *controlServer) verifyNotMoved(w http.ResponseWriter, _ *http.Request) {
	text, err := c.logSinceUpdate()
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, movedLine) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "the server moved a device in a call: " + line})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// callBAfterMove waits until the server moves a device off the old keeper,
// then has phone B call target after_ms later, while the app's socket is
// still away: the call rings once the app registered on the newer keeper.
func (c *controlServer) callBAfterMove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Target  string `json:"target"`
		AfterMs int    `json:"after_ms"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if in.Target == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "target is required"})
		return
	}
	if in.AfterMs <= 0 {
		in.AfterMs = 500
	}
	// The server looks every 10 s and moves a device only between its
	// REGISTER refreshes: within the first half of what Asterisk granted
	start := time.Now()
	deadline := start.Add(3 * time.Minute)
	for {
		text, err := c.logSinceUpdate()
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		if strings.Contains(text, movedLine) {
			break
		}
		if time.Now().After(deadline) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "the server moved no device in 3 minutes"})
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	waited := time.Since(start)
	time.Sleep(time.Duration(in.AfterMs) * time.Millisecond)
	c.dialFromB(in.Target)
	fmt.Printf("asterisk_test: the server moved the app %v after the update's end; B calls %s %d ms later\n", waited.Round(time.Millisecond), in.Target, in.AfterMs)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "moved_after_ms": waited.Milliseconds()})
}

// verifyOldKeeperEnded waits until the old keeper no longer answers: it
// drained, and its last connection, the moved app's parked one, ran out.
func verifyOldKeeperEnded(w http.ResponseWriter, r *http.Request) {
	cmd := os.Getenv("CALL_ENGINE_KEEPER_STATUS_CMD")
	if cmd == "" {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "CALL_ENGINE_KEEPER_STATUS_CMD is not set"})
		return
	}
	start := time.Now()
	for time.Since(start) < time.Minute {
		if err := exec.CommandContext(r.Context(), "bash", "-c", cmd).Run(); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "took_ms": time.Since(start).Milliseconds()})
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	writeJSON(w, http.StatusConflict, map[string]string{"error": "the old SIP keeper still answers a minute after the move"})
}
