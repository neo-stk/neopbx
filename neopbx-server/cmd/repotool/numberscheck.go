package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/examplenumbers"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// numbersTable is where the table of numbers-check lives, from the root.
const numbersTable = "neopbx-server/examplenumbers/numbers.json"

// phoneNumber finds what is written like a phone number: international with
// a plus (also as %2B) or 00, or national with a 0. Digit groups may be set
// apart by a space, a hyphen, a slash or brackets.
var phoneNumber = regexp.MustCompile(`(?:\+|%2[Bb])[1-9](?:(?: ?\(0\) ?|[ /()-])?[0-9])+` +
	`|00[1-9](?:[ /-]?[0-9])+` +
	`|0[1-9](?:(?:\) ?|[ /-])?[0-9])+`)

// withoutPlus finds a German number as some providers send it, the country
// code without a plus, where it stands alone in a string or a SIP URI.
// Other digits that begin with 49 are too often something else.
var withoutPlus = regexp.MustCompile("(?:sip:|[\"'`])(49[1-9][0-9]{8,11})[\"'`@%]")

// The digits that count: shorter runs are short codes, years, offsets and
// the like, longer ones lists and counters.
const (
	minDigits = 8
	maxDigits = 18
)

// date is a day written with hyphens or slashes, which starts with a 0 as
// a national number does.
var date = regexp.MustCompile(`^[0-9]{2}[-/][0-9]{2}[-/](19|20)[0-9]{2}$`)

// trunkZeroCountries are the countries of the table whose national numbers
// begin with a 0 that the international form leaves out. Italy keeps it.
var trunkZeroCountries = []string{"+49", "+43", "+41", "+33", "+44", "+39 0"}

// numberChecker decides whether a number may stand in the repository.
type numberChecker struct {
	table *examplenumbers.Table
	// named are the numbers allowed one by one, as digits after the plus.
	named map[string]bool
}

func newNumberChecker() (*numberChecker, error) {
	table, err := examplenumbers.Load()
	if err != nil {
		return nil, err
	}
	c := &numberChecker{table: table, named: map[string]bool{}}
	for _, list := range [][]examplenumbers.Number{table.Kept, table.Published} {
		for _, n := range list {
			c.named[strings.TrimPrefix(n.Number, "+")] = true
		}
	}
	for _, country := range numbering.Countries() {
		plan, err := numbering.Get(country)
		if err != nil {
			return nil, err
		}
		for _, h := range plan.HelpLines {
			c.named[plan.CountryCode+strings.TrimPrefix(h.Number, plan.NationalPrefix)] = true
		}
	}
	return c, nil
}

// allowed reports whether the international number with these digits (country
// code first) may stand in the repository.
func (c *numberChecker) allowed(digits string) bool {
	if c.table.Allows("+"+digits) || c.named[digits] {
		return true
	}
	// A provider's mistake that tests write out: the national 0 kept after
	// the country code.
	for _, cc := range []string{"49", "43", "41", "33", "44"} {
		if rest, ok := strings.CutPrefix(digits, cc+"0"); ok && (c.table.Allows("+"+cc+rest) || c.named[cc+rest]) {
			return true
		}
	}
	return false
}

