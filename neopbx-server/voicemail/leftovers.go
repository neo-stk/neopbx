package voicemail

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The names of what a person records by phone, in Asterisk's folder: a
// greeting, and a take for the console. The call's id follows.
const (
	greetingPrefix = "neopbx-vmg-"
	takePrefix     = "neopbx-take-"
)

const (
	// leftoversAgain is when the service looks once more after a connection:
	// by then the calls a former server left have ended and Asterisk has
	// written their files.
	leftoversAgain = time.Minute
	// leftoversEvery is how often it looks after that, for a file that could
	// not be removed.
	leftoversEvery = time.Hour
)

// storedLister lists the finished recordings in Asterisk's folder:
// *ari.Client has it.
type storedLister interface {
	StoredRecordings(ctx context.Context) ([]string, error)
}

// byPhone notes that this server makes the recording of this name, so the
// sweep leaves it alone, until byPhoneDone.
func (s *Service) byPhone(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordingNow[name] = true
	return name
}

func (s *Service) byPhoneDone(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.recordingNow, name)
}

// removeLeftovers removes what people recorded by phone while a former
// server ran: nobody fetches those files any more. A caller's message is
// none of them.
func (s *Service) removeLeftovers(ctx context.Context) {
	s.mu.Lock()
	rec, now := s.recordings, s.o.Now()
	due := !s.sweepAt.IsZero() && !now.Before(s.sweepAt)
	if due {
		s.sweepAt = now.Add(leftoversEvery)
		if s.connected {
			s.connected, s.sweepAt = false, now.Add(leftoversAgain)
		}
	}
	s.mu.Unlock()
	lister, ok := rec.(storedLister)
	if !due || !ok {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	names, err := lister.StoredRecordings(ctx)
	if err != nil {
		if ctx.Err() == nil {
			logging.Logf("voicemail", "WARN: listing the recordings in Asterisk's folder: %v", err)
		}
		return
	}
	for _, name := range names {
		if !strings.HasPrefix(name, greetingPrefix) && !strings.HasPrefix(name, takePrefix) {
			continue
		}
		s.mu.Lock()
		mine := s.recordingNow[name]
		s.mu.Unlock()
		if mine {
			continue
		}
		if err := rec.DeleteStoredRecording(ctx, name); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			logging.Logf("voicemail", "WARN: removing the recording %s from Asterisk: %v", name, err)
		}
	}
}
