package webhooks

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The mood score of a call in call.record (#2844). It is made after the
// call, from the transcript of its recording, so a webhook that takes it
// gets the event once the score is there, or without one after ScoreWait.
// The event in the store never holds a score: each attempt reads it anew,
// for this webhook, so a score is sent only while the webhook's switch is
// on, only of a recording in a department the webhook reaches, and not any
// more once its recording is gone.

// Scores gives the mood score of a call: transcripts.Service. covers says
// which departments' recordings count; department is the one of the score,
// and waiting says that one may still come.
type Scores interface {
	CallScore(ctx context.Context, callID string, covers func(department int64) bool) (score int, department int64, waiting bool, err error)
}

const (
	// ScoreWait is how long after a call its event waits for the score.
	ScoreWait = 15 * time.Minute
	// scoreEvery is how often it looks whether the score is there.
	scoreEvery = 10 * time.Second
)

// ScoreMember is the member of the event's data.
const ScoreMember = "sentiment_score"

// SetScores gives the service the mood scores; without them no event has
// one.
func (s *Service) SetScores(from Scores) {
	if s != nil && from != nil {
		s.scores.Store(&from)
	}
}

// withScore adds the score to an event the webhook takes with it. wait says
// to try again later, only before the first attempt. An event without a
// score has no member.
func (s *Service) withScore(ctx context.Context, w Webhook, ev Event, attempts int) (_ Event, department int64, wait bool) {
	from := s.scores.Load()
	if !w.SendSentiment || ev.Type != TypeCallRecord || from == nil {
		return ev, 0, false
	}
	var call struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(ev.Data, &call); err != nil {
		return ev, 0, false
	}
	score, department, waiting, err := (*from).CallScore(ctx, call.ID, func(d int64) bool { return w.departmentID == 0 || d == w.departmentID })
	if err != nil {
		if ctx.Err() == nil {
			logging.Logf("webhooks", "ERROR: read the mood score of call %s: %v", call.ID, err)
		}
		return ev, 0, false
	}
	if waiting && attempts == 0 && s.o.Now().Sub(ev.OccurredAt.Time) < ScoreWait {
		return ev, 0, true
	}
	if score == 0 || len(ev.Data) < 2 || ev.Data[len(ev.Data)-1] != '}' {
		return ev, 0, false
	}
	data := append(json.RawMessage{}, ev.Data[:len(ev.Data)-1]...)
	ev.Data = append(data, `,"`+ScoreMember+`":`+strconv.Itoa(score)+`}`...)
	return ev, department, false
}

// forget takes the score out of what the delivery log keeps of an attempt:
// the log outlives the recording, and the score goes with that. plain is the
// event without it. The signature goes too, because it is of the body that
// was sent, and so does an answer that repeats the score.
func (s *Service) forget(a *attemptResult, deliveryID int64, plain Event) {
	if a.body != "" {
		body, err := json.Marshal(s.payload(deliveryID, plain))
		if err != nil {
			body = nil
		}
		a.body = string(body)
	}
	delete(a.reqHeaders, HeaderSignature)
	if strings.Contains(a.respBody, ScoreMember) {
		a.respBody = ""
	}
}

// holdBack leaves a locked delivery for later. It is no attempt.
func (s *Service) holdBack(ctx context.Context, c claim) {
	now := s.o.Now()
	held, args := c.held()
	if _, err := s.o.DB.Exec(context.WithoutCancel(ctx), `UPDATE webhook_deliveries SET locked_until = NULL, next_attempt_at = ?, updated_at = ?`+held,
		append([]any{store.TimeValue(now.Add(scoreEvery)), store.TimeValue(now)}, args...)...); err != nil {
		logging.Logf("webhooks", "ERROR: hold back delivery %d: %v", c.id, err)
	}
}
