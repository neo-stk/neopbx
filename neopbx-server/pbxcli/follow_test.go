package pbxcli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fax show --follow prints each change of the fax until it ended, and
// exits 0 for a fax that was sent, 1 for one that failed.
func TestFollowingAFaxPrintsEachChangeUntilItEnded(t *testing.T) {
	old := followEvery
	followEvery = time.Millisecond
	t.Cleanup(func() { followEvery = old })
	for _, tc := range []struct {
		last string
		code int
	}{{"done", ExitOK}, {"failed", ExitFailed}} {
		states := []map[string]any{
			{"id": "17", "stage": "queued", "pages": 3},
			{"id": "17", "stage": "dialling", "pages": 3},
			{"id": "17", "stage": "sending", "page": 1, "pages": 3, "rate_bps": 14400},
			{"id": "17", "stage": "sending", "page": 1, "pages": 3, "rate_bps": 14400},
			{"id": "17", "stage": "sending", "page": 2, "pages_done": 1, "pages": 3, "rate_bps": 14400},
			{"id": "17", "stage": tc.last, "pages_done": 3, "pages": 3},
		}
		var mu sync.Mutex
		n := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/api/faxes/17" {
				t.Errorf("request %s %s", r.Method, r.URL)
			}
			mu.Lock()
			s := states[min(n, len(states)-1)]
			n++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": s})
		}))
		code, out, errOut := cliRun{env: map[string]string{EnvURL: srv.URL, EnvToken: testToken}}.run(t, "fax", "show", "17", "--follow")
		srv.Close()
		if code != tc.code {
			t.Fatalf("%s: exit %d, want %d: %s", tc.last, code, tc.code, errOut)
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != 5 || n != 6 {
			t.Fatalf("%s: %d lines after %d reads:\n%s", tc.last, len(lines), n, out)
		}
		for i, want := range []string{"stage: queued  pages: 3", "stage: dialling  pages: 3", "stage: sending  page: 1  pages: 3  rate_bps: 14400",
			"stage: sending  page: 2  pages_done: 1  pages: 3  rate_bps: 14400", "stage: " + tc.last + "  pages_done: 3  pages: 3"} {
			if got := lines[i][strings.Index(lines[i], "  ")+2:]; got != want {
				t.Errorf("%s: line %d %q, want %q", tc.last, i, got, want)
			}
		}
	}
	code, _, errOut := cliRun{env: map[string]string{EnvURL: "http://127.0.0.1:1", EnvToken: testToken}}.run(t, "fax", "list", "--follow")
	if code != ExitUsage || !strings.Contains(errOut, "takes no --follow") {
		t.Errorf("--follow on a command without it: exit %d %s", code, errOut)
	}
}
