package config

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestSessionParametersShowEffectiveLimits(t *testing.T) {
	for _, saved := range []map[string]string{nil, {"session.idle_seconds": "59", "session.max_age_seconds": "3599"}} {
		cfg, err := Load(env(map[string]string{"NEOPBX_SESSION_IDLE_SECONDS": "1", "NEOPBX_SESSION_MAX_SECONDS": "1"}), saved)
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.SessionLimitsAdjusted || cfg.SessionIdleSeconds != 60 || cfg.SessionMaxAgeSeconds != 3600 {
			t.Error("short limits are not raised to the minimums")
		}
		for _, parameter := range cfg.Parameters(saved) {
			if parameter.Name == "NEOPBX_SESSION_IDLE_SECONDS" && parameter.Value != "60" || parameter.Name == "NEOPBX_SESSION_MAX_SECONDS" && parameter.Value != "3600" {
				t.Errorf("%s shows the unadjusted limit", parameter.Name)
			}
		}
	}
	for _, value := range []string{"0", "3600"} {
		cfg, err := Load(env(map[string]string{"NEOPBX_SESSION_IDLE_SECONDS": value, "NEOPBX_SESSION_MAX_SECONDS": value}), nil)
		if err != nil || cfg.SessionLimitsAdjusted {
			t.Errorf("valid session limits flagged as adjusted: %v", err)
		}
	}
}

func TestParametersNameTheSourceAndHideSecrets(t *testing.T) {
	env := map[string]string{"NEOPBX_LOG_LEVEL": "debug", "NEOPBX_SECRET": "a-secret-of-some-length", "NEOPBX_SIP_PORT": "5070"}
	c, err := Load(func(k string) string { return env[k] }, nil)
	if err != nil {
		t.Fatal(err)
	}
	ps := c.Parameters(map[string]string{"sip.port": "5080"})
	if len(ps) != len(Settings) {
		t.Fatalf("%d parameters for %d settings", len(ps), len(Settings))
	}
	by := map[string]Parameter{}
	for _, p := range ps {
		by[p.Name] = p
	}
	if p := by["NEOPBX_LOG_LEVEL"]; p.Source != SourceEnvironment || p.Value != "debug" || !p.Restart {
		t.Errorf("log level %+v", p)
	}
	if p := by["NEOPBX_SIP_PORT"]; p.Source != SourceSaved || p.Value != "5080" || p.Restart || p.SavedKey != "sip.port" {
		t.Errorf("SIP port %+v", p)
	}
	if p := by["NEOPBX_PORT"]; p.Source != SourceDefault || p.Value != "3376" {
		t.Errorf("port %+v", p)
	}
	if p := by["NEOPBX_SECRET"]; !p.Secret || !p.Set || p.Value != "" {
		t.Errorf("secret %+v", p)
	}
	if p := by["NEOPBX_METRICS_TOKEN"]; !p.Secret || p.Set {
		t.Errorf("metrics token %+v", p)
	}
	if p := by["NEOPBX_DATABASE_URL"]; !p.Secret {
		t.Errorf("the database address can hold a password: %+v", p)
	}
}

// The English file carries the line of the settings table, so the page and
// the env file template say the same, and holds no setting that is gone.
func TestTheLanguageFilesNameEverySetting(t *testing.T) {
	raw, err := os.ReadFile("../static/files/lang/en.json")
	if err != nil {
		t.Fatal(err)
	}
	var en struct {
		Server struct {
			Parameters map[string]string `json:"parameters"`
		} `json:"server"`
	}
	if err := json.Unmarshal(raw, &en); err != nil {
		t.Fatal(err)
	}
	for _, s := range Settings {
		name := strings.TrimPrefix(TextKey(s.Env), "server.parameters.")
		if got := en.Server.Parameters[name]; got != s.About {
			t.Errorf("en.json server.parameters.%s is %q, the settings table says %q", name, got, s.About)
		}
		delete(en.Server.Parameters, name)
	}
	for name := range en.Server.Parameters {
		t.Errorf("server.parameters.%s names no setting", name)
	}
}
