//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// People: the accounts with their extension and reach, as the People page
// reads them. Each role lists what its scope reaches and reads one person
// it found; a role without account.view shows its refusal. Add a person
// (POST /api/people) is refused whole for a number that is taken, and the
// owner adds one person with an extension and removes it again.
func init() {
	contract.Group("people",
		contract.Case{Name: "list", Path: "/api/people", Query: url.Values{"limit": {"3"}}},
		contract.Case{Name: "list-bad-sort", Path: "/api/people", Query: url.Values{"sort": {"phone"}}, Roles: contract.Roles("owner")},
		contract.Case{
			Name: "list-filtered", Path: "/api/people", Query: url.Values{"q": {"schulz"}},
			Capture: map[string]string{"person": "data.items[0].user.id"},
		},
		contract.Case{Name: "list-no-device", Path: "/api/people", Query: url.Values{"reach": {"no_device"}, "limit": {"3"}}},
		contract.Case{Name: "list-bad-reach", Path: "/api/people", Query: url.Values{"reach": {"lost"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "read", Path: "/api/people/{person}"},
		contract.Case{Name: "read-missing", Path: "/api/people/999999999", Roles: contract.Roles("owner")},
		contract.Case{
			Name: "add-taken-number", Method: "POST", Path: "/api/people",
			Body: map[string]any{"username": "contract.taken", "first_name": "Tara", "send_mail": false,
				"extension": map[string]any{"number": "200"}},
		},
		contract.Case{
			Name: "add-free-number", Path: "/api/numbers/free", Query: url.Values{"count": {"1"}}, Roles: contract.Roles("owner"),
			Capture: map[string]string{"free": "data.numbers[0]"},
		},
		contract.Case{
			Name: "add", Method: "POST", Path: "/api/people", Roles: contract.Roles("owner"),
			Body: map[string]any{"username": "contract.person", "first_name": "Pia", "last_name": "Contract", "send_mail": false,
				"extension": map[string]any{"number": "{free}", "voicemail": false}},
			Capture: map[string]string{"added": "data.user.id", "added_extension": "data.extension.id"},
			// The ids of the extension and the box may equal another captured id on one database and not on another
			Volatile: []string{"data.extension.id", "data.voicemail_box_id"},
		},
		contract.Case{Name: "add-remove-extension", Method: "DELETE", Path: "/api/extensions/{added_extension}", Roles: contract.Roles("owner")},
		contract.Case{Name: "add-remove-account", Method: "DELETE", Path: "/api/users/{added}", Roles: contract.Roles("owner")},
	)
}
