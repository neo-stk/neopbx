package live

import "github.com/neodeskapp/neopbx/neopbx-server/events"

// MeetingKnock is a meeting where people wait to be let in, the first few of
// them and how many they are; with nobody waiting the notice about it goes.
type MeetingKnock struct {
	MeetingID string           `json:"meeting_id"`
	Kind      string           `json:"kind"`
	Title     string           `json:"title"`
	Link      string           `json:"link"`
	Waiting   []MeetingKnocker `json:"waiting"`
	Count     int              `json:"count"`
}

// MeetingKnocker is one who waits.
type MeetingKnocker struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Via  string `json:"via"`
}

// PublishKnock tells the meeting's organiser alone.
func PublishKnock(bus *events.Bus, accountID int64, k MeetingKnock) {
	publish(bus, &Message{Type: TypeMeetingKnock, Knock: &k, Audience: Audience{Accounts: []int64{accountID}}})
}
