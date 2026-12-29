package config

import (
	"strconv"
	"strings"
)

// The sources of a parameter's value.
const (
	SourceSaved       = "saved"
	SourceEnvironment = "environment"
	SourceDefault     = "default"
)

// Parameter is a setting as the advanced settings page shows it: where its
// value comes from and whether a change needs a restart.
type Parameter struct {
	Name    string `json:"name"`
	Default string `json:"default"`
	// Value is what the server reads now; empty for a secret.
	Value  string `json:"value"`
	Source string `json:"source"`
	// SavedKey is the server_config key a console page saves it under, ""
	// for a setting only the environment sets.
	SavedKey string `json:"saved_key"`
	// Secret marks a value that is never shown; Set says whether it has one.
	Secret bool `json:"secret"`
	Set    bool `json:"set"`
	// Restart says a change takes a restart of the server: every setting
	// of the environment does. A saved setting applies as its page says.
	Restart bool `json:"restart"`
	// About is the setting's line of the table in English, as the env file
	// template carries it. The route answers the text of TextKey in the
	// reader's language instead.
	About string `json:"about"`
}

// TextKey is the language key of what a setting does:
// server.parameters.sip_port for NEOPBX_SIP_PORT.
func TextKey(env string) string {
	return "server.parameters." + strings.ToLower(strings.TrimPrefix(env, "NEOPBX_"))
}

// secretSetting reports whether a setting holds a secret or a value with
// a password in it.
func secretSetting(name string) bool {
	for _, part := range []string{"SECRET", "TOKEN", "PASSWORD", "DATABASE_URL"} {
		if strings.Contains(name, part) {
			return true
		}
	}
	return false
}

// Parameters lists every setting with its value and source, as this
// configuration read them, and the saved settings given.
func (c *Config) Parameters(saved map[string]string) []Parameter {
	getenv := c.getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	out := make([]Parameter, 0, len(Settings))
	for _, s := range Settings {
		p := Parameter{Name: s.Env, Default: s.Default, SavedKey: s.Saved, About: s.About, Secret: secretSetting(s.Env),
			Restart: s.Saved == "", Source: SourceDefault, Value: s.Default}
		if v := strings.TrimSpace(getenv(s.Env)); v != "" {
			p.Source, p.Value = SourceEnvironment, v
		}
		if s.Saved != "" {
			if v, ok := saved[s.Saved]; ok && strings.TrimSpace(v) != "" {
				p.Source, p.Value = SourceSaved, strings.TrimSpace(v)
			}
		}
		if p.Name == "NEOPBX_SESSION_IDLE_SECONDS" || p.Name == "NEOPBX_SESSION_MAX_SECONDS" {
			minimum := int64(MinIdleSeconds)
			if p.Name == "NEOPBX_SESSION_MAX_SECONDS" {
				minimum = MinSessionAgeSeconds
			}
			if seconds, err := strconv.ParseInt(p.Value, 10, 64); err == nil {
				p.Value = strconv.FormatInt(SessionLimit(seconds, minimum), 10)
			}
		}
		p.Set = p.Value != ""
		if p.Secret {
			p.Value, p.Default = "", ""
		}
		out = append(out, p)
	}
	return out
}
