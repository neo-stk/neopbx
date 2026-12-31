//go:build !pluginhost_probe

package pluginhost

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestSandboxProbeRouteAbsentInDefaultBuild(t *testing.T) {
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits:        Limits{Concurrency: 2},
	})
	sup.mu.Lock()
	proc := sup.proc
	sup.mu.Unlock()
	if proc == nil {
		t.Fatal("expected running helper")
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://plugin-helper/sandbox-probe", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := proc.client.Do(req)
	if err != nil {
		t.Fatalf("POST /sandbox-probe: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("POST /sandbox-probe status = %d, want 404 in default build", resp.StatusCode)
	}
}
