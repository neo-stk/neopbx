package main

import (
	"bytes"
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passwordlinks"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
	"github.com/neodeskapp/neopbx/neopbx-server/providers"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

// reservedNumber is a number of the Berlin range the Bundesnetzagentur
// reserves for made-up numbers.
var reservedNumber = regexp.MustCompile(`^\+493023125[0-9]{3}$`)

// testSecret is a server secret for the tests: 32 characters, the least the server takes
var testSecret = strings.Repeat("t", 32)

func TestMain(m *testing.M) {
	auth.UseTestCost()
	// Drawing the sample faxes takes most of a seeding, and they are the
	// same each time
	type fax struct {
		pdf, tif []byte
		pages    int
		err      error
	}
	type drawn struct {
		text         string
		letter, tiff bool
	}
	var kept sync.Map
	drawFax = func(text string, letter, tiff bool) ([]byte, int, []byte, error) {
		draw, _ := kept.LoadOrStore(drawn{text, letter, tiff}, sync.OnceValue(func() fax {
			pdf, pages, tif, err := faxPDF(text, letter, tiff)
			return fax{pdf, tif, pages, err}
		}))
		f := draw.(func() fax)()
		return f.pdf, f.pages, f.tif, f.err
	}
	os.Exit(m.Run())
}

func readSecret(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestSeedRefusesADatabaseWithoutTheMarker(t *testing.T) {
	t.Parallel()
	db := storetest.Migrated(t)
	ctx := context.Background()
	err := seed(ctx, db, testSecret, t.TempDir(), &bytes.Buffer{})
	if !errors.Is(err, ErrNotMarked) {
		t.Fatalf("seed without the marker: %v", err)
	}
	if n, _ := authn.CountAccounts(ctx, db); n != 0 {
		t.Fatalf("%d accounts written into a database without the marker", n)
	}
	// Any other value of the row is no marker either
	if err := db.SetConfig(ctx, MarkerKey, "yes"); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, testSecret, t.TempDir(), &bytes.Buffer{}); !errors.Is(err, ErrNotMarked) {
		t.Fatalf("seed with marker value yes: %v", err)
	}
}

func TestMarkRefusesADatabaseWithAccounts(t *testing.T) {
	t.Parallel()
	db := storetest.Migrated(t)
	ctx := context.Background()
	err := db.InTx(ctx, func(tx *store.Tx) error {
		_, err := authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: "someone", SystemRole: auth.RoleOwner}, time.Now())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mark(ctx, db); !errors.Is(err, ErrInUse) {
		t.Fatalf("mark on a database with an account: %v", err)
	}
	if ok, _ := marked(ctx, db); ok {
		t.Fatal("the database in use got the marker")
	}
}

func TestSeedFillsFernhillIT(t *testing.T) {
	t.Parallel()
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		if err := mark(ctx, db); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(t.TempDir(), "secrets")
		var out bytes.Buffer
		if err := seed(ctx, db, testSecret, dir, &out); err != nil {
			t.Fatal(err)
		}
		calls, err := calling.New(db, testSecret)
		if err != nil {
			t.Fatal(err)
		}
		if count, err := hotdesk.For(calls).AutoLogout(ctx, time.Now().Add(26*time.Hour)); err != nil || count != 0 {
			t.Fatalf("automatic logout changed the seeded desks: %d logged out, error %v", count, err)
		}
		desks, total, err := hotdesk.ListDevices(ctx, db, access.Scope{All: true}, 2, 0)
		if err != nil || total != 2 {
			t.Fatalf("shared phones: %d, error %v", total, err)
		}
		for _, desk := range desks {
			if (desk.Name == "Desk by the window") != (desk.ExtensionID != nil) || desk.LogoutTime != "" {
				t.Errorf("unexpected login or automatic logout time at %s", desk.Name)
			}
		}
		password := readSecret(t, dir, PasswordFile)
		totp := readSecret(t, dir, TOTPFile)
		codes := strings.Split(readSecret(t, dir, RecoveryFile), "\n")

		for _, name := range []string{PasswordFile, TOTPFile, RecoveryFile, ExpiredLinkFile} {
			if strings.Contains(out.String(), readSecret(t, dir, name)) {
				t.Errorf("the output names the content of %s", name)
			}
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o600 {
				t.Errorf("%s has mode %v", name, info.Mode().Perm())
			}
		}
		for _, c := range codes {
			if strings.Contains(out.String(), c) {
				t.Errorf("the output names a recovery code")
			}
		}

		var names []string
		rows, err := db.Query(ctx, `SELECT name FROM departments ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			names = append(names, n)
		}
		rows.Close()
		if strings.Join(names, ",") != strings.Join(departments, ",") {
			t.Errorf("departments %v, want %v", names, departments)
		}

		for _, p := range append(accounts, person{username: SecondFactorUser, department: "Support", role: auth.RoleUser}) {
			a, found, err := authn.FindAccount(ctx, db, p.username)
			if err != nil || !found {
				t.Fatalf("%s: found %v, %v", p.username, found, err)
			}
			if !auth.VerifyPassword(a.PasswordHash, password) {
				t.Errorf("%s does not sign in with the password of %s", p.username, PasswordFile)
			}
			if a.SystemRole != p.systemRole {
				t.Errorf("%s has system role %q, want %q", p.username, a.SystemRole, p.systemRole)
			}
			var dept int64
			if err := db.QueryRow(ctx, `SELECT id FROM departments WHERE name = ?`, p.department).Scan(&dept); err != nil {
				t.Fatal(err)
			}
			role, err := access.MembershipRole(ctx, db, a.ID, dept)
			if err != nil || role != p.role {
				t.Errorf("%s is %q in %s, want %q (%v)", p.username, role, p.department, p.role, err)
			}
		}

		a, _, err := authn.FindAccount(ctx, db, SecondFactorUser)
		if err != nil {
			t.Fatal(err)
		}
		if a.SecondFactor != auth.MethodTOTP {
			t.Fatalf("%s has second factor %q", SecondFactorUser, a.SecondFactor)
		}
		sealer, err := auth.NewSealer(testSecret)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := sealer.Open(a.TOTPSecret)
		if err != nil || stored != totp {
			t.Fatalf("the stored TOTP secret is not the one in %s (%v)", TOTPFile, err)
		}
		code, err := auth.TOTPCode(totp, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := auth.CheckTOTP(stored, code, time.Now(), 0); !ok {
			t.Error("a code of the TOTP secret is refused")
		}
		if len(codes) != auth.RecoveryCodeCount {
			t.Fatalf("%d recovery codes", len(codes))
		}
		if _, ok, err := auth.UseRecoveryCode(a.RecoveryCodes, codes[0]); err != nil || !ok {
			t.Errorf("a recovery code of %s is refused (%v)", RecoveryFile, err)
		}

		var disabled int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE status = 'disabled'`).Scan(&disabled); err != nil || disabled != 1 {
			t.Errorf("%d disabled accounts, want 1 (%v)", disabled, err)
		}
		var queueCount, queueDID int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM queues`).Scan(&queueCount); err != nil || queueCount != 3 {
			t.Errorf("%d queues, want 3 (%v)", queueCount, err)
		}
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM dids d JOIN queues q ON d.destination_kind = 'queue'
			AND d.destination_id = CAST(q.id AS TEXT) WHERE d.number = '+493023125006' AND q.number = '700'`).Scan(&queueDID); err != nil || queueDID != 1 {
			t.Errorf("the DID to the support queue: %d (%v)", queueDID, err)
		}
		var meetingCount int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM meetings WHERE kind = 'scheduled'`).Scan(&meetingCount); err != nil || meetingCount != 3 {
			t.Errorf("%d scheduled meetings, want 3 (%v)", meetingCount, err)
		}
		var supervisors, boards int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM queue_supervisors`).Scan(&supervisors); err != nil || supervisors != 3 {
			t.Errorf("%d queue supervisors, want 3 (%v)", supervisors, err)
		}
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM wallboards`).Scan(&boards); err != nil || boards != 2 {
			t.Errorf("%d wallboards, want 2 (%v)", boards, err)
		}
		if raw, err := os.ReadFile(filepath.Join(dir, KioskFile)); err != nil {
			t.Errorf("no kiosk token: %v", err)
		} else if _, err := supervisor.WallboardByKiosk(ctx, db, strings.TrimSpace(string(raw))); err != nil {
			t.Errorf("the seeded kiosk token does not open its board: %v", err)
		}
		var audit int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action LIKE 'devseed.%'`).Scan(&audit); err != nil || audit != len(steps) {
			t.Errorf("%d devseed audit entries, want one per step (%v)", audit, err)
		}

		// The expired link reads as unknown, used or expired
		if _, err := passwordlinks.Peek(ctx, db, readSecret(t, dir, ExpiredLinkFile), time.Now()); !errors.Is(err, passwordlinks.ErrInvalid) {
			t.Errorf("the expired link: %v", err)
		}
		if _, err := passwordlinks.Peek(ctx, db, readSecret(t, dir, ExpiredLinkFile), time.Now().Add(-48*time.Hour)); err != nil {
			t.Errorf("the link did not work two days ago, so it is not an expired link: %v", err)
		}

		// Mail is set up for the made-up mail server
		if set, err := mail.Load(ctx, db, sealer); err != nil || !set.Configured() || set.Host != SeedMailHost {
			t.Errorf("mail settings %+v %v", set, err)
		}
		var outbox int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM mail_queue WHERE body = ''`).Scan(&outbox); err != nil || outbox != 3 {
			t.Errorf("%d mails in the outbox, want 3 without a body (%v)", outbox, err)
		}

		// Office hours and the digital receptionist
		var schedulesN, menusN int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM schedules`).Scan(&schedulesN)
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM ivr_menus`).Scan(&menusN)
		if schedulesN != 2 || menusN != 3 {
			t.Errorf("%d schedules and %d IVR menus, want 2 and 3", schedulesN, menusN)
		}
		var kind string
		if err := db.QueryRow(ctx, `SELECT destination_kind FROM dids WHERE number = '+493023125000'`).Scan(&kind); err != nil || kind != "ivr_menu" {
			t.Errorf("the main number goes to %q (%v)", kind, err)
		}
		// BLF keys on two desk phones and the presence rules.
		var keys, blf, shares int
		if err := db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN kind = 'blf' AND extension_id IS NOT NULL THEN 1 ELSE 0 END), 0) FROM device_keys
			WHERE device_id IN (SELECT id FROM devices WHERE kind = 'desk_phone')`).Scan(&keys, &blf); err != nil || keys != 15 || blf != 5 {
			t.Errorf("%d keys, %d with a BLF target; want 15 and 5 (%v)", keys, blf, err)
		}
		// The web caller's data: phonebooks and the owner's favourites.
		var entries, personal, favs int
		if err := db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN scope = 'personal' THEN 1 ELSE 0 END), 0) FROM phonebook_entries`).Scan(&entries, &personal); err != nil || entries != 11 || personal != 3 {
			t.Errorf("%d phonebook entries, %d personal; want 11 and 3 (%v)", entries, personal, err)
		}
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM device_keys WHERE kind = 'blf' AND device_id IN (SELECT id FROM devices WHERE kind = 'web')`).Scan(&favs); err != nil || favs != 4 {
			t.Errorf("%d favourites on web callers, want 4 (%v)", favs, err)
		}
		// They are the owner's own, so removing the web device keeps them (#925)
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM account_favourites WHERE account_id = (SELECT id FROM accounts WHERE username = 'e2e_owner')`).Scan(&favs); err != nil || favs != 4 {
			t.Errorf("%d favourites on the owner's account, want 4 (%v)", favs, err)
		}
		// Quality summaries on three web caller legs, one of each level.
		var summaries, levels int
		if err := db.QueryRow(ctx, `SELECT COUNT(*), COUNT(DISTINCT level) FROM call_quality
			WHERE device_id IN (SELECT CAST(id AS TEXT) FROM devices WHERE kind = 'web')`).Scan(&summaries, &levels); err != nil || summaries != 3 || levels != 3 {
			t.Errorf("%d quality summaries in %d levels on web caller legs, want 3 and 3 (%v)", summaries, levels, err)
		}
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM presence_shares`).Scan(&shares); err != nil || shares != 1 {
			t.Errorf("%d presence shares, want 1 (%v)", shares, err)
		}

		checkSeededSites(t, db)
		// The SMS contacts' numbers come from the Berlin range reserved for
		// made-up numbers (+49 30 23125 000 to 999), never from a mobile
		// range that could be someone's phone (#553).
		rows, err = db.Query(ctx, `SELECT address FROM chat_contacts`)
		if err != nil {
			t.Fatal(err)
		}
		var contacts []string
		for rows.Next() {
			var a string
			if err := rows.Scan(&a); err != nil {
				t.Fatal(err)
			}
			contacts = append(contacts, a)
		}
		rows.Close()
		if len(contacts) == 0 {
			t.Error("the seed has no SMS contacts")
		}
		for _, a := range contacts {
			if !reservedNumber.MatchString(a) {
				t.Errorf("the SMS contact %s is outside +49 30 23125 000 to 999", a)
			}
		}

		if err := seed(ctx, db, testSecret, dir, &bytes.Buffer{}); !errors.Is(err, ErrSeeded) {
			t.Errorf("a second seed: %v", err)
		}
	})
}

