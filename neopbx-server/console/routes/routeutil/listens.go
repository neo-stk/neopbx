package routeutil

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
)

// listenEvery is how long the ranges a player asks for on its way belong to
// the listen that has an audit entry.
const listenEvery = time.Hour

// maxListens bounds the listens remembered; past it every request for audio
// writes its entry.
const maxListens = 10000

// Listens knows who has an audit entry of listening to which audio, so that
// a player's many range requests write one entry and nobody gets any part
// of the audio without one. The zero value is ready.
type Listens struct {
	mu sync.Mutex
	at map[listen]time.Time
}

type listen struct {
	account, impersonator int64
	via, ip, id           string
}

func listenOf(r *http.Request, id string) listen {
	a := authn.Actor(r)
	return listen{account: a.ID, impersonator: a.ImpersonatorID, via: a.Via, ip: a.IP, id: id}
}

// Due reports whether a request for the audio id needs an audit entry: each
// one from the start does, and any other range when the person has no entry
// of the last hour from the same address.
func (l *Listens) Due(r *http.Request, id string, now time.Time) bool {
	if r.Method != http.MethodGet {
		return false
	}
	if rng := r.Header.Get("Range"); rng == "" || strings.HasPrefix(rng, "bytes=0-") {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	at, ok := l.at[listenOf(r, id)]
	return !ok || now.Sub(at) >= listenEvery
}

// Written remembers that the entry of a listen is in the audit log.
func (l *Listens) Written(r *http.Request, id string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.at == nil {
		l.at = map[listen]time.Time{}
	}
	if len(l.at) >= maxListens {
		for k, at := range l.at {
			if now.Sub(at) >= listenEvery {
				delete(l.at, k)
			}
		}
		if len(l.at) >= maxListens {
			return
		}
	}
	l.at[listenOf(r, id)] = now
}
