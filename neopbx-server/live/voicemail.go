package live

import "github.com/neodeskapp/neopbx/neopbx-server/events"

// Voicemail is a change of a voicemail box or one of its messages.
type Voicemail struct {
	BoxID            string `json:"box_id"`
	DepartmentID     string `json:"department_id"`
	MessageID        string `json:"message_id,omitempty"`
	NewMessages      int    `json:"new_messages"`
	TotalMessages    int    `json:"total_messages"`
	Heard            *bool  `json:"heard,omitempty"`
	TranscriptStatus string `json:"transcript_status,omitempty"`
	// Deleted is set on voicemail.box_updated when the box was deleted.
	Deleted bool `json:"deleted,omitempty"`
}

// PublishVoicemail puts a voicemail event on the bus. It reaches everyone
// who may open the box over HTTP: the box's owner and shared-box member
// extensions, and accounts holding voicemail.view or voicemail.edit in
// the box's department.
func PublishVoicemail(bus *events.Bus, typ string, v Voicemail, extensions []string, owner int64) {
	var accounts []int64
	if owner != 0 {
		accounts = []int64{owner}
	}
	publish(bus, &Message{
		Type:      typ,
		Voicemail: &v,
		Audience: Audience{
			Permission:  "voicemail.view",
			Permissions: []string{"voicemail.edit"},
			Department:  parseID(v.DepartmentID),
			Extensions:  extensions,
			Accounts:    accounts,
		},
	})
}
