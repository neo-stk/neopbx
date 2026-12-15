package main

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
)

// The local backup and restore commands say how far the conversion of
// recording transcripts got while they wait for it: a line at the start,
// none more often than every 10 seconds in between, and one at the end
// (#1656).
func TestTheLocalBackupSaysHowFarTheTranscriptConversionGot(t *testing.T) {
	var out strings.Builder
	report := speechProgress(&out)
	report(storage.Converted{Done: 0, Total: 0})
	report(storage.Converted{Done: 0, Total: 600})
	report(storage.Converted{Done: 250, Total: 600})
	report(storage.Converted{Done: 500, Total: 600})
	report(storage.Converted{Done: 600, Total: 600})
	want := "Converting the transcripts of 600 encrypted recordings before the database is copied.\n" +
		"Converted the transcripts of 600 encrypted recordings.\n"
	if out.String() != want {
		t.Errorf("the command printed:\n%s", out.String())
	}
}
