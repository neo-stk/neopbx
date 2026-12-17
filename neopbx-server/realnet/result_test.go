package realnet

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestTheScrubberHidesLoginsHostsAndNumbers(t *testing.T) {
	var s Scrubber
	s.Add("proxy07.sip.carrier.example", "sip.carrier.example", "03023125000", "npt_abcdefghijkm_"+strings.Repeat("Q", 40), "", "ab")
	text := "registered at proxy07.sip.carrier.example for sip.carrier.example as 03023125000 with npt_abcdefghijkm_" + strings.Repeat("Q", 40) +
		"; called +493023125010 (030 23125011), HTTP 404, 2 of 4, 0049-30-23125012, 1234"
	got := s.Clean(text)
	for _, leak := range []string{"proxy07", "carrier.example", "03023125000", "npt_", "23125010", "23125011", "23125012"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q is still in %q", leak, got)
		}
	}
	for _, keep := range []string{"...010", "...011", "...012", "HTTP 404", "2 of 4", "1234"} {
		if !strings.Contains(got, keep) {
			t.Errorf("%q is missing from %q", keep, got)
		}
	}
}

func TestTheResultFileIsPrivateAndScrubbed(t *testing.T) {
	r := &Result{Mode: "smoke", Outcome: Failed}
	r.add("call", Failed, "the provider proxy09.carrier.example refused +493023125010")
	r.Attempts = []ProbeAttempt{{CallerIDMode: "pai", Detail: "+493023125011 arrived"}}
	var s Scrubber
	s.Add("proxy09.carrier.example")
	r.scrub(&s)
	p := filepath.Join(t.TempDir(), ResultFile)
	if err := r.Write(p); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if strings.Contains(string(raw), "proxy09") || strings.Contains(string(raw), "23125010") || strings.Contains(string(raw), "23125011") {
		t.Errorf("the result holds secrets: %s", raw)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode %04o", st.Mode().Perm())
	}
	var back Result
	if err := json.Unmarshal(raw, &back); err != nil || back.Checks[0].Detail != "the provider [hidden] refused ...010" {
		t.Errorf("%+v %v", back, err)
	}
}

// fakeGitHub is a small stand-in for GitHub's issues API.
type fakeGitHub struct {
	mu     sync.Mutex
	issues []map[string]any
	calls  []string
	bodies []string
	auth   []string
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := io.ReadAll(r.Body)
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	var in map[string]string
	json.Unmarshal(raw, &in)
	if in["body"] != "" {
		f.bodies = append(f.bodies, in["body"])
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/issues":
		var open []map[string]any
		for _, i := range f.issues {
			if i["state"] == "open" {
				open = append(open, i)
			}
		}
		if open == nil {
			open = []map[string]any{}
		}
		json.NewEncoder(w).Encode(open)
	case r.Method == http.MethodPost && r.URL.Path == "/repos/o/r/issues":
		n := len(f.issues) + 1
		f.issues = append(f.issues, map[string]any{"number": n, "title": in["title"], "state": "open"})
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{"number": n})
	case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/repos/o/r/issues/"):
		for _, i := range f.issues {
			if r.URL.Path == "/repos/o/r/issues/"+jsonNumber(i["number"]) {
				i["state"] = in["state"]
			}
		}
		w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{}`))
	}
}

func jsonNumber(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestAFailingRunOpensAnIssueAndAPassingOneClosesIt(t *testing.T) {
	f := &fakeGitHub{issues: []map[string]any{{"number": 1, "title": "Something else", "state": "open"}}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	g := &GitHub{Repo: "o/r", Token: "test-only-github-token", APIURL: srv.URL}
	ctx := context.Background()
	failed := &Result{Mode: "smoke", Outcome: Failed, Checks: []Check{{Name: "call", Outcome: Failed, Detail: "a | b"}}}
	if did, err := g.Report(ctx, failed); err != nil || did != "opened issue #2" {
		t.Fatalf("%q %v", did, err)
	}
	if did, err := g.Report(ctx, failed); err != nil || did != "commented on issue #2" {
		t.Fatalf("again: %q %v", did, err)
	}
	passed := &Result{Mode: "smoke", Outcome: Passed}
	if did, err := g.Report(ctx, passed); err != nil || did != "closed issue #2" {
		t.Fatalf("passed: %q %v", did, err)
	}
	if f.issues[1]["state"] != "closed" || f.issues[0]["state"] != "open" {
		t.Errorf("issues %v", f.issues)
	}
	if did, err := g.Report(ctx, passed); err != nil || did != "nothing to report" {
		t.Errorf("passed again: %q %v", did, err)
	}
	for _, a := range f.auth {
		if a != "Bearer test-only-github-token" {
			t.Errorf("authorization %q", a)
		}
	}
	if !strings.Contains(f.bodies[0], "| call | failed | a / b |") {
		t.Errorf("issue body %s", f.bodies[0])
	}
}
