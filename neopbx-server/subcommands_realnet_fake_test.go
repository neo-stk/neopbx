//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/realnet"
)

// fakeInstance answers the API requests a run makes up to its test call,
// and records what changed.
type fakeInstance struct {
	mu      sync.Mutex
	changes []string
	// dryRun answers POST /api/outbound-rules/dry-run.
	dryRun func(w http.ResponseWriter, r *http.Request)
}

func (f *fakeInstance) changed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.changes)
}

func (f *fakeInstance) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		f.mu.Lock()
		f.changes = append(f.changes, r.Method+" "+r.URL.Path)
		f.mu.Unlock()
	}
	answer := func(data any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
	}
	none := map[string]any{"items": []any{}, "total": 0}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/tokens/current":
		answer(map[string]any{"api_token": map[string]any{"id": "abc"}, "permissions": []string{"call.view", "device.edit",
			"extension.delete", "extension.edit", "extension.view", "number.edit", "number.view", "route.edit", "route.view",
			"server.config", "trunk.view"}})
	case "GET /api/trunks/3":
		answer(map[string]any{"id": "3", "template_id": "generic", "enabled": true, "inbound": true, "outbound": true,
			"settings": map[string]any{"mode": "register", "host": "sip.carrier.invalid"}})
	case "GET /api/trunks/3/status":
		answer(map[string]any{"asterisk": "connected", "registered": true})
	case "GET /api/dids":
		answer(map[string]any{"items": []any{map[string]any{"id": "7", "number": "+493023125010", "trunk_id": "3"}}, "total": 1})
	case "GET /api/inbound-rules":
		answer(none)
	case "GET /api/numbers/free":
		answer(map[string]any{"numbers": []string{"100", "101"}})
	case "POST /api/extensions":
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		answer(map[string]any{"id": "x" + in["number"].(string), "number": in["number"]})
	case "POST /api/devices":
		answer(map[string]any{"id": "d1", "sip_username": "dev-d1", "sip_password": "test-only-device-password"})
	case "POST /api/outbound-rules":
		answer(map[string]any{"id": "r1"})
	case "POST /api/emergency/dry-run":
		answer(map[string]any{"kind": "emergency", "emergency": true, "trunks": []any{map[string]any{"trunk_id": "3"}}})
	case "POST /api/outbound-rules/dry-run":
		f.dryRun(w, r)
	case "PATCH /api/dids/7", "POST /api/pbx/apply", "DELETE /api/extensions/x100", "DELETE /api/extensions/x101", "DELETE /api/outbound-rules/r1":
		answer(map[string]any{})
	default:
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "code": "not_found", "error": r.URL.Path})
	}
}

func fakeSettings(t *testing.T, url string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("npt_abcdefghijkm_"+strings.Repeat("Q", 40)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"url": url, "token_file": filepath.Join(dir, "token"), "trunk_id": "3",
		"own_numbers": []string{"+493023125010"}})
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The run removes what it made and puts the DID back.
func checkCleanedUp(t *testing.T, changes []string) {
	t.Helper()
	for _, want := range []string{"DELETE /api/outbound-rules/r1", "DELETE /api/extensions/x101", "DELETE /api/extensions/x100"} {
		if !slices.Contains(changes, want) {
			t.Errorf("no %s: %v", want, changes)
		}
	}
	n := 0
	for _, c := range changes {
		if c == "PATCH /api/dids/7" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("the DID was changed %d times, want 2 (to the test extension and back): %v", n, changes)
	}
}

// A run dials only when the dry run sends the call out on the trunk under
// test; another trunk stops it before the daily cap is touched.
func TestRealnetDialsNothingWhenTheCallWouldTakeAnotherTrunk(t *testing.T) {
	f := &fakeInstance{dryRun: func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"kind": "outbound", "number": "+493023125010",
			"trunks": []any{map[string]any{"trunk_id": "4", "number": "03023125010"}}}})
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	settings := fakeSettings(t, srv.URL)
	var out, errOut bytes.Buffer
	if code := run([]string{"realnet", "run", "--settings", settings, "--wait", "10s"}, &out, &errOut); code != exitRealnetFailed {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "failed   route of the test call: the call would not go out on the trunk under test; nothing was dialled") {
		t.Errorf("summary:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(settings), realnet.CounterFile)); err == nil {
		t.Error("the run counted a call it did not make")
	}
	checkCleanedUp(t, f.changed())
}

// A run stopped by a signal (systemctl stop, Ctrl-C) still
// removes what it made, instead of leaving the DID on a test extension.
func TestRealnetStoppedBySIGTERMCleansUp(t *testing.T) {
	f := &fakeInstance{dryRun: func(w http.ResponseWriter, r *http.Request) {
		// The stop comes while the run waits for the server. The handler
		// reads the body, so the server sees the client go away.
		_, _ = io.Copy(io.Discard, r.Body)
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		select {
		case <-r.Context().Done():
		case <-time.After(30 * time.Second):
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	settings := fakeSettings(t, srv.URL)
	var out, errOut bytes.Buffer
	start := time.Now()
	if code := run([]string{"realnet", "run", "--settings", settings, "--wait", "60s"}, &out, &errOut); code != exitRealnetFailed {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("the run went on for %v after the signal", took)
	}
	checkCleanedUp(t, f.changed())
}
