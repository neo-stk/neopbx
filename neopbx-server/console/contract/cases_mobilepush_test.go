//go:build contract

package contract_test

import (
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

func init() {
	admin := contract.Roles("system_admin")
	all := contract.Roles("signed-out", "manager", "system_admin")
	const settings = "/api/settings/push-relay"
	const device = "/api/me/devices/{mobile_device}/push"
	const account = "/api/me/push"
	const credential = "AAAAAAAAAAAAAAAAAAAAAAAgAAAAAAAAAAAAAAAAAAAA"
	registration := map[string]any{"platform": "android", "kind": "alert", "token": strings.Repeat("a", 64), "app_version": "1.0.0", "app_id": "org.neopbx.app", "device_credential": credential}
	voip := map[string]any{"platform": "ios_voip", "kind": "voip", "token": strings.Repeat("0b", 32), "app_version": "1.0.0", "app_id": "org.neopbx.app", "device_credential": credential}
	deviceAuth := map[string]string{"Authorization": "Device " + credential}
	bearer := map[string]string{"Authorization": "Bearer {secret:mobile_admin_token}"}
	deviceSIP := map[string]string{"X-Neopbx-Sip-Password": "{secret:mobile_sip}"}
	contract.Group("mobile-push",
		contract.Case{Name: "settings", Path: settings, Roles: all},
		contract.Case{Name: "settings-head", Method: "HEAD", Path: settings, Roles: admin},
		contract.Case{Name: "settings-without-step-up", Path: settings, Method: "PATCH", Body: map[string]any{"mode": "off"}, Roles: all},
		contract.Case{Name: "pending-without-device", Path: device + "/pending", Roles: all},
		contract.Case{Name: "admin-token", Path: "/api/tokens", Method: "POST", StepUp: true, Roles: admin, Body: map[string]any{"name": "Mobile push settings script", "permissions": []string{"server.config", "device.edit"}},
			Capture: map[string]string{"mobile_admin_token_id": "data.item.id"}, CaptureSecret: map[string]string{"mobile_admin_token": "data.token"}},
		contract.Case{Name: "turn-off", Path: settings, Method: "PATCH", Headers: bearer, NoCookies: true, Body: map[string]any{"mode": "off"}, Roles: admin},
		contract.Case{Name: "extension", Path: "/api/webcaller/me", Roles: admin, Capture: map[string]string{"mobile_extension": "data.extension.id"}, Volatile: []string{"?data.push.public_key"}},
		contract.Case{Name: "create-phone", Path: "/api/devices", Method: "POST", Headers: bearer, NoCookies: true, Roles: admin, Body: map[string]any{"extension_id": "{mobile_extension}", "kind": "app", "transport": "ws", "name": "Contract phone"},
			Capture: map[string]string{"mobile_device": "data.id"}, CaptureSecret: map[string]string{"mobile_sip": "data.sip_password"}, Volatile: []string{"data.created_at", "data.updated_at", "data.sip_username"}},
		contract.Case{Name: "register-phone", Path: device, Method: "PUT", Roles: admin, Body: registration, Headers: deviceSIP},
		contract.Case{Name: "pending", Path: device + "/pending", Roles: admin, Headers: deviceAuth, NoCookies: true},
		contract.Case{Name: "pending-head", Method: "HEAD", Path: device + "/pending", Roles: admin, Headers: deviceAuth, NoCookies: true},
		contract.Case{Name: "test-call-while-off", Path: device + "/test", Method: "POST", Roles: admin, Headers: deviceSIP, Body: map[string]any{"delay_seconds": 5}},
		contract.Case{Name: "decline-without-call", Path: device + "/decline", Method: "POST", Roles: admin, Headers: deviceAuth, NoCookies: true, Body: map[string]any{"handle": "AAAAAAAAAAAAAAAAAAAAAA"}},
		contract.Case{Name: "remove-push", Path: device, Method: "DELETE", Roles: admin, Headers: deviceSIP},
		contract.Case{Name: "pending-after-removal", Path: device + "/pending", Roles: admin, Headers: deviceAuth, NoCookies: true},
		// The phone of a sign-in without a calling device registers for the
		// account's notices (#1614)
		contract.Case{Name: "account-pending-without-registration", Path: account + "/pending", Roles: all, Headers: deviceAuth, NoCookies: true},
		contract.Case{Name: "account-register-call-token", Path: account, Method: "PUT", Roles: admin, Body: voip},
		contract.Case{Name: "account-register", Path: account, Method: "PUT", Roles: admin, Body: registration},
		contract.Case{Name: "account-pending", Path: account + "/pending", Roles: admin, Headers: deviceAuth, NoCookies: true},
		contract.Case{Name: "account-remove", Path: account, Method: "DELETE", Roles: admin},
		contract.Case{Name: "account-remove-again", Path: account, Method: "DELETE", Roles: admin},
		contract.Case{Name: "remove-phone", Path: "/api/devices/{mobile_device}", Method: "DELETE", Headers: bearer, NoCookies: true, Roles: admin},
		contract.Case{Name: "restore-default", Path: settings, Method: "PATCH", Headers: bearer, NoCookies: true, Body: map[string]any{"mode": "default"}, Roles: admin},
		contract.Case{Name: "revoke-admin-token", Path: "/api/tokens/{mobile_admin_token_id}", Method: "DELETE", Roles: admin},
	)
}
