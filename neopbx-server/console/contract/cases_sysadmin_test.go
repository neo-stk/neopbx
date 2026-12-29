//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// The server's own administration (docs/system.md): updates, storage,
// system notifications, mail templates, the advanced settings and the
// standby server. Every route needs server.config (the standby's changes
// backup.restore), so the turns are signed out, a manager (refused), a
// system admin and the owner. Writes go with a token the system admin
// makes and revokes, so no step-up reaches the groups after this one, and
// every change is put back in the same turn.
func init() {
	admins := contract.Roles("signed-out", "manager", "system_admin")
	admin := contract.Roles("system_admin")
	bearer := map[string]string{"Authorization": "Bearer {secret:sysadmin_token}"}
	write := func(c contract.Case) contract.Case {
		c.Roles, c.Headers, c.NoCookies = admin, bearer, true
		return c
	}
	cases := []contract.Case{
		{Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true, Roles: admin,
			Body:          map[string]any{"name": "System script", "permissions": []string{"server.config"}},
			Capture:       map[string]string{"sysadmin_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"sysadmin_token": "data.token"}},

		// Updates
		{Name: "updates", Path: "/api/system/updates", Roles: admins, Volatile: []string{"data.database_copy"}},
		{Name: "updates-install-without-step-up", Method: "POST", Path: "/api/system/updates/install", Roles: admins},
		write(contract.Case{Name: "updates-check", Method: "POST", Path: "/api/system/updates/check", Volatile: []string{"data.checked_at", "data.database_copy"}}),
		write(contract.Case{Name: "updates-install-nothing", Method: "POST", Path: "/api/system/updates/install"}),
		write(contract.Case{Name: "updates-cancel-nothing", Method: "DELETE", Path: "/api/system/updates/request"}),
		// The test stack is a native install: going back and update files are
		// the VM image's (docs/vm-image.md)
		write(contract.Case{Name: "updates-go-back-not-here", Method: "POST", Path: "/api/system/updates/go-back"}),
		write(contract.Case{Name: "updates-upload-not-here", Method: "POST", Path: "/api/system/updates/upload",
			RawBody: "not an update file", ContentType: "application/x-tar"}),
		// SSH is the VM image's too: elsewhere it is not available
		{Name: "ssh", Path: "/api/system/ssh", Roles: admins},
		// On takes server.ssh, which a system admin does not hold by default
		write(contract.Case{Name: "ssh-on-not-here", Method: "PUT", Path: "/api/system/ssh", Body: map[string]any{"keys": ""}}),
		write(contract.Case{Name: "ssh-off-not-here", Method: "DELETE", Path: "/api/system/ssh"}),
		// The VM image's own system: other installs show it as not available
		{Name: "os", Path: "/api/system/os", Roles: admins},
		write(contract.Case{Name: "os-not-here", Method: "PUT", Path: "/api/system/os", Body: map[string]any{"window_start": 2}}),
		{Name: "update-settings", Path: "/api/settings/updates", Roles: admins},
		write(contract.Case{Name: "update-settings-bad", Method: "PUT", Path: "/api/settings/updates", Body: map[string]any{"channel": "nightly"},
			BadBody: "the channel is not one of the two"}),
		write(contract.Case{Name: "update-settings-save", Method: "PUT", Path: "/api/settings/updates", Body: map[string]any{"channel": "prerelease"}}),
		write(contract.Case{Name: "update-settings-back", Method: "PUT", Path: "/api/settings/updates", Body: map[string]any{"channel": "stable"}}),

		// The test stack checks no clock
		{Name: "clock", Path: "/api/system/clock", Roles: admins},
		// Storage: the sizes and the disks differ on every machine
		{Name: "storage", Path: "/api/system/storage", Roles: admins, Volatile: []string{"data.measured_at", "data.disks", "data.areas"}},
		write(contract.Case{Name: "storage-measure", Method: "POST", Path: "/api/system/storage/measure",
			Volatile: []string{"data.measured_at", "data.disks", "data.areas"}}),
		{Name: "storage-settings", Path: "/api/settings/storage", Roles: admins},
		write(contract.Case{Name: "storage-settings-bad", Method: "PUT", Path: "/api/settings/storage", Body: map[string]any{"low_free_percent": 4}}),
		write(contract.Case{Name: "storage-settings-save", Method: "PUT", Path: "/api/settings/storage", Body: map[string]any{"low_free_percent": 20}}),
		write(contract.Case{Name: "storage-settings-back", Method: "PUT", Path: "/api/settings/storage", Body: map[string]any{"low_free_percent": 15}}),

		// System notifications
		{Name: "alerts", Path: "/api/settings/alerts", Roles: admins},
		write(contract.Case{Name: "alerts-bad-address", Method: "PUT", Path: "/api/settings/alerts", Body: map[string]any{"addresses": []string{"no address"}}}),
		write(contract.Case{Name: "alerts-save", Method: "PUT", Path: "/api/settings/alerts",
			Body: map[string]any{"addresses": []string{"oncall@fernhill-it.example"}, "topics": map[string]any{"attack": true}, "interval_minutes": 15}}),
		write(contract.Case{Name: "alerts-test", Method: "POST", Path: "/api/settings/alerts/test"}),
		write(contract.Case{Name: "alerts-back", Method: "PUT", Path: "/api/settings/alerts",
			Body: map[string]any{"addresses": []string{"it-alerts@fernhill.example"}, "topics": map[string]any{"attack": false}, "interval_minutes": 60}}),

		// The texts of the mails, in German
		{Name: "mail-templates", Path: "/api/mail-templates", Query: url.Values{"lang": {"de"}, "limit": {"3"}}, Roles: admins},
		{Name: "mail-template", Path: "/api/mail-templates/welcome", Query: url.Values{"lang": {"de"}}, Roles: admins},
		{Name: "mail-template-unknown", Path: "/api/mail-templates/no_such_mail", Roles: admin},
		write(contract.Case{Name: "mail-template-bad-variable", Method: "PUT", Path: "/api/mail-templates/welcome",
			Body: map[string]any{"lang": "de", "texts": map[string]any{"server.mail.welcome.lead": "Hallo {first_name}"}}}),
		write(contract.Case{Name: "mail-template-preview", Method: "POST", Path: "/api/mail-templates/welcome/preview",
			Body: map[string]any{"lang": "de", "texts": map[string]any{"server.mail.welcome.subject": "Willkommen bei Fernhill"}}}),
		write(contract.Case{Name: "mail-template-save", Method: "PUT", Path: "/api/mail-templates/welcome",
			Body: map[string]any{"lang": "de", "texts": map[string]any{"server.mail.welcome.subject": "Willkommen bei Fernhill"}}}),
		write(contract.Case{Name: "mail-template-reset", Method: "DELETE", Path: "/api/mail-templates/welcome", Query: url.Values{"lang": {"de"}}}),

		// The advanced settings: what the test stack sets
		{Name: "parameters", Path: "/api/system/parameters", Query: url.Values{"q": {"NEOPBX_UPDATE"}}, Roles: admins},
		{Name: "parameters-bad-source", Path: "/api/system/parameters", Query: url.Values{"source": {"disk"}}, Roles: admin},

		// The standby server: a system admin may look, the owner's right
		// backup.restore changes it
		{Name: "standby", Path: "/api/system/standby", Roles: admins},
		write(contract.Case{Name: "standby-sync-not-standby", Method: "POST", Path: "/api/system/standby/sync"}),
		write(contract.Case{Name: "standby-save-refused", Method: "PUT", Path: "/api/system/standby", Body: map[string]any{"role": "active"}}),
		write(contract.Case{Name: "standby-take-over-refused", Method: "POST", Path: "/api/system/standby/take-over"}),
		write(contract.Case{Name: "standby-go-on-refused", Method: "POST", Path: "/api/system/standby/go-on"}),
	}
	cases = append(cases, contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{sysadmin_token_id}", Roles: admin})
	contract.Group("sysadmin", cases...)
}
