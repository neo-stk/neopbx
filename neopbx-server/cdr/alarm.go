package cdr

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
)

// The event log, and with it the system notifications, says when the target has
// failed for a while and when calls are given up: once per outage, and each at
// most once an hour, so a target that goes up and down does not send a mail
// each time.

const (
	alarmKey   = "cdr.alarm"
	alarmAgain = time.Hour
)

// alarm is what the event log was told. It is kept over a restart.
type alarm struct {
	// Failing and Dropping say that it was told of an outage that goes on, the
	// times when it was told last.
	Failing    bool      `json:"failing,omitempty"`
	FailingAt  time.Time `json:"failing_at,omitzero"`
	Dropping   bool      `json:"dropping,omitempty"`
	DroppingAt time.Time `json:"dropping_at,omitzero"`
}

// alarm tells the event log what changed. It runs after each step.
func (s *Service) alarm(ctx context.Context) error {
	if s.told == nil {
		raw, _, err := s.db.GetConfig(ctx, alarmKey)
		if err != nil {
			return err
		}
		s.told = &alarm{}
		_ = json.Unmarshal([]byte(raw), s.told) // one that does not read tells once more
	}
	s.mu.Lock()
	fails := s.lastError != ""
	s.mu.Unlock()
	if !fails && !s.dropping && !s.told.Failing && !s.told.Dropping {
		return nil
	}
	st, err := s.Status(ctx)
	if err != nil {
		return err
	}
	now, next := s.now(), *s.told
	type event struct {
		code    string
		details map[string]string
	}
	var events []event
	waiting := map[string]string{"waiting": strconv.Itoa(st.Waiting)}
	due := func(last time.Time) bool { return now.Sub(last).Abs() >= alarmAgain }
	switch {
	case st.LastError == "":
		// It works, or nothing waits for it any more
		if next.Failing && st.LastWrittenAt != nil && st.LastWrittenAt.After(next.FailingAt) {
			events = append(events, event{eventlog.CodeCallRecordsOK, nil})
		}
		next.Failing = false
	case !next.Failing && st.FailingSince != nil && failsForGood(st.LastError, now.Sub(st.FailingSince.Time)) && due(next.FailingAt):
		next.Failing, next.FailingAt = true, now
		events = append(events, event{eventlog.CodeCallRecordsFailing, map[string]string{"error": st.LastError, "waiting": waiting["waiting"]}})
	}
	switch {
	case s.dropping && !next.Dropping && due(next.DroppingAt):
		// Also of a target that works and takes records more slowly than calls end
		next.Dropping, next.DroppingAt = true, now
		events = append(events, event{eventlog.CodeCallRecordsDropped, waiting})
	case !s.dropping && st.Waiting < s.maxWaiting/2:
		next.Dropping = false
	}
	s.dropping = false
	if next == *s.told {
		return nil
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := s.db.InTx(ctx, func(tx *store.Tx) error {
		for _, e := range events {
			if err := eventlog.Write(ctx, tx, e.code, e.details, now); err != nil {
				return err
			}
		}
		return store.PutConfig(ctx, tx, alarmKey, string(raw), now)
	}); err != nil {
		return err
	}
	s.told = &next
	return nil
}
