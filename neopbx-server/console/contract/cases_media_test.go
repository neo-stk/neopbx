//go:build contract

package contract_test

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Media settings: every route but the ICE servers needs server.config.
// The settings change needs a step-up for a browser session, so the system
// admin shows the session's refusal and then writes with a token it makes
// and revokes. Each turn changes the seeded desk phone's DTMF override and
// puts it back, and gives the first trunk an override and takes it away,
// so the groups after this one see the seeded server.
func init() {
	admins := contract.Roles("signed-out", "manager", "system_admin", "owner")
	admin := contract.Roles("system_admin")
	bearer := map[string]string{"Authorization": "Bearer {secret:media_token}"}
	// A kind's profile is replaced as a whole
	web := func(codecs ...string) map[string]any {
		return map[string]any{"codecs": codecs, "srtp": "required", "tls": "required", "dtmf": "rfc4733", "nat": "ice"}
	}
	sip := func(codecs []string, srtp, tls string) map[string]any {
		return map[string]any{"codecs": codecs, "srtp": srtp, "tls": tls, "dtmf": "rfc4733", "nat": "auto"}
	}
	contract.Group("media",
		contract.Case{Name: "settings", Path: "/api/media/settings", Roles: admins},
		contract.Case{Name: "ice-servers", Path: "/api/media/ice-servers"},
		contract.Case{
			Name: "overrides", Path: "/api/media/overrides", Roles: admins,
			Capture: map[string]string{"device": "data.items[0].id"},
		},
		contract.Case{Name: "first-trunk", Path: "/api/trunks", As: "owner", Capture: map[string]string{"trunk": "data.items[0].id"}},
		contract.Case{
			Name: "settings-without-step-up", Method: "PATCH", Path: "/api/media/settings", Roles: admins,
			Body: map[string]any{"stun_server": "stun.example.net:3479"},
		},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:          map[string]any{"name": "Media script", "permissions": []string{"server.config"}},
			Roles:         admin,
			Capture:       map[string]string{"media_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"media_token": "data.token"},
		},
		contract.Case{
			Name: "settings-save", Method: "PATCH", Path: "/api/media/settings", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{
				"stun_server": "stun.example.net:3479", "tone_zone": "at",
				"kinds": map[string]any{"web": web("opus", "alaw")},
			},
		},
		contract.Case{
			Name: "settings-srtp-without-tls", Method: "PATCH", Path: "/api/media/settings", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"kinds": map[string]any{"sip": sip([]string{"g722", "alaw", "ulaw"}, "required", "off")}},
		},
		contract.Case{
			Name: "settings-unknown-codec", Method: "PATCH", Path: "/api/media/settings", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"kinds": map[string]any{"sip": sip([]string{"speex"}, "off", "optional")}},
		},
		contract.Case{
			Name: "settings-back", Method: "PATCH", Path: "/api/media/settings", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{
				"stun_server": "stun.example.net:3478", "tone_zone": "",
				"kinds": map[string]any{"web": web("opus", "g722", "alaw", "ulaw")},
			},
		},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{media_token_id}", Roles: admin},
		// The owner changes and puts back in a browser, after a step-up
		contract.Case{
			Name: "owner-step-up", Method: "POST", Path: "/api/auth/step-up", As: "owner",
			Body: map[string]any{"password": "{secret:e2e_password}"},
		},
		contract.Case{Name: "device", Method: "PUT", Path: "/api/media/devices/{device}", Body: map[string]any{"dtmf": "inband"}},
		contract.Case{
			Name: "device-empty", Method: "PUT", Path: "/api/media/devices/{device}", Body: map[string]any{},
			Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "device-back", Method: "PUT", Path: "/api/media/devices/{device}", Body: map[string]any{"dtmf": "info"}, As: "owner"},
		contract.Case{
			Name: "device-missing", Method: "PUT", Path: "/api/media/devices/999999999", Body: map[string]any{"dtmf": "info"},
			Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "trunk", Method: "PUT", Path: "/api/media/trunks/{trunk}",
			Body: map[string]any{"codecs": []string{"g722", "alaw"}, "dtmf": "rfc4733"},
		},
		contract.Case{Name: "trunk-delete", Method: "DELETE", Path: "/api/media/trunks/{trunk}"},
		contract.Case{Name: "trunk-delete-again", Method: "DELETE", Path: "/api/media/trunks/{trunk}", Roles: contract.Roles("owner")},
		contract.Case{Name: "trunk-left", Method: "DELETE", Path: "/api/media/trunks/{trunk}", As: "owner"},
		contract.Case{Name: "device-delete-missing", Method: "DELETE", Path: "/api/media/devices/999999999", Roles: contract.Roles("owner")},
	)
}
