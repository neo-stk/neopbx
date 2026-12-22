package main

import (
	"context"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passwordlinks"
	"github.com/neodeskapp/neopbx/neopbx-server/console/serversettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The files devseed writes into the secrets folder. The browser tests
// read them (web-ui/e2e/roles.ts); nothing prints them.
const (
	// PasswordFile holds the password every e2e account shares.
	PasswordFile = "e2e_password"
	// TOTPFile holds the TOTP secret (base32) of SecondFactorUser.
	TOTPFile = "second_factor_totp_secret"
	// RecoveryFile holds the recovery codes of SecondFactorUser, one per line.
	RecoveryFile = "second_factor_recovery_codes"
	// ExpiredLinkFile holds the token of a password link that has expired.
	ExpiredLinkFile = "expired_password_link"
)

// SecondFactorUser is the account that signs in with a TOTP code.
const SecondFactorUser = "e2e_second_factor"

// step is one part of the sample data. A step runs in its own transaction
// and may read what the steps before it made from the seeder.
type step struct {
	name  string
	about string
	run   func(ctx context.Context, s *seeder, tx *store.Tx) (string, error)
}

// steps run in this order. Later parts of NeoPBX add their sample data
// (extensions, phones, calls) as steps at the end.
var steps = []step{
	{"departments", "the default department named Fernhill IT and three more", seedDepartments},
	{"accounts", "one e2e account per role and one the lockout test locks, sharing one password", seedAccounts},
	{"second-factor", "an e2e account with TOTP and recovery codes", seedSecondFactor},
	{"colleagues", "people of Fernhill IT who have not set a password yet, and one disabled", seedColleagues},
	{"password-links", "an expired password link of a colleague", seedPasswordLinks},
	{"settings", "the server's name, its time zone and formats, the office network, and a theme of Fernhill's own", seedSettings},
	{"identity", "the OpenID Connect provider Fernhill Login and the directory, at devseed fake-idp when it runs", seedIdentity},
	{"mail", "mail settings for a made-up mail server of Fernhill IT (the test stack writes mails into a folder) and an outbox", seedMail},
	{"extensions", "extensions and devices for the seeded people", seedExtensions},
	{"trunks", "two sample trunks from templates, both off, with DIDs from +49 30 23125", seedTrunks},
	{"call-rules", "DID destinations, inbound and outbound rules, a blocked range, refused ranges, the emergency route", seedCallRules},
	{"calls", "some calls in the call journal", seedCalls},
	{"extension-pages", "extensions of rooms and things, one switched off, call barring, outbound caller IDs and devices of every kind", seedExtensionPages},
	{"calling-pages", "a backup trunk that is on, an outbound rule for mobile numbers, a block of hidden callers for Sales", seedCallingPages},
	{"transfers", "calls that were held, transferred blind and attended, and a conference of three, and the call handling settings", seedTransfers},
	{"presence", "BLF and speed dial keys on two desk phones, a shared department and a pickup rule", seedPresence},
	{"statuses", "statuses of some people, and forwarding rules, exceptions and a status schedule for extension 200", seedStatuses},
	{"ring-groups", "two ring groups, a paging group and a DID that rings the support line", seedRingGroups},
	{"office-hours", "office hours of the company and the support hotline, with Berlin's public holidays", seedOfficeHours},
	{"ivr", "IVR menus 800, 801 and 802, the main number to the main menu, the sales line by office hours", seedIVR},
	{"call-flows", "call flows 680 and 681 published, 682 a draft with an output that leads nowhere", seedCallFlows},
	{"queues", "three call queues with agents, and a DID that leads to the support line", seedQueues},
	{"supervisor", "queue supervisors, two wallboards and a kiosk link", seedSupervisor},
	{"voicemail", "a box per extension, the shared box 690 of Support, messages in three boxes, a greeting and a PIN of the owner's box", seedVoicemail},
	{"call-log", "calls of every kind on the five days before the seed, with legs and segments", seedCallLog},
	{"call-quality", "quality summaries on three web caller legs of the past week: fair for packet loss, good, poor through a TURN relay", seedCallQuality},
	{"webcaller", "company phonebooks of Fernhill IT and Support, two personal books, and favourites on the owner's web caller", seedWebCaller},
	{"phones", "desk phones of four vendors, their fetch log and the address for phones", seedPhones},
	{"meetings", "the owner's personal room, scheduled meetings with invitees, a webinar and an ad hoc meeting", seedMeetings},
	{"fax", "the boxes of every person and department, the office fax, a team's box in accounting with faxes received and sent, the office fax number and fax detection", seedFax},
	{"backups", "a folder target, a daily schedule, and after the steps two backups (one encrypted)", seedBackupSettings},
	{"security", "blocked and allowed addresses, the events of automatic blocks, a feed that is off, and limits of outside calls", seedSecurity},
	{"recordings", "recording rules, the recording settings, and five recorded calls (stereo, paused, mixed, encrypted, failed)", seedRecordings},
	{"reports", "calls through the support queue, ring group 600 and menu 800, agent states, server events and two scheduled reports", seedReports},
	{"chat", "team conversations, a group, quick replies, and SMS conversations through the test provider on the support hotline", seedChat},
	{"parking-conferences", "parking slots, conference rooms with PINs and moderators, and two shared desk phones with one person logged in", seedParkingConferences},
	{"bridges", "a bridge the Hamburg office registers at and one by address to a Munich branch, off", seedBridges},
	{"sites", "remote sites: the Potsdam warehouse with a paired gateway, two devices and phones seen there, and the Leipzig office of Sales, not paired", seedSites},
	{"media", "desk phones that offer SRTP over TLS, a STUN server and one desk phone with DTMF over SIP INFO", seedMedia},
	{"music", "two music on hold classes with sample files, and Sales playing its own", seedMusic},
	{"webhooks", "two webhooks with deliveries that worked, failed and wait, one paused, and two route points", seedWebhooks},
	{"speech", "speech settings with the local engine, transcripts of three messages and two recordings, summaries for Support", seedSpeech},
	{"system", "system notifications with an extra address and every topic off, a German change of the system alert mail, and disk events", seedSystem},
	{"lookup", "the lookup providers NeoDesk (at devseed fake-idp's fake NeoDesk when it runs) and Fernhill CRM", seedLookup},
	{"click-to-call", "a browser extension e2e_user paired a week ago, with its click to call token", seedClickToCall},
	{"live-chat", "a live chat widget for the website and one for the shop, with a visitor on the site, a rated chat and an offline message", seedLiveChat},
	{"own-devices", "a browser and the desktop app Ben Schulz (301) uses next to his desk phone", seedOwnDevices},
	{"api-tokens", "API tokens may change sign-in and mail server settings, as on a server set up by script", seedTokensChangeSignIn},
	{"discord", "a Discord bot and the channel Support voice chat (853), at devseed fake-idp's fake Discord when it runs", seedDiscord},
}

// seeder is what the steps share.
type seeder struct {
	// serverSecret seals what the parts keep sealed with their own key and
	// makes the keys of the dialled PINs (package pinhash).
	serverSecret string
	secrets      string
	sealer       *auth.Sealer
	now          time.Time
	// password is the e2e password, hash its stored form.
	password, hash string
	// departments by name, as the departments step made them.
	departments map[string]int64
	// offsite is the folder of the seeded backup target, next to the
	// secrets folder.
	offsite string
	// calling is the store of core calling; extensions by number and
	// schedules by a short name, as the office hours step made them.
	schedules map[string]int64
	// trunks by a short name, as their steps made them.
	calling    *calling.Store
	extensions map[string]int64
	trunks     map[string]int64
}

var actor = auditlog.Actor{Name: "devseed", Via: auditlog.ViaLocal}

// seed checks the marker and runs every step.
func seed(ctx context.Context, db *store.DB, serverSecret, secrets string, out io.Writer) error {
	ok, err := marked(ctx, db)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotMarked
	}
	if _, done, err := db.GetConfig(ctx, seededKey); err != nil {
		return err
	} else if done {
		return ErrSeeded
	}
	sealer, err := auth.NewSealer(serverSecret)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(secrets, 0o700); err != nil {
		return fmt.Errorf("make the secrets folder: %w", err)
	}
	password, err := readOrMakePassword(filepath.Join(secrets, PasswordFile))
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	calls, err := calling.New(db, serverSecret)
	if err != nil {
		return err
	}
	s := &seeder{serverSecret: serverSecret, secrets: secrets, sealer: sealer, now: time.Now(), password: password, hash: hash, departments: map[string]int64{}, calling: calls,
		offsite: filepath.Join(filepath.Dir(filepath.Clean(secrets)), "offsite")}
	for _, st := range steps {
		var said string
		err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			said, err = st.run(ctx, s, tx)
			return err
		})
		if err != nil {
			return fmt.Errorf("step %s: %w", st.name, err)
		}
		fmt.Fprintf(out, "devseed: %s: %s\n", st.name, said)
	}
	return db.SetConfig(ctx, seededKey, s.now.UTC().Format(time.RFC3339))
}

