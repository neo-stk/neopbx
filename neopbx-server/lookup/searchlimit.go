package lookup

import "time"

// How often one person may search a provider (#2850). A search goes to
// another system, which may count what it is asked, and each brings up to 25
// contacts home. The limit an admin sets is the searches of an hour; those
// of a minute are bounded as well, so an hour's worth does not go at once.
// The counts live in memory and end with the server. Only SearchScope
// counts: the name of a caller is never limited.
const (
	DefaultSearchLimit = 200
	MinSearchLimit     = 10
	MaxSearchLimit     = 5000
	searchesAMinute    = 30
	// searchLimitTold is the refused search of an hour that is worth a line
	// in the audit log.
	searchLimitTold = 5
	// maxSearchCounts is when counts that ran out are swept.
	maxSearchCounts = 1000
)

type searchKey struct{ person, provider int64 }

// searchCount is one person's searches at one provider in the minute and
// the hour that began with the first.
type searchCount struct {
	minute, hour     time.Time
	inMinute, inHour int
	refused          int
}

// Limited is a provider a person searched too often.
type Limited struct {
	Provider Provider
	// Retry is when the next search goes there.
	Retry time.Duration
	// Tell is set once an hour, when the person went on in spite of it.
	Tell bool
}

// countSearch counts a search of person at p, or says that it is over the
// limit; one that is refused does not count.
func (s *Service) countSearch(person int64, p Provider) (Limited, bool) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.searches) >= maxSearchCounts {
		for k, c := range s.searches {
			if !now.Before(c.hour.Add(time.Hour)) {
				delete(s.searches, k)
			}
		}
	}
	key := searchKey{person, p.ID}
	c := s.searches[key]
	if c == nil || !now.Before(c.hour.Add(time.Hour)) {
		c = &searchCount{hour: now, minute: now}
		s.searches[key] = c
	}
	if !now.Before(c.minute.Add(time.Minute)) {
		c.minute, c.inMinute = now, 0
	}
	var retry time.Duration
	switch {
	case c.inHour >= p.SearchLimit:
		retry = c.hour.Add(time.Hour).Sub(now)
	case c.inMinute >= searchesAMinute:
		retry = c.minute.Add(time.Minute).Sub(now)
	default:
		c.inMinute++
		c.inHour++
		return Limited{}, true
	}
	c.refused++
	return Limited{Provider: p, Retry: retry, Tell: c.refused == searchLimitTold}, false
}
