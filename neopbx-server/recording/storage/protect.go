package storage

import (
	"context"
	"database/sql"
	"errors"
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

func (key *SpeechKey) ProtectExisting(ctx context.Context, db *store.DB, logger *slog.Logger) error {
	for {
		cursor, err := ReadProgress(ctx, db)
		if err != nil || cursor == complete {
			return err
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
			continue
		}
		if err == nil && unreadable != 0 {
			logger.Warn("kept unreadable recording speech unchanged during conversion", "count", unreadable)
		}
		if err != nil || next == complete {
			return err
		}
	}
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
