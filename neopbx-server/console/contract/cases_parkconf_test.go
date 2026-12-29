//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Parking, conference rooms and hot desking. The seed has the slots 770,
// 771 and 780, the rooms 850 to 852 and two shared desk phones of the
// extension 290, Mira (300) logged in at the first. The stack runs
// without Asterisk, so parking, retrieving and the moderator's actions
// answer asterisk_off. Every case leaves the server as the seed left it.
// A browser session needs a step-up to change the parking and hot desking
// settings, an API token with server.config none: the roles' sessions
// show the refusals (all but the owner, who may still hold a step-up of
// an earlier group), and the owner writes with a token it makes and
// revokes, so no step-up reaches the groups after these.
func init() {
	owner := contract.Role("owner")
	notOwner := contract.Roles("signed-out", "user", "receptionist", "group_admin", "manager", "system_admin")
	bearer := map[string]string{"Authorization": "Bearer {secret:features_token}"}
	token := contract.Case{
		Name: "settings-token", Method: "POST", Path: "/api/tokens", StepUp: true, Roles: contract.Roles("owner"),
		Body:          map[string]any{"name": "Call features script", "permissions": []string{"server.config"}},
		Capture:       map[string]string{"features_token_id": "data.item.id"},
		CaptureSecret: map[string]string{"features_token": "data.token"},
	}
	revoke := contract.Case{Name: "settings-token-revoke", Method: "DELETE", Path: "/api/tokens/{features_token_id}", Roles: contract.Roles("owner")}
	ext := func(name, number string) contract.Case {
		return contract.Case{
			Name: "seed-" + name, Path: "/api/extensions", Query: url.Values{"q": {number}}, As: owner,
			Capture: map[string]string{name: "data.items[0].id"},
		}
	}
	contract.Group("parking",
		contract.Case{Name: "seed-slot", Path: "/api/park-slots", As: owner, Capture: map[string]string{"slot": "data.items[0].id"}},
		ext("ext300", "300"),
		contract.Case{Name: "list", Path: "/api/park-slots", Query: url.Values{"limit": {"10"}}},
		contract.Case{Name: "show", Path: "/api/park-slots/{slot}"},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/park-slots",
			Body:    map[string]any{"number": "705", "name": "Spare slot", "timeout_seconds": 60, "capacity": 2},
			Capture: map[string]string{"made": "data.id"},
		},
		contract.Case{
			Name: "update", Method: "PATCH", Path: "/api/park-slots/{made}",
			Body: map[string]any{"name": "Spare slot by the stairs", "return_destination": map[string]any{"kind": "extension", "id": "{ext300}"}},
		},
		contract.Case{
			Name: "update-bad-timeout", Method: "PATCH", Path: "/api/park-slots/{made}", Roles: contract.Roles("owner"),
			Body: map[string]any{"timeout_seconds": 5},
		},
		// A class that does not exist would play the default class without a word (#2297)
		contract.Case{
			Name: "update-unknown-music", Method: "PATCH", Path: "/api/park-slots/{made}", Roles: contract.Roles("owner"),
			Body: map[string]any{"music_class": "jazz-night"},
		},
		contract.Case{
			Name: "create-number-taken", Method: "POST", Path: "/api/park-slots", Roles: contract.Roles("owner"),
			Body: map[string]any{"number": "300", "name": "Clash"},
		},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/park-slots/{made}"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/park-slots/{made}", As: owner},
		contract.Case{Name: "settings", Path: "/api/parking/settings"},
		contract.Case{
			Name: "settings-without-step-up", Method: "PATCH", Path: "/api/parking/settings", Roles: notOwner,
			Body: map[string]any{"park_code": "*00*", "retrieve_code": "*10*", "max_parked_calls": 0},
		},
		token,
		contract.Case{
			Name: "settings-set", Method: "PATCH", Path: "/api/parking/settings", Roles: contract.Roles("owner"),
			Body:    map[string]any{"park_code": "*00*", "retrieve_code": "*10*", "max_parked_calls": 0},
			Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-clash", Method: "PATCH", Path: "/api/parking/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"park_code": "*1"}, Headers: bearer, NoCookies: true,
		},
		// The conference rooms' settings take the same token: a revoked one
		// stays in the token list, which other groups record
		contract.Case{
			Name: "conference-settings-set", Method: "PATCH", Path: "/api/conference-rooms/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"max_participants": 200, "max_scheduled_calls_per_day": 100}, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "conference-settings-bad-size", Method: "PATCH", Path: "/api/conference-rooms/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"max_participants": 1}, Headers: bearer, NoCookies: true,
		},
		revoke,
		contract.Case{Name: "park", Method: "POST", Path: "/api/calls/c1/park", Body: map[string]any{"slot_id": "{slot}"}},
		contract.Case{Name: "retrieve", Method: "POST", Path: "/api/park-slots/{slot}/retrieve", Body: map[string]any{}},
		contract.Case{Name: "mine", Path: "/api/me/parked", Query: url.Values{"limit": {"10"}}},
	)

	contract.Group("conferences",
		contract.Case{Name: "seed-room", Path: "/api/conference-rooms", As: owner, Capture: map[string]string{"room": "data.items[0].id"}},
		ext("ext200", "200"),
		contract.Case{Name: "list", Path: "/api/conference-rooms", Query: url.Values{"limit": {"10"}}},
		contract.Case{Name: "mine", Path: "/api/me/conference-rooms", Query: url.Values{"limit": {"10"}}},
		contract.Case{Name: "show", Path: "/api/conference-rooms/{room}"},
		contract.Case{Name: "participants", Path: "/api/conference-rooms/{room}/participants"},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/conference-rooms",
			Body: map[string]any{"number": "805", "name": "Project review", "participant_pin": "582946",
				"moderator_extension_ids": []string{"{ext200}"}, "announce": "none", "max_participants": 10},
			Capture: map[string]string{"made": "data.id"},
		},
		contract.Case{
			Name: "update", Method: "PATCH", Path: "/api/conference-rooms/{made}",
			Body: map[string]any{"name": "Project review (monthly)", "participant_pin": "", "mute_on_join": true,
				"opens_at": "2026-12-08T09:00:00Z", "closes_at": "2026-12-08T10:00:00Z"},
		},
		contract.Case{
			Name: "update-simple-pin", Method: "PATCH", Path: "/api/conference-rooms/{made}", Roles: contract.Roles("owner"),
			Body: map[string]any{"moderator_pin": "1234"},
		},
		contract.Case{
			Name: "update-bad-schedule", Method: "PATCH", Path: "/api/conference-rooms/{made}", Roles: contract.Roles("owner"),
			Body: map[string]any{"closes_at": "2026-12-08T08:00:00Z"},
		},
		// Who the room calls when it opens, far ahead so that it calls nobody
		// while the cases run
		contract.Case{
			Name: "call-list", Method: "PATCH", Path: "/api/conference-rooms/{made}", Roles: contract.Roles("owner", "group_admin", "receptionist"),
			Body: map[string]any{"opens_at": "2099-01-12T09:00:00Z", "closes_at": "2099-01-12T10:00:00Z",
				"call_list": []map[string]any{{"extension_id": "{ext200}"}, {"number": "+493023125990", "name": "Dana", "role": "moderator"}}},
		},
		contract.Case{
			Name: "call-list-emergency", Method: "PATCH", Path: "/api/conference-rooms/{made}", Roles: contract.Roles("owner"),
			Body: map[string]any{"call_list": []map[string]any{{"number": "112"}}},
		},
		contract.Case{
			Name: "call-list-empty", Method: "PATCH", Path: "/api/conference-rooms/{made}", Roles: contract.Roles("owner"),
			Body: map[string]any{"call_list": []map[string]any{}},
		},
		contract.Case{Name: "invite", Method: "POST", Path: "/api/conference-rooms/{room}/participants", Body: map[string]any{"extension_id": "{ext200}"}},
		contract.Case{Name: "invite-number", Method: "POST", Path: "/api/conference-rooms/{room}/participants", Body: map[string]any{"number": "+493023125990", "name": "Dana"}},
		contract.Case{Name: "record", Method: "POST", Path: "/api/conference-rooms/{room}/recording", Body: map[string]any{"action": "start"}},
		contract.Case{Name: "mute-one", Method: "PATCH", Path: "/api/conference-rooms/{room}/participants/c1", Body: map[string]any{"muted": true}},
		contract.Case{Name: "remove", Method: "DELETE", Path: "/api/conference-rooms/{room}/participants/c1"},
		contract.Case{Name: "lock", Method: "POST", Path: "/api/conference-rooms/{room}/lock", Body: map[string]any{"locked": true}},
		contract.Case{Name: "mute-all", Method: "POST", Path: "/api/conference-rooms/{room}/mute", Body: map[string]any{"muted": true}},
		contract.Case{Name: "end", Method: "POST", Path: "/api/conference-rooms/{room}/end"},
		contract.Case{Name: "settings", Path: "/api/conference-rooms/settings"},
		contract.Case{
			Name: "settings-without-step-up", Method: "PATCH", Path: "/api/conference-rooms/settings", Roles: notOwner,
			Body: map[string]any{"max_participants": 200, "max_scheduled_calls_per_day": 100},
		},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/conference-rooms/{made}"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/conference-rooms/{made}", As: owner},
	)

	// Door stations. A browser session needs a step-up to change one, an
	// API token with door.edit does not. No call is up without
	// Asterisk, so opening a door and its picture answer 404.
	doorToken := token
	doorToken.Name, doorToken.Body = "token", map[string]any{"name": "Door script", "permissions": []string{"extension.view", "door.edit"}}
	doorRevoke := revoke
	doorRevoke.Name = "token-revoke"
	contract.Group("doors",
		ext("ext211", "211"),
		ext("ext212", "212"),
		ext("ext201", "201"),
		contract.Case{Name: "list", Path: "/api/doors", Query: url.Values{"limit": {"10"}}},
		contract.Case{Name: "show", Path: "/api/doors/{ext211}"},
		contract.Case{Name: "show-no-door", Path: "/api/doors/{ext212}", Roles: contract.Roles("owner")},
		contract.Case{
			Name: "save-without-step-up", Method: "PUT", Path: "/api/doors/{ext212}", Roles: notOwner,
			Body: map[string]any{"open_key": "5"},
		},
		contract.Case{Name: "remove-without-step-up", Method: "DELETE", Path: "/api/doors/{ext212}", Roles: notOwner},
		doorToken,
		contract.Case{
			Name: "save", Method: "PUT", Path: "/api/doors/{ext212}", Roles: contract.Roles("owner"), Headers: bearer, NoCookies: true,
			Body: map[string]any{"code": "99", "open_key": "5", "tones": "info", "people": []string{"{ext201}"}, "camera_url": "https://camera.example.com/snap.jpg"},
		},
		contract.Case{
			Name: "save-bad-code", Method: "PUT", Path: "/api/doors/{ext212}", Roles: contract.Roles("owner"), Headers: bearer, NoCookies: true,
			Body: map[string]any{"code": "open"},
		},
		contract.Case{
			Name: "save-person", Method: "PUT", Path: "/api/doors/{ext201}", Roles: contract.Roles("owner"), Headers: bearer, NoCookies: true,
			Body: map[string]any{"code": "99"},
		},
		contract.Case{
			Name: "camera-certificate-without-step-up", Method: "POST", Path: "/api/doors/{ext212}/camera-certificate", Roles: notOwner,
			Body: map[string]any{"camera_url": "https://camera.example.com/snap.jpg"},
		},
		contract.Case{
			Name: "camera-certificate-without-tls", Method: "POST", Path: "/api/doors/{ext212}/camera-certificate", Roles: contract.Roles("owner"), Headers: bearer, NoCookies: true,
			Body: map[string]any{"camera_url": "http://192.168.1.20/snap.jpg"},
		},
		contract.Case{Name: "remove", Method: "DELETE", Path: "/api/doors/{ext212}", Roles: contract.Roles("owner"), Headers: bearer, NoCookies: true},
		doorRevoke,
		contract.Case{Name: "open-no-call", Method: "POST", Path: "/api/calls/0123456789abcdef/door/open"},
		contract.Case{Name: "picture-no-call", Path: "/api/calls/0123456789abcdef/door/picture"},
	)

	contract.Group("hotdesk",
		contract.Case{Name: "seed-desk", Path: "/api/hotdesk/devices", As: owner, Capture: map[string]string{"desk": "data.items[0].device_id"}},
		ext("ext200", "200"),
		ext("ext300", "300"),
		contract.Case{Name: "list", Path: "/api/hotdesk/devices", Query: url.Values{"limit": {"10"}}},
		contract.Case{Name: "show", Path: "/api/hotdesk/devices/{desk}"},
		contract.Case{Name: "share", Method: "PUT", Path: "/api/hotdesk/devices/{desk}", Body: map[string]any{"logout_time": "18:00"}},
		contract.Case{
			Name: "share-idle-calls", Method: "PUT", Path: "/api/hotdesk/devices/{desk}", Roles: contract.Roles("owner"),
			Body: map[string]any{"idle_calls": "colleagues"}, BadBody: "a rule the server does not know",
		},
		contract.Case{Name: "logout", Method: "POST", Path: "/api/hotdesk/devices/{desk}/logout"},
		contract.Case{Name: "login", Method: "POST", Path: "/api/hotdesk/devices/{desk}/login", Body: map[string]any{"extension_id": "{ext300}"}},
		contract.Case{
			Name: "login-not-allowed", Method: "POST", Path: "/api/hotdesk/devices/{desk}/login", Roles: contract.Roles("owner"),
			Body: map[string]any{"extension_id": "{ext200}"},
		},
		contract.Case{Name: "login-restore", Method: "POST", Path: "/api/hotdesk/devices/{desk}/login", As: owner, Body: map[string]any{"extension_id": "{ext300}"}},
		contract.Case{Name: "settings", Path: "/api/hotdesk/settings"},
		contract.Case{
			Name: "settings-without-step-up", Method: "PATCH", Path: "/api/hotdesk/settings", Roles: notOwner,
			Body: map[string]any{"dial_code": "*77*"},
		},
		token,
		contract.Case{
			Name: "settings-set", Method: "PATCH", Path: "/api/hotdesk/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"dial_code": "*77*"}, Headers: bearer, NoCookies: true,
		},
		revoke,
		contract.Case{Name: "user", Path: "/api/extensions/{ext300}/hotdesk"},
		contract.Case{Name: "user-allow", Method: "PATCH", Path: "/api/extensions/{ext300}/hotdesk", Body: map[string]any{"allowed": true}},
		contract.Case{
			Name: "user-simple-pin", Method: "PATCH", Path: "/api/extensions/{ext300}/hotdesk", Roles: contract.Roles("owner"),
			Body: map[string]any{"pin": "0000"},
		},
		contract.Case{Name: "unshare-missing", Method: "DELETE", Path: "/api/hotdesk/devices/999999999", Roles: contract.Roles("owner")},
	)
}
