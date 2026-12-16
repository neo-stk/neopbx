package mailtemplates

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A save of a text outside signing in that runs while a sign-in text is
// being saved keeps that sign-in text: each save reads the language's
// texts in its own transaction, after the other has committed, and never
// writes an older copy back. On SQLite one writer at a time holds this
// already; on PostgreSQL the lock does.
func TestASaveOfAnotherTextKeepsASignInTextSavedMeanwhile(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		const signIn, other = "server.mail.welcome.subject", "server.mail.voicemail.subject"
		inside := make(chan struct{})
		release := make(chan struct{})
		first := make(chan error, 1)
		go func() {
			first <- db.InTx(ctx, func(tx *store.Tx) error {
				if _, err := Save(ctx, tx, signinproof.ForTest(), map[string]string{signIn: "Welcome aboard"}, "en", time.Now()); err != nil {
					return err
				}
				close(inside)
				<-release
				return nil
			})
		}()
		<-inside
		second := make(chan error, 1)
		go func() {
			second <- db.InTx(ctx, func(tx *store.Tx) error {
				_, err := Save(ctx, tx, signinproof.Proof{}, map[string]string{other: "A new message"}, "en", time.Now())
				return err
			})
		}()
		// The second save waits for the first, on whichever database
		time.Sleep(300 * time.Millisecond)
		close(release)
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		if err := <-second; err != nil {
			t.Fatal(err)
		}
		got, err := Changed(ctx, db, "en")
		if err != nil {
			t.Fatal(err)
		}
		if got[signIn] != "Welcome aboard" || got[other] != "A new message" {
			t.Errorf("the texts after both saves: %v, want both", got)
		}
	})
}
