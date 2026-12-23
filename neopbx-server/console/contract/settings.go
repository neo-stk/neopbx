package contract

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Settings is how a run is set up, read from the environment.
type Settings struct {
	// BaseURL is the server under test (CONTRACT_URL).
	BaseURL *url.URL
	// SecretsDir is the test stack's secrets folder (CONTRACT_SECRETS_DIR).
	// Its file e2e_password holds the password of the e2e accounts, and
	// every file in it is a secret cases send as {secret:<file name>}.
	SecretsDir string
	// Record writes goldens from this run's answers (CONTRACT_RECORD=1)
	// instead of comparing.
	Record bool
	// Rewrite limits a recording to the goldens whose name it matches
	// (CONTRACT_REWRITE): a regular expression that must match the whole
	// name, "<layer>/<group>/<name>" as under GoldenDir without ".json"
	// ("cases/users/list", "matrix/users/GET_api_users"). The other goldens
	// are compared as in a run that does not record. nil writes every one.
	Rewrite *regexp.Regexp
	// GoldenDir is where the goldens are (CONTRACT_GOLDEN).
	GoldenDir string
	// Timeout is the limit for one request (CONTRACT_TIMEOUT).
	Timeout time.Duration
	// Reset is a command that puts the server back to its seed
	// (CONTRACT_RESET): RunCases runs it before each group, so each group
	// passes or fails alone. Empty resets nothing.
	Reset []string
	// Part and Parts split the groups of the cases over several servers
	// (CONTRACT_PART=2/4): this run takes every Parts-th group. Both are 0
	// for a run of all groups.
	Part, Parts int
}

// PasswordFile is the file of the secrets folder that holds the password
// of the e2e accounts.
const PasswordFile = "e2e_password"

// defaultGoldenDir is where the committed goldens are.
const defaultGoldenDir = "testdata/golden"

// LoadSettings reads the settings through getenv (os.Getenv in a run).
func LoadSettings(getenv func(string) string) (*Settings, error) {
	s := &Settings{GoldenDir: defaultGoldenDir, Timeout: 30 * time.Second}
	raw := strings.TrimSpace(getenv("CONTRACT_URL"))
	if raw == "" {
		return nil, fmt.Errorf("CONTRACT_URL is not set: the suite needs the address of a server")
	}
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("CONTRACT_URL %q is not an http(s) address without a path", raw)
	}
	u.Path = ""
	s.BaseURL = u
	s.SecretsDir = strings.TrimSpace(getenv("CONTRACT_SECRETS_DIR"))
	if s.SecretsDir == "" {
		return nil, fmt.Errorf("CONTRACT_SECRETS_DIR is not set: the suite needs the test stack's secrets folder (up.sh secrets <name>)")
	}
	if v := strings.TrimSpace(getenv("CONTRACT_GOLDEN")); v != "" {
		s.GoldenDir = filepath.Clean(v)
	}
	switch v := strings.TrimSpace(getenv("CONTRACT_RECORD")); v {
	case "", "0":
	case "1":
		s.Record = true
	default:
		return nil, fmt.Errorf("CONTRACT_RECORD %q: use 1 to write goldens", v)
	}
	if v := strings.TrimSpace(getenv("CONTRACT_REWRITE")); v != "" {
		if !s.Record {
			return nil, fmt.Errorf("CONTRACT_REWRITE is for recording: set CONTRACT_RECORD=1 too")
		}
		re, err := regexp.Compile("^(?:" + v + ")$")
		if err != nil {
			return nil, fmt.Errorf("CONTRACT_REWRITE %q is not a regular expression: %w", v, err)
		}
		s.Rewrite = re
	}
	s.Reset = strings.Fields(getenv("CONTRACT_RESET"))
	if v := strings.TrimSpace(getenv("CONTRACT_PART")); v != "" {
		if n, err := fmt.Sscanf(v, "%d/%d", &s.Part, &s.Parts); n != 2 || err != nil || s.Part < 1 || s.Part > s.Parts {
			return nil, fmt.Errorf("CONTRACT_PART %q is not a part like 2/4", v)
		}
		if len(s.Reset) == 0 {
			return nil, fmt.Errorf("CONTRACT_PART needs CONTRACT_RESET: without it a group sees what the ones before it left")
		}
	}
	if v := strings.TrimSpace(getenv("CONTRACT_TIMEOUT")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("CONTRACT_TIMEOUT %q is not a duration like 20s", v)
		}
		s.Timeout = d
	}
	return s, nil
}

// writes reports whether a run writes the golden of this name.
func (s *Settings) writes(goldenName string) bool {
	return s.Record && (s.Rewrite == nil || s.Rewrite.MatchString(goldenName))
}