// findings are the numbers of one line that may not stand in the repository,
// as they are written.
func (c *numberChecker) findings(line string) []string {
	if !enoughDigits(line) {
		return nil
	}
	for _, n := range c.table.NotNumbers {
		line = strings.ReplaceAll(line, n.Text, " ")
	}
	var found []string
	for _, at := range phoneNumber.FindAllStringIndex(line, -1) {
		raw := line[at[0]:at[1]]
		var before, after byte
		if at[0] > 0 {
			before = line[at[0]-1]
		}
		if at[1] < len(line) {
			after = line[at[1]]
		}
		// "+49 (0)30 ..." leaves the 0 out; in Italy it is part of the number.
		written := raw
		if !strings.HasPrefix(raw, "+39") {
			written = strings.ReplaceAll(raw, "(0)", "")
		}
		var international bool
		if rest, ok := cutPlus(written); ok {
			if isWordByte(before) {
				continue
			}
			written, international = rest, true
		} else {
			// A national number inside a longer token is a hash, a
			// version, a time or an identifier.
			if isWordByte(before) || strings.IndexByte("._+-/%\\", before) >= 0 || isWordByte(after) {
				continue
			}
		}
		if date.MatchString(raw) {
			continue
		}
		digits := onlyDigits(written)
		if !international {
			if rest, ok := strings.CutPrefix(digits, "00"); ok {
				digits, international = rest, true
			}
		}
		if len(digits) < minDigits || len(digits) > maxDigits {
			continue
		}
		if international && c.allowed(digits) || !international && c.allowedNational(digits) {
			continue
		}
		found = append(found, raw)
	}
	for _, m := range withoutPlus.FindAllStringSubmatch(line, -1) {
		if !c.allowed(m[1]) {
			found = append(found, m[1])
		}
	}
	return found
}

// enoughDigits is a quick first look: whether the line has as many digits
// near each other as a number needs. Most lines do not, and the pattern is
// slow next to this.
func enoughDigits(line string) bool {
	n := 0
	for i := 0; i < len(line); i++ {
		switch b := line[i]; {
		case b >= '0' && b <= '9':
			if n++; n >= minDigits {
				return true
			}
		case b != ' ' && b != '-' && b != '/' && b != '(' && b != ')':
			n = 0
		}
	}
	return false
}

// allowedNational is whether a number written the national way, with its 0,
// is allowed in any country of the table.
func (c *numberChecker) allowedNational(digits string) bool {
	for _, country := range trunkZeroCountries {
		cc, keepsZero := strings.CutSuffix(strings.TrimPrefix(country, "+"), " 0")
		rest := digits[1:]
		if keepsZero {
			rest = digits
		}
		if c.table.Allows("+"+cc+rest) || c.named[cc+rest] {
			return true
		}
	}
	return false
}

func cutPlus(s string) (string, bool) {
	if rest, ok := strings.CutPrefix(s, "+"); ok {
		return rest, true
	}
	if len(s) > 3 && strings.EqualFold(s[:3], "%2B") {
		return s[3:], true
	}
	return s, false
}

func isWordByte(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func onlyDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, s)
}

func skippedPath(t *examplenumbers.Table, file string) bool {
	for _, p := range t.SkippedPaths {
		if file == p.Path || strings.HasSuffix(p.Path, "/") && strings.HasPrefix(file, p.Path) {
			return true
		}
	}
	return false
}

// numbersCheck is "numbers-check": every example phone number of a tracked
// file is one that nobody can have (decision P24).
func numbersCheck(root string, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "usage: repotool numbers-check")
		return 2
	}
	checker, err := newNumberChecker()
	if err != nil {
		fmt.Fprintln(stderr, "Example numbers check failed:", err)
		return 1
	}
	files, err := trackedFiles(root)
	if err != nil {
		fmt.Fprintln(stderr, "Example numbers check failed:", err)
		return 1
	}
	var failures []string
	checked := 0
	for _, file := range files {
		if skippedPath(checker.table, file) {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(file))
		// Links and the submodule are not files of their own.
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(stderr, "Example numbers check failed:", err)
			return 1
		}
		if bytes.IndexByte(content[:min(len(content), 8000)], 0) >= 0 {
			continue // binary
		}
		checked++
		for i, line := range strings.Split(string(content), "\n") {
			for _, n := range checker.findings(line) {
				failures = append(failures, fmt.Sprintf("%s:%d: %s", file, i+1, n))
			}
		}
	}
	if len(failures) > 0 {
		fmt.Fprintln(stderr, "Example numbers check failed. These could be somebody's line:")
		for _, f := range failures {
			fmt.Fprintf(stderr, "  %s\n", f)
		}
		fmt.Fprintf(stderr, "Take +49 30 23125 000 to 999, or another number of %s.\n", numbersTable)
		return 1
	}
	fmt.Fprintf(stdout, "Example numbers check OK (%d files)\n", checked)
	return 0
}
