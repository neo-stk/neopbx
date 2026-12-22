//go:build contract

package contract_test

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Announcements: each role's turn adds one, gives it recordings, listens,
// plays it in a menu, which keeps it from being deleted, and takes it all
// away again. The places a forward can go to are read for the own extension.
func init() {
	file := []contract.Part{{Field: "file", FileName: "inventur.wav", ContentType: "audio/wav", Content: speech()}}
	contract.Group("announcements",
		contract.Case{Name: "list", Path: "/api/announcements"},
		contract.Case{
			Name: "create-without-name", Method: "POST", Path: "/api/announcements",
			Body: map[string]any{"name": " "}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/announcements",
			Body: map[string]any{"name": "Stocktaking"}, Capture: map[string]string{"announcement": "data.id", "key": "data.key"},
		},
		contract.Case{Name: "create-taken", Method: "POST", Path: "/api/announcements", Body: map[string]any{"name": "stocktaking"}, Roles: contract.Roles("owner")},
		contract.Case{Name: "rename", Method: "PATCH", Path: "/api/announcements/{announcement}", Body: map[string]any{"name": "Closed for stocktaking"}},
		contract.Case{Name: "upload", Method: "PUT", Path: "/api/announcements/{announcement}/recordings/default", Multipart: file},
		contract.Case{Name: "upload-german", Method: "PUT", Path: "/api/announcements/{announcement}/recordings/de", Multipart: file},
		contract.Case{Name: "upload-unknown-language", Method: "PUT", Path: "/api/announcements/{announcement}/recordings/German", Multipart: file, Roles: contract.Roles("owner")},
		contract.Case{Name: "listen", Path: "/api/announcements/{announcement}/recordings/de"},
		contract.Case{
			Name: "menu", Method: "POST", Path: "/api/ivr-menus", Roles: contract.Roles("owner"), Capture: map[string]string{"menu": "data.id"},
			Body: map[string]any{"number": "588", "name": "Stocktaking", "greetings": []any{map[string]any{"language": "", "prompt": "{key}"}},
				"options": []any{map[string]any{"key": "1", "action": "dial_by_name", "prompt": "ivr.option_directory"}}},
		},
		contract.Case{Name: "read", Path: "/api/announcements/{announcement}"},
		contract.Case{Name: "delete-in-use", Method: "DELETE", Path: "/api/announcements/{announcement}", Roles: contract.Roles("owner")},
		contract.Case{Name: "menu-delete", Method: "DELETE", Path: "/api/ivr-menus/{menu}", Roles: contract.Roles("owner")},
		contract.Case{Name: "remove-recording", Method: "DELETE", Path: "/api/announcements/{announcement}/recordings/de"},
		contract.Case{Name: "remove-recording-again", Method: "DELETE", Path: "/api/announcements/{announcement}/recordings/de", Roles: contract.Roles("owner")},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/announcements/{announcement}"},
		contract.Case{Name: "read-deleted", Path: "/api/announcements/{announcement}", Roles: contract.Roles("owner")},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/announcements/{announcement}", As: "owner"},
	)
}
