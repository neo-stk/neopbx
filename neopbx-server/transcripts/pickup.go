package transcripts

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// Unfinished jobs stay in the database: a transcript, summary or score that
// was asked for is pending until it is made. pickUpLeft queues those that are
// in no queue, after a start and every pickUpEvery: what a stopped server
// left, more than the queue holds, and what the database kept a job from.
const (
	pickUpEvery = 10 * time.Minute
	// pickUpTo is how full the queue gets that way: the rest stays free for
	// what comes in, as a voicemail message that finds the queue full goes
	// without a transcript. It is filled up again below pickUpFrom.
	pickUpTo   = MaxQueue / 2
	pickUpFrom = MaxQueue / 4
)

// pickUpLeft runs until ctx ends.
func (s *Service) pickUpLeft(ctx context.Context) {
	retry := time.Second
	for {
		more, err := s.pickUp(ctx)
		wait := pickUpEvery
		switch {
		case err != nil:
			if ctx.Err() == nil {
				s.log.Warn("could not pick up the unfinished speech jobs, trying again", "in", retry, "err", err)
			}
			wait, retry = retry, min(retry*2, time.Minute)
		case more:
			wait, retry = time.Second, time.Second
		default:
			retry = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// errNotPending is a job that was finished since it was listed.
var errNotPending = errors.New("transcripts: not pending any more")

// leftJob is an unfinished job with the query that counts it as long as it
// is unfinished.
type leftJob struct {
	*job
	pending string
	state   string
}

// pickUp queues unfinished jobs that are in no queue, up to pickUpTo, and
// reports whether there may be more of them.
func (s *Service) pickUp(ctx context.Context) (more bool, err error) {
	s.mu.Lock()
	queued, running := len(s.queue), len(s.running)
	s.mu.Unlock()
	if queued > pickUpFrom {
		return true, nil
	}
	// Those in the queue already are listed too
	limit := queued + running + pickUpTo + 1
	for _, list := range []func(context.Context, int) ([]leftJob, error){s.leftVoicemails, s.leftRecordings, s.leftSummaries, s.leftScores} {
		jobs, err := list(ctx, limit)
		if err != nil {
			return true, err
		}
		for _, j := range jobs {
			s.mu.Lock()
			full := len(s.queue) >= pickUpTo
			s.mu.Unlock()
			if full {
				return true, nil
			}
			// Under the queue's lock: a job writes its result before it leaves
			// the running ones, so none is made twice
			_, _, err := s.addMarked(j.job, func() error {
				var n int
				if err := s.o.Store.QueryRow(ctx, j.pending, j.SourceID, j.state).Scan(&n); err != nil {
					return err
				}
				if n == 0 {
					return errNotPending
				}
				return nil
			})
			if err != nil && !errors.Is(err, errNotPending) {
				return true, err
			}
		}
		more = more || len(jobs) >= limit
	}
	return more, nil
}

func (s *Service) leftVoicemails(ctx context.Context, limit int) ([]leftJob, error) {
	if s.o.Voicemail == nil {
		return nil, nil
	}
	list, err := voicemail.PendingTranscripts(ctx, s.o.Store, limit)
	if err != nil {
		return nil, err
	}
	var out []leftJob
	for _, m := range list {
		b, err := voicemail.GetBox(ctx, s.o.Store, m.BoxID)
		if errors.Is(err, voicemail.ErrBoxNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, leftJob{voicemailJob(s, m, b.Language),
			`SELECT COUNT(*) FROM voicemail_messages WHERE id = ? AND transcript_status = ?`, voicemail.TranscriptPending})
	}
	return out, nil
}

func (s *Service) leftRecordings(ctx context.Context, limit int) ([]leftJob, error) {
	if s.o.Recording == nil {
		return nil, nil
	}
	rows, err := s.o.Store.Query(ctx, `SELECT id, transcript_auto FROM recordings WHERE transcript_state = ? ORDER BY started_at LIMIT ?`,
		recording.TranscriptPending, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []leftJob
	for rows.Next() {
		var id string
		var auto int
		if err := rows.Scan(&id, &auto); err != nil {
			return nil, err
		}
		out = append(out, leftJob{&job{Kind: JobTranscript, Source: SourceRecording, SourceID: id, Priority: 1, Auto: auto == 1},
			`SELECT COUNT(*) FROM recordings WHERE id = ? AND transcript_state = ?`, recording.TranscriptPending})
	}
	return out, rows.Err()
}

func (s *Service) leftSummaries(ctx context.Context, limit int) ([]leftJob, error) {
	list, err := pendingSummaries(ctx, s.o.Store, limit)
	if err != nil {
		return nil, err
	}
	var out []leftJob
	for _, p := range list {
		column := "recording_id"
		if p[0] == SourceVoicemail {
			column = "voicemail_message_id"
		}
		out = append(out, leftJob{&job{Kind: JobSummary, Source: p[0], SourceID: p[1], Priority: 2},
			`SELECT COUNT(*) FROM speech_results WHERE ` + column + ` = ? AND summary_state = ?`, SummaryPending})
	}
	return out, nil
}

func (s *Service) leftScores(ctx context.Context, limit int) ([]leftJob, error) {
	list, err := pendingScores(ctx, s.o.Store, limit)
	if err != nil {
		return nil, err
	}
	var out []leftJob
	for _, id := range list {
		out = append(out, leftJob{&job{Kind: JobSentiment, Source: SourceRecording, SourceID: id, Priority: 2},
			`SELECT COUNT(*) FROM speech_results WHERE recording_id = ? AND sentiment_state = ?`, SummaryPending})
	}
	return out, nil
}

// voicemailJob is the job that transcribes a message.
func voicemailJob(s *Service, m voicemail.Message, boxLanguage string) *job {
	return &job{Kind: JobTranscript, Source: SourceVoicemail, SourceID: strconv.FormatInt(m.ID, 10), Language: s.language(boxLanguage),
		Priority: 0, Auto: m.TranscriptAuto}
}
