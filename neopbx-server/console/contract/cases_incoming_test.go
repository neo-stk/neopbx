//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neo-stk/neopbx/neopbx-server/console/contract"
)

// What happens when someone calls each number (the console's Incoming
// calls page): the list, the seeded main number's path, and a preview
// with unsaved settings, which saves nothing. Whether the seeded office
// hours are open now depends on the clock, so that is not compared.
func init() {
	state := []string{"?data.items[*].schedule.state", "?data.schedule.state"}
	contract.Group("incoming",
		contract.Case{Name: "list", Path: "/api/incoming-paths", Query: url.Values{"limit": {"3"}}, Volatile: state},
		contract.Case{Name: "search", Path: "/api/incoming-paths", Query: url.Values{"q": {"23125100"}}, Volatile: state},
		contract.Case{Name: "bad-filter", Path: "/api/incoming-paths", Query: url.Values{"department_id": {"nothing"}}, Roles: contract.Roles("owner")},
		contract.Case{
			Name: "main-number", Path: "/api/dids", Query: url.Values{"q": {"23125000"}},
			Capture: map[string]string{"did": "data.items[0].id"},
		},
		contract.Case{Name: "read", Path: "/api/incoming-paths/{did}", Volatile: state},
		contract.Case{
			Name: "preview", Method: "POST", Path: "/api/incoming-paths/{did}/preview", Volatile: state,
			Body: map[string]any{"schedule_id": "", "destination": nil},
		},
		contract.Case{
			Name: "preview-unknown-menu", Method: "POST", Path: "/api/incoming-paths/{did}/preview", Roles: contract.Roles("owner"),
			Body: map[string]any{"menu": map[string]any{"id": "999999999"}},
		},
		contract.Case{Name: "missing", Path: "/api/incoming-paths/999999999", Roles: contract.Roles("owner")},
	)
}
