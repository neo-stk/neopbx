package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

const (
	ProgressSetting = "recording.speech.v1"
	complete        = "done"
	batchSize       = 250
)

type Progress string

func ReadProgress(ctx context.Context, db store.Querier) (Progress, error) {
	var progress Progress
	err := db.QueryRow(ctx, `SELECT COALESCE((SELECT value FROM server_config WHERE key = ?), '')`, ProgressSetting).Scan(&progress)
	return progress, err
}

func (key *SpeechKey) ReadSpeech(progress Progress, id, field, value string) (string, error) {
	if key != nil && progress != complete && id > string(progress) && !strings.HasPrefix(value, SpeechPrefix) {
		return value, nil
	}
	return key.OpenSpeech(id, field, value)
}

type speechRow struct {
	id, text, segments, summary string
}

var errChanged = errors.New("recording speech changed during conversion")

// ErrStalled ends a conversion whose batch changed under it stallLimit
// times in a row: something else keeps writing those recordings, such as
// a server of an older release still running. The last committed
// checkpoint stays, and the next attempt resumes from it.
var ErrStalled = errors.New("the conversion of recording transcripts makes no progress: the same recordings changed during each try")

// stallLimit is how many times in a row a batch may change under the
// conversion before it gives up.
const stallLimit = 5

// Converted is how far a conversion got: Done of Total recordings with
// speech, counted from where this run started.
type Converted struct {
	Done, Total int
}

// ProtectExisting seals the transcripts, segments and summaries of
// encrypted recordings that are still plain, in batches from the last
// checkpoint.
func (key *SpeechKey) ProtectExisting(ctx context.Context, db *store.DB, logger *slog.Logger) error {
	return key.ProtectExistingReporting(ctx, db, logger, nil)
}

// ProtectExistingReporting is ProtectExisting that tells report how far it
// got: once before the first batch and after each batch it committed. It
// stops with ErrStalled when a batch keeps changing, and with the context's
// error when ctx ends; both keep the last committed checkpoint.
func (key *SpeechKey) ProtectExistingReporting(ctx context.Context, db *store.DB, logger *slog.Logger, report func(Converted)) error {
	if report == nil {
		report = func(Converted) {}
	}
	var progress Converted
	counted := false
	stalls := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		cursor, err := ReadProgress(ctx, db)
		if err != nil || cursor == complete {
			return err
		}
		if !counted {
			if progress.Total, err = countLeft(ctx, db, cursor); err != nil {
				return err
			}
			counted = true
			report(progress)
		}
		batch, err := readBatch(ctx, db, cursor)
		if err != nil {
			return err
		}
		next := complete
		if len(batch) == batchSize {
			next = batch[len(batch)-1].id
		}
		unreadable := 0
		err = db.InTx(ctx, func(tx *store.Tx) error {
			if err := changedOne(tx.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, ?, ?)
				ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
				WHERE server_config.value = ?`, ProgressSetting, next, store.TimeValue(time.Now()), cursor)); err != nil {
				return err
			}
			for _, row := range batch {
				damaged, err := key.protectRow(ctx, tx, row)
				if err != nil {
					return err
				}
				if damaged {
					unreadable++
				}
			}
			return nil
		})
		if errors.Is(err, errChanged) {
			// Another conversion (the server's own, next to a backup's)
			// moving the checkpoint is progress; only a batch that changes
			// under it while the checkpoint stays is a stall
			now, err := ReadProgress(ctx, db)
			if err != nil {
				return err
			}
			if now != cursor {
				stalls = 0
				if now == complete {
					progress.Done = progress.Total
					report(progress)
					return nil
				}
				left, err := countLeft(ctx, db, now)
				if err != nil {
					return err
				}
				progress.Done = max(progress.Done, progress.Total-left)
				report(progress)
				continue
			}
			if stalls++; stalls >= stallLimit {
				return fmt.Errorf("%w (%d tries after recording %q)", ErrStalled, stalls, string(cursor))
			}
			continue
		}
		stalls = 0
		if err == nil && unreadable != 0 {
			logger.Warn("kept unreadable recording speech unchanged during conversion", "count", unreadable)
		}
		if err != nil {
			return err
		}
		progress.Done += len(batch)
		progress.Total = max(progress.Total, progress.Done)
		report(progress)
		if next == complete {
			return nil
		}
	}
}

// countLeft counts the recordings with speech after the checkpoint.
func countLeft(ctx context.Context, db *store.DB, cursor Progress) (int, error) {
	var n int
	err := db.QueryRow(ctx, `SELECT COUNT(*) FROM recordings r LEFT JOIN speech_results s ON s.recording_id = r.id
		WHERE r.encrypted = 1 AND r.id > ? AND (r.transcript <> '' OR s.segments NOT IN ('', '[]') OR s.summary <> '')`, cursor).Scan(&n)
	return n, err
}

func readBatch(ctx context.Context, db *store.DB, cursor Progress) ([]speechRow, error) {
	rows, err := db.Query(ctx, `SELECT r.id, r.transcript, COALESCE(s.segments, '[]'), COALESCE(s.summary, '')
		FROM recordings r LEFT JOIN speech_results s ON s.recording_id = r.id
		WHERE r.encrypted = 1 AND r.id > ? AND (r.transcript <> '' OR s.segments NOT IN ('', '[]') OR s.summary <> '')
		ORDER BY r.id LIMIT ?`, cursor, batchSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	batch := make([]speechRow, 0, batchSize)
	for rows.Next() {
		var row speechRow
		if err := rows.Scan(&row.id, &row.text, &row.segments, &row.summary); err != nil {
			return nil, err
		}
		batch = append(batch, row)
	}
	return batch, rows.Err()
}

func (key *SpeechKey) protectRow(ctx context.Context, tx *store.Tx, row speechRow) (bool, error) {
	unreadable := false
	seal := func(field, value string) (string, error) {
		if strings.HasPrefix(value, SpeechPrefix) {
			if _, err := key.OpenSpeech(row.id, field, value); err != nil {
				unreadable = true
			}
			return value, nil
		}
		return key.SealSpeech(row.id, field, value)
	}
	text, err := seal("transcript", row.text)
	if err != nil {
		return false, err
	}
	segments, err := seal("segments", row.segments)
	if err != nil {
		return false, err
	}
	summary, err := seal("summary", row.summary)
	if err != nil {
		return false, err
	}
	if text == row.text && segments == row.segments && summary == row.summary {
		return unreadable, nil
	}
	if err := changedOne(tx.Exec(ctx, `UPDATE recordings SET transcript = ? WHERE id = ? AND encrypted = 1 AND transcript = ?`, text, row.id, row.text)); err != nil {
		return false, err
	}
	if segments == row.segments && summary == row.summary {
		return unreadable, nil
	}
	return unreadable, changedOne(tx.Exec(ctx, `UPDATE speech_results SET segments = ?, summary = ?
		WHERE recording_id = ? AND segments = ? AND summary = ?`, segments, summary, row.id, row.segments, row.summary))
}

func changedOne(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return errChanged
	}
	return err
}