// The made-up office network is saved only while the server's settings
// name none, because a saved network wins over them.
func TestTheSettingsNetworkIsNotOverwritten(t *testing.T) {
	for _, tc := range []struct {
		env      string
		external string
	}{{"", "203.0.113.10"}, {"NEOPBX_EXTERNAL_ADDRESS", ""}, {"NEOPBX_LOCAL_NETWORKS", ""}} {
		t.Run(tc.env, func(t *testing.T) {
			if tc.env != "" {
				t.Setenv(tc.env, "100.64.0.1")
			}
			db := storetest.Migrated(t)
			ctx := context.Background()
			if err := mark(ctx, db); err != nil {
				t.Fatal(err)
			}
			if err := seed(ctx, db, testSecret, filepath.Join(t.TempDir(), "secrets"), &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			nets := ""
			if tc.external != "" {
				nets = "192.168.10.0/24,10.20.0.0/16"
			}
			for key, want := range map[string]string{"nat.external_address": tc.external, "nat.local_networks": nets} {
				got, _, err := db.GetConfig(ctx, key)
				if err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Errorf("%s is %q, want %q", key, got, want)
				}
			}
		})
	}
}

// The backup trunk is on for the test stack (no Asterisk, or a simulated
// one) and off for a server with a real Asterisk, where it would be the
// one trunk Asterisk gets. The made-up STUN server is left out there too:
// a real Asterisk asks it for every call's media and waits for it.
func TestTheBackupTrunkIsOffWithARealAsterisk(t *testing.T) {
	for _, tc := range []struct {
		asterisk, simulated string
		on                  bool
	}{{"off", "", true}, {"on", "on", true}, {"on", "", false}, {"", "", false}} {
		t.Run(tc.asterisk+"-"+tc.simulated, func(t *testing.T) {
			t.Setenv("NEOPBX_ASTERISK", tc.asterisk)
			t.Setenv("NEOPBX_ASTERISK_SIMULATED", tc.simulated)
			db := storetest.Migrated(t)
			ctx := context.Background()
			if err := mark(ctx, db); err != nil {
				t.Fatal(err)
			}
			if err := seed(ctx, db, testSecret, filepath.Join(t.TempDir(), "secrets"), &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			var enabled int
			if err := db.QueryRow(ctx, `SELECT enabled FROM trunks WHERE name = ?`, "Fernhill backup line").Scan(&enabled); err != nil {
				t.Fatal(err)
			}
			if (enabled == 1) != tc.on {
				t.Errorf("the backup trunk is enabled=%d, want on=%v", enabled, tc.on)
			}
			var on int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM trunks WHERE enabled = 1 AND name <> ?`, "Fernhill backup line").Scan(&on); err != nil {
				t.Fatal(err)
			}
			if on != 0 {
				t.Errorf("%d other seeded trunks are on", on)
			}
			// Outside numbers reach a line wherever the backup line is on (#1537)
			var trunkIDs string
			if err := db.QueryRow(ctx, `SELECT trunk_ids FROM outbound_rules WHERE name = ? AND department_id IS NULL`, "Everyone else").Scan(&trunkIDs); err != nil {
				t.Fatal(err)
			}
			var reach int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM trunks WHERE enabled = 1 AND ? LIKE '%"' || id || '"%'`, trunkIDs).Scan(&reach); err != nil {
				t.Fatal(err)
			}
			if (reach > 0) != tc.on {
				t.Errorf(`"Everyone else" goes over %s, of which %d lines are on; want a line on: %v`, trunkIDs, reach, tc.on)
			}
			stun, _, err := db.GetConfig(ctx, mediaconf.KeySTUN)
			if err != nil {
				t.Fatal(err)
			}
			if (stun != "") != tc.on {
				t.Errorf("the STUN server is %q, want one only without a real Asterisk", stun)
			}
		})
	}
}

