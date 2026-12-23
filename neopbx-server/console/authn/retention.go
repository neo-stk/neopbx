package authn

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
)

// Fewer days delete for good what the days before kept. So only a person
// who is signed in and proved the password sets them, never an API token
// (#2791). Every setting of how long the server keeps something passes
// Keeping.MayKeepLess before it is saved and writes both numbers with
// KeepAudit, and so do what empties a log and what ends or moves an archive
// (#2820). A test of package console walks openapi.json for such settings and
// fails for one that does not.

// RetentionToken is the code that refuses an API token.
const RetentionToken = "retention_token"

// Keeping is one change of what the server keeps. Only one is under way at a
// time, from before the saved values are read until the new ones are saved,
// or a second change would be held against values that are no longer there
// (#2818).
type Keeping struct{ s *Service }

// Keeping begins a change: call it before the saved values are read, not in
// a transaction, and Done once the new ones are saved.
func (s *Service) Keeping() Keeping {
	s.keeping.Lock()
	return Keeping{s}
}

// Done lets the next change begin.
func (k Keeping) Done() { k.s.keeping.Unlock() }

// Keep is a change of how long, or how much of, something is kept.
type Keep struct {
	// Name is the member of the API that holds it.
	Name          string
	Before, After any
	// Less says that something goes now that stayed before.
	Less bool
}

// KeepDays is a change of a number of days, or of things, where 0 keeps for
// ever.
func KeepDays(name string, before, after int) Keep {
	return Keep{Name: name, Before: before, After: after, Less: after != 0 && (before == 0 || after < before)}
}

// KeepFlag is a change of a switch that keeps something while it is on.
func KeepFlag(name string, before, after bool) Keep {
	return Keep{Name: name, Before: before, After: after, Less: before && !after}
}

// KeepArchive is a change of the target an archive writes to, empty for none.
// What waited for its copy there is deleted without one after the archive is
// off, and the copies stay behind when it moves.
func KeepArchive(name, before, after string) Keep {
	return Keep{Name: name, Before: before, After: after, Less: before != "" && after != before}
}

// MayKeepLess reports whether the request may make the changes. It answers
// a request that may not: an API token with 403 and the code, whose sentence
// is api_errors.<code>, a session without a step-up as StepUpForSessions
// does. A change that keeps as much or more needs neither.
func (k Keeping) MayKeepLess(w http.ResponseWriter, r *http.Request, code string, changes ...Keep) bool {
	less := false
	for _, c := range changes {
		less = less || c.Less
	}
	if !less {
		return true
	}
	if p := From(r); p != nil && p.Token != nil {
		kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors."+code, nil), code)
		return false
	}
	ok := false
	k.s.StepUpForSessions(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ok = true })).ServeHTTP(w, r)
	return ok
}

// KeepAudit adds what changes to the details of an audit entry: the new
// value and, as previous_<name>, the one before.
func KeepAudit(details map[string]any, changes ...Keep) {
	for _, c := range changes {
		if c.Before != c.After {
			details[c.Name], details["previous_"+c.Name] = c.After, c.Before
		}
	}
}
