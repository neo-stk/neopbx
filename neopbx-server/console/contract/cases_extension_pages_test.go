//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// What the console's extension pages read on top of core calling: the
// list's filters, a bulk request checked without making anything, the
// registration state of devices, a department's number space and the DIDs
// of one extension. Nothing here changes the server.
const extensionsCSV = "Number,FirstName,LastName,EmailAddress,DID,Disabled,MAC\r\n" +
	"260,Meeting,room,nobody@fernhill-it.example,,1,000b82000001\r\n200,Taken,Row,,,,\r\n"

func init() {
	owner := contract.Role("owner")
	contract.Group("extension-pages",
		contract.Case{
			Name: "seed-extension", Path: "/api/extensions", Query: url.Values{"q": {"200"}}, As: owner,
			Capture: map[string]string{"ext200": "data.items[0].id", "account200": "data.items[0].account_id"},
		},
		contract.Case{Name: "extensions-without-account", Path: "/api/extensions", Query: url.Values{"linked": {"false"}, "limit": {"3"}}},
		contract.Case{Name: "extensions-switched-off", Path: "/api/extensions", Query: url.Values{"enabled": {"false"}, "limit": {"3"}}},
		contract.Case{Name: "extension-of-account", Path: "/api/extensions", Query: url.Values{"account_id": {"{account200}"}}},
		contract.Case{Name: "extensions-bad-filter", Path: "/api/extensions", Query: url.Values{"linked": {"perhaps"}}, Roles: contract.Roles("owner")},
		contract.Case{
			Name: "bulk-check", Method: "POST", Path: "/api/extensions/bulk/check",
			Body: map[string]any{"items": []any{
				map[string]any{"number": "260", "name": "Meeting room"},
				map[string]any{"number": "260", "name": "Twin"},
				map[string]any{"number": "200", "name": "Taken"},
				map[string]any{"number": "112", "name": "Emergency"},
			}},
		},
		// A CSV in 3CX's layout (#332) and a change of several extensions
		// (#330), each refused whole first
		contract.Case{
			Name: "import-refused", Method: "POST", Path: "/api/extensions/import",
			Multipart: []contract.Part{{Field: "file", FileName: "users.csv", ContentType: "text/csv", Content: []byte(extensionsCSV)}},
		},
		contract.Case{
			Name: "import-no-csv", Method: "POST", Path: "/api/extensions/import", Roles: contract.Roles("owner"),
			Multipart: []contract.Part{{Field: "file", FileName: "users.csv", ContentType: "text/csv", Content: []byte("Number")}},
		},
		contract.Case{
			Name: "import-good-rows", Method: "POST", Path: "/api/extensions/import", Query: url.Values{"good_rows": {"true"}},
			Multipart: []contract.Part{{Field: "file", FileName: "users.csv", ContentType: "text/csv", Content: []byte(extensionsCSV)}},
			Capture:   map[string]string{"imported": "data.rows[0].id"},
		},
		contract.Case{
			Name: "bulk-update-unknown", Method: "POST", Path: "/api/extensions/bulk/update",
			Body: map[string]any{"ids": []string{"{imported}", "999999999"}, "enabled": false},
		},
		contract.Case{
			Name: "bulk-update-check", Method: "POST", Path: "/api/extensions/bulk/update",
			Body: map[string]any{"ids": []string{"{imported}"}, "ring_seconds": 900, "check": true},
		},
		contract.Case{
			Name: "bulk-update", Method: "POST", Path: "/api/extensions/bulk/update",
			Body: map[string]any{"ids": []string{"{imported}"}, "outbound_calls": "national", "ring_seconds": 30},
		},
		contract.Case{
			Name: "bulk-update-forwarding", Method: "POST", Path: "/api/extensions/bulk/update",
			Body: map[string]any{"ids": []string{"{imported}"}, "forwarding": map[string]any{"status": "away",
				"forward": map[string]any{"busy": map[string]any{"internal": map[string]any{"kind": "busy", "id": ""}}}},
				"greeting": map[string]any{"kind": "unavailable", "from_extension_id": ""}},
		},
		contract.Case{
			Name: "bulk-update-greeting-unknown", Method: "POST", Path: "/api/extensions/bulk/update", Roles: contract.Roles("owner"),
			Body: map[string]any{"ids": []string{"{imported}"}, "greeting": map[string]any{"kind": "unavailable", "from_extension_id": "999999999"}},
		},
		contract.Case{
			Name: "bulk-update-nothing", Method: "POST", Path: "/api/extensions/bulk/update", Roles: contract.Roles("owner"),
			Body: map[string]any{"ids": []string{"{imported}"}},
		},
		contract.Case{Name: "import-left", Method: "DELETE", Path: "/api/extensions/{imported}", As: owner},
		contract.Case{Name: "registrations", Path: "/api/devices/registrations", Query: url.Values{"extension_id": {"{ext200}"}}},
		contract.Case{Name: "space", Path: "/api/numbers/space"},
		contract.Case{Name: "numbers-search", Path: "/api/numbers", Query: url.Values{"q": {"20"}, "kind": {"extension"}}},
		contract.Case{
			Name: "dids-of-extension", Path: "/api/dids",
			Query: url.Values{"destination_kind": {"extension"}, "destination_id": {"{ext200}"}},
		},
	)
}
