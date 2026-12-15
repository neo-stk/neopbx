package securitymail_test

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
)

// namedMails are the sentences of mails that carry a token's, a client's
// or a passkey's name, each with a notice that writes it.
var namedMails = map[string]securitymail.Notice{
	"server.mail.token_created.lead":                 {Kind: securitymail.KindTokenCreated},
	"server.mail.settings_by_token.lead":             {Kind: securitymail.KindSettingsByToken, By: "clara", Method: "directory"},
	"server.mail.second_factor_added.lead_passkey":   {Kind: securitymail.KindFactorAdded, Method: securitymail.MethodPasskey},
	"server.mail.second_factor_removed.lead_passkey": {Kind: securitymail.KindFactorRemoved, Method: securitymail.MethodPasskey},
	"server.mail.app_invitation_used.lead_app":       {Kind: securitymail.KindAppInvitationUsed, Method: securitymail.InvitationInApp},
}

// personNames are the mail texts whose {name} is not a token's, a
// client's or a device's: the greeting (the account's own name, or the
// username when it holds a link), the username of who forwarded a fax,
// and a live chat visitor's name in a mail to the team.
var personNames = []string{"server.mail.greeting", "server.mail.fax_forwarded.lead",
	"server.mail.live_chat.offline_lead", "server.mail.live_chat.offline_subject",
	"server.mail.live_chat.transcript_lead", "server.mail.live_chat.transcript_subject"}

// mayLink are names in which a mail program may link something.
var mayLink = []string{"ops@fernhill", "backup.fernhill-it.example", "fernhill-it.example/x",
	"Wallboard v1.2", "Ben <ben.schulz>", "[203.0.113.9]", "https://pbx", "www.fernhill", "203.0.113.9"}

// Every mail text with a {name} is either one of a token, a client or a
// passkey, which leaves a name a mail program may link out and says what
// it was, or on the short list of person names. A new mail with a {name}
// fails until it is one or the other.
func TestEveryMailLeavesOutANameAMailProgramMayLink(t *testing.T) {
	b := bundle(t)
	s := &securitymail.Sender{I18n: b, Zone: time.UTC}
	seen := map[string]bool{}
	for _, key := range b.Keys(i18n.Fallback) {
		text, _ := b.FileText(i18n.Fallback, key)
		if !strings.HasPrefix(key, "server.mail.") || !strings.Contains(text, "{name}") {
			continue
		}
		if contains(personNames, key) {
			continue
		}
		n, ok := namedMails[key]
		if !ok {
			t.Errorf("%s carries a {name}: add it to namedMails with a sentence %s%s, or to personNames", key, key, securitymail.UnnamedSuffix)
			continue
		}
		seen[key] = true
		for _, l := range i18n.Languages {
			unnamed, ok := b.FileText(l.Code, key+securitymail.UnnamedSuffix)
			if !ok || strings.Contains(unnamed, "{name}") {
				t.Errorf("%s: %s%s is missing or names the name: %q", l.Code, key, securitymail.UnnamedSuffix, unnamed)
				continue
			}
			n.Account = authn.Account{ID: 7, Username: "ben", Language: l.Code}
			n.At = time.Now()
			for _, name := range mayLink {
				n.Name = name
				m, err := s.Render(n)
				if err != nil {
					t.Fatal(err)
				}
				for _, part := range []string{m.Subject, m.Text, m.HTML} {
					if strings.Contains(part, name) || strings.Contains(part, strings.ReplaceAll(strings.ReplaceAll(name, "<", "&lt;"), ">", "&gt;")) {
						t.Errorf("%s %s: the mail shows the name %q", l.Code, key, name)
					}
				}
				want := b.T(l.Code, key+securitymail.UnnamedSuffix, i18n.Vars{"username": "ben", "setting": b.T(l.Code, "server.mail.settings_by_token.setting_directory", nil)})
				if n.Kind == securitymail.KindSettingsByToken {
					want = b.T(l.Code, key+securitymail.UnnamedSuffix, i18n.Vars{"username": "clara", "setting": b.T(l.Code, "server.mail.settings_by_token.setting_directory", nil)})
				}
				if !strings.Contains(m.Text, want) {
					t.Errorf("%s %s with %q: the mail does not say %q:\n%s", l.Code, key, name, want, m.Text)
				}
			}
			n.Name = "Laptop of Ben"
			m, err := s.Render(n)
			if err != nil {
				t.Fatal(err)
			}
			if l.Code == i18n.Fallback && !strings.Contains(m.Text, "Laptop of Ben") {
				t.Errorf("%s: a plain name is left out:\n%s", key, m.Text)
			}
		}
	}
	for key := range namedMails {
		if !seen[key] {
			t.Errorf("%s is in namedMails but no mail text with {name}", key)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
