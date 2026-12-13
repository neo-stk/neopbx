package transcripts

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

func (s *Service) protectExistingSpeech(ctx context.Context) error {
	const prefix = recording.SpeechPrefix
	var after string
	for {
		var id, text, segments, summary string
		err := s.o.Store.QueryRow(ctx, `SELECT r.id, r.transcript, COALESCE(s.segments, '[]'), COALESCE(s.summary, '')
			FROM recordings r LEFT JOIN speech_results s ON s.recording_id = r.id
			WHERE r.encrypted = 1 AND r.id > ? AND (
				(r.transcript <> '' AND substr(r.transcript, 1, ?) <> ?) OR
				(s.segments NOT IN ('', '[]') AND substr(s.segments, 1, ?) <> ?) OR
				(s.summary <> '' AND substr(s.summary, 1, ?) <> ?))
			ORDER BY r.id LIMIT 1`, after, len(prefix), prefix, len(prefix), prefix, len(prefix), prefix).
			Scan(&id, &text, &segments, &summary)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		seal := func(field, value string) (string, error) {
			if strings.HasPrefix(value, prefix) {
				return value, nil
			}
			return s.recordingKey.SealSpeech(id, field, value)
		}
		body, err := seal("transcript", text)
		if err != nil {
			return err
		}
		parts, err := seal("segments", segments)
		if err != nil {
			return err
		}
		short, err := seal("summary", summary)
		if err != nil {
			return err
		}
		if err := s.o.Store.InTx(ctx, func(tx *store.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE recordings SET transcript = ? WHERE id = ? AND transcript = ?`, body, id, text); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE speech_results SET segments = ?, summary = ?
				WHERE recording_id = ? AND segments = ? AND summary = ?`, parts, short, id, segments, summary)
			return err
		}); err != nil {
			return err
		}
		after = id
	}
}
