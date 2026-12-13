package fax

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestMailFaxRequiresRecentProviderSignIn(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		fixture := newMailFixture(t, db)
		ctx := fixture.ctx
		other := fixture.account("ole", "ole@example.com", fixture.sales)
		fixture.extension("301", fixture.sales, other)
		secret, err := fixture.s.MailSecret(ctx, db, fixture.jana, false)
		if err != nil {
			t.Fatal(err)
		}
		var provider int64
		now := store.TimeValue(fixture.now)
		fixture.tx(func(tx *store.Tx) error {
			return tx.QueryRow(ctx, `INSERT INTO oidc_providers (name, issuer_url, client_id, fresh_sign_in_days, created_at, updated_at)
				VALUES ('Fernhill Login', 'https://login.example.test', 'neopbx', 1, ?, ?) RETURNING id`, now, now).Scan(&provider)
		})
		attachments := []att{{"offer.pdf", "application/pdf", fakePDFData(1)}}
		personal := msg{to: "fax+03023125417+" + secret + "@fax.example.com", atts: attachments}
		signed := msg{auth: []string{dkimPass}, atts: attachments}
		for _, multi := range []bool{false, true} {
			fixture.tx(func(tx *store.Tx) error { return access.SetMultiCompany(ctx, tx, multi) })
			last := fixture.now.Add(-24*time.Hour - time.Millisecond)
			if _, err := db.Exec(ctx, `UPDATE accounts SET identity_source = 'oidc', identity_provider_id = ?, provider_signed_in_at = ? WHERE id = ?`,
				provider, store.TimeValue(last), fixture.jana); err != nil {
				t.Fatal(err)
			}
			before := len(fixture.faxesOut())
			start := len(fixture.outcomes())
			fixture.add(personal)
			fixture.add(signed)
			fixture.add(msg{from: "ole@example.com", auth: []string{dkimPass}, atts: attachments})
			fixture.poll()
			if got := fixture.outcomes()[start:]; !slices.Equal(got, []string{MailUnproven, MailUnknownSender, MailQueued}) || len(fixture.faxesOut()) != before {
				t.Errorf("multi-company %t: stale sender and local neighbour: %v", multi, got)
			}
			start = len(fixture.outcomes())
			before = len(fixture.faxesOut())
			if _, err := db.Exec(ctx, `UPDATE accounts SET provider_signed_in_at = ? WHERE id = ?`, now, fixture.jana); err != nil {
				t.Fatal(err)
			}
			fixture.add(personal)
			fixture.add(signed)
			fixture.poll()
			if got := fixture.outcomes()[start:]; !slices.Equal(got, []string{MailQueued, MailQueued}) || len(fixture.faxesOut()) != before+2 {
				t.Errorf("multi-company %t: after signing in: %v", multi, got)
			}
		}
	})
}
