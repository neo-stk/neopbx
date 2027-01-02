//go:build contract

package contract_test

import (
	"github.com/neo-stk/neopbx/neopbx-server/console/contract"
)

// Music on hold: each role's turn lists the seeded classes, makes a class,
// uploads a file into it, listens to it, reorders and removes it, changes
// the class's order of play and deletes it. The first department by name
// (Accounting) plays the default; the turn gives it the new class and then
// the default back.
func init() {
	file := []contract.Part{
		{Field: "title", Content: []byte("Contract theme")},
		{Field: "file", FileName: "contract-theme.wav", ContentType: "audio/wav", Content: speech()},
	}
	owner := contract.Roles("owner")
	contract.Group("music",
		contract.Case{Name: "classes", Path: "/api/music/classes"},
		contract.Case{
			Name: "departments", Path: "/api/music/departments",
			Capture: map[string]string{"department": "data.items[0].department_id"},
		},
		contract.Case{Name: "seeded", Path: "/api/music/classes/fernhill-lobby"},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/music/classes",
			Body: map[string]any{"name": "contract-hold", "sort": "alpha"},
		},
		contract.Case{
			Name: "create-taken", Method: "POST", Path: "/api/music/classes", Roles: owner,
			Body: map[string]any{"name": "fernhill-lobby", "sort": "alpha"},
		},
		contract.Case{
			Name: "create-pack-name", Method: "POST", Path: "/api/music/classes", Roles: owner,
			Body: map[string]any{"name": "default", "sort": "random"},
		},
		contract.Case{
			Name: "upload", Method: "POST", Path: "/api/music/classes/contract-hold/files", Multipart: file,
			Capture: map[string]string{"file": "data.id"},
		},
		contract.Case{
			Name: "upload-not-audio", Method: "POST", Path: "/api/music/classes/contract-hold/files", Roles: owner,
			Multipart: []contract.Part{{Field: "file", FileName: "notes.txt", ContentType: "text/plain", Content: []byte("not music")}},
		},
		contract.Case{Name: "read", Path: "/api/music/classes/contract-hold"},
		contract.Case{Name: "listen", Path: "/api/music/classes/contract-hold/files/{file}/audio"},
		contract.Case{
			Name: "order", Method: "PUT", Path: "/api/music/classes/contract-hold/order",
			Body: map[string]any{"file_ids": []string{"{file}"}},
		},
		contract.Case{
			Name: "order-wrong", Method: "PUT", Path: "/api/music/classes/contract-hold/order", Roles: owner,
			Body: map[string]any{"file_ids": []string{"999999999"}},
		},
		contract.Case{Name: "sort", Method: "PATCH", Path: "/api/music/classes/contract-hold", Body: map[string]any{"sort": "random"}},
		contract.Case{Name: "department", Method: "PUT", Path: "/api/music/departments/{department}", Body: map[string]any{"class": "contract-hold"}},
		contract.Case{Name: "delete-in-use", Method: "DELETE", Path: "/api/music/classes/contract-hold", Roles: owner},
		contract.Case{
			Name: "department-back", Method: "PUT", Path: "/api/music/departments/{department}", As: "owner",
			Body: map[string]any{"class": ""},
		},
		contract.Case{
			Name: "department-unknown-class", Method: "PUT", Path: "/api/music/departments/{department}", Roles: owner,
			Body: map[string]any{"class": "nothing-here"},
		},
		contract.Case{Name: "remove-file", Method: "DELETE", Path: "/api/music/classes/contract-hold/files/{file}"},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/music/classes/contract-hold"},
		contract.Case{Name: "read-deleted", Path: "/api/music/classes/contract-hold", Roles: owner},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/music/classes/contract-hold", As: "owner"},
	)
}
