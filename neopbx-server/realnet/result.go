package realnet

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// reDigitRun finds runs of digits with the separators numbers are written
// with (a dash, dot, slash or one space between digits): what might be a
// phone number or a numeric login. Clean masks those of five digits or
// more.
var reDigitRun = regexp.MustCompile(`\+?[0-9](?:[-./ ]?[0-9])*`)

// Scrubber removes what must never leave the server from a text: the
// trunk's login and hosts, the token, and every phone number but its last
// three digits.
type Scrubber struct {
	secrets []string
}

// Add names texts to replace whole: logins, host names, tokens. Short or
// empty ones are left out.
func (s *Scrubber) Add(texts ...string) {
	for _, t := range texts {
		t = strings.TrimSpace(t)
		if len(t) >= 3 {
			s.secrets = append(s.secrets, t)
		}
	}
	// Longer first, so a text that holds a shorter one goes whole
	sort.Slice(s.secrets, func(i, j int) bool { return len(s.secrets[i]) > len(s.secrets[j]) })
}

// Clean returns the text without secrets and with every run of digits
// that might be a number masked.
func (s *Scrubber) Clean(text string) string {
	for _, secret := range s.secrets {
		text = strings.ReplaceAll(text, secret, "[hidden]")
	}
	return reDigitRun.ReplaceAllStringFunc(text, func(m string) string {
		digits := 0
		for _, r := range m {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits < 5 {
			return m
		}
		return numbering.Mask(m)
	})
}

// The outcomes of a check and of a run.
const (
	Passed  = "passed"
	Failed  = "failed"
	Skipped = "skipped"
	// Refused is a run that did not dial because a rule forbade it: the
	// daily cap, or a number off the list.
	Refused = "refused"
)

// Check is one thing a run checked.
type Check struct {
	Name    string `json:"name"`
	Outcome string `json:"outcome"`
	Detail  string `json:"detail,omitempty"`
}

// ProbeAttempt is one caller ID mode the probe tried.
type ProbeAttempt struct {
	CallerIDMode  string `json:"caller_id_mode"`
	NumberFormat  string `json:"number_format"`
	InboundSource string `json:"inbound_source"`
	InboundHeader string `json:"inbound_header,omitempty"`
	// Outcome: accepted (the presented number arrived), replaced (another
	// number arrived), refused (the provider refused the call), no_call
	// (nothing reached the other test phone).
	Outcome string `json:"outcome"`
	// NumberArrived says the dialled number arrived where the trunk read
	// it.
	NumberArrived bool   `json:"number_arrived"`
	Detail        string `json:"detail,omitempty"`
}

// FoundSettings are the generic trunk settings the probe found, without
// any login: what a template variant would need.
type FoundSettings struct {
	CallerIDMode  string `json:"caller_id_mode"`
	NumberFormat  string `json:"number_format"`
	InboundSource string `json:"inbound_source"`
	InboundHeader string `json:"inbound_header,omitempty"`
	Applied       bool   `json:"applied"`
}

// Result is what a run writes into its result file.
type Result struct {
	Mode       string         `json:"mode"`
	StartedAt  string         `json:"started_at"`
	EndedAt    string         `json:"ended_at"`
	Outcome    string         `json:"outcome"`
	Checks     []Check        `json:"checks"`
	CallsToday int            `json:"calls_today"`
	DailyCap   int            `json:"daily_call_cap"`
	Attempts   []ProbeAttempt `json:"attempts,omitempty"`
	Found      *FoundSettings `json:"found,omitempty"`
}

// timeText is the API's time form: RFC 3339 UTC with milliseconds and Z.
func timeText(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// add records a check.
func (r *Result) add(name, outcome, detail string, args ...any) {
	if len(args) > 0 {
		detail = fmt.Sprintf(detail, args...)
	}
	r.Checks = append(r.Checks, Check{Name: name, Outcome: outcome, Detail: detail})
}

// failed reports whether a check failed.
func (r *Result) failed() bool {
	for _, c := range r.Checks {
		if c.Outcome == Failed {
			return true
		}
	}
	return false
}

// scrub cleans every text of the result.
func (r *Result) scrub(s *Scrubber) {
	for i := range r.Checks {
		r.Checks[i].Detail = s.Clean(r.Checks[i].Detail)
	}
	for i := range r.Attempts {
		r.Attempts[i].Detail = s.Clean(r.Attempts[i].Detail)
		r.Attempts[i].InboundHeader = s.Clean(r.Attempts[i].InboundHeader)
	}
}

// Write writes the result into path with mode 0600, through a temporary
// file in the same folder.
func (r *Result) Write(path string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(path, append(data, '\n'))
}

// writePrivate replaces a file with data, mode 0600.
func writePrivate(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".realnet-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Summary is the result in a few lines for people, for the terminal and
// the journal.
func (r *Result) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Real-network %s: %s (%d of %d test calls today)\n", r.Mode, r.Outcome, r.CallsToday, r.DailyCap)
	for _, c := range r.Checks {
		line := fmt.Sprintf("  %-8s %s", c.Outcome, c.Name)
		if c.Detail != "" {
			line += ": " + c.Detail
		}
		b.WriteString(line + "\n")
	}
	for _, a := range r.Attempts {
		fmt.Fprintf(&b, "  attempt  caller_id_mode=%s number_format=%s inbound_source=%s: %s\n", a.CallerIDMode, a.NumberFormat, a.InboundSource, a.Outcome)
	}
	if r.Found != nil {
		found, _ := json.Marshal(r.Found)
		fmt.Fprintf(&b, "Settings that worked: %s\n", found)
	}
	return b.String()
}
