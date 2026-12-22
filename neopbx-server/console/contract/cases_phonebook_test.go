//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// The phonebooks: each role's turn adds an entry to its own book and one
// to the company book (refused below phonebook.edit), lists, searches,
// looks a number up, changes and deletes, then imports a CSV file and
// exports the book. Numbers are of the range made up for examples.
func init() {
	csv := []byte("FirstName;LastName;Company;Mobile;Business\nLena;Vogt;;030 23125511;\n;;Fernhill Supplies;;030 23125210\nBen;Kohl;;not a number;\n")
	contract.Group("phonebook",
		contract.Case{Name: "list", Path: "/api/phonebook", Query: url.Values{"limit": {"10"}}},
		contract.Case{
			Name: "add-own", Method: "POST", Path: "/api/phonebook",
			Body: map[string]any{"scope": "personal", "first_name": "Lena", "last_name": "Vogt",
				"numbers": []any{map[string]any{"kind": "mobile", "number": "030 23125501"}}},
			Capture: map[string]string{"own": "data.id"},
		},
		contract.Case{
			Name: "add-company", Method: "POST", Path: "/api/phonebook",
			Body: map[string]any{"scope": "company", "company": "Fernhill Facilities",
				"numbers": []any{map[string]any{"kind": "work", "number": "030 23125201"}}},
			Capture: map[string]string{"company": "data.id"},
		},
		contract.Case{
			Name: "add-without-number", Method: "POST", Path: "/api/phonebook",
			Body: map[string]any{"scope": "personal", "first_name": "Nobody"}, BadBody: "numbers are required",
			Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "add-bad-number", Method: "POST", Path: "/api/phonebook",
			Body:  map[string]any{"scope": "personal", "first_name": "Nobody", "numbers": []any{map[string]any{"kind": "work", "number": "hello"}}},
			Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "search", Path: "/api/phonebook", Query: url.Values{"search": {"030 231252"}}},
		contract.Case{Name: "lookup", Path: "/api/phonebook/lookup", Query: url.Values{"number": {"+493023125501"}}},
		contract.Case{Name: "lookup-unknown", Path: "/api/phonebook/lookup", Query: url.Values{"number": {"030 23125990"}}, Roles: contract.Roles("receptionist")},
		// The settings are the server's (#401); the group leaves them as they were
		contract.Case{Name: "settings", Path: "/api/phonebook/settings"},
		contract.Case{Name: "settings-change", Method: "PATCH", Path: "/api/phonebook/settings", Body: map[string]any{"match_digits": 8, "sort": "company"}},
		contract.Case{Name: "settings-bad-digits", Method: "PATCH", Path: "/api/phonebook/settings", Body: map[string]any{"match_digits": 3}, Roles: contract.Roles("owner")},
		contract.Case{Name: "settings-back", Method: "PATCH", Path: "/api/phonebook/settings", Body: map[string]any{"match_digits": 0, "sort": "last_name"}},
		contract.Case{Name: "read", Path: "/api/phonebook/{own}"},
		contract.Case{Name: "update", Method: "PATCH", Path: "/api/phonebook/{own}", Body: map[string]any{"company": "Vogt Consulting"}},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/phonebook/{own}"},
		contract.Case{Name: "delete-company", Method: "DELETE", Path: "/api/phonebook/{company}"},
		contract.Case{
			Name: "add-to-delete", Method: "POST", Path: "/api/phonebook",
			Body: map[string]any{"scope": "personal", "first_name": "Ben", "last_name": "Kohl",
				"numbers": []any{map[string]any{"kind": "work", "number": "030 23125503"}}},
			Capture: map[string]string{"several": "data.id"},
		},
		contract.Case{Name: "delete-several", Method: "POST", Path: "/api/phonebook/delete", Body: map[string]any{"ids": []any{"{several}"}}},
		contract.Case{Name: "delete-none", Method: "POST", Path: "/api/phonebook/delete", Body: map[string]any{"ids": []any{}}, Roles: contract.Roles("owner")},
		contract.Case{
			Name: "import", Method: "POST", Path: "/api/phonebook/import",
			Multipart: []contract.Part{{Field: "file", FileName: "contacts.csv", ContentType: "text/csv", Content: csv}},
		},
		// The file name holds the day of the export
		contract.Case{Name: "export", Path: "/api/phonebook/export", Query: url.Values{"format": {"vcard"}},
			VolatileHeaders: []string{"Content-Disposition"}},
		contract.Case{Name: "export-bad-format", Path: "/api/phonebook/export", Query: url.Values{"format": {"pdf"}}, Roles: contract.Roles("owner")},
	)
}
