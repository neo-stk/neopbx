package lookup

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The mood score of a recorded call in the call a provider logs (#2844).
// It is made after the call, from the transcript of its recording, so a
// provider that takes it (SendSentiment) logs the call once the score is
// there, or without one after ScoreWait. The calls that wait are in the
// database, so a restart loses none; the score itself is read when the call
// is sent (logAt), and is sent only while the provider's switch is on and
// only of a recording in a department the provider serves.

// scoreVar is the value's name in the journal request, empty without a
// score.
const scoreVar = "call.sentiment"

// ScoreWait is how long after a call a provider waits for its score.
const ScoreWait = 15 * time.Minute

// Scores gives the mood score of a call: transcripts.Service. covers says
// which departments' recordings count, and waiting that a score may still
// come.
type Scores interface {
	CallScore(ctx context.Context, callID string, covers func(department int64) bool) (score int, department int64, waiting bool, err error)
}

// SetScores gives the service the mood scores; without them no call has
// one.
func (s *Service) SetScores(from Scores) {
	if s != nil && from != nil {
		s.scores.Store(&from)
	}
}

// scoreWaits reports whether the score of a call may still come.
func (s *Service) scoreWaits(ctx context.Context, p Provider, vars Vars) bool {
	return s.addScore(ctx, p, Vars{"call.id": vars["call.id"]})
}

// addScore puts the score of a call into its values and reports whether one
// may still come.
func (s *Service) addScore(ctx context.Context, p Provider, vars Vars) (waiting bool) {
	from := s.scores.Load()
	if !p.SendSentiment || from == nil {
		return false
	}
	_, multi, err := s.all(ctx)
	if err == nil {
		var score int
		score, _, waiting, err = (*from).CallScore(ctx, vars["call.id"], func(d int64) bool { return AppliesTo(p, d, multi) })
		if err == nil && score > 0 {
			vars[scoreVar] = strconv.Itoa(score)
		}
	}
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("lookup: the mood score of a call", "call", vars["call.id"], "err", err)
		}
		return false
	}
	return waiting
}

// waitsForScore keeps a call whose score may still come for later.
func (s *Service) waitsForScore(ctx context.Context, j *providerJob, department int64) bool {
	if !s.scoreWaits(ctx, j.p, j.vars) {
		return false
	}
	raw, err := json.Marshal(j.vars)
	if err == nil {
		_, err = s.db.Exec(ctx, `INSERT INTO lookup_waiting_calls (provider_id, call_id, department_id, number, vars, created_at)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, j.p.ID, j.vars["call.id"], department, j.e164, string(raw), store.TimeValue(s.now()))
	}
	if err != nil {
		s.log.Warn("lookup: a call cannot wait for its mood score and is logged without one", "provider", j.p.ID, "call", j.vars["call.id"], "err", err)
		return false
	}
	return true
}

// sendWaiting logs the waiting calls whose score is there, or that waited
// long enough, at their provider. One whose provider no longer logs calls
// of its department goes nowhere.
func (s *Service) sendWaiting(ctx context.Context) {
	type waiting struct {
		provider, department int64
		call, number, vars   string
		since                httpx.Time
	}
	rows, err := s.db.Query(ctx, `SELECT provider_id, call_id, department_id, number, vars, created_at FROM lookup_waiting_calls ORDER BY created_at, call_id`)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("lookup: the calls that wait for a mood score", "err", err)
		}
		return
	}
	var list []waiting
	for rows.Next() {
		var w waiting
		if err := rows.Scan(&w.provider, &w.call, &w.department, &w.number, &w.vars, &w.since); err != nil {
			break
		}
		list = append(list, w)
	}
	rows.Close()
	if len(list) == 0 {
		return
	}
	providers := map[int64]map[int64]Provider{}
	plan := s.plan(ctx)
	for _, w := range list {
		serve := providers[w.department]
		if serve == nil {
			found, err := s.For(ctx, []int64{w.department})
			if err != nil {
				return
			}
			serve = map[int64]Provider{}
			for _, p := range found {
				serve[p.ID] = p
			}
			providers[w.department] = serve
		}
		p, ok := serve[w.provider]
		send := ok && p.LogCalls && p.Mapping.Journal != nil
		if send {
			help, err := calling.CheckHelpLine(ctx, s.db, w.number)
			if err != nil {
				if ctx.Err() == nil {
					s.log.Warn("lookup: a call that waits for its mood score", "call", w.call, "err", err)
				}
				return
			}
			send = !help
		}
		vars := Vars{}
		if send {
			if err := json.Unmarshal([]byte(w.vars), &vars); err != nil {
				s.log.Warn("lookup: a call that waited for its mood score does not read", "provider", w.provider, "call", w.call, "err", err)
				send = false
			}
		}
		if send && s.scoreWaits(ctx, p, vars) && s.now().Sub(w.since.Time) < ScoreWait {
			continue
		}
		if _, err := s.db.Exec(ctx, `DELETE FROM lookup_waiting_calls WHERE provider_id = ? AND call_id = ?`, w.provider, w.call); err != nil {
			if ctx.Err() == nil {
				s.log.Warn("lookup: a call that waited for its mood score", "call", w.call, "err", err)
			}
			return
		}
		if send {
			s.queueFor(ctx, providerJob{p: p, e164: w.number, plan: plan, vars: vars})
		}
	}
}
