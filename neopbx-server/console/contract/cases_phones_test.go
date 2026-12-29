//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Desk phones. The phone made here has no device: only a system role may
// keep such a phone, the other roles show their refusals. Without a
// device a phone cannot be provisioned, and without Asterisk nothing can
// be sent to it, so those routes answer their conflicts. The provisioning
// settings change with an API token, as in the settings group, and are
// put back to the seed's address at the end of the turn. The phone's URL,
// a new one and the window need a step-up in a browser session; the
// token gets them without.
func init() {
	admins := contract.Roles("signed-out", "manager", "system_admin")
	admin := contract.Roles("system_admin")
	bearer := map[string]string{"Authorization": "Bearer {secret:phones_token}"}
	// The phone's URL holds its token and the server makes its admin
	// password: both differ from run to run
	secrets := []string{"data.url", "data.admin_password"}
	contract.Group("phones",
		// One maker: the whole list grows with every maker, and two phone
		// pull requests would collide in its golden
		contract.Case{Name: "vendors", Path: "/api/provisioning/vendors", Query: url.Values{"limit": {"1"}}, Volatile: []string{"data.total"}},
		contract.Case{Name: "models", Path: "/api/provisioning/models", Query: url.Values{"vendor": {"yealink"}, "limit": {"3"}}},
		contract.Case{Name: "model", Path: "/api/provisioning/models/yealink-t54w"},
		contract.Case{Name: "model-unknown", Path: "/api/provisioning/models/yealink-t99x", Roles: admin},
		contract.Case{Name: "settings", Path: "/api/provisioning/settings", Roles: admins},
		contract.Case{
			Name: "settings-without-step-up", Method: "PATCH", Path: "/api/provisioning/settings",
			Body: map[string]any{"base_url": "https://pbx.example.com"}, Roles: admins,
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/phones",
			Body:    map[string]any{"mac": "00:15:65:aa:bb:01", "model": "yealink-t54w"},
			Capture: map[string]string{"phone": "data.id"},
		},
		contract.Case{
			Name: "create-bad-mac", Method: "POST", Path: "/api/phones",
			Body: map[string]any{"mac": "00:15:65", "model": "yealink-t54w"}, Roles: admin,
		},
		contract.Case{
			Name: "create-same-mac", Method: "POST", Path: "/api/phones",
			Body: map[string]any{"mac": "001565AABB01", "model": "snom-d385"}, Roles: admin,
		},
		contract.Case{Name: "list", Path: "/api/phones", Query: url.Values{"vendor": {"yealink"}}},
		// Every desk phone: the seed's provisioned phones and its desk phone
		// devices that no phone uses, set up by hand
		contract.Case{Name: "desk-phones", Path: "/api/desk-phones", Query: url.Values{"limit": {"10"}}},
		contract.Case{
			Name: "desk-phones-by-hand", Path: "/api/desk-phones", Query: url.Values{"setup": {"manual"}, "limit": {"3"}},
			Capture: map[string]string{"hand_device": "data.items[0].device_id"},
		},
		contract.Case{Name: "desk-phones-bad-setup", Path: "/api/desk-phones", Query: url.Values{"setup": {"other"}}, Roles: admin},
		contract.Case{Name: "device-sip", Path: "/api/devices/{hand_device}/sip"},
		contract.Case{Name: "read", Path: "/api/phones/{phone}"},
		contract.Case{
			Name: "update", Method: "PATCH", Path: "/api/phones/{phone}",
			Body: map[string]any{"keys": []map[string]any{{"index": 3, "kind": "blf", "value": "202", "label": "Ben"}},
				"settings": map[string]any{"language": "de", "vlan_id": 20, "vlan_priority": 5}},
		},
		contract.Case{
			Name: "update-key-out-of-range", Method: "PATCH", Path: "/api/phones/{phone}",
			Body: map[string]any{"model": "yealink-t31g", "keys": []map[string]any{{"index": 30, "kind": "blf", "value": "202"}}}, Roles: admin,
		},
		// A blf key to a number that is no extension is refused as one to
		// an extension the caller may not see (#2557)
		contract.Case{
			Name: "update-key-unknown-target", Method: "PATCH", Path: "/api/phones/{phone}",
			Body: map[string]any{"keys": []map[string]any{{"index": 3, "kind": "blf", "value": "299"}}}, Roles: admin,
		},
		// A phone loads its firmware over https or from this server, and
		// sends its log inside the server's networks (#431)
		contract.Case{
			Name: "update-firmware-over-http", Method: "PATCH", Path: "/api/phones/{phone}",
			Body: map[string]any{"settings": map[string]any{"firmware": map[string]any{"url": "http://firmware.example.com/t54w.rom"}}}, Roles: admin,
		},
		contract.Case{
			Name: "update-syslog-outside", Method: "PATCH", Path: "/api/phones/{phone}",
			Body: map[string]any{"settings": map[string]any{"syslog": map[string]any{"host": "198.51.100.7"}}}, Roles: admin,
		},
		contract.Case{Name: "provisioning-without-step-up", Path: "/api/phones/{phone}/provisioning", Roles: admin},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:          map[string]any{"name": "Phones script", "permissions": []string{"server.config", "device.edit"}},
			Roles:         admin,
			Capture:       map[string]string{"phones_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"phones_token": "data.token"},
		},
		// Before the server's address for phones is set
		contract.Case{
			Name: "settings-clear", Method: "PATCH", Path: "/api/provisioning/settings",
			Body: map[string]any{"base_url": ""}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "provisioning-no-address", Path: "/api/phones/{phone}/provisioning", Roles: admin, Headers: bearer, NoCookies: true},
		contract.Case{Name: "qr-no-address", Path: "/api/phones/{phone}/provisioning/qr", Roles: admin, Headers: bearer, NoCookies: true},
		contract.Case{
			Name: "settings-save", Method: "PATCH", Path: "/api/provisioning/settings",
			Body: map[string]any{"base_url": "https://pbx.example.com", "first_contact": "window"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-transport-invalid", Method: "PATCH", Path: "/api/provisioning/settings",
			Body: map[string]any{"transport": "ws"}, BadBody: `transport: "ws" is not one of ["udp","tcp","tls"]`, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-rps-without-secret", Method: "PATCH", Path: "/api/provisioning/settings",
			Body: map[string]any{"yealink_rps": map[string]any{"access_key_id": "contract-id"}}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "provisioning", Path: "/api/phones/{phone}/provisioning", Roles: admin, Volatile: secrets, Headers: bearer, NoCookies: true},
		contract.Case{Name: "rotate", Method: "POST", Path: "/api/phones/{phone}/provisioning/rotate", Roles: admin, Volatile: secrets, Headers: bearer, NoCookies: true},
		// An open window lets the MAC path hand out the URL (#579)
		contract.Case{Name: "window-without-step-up", Method: "POST", Path: "/api/phones/{phone}/provisioning/window", Roles: admin},
		contract.Case{Name: "window", Method: "POST", Path: "/api/phones/{phone}/provisioning/window", Roles: admin, Headers: bearer, NoCookies: true},
		contract.Case{
			Name: "certified-phone", Path: "/api/phones", Roles: admin, Query: url.Values{"vendor": {"snom"}},
			Capture: map[string]string{"certified_phone": "data.items[0].id"},
		},
		contract.Case{Name: "reset-certificate", Method: "POST", Path: "/api/phones/{certified_phone}/provisioning/reset-certificate", Roles: admin, Headers: bearer, NoCookies: true},
		contract.Case{Name: "config-without-device", Path: "/api/phones/{phone}/config", Roles: admin},
		contract.Case{Name: "resync-without-asterisk", Method: "POST", Path: "/api/phones/{phone}/resync", Roles: admin},
		contract.Case{Name: "reboot-without-asterisk", Method: "POST", Path: "/api/phones/{phone}/reboot", Roles: admin},
		// It opens the window too
		contract.Case{Name: "redirect-without-step-up", Method: "POST", Path: "/api/phones/{phone}/redirect", Roles: admin},
		contract.Case{Name: "redirect-without-account", Method: "POST", Path: "/api/phones/{phone}/redirect", Roles: admin, Headers: bearer, NoCookies: true},
		contract.Case{Name: "unredirect", Method: "DELETE", Path: "/api/phones/{phone}/redirect", Roles: admin},
		// What a phone fetches: a placeholder on the MAC path, a refusal
		// with a wrong token
		contract.Case{Name: "mac-path-placeholder", Path: "/provisioning/mac/y000000000096.cfg", Roles: contract.Roles("signed-out")},
		contract.Case{
			Name: "own-url-wrong-token", Path: "/provisioning/{phone}/not-the-token/001565aabb01.cfg", Roles: contract.Roles("system_admin"),
			NoSession: true, Headers: map[string]string{"User-Agent": "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:01"},
		},
		contract.Case{
			Name: "post-for-another-file", Method: "POST", Path: "/provisioning/{phone}/not-the-token/snom-000413AABB01.xml", Roles: contract.Roles("system_admin"),
			NoCookies: true, Headers: map[string]string{"User-Agent": "Mozilla/4.0 (compatible; snomD385-SIP 10.1.198.19 1.1.5-dev 000413AABB01 SXM:0 UXM:0 UXMC:0)"},
		},
		// The phone is a desk phone, no DECT base: it has no handsets
		contract.Case{
			Name: "handset-of-a-desk-phone", Method: "PUT", Path: "/api/phones/{phone}/handsets/2",
			Body: map[string]any{"device_id": "1"}, Roles: admin,
		},
		contract.Case{Name: "handset-remove-of-a-desk-phone", Method: "DELETE", Path: "/api/phones/{phone}/handsets/2", Roles: admin},
		contract.Case{Name: "fetches", Path: "/api/phones/{phone}/fetches"},
		contract.Case{Name: "discovered", Path: "/api/provisioning/discovered"},
		contract.Case{Name: "fetch-log", Path: "/api/provisioning/fetches", Query: url.Values{"limit": {"5"}}, Roles: admin},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/phones/{phone}"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/phones/{phone}", As: "owner"},
		contract.Case{
			Name: "settings-back", Method: "PATCH", Path: "/api/provisioning/settings",
			Body: map[string]any{"base_url": "https://pbx.fernhill.example"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{phones_token_id}", Roles: admin},
	)
}
