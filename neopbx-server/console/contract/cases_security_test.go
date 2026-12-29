//go:build contract

package contract_test

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// The attack protection (docs/security.md). Every route needs
// server.config, so the turns are signed out, a manager (refused) and a
// system admin. A browser session needs a step-up for a change; the
// system admin writes with a token it makes and revokes, so no step-up
// reaches the groups after this one. Every change is put back in the
// same turn. The suite's requests come from the loopback address, which
// no entry can block.
func init() {
	admins := contract.Roles("signed-out", "manager", "system_admin")
	admin := contract.Roles("system_admin")
	bearer := map[string]string{"Authorization": "Bearer {secret:security_token}"}
	write := func(c contract.Case) contract.Case {
		c.Roles, c.Headers, c.NoCookies = admin, bearer, true
		return c
	}
	contract.Group("security",
		contract.Case{Name: "status", Path: "/api/security/status", Roles: admins},
		contract.Case{Name: "list", Path: "/api/security/addresses", Roles: admins},
		contract.Case{
			Name: "add-without-step-up", Method: "POST", Path: "/api/security/addresses",
			Body: map[string]any{"action": "block", "address": "203.0.113.7"}, Roles: admins,
		},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:          map[string]any{"name": "Security script", "permissions": []string{"server.config"}},
			Roles:         admin,
			Capture:       map[string]string{"security_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"security_token": "data.token"},
		},
		// The address list
		write(contract.Case{
			Name: "block", Method: "POST", Path: "/api/security/addresses",
			Body:    map[string]any{"action": "block", "address": "203.0.113.0/24", "reason": "Scanner network", "expires_at": "2099-01-01T00:00:00.000Z"},
			Capture: map[string]string{"block_id": "data.id"},
		}),
		write(contract.Case{
			Name: "block-twice", Method: "POST", Path: "/api/security/addresses",
			Body: map[string]any{"action": "block", "address": "203.0.113.9/24"},
		}),
		write(contract.Case{
			Name: "block-too-wide", Method: "POST", Path: "/api/security/addresses",
			Body: map[string]any{"action": "block", "address": "10.0.0.0/7"},
		}),
		write(contract.Case{
			Name: "block-loopback", Method: "POST", Path: "/api/security/addresses",
			Body: map[string]any{"action": "block", "address": "127.0.0.1"},
		}),
		write(contract.Case{
			Name: "allow-range", Method: "POST", Path: "/api/security/addresses",
			Body:    map[string]any{"action": "allow", "address": "203.0.113.10-203.0.113.20", "reason": "Branch office"},
			Capture: map[string]string{"allow_id": "data.id"},
		}),
		write(contract.Case{Name: "check-blocked", Method: "POST", Path: "/api/security/addresses/check", Body: map[string]any{"address": "203.0.113.7"}}),
		write(contract.Case{Name: "check-allowed", Method: "POST", Path: "/api/security/addresses/check", Body: map[string]any{"address": "203.0.113.12"}}),
		write(contract.Case{Name: "read", Path: "/api/security/addresses/{block_id}"}),
		write(contract.Case{Name: "list-blocks", Path: "/api/security/addresses", Query: map[string][]string{"action": {"block"}}}),
		write(contract.Case{Name: "list-contains", Path: "/api/security/addresses", Query: map[string][]string{"contains": {"203.0.113.15"}}}),
		write(contract.Case{
			Name: "change", Method: "PATCH", Path: "/api/security/addresses/{block_id}",
			Body: map[string]any{"reason": "Scanner network, seen again", "expires_at": nil},
		}),
		write(contract.Case{
			Name: "change-past", Method: "PATCH", Path: "/api/security/addresses/{block_id}",
			Body: map[string]any{"expires_at": "2001-01-01T00:00:00.000Z"},
		}),
		write(contract.Case{Name: "remove-many-both", Method: "POST", Path: "/api/security/addresses/remove",
			Body: map[string]any{"ids": []string{"{block_id}"}, "source": "manual"}}),
		// A source without entries removes none
		write(contract.Case{Name: "remove-many-none-left", Method: "POST", Path: "/api/security/addresses/remove",
			Body: map[string]any{"source": "local"}}),
		write(contract.Case{Name: "remove-block", Method: "DELETE", Path: "/api/security/addresses/{block_id}"}),
		write(contract.Case{Name: "remove-allow", Method: "DELETE", Path: "/api/security/addresses/{allow_id}"}),
		write(contract.Case{Name: "remove-gone", Method: "DELETE", Path: "/api/security/addresses/{allow_id}"}),
		// The thresholds
		contract.Case{Name: "settings", Path: "/api/security/settings", Roles: admins},
		write(contract.Case{
			Name: "settings-save", Method: "PATCH", Path: "/api/security/settings",
			Body: map[string]any{"sip_password_failures": 5, "notify_to": []string{"it@fernhill-it.example"}},
		}),
		write(contract.Case{
			Name: "settings-bad", Method: "PATCH", Path: "/api/security/settings",
			Body: map[string]any{"sip_window_seconds": 1}, BadBody: "the window is at least 10 seconds",
		}),
		write(contract.Case{
			Name: "settings-requests-low", Method: "PATCH", Path: "/api/security/settings",
			Body: map[string]any{"sip_phone_requests_per_second": 5},
		}),
		write(contract.Case{
			Name: "settings-back", Method: "PATCH", Path: "/api/security/settings",
			Body: map[string]any{"sip_password_failures": 10, "notify_to": []string{}},
		}),
		contract.Case{Name: "events", Path: "/api/security/events", Roles: admins},
		// Feeds: the address is refused before anything is sent, so the
		// fetch fails the same way everywhere.
		contract.Case{Name: "feeds", Path: "/api/security/feeds", Roles: admins},
		write(contract.Case{
			Name: "feed-add", Method: "POST", Path: "/api/security/feeds",
			Body:    map[string]any{"name": "Test list", "url": "https://127.0.0.1/sip-list.txt", "enabled": false},
			Capture: map[string]string{"feed_id": "data.id"},
		}),
		write(contract.Case{
			Name: "feed-add-http", Method: "POST", Path: "/api/security/feeds",
			Body: map[string]any{"name": "Plain list", "url": "http://lists.example.com/sip.txt"},
		}),
		write(contract.Case{
			Name: "feed-change", Method: "PATCH", Path: "/api/security/feeds/{feed_id}",
			Body: map[string]any{"name": "Test list of scanners", "refresh_seconds": 3600},
		}),
		write(contract.Case{Name: "feed-fetch", Method: "POST", Path: "/api/security/feeds/{feed_id}/fetch"}),
		write(contract.Case{Name: "feed-remove", Method: "DELETE", Path: "/api/security/feeds/{feed_id}"}),
		// The password rules
		contract.Case{Name: "password-policy", Path: "/api/security/password-policy", Roles: admins},
		write(contract.Case{
			Name: "password-policy-save", Method: "PUT", Path: "/api/security/password-policy",
			Body: map[string]any{"min_length": 10, "require_mixed_case": true, "require_digit": false, "require_symbol": false, "refuse_common": true, "refuse_username": true},
		}),
		write(contract.Case{
			Name: "password-policy-bad", Method: "PUT", Path: "/api/security/password-policy",
			BadBody: "a password has at least 8 characters",
			Body:    map[string]any{"min_length": 4, "require_mixed_case": false, "require_digit": false, "require_symbol": false, "refuse_common": false, "refuse_username": false},
		}),
		write(contract.Case{
			Name: "password-policy-back", Method: "PUT", Path: "/api/security/password-policy",
			Body: map[string]any{"min_length": 8, "require_mixed_case": false, "require_digit": false, "require_symbol": false, "refuse_common": false, "refuse_username": false},
		}),
		contract.Case{Name: "weak-passwords", Path: "/api/security/weak-passwords", Roles: admins},
		// The limits of outside calls
		contract.Case{Name: "call-limits", Path: "/api/security/call-limits", Roles: admins},
		write(contract.Case{
			Name: "call-limits-save", Method: "PUT", Path: "/api/security/call-limits",
			Body: map[string]any{"allowed_countries": []string{"43", "41"}, "max_outbound_calls": 2, "max_call_seconds": 7200, "daily_international_minutes": 60},
		}),
		write(contract.Case{
			Name: "call-limits-unknown-country", Method: "PUT", Path: "/api/security/call-limits",
			Body: map[string]any{"allowed_countries": []string{"999"}},
		}),
		write(contract.Case{
			Name: "department-limits-missing", Method: "PUT", Path: "/api/security/call-limits/departments/999999999",
			Body: map[string]any{"max_outbound_calls": 1},
		}),
		write(contract.Case{
			Name: "call-limits-back", Method: "PUT", Path: "/api/security/call-limits",
			Body: map[string]any{"allowed_countries": []string{}, "max_outbound_calls": 3, "max_call_seconds": 10800},
		}),
		contract.Case{Name: "countries", Path: "/api/security/countries", Roles: admins},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{security_token_id}", Roles: admin},
	)
}
