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

// Transcripts reads the value of a queue or an extension.
func Transcripts(ctx context.Context, q store.Querier, table string, id int64) (string, error) {
	var v string
	err := q.QueryRow(ctx, `SELECT recording_transcripts FROM `+table+` WHERE id = ?`, id).Scan(&v)
	return v, err
}

// TranscriptsChanged adds to the audit details of a save what the value
// was before it and what it is now, when the save changed it: also when it
// fell back because the queue or the extension moved to another company.
func TranscriptsChanged(ctx context.Context, tx *store.Tx, table string, id int64, before string, details map[string]any) error {
	now, err := Transcripts(ctx, tx, table, id)
	if err == nil && now != before {
		details["recording_transcripts"], details["recording_transcripts_before"] = now, before
	}
	return err
}

// SetTranscripts changes the value of a queue or an extension. The other fields are saved without it, so a
// save that does not name it never brings an old value back. mayTurnOn is
// asked before it turns on.
func SetTranscripts(ctx context.Context, tx *store.Tx, table string, id int64, value string, mayTurnOn func() error) error {
	if !slices.Contains(TranscriptChoices, value) {
		return ErrRecordingTranscriptsInvalid
	}
	now, err := Transcripts(ctx, tx, table, id)
	if err != nil || now == value {
		return err
	}
	if value == TranscriptsOn {
		if err := mayTurnOn(); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE `+table+` SET recording_transcripts = ? WHERE id = ?`, value, id)
	return err
}
