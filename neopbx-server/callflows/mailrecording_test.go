package callflows

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A mail carries only a message of its own call that lies in its flow's
// department (#545): any other id a variable may hold, a recording of a
// conversation, one that is not ready and one over the mail limit stay
// here, and the mail gets a note.
func TestAMailCarriesOnlyItsOwnCallsMessage(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		if _, err := db.Exec(ctx, `INSERT INTO departments (id, name, created_at, updated_at) VALUES (77, 'Sales', '2027-01-01T00:00:00.000Z', '2027-01-01T00:00:00.000Z')`); err != nil {
			t.Fatal(err)
		}
		add := func(id, call string, dept int, reason, state string, size int) {
			if _, err := db.Exec(ctx, `INSERT INTO recordings (id, call_id, department_id, reason, started_at, state, size_bytes, created_at)
				VALUES (?, ?, ?, ?, '2027-01-01T00:00:00.000Z', ?, ?, '2027-01-01T00:00:00.000Z')`, id, call, dept, reason, state, size); err != nil {
				t.Fatal(err)
			}
		}
		add("0000000000000001", "c1", 1, "call_flow_message", "ready", 1000)
		add("0000000000000002", "c2", 1, "call_flow_message", "ready", 1000)
		add("0000000000000003", "c1", 77, "call_flow_message", "ready", 1000)
		add("0000000000000004", "c1", 1, "rule", "ready", 1000)
		add("0000000000000005", "c1", 1, "call_flow_message", "failed", 0)
		add("0000000000000006", "c1", 1, "call_flow_message", "ready", 11<<20)
		q := MailQueue{DB: db}
		for id, want := range map[string]string{
			"": "", "0000000000000001": "call_flow_recording:0000000000000001", "0000000000000002": "missing", "0000000000000003": "missing",
			"0000000000000004": "missing", "0000000000000005": "missing", "0000000000000006": "too_large", "00000000000000ff": "missing",
		} {
			files, note, err := q.attachment(ctx, Mail{Recording: id, CallID: "c1", DepartmentID: 1})
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			switch {
			case len(files) == 1 && note == "" && files[0].Data == nil:
				got = files[0].Ref
			case note != "":
				got = strings.TrimPrefix(note[strings.LastIndexByte(note, '.')+1:], "recording_")
			}
			if got != want {
				t.Errorf("%s: %q, want %q", id, got, want)
			}
		}
	})
}

// The check holds a mail with a recording to a record step's variable and
// to one address typed into the step.
func TestAMailWithARecordingGoesToATypedAddress(t *testing.T) {
	for _, tc := range []struct {
		to, recording string
		want          []string
	}{
		{"office@fernhill.example", "message", nil},
		{"{{caller.number}}@fernhill.example", "message", []string{FindMailRecipient}},
		{"{{other}}", "message", []string{FindMailRecipient}},
		{"office@fernhill.example, me@fernhill.example", "message", []string{FindMailRecipient}},
		{"office@fernhill.example", "other", []string{FindMailRecording}},
		{"{{other}}", "", nil},
	} {
		d := newFlow().variable("message", "string", "").variable("other", "string", "").node("start", TypeStart, StartConfig{}).
			node("rec", TypeRecord, RecordConfig{Variable: "message", MaxSeconds: 60, SilenceSeconds: 5}).
			node("mail", TypeEmail, EmailConfig{To: tc.to, Subject: "Message", Body: "x", Recording: tc.recording}).
			node("bye", TypeDisconnect, bye()).edge("start", "next", "rec").edge("rec", "recorded", "mail").edge("rec", "empty", "bye").
			edge("mail", "sent", "bye").edge("mail", "failed", "bye").Document
		_, fs := Check(d, Env{})
		var got []string
		for _, f := range fs {
			if f.Severity == SeverityError {
				got = append(got, f.Code)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("to %q with %q: %v, want %v", tc.to, tc.recording, got, tc.want)
		}
	}
}
