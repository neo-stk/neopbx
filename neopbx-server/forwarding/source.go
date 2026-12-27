package forwarding

import (
	"context"
	"sync"
	"time"
)

// State is what the engine needs of one extension's statuses and rules.
type State struct {
	ExtensionID string
	Status      Status
	// Until ends a temporary status: from then on the extension has
	// RevertTo. Zero for a status without an end.
	Until    time.Time
	RevertTo Status
	// MobileNumber (E.164) is the number "my mobile" rings; empty for
	// none. MobileConfirm makes the mobile accept a call with 1 first
	// (rebound): a call the person does not accept goes on as not
	// answered.
	MobileNumber  string
	MobileConfirm bool
	// Location is the zone of the extension's department, for the hours of
	// exceptions. Nil means UTC.
	Location *time.Location
	// Schedule is the id of the department's own office hours, "" for
	// none.
	Schedule   string
	Profiles   map[Status]Profile
	Exceptions []Exception
	// Forwards are the person's call forwards by case (Cases).
	Forwards map[string]CallForward
}

// DefaultState is the state of an extension nobody changed.
func DefaultState(extensionID string) State {
	return State{ExtensionID: extensionID, Status: Available}
}

// Current returns the status at a time: RevertTo once a temporary status
// ended.
func (s State) Current(now time.Time) Status {
	if !s.Until.IsZero() && !now.Before(s.Until) && s.RevertTo.Valid() {
		return s.RevertTo
	}
	if !s.Status.Valid() {
		return Available
	}
	return s.Status
}

// Profile returns what a status does, the default when nobody changed it.
func (s State) Profile(st Status) Profile {
	if p, ok := s.Profiles[st]; ok {
		return p
	}
	return DefaultProfile(st)
}

// Now returns the profile of the status at a time.
func (s State) Now(now time.Time) Profile { return s.Profile(s.Current(now)) }

// IgnoresRingGroups reports whether ring groups leave the extension out
// at a time. The ring group feature asks it before it rings a member.
func (s State) IgnoresRingGroups(now time.Time) bool { return s.Now(now).IgnoreRingGroupCalls }

// local returns a time in the extension's zone.
func (s State) local(t time.Time) time.Time {
	if s.Location == nil {
		return t.UTC()
	}
	return t.In(s.Location)
}

// Source gives the engine the state of an extension. It must answer from
// memory: the engine asks it for every call to an extension.
type Source interface {
	// State returns the extension's state, DefaultState when nothing is
	// saved for it.
	State(ctx context.Context, extensionID string) (State, error)
}

// MemorySource is a Source in memory, for tests.
type MemorySource struct {
	mu sync.Mutex
	m  map[string]State
}

// NewMemorySource returns an empty source.
func NewMemorySource() *MemorySource { return &MemorySource{m: map[string]State{}} }

// Set saves a state.
func (s *MemorySource) Set(st State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[st.ExtensionID] = st
}

// SetStatus changes the status of an extension.
func (s *MemorySource) SetStatus(extensionID string, st Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.m[extensionID]
	if !ok {
		cur = DefaultState(extensionID)
	}
	cur.Status, cur.Until, cur.RevertTo = st, time.Time{}, ""
	s.m[extensionID] = cur
}

// State returns the saved state or the default one.
func (s *MemorySource) State(_ context.Context, extensionID string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.m[extensionID]; ok {
		return st, nil
	}
	return DefaultState(extensionID), nil
}
