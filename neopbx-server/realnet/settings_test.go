package realnet

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeSettings(t *testing.T, dir string, s map[string]any, mode os.FileMode) string {
	t.Helper()
	raw, _ := json.Marshal(s)
	p := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(p, raw, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func goodSettings() map[string]any {
	return map[string]any{
		"url": "http://127.0.0.1:3376", "token_file": "/var/lib/neopbx/realnet/token", "trunk_id": "3",
		"own_numbers": []string{"+493023125010", "+493023125011"}, "allowed_numbers": []string{"+493023125020"},
	}
}

func TestSettingsFillDefaultsAndRefuseWhatARunMayNotUse(t *testing.T) {
	dir := t.TempDir()
	s, err := LoadSettings(writeSettings(t, dir, goodSettings(), 0o600))
	if err != nil {
		t.Fatal(err)
	}
	if s.CallNumber != "+493023125010" || s.PresentNumber != "+493023125011" || s.DailyCap != DefaultDailyCap ||
		s.SIPAddress != "127.0.0.1:5060" || s.PhoneIP != "127.0.0.1" || s.Country != "DE" || s.Dir() != dir {
		t.Errorf("%+v", s)
	}
	if s.ResultPath() != filepath.Join(dir, ResultFile) || s.CounterPath() != filepath.Join(dir, CounterFile) {
		t.Errorf("paths %s %s", s.ResultPath(), s.CounterPath())
	}
	for name, change := range map[string]func(map[string]any){
		"an unknown field":         func(m map[string]any) { m["password"] = "x" },
		"plain http elsewhere":     func(m map[string]any) { m["url"] = "http://pbx.example.net:3376" },
		"a user in the address":    func(m map[string]any) { m["url"] = "https://admin:x@pbx.example.net" },
		"no token file":            func(m map[string]any) { delete(m, "token_file") },
		"no trunk":                 func(m map[string]any) { m["trunk_id"] = "" },
		"no own numbers":           func(m map[string]any) { m["own_numbers"] = []string{} },
		"an emergency number":      func(m map[string]any) { m["allowed_numbers"] = []string{"112"} },
		"a national number":        func(m map[string]any) { m["own_numbers"] = []string{"03023125010"} },
		"a premium number":         func(m map[string]any) { m["allowed_numbers"] = []string{"+4990002345678"} },
		"a foreign number":         func(m map[string]any) { m["allowed_numbers"] = []string{"+442079460999"} },
		"a call number not owned":  func(m map[string]any) { m["call_number"] = "+493023125020" },
		"a presented number other": func(m map[string]any) { m["present_number"] = "+493023125099" },
		"a cap over the limit":     func(m map[string]any) { m["daily_call_cap"] = MaxDailyCap + 1 },
		"a negative cap":           func(m map[string]any) { m["daily_call_cap"] = -1 },
		"a broken SIP address":     func(m map[string]any) { m["sip_address"] = "127.0.0.1" },
		"a GitHub without a token": func(m map[string]any) { m["github"] = map[string]any{"repo": "neo-stk/neopbx"} },
	} {
		m := goodSettings()
		change(m)
		if _, err := LoadSettings(writeSettings(t, t.TempDir(), m, 0o600)); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	// Plain http to another machine only when the settings say so
	m := goodSettings()
	m["url"], m["allow_http"] = "http://192.0.2.10:3376", true
	if _, err := LoadSettings(writeSettings(t, t.TempDir(), m, 0o600)); err != nil {
		t.Errorf("allow_http: %v", err)
	}
}

func TestSettingsAndTokenFilesMustBePrivate(t *testing.T) {
	for _, mode := range []os.FileMode{0o644, 0o640, 0o604, 0o660, 0o606} {
		if _, err := LoadSettings(writeSettings(t, t.TempDir(), goodSettings(), mode)); err == nil || !strings.Contains(err.Error(), "chmod 600") {
			t.Errorf("mode %04o: %v", mode, err)
		}
	}
	dir := t.TempDir()
	tok := filepath.Join(dir, "token")
	os.WriteFile(tok, []byte("npt_abcdefghijkm_"+strings.Repeat("A", 40)+"\n"), 0o640)
	if _, err := ReadToken(tok); err == nil {
		t.Error("a token others may read was taken")
	}
	os.Chmod(tok, 0o600)
	if got, err := ReadToken(tok); err != nil || !strings.HasPrefix(got, "npt_") || strings.HasSuffix(got, "\n") {
		t.Errorf("%q %v", got, err)
	}
	link := filepath.Join(dir, "link")
	os.Symlink(tok, link)
	if _, err := ReadToken(link); err == nil {
		t.Error("a link was followed")
	}
}

func TestTheCounterHoldsTheDailyCap(t *testing.T) {
	day := time.Date(2026, 12, 6, 23, 59, 0, 0, time.UTC)
	c := &Counter{Path: filepath.Join(t.TempDir(), CounterFile), Cap: 2, Now: func() time.Time { return day }}
	for want := 1; want <= 2; want++ {
		if got, err := c.Take(); err != nil || got != want {
			t.Fatalf("call %d: %d %v", want, got, err)
		}
	}
	if got, err := c.Take(); !errors.Is(err, ErrCapReached) || got != 2 {
		t.Fatalf("a third call: %d %v", got, err)
	}
	if n, _ := c.Used(); n != 2 {
		t.Errorf("used %d", n)
	}
	st, _ := os.Stat(c.Path)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode %04o", st.Mode().Perm())
	}
	// A new day (UTC) starts the count again
	day = day.Add(2 * time.Minute)
	if got, err := c.Take(); err != nil || got != 1 {
		t.Errorf("the next day: %d %v", got, err)
	}
	// A cap above the limit is refused even when someone sets it in code
	big := &Counter{Path: c.Path, Cap: MaxDailyCap + 1}
	if _, err := big.Take(); err == nil {
		t.Error("a cap above the limit counted")
	}
	// A counter that does not read stops calls
	os.WriteFile(c.Path, []byte("{broken"), 0o600)
	if _, err := c.Take(); err == nil {
		t.Error("a broken counter allowed a call")
	}
	// A counter others may write stops calls
	os.WriteFile(c.Path, []byte(`{"day":"2026-12-07","calls":0}`), 0o600)
	os.Chmod(c.Path, 0o666)
	if _, err := c.Take(); err == nil {
		t.Error("a counter others may write allowed a call")
	}
}

// Runs at the same moment share the cap.
func TestTheCounterHoldsAcrossRunsAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), CounterFile)
	var wg sync.WaitGroup
	var mu sync.Mutex
	taken := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := &Counter{Path: path, Cap: 5}
			if _, err := c.Take(); err == nil {
				mu.Lock()
				taken++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if taken != 5 {
		t.Errorf("%d calls taken with a cap of 5", taken)
	}
}

func TestTheCapEndsAProbeThatFoundItsMode(t *testing.T) {
	s := &Settings{DailyCap: 1}
	guard, err := NewGuard(germany(t), []string{"+493023125000"}, []string{"+493023125000"})
	if err != nil {
		t.Fatal(err)
	}
	r := &run{s: s, res: &Result{}, guard: guard, dial: "+493023125000",
		counter: &Counter{Path: filepath.Join(t.TempDir(), CounterFile), Cap: 1, Now: time.Now}}
	if err := r.takeCall(false); err != nil {
		t.Fatal(err)
	}
	if err := r.takeCall(true); !errors.Is(err, ErrCapReached) || r.res.failed() {
		t.Errorf("after a mode that worked: %v, %+v", err, r.res.Checks)
	}
	if err := r.takeCall(false); !errors.Is(err, ErrCapReached) || !r.res.failed() {
		t.Errorf("before one worked: %v, %+v", err, r.res.Checks)
	}
}