// readOrMakePassword reads the e2e password from its file, or makes one
// and writes it there. A file that is there already keeps its password,
// so several instances can share one.
func readOrMakePassword(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil {
		p := strings.TrimSpace(string(b))
		if err := auth.CheckNewPassword(p); err != nil {
			return "", fmt.Errorf("%s: %w", path, err)
		}
		return p, nil
	}
	p, err := auth.RandomPassword(24)
	if err != nil {
		return "", err
	}
	return p, writeSecret(path, p)
}

// writeSecret writes one secret file that only the owner may read.
func writeSecret(path, value string) error {
	return os.WriteFile(path, []byte(value+"\n"), 0o600)
}

// The departments of Fernhill IT. The first is the default department.
var departments = []string{"Fernhill IT", "Support", "Sales", "Accounting"}

func seedDepartments(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	def, err := access.DefaultDepartment(ctx, tx)
	if err != nil {
		return "", err
	}
	d, _, err := access.GetDepartment(ctx, tx, def)
	if err != nil {
		return "", err
	}
	d.Name = departments[0]
	d.Published = true
	if err := access.UpdateDepartment(ctx, tx, d); err != nil {
		return "", err
	}
	s.departments[departments[0]] = def
	for _, name := range departments[1:] {
		id, err := access.CreateDepartment(ctx, tx, access.Department{Name: name, Published: true})
		if err != nil {
			return "", err
		}
		s.departments[name] = id
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.departments_seeded", TargetType: "department",
		Details: map[string]any{"departments": len(departments)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d departments", len(departments)), nil
}

// person is an account of the sample company.
type person struct {
	username, first, last string
	// systemRole is "" for none.
	systemRole string
	// department and role of the account's membership.
	department, role string
}

func (p person) email() string {
	return strings.ToLower(p.first+"."+p.last) + "@fernhill.example"
}

// accounts are the e2e accounts, one per role (web-ui/e2e/roles.ts), and
// one that the lockout test locks so that no other test loses its account.
var accounts = []person{
	{"e2e_owner", "Clara", "Fernhill", auth.RoleOwner, "Fernhill IT", auth.RoleUser},
	{"e2e_system_admin", "Jonas", "Weber", auth.RoleSystemAdmin, "Fernhill IT", auth.RoleUser},
	{"e2e_manager", "Mira", "Novak", "", "Support", auth.RoleManager},
	{"e2e_group_admin", "Tobias", "Lang", "", "Sales", auth.RoleGroupAdmin},
	{"e2e_receptionist", "Lea", "Brandt", "", "Fernhill IT", auth.RoleReceptionist},
	{"e2e_user", "Ben", "Schulz", "", "Support", auth.RoleUser},
	{"e2e_lockout", "Pia", "Krause", "", "Accounting", auth.RoleUser},
}

// create makes the account with its membership; hash is "" for an account
// without a password.
func (s *seeder) create(ctx context.Context, tx *store.Tx, p person, hash string) (int64, error) {
	dept, ok := s.departments[p.department]
	if !ok {
		return 0, fmt.Errorf("%s: no department %q", p.username, p.department)
	}
	id, err := authn.CreateAccount(ctx, tx, signinproof.Server(signinproof.DevSeed), authn.NewAccount{
		Username: p.username, SystemRole: p.systemRole, PasswordHash: hash, EmailConfirmed: true,
		Profile: authn.Profile{Email: p.email(), FirstName: p.first, LastName: p.last},
	}, s.now)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", p.username, err)
	}
	if err := access.SetMembership(ctx, tx, signinproof.Server(signinproof.DevSeed), id, dept, p.role); err != nil {
		return 0, err
	}
	return id, nil
}

func seedAccounts(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	for _, p := range accounts {
		if _, err := s.create(ctx, tx, p, s.hash); err != nil {
			return "", err
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.accounts_seeded", TargetType: "account",
		Details: map[string]any{"accounts": len(accounts)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d accounts, password in %s", len(accounts), PasswordFile), nil
}

func seedSecondFactor(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	id, err := s.create(ctx, tx, person{SecondFactorUser, "Ada", "Kim", "", "Support", auth.RoleUser}, s.hash)
	if err != nil {
		return "", err
	}
	secret, err := auth.NewTOTPSecret()
	if err != nil {
		return "", err
	}
	sealed, err := s.sealer.Seal(secret)
	if err != nil {
		return "", err
	}
	codes, err := auth.NewRecoveryCodes()
	if err != nil {
		return "", err
	}
	hashed, err := auth.HashRecoveryCodes(codes)
	if err != nil {
		return "", err
	}
	if err := signinproof.Require(signinproof.Server(signinproof.DevSeed)); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts SET second_factor = ?, totp_secret = ?, recovery_codes = ? WHERE id = ?`,
		auth.MethodTOTP, sealed, hashed, id); err != nil {
		return "", err
	}
	if err := writeSecret(filepath.Join(s.secrets, TOTPFile), secret); err != nil {
		return "", err
	}
	if err := writeSecret(filepath.Join(s.secrets, RecoveryFile), strings.Join(codes, "\n")); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.second_factor_seeded", TargetType: "account",
		TargetID: fmt.Sprint(id), Details: map[string]any{"method": auth.MethodTOTP}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s with TOTP, secret in %s, recovery codes in %s", SecondFactorUser, TOTPFile, RecoveryFile), nil
}

// colleagues fill the lists: they have no password yet, as accounts an
// admin made and whose password link is still out.
var colleagues = []person{
	{"m.hoffmann", "Martin", "Hoffmann", "", "Support", auth.RoleUser},
	{"s.yilmaz", "Selin", "Yilmaz", "", "Support", auth.RoleUser},
	{"k.berger", "Katrin", "Berger", "", "Sales", auth.RoleUser},
	{"d.fischer", "David", "Fischer", "", "Sales", auth.RoleUser},
	{"n.wagner", "Nora", "Wagner", "", "Accounting", auth.RoleManager},
	{"l.meyer", "Lukas", "Meyer", "", "Fernhill IT", auth.RoleUser},
}

// leaver is a colleague whose account is disabled.
var leaver = person{"t.richter", "Tim", "Richter", "", "Sales", auth.RoleUser}

func seedColleagues(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	for _, p := range colleagues {
		if _, err := s.create(ctx, tx, p, ""); err != nil {
			return "", err
		}
	}
	id, err := s.create(ctx, tx, leaver, "")
	if err != nil {
		return "", err
	}
	if err := signinproof.Require(signinproof.Server(signinproof.DevSeed)); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts SET status = ?, disabled_at = ? WHERE id = ?`,
		access.StatusDisabled, store.TimeValue(s.now), id); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.colleagues_seeded", TargetType: "account",
		Details: map[string]any{"accounts": len(colleagues) + 1}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d colleagues, one of them disabled", len(colleagues)+1), nil
}

func seedPasswordLinks(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	a, found, err := authn.FindAccount(ctx, tx, colleagues[0].username)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("no account %s", colleagues[0].username)
	}
	owner, found, err := authn.FindAccount(ctx, tx, accounts[0].username)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("no account %s", accounts[0].username)
	}
	// Made by the owner a day longer ago than a link lives
	token, _, err := passwordlinks.Create(ctx, tx, signinproof.Server(signinproof.DevSeed), a.ID, owner.ID, passwordlinks.MadeWithEdit, s.now.Add(-passwordlinks.Lifetime-24*time.Hour))
	if err != nil {
		return "", err
	}
	if err := writeSecret(filepath.Join(s.secrets, ExpiredLinkFile), token); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.password_links_seeded", TargetType: "account",
		TargetID: fmt.Sprint(a.ID)}); err != nil {
		return "", err
	}
	return fmt.Sprintf("an expired link of %s in %s", a.Username, ExpiredLinkFile), nil
}

