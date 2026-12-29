package backups

import (
	"context"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

func addAccount(t *testing.T, db *store.DB, username, email, language, role, status string) {
	t.Helper()
	now := store.TimeValue(time.Now())
	if _, err := db.Exec(context.Background(), `INSERT INTO accounts (username, email, language, system_role, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, username, email, language, role, status, now, now); err != nil {
		t.Fatal(err)
	}
}

// A failed backup is mailed to the active owners and system admins with
// an address, in each one's language, and to nobody while the server has
// no mail settings.
func TestAFailedBackupIsMailedToTheAdmins(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	sealer, err := auth.NewSealer(strings.Repeat("s", 32))
	if err != nil {
		t.Fatal(err)
	}
	files, err := static.Files("")
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.New(static.Sub(files, "lang"))
	if err := bundle.Load(); err != nil {
		t.Fatal(err)
	}
	svc := pbxmail.New(pbxmail.Options{Store: db, Sealer: sealer, Transport: &pbxmail.Sink{Dir: t.TempDir()}})
	d := &kit.Deps{Store: db, I18n: bundle, Mail: svc}

	addAccount(t, db, "clara", "clara@fernhill-it.example", "de", auth.RoleOwner, "active")
	addAccount(t, db, "jonas", "jonas@fernhill-it.example", "", auth.RoleSystemAdmin, "active")
	addAccount(t, db, "noaddress", "", "", auth.RoleSystemAdmin, "active")
	addAccount(t, db, "gone", "gone@fernhill-it.example", "", auth.RoleOwner, "disabled")
	addAccount(t, db, "ben", "ben@fernhill-it.example", "", "", "active")

	op := backup.Operation{Trigger: "schedule", State: "failed", ErrorCode: "backup_postgres_tools", FinishedAt: time.Now(),
		Uploads: []backup.UploadResult{{TargetName: "Fernhill NAS", OK: false, Error: `S3 answered 403 <img src="https://storage.example/x">`}}}
	if n, err := mailFailure(ctx, d, op); err != nil || n != 0 {
		t.Fatalf("without mail settings: %d %v", n, err)
	}
	if err := pbxmail.Store(ctx, db, signinproof.ForTest(), sealer, pbxmail.Settings{Host: "mail.fernhill-it.example", Port: 587, Security: "starttls",
		FromAddress: "pbx@fernhill-it.example"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n, err := mailFailure(ctx, d, op); err != nil || n != 2 {
		t.Fatalf("mails queued: %d %v", n, err)
	}
	rows, err := db.Query(ctx, `SELECT recipient, language, subject, kind FROM mail_queue ORDER BY recipient`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var to, lang, subject, kind string
		if err := rows.Scan(&to, &lang, &subject, &kind); err != nil {
			t.Fatal(err)
		}
		got = append(got, to+" "+lang+" "+kind+" "+subject)
	}
	want := []string{
		"clara@fernhill-it.example de backup_failed Eine Sicherung hat nicht geklappt",
		"jonas@fernhill-it.example en backup_failed A backup did not work",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("queued\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	// The zone saved since the start counts, not the one of the start
	d.Config = &config.Config{TimeZone: time.UTC}
	t.Cleanup(serverzone.Swap(berlin))
	m, err := renderFailure(d, recipient{email: "jonas@fernhill-it.example", username: "jonas"}, op)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"pg_dump or psql is missing", "Fernhill NAS", "The scheduled backup", "(Europe/Berlin)"} {
		if !strings.Contains(m.Text, part) {
			t.Errorf("the mail does not say %q:\n%s", part, m.Text)
		}
	}
	// The reason is the storage's text
	if strings.Contains(m.HTML, `<img src="https://storage`) || !strings.Contains(m.HTML, "S3 answered 403 &lt;img") {
		t.Error("the mail has the storage's answer as HTML")
	}
}
