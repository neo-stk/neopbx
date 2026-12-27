package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// registration is what a line's REGISTER carries to the provider, read
// from the rendered pjsip.conf.
func registration(t *testing.T, trunk astconf.Trunk) map[string]string {
	t.Helper()
	cfg := astconf.Defaults()
	cfg.System.ARIPassword = "test-only-ari-password"
	cfg.Modules = pbx.Modules()
	cfg.Trunks = []astconf.Trunk{trunk}
	files, err := astconf.Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for name, body := range files {
		if !strings.Contains(name, "pjsip") {
			continue
		}
		for _, section := range strings.Split(string(body), "\n[") {
			for _, line := range strings.Split(section, "\n") {
				key, value, ok := strings.Cut(line, "=")
				key, value = strings.TrimSpace(key), strings.TrimSpace(strings.TrimPrefix(value, ">"))
				switch {
				case !ok:
				case strings.Contains(section, "type=registration") || strings.Contains(section, "type = registration"):
					if key == "client_uri" || key == "server_uri" || key == "contact_user" || key == "outbound_auth" {
						out[key] = value
					}
				case strings.Contains(section, "auth_type") && (key == "username" || key == "password"):
					out[key] = value
				}
			}
		}
	}
	return out
}

// easybell's SIP-Trunk with a separate sign-in name: a new line registers
// the main number with 00, signs in with the SIP user name and names the
// main number with the country code alone in its Contact, as easybell's
// Asterisk guide has it (#105). A line saved by 1.0.0 sends the provider
// after migration 0106 what it sent before: wantSaved is 1.0.0's rendering
// of the same line.
func TestASavedEasybellLineRegistersAsBeforeTheUpdate(t *testing.T) {
	const saved = `{"login":"K123456R","auth_login":"K123456","domain":"","host":"","proxy":""}`
	numbers := []string{"+493023125100", "+493023125101"}
	wantSaved := map[string]string{"client_uri": "sip:K123456R@voip.easybell.de", "server_uri": "sip:voip.easybell.de",
		"contact_user": "00493023125100", "username": "K123456", "password": "secret"}
	wantNew := map[string]string{"client_uri": "sip:00493023125100@voip.easybell.de", "server_uri": "sip:voip.easybell.de",
		"contact_user": "493023125100", "username": "K123456", "password": "secret"}
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := -1
		for i, m := range all {
			if m.Version == 106 {
				at = i
			}
		}
		if at < 0 {
			t.Fatal("0106 not found")
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatal(err)
		}
		insert := func(template, variant, inputs string) int64 {
			var id int64
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				id, err = tx.Insert(ctx, `INSERT INTO trunks (name, template_id, variant, transport, inputs, created_at, updated_at)
					VALUES (?, ?, ?, 'udp', ?, '2026-12-20T09:00:00.000Z', '2026-12-20T09:00:00.000Z')`, template+variant, template, variant, inputs)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return id
		}
		line := insert("easybell-sip-trunk", "separate-auth", saved)
		same := insert("easybell-sip-trunk", "registration", saved)
		other := insert("plusnet-ipfonie-extended", "ipfonie-domain", saved)
		// All the way: today's code reads the lines, with the columns later
		// migrations add. Only 0106 changes what a line signs in with.
		if _, err := db.MigrateWith(ctx, all); err != nil {
			t.Fatal(err)
		}
		check := func(what string, tr calling.Trunk, want map[string]string, format numbering.Format) {
			t.Helper()
			trunk, profile, err := calling.TrunkConfig(tr, "secret", numbers)
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			got := registration(t, trunk)
			for k, v := range want {
				if !strings.HasPrefix(got[k], v) {
					t.Errorf("%s: %s is %q, want %q", what, k, got[k], v)
				}
			}
			if profile.InboundFormat != format {
				t.Errorf("%s: called numbers are read as %q, want %q", what, profile.InboundFormat, format)
			}
			// A call to the registered contact finds the main number
			plan, err := numbering.Get("DE")
			if err != nil {
				t.Fatal(err)
			}
			if n, ok := plan.Received(trunk.ContactUser, profile.InboundFormat); !ok || n != numbers[0] {
				t.Errorf("%s: a call to the contact %s is for %q", what, trunk.ContactUser, n)
			}
		}
		tr, err := calling.GetTrunk(ctx, db, line)
		if err != nil {
			t.Fatal(err)
		}
		if tr.Inputs.Login != "K123456" || tr.Inputs.AuthLogin != "" {
			t.Errorf("the sign-in name did not move to login: %+v", tr.Inputs)
		}
		check("a saved line", tr, wantSaved, numbering.FormatE164)
		tr.Inputs.RegistrationUser = ""
		check("a new line", tr, wantNew, numbering.FormatE164NoPlus)
		for _, id := range []int64{same, other} {
			tr, err := calling.GetTrunk(ctx, db, id)
			if err != nil {
				t.Fatal(err)
			}
			if tr.Inputs.Login != "K123456R" || tr.Inputs.AuthLogin != "K123456" || tr.Inputs.RegistrationUser != "" {
				t.Errorf("line %s %s changed: %+v", tr.TemplateID, tr.Variant, tr.Inputs)
			}
		}
	})
}
