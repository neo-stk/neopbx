package console

import (
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Who may read a webhook's events is decided in package webhooks, where
// the data is read, not in the route handlers (decisions P130, P151b,
// #1888). This test reads the module as a call graph and fails for:
//
//   - SQL that reads a delivery's request or answer body outside package
//     webhooks;
//   - an exported function that reads those bodies, or calls an unexported
//     one that does, without leaving them out for a reader who may not see
//     the event (webhooks.forReader);
//   - SQL that sets where a webhook's events go or switches it on (its
//     address, events, department, networks, secret, or enabled from a
//     value) in a function that does not run the read check
//     (webhooks.mayAll or MayRead).
//
// So a new route, command or job that hands out delivery bodies or points
// events somewhere new fails here unless it goes through the package's
// checked functions, which take the reader's grants.
var (
	// The SQL comes in pieces (a SELECT and a constant of columns), so a
	// read is a function holding a SELECT and a body column not being set
	selectSQL   = regexp.MustCompile(`(?i)\bSELECT\b`)
	bodyColumn  = regexp.MustCompile(`(?i)\b(request|response)_body\b\s*([^=\s]|$)`)
	hookWrite   = regexp.MustCompile("(?is)\\b(INSERT\\s+INTO\\s+[\"`]?webhooks\\b|UPDATE\\s+[\"`]?webhooks[\"`]?\\s+SET\\b(.*?)(\\bWHERE\\b|$))")
	whereColumn = regexp.MustCompile(`(?i)\b(url|events|department_id|allowed_networks|secret_sealed)\s*=|\benabled\s*=\s*(\?|1|true)`)
)

func TestWebhookDataIsCheckedWhereItIsRead(t *testing.T) {
	g := loadCodeGraph(t)
	pkg := modulePath + "/webhooks"
	forReader := pkg + ".forReader"
	checks := []string{pkg + ".mayAll", pkg + ".MayRead"}
	exported := func(fn string) bool {
		name := fn[strings.LastIndex(fn, ".")+1:]
		return name != "" && name[0] >= 'A' && name[0] <= 'Z'
	}
	var problems []string
	readers := map[string]bool{}
	for fn := range g.calls {
		if !g.holds(fn, selectSQL) || !g.holds(fn, bodyColumn) {
			continue
		}
		readers[fn] = true
		if g.pkg[fn] != pkg {
			problems = append(problems, fn+" reads delivery bodies outside package webhooks")
		}
	}
	if len(readers) < 2 {
		t.Fatalf("found %d readers of delivery bodies: the pattern is wrong", len(readers))
	}
	for fn, calls := range g.calls {
		if g.pkg[fn] != pkg || !exported(fn) {
			continue
		}
		reads := readers[fn]
		for r := range readers {
			reads = reads || calls[r]
		}
		if reads && !calls[forReader] {
			problems = append(problems, fn+" hands out delivery bodies without webhooks.forReader")
		}
	}
	writers := 0
	for fn, calls := range g.calls {
		changes := false
		for _, s := range g.strings[fn] {
			for _, m := range hookWrite.FindAllStringSubmatch(s, -1) {
				if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(m[0])), "INSERT") || whereColumn.MatchString(m[2]) {
					changes = true
				}
			}
		}
		if !changes {
			continue
		}
		writers++
		checked := false
		for _, c := range checks {
			checked = checked || calls[c]
		}
		if !checked {
			problems = append(problems, fn+" sets where a webhook's events go or switches it on without the read check")
		}
	}
	if writers < 3 {
		t.Fatalf("found %d writers of where webhooks deliver: the pattern is wrong", writers)
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}
