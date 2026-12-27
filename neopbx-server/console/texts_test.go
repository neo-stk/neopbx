package console

import (
	"net/http"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/conferences"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// Every code the server answers, and every text it looks up by a name made
// at run time, has an English text. CI's language check (repotool
// i18n-check) holds the other languages to en.json, key by key.
func TestEveryCodeHasAText(t *testing.T) {
	keys := map[string][]string{}
	add := func(area, prefix string, names ...string) {
		for _, n := range names {
			keys[area] = append(keys[area], prefix+n)
		}
	}
	refusals := func(area string, list ...error) {
		for _, err := range list {
			p, ok := calling.AsProblem(err)
			if !ok {
				t.Fatalf("%s: %v is no problem", area, err)
			}
			add(area, "api_errors.", p.Code)
		}
	}
	refusals("calling", calling.Refusals...)
	refusals("ring groups", ringgroups.Refusals...)
	refusals("queues", queuestore.Refusals...)
	refusals("parking", parking.Refusals...)
	refusals("conferences", conferences.Refusals...)
	refusals("hot desks", hotdesk.Refusals...)
	refusals("sites", sites.Refusals...)
	refusals("sites", calling.ErrSiteCountryMove, calling.ErrSiteCountryDepartment, calling.ErrSiteCountryUnknown)
	refusals("discord", discordcalls.Refusals...)
	refusals("bridges", bridges.Refusals...)
	refusals("media", mediaconf.Refusals...)
	refusals("music", music.Refusals...)
	refusals("supervisors", supervisor.ErrWallboardNotFound, supervisor.ErrWallboardName, supervisor.ErrWallboardQueues,
		supervisor.ErrSupervisorInvalid, supervisor.ErrKioskInvalid, supervisor.ErrNoExtension)
	for _, err := range presence.Refusals {
		p, _ := presence.AsProblem(err)
		add("presence", "api_errors.", p.Code)
	}
	for _, err := range widget.Refusals {
		p, _ := widget.AsProblem(err)
		add("live chat", "api_errors.", p.Code)
		if p.Status < 400 || p.Status >= 600 || p.Status == http.StatusInternalServerError {
			t.Errorf("%s answers %d", p.Code, p.Status)
		}
	}
	for _, p := range announcements.Refusals {
		add("announcements", "api_errors.", p.Code)
	}
	for _, p := range ivr.Refusals {
		add("menus", "api_errors.", p.Code)
	}
	for _, p := range callflows.Refusals {
		add("call flows", "api_errors.", p.Code)
	}
	for _, p := range fax.MailErrors {
		add("mail to fax", "api_errors.", p.Code)
	}
	add("supervisors", "api_errors.", "monitor_no_device", "monitor_not_allowed", "monitor_emergency", "call_not_waiting", "monitor_mode_invalid")
	add("conferences", "api_errors.", "park_full", "park_not_allowed", "parked_call_not_found", "conference_role_invalid", "field_required",
		"conference_recording_action", "conference_recording_quiet", "conference_recording_failed", "conference_recording_not_allowed",
		"recording_not_running", "recording_already_running", "recording_announcing", "recording_stop_failed", "recording_storage_full")

	add("call flows", "server.callflows.problem.", callflows.FindingCodes...)
	add("call flows", "server.callflows.problem.", expr.Codes...)
	add("media", "server.media.warning.", mediaconf.WarningCodes...)
	add("media", "server.media.held.", mediaconf.Reasons...)
	add("mail to fax", "server.mail.fax_mail_refused.", "subject", "lead", "lead_named", "how_address", "how_subject", "dmarc_only_admin", "dmarc_only_secret")
	for _, code := range fax.MailAnswered {
		add("mail to fax", "", fax.MailReasonKey(code))
	}
	add("navigation", "", access.NavKeys()...)
	for _, r := range auth.Roles {
		add("roles", "server.roles.", r.Key)
	}
	add("app sign-in", "app_sign_in.", "done", "hide", "replace", "return_title", "return_body", "return_open", "return_not_installed",
		"confirm_title", "confirm_body", "confirm_approve", "confirm_cancel", "confirm_ended")

	have := map[string]bool{}
	for _, k := range consoleLanguages(t).Keys("en") {
		have[k] = true
	}
	for area, list := range keys {
		for _, k := range list {
			if !have[k] {
				t.Errorf("%s: no text %s", area, k)
			}
		}
	}
}
