package live

import (
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
)

// The types of the messages of parking, conference rooms and hot desking.
// Each says that something changed; the pages load the details from their
// routes, which check the permissions of the record.
const (
	TypeParking              = "parking.changed"
	TypeConference           = "conference.changed"
	TypeHotDesk              = "hotdesk.changed"
	TypeAppEnrolmentRedeemed = "app_enrolment.redeemed"
	// TypeEmergencyChanged says that the server's emergency numbers changed
	// (its country): the apps read GET /api/emergency/numbers again (#1362).
	TypeEmergencyChanged = "emergency.changed"
)

// ParkSlot is a parking slot after a call was parked on it or left it.
type ParkSlot struct {
	ID           string `json:"id"`
	DepartmentID string `json:"department_id"`
	Number       string `json:"number"`
	// Calls is how many calls wait on the slot now.
	Calls int `json:"calls"`
}

// ConferenceRoom is a conference room after someone joined or left,
// started or stopped talking, or a moderator changed it.
type ConferenceRoom struct {
	ID           string `json:"id"`
	DepartmentID string `json:"department_id"`
	Participants int    `json:"participants"`
	Locked       bool   `json:"locked"`
	// Talking holds the call ids of who speaks now.
	Talking []string `json:"talking"`
}

// HotDesk is a shared desk phone after a login or logout.
type HotDesk struct {
	DeviceID     string `json:"device_id"`
	DepartmentID string `json:"department_id"`
	// ExtensionID is who is logged in now, "" after a logout.
	ExtensionID string `json:"extension_id"`
	// By is phone, api, automatic or roaming.
	By string `json:"by"`
}

// AppEnrolment is a one-time phone app setup link after the app redeemed it.
// It carries no secret or token.
type AppEnrolment struct {
	SessionID string `json:"session_id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
}

// PublishParking puts a slot's change on the bus for the console's
// sockets: people with parking.view in the slot's department get it.
func PublishParking(bus *events.Bus, slot ParkSlot) {
	publish(bus, &Message{Type: TypeParking, Parking: &slot,
		Audience: Audience{Permission: "parking.view", Department: parseID(slot.DepartmentID)}})
}

// PublishConference puts a room's change on the bus: people with
// conference.view in the room's department get it, and the people of
// the room's moderator extensions, who control the room without that
// permission.
func PublishConference(bus *events.Bus, room ConferenceRoom, moderators []string) {
	if room.Talking == nil {
		room.Talking = []string{}
	}
	publish(bus, &Message{Type: TypeConference, Conference: &room,
		Audience: Audience{Permission: "conference.view", Department: parseID(room.DepartmentID), Extensions: moderators}})
}

// PublishHotDesk puts a login or logout on the bus: people with
// device.view in the phone's department get it, and the person logged in.
func PublishHotDesk(bus *events.Bus, desk HotDesk) {
	var exts []string
	if desk.ExtensionID != "" {
		exts = []string{desk.ExtensionID}
	}
	publish(bus, &Message{Type: TypeHotDesk, HotDesk: &desk,
		Audience: Audience{Permission: "device.view", Department: parseID(desk.DepartmentID), Extensions: exts}})
}

// PublishAppEnrolmentRedeemed tells only the account's own open sockets
// that its pending app setup code was redeemed.
func PublishAppEnrolmentRedeemed(bus *events.Bus, accountID int64, enrolment AppEnrolment) {
	if accountID <= 0 {
		return
	}
	publish(bus, &Message{Type: TypeAppEnrolmentRedeemed, Enrolment: &enrolment,
		Audience: Audience{Accounts: []int64{accountID}, OwnOnly: true}})
}

func publish(bus *events.Bus, m *Message) {
	if bus == nil {
		return
	}
	m.At = httpx.TimeOf(time.Now())
	bus.Publish(events.Event{Type: BusType, Payload: m})
}