// seedSettings names the server, sets the office's time zone and formats
// and its network for calls (addresses of the documentation ranges), and
// makes a theme of Fernhill's own from the built-in colours with a green
// accent, not in use.
//
// A saved network wins over the server's settings, so the made-up one is
// left out when NEOPBX_EXTERNAL_ADDRESS or NEOPBX_LOCAL_NETWORKS is set:
// an instance with a real Asterisk names its own address there, and
// phones would otherwise be sent to 203.0.113.10.
func seedSettings(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	values := map[string]string{
		serversettings.KeyServerName:     "Fernhill IT head office",
		serversettings.KeyTimeZone:       seedTimeZone,
		serversettings.KeyDefaultFormats: "de-DE",
	}
	network := "office network"
	if os.Getenv("NEOPBX_EXTERNAL_ADDRESS") != "" || os.Getenv("NEOPBX_LOCAL_NETWORKS") != "" {
		network = "the network of the settings"
	} else {
		values["nat.external_address"] = "203.0.113.10"
		values["nat.local_networks"] = "192.168.10.0/24,10.20.0.0/16"
	}
	for k, v := range values {
		if err := branding.SetConfig(ctx, tx, k, v, s.now); err != nil {
			return "", err
		}
	}
	tree, err := static.Files("")
	if err != nil {
		return "", err
	}
	raw, err := fs.ReadFile(static.Sub(tree, "config"), "theme-palettes.json")
	if err != nil {
		return "", err
	}
	base, err := branding.ParsePalettes(raw)
	if err != nil {
		return "", err
	}
	light, dark := base.Light.Editable(), base.Dark.Editable()
	light["accentBlue"], dark["accentBlue"] = "#0b5c2e", "#72c98c"
	id, err := branding.SaveTheme(ctx, tx, branding.Theme{Name: "Fernhill green", Light: light, Dark: dark}, s.now)
	if err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.settings_seeded", TargetType: "theme",
		TargetID: fmt.Sprint(id)}); err != nil {
		return "", err
	}
	return "server name, Europe/Berlin, de-DE, " + network + ", theme Fernhill green", nil
}

