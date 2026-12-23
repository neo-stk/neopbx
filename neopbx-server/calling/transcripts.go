package calling

import (
	"context"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// What a queue or an extension says about the transcripts of its
// recordings (#602): TranscriptsServer follows the server's setting, the
// other two override it.
const (
	TranscriptsServer = "server"
	TranscriptsOn     = "on"
	TranscriptsOff    = "off"
)

// TranscriptChoices lists the values.
var TranscriptChoices = []string{TranscriptsServer, TranscriptsOn, TranscriptsOff}

// TranscriptsLeaveCompany runs when a queue or an extension moves to
// another company: on was set for the old one, so it goes back to the
// server's setting, and off stays. table is queues or extensions.
func TranscriptsLeaveCompany(ctx context.Context, tx *store.Tx, table string, id int64) error {
	_, err := tx.Exec(ctx, `UPDATE `+table+` SET recording_transcripts = ? WHERE id = ? AND recording_transcripts = ?`,
		TranscriptsServer, id, TranscriptsOn)
	return err
}

// SetTranscripts changes the value of a queue or an extension and reports
// whether it was another one. The other fields are saved without it, so a
// save that does not name it never brings an old value back. mayTurnOn is
// asked before it turns on.
func SetTranscripts(ctx context.Context, tx *store.Tx, table string, id int64, value string, mayTurnOn func() error) (bool, error) {
	if !slices.Contains(TranscriptChoices, value) {
		return false, ErrRecordingTranscriptsInvalid
	}
	var now string
	if err := tx.QueryRow(ctx, `SELECT recording_transcripts FROM `+table+` WHERE id = ?`, id).Scan(&now); err != nil || now == value {
		return false, err
	}
	if value == TranscriptsOn {
		if err := mayTurnOn(); err != nil {
			return false, err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE `+table+` SET recording_transcripts = ? WHERE id = ?`, value, id)
	return true, err
}