func TestAnExistingPasswordFileIsKept(t *testing.T) {
	t.Parallel()
	db := storetest.Migrated(t)
	ctx := context.Background()
	if err := mark(ctx, db); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, PasswordFile), []byte("Shared-pass-1234\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, testSecret, dir, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	a, _, err := authn.FindAccount(ctx, db, "e2e_owner")
	if err != nil {
		t.Fatal(err)
	}
	if !auth.VerifyPassword(a.PasswordHash, "Shared-pass-1234") {
		t.Error("the password of the existing file was not used")
	}
}

// The command reads the server's settings: mark, then seed, then steps.
func TestTheCommandMarksAndSeedsTheServersDatabase(t *testing.T) {
	// run sets the media folder for the steps after it: set it back
	old := mediaDir
	t.Cleanup(func() { mediaDir = old })
	data := t.TempDir()
	t.Setenv("NEOPBX_DATA_DIR", data)
	t.Setenv("NEOPBX_SECRET", testSecret)
	var out, errs bytes.Buffer
	if code := run([]string{"seed", filepath.Join(data, "secrets")}, &out, &errs); code != 1 || !strings.Contains(errs.String(), "no devseed marker") {
		t.Fatalf("seed before mark: %d %q", code, errs.String())
	}
	if code := run([]string{"mark"}, &out, &errs); code != 0 {
		t.Fatalf("mark: %d %q", code, errs.String())
	}
	errs.Reset()
	if code := run([]string{"seed", filepath.Join(data, "secrets")}, &out, &errs); code != 0 {
		t.Fatalf("seed: %d %q", code, errs.String())
	}
	if code := run([]string{"mark"}, &out, &errs); code != 1 {
		t.Errorf("mark after the seed: %d", code)
	}
	out.Reset()
	if code := run([]string{"steps"}, &out, &errs); code != 0 || !strings.Contains(out.String(), "second-factor") {
		t.Errorf("steps: %d %q", code, out.String())
	}
	if code := run([]string{"seed"}, &out, &errs); code != 2 {
		t.Errorf("seed without a folder: %d", code)
	}
}

// The seeded lines carry made-up names, never a provider's: their names
// show on a number's page and in the line list, and so in screenshots for
// the docs and pull requests (#1537). The provider templates may stay.
func TestSeededLinesCarryNoProviderName(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	if err := mark(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, testSecret, filepath.Join(t.TempDir(), "secrets"), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	templates, err := providers.List("")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var names []string
	for _, tpl := range templates {
		for _, n := range append([]string{tpl.Provider}, tpl.Aliases...) {
			if n = strings.ToLower(n); len(n) >= 3 && !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	for _, q := range []string{`SELECT name FROM trunks`, `SELECT name FROM recording_rules`} {
		rows, err := db.Query(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			for _, n := range names {
				if regexp.MustCompile(`\b` + regexp.QuoteMeta(n) + `\b`).MatchString(strings.ToLower(name)) {
					t.Errorf("%q names the provider %q", name, n)
				}
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
}
