//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// TestAPhoneWhoseLoginEndedStopsRinging (#1382): bob's device gets a new
// SIP password, as when a phone lets go of its login, and PJSIP reloads.
// His phone with the old password is still registered and still rings,
// since Asterisk has no command that removes a contact (ASTERISK-BUGS.md
// B9). Once the server deletes the device's contacts from Asterisk's
// database, a call to him finds no phone: 480, and his old phone does not
// ring.
func TestAPhoneWhoseLoginEndedStopsRinging(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := p.Context()
	a1, b1 := p.Phone("a1"), p.Phone("b1")
	if _, err := p.Reconfigure(ctx, func(c *astconf.Config) {
		for i := range c.Devices {
			if c.Devices[i].ID == "b1" {
				c.Devices[i].Password = "test-only-new-password-0123456789"
			}
		}
	}); err != nil {
		t.Fatal(err)
	}

	// The old registration still rings: what #1382 is about
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	ring, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, out.Hangup(ctx))
	must(t, ring.WaitEnded(ctx))
	_, err = p.WaitEnded(ctx, "c1")
	must(t, err)

	svc := pbx.NewControlOnly(cliControl{ast: p.Asterisk}, nil)
	n, err := svc.DropContacts(ctx, []string{astconf.DeviceEndpoint("b1")})
	must(t, err)
	if n == 0 {
		t.Fatal("no contact of dev-b1 in Asterisk's database")
	}
	out, err = a1.Dial(ctx, "202")
	must(t, err)
	code, err := out.WaitFailed(ctx)
	must(t, err)
	if code != 480 {
		t.Errorf("alice got %d, want 480", code)
	}
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if c, err := b1.WaitCall(short); err == nil {
		t.Errorf("bob's phone with the old password rings: %v", c)
	}
	p.AssertIdle(ctx)
}

// TestCallsOnAnEndedLoginGoOnAndThePhoneComesBack (#1382): deleting the
// contacts of a device whose login ended touches no call. A call that
// rings on the old registration at that moment can still be answered,
// with audio both ways, and a call that is up goes on until hung up. A
// phone that took its new file, with the new password, registers again
// and rings.
func TestCallsOnAnEndedLoginGoOnAndThePhoneComesBack(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := p.Context()
	a1, b1 := p.Phone("a1"), p.Phone("b1")
	const newPassword = "test-only-new-password-0123456789"
	_, err := p.Reconfigure(ctx, func(c *astconf.Config) {
		for i := range c.Devices {
			if c.Devices[i].ID == "b1" {
				c.Devices[i].Password = newPassword
			}
		}
	})
	must(t, err)
	svc := pbx.NewControlOnly(cliControl{ast: p.Asterisk}, nil)
	dropBob := func() {
		t.Helper()
		endpoints := []string{astconf.DeviceEndpoint("b1")}
		removed, err := svc.DropContacts(ctx, endpoints)
		must(t, err)
		contacts, err := p.Asterisk.CLI(ctx, "database show registrar/contact")
		must(t, err)
		if removed != 1 || len(pbx.ContactKeys(contacts, endpoints)) != 0 {
			t.Fatal("expected Bob's one contact to be removed during the call")
		}
	}

	// Up on the old registration when the contacts go
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	dropBob()
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	_, err = p.WaitEnded(ctx, "c1")
	must(t, err)

	// The phone registers again with the old password, as one that did not
	// fetch yet would: refused, so it has no contact again
	if err := b1.Register(ctx); err == nil {
		t.Fatal("the old password registers again")
	}

	// Ringing on a contact registered before the contacts go: answered
	// after they went, with audio both ways
	b1new := p.Farm.Phone(astconf.DeviceEndpoint("b1"), phonefarm.Password(newPassword))
	must(t, b1new.Register(ctx))
	out, err = a1.Dial(ctx, "202")
	must(t, err)
	ring, err := b1new.WaitCall(ctx)
	must(t, err)
	dropBob()
	must(t, ring.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1new.Tone()))
	must(t, ring.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	must(t, ring.WaitEnded(ctx))
	_, err = p.WaitEnded(ctx, "c2")
	must(t, err)

	// The phone with the new password comes back by itself at its next
	// registration and rings again
	must(t, b1new.Register(ctx))
	out, err = a1.Dial(ctx, "202")
	must(t, err)
	ring, err = b1new.WaitCall(ctx)
	must(t, err)
	must(t, out.Hangup(ctx))
	must(t, ring.WaitEnded(ctx))
	_, err = p.WaitEnded(ctx, "c3")
	must(t, err)
	p.AssertIdle(ctx)
}
