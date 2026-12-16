package securitymail_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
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

// freeNames are the placeholders that carry a name someone chose, not the
// server: a token's, a client's, a device's, an app's or a passkey's.
var freeNames = []string{"name", "device", "client", "token", "app", "passkey", "label", "title"}

// notMail are texts with a free name in a mail's part of the language
// files that no mail shows, each with why.
var notMail = map[string]string{
	"system.mail.text_label":      "the console's label of a mail template",
	"server.reports.mail.subject": "a report's own name, which its owner gave it, in the report mail to that owner",
}

// providerNames are the kinds whose name is a sign-in provider's, which
// an owner names in the settings, not a token's or a device's.
var providerNames = map[string]bool{securitymail.KindIdentityLinked: true, securitymail.KindRoleByMapping: true}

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
	placeholder := regexp.MustCompile(`\{(\w+)\}`)
	for _, key := range b.Keys(i18n.Fallback) {
		text, _ := b.FileText(i18n.Fallback, key)
		if !slices.Contains(strings.Split(key, "."), "mail") || notMail[key] != "" {
			continue
		}
		free := ""
		for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
			if slices.Contains(freeNames, m[1]) {
				free = m[1]
			}
		}
		if free == "" || contains(personNames, key) {
			continue
		}
		n, ok := namedMails[key]
		if !ok || free != "name" {
			t.Errorf("%s carries a {%s}: write it as {name} and add it to namedMails with a sentence %s%s, or to personNames", key, free, key, securitymail.UnnamedSuffix)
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

// Every kind of mail, with every method, leaves out a name a mail program
// may link, whichever of its texts the name reaches: a kind that writes
// the name with a text of its own, outside namedMails, fails here.
func TestNoKindOfMailShowsANameAMailProgramMayLink(t *testing.T) {
	b := bundle(t)
	s := &securitymail.Sender{I18n: b, Zone: time.UTC}
	kinds, methods := constants(t, "Kind"), append(constants(t, "Method"), constants(t, "InvitationIn")...)
	if len(kinds) < 16 || len(methods) < 4 {
		t.Fatalf("found %d kinds and %d methods in the package", len(kinds), len(methods))
	}
	for _, kind := range kinds {
		if providerNames[kind] {
			continue
		}
		for _, method := range append([]string{""}, methods...) {
			for _, name := range mayLink {
				n := securitymail.Notice{Kind: kind, Method: method, Name: name, By: "clara", At: time.Now(),
					Account: authn.Account{ID: 7, Username: "ben"}, BaseURL: "https://console.example.net",
					Link: "https://console.example.net/set-password#x", LinkExpires: time.Now()}
				m, err := s.Render(n)
				if err != nil {
					t.Fatalf("%s %s: %v", kind, method, err)
				}
				for _, part := range []string{m.Subject, m.Text, m.HTML} {
					if strings.Contains(part, name) || strings.Contains(part, strings.ReplaceAll(strings.ReplaceAll(name, "<", "&lt;"), ">", "&gt;")) {
						t.Errorf("%s %s: the mail shows the name %q", kind, method, name)
					}
				}
			}
		}
	}
}

// constants are the values of the package's string constants whose names
// start with prefix.
func constants(t *testing.T, prefix string) []string {
	t.Helper()
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range pkgs["securitymail"].Files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, spec := range g.Specs {
				v := spec.(*ast.ValueSpec)
				for i, id := range v.Names {
					if !strings.HasPrefix(id.Name, prefix) || i >= len(v.Values) {
						continue
					}
					if lit, ok := v.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						text, _ := strconv.Unquote(lit.Value)
						out = append(out, text)
					}
				}
			}
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