// SeedMailHost is the mail server the mail step names. It does not exist:
// the test stack sets NEOPBX_MAIL_SINK_DIR, so mails go into a folder.
const SeedMailHost = "smtp.fernhill.example"

func seedMail(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	set, err := mail.Check(mail.Settings{Host: SeedMailHost, Security: mail.SecurityStartTLS,
		FromAddress: "telefonanlage@fernhill.example", FromName: "Fernhill IT"})
	if err != nil {
		return "", err
	}
	if err := mail.Store(ctx, tx, signinproof.Server(signinproof.DevSeed), s.sealer, set, s.now); err != nil {
		return "", err
	}
	// The outbox the mail settings page lists: mails sent before the start
	outbox := []struct {
		kind, to, subject, status, lastError string
		ago                                  time.Duration
		attempts                             int
	}{
		{"welcome", "lukas.meyer@fernhill.example", "Your NeoPBX account", mail.StatusSent, "", 26 * time.Hour, 1},
		{"password_link", "katrin.berger@fernhill.example", "Choose a new password", mail.StatusSent, "", 5 * time.Hour, 1},
		{"test", "it-alt@fernhill.example", "Test mail from NeoPBX", mail.StatusFailed, "550 5.1.1 <it-alt@fernhill.example>: Recipient address rejected", 3 * time.Hour, mail.MaxAttempts},
	}
	for _, o := range outbox {
		at := s.now.Add(-o.ago)
		var sent any
		if o.status == mail.StatusSent {
			sent = store.TimeValue(at.Add(time.Second))
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mail_queue (kind, recipient, language, subject, body, status, attempts, next_attempt_at, last_error,
			created_at, sent_at, updated_at) VALUES (?, ?, 'en', ?, '', ?, ?, ?, ?, ?, ?, ?)`, o.kind, o.to, o.subject, o.status, o.attempts,
			store.TimeValue(at), o.lastError, store.TimeValue(at), sent, store.TimeValue(at)); err != nil {
			return "", err
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.mail_seeded", TargetType: "settings", TargetID: "mail",
		Details: map[string]any{"host": set.Host, "outbox": len(outbox)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("mail settings for %s, %d mails in the outbox", SeedMailHost, len(outbox)), nil
}
