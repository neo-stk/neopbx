package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/realnet"
)

func TestRealnetRefusesANumberOffTheListBeforeAnythingElse(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	raw, _ := json.Marshal(map[string]any{
		// Nothing listens there, and the token file does not exist: the
		// refusal comes first
		"url": "http://127.0.0.1:9", "token_file": filepath.Join(dir, "token"), "trunk_id": "3",
		"own_numbers": []string{"+493023125010"},
	})
	if err := os.WriteFile(settings, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"+493023125099", "112", "03023125010"} {
		var out, errOut bytes.Buffer
		if code := run([]string{"realnet", "run", "--settings", settings, "--call", n}, &out, &errOut); code != exitRealnetRefused {
			t.Errorf("%s: %d %s %s", n, code, out.String(), errOut.String())
		}
		var res realnet.Result
		raw, err := os.ReadFile(filepath.Join(dir, realnet.ResultFile))
		if err != nil || json.Unmarshal(raw, &res) != nil || res.Outcome != realnet.Refused {
			t.Fatalf("%s: result %s %v", n, raw, err)
		}
		if strings.Contains(string(raw), "23125099") || strings.Contains(out.String(), "23125099") {
			t.Errorf("the full number is in the result: %s", raw)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, realnet.CounterFile)); err == nil {
		t.Error("a refused run counted a call")
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"realnet", "status", "--settings", settings}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "refused") {
		t.Errorf("status: %d %s %s", code, out.String(), errOut.String())
	}
	for _, args := range [][]string{{"realnet"}, {"realnet", "dial"}, {"realnet", "probe", "--call", "+493023125010"}, {"realnet", "run", "--apply"}} {
		if code := run(args, &out, &errOut); code != exitUsage {
			t.Errorf("%v: %d", args, code)
		}
	}
	os.Chmod(settings, 0o644)
	if code := run([]string{"realnet", "run", "--settings", settings}, &out, &errOut); code != exitUsage {
		t.Errorf("a settings file others may read: %d", code)
	}
}
