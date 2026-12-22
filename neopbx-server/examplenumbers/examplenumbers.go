// Package examplenumbers is the one table of the phone numbers that may
// stand in this repository as examples: in tests, fixtures, goldens, seed
// data, docs and screenshots (decision P24). A number outside it could be
// somebody's line. The table is numbers.json next to this file, with the
// regulator's page for every range; "go run ./cmd/repotool numbers-check"
// holds every tracked file to it.
//
// An example comes from a range a regulator reserves for made-up numbers,
// +49 30 23125 000 to 999 unless a test needs another kind of number.
// Where no range exists, it is a number that cannot be assigned.
package examplenumbers

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

//go:embed numbers.json
var tableJSON []byte

// Range is one set of numbers: those that start with Prefix, or those that
// Pattern matches as a whole.
type Range struct {
	Prefix  string `json:"prefix,omitempty"`
	Pattern string `json:"pattern,omitempty"`
	// ShorterThan limits a prefix to numbers with fewer digits than this,
	// country code included: too short to be anybody's.
	ShorterThan int    `json:"shorter_than,omitempty"`
	What        string `json:"what"`

	digits string
	re     *regexp.Regexp
}

// Group is the ranges that share a source.
type Group struct {
	Country  string  `json:"country,omitempty"`
	Why      string  `json:"why,omitempty"`
	Source   string  `json:"source"`
	ReadDate string  `json:"read_date"`
	Ranges   []Range `json:"ranges"`
}

// Number is one number that may stand in the repository, and why.
type Number struct {
	Number string `json:"number"`
	Why    string `json:"why"`
}

// Text is a string of digits that is no phone number.
type Text struct {
	Text string `json:"text"`
	Why  string `json:"why"`
}

// Path is a file, or with a slash at the end a folder, the check leaves out.
type Path struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// Table is numbers.json.
type Table struct {
	// Reserved are the regulators' ranges for made-up numbers.
	Reserved []Group `json:"reserved"`
	// Unassignable are numbers no line can have.
	Unassignable []Group `json:"unassignable"`
	// Kept are examples for a case neither covers.
	Kept []Number `json:"kept"`
	// Published are real numbers that are meant to be named, besides the
	// help lines of the numbering package's countries.
	Published    []Number `json:"published"`
	NotNumbers   []Text   `json:"not_numbers"`
	SkippedPaths []Path   `json:"skipped_paths"`
}

// Load reads the table.
func Load() (*Table, error) {
	var t Table
	if err := json.Unmarshal(tableJSON, &t); err != nil {
		return nil, fmt.Errorf("examplenumbers: %w", err)
	}
	for _, groups := range [][]Group{t.Reserved, t.Unassignable} {
		for _, g := range groups {
			for i := range g.Ranges {
				r := &g.Ranges[i]
				if (r.Prefix == "") == (r.Pattern == "") {
					return nil, fmt.Errorf("examplenumbers: %q wants a prefix or a pattern", r.What)
				}
				if r.Pattern != "" {
					re, err := regexp.Compile("^(?:" + r.Pattern + ")$")
					if err != nil {
						return nil, fmt.Errorf("examplenumbers: %w", err)
					}
					r.re = re
				}
				r.digits = strings.TrimPrefix(r.Prefix, "+")
			}
		}
	}
	return &t, nil
}

// Allows reports whether a number in E.164 ("+493023125000") lies in a
// reserved or unassignable range. A start of such a range ("+49302312") is
// allowed too: a numbering plan gives nobody a number that other numbers
// begin with.
func (t *Table) Allows(e164 string) bool {
	digits := strings.TrimPrefix(e164, "+")
	for _, groups := range [][]Group{t.Reserved, t.Unassignable} {
		for _, g := range groups {
			for _, r := range g.Ranges {
				switch {
				case r.re != nil:
					if r.re.MatchString(e164) {
						return true
					}
				case r.ShorterThan > 0:
					if strings.HasPrefix(digits, r.digits) && len(digits) < r.ShorterThan {
						return true
					}
				case strings.HasPrefix(digits, r.digits) || strings.HasPrefix(r.digits, digits):
					return true
				}
			}
		}
	}
	return false
}
