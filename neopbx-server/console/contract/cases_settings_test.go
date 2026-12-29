//go:build contract

package contract_test

import (
	"encoding/base64"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// The settings pages: General, Network and Appearance. Every route needs
// server.config, so the turns are signed out, a manager (refused) and a
// system admin. A browser session needs a step-up for a change, an API
// token with server.config none: the turns show the session's refusal,
// then the system admin writes with a token it makes and revokes, so no
// step-up of this group reaches the groups after it. Each change is put
// back in the same turn, so the next turn and the groups after this one
// see the seeded server.
func init() {
	admins := contract.Roles("signed-out", "manager", "system_admin")
	admin := contract.Roles("system_admin")
	bearer := map[string]string{"Authorization": "Bearer {secret:settings_token}"}
	light := map[string]any{
		"bgPrimary": "#ffffff", "bgSecondary": "#f3f4f4", "bgTertiary": "#e8ebeb", "bgElevated": "#ffffff",
		"textPrimary": "#1b1e1f", "textSecondary": "#566064", "borderPrimary": "#7e888b", "borderSecondary": "#dde1e2",
		"accentBlue": "#1b62cf", "accentGreen": "#1c793b", "accentRed": "#b3261e", "accentYellow": "#875b00",
		"accentPurple": "#4a5a62",
	}
	dark := map[string]any{
		"bgPrimary": "#141616", "bgSecondary": "#1b1e1e", "bgTertiary": "#262a2a", "bgElevated": "#1f2323",
		"textPrimary": "#e4e7e7", "textSecondary": "#a3abad", "borderPrimary": "#6a7474", "borderSecondary": "#2c3131",
		"accentBlue": "#58a6ff", "accentGreen": "#72c98c", "accentRed": "#ff8f80", "accentYellow": "#e3b85a",
		"accentPurple": "#a9bcc4",
	}
	svg := func(markup string) map[string]any {
		return map[string]any{"content_type": "image/svg+xml", "data_base64": base64.StdEncoding.EncodeToString([]byte(markup))}
	}
	contract.Group("settings",
		// General
		contract.Case{Name: "general", Path: "/api/settings/general", Roles: admins},
		contract.Case{
			Name: "general-without-step-up", Method: "PATCH", Path: "/api/settings/general",
			Body: map[string]any{"server_name": "Fernhill IT test bench"}, Roles: admins,
		},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:          map[string]any{"name": "Settings script", "permissions": []string{"server.config"}},
			Roles:         admin,
			Capture:       map[string]string{"settings_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"settings_token": "data.token"},
		},
		contract.Case{
			Name: "general-save", Method: "PATCH", Path: "/api/settings/general",
			Body: map[string]any{"server_name": "Fernhill IT test bench", "default_clock": "24h"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "general-back", Method: "PATCH", Path: "/api/settings/general",
			Body: map[string]any{"server_name": "Fernhill IT head office", "default_clock": ""}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "general-bad-zone", Method: "PATCH", Path: "/api/settings/general",
			Body: map[string]any{"time_zone": "Mars/Base"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		// Network: the stack runs without Asterisk, so a save applies nothing
		contract.Case{Name: "network", Path: "/api/settings/network", Roles: admins, Volatile: []string{"data.automatic_local_networks"}},
		contract.Case{
			Name: "network-save", Method: "PATCH", Path: "/api/settings/network",
			Volatile: []string{"data.settings.automatic_local_networks"},
			Body:     map[string]any{"rtp_port_end": 11999}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "network-back", Method: "PATCH", Path: "/api/settings/network",
			Volatile: []string{"data.settings.automatic_local_networks"},
			Body:     map[string]any{"rtp_port_end": 10999}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "network-sip-in-audio-range", Method: "PATCH", Path: "/api/settings/network",
			Body: map[string]any{"sip_port": 10500}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		// Appearance
		contract.Case{Name: "appearance", Path: "/api/settings/appearance", Roles: admins},
		contract.Case{
			Name: "appearance-save", Method: "PATCH", Path: "/api/settings/appearance",
			Body: map[string]any{"footer_text": "Run by Fernhill IT"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "appearance-back", Method: "PATCH", Path: "/api/settings/appearance",
			Body: map[string]any{"footer_text": ""}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "appearance-pale-accent", Method: "PATCH", Path: "/api/settings/appearance",
			Body: map[string]any{"accent_light": "#9ec5ff"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "theme-create", Method: "POST", Path: "/api/settings/appearance/themes",
			Body:    map[string]any{"name": "Contract sand", "light": light, "dark": dark},
			Capture: map[string]string{"theme_id": "data.id"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "theme-rename", Method: "PATCH", Path: "/api/settings/appearance/themes/{theme_id}",
			Body: map[string]any{"name": "Contract dune"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "theme-delete", Method: "DELETE", Path: "/api/settings/appearance/themes/{theme_id}", Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "favicon-upload", Method: "PUT", Path: "/api/settings/appearance/files/favicon",
			Body:  svg(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="8" fill="#0b5c2e"/></svg>`),
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "favicon", Path: "/branding/favicon.svg", Roles: contract.Roles("signed-out")},
		contract.Case{
			Name: "favicon-remove", Method: "DELETE", Path: "/api/settings/appearance/files/favicon", Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "logo-with-script", Method: "PUT", Path: "/api/settings/appearance/files/logo",
			Body:  svg(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "logo-none", Path: "/branding/logo", Roles: contract.Roles("signed-out")},
		contract.Case{Name: "logo-dark-none", Path: "/branding/logo-dark", Roles: contract.Roles("signed-out")},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{settings_token_id}", Roles: admin},
	)
}
