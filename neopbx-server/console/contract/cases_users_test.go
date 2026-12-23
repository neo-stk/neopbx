//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Accounts: each role's turn creates an account, reads and changes it
// through every route of /api/users/{id}, and deletes it. The account is
// made by each role itself, so a role that may not create one asks for an
// id nothing has and shows its refusals.
const peopleCSV = "username;first_name;last_name;role\r\nk.import;Karl;Import;user\r\nk.captain;Kira;Captain;captain\r\n"

func init() {
	contract.Group("users",
		contract.Case{Name: "list", Path: "/api/users", Query: url.Values{"limit": {"3"}}},
		contract.Case{Name: "list-filtered", Path: "/api/users", Query: url.Values{"q": {"schulz"}, "status": {"active"}}},
		contract.Case{Name: "list-second-page", Path: "/api/users", Query: url.Values{"limit": {"2"}, "offset": {"2"}}, Roles: contract.Roles("owner")},
		contract.Case{
			Name: "create-without-username", Method: "POST", Path: "/api/users",
			Body: map[string]any{"first_name": "Carla"}, BadBody: "username is required",
			Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/users",
			Body: map[string]any{
				"username": "c.weiss", "first_name": "Carla", "last_name": "Weiss",
				"email": "carla.weiss@fernhill.example", "role": "user",
			},
			Capture:       map[string]string{"user": "data.user.id"},
			CaptureSecret: map[string]string{"link": "data.password_link.url"},
		},
		contract.Case{
			Name: "create-taken", Method: "POST", Path: "/api/users",
			Body: map[string]any{"username": "c.weiss", "password": "a long enough phrase for carla"},
		},
		contract.Case{Name: "read", Path: "/api/users/{user}"},
		contract.Case{Name: "read-missing", Path: "/api/users/999999999", Roles: contract.Roles("owner")},
		contract.Case{
			Name: "update", Method: "PATCH", Path: "/api/users/{user}",
			Body: map[string]any{"first_name": "Carlotta", "time_zone": "Europe/Berlin", "clock": "24h"},
		},
		// A change made on a copy older than the last change is refused (#813)
		contract.Case{
			Name: "update-old-copy", Method: "PATCH", Path: "/api/users/{user}",
			Headers: map[string]string{"If-Match": `"2026-01-01T00:00:00.000Z"`},
			Body:    map[string]any{"last_name": "Weiß"},
		},
		// Several at once (#145): one that is not there refuses the lot
		// without saying which, one the role sees but may not change by name
		contract.Case{
			Name: "bulk-check", Method: "POST", Path: "/api/users/bulk/update",
			Body: map[string]any{"ids": []string{"{user}"}, "enabled": false, "check": true},
		},
		contract.Case{
			Name: "bulk-update-unknown", Method: "POST", Path: "/api/users/bulk/update",
			Body: map[string]any{"ids": []string{"{user}", "999999999"}, "enabled": false},
		},
		contract.Case{
			Name: "bulk-update", Method: "POST", Path: "/api/users/bulk/update",
			Body: map[string]any{"ids": []string{"{user}"}, "enabled": true},
		},
		contract.Case{
			Name: "import-check", Method: "POST", Path: "/api/users/import", Query: url.Values{"check": {"true"}},
			Multipart: []contract.Part{{Field: "file", FileName: "people.csv", ContentType: "text/csv", Content: []byte(peopleCSV)}},
		},
		contract.Case{
			Name: "import-refused", Method: "POST", Path: "/api/users/import",
			Multipart: []contract.Part{{Field: "file", FileName: "people.csv", ContentType: "text/csv", Content: []byte(peopleCSV)}},
		},
		contract.Case{
			Name: "import-good-rows", Method: "POST", Path: "/api/users/import", Query: url.Values{"good_rows": {"true"}, "send_mail": {"false"}},
			Multipart:     []contract.Part{{Field: "file", FileName: "people.csv", ContentType: "text/csv", Content: []byte(peopleCSV)}},
			Capture:       map[string]string{"imported": "data.rows[0].id"},
			CaptureSecret: map[string]string{"imported_link": "data.rows[0].password_link.url"},
		},
		contract.Case{Name: "import-left", Method: "DELETE", Path: "/api/users/{imported}", As: contract.Role("owner")},
		// The file name holds the day of the export
		contract.Case{Name: "export", Path: "/api/users/export", Query: url.Values{"q": {"schulz"}}, VolatileHeaders: []string{"Content-Disposition"}},
		contract.Case{Name: "list-sorted", Path: "/api/users", Query: url.Values{"sort": {"-username"}, "limit": {"2"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "list-bad-sort", Path: "/api/users", Query: url.Values{"sort": {"password"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "disable", Method: "POST", Path: "/api/users/{user}/disable"},
		contract.Case{Name: "enable", Method: "POST", Path: "/api/users/{user}/enable"},
		// What others changed about how the account signs in, shown before
		// it gets its first system role
		contract.Case{Name: "sign-in-changes", Method: "GET", Path: "/api/users/{user}/sign-in-changes"},
		// A system role needs a step-up in a browser. The owner proves the
		// password in every turn, as it takes the role back in each
		contract.Case{
			Name: "step-up", Method: "POST", Path: "/api/auth/step-up", As: "owner",
			Body: map[string]any{"password": "{secret:e2e_password}"},
		},
		contract.Case{
			Name: "system-role", Method: "PUT", Path: "/api/users/{user}/system-role",
			Body: map[string]any{"role": "system_admin"},
		},
		contract.Case{
			Name: "system-role-unknown", Method: "PUT", Path: "/api/users/{user}/system-role",
			Body: map[string]any{"role": "captain"}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "system-role-cleared", Method: "PUT", Path: "/api/users/{user}/system-role",
			Body: map[string]any{"role": ""}, As: "owner",
		},
		// A password link for someone else and removing a second factor
		// need a step-up in a browser: the owner's still counts, the other
		// roles show the refusal
		contract.Case{
			Name: "password-link", Method: "POST", Path: "/api/users/{user}/password-link",
		},
		// Addresses that link nobody (#994, #996): the owner takes the new
		// account's confirmation back, each role lists such accounts, marks
		// them confirmed at once, and is refused an address another account
		// has as a confirmed one
		contract.Case{
			Name: "email-unconfirm", Method: "PATCH", Path: "/api/users/{user}",
			Body: map[string]any{"email_confirmed": false}, As: "owner",
		},
		contract.Case{Name: "people-unconfirmed", Path: "/api/people", Query: url.Values{"flag": {"email_unconfirmed"}}},
		contract.Case{
			Name: "confirm-emails", Method: "POST", Path: "/api/users/email-confirmations",
			Body: map[string]any{"user_ids": []any{"{user}"}},
		},
		contract.Case{
			Name: "confirm-elsewhere", Method: "PATCH", Path: "/api/users/{user}",
			Body: map[string]any{"email": "martin.hoffmann@fernhill.example", "email_confirmed": true},
		},
		contract.Case{Name: "panel-access", Path: "/api/users/{user}/panel-access"},
		contract.Case{
			Name: "panel-access-set", Method: "PUT", Path: "/api/users/{user}/panel-access",
			Body: map[string]any{"sections": map[string]any{"users": "read"}},
		},
		contract.Case{
			Name: "panel-access-unknown", Method: "PUT", Path: "/api/users/{user}/panel-access",
			Body: map[string]any{"sections": map[string]any{"users": "everything"}}, BadBody: "a level is none, read or write",
			Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "active-sessions", Path: "/api/sessions", Volatile: []string{"data.items", "data.total"},
			VolatileHeaders: []string{"?Content-Encoding", "?Vary"}},
		contract.Case{Name: "sessions", Path: "/api/users/{user}/sessions"},
		contract.Case{Name: "end-sessions", Method: "DELETE", Path: "/api/users/{user}/sessions"},
		contract.Case{Name: "end-session-missing", Method: "DELETE", Path: "/api/users/{user}/sessions/999999999"},
		contract.Case{
			Name: "sign-in-source-unknown-provider", Method: "PUT", Path: "/api/users/{user}/sign-in-source",
			Body: map[string]any{"source": "oidc", "provider_id": "999999999", "subject": "sub-of-somebody"},
		},
		contract.Case{
			Name: "sign-in-source-same", Method: "PUT", Path: "/api/users/{user}/sign-in-source",
			Body: map[string]any{"source": "local"},
		},
		contract.Case{Name: "passkeys", Path: "/api/users/{user}/passkeys"},
		contract.Case{Name: "remove-passkey-missing", Method: "DELETE", Path: "/api/users/{user}/passkeys/999999999"},
		contract.Case{Name: "remove-second-factor", Method: "DELETE", Path: "/api/users/{user}/second-factor"},
		// Late: an id captured here can equal one a golden shows as <id>
		contract.Case{
			Name: "seed-manager", Path: "/api/users", Query: url.Values{"q": {"e2e_manager"}}, As: contract.Role("owner"), Roles: contract.Roles("group_admin", "manager", "system_admin"),
			Capture: map[string]string{"manager": "data.items[0].id"},
		},
		contract.Case{
			Name: "bulk-update-above", Method: "POST", Path: "/api/users/bulk/update", Roles: contract.Roles("group_admin", "manager", "system_admin"),
			Body: map[string]any{"ids": []string{"{user}", "{manager}"}, "enabled": true},
		},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/users/{user}"},
		contract.Case{Name: "read-deleted", Path: "/api/users/{user}", Roles: contract.Roles("owner")},
		// What a role made and could not delete goes, so the next turn can
		// use the username again
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/users/{user}", As: "owner"},
		contract.Case{
			Name: "no-csrf", Method: "PATCH", Path: "/api/users/999999999",
			Body: map[string]any{"first_name": "Nobody"}, NoCSRF: true,
		},
	)
}

func init() {
	roles := contract.Roles("group_admin", "manager")
	cases := []contract.Case{
		{
			Name: "step-up", Method: "POST", Path: "/api/auth/step-up", Roles: roles,
			Body: map[string]any{"password": "{secret:e2e_password}"},
		},
		{
			Name: "owner-step-up", Method: "POST", Path: "/api/auth/step-up", Roles: roles, As: "owner",
			Body: map[string]any{"password": "{secret:e2e_password}"},
		},
	}
	members := []struct{ team, username string }{{"sales", "d.fischer"}, {"support", "s.yilmaz"}}
	for _, member := range members {
		cases = append(cases, contract.Case{
			Name: member.team + "-member", Path: "/api/users", Roles: roles, As: "owner",
			Query: url.Values{"q": {member.username}},
			Capture: map[string]string{
				member.team + "_user":       "data.items[0].id",
				member.team + "_department": "data.items[0].memberships[0].department_id",
			},
		})
	}
	for _, mode := range []struct{ name, clock, language string }{{"department", "24h", "de"}, {"company", "", ""}} {
		if mode.name == "company" {
			cases = append(cases, contract.Case{
				Name: "enable-companies", Method: "PATCH", Path: "/api/settings/accounts", Roles: roles, As: "owner",
				Body: map[string]any{"multi_company": true},
			})
		}
		for _, member := range members {
			prefix := mode.name + "-" + member.team + "-"
			path := "/api/users/{" + member.team + "_user}"
			cases = append(cases,
				contract.Case{Name: prefix + "read-user", Path: path, Roles: roles},
				contract.Case{Name: prefix + "update-user", Method: "PATCH", Path: path, Roles: roles, Body: map[string]any{"clock": mode.clock}},
				contract.Case{Name: prefix + "sessions", Path: path + "/sessions", Roles: roles},
				contract.Case{Name: prefix + "password-link", Method: "POST", Path: path + "/password-link", Roles: roles, CaptureSecret: map[string]string{"password_link": "data.url"}},
			)
			cases = append(cases, departmentScopeCases(prefix, member.team, mode.language, roles)...)
		}
	}
	cases = append(cases, contract.Case{
		Name: "restore-departments", Method: "PATCH", Path: "/api/settings/accounts", Roles: roles, As: "owner",
		Body: map[string]any{"multi_company": false},
	})
	contract.Group("who-can-manage", cases...)
}
