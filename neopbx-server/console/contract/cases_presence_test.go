//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// keysRevision is made of the keys with the ids of their extensions.
var keysRevision = []string{"?data.revision"}

// BLF and presence. The seed gives the reception's desk phone (202) its
// keys and leaves every department published, so every role sees every
// extension's presence; the stack runs without Asterisk, so every line is
// offline. The cases read presence, a device's keys and the extensions
// they may show, set the reception phone's keys to what the seed gave it,
// and read and set Fernhill IT's presence rules to their defaults, so the
// server stays as the seed left it.
func init() {
	owner := contract.Role("owner")
	ext := func(name, number string) contract.Case {
		return contract.Case{
			Name: "seed-" + name, Path: "/api/extensions", Query: url.Values{"q": {number}}, As: owner,
			Capture: map[string]string{name: "data.items[0].id", "dep" + name: "data.items[0].department_id"},
		}
	}
	keys := func() []any {
		blf := func(ext, label string) map[string]any {
			return map[string]any{"kind": "blf", "extension_id": "{" + ext + "}", "label": label}
		}
		return []any{
			map[string]any{"kind": "line"},
			blf("ext200", "Clara"), blf("ext201", "Jonas"), blf("ext203", ""), blf("ext300", "Support"),
			map[string]any{"kind": "speed_dial", "value": "+493023125000", "label": "Main number"},
			map[string]any{"kind": "speed_dial", "value": "*20*", "label": "Pick up"},
			map[string]any{"kind": "intercom", "extension_id": "{ext200}", "label": "Call Clara"},
			map[string]any{"kind": "status", "value": "dnd", "label": "Do not disturb"},
			map[string]any{"kind": "none"},
			map[string]any{"kind": "voicemail"},
		}
	}
	contract.Group("presence",
		ext("ext200", "200"), ext("ext201", "201"), ext("ext202", "202"), ext("ext203", "203"), ext("ext300", "300"),
		contract.Case{
			Name: "seed-device", Path: "/api/devices", Query: url.Values{"extension_id": {"{ext202}"}}, As: owner,
			Capture: map[string]string{"dev202": "data.items[0].id"},
		},
		contract.Case{Name: "list", Path: "/api/presence", Query: url.Values{"limit": {"3"}}},
		contract.Case{Name: "list-search", Path: "/api/presence", Query: url.Values{"search": {"lea"}}},
		contract.Case{Name: "one", Path: "/api/presence/{ext202}"},
		contract.Case{Name: "one-missing", Path: "/api/presence/999999999", Roles: contract.Roles("owner")},
		contract.Case{Name: "favourites", Path: "/api/me/favourites"},
		contract.Case{
			Name: "favourites-set", Method: "PUT", Path: "/api/me/favourites", Roles: contract.Roles("user"),
			Body: map[string]any{"items": []any{map[string]any{"extension_id": "{ext200}", "label": "Clara"}}},
		},
		contract.Case{
			Name: "favourites-clear", Method: "PUT", Path: "/api/me/favourites", Roles: contract.Roles("user"),
			Body: map[string]any{"items": []any{}},
		},
		contract.Case{Name: "keys", Path: "/api/devices/{dev202}/keys", Volatile: keysRevision},
		contract.Case{Name: "key-targets", Path: "/api/devices/{dev202}/keys/targets", Query: url.Values{"limit": {"3"}}},
		contract.Case{
			Name: "keys-set", Method: "PUT", Path: "/api/devices/{dev202}/keys", Volatile: keysRevision,
			Body: map[string]any{"keys": keys()},
		},
		contract.Case{
			Name: "keys-bad-kind", Method: "PUT", Path: "/api/devices/{dev202}/keys", Roles: contract.Roles("owner"),
			Body: map[string]any{"keys": []any{map[string]any{"kind": "door"}}},
		},
		contract.Case{
			Name: "keys-bad-value", Method: "PUT", Path: "/api/devices/{dev202}/keys", Roles: contract.Roles("owner"),
			Body: map[string]any{"keys": []any{map[string]any{"kind": "speed_dial", "value": "call me"}}},
		},
		contract.Case{Name: "rules", Path: "/api/departments/{depext202}/presence"},
		contract.Case{
			Name: "rules-set", Method: "PATCH", Path: "/api/departments/{depext202}/presence",
			Body: map[string]any{"pickup": "department"},
		},
		contract.Case{
			Name: "rules-bad", Method: "PATCH", Path: "/api/departments/{depext202}/presence", Roles: contract.Roles("owner"),
			Body: map[string]any{"pickup": "anyone"},
		},
		contract.Case{Name: "keys-restore", Method: "PUT", Path: "/api/devices/{dev202}/keys", As: owner, Volatile: keysRevision, Body: map[string]any{"keys": keys()}},
	)
}
