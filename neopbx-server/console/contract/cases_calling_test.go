//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Core calling. The seed gives Fernhill IT extensions, two sample trunks
// that are off, DIDs from +49 30 23125, rules and four calls. Each turn
// makes an extension with a device, a trunk with a DID and rules, reads
// them, and removes them again. The stack runs without Asterisk, so the
// call control answers that.
func init() {
	owner := contract.Role("owner")
	contract.Group("calling",
		// The seeded extension 200 of Clara Fernhill.
		contract.Case{
			Name: "seed-extension", Path: "/api/extensions", Query: url.Values{"q": {"200"}}, As: owner,
			Capture: map[string]string{"ext200": "data.items[0].id"},
		},
		contract.Case{Name: "extensions", Path: "/api/extensions", Query: url.Values{"limit": {"3"}}},
		contract.Case{Name: "numbers", Path: "/api/numbers", Query: url.Values{"limit": {"3"}}},
		contract.Case{Name: "numbers-free", Path: "/api/numbers/free", Query: url.Values{"count": {"3"}}},
		contract.Case{Name: "number-taken", Path: "/api/numbers/200"},
		contract.Case{
			Name: "extension-create", Method: "POST", Path: "/api/extensions",
			Body:    map[string]any{"number": "250", "name": "Contract desk", "outbound_calls": "national"},
			Capture: map[string]string{"ext": "data.id"},
		},
		contract.Case{
			Name: "extension-emergency-number", Method: "POST", Path: "/api/extensions",
			Body: map[string]any{"number": "112", "name": "Not allowed"}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "extension-bulk-twice", Method: "POST", Path: "/api/extensions/bulk", Roles: contract.Roles("owner"),
			Body: map[string]any{"items": []any{map[string]any{"number": "251", "name": "One"}, map[string]any{"number": "251", "name": "Two"}}},
		},
		contract.Case{Name: "extension-read", Path: "/api/extensions/{ext}"},
		contract.Case{
			Name: "extension-update", Method: "PATCH", Path: "/api/extensions/{ext}",
			Body: map[string]any{"name": "Contract desk 2", "outbound_caller_id": "+493023125001"},
		},
		// A new device hands out a SIP login: a browser session needs a
		// step-up (#372), an API token with device.edit does not. No step-up
		// here, so later groups do not lean on one: each role shows what
		// its session gets, and the owner's token makes the device the
		// cases after it read.
		contract.Case{
			Name: "device-create", Method: "POST", Path: "/api/devices",
			Body: map[string]any{"extension_id": "{ext}", "name": "Desk phone", "kind": "desk_phone"},
		},
		contract.Case{
			Name: "device-token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body: map[string]any{"name": "Calling script", "permissions": []string{"device.view", "device.edit"}},
			As:   owner, Capture: map[string]string{"device_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"device_token": "data.token"},
		},
		contract.Case{
			Name: "device-create-by-token", Method: "POST", Path: "/api/devices",
			Body: map[string]any{"extension_id": "{ext}", "name": "Desk phone", "kind": "desk_phone"},
			As:   owner, Headers: map[string]string{"Authorization": "Bearer {secret:device_token}"}, NoCookies: true,
			Capture:  map[string]string{"device": "data.id"},
			Volatile: []string{"data.sip_password"},
		},
		// New passwords for every device of several extensions (#331),
		// through the token, which needs no step-up: a session gets
		// step_up_required as for one device
		contract.Case{
			Name: "devices-new-passwords", Method: "POST", Path: "/api/devices/passwords",
			Body: map[string]any{"extension_ids": []string{"{ext}"}},
			As:   owner, Headers: map[string]string{"Authorization": "Bearer {secret:device_token}"}, NoCookies: true,
			Volatile: []string{"data.items[*].sip_password"},
		},
		contract.Case{
			Name: "devices-new-passwords-unknown", Method: "POST", Path: "/api/devices/passwords",
			Body: map[string]any{"extension_ids": []string{"{ext}", "999999999"}},
			As:   owner, Headers: map[string]string{"Authorization": "Bearer {secret:device_token}"}, NoCookies: true,
		},
		contract.Case{Name: "devices-new-passwords-step-up", Method: "POST", Path: "/api/devices/passwords",
			Body: map[string]any{"extension_ids": []string{"{ext}"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "device-token-revoke", Method: "DELETE", Path: "/api/tokens/{device_token_id}", As: owner},
		contract.Case{Name: "device-read", Path: "/api/devices/{device}"},
		contract.Case{Name: "devices", Path: "/api/devices", Query: url.Values{"extension_id": {"{ext}"}}},
		contract.Case{Name: "device-update", Method: "PATCH", Path: "/api/devices/{device}", Body: map[string]any{"name": "Front desk"}},
		contract.Case{Name: "device-reveal-without-step-up", Method: "POST", Path: "/api/devices/{device}/password/reveal"},
		contract.Case{
			Name: "device-new-password", Method: "POST", Path: "/api/devices/{device}/password",
			Volatile: []string{"data.sip_password"},
		},
		// The catalogue grows with every template: the page's items and
		// total are held against openapi.json only
		contract.Case{Name: "providers", Path: "/api/providers", Query: url.Values{"country": {"DE"}, "limit": {"2"}},
			Volatile: []string{"data.items", "data.total"}},
		contract.Case{Name: "provider", Path: "/api/providers/plusnet-ipfonie-extended"},
		contract.Case{Name: "provider-missing", Path: "/api/providers/no-such-template", Roles: contract.Roles("owner")},
		contract.Case{Name: "trunks", Path: "/api/trunks"},
		contract.Case{
			Name: "trunk-create", Method: "POST", Path: "/api/trunks",
			Body: map[string]any{"name": "Contract carrier", "template_id": "generic", "transport": "udp", "enabled": false,
				"main_number": "+493023125200", "numbers": []string{"+493023125200"},
				"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai"}},
			Capture: map[string]string{"trunk": "data.id"},
		},
		contract.Case{Name: "trunk-read", Path: "/api/trunks/{trunk}"},
		contract.Case{Name: "trunk-status", Path: "/api/trunks/{trunk}/status"},
		contract.Case{Name: "trunk-update", Method: "PATCH", Path: "/api/trunks/{trunk}", Body: map[string]any{"call_limit": 4}},
		contract.Case{
			Name: "trunk-departments", Method: "PUT", Path: "/api/trunks/{trunk}/departments",
			Body: map[string]any{"departments": []any{}},
		},
		contract.Case{
			Name: "trunk-from-template-without-login", Method: "POST", Path: "/api/trunks", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "Half a trunk", "template_id": "plusnet-ipfonie-extended"},
		},
		contract.Case{
			Name: "dids", Path: "/api/dids", Query: url.Values{"trunk_id": {"{trunk}"}},
			Capture: map[string]string{"did": "data.items[0].id"},
		},
		contract.Case{
			Name: "did-update", Method: "PATCH", Path: "/api/dids/{did}",
			Body: map[string]any{"destination": map[string]any{"kind": "extension", "id": "{ext}"}},
		},
		contract.Case{Name: "did-read", Path: "/api/dids/{did}"},
		contract.Case{
			Name: "did-create", Method: "POST", Path: "/api/dids",
			Body:    map[string]any{"number": "+493023125201", "trunk_id": "{trunk}", "name": "Second line"},
			Capture: map[string]string{"did2": "data.id"},
		},
		contract.Case{Name: "did2-delete", Method: "DELETE", Path: "/api/dids/{did2}"},
		contract.Case{Name: "did2-left", Method: "DELETE", Path: "/api/dids/{did2}", As: owner},
		contract.Case{
			Name: "inbound-rule-create", Method: "POST", Path: "/api/inbound-rules",
			Body:    map[string]any{"did_id": "{did}", "caller_pattern": "+4940*", "destination": map[string]any{"kind": "extension", "id": "{ext}"}},
			Capture: map[string]string{"inbound": "data.id"},
		},
		contract.Case{Name: "inbound-rules", Path: "/api/inbound-rules", Query: url.Values{"did_id": {"{did}"}}},
		contract.Case{Name: "inbound-rule-read", Path: "/api/inbound-rules/{inbound}"},
		contract.Case{Name: "inbound-rule-update", Method: "PATCH", Path: "/api/inbound-rules/{inbound}", Body: map[string]any{"position": 2}},
		contract.Case{Name: "inbound-rule-delete", Method: "DELETE", Path: "/api/inbound-rules/{inbound}"},
		contract.Case{
			Name: "outbound-rule-create", Method: "POST", Path: "/api/outbound-rules",
			Body:    map[string]any{"name": "Contract rule", "position": 50, "prefix": "0", "trunk_ids": []string{"{trunk}"}},
			Capture: map[string]string{"outbound": "data.id"},
		},
		contract.Case{Name: "outbound-rules", Path: "/api/outbound-rules"},
		contract.Case{Name: "outbound-rule-read", Path: "/api/outbound-rules/{outbound}"},
		contract.Case{Name: "outbound-rule-update", Method: "PATCH", Path: "/api/outbound-rules/{outbound}", Body: map[string]any{"min_length": 4, "shows": "main"}},
		contract.Case{Name: "outbound-rule-delete", Method: "DELETE", Path: "/api/outbound-rules/{outbound}"},
		contract.Case{
			Name: "dry-run", Method: "POST", Path: "/api/outbound-rules/dry-run",
			Body: map[string]any{"extension_id": "{ext200}", "number": "040 66969123"},
		},
		contract.Case{
			Name: "dry-run-anonymous", Method: "POST", Path: "/api/outbound-rules/dry-run", Roles: contract.Roles("owner"),
			Body: map[string]any{"extension_id": "{ext200}", "number": "#31#03023125999"},
		},
		contract.Case{
			Name: "dry-run-bridge", Method: "POST", Path: "/api/outbound-rules/dry-run", Roles: contract.Roles("owner"),
			Body: map[string]any{"extension_id": "{ext200}", "number": "95201"},
		},
		contract.Case{Name: "emergency", Path: "/api/emergency"},
		contract.Case{Name: "emergency-numbers", Path: "/api/emergency/numbers"},
		contract.Case{
			Name: "emergency-check", Method: "POST", Path: "/api/emergency/check",
			Body: map[string]any{"number": "0112##"},
		},
		contract.Case{
			Name: "emergency-set-without-caller-id", Method: "PUT", Path: "/api/emergency",
			Body: map[string]any{"caller_id": ""}, Roles: contract.Roles("system_admin"),
		},
		// The ring time per line (#2264): the default saved again, and a
		// time too short to put a call through refused
		contract.Case{
			Name: "emergency-ring-time", Method: "PUT", Path: "/api/emergency",
			Body: map[string]any{"ring_seconds": 30}, Roles: contract.Roles("system_admin"),
		},
		contract.Case{
			Name: "emergency-ring-time-out-of-range", Method: "PUT", Path: "/api/emergency",
			Body: map[string]any{"ring_seconds": 10}, Roles: contract.Roles("system_admin"),
		},
		contract.Case{Name: "emergency-department", Method: "PUT", Path: "/api/emergency/departments/999999999", Body: map[string]any{"caller_id": ""}},
		// Where phones are and who is told (#2696): an address that does not
		// check, one that does, and none again for the cases after
		contract.Case{Name: "emergency-places", Path: "/api/emergency/places"},
		contract.Case{
			Name: "emergency-place-invalid", Method: "PUT", Path: "/api/emergency/places/main", Roles: contract.Roles("system_admin"),
			Body: map[string]any{"location": map[string]any{"street": "Fifth Avenue", "city": "New York", "state": "NY", "postal_code": "1", "country": "US"}},
		},
		contract.Case{
			Name: "emergency-place", Method: "PUT", Path: "/api/emergency/places/main", Roles: contract.Roles("system_admin"),
			Body: map[string]any{"extension_ids": []string{"{ext200}"}, "addresses": []string{"front.desk@fernhill.example"},
				"location": map[string]any{"house_number": "350", "street": "Fifth Avenue", "city": "New York", "state": "NY", "postal_code": "10118", "country": "US", "floor": "3"}},
		},
		contract.Case{
			Name: "emergency-place-cleared", Method: "PUT", Path: "/api/emergency/places/main", Roles: contract.Roles("system_admin"),
			Body: map[string]any{"location": map[string]any{}, "extension_ids": []string{}, "addresses": []string{}},
		},
		contract.Case{
			Name: "emergency-phone-place", Method: "PUT", Path: "/api/emergency/phones/999999999", Roles: contract.Roles("system_admin"),
			Body: map[string]any{"location": map[string]any{"room": "7B"}},
		},
		contract.Case{
			Name: "emergency-dry-run", Method: "POST", Path: "/api/emergency/dry-run",
			Body: map[string]any{"extension_id": "{ext200}", "number": "0112"},
		},
		contract.Case{
			Name: "blocked-create", Method: "POST", Path: "/api/blocked-numbers",
			Body:    map[string]any{"pattern": "+494066969666", "direction": "outbound", "note": "Contract"},
			Capture: map[string]string{"blocked": "data.id"},
		},
		contract.Case{Name: "blocked", Path: "/api/blocked-numbers"},
		contract.Case{Name: "blocked-delete", Method: "DELETE", Path: "/api/blocked-numbers/{blocked}"},
		contract.Case{Name: "refused", Path: "/api/refused-ranges"},
		contract.Case{
			Name: "refused-taken", Method: "POST", Path: "/api/refused-ranges", Roles: contract.Roles("owner"),
			Body: map[string]any{"prefix": "+49900", "note": "Twice"},
		},
		contract.Case{Name: "settings", Path: "/api/calling/settings"},
		contract.Case{Name: "settings-update", Method: "PATCH", Path: "/api/calling/settings", Body: map[string]any{"journal_retention_days": 365}},
		contract.Case{Name: "settings-phones-outside-without-step-up", Method: "PATCH", Path: "/api/calling/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"phones_forward_outside": true}},
		contract.Case{Name: "settings-shorten-without-step-up", Method: "PATCH", Path: "/api/calling/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"journal_retention_days": 30}},
		contract.Case{Name: "refused-delete-missing", Method: "DELETE", Path: "/api/refused-ranges/999999999", Roles: contract.Roles("owner")},
		contract.Case{Name: "calls", Path: "/api/calls", Query: url.Values{"limit": {"2"}}},
		contract.Case{Name: "history", Path: "/api/me/history", Query: url.Values{"number": {"030 23125 417"}, "extension_id": {"3"}, "limit": {"5"}}},
		contract.Case{Name: "history-nobody", Path: "/api/me/history", Roles: contract.Roles("user")},
		contract.Case{Name: "missed-calls", Path: "/api/me/missed-calls"},
		contract.Case{Name: "missed-calls-seen", Method: "POST", Path: "/api/me/missed-calls/seen", Body: map[string]any{}},
		contract.Case{
			Name: "missed-calls-seen-missing-call", Method: "POST", Path: "/api/me/missed-calls/seen",
			Body: map[string]any{"call_id": "does-not-exist"}, Roles: contract.Roles("user"),
		},
		contract.Case{Name: "call", Path: "/api/calls/seed0001"},
		contract.Case{Name: "call-trace", Path: "/api/calls/seed0002/trace"},
		contract.Case{Name: "calls-live", Path: "/api/calls/live"},
		contract.Case{Name: "call-make", Method: "POST", Path: "/api/calls", Body: map[string]any{"extension_id": "{ext}", "number": "201"}},
		contract.Case{
			// A number the person may not show is refused before the PBX (#402)
			Name: "call-make-caller-id-not-allowed", Method: "POST", Path: "/api/calls",
			Body: map[string]any{"number": "+493023125999", "caller_id": "+493023125998"}, Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "call-hangup", Method: "POST", Path: "/api/calls/seed0001/hangup"},
		// The stack runs without Asterisk, so no call is live: call control
		// answers 404 for every call.
		contract.Case{Name: "call-hold", Method: "POST", Path: "/api/calls/seed0001/hold", Body: map[string]any{}},
		contract.Case{Name: "call-resume", Method: "POST", Path: "/api/calls/seed0001/resume", Body: map[string]any{"extension_id": "{ext}"}},
		contract.Case{Name: "call-transfer", Method: "POST", Path: "/api/calls/seed0001/transfer", Body: map[string]any{"number": "203"}},
		contract.Case{Name: "call-transfer-attended", Method: "POST", Path: "/api/calls/seed0001/transfer", Body: map[string]any{"call_id": "seed0002"}},
		contract.Case{Name: "call-merge", Method: "POST", Path: "/api/calls/seed0001/merge", Body: map[string]any{"call_id": "seed0002"}},
		contract.Case{Name: "call-add", Method: "POST", Path: "/api/calls/seed0001/add", Body: map[string]any{"number": "203"}},
		contract.Case{Name: "call-add-nothing", Method: "POST", Path: "/api/calls/seed0001/add", Body: map[string]any{}, BadBody: "no number"},
		contract.Case{Name: "call-add-cancel", Method: "POST", Path: "/api/calls/seed0001/add/cancel", Body: map[string]any{}},
		contract.Case{Name: "call-fax", Method: "POST", Path: "/api/calls/seed0001/fax", Body: map[string]any{}},
		contract.Case{Name: "call-handling", Path: "/api/calling/call-handling"},
		contract.Case{
			Name: "call-handling-bad-class", Method: "PATCH", Path: "/api/calling/call-handling", Roles: contract.Roles("owner"),
			Body: map[string]any{"music_on_hold_class": "Office Music"},
		},
		contract.Case{Name: "call-handling-update", Method: "PATCH", Path: "/api/calling/call-handling", Body: map[string]any{"transfer_ring_seconds": 20}},
		// Clean up: the turn's records go, whoever made them.
		contract.Case{Name: "did-delete", Method: "DELETE", Path: "/api/dids/{did}"},
		contract.Case{Name: "trunk-delete", Method: "DELETE", Path: "/api/trunks/{trunk}"},
		contract.Case{Name: "device-delete", Method: "DELETE", Path: "/api/devices/{device}"},
		contract.Case{Name: "extension-delete", Method: "DELETE", Path: "/api/extensions/{ext}"},
		contract.Case{Name: "outbound-left", Method: "DELETE", Path: "/api/outbound-rules/{outbound}", As: owner},
		contract.Case{Name: "blocked-left", Method: "DELETE", Path: "/api/blocked-numbers/{blocked}", As: owner},
		contract.Case{Name: "did-left", Method: "DELETE", Path: "/api/dids/{did}", As: owner},
		contract.Case{Name: "trunk-left", Method: "DELETE", Path: "/api/trunks/{trunk}", As: owner},
		contract.Case{Name: "extension-left", Method: "DELETE", Path: "/api/extensions/{ext}", As: owner},
	)
}
