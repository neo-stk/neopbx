package recordings

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// Recording storage alert mails format the time in the recipient's time zone,
// falling back to the server's time zone instead of hardcoded UTC.
func TestRecordingStorageMailUsesRecipientOrServerTimeZone(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(serverzone.Swap(berlin))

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

	now := store.TimeValue(time.Now())
	for _, a := range []struct{ user, email, tz string }{
		{"clara", "clara@example.org", "America/New_York"},
		{"jonas", "jonas@example.org", ""},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO accounts (username, email, time_zone, system_role, status, created_at, updated_at)
			VALUES (?, ?, ?, ?, 'active', ?, ?)`, a.user, a.email, a.tz, auth.RoleOwner, now, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := pbxmail.Store(ctx, db, signinproof.ForTest(), sealer, pbxmail.Settings{Host: "mail.example.org", Port: 587, Security: "starttls",
		FromAddress: "pbx@example.org"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	n, err := mailStorage(ctx, d, true, recording.StorageStatus{Reason: "quota", UsedBytes: 1024})
	if err != nil || n != 2 {
		t.Fatalf("mailStorage: %d %v", n, err)
	}
	rows, err := db.Query(ctx, `SELECT recipient, body FROM mail_queue ORDER BY recipient`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	bodies := map[string]string{}
	for rows.Next() {
		var to, sealed string
		if err := rows.Scan(&to, &sealed); err != nil {
			t.Fatal(err)
		}
		plain, err := sealer.Open(sealed)
		if err != nil {
			t.Fatal(err)
		}
		bodies[to] = plain
	}
	if !strings.Contains(bodies["clara@example.org"], "(America/New_York)") {
		t.Errorf("clara mail did not use her time zone: %s", bodies["clara@example.org"])
	}
	if !strings.Contains(bodies["jonas@example.org"], "(Europe/Berlin)") {
		t.Errorf("jonas mail did not use the server time zone: %s", bodies["jonas@example.org"])
	}
}
