//go:build contract

package contract_test

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Remote sites (docs/sbc.md): each role's turn lists the seeded sites,
// adds one, changes its gateway's settings, reads its state, devices and
// phones, and deletes it. A pairing code needs a step-up for a browser
// session, so the system admin shows the session's refusal and then asks
// with a token it makes and revokes; a gateway then redeems the code
// once, without a sign-in, as the signed-out browser does (the gateway
// takes a CSRF token from the sign-in state as a browser does). A code, its command lines, the gateway's
// secret and the certificate pins differ on every run, so they are
// volatile.
func init() {
	admin := contract.Roles("system_admin")
	owner := contract.Roles("owner")
	bearer := map[string]string{"Authorization": "Bearer {secret:site_token}"}
	codeParts := []string{"data.code", "data.pin", "data.pair_command", "data.install_command"}
	settings := map[string]any{
		"sip_port": 5062, "media_ports": "21000-21099", "provisioning_port": 3377,
		"provisioning_http_port": 0, "pnp": true, "log_level": "debug",
	}
	contract.Group("sites",
		contract.Case{Name: "list", Path: "/api/sites"},
		contract.Case{Name: "countries", Path: "/api/sites/countries"},
		contract.Case{
			Name: "create-name-taken", Method: "POST", Path: "/api/sites", Roles: owner,
			Body: map[string]any{"name": "Potsdam warehouse"},
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/sites",
			Body:    map[string]any{"name": "Cottbus office"},
			Capture: map[string]string{"site": "data.id"},
		},
		contract.Case{Name: "read", Path: "/api/sites/{site}"},
		contract.Case{
			Name: "update", Method: "PATCH", Path: "/api/sites/{site}",
			Body: map[string]any{"name": "Cottbus branch", "settings": settings},
		},
		contract.Case{
			Name: "update-port-out-of-range", Method: "PATCH", Path: "/api/sites/{site}", Roles: owner,
			Body: map[string]any{"settings": map[string]any{
				"sip_port": 70000, "media_ports": "20000-20999", "provisioning_port": 3377,
				"provisioning_http_port": 0, "pnp": false, "log_level": "info",
			}},
		},
		// A site without a department gets no country of its own (P156)
		contract.Case{
			Name: "update-country-without-department", Method: "PATCH", Path: "/api/sites/{site}", Roles: owner,
			Body: map[string]any{"country": "AT"},
		},
		contract.Case{Name: "status", Path: "/api/sites/{site}/status"},
		contract.Case{Name: "devices", Path: "/api/sites/{site}/devices"},
		contract.Case{
			Name: "set-devices-unknown", Method: "PUT", Path: "/api/sites/{site}/devices", Roles: owner,
			Body: map[string]any{"device_ids": []string{"999999999"}},
		},
		contract.Case{
			Name: "set-devices-none", Method: "PUT", Path: "/api/sites/{site}/devices",
			Body: map[string]any{"device_ids": []string{}},
		},
		contract.Case{Name: "phones", Path: "/api/sites/{site}/phones"},
		contract.Case{Name: "discovered", Path: "/api/sites/{site}/discovered"},
		contract.Case{Name: "code-without-step-up", Method: "POST", Path: "/api/sites/{site}/code", Volatile: codeParts},
		contract.Case{
			Name: "line-without-step-up", Method: "PUT", Path: "/api/sites/{site}/emergency-line",
			Body: map[string]any{"address": "192.168.1.30"},
		},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:          map[string]any{"name": "Site script", "permissions": []string{"trunk.edit"}},
			Roles:         admin,
			Capture:       map[string]string{"site_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"site_token": "data.token"},
		},
		contract.Case{
			Name: "code", Method: "POST", Path: "/api/sites/{site}/code", Roles: admin, Headers: bearer, NoCookies: true,
			Volatile:      codeParts,
			CaptureSecret: map[string]string{"site_code": "data.code"},
		},
		// A line of the site's own for emergency calls (#2868): the password
		// goes in and never comes out again.
		contract.Case{
			Name: "line-address-outside", Method: "PUT", Path: "/api/sites/{site}/emergency-line", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"address": "203.0.113.7"},
		},
		contract.Case{
			Name: "line", Method: "PUT", Path: "/api/sites/{site}/emergency-line", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"address": "192.168.1.30", "user": "gateway", "password": "test-only-line-password"},
		},
		contract.Case{Name: "line-status", Path: "/api/sites/{site}/status", Roles: admin},
		contract.Case{
			Name: "line-test-emergency-number", Method: "POST", Path: "/api/sites/{site}/emergency-line/test", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"number": "112"},
		},
		contract.Case{
			Name: "line-test-no-gateway", Method: "POST", Path: "/api/sites/{site}/emergency-line/test", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"number": "+493023125000"},
		},
		contract.Case{
			Name: "line-remove", Method: "DELETE", Path: "/api/sites/{site}/emergency-line", Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "line-remove-none", Method: "DELETE", Path: "/api/sites/{site}/emergency-line", Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{site_token_id}", Roles: admin},
		contract.Case{
			Name: "pair-wrong-code", Method: "POST", Path: "/api/sites/pair", Roles: owner, As: "signed-out",
			Body: map[string]any{"code": "AAAA-BBBB-CCCC-DDDD-EEEE", "version": "0.0.70", "host": "branch-pi", "arch": "arm64"},
		},
		contract.Case{
			Name: "pair", Method: "POST", Path: "/api/sites/pair", Roles: admin, As: "signed-out",
			Body:     map[string]any{"code": "{secret:site_code}", "version": "0.0.70", "host": "branch-pi", "arch": "arm64"},
			Volatile: []string{"data.secret", "data.pins"},
		},
		contract.Case{
			Name: "pair-again", Method: "POST", Path: "/api/sites/pair", Roles: admin, As: "signed-out",
			Body: map[string]any{"code": "{secret:site_code}", "version": "0.0.70", "host": "branch-pi", "arch": "arm64"},
		},
		contract.Case{Name: "read-paired", Path: "/api/sites/{site}", Roles: admin},
		contract.Case{Name: "unpair", Method: "POST", Path: "/api/sites/{site}/unpair"},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/sites/{site}"},
		contract.Case{Name: "read-deleted", Path: "/api/sites/{site}", Roles: owner},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/sites/{site}", As: "owner"},
	)
}
