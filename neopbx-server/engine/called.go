package engine

import (
	"sync"
	"time"
)

// calledPartyHeader names the called party for a call to a registered
// contact (RFC 3455).
const calledPartyHeader = "P-Called-Party-ID"

// The places a trunk's called number is read from (CalledPlaces.Used).
const (
	PlaceRequest     = "request_uri"
	PlaceTo          = "to"
	PlaceHeader      = "header"
	PlaceCalledParty = "called_party"
)

// CalledPlaces is what the places of the called number carried on one
// inbound call of a trunk: the user parts of the request, of To and of
// P-Called-Party-ID, the header the trunk reads when it reads one, and
// the place the engine took the number from. The console shows the last
// ones on the line's page, so a person sees where the provider puts the
// full number without a probe.
type CalledPlaces struct {
	At          time.Time
	Request     string
	To          string
	CalledParty string
	Header      string
	HeaderValue string
	Used        string
}

// calledLimit is how many calls a trunk keeps.
const calledLimit = 10

type calledLog struct {
	mu    sync.Mutex
	calls map[string][]CalledPlaces
}

func (l *calledLog) add(trunk string, p CalledPlaces) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.calls == nil {
		l.calls = map[string][]CalledPlaces{}
	}
	list := append([]CalledPlaces{p}, l.calls[trunk]...)
	if len(list) > calledLimit {
		list = list[:calledLimit]
	}
	l.calls[trunk] = list
}

// CalledPlaces returns what the places of the called number carried on
// the trunk's last inbound calls since the engine started, newest first.
// Safe from any goroutine.
func (e *Engine) CalledPlaces(trunkID string) []CalledPlaces {
	e.places.mu.Lock()
	defer e.places.mu.Unlock()
	return append([]CalledPlaces(nil), e.places.calls[trunkID]...)
}

// ForgetCalledPlaces drops what a trunk's calls carried, once the trunk
// is deleted: To may hold the provider account's name.
func (e *Engine) ForgetCalledPlaces(trunkID string) {
	e.places.mu.Lock()
	defer e.places.mu.Unlock()
	delete(e.places.calls, trunkID)
}
